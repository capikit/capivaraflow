package main

import (
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPack(t *testing.T) {
	dir := t.TempDir()
	long := strings.Repeat("the same words ", 200)
	for name, body := range map[string]string{"a.js": long, "small.txt": "x", "photo.webp": long, "runc.amd64": long} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := pack(dir); err != nil {
		t.Fatal(err)
	}
	if err := pack(filepath.Join(dir, "runc.amd64")); err != nil {
		t.Fatal(err)
	}
	var names []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if got := strings.Join(names, " "); got != "a.js.gz photo.webp runc.amd64.gz small.txt" {
		t.Errorf("files: %s", got)
	}
	f, err := os.Open(filepath.Join(dir, "a.js.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	if back, _ := io.ReadAll(zr); string(back) != long {
		t.Error("not the same text")
	}
	if err := pack(filepath.Join(dir, "missing")); err == nil {
		t.Error("a missing file")
	}
}
