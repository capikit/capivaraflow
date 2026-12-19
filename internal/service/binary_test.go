package service

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// The binary is Prefix/bin/capi; the one called capivaraflow (before
// 0.1.50) is removed when it is installed.
func TestCopyBinaryRenames(t *testing.T) {
	dir := t.TempDir()
	self := filepath.Join(dir, "build")
	if err := os.WriteFile(self, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	prefix := filepath.Join(dir, "opt")
	os.MkdirAll(filepath.Join(prefix, "bin"), 0o755)
	old := filepath.Join(prefix, "bin", "capivaraflow")
	os.WriteFile(old, []byte("old"), 0o755)
	in := &Installer{Layout: Layout{Prefix: prefix}, Options: Options{Out: io.Discard}}
	if in.Bin() != filepath.Join(prefix, "bin", "capi") {
		t.Fatalf("bin: %s", in.Bin())
	}
	if err := in.copyBinary(self); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(in.Bin()); err != nil || string(b) != "new" {
		t.Fatalf("capi: %q %v", b, err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("the old binary is still there: %v", err)
	}
}
