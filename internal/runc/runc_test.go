package runc

import (
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// The binary appears complete and executable, is made again when what is
// there is something else, and versions out of use go away.
func TestInstall(t *testing.T) {
	dir := t.TempDir()
	path, err := Install(dir)
	if errors.Is(err, ErrMissing) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	want, _ := wanted()
	if got, _ := fileSum(path); got != want {
		t.Fatalf("sum %s, want %s", got, want)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o755 {
		t.Errorf("mode %v", fi.Mode())
	}
	if err := os.WriteFile(path, []byte("something else"), 0o755); err != nil {
		t.Fatal(err)
	}
	if again, err := Install(dir); err != nil || again != path {
		t.Fatalf("%s %v", again, err)
	}
	if got, _ := fileSum(path); got != want {
		t.Error("a changed file was kept")
	}
	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 1 {
		t.Errorf("files left behind: %v", left)
	}
	old, unused := filepath.Join(dir, "old", "runc"), filepath.Join(dir, "unused")
	for _, d := range []string{filepath.Dir(old), unused} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	Prune(dir, map[string]bool{path: true, old: true})
	left, _ := os.ReadDir(dir)
	if len(left) != 2 {
		t.Errorf("after the cleanup: %v", left)
	}
}

func TestInstallRefuses(t *testing.T) {
	if _, err := install(t.TempDir(), fstest.MapFS{}); !errors.Is(err, ErrMissing) {
		t.Errorf("a build without runc: %v", err)
	}
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write([]byte("not runc"))
	zw.Close()
	other := fstest.MapFS{"bin/" + name() + ".gz": {Data: gz.Bytes()}}
	if _, err := install(t.TempDir(), other); err == nil || !strings.Contains(err.Error(), "not the official") {
		t.Errorf("another binary: %v", err)
	}
	if _, err := install(t.TempDir(), fstest.MapFS{"bin/" + name() + ".gz": {Data: []byte("not gzip")}}); err == nil {
		t.Error("a file that is not compressed")
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := install(file, binary); err == nil {
		t.Error("installed inside a file")
	}
}

// Dependabot reads the version in upstream/go.mod: it is the one embedded, so
// a proposal for a newer one fails here until its sums come too
// (scripts/fetch-runc.sh --update).
func TestOneVersion(t *testing.T) {
	mod, err := os.ReadFile("upstream/go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if want := "github.com/opencontainers/runc " + Version() + "\n"; !strings.Contains(string(mod), want) {
		t.Errorf("upstream/go.mod does not name %s: run scripts/fetch-runc.sh --update", Version())
	}
}
