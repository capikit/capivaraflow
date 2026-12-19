package service

import (
	"context"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
)

// fakeBin installs, as Prefix/bin/capi, a script that records each call and
// answers like the binary: config init writes the file, config show prints
// a setting, keygen fails.
func fakeBin(t *testing.T) (Layout, string) {
	t.Helper()
	dir := t.TempDir()
	l := Layout{Prefix: dir}
	calls := filepath.Join(dir, "calls")
	os.MkdirAll(filepath.Dir(l.Bin()), 0o755)
	script := `#!/bin/sh
echo "$*" >> ` + calls + `
case "$*" in
"server config init -o "*) echo "port: 1" > "$5" ;;
"server config show "*) echo "CAPIVARAFLOW_PORT=7731" ;;
"server keygen") exit 1 ;;
esac
`
	if err := os.WriteFile(l.Bin(), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return l, calls
}

func readCalls(t *testing.T, calls string) string {
	b, _ := os.ReadFile(calls)
	return string(b)
}

// The installer runs "capi server config ...", "capi server keygen".
func TestInstallerCallsServerCommands(t *testing.T) {
	l, calls := fakeBin(t)
	me, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	in := &Installer{Layout: l, Options: Options{Out: io.Discard, Port: 7731}}
	in.User = me.Username
	ctx := context.Background()

	// A new config is written by the binary (giving it to root fails here,
	// as this test is not root, after the call).
	_ = in.writeConfig(ctx)
	if got := readCalls(t, calls); !strings.Contains(got, "server config init -o "+in.Config()) {
		t.Fatalf("calls: %q", got)
	}
	// With the files there, it is only validated.
	os.WriteFile(in.EnvFile(), []byte(EnvTemplate), 0o640)
	os.WriteFile(in.Config(), []byte("port: 1\n"), 0o640)
	if err := in.writeConfig(ctx); err != nil {
		t.Fatal(err)
	}
	if got := readCalls(t, calls); !strings.Contains(got, "server config validate "+in.Config()) {
		t.Fatalf("calls: %q", got)
	}
	if exists(KeyEncrypted) || exists(KeyPlain) {
		t.Skip("this machine has a master key")
	}
	if _, err := in.masterKey(ctx); err == nil || !strings.Contains(err.Error(), "keygen") {
		t.Fatalf("keygen: %v", err)
	}
	if got := readCalls(t, calls); !strings.Contains(got, "server keygen") {
		t.Fatalf("calls: %q", got)
	}
}

// capi server service reads the settings with "capi server config show".
func TestSettingsCallsServerConfigShow(t *testing.T) {
	l, calls := fakeBin(t)
	os.WriteFile(l.EnvFile(), []byte("CAPIVARAFLOW_MASTER_KEY=x\n"), 0o600)
	if got := l.settings(context.Background()); got["CAPIVARAFLOW_PORT"] != "7731" {
		t.Fatalf("settings: %v", got)
	}
	if got := readCalls(t, calls); !strings.Contains(got, "server config show -o env --config "+l.Config()) {
		t.Fatalf("calls: %q", got)
	}
}
