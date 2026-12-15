package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnitFile(t *testing.T) {
	u := string(Default.UnitFile(true, false))
	for _, want := range []string{"ExecStart=/opt/capivaraflow/bin/capivaraflow serve --config /opt/capivaraflow/config.yaml",
		"LoadCredentialEncrypted=master_key:" + KeyEncrypted, "# AmbientCapabilities", "ReadWritePaths=/opt/capivaraflow/data /opt/capivaraflow/home"} {
		if !strings.Contains(u, want) {
			t.Errorf("unit lacks %q", want)
		}
	}
	if HasPublicPorts([]byte(u)) {
		t.Error("public ports granted without asking")
	}
	p := Default.UnitFile(false, true)
	if !HasPublicPorts(p) || !strings.Contains(string(p), "LoadCredential=master_key:"+KeyPlain) {
		t.Error("plain key or public ports missing")
	}
	if !strings.Contains(string(Default.UpdateUnitFile()), "--request /opt/capivaraflow/data/update/request") {
		t.Error("update unit")
	}
}

func TestRanges(t *testing.T) {
	data := []byte("alice:100000:65536\nbob:165536:65536\n")
	if got := FreeRange(data); got != 231072 {
		t.Fatalf("free range %d", got)
	}
	if FreeRange(nil) != 100000 {
		t.Fatal("empty")
	}
	if !HasRange(data, "bob") || HasRange(data, "bo") {
		t.Fatal("HasRange")
	}
}

func TestWriteIfChanged(t *testing.T) {
	f := filepath.Join(t.TempDir(), "x")
	if w, err := WriteIfChanged(f, []byte("a"), 0o644); !w || err != nil {
		t.Fatal(w, err)
	}
	if w, _ := WriteIfChanged(f, []byte("a"), 0o644); w {
		t.Fatal("rewrote the same content")
	}
	if fi, _ := os.Stat(f); fi.Mode().Perm() != 0o644 {
		t.Fatal(fi.Mode())
	}
}
