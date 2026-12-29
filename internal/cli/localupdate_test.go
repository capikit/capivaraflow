package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"capivaraflow/internal/update"
)

// On a machine that runs a server, whatever marks it, the server is updated
// and the file on the disk is left to it.
func TestLocalUpdateOnAServer(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "bin", "capi")
	base := update.Machine{Executable: exe, ServiceBinary: filepath.Join(dir, "opt", "capivaraflow"),
		Units: []string{filepath.Join(dir, "capivaraflow.service")}, DataDirs: []string{filepath.Join(dir, "data")}}
	unit := base
	os.WriteFile(unit.Units[0], []byte("[Unit]"), 0o644)
	service := base
	service.Executable = service.ServiceBinary
	db := base
	db.Units = nil
	db.DataDirs = []string{filepath.Join(dir, "srv")}
	os.MkdirAll(db.DataDirs[0], 0o700)
	os.WriteFile(filepath.Join(db.DataDirs[0], "capivaraflow.db"), nil, 0o600)
	for name, m := range map[string]update.Machine{"unit": unit, "service binary": service, "data_dir": db} {
		var got string
		su := &localUpdate{machine: func() update.Machine { return m }, current: "v1.0.0",
			executable: func() (string, error) { t.Fatal("looked at the executable"); return "", nil },
			client:     func() *update.Client { t.Fatal("went to GitHub"); return nil },
			server: func(_ context.Context, version string, yes, now bool, timeout time.Duration) error {
				got = fmt.Sprint(version, yes, now, timeout)
				return nil
			},
			serverList: func(_ context.Context, output string, all bool) error { got = fmt.Sprint(output, all); return nil }}
		for args, want := range map[string]string{"v1.2.0 --yes --now --timeout 1m": "v1.2.0true true 1m0s", "list --all": "tabletrue"} {
			cmd := su.command()
			cmd.SetArgs(strings.Fields(args))
			if err := cmd.Execute(); err != nil || strings.ReplaceAll(got, " ", "") != strings.ReplaceAll(want, " ", "") {
				t.Errorf("%s, %s: %q %v", name, args, got, err)
			}
		}
	}
}

// It never leaves the machine: the server of a context has its own command.
func TestLocalUpdateRefusesAContext(t *testing.T) {
	for _, args := range []string{"local update --context prod", "local update list --context prod"} {
		root := newRoot()
		root.SetArgs(strings.Fields(args))
		root.SetErr(io.Discard)
		if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "capi admin update --context prod") {
			t.Errorf("%s: %v", args, err)
		}
	}
	newRoot() // the flag starts empty again
}

func TestLocalUpdateInstalls(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as the binary")
	}
	bin := "#!/bin/sh\necho v1.2.0\n"
	sum := sha256.Sum256([]byte(bin))
	asset := update.AssetName(runtime.GOOS, runtime.GOARCH)
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/o/r/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"tag_name":"v1.2.0"}`)
	})
	mux.HandleFunc("/o/r/releases/download/v1.2.0/SHA256SUMS", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "%s  %s\n", hex.EncodeToString(sum[:]), asset)
	})
	mux.HandleFunc("/o/r/releases/download/v1.2.0/"+asset, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, bin) })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	target := filepath.Join(dir, "capi")
	os.WriteFile(target, []byte("old"), 0o755)
	su := &localUpdate{machine: func() update.Machine { return update.Machine{Executable: target} }, current: "v1.1.0",
		executable: func() (string, error) { return target, nil },
		client:     func() *update.Client { return &update.Client{Repository: "o/r", API: srv.URL, Download: srv.URL} }}
	if err := su.run(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); string(b) != bin {
		t.Fatalf("not replaced: %q", b)
	}
	if b, _ := os.ReadFile(target + ".previous"); string(b) != "old" {
		t.Fatalf("previous not kept: %q", b)
	}
	// A folder this user cannot write to: told how to fix it, nothing tried.
	if os.Geteuid() != 0 {
		ro := filepath.Join(dir, "ro")
		os.MkdirAll(ro, 0o755)
		os.WriteFile(filepath.Join(ro, "capi"), []byte("old"), 0o755)
		os.Chmod(ro, 0o555)
		defer os.Chmod(ro, 0o755)
		su.executable = func() (string, error) { return filepath.Join(ro, "capi"), nil }
		if err := su.run(context.Background(), "v1.2.0"); err == nil || !strings.Contains(err.Error(), "sudo capi local update") {
			t.Fatalf("read-only folder: %v", err)
		}
	}
}

// capi local recover with --request is the updater the capivaraflow-update
// unit runs.
func TestLocalRecoverRequest(t *testing.T) {
	t.Setenv("CAPIVARAFLOW_CTL_CONFIG", filepath.Join(t.TempDir(), "none.yaml"))
	req := filepath.Join(t.TempDir(), "request") // absent: nothing was asked for
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	os.WriteFile(cfg, []byte("data_dir: "+t.TempDir()+"\n"), 0o600)
	out := runCLI(t, "local", "recover", "--config", cfg, "--request", req)
	if !strings.Contains(out, "no update was requested") {
		t.Fatalf("recover: %q", out)
	}
}

func runCLI(t *testing.T, args ...string) string {
	t.Helper()
	rd, wr, _ := os.Pipe()
	old := os.Stdout
	os.Stdout = wr
	oldArgs := os.Args
	os.Args = append([]string{"capi"}, args...)
	err := Execute()
	wr.Close()
	os.Stdout, os.Args = old, oldArgs
	b, _ := io.ReadAll(rd)
	if err != nil {
		t.Logf("error: %v", err)
	}
	return string(b)
}

// No two top-level commands answer to one name, and the everyday commands
// are where the help says.
func TestRootCommands(t *testing.T) {
	root := newRoot()
	seen := map[string]bool{}
	for _, c := range root.Commands() {
		for _, n := range append([]string{c.Name()}, c.Aliases...) {
			if seen[n] {
				t.Errorf("two top-level commands answer to %q", n)
			}
			seen[n] = true
		}
	}
	for _, path := range []string{"login", "logout", "use", "status", "admin update", "admin update list", "local update", "local update list",
		"local install", "local recover", "version"} {
		if c, rest, err := root.Find(strings.Fields(path)); err != nil || len(rest) > 0 || c == root {
			t.Errorf("capi %s: not found", path)
		}
	}
	if c, _, err := root.Find([]string{"self-update"}); err == nil && c != root {
		t.Error("capi self-update is capi local update now")
	}
	if root.PersistentFlags().Lookup("context") == nil {
		t.Error("no --context flag")
	}
}

// --context and --workspace mean the same everywhere: no command has a flag
// of its own by one of those names.
func TestNoFlagHidesAGlobalOne(t *testing.T) {
	root := newRoot()
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			root.PersistentFlags().VisitAll(func(g *pflag.Flag) {
				if f := sub.LocalFlags().Lookup(g.Name); f != nil && f != g {
					t.Errorf("%s has a --%s of its own", sub.CommandPath(), g.Name)
				}
			})
			walk(sub)
		}
	}
	walk(root)
}
