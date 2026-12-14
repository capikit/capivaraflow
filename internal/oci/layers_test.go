//go:build linux

package oci

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

type lentry struct {
	name, body string
	dir        bool
}

func tarOf(es ...lentry) []byte {
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, e := range es {
		if e.dir {
			tw.WriteHeader(&tar.Header{Name: e.name, Typeflag: tar.TypeDir, Mode: 0o755})
			continue
		}
		tw.WriteHeader(&tar.Header{Name: e.name, Mode: 0o644, Size: int64(len(e.body))})
		tw.Write([]byte(e.body))
	}
	tw.Close()
	return b.Bytes()
}

func digest(b []byte) string {
	s := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(s[:])
}

// saveArchive writes a "docker save" archive of layers named name.
func saveArchive(t *testing.T, name string, layers ...[]byte) string {
	t.Helper()
	var ids []string
	files := map[string][]byte{}
	var paths []string
	for i, l := range layers {
		ids = append(ids, digest(l))
		p := filepath.Join("l"+string(rune('0'+i)), "layer.tar")
		files[p] = l
		paths = append(paths, p)
	}
	cfg, _ := json.Marshal(map[string]any{"os": "linux", "rootfs": map[string]any{"type": "layers", "diff_ids": ids}})
	files["config.json"] = cfg
	m, _ := json.Marshal([]map[string]any{{"Config": "config.json", "RepoTags": []string{name}, "Layers": paths}})
	files["manifest.json"] = m
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for n, body := range files {
		tw.WriteHeader(&tar.Header{Name: n, Mode: 0o644, Size: int64(len(body))})
		tw.Write(body)
	}
	tw.Close()
	p := filepath.Join(t.TempDir(), "img.tar")
	if err := os.WriteFile(p, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// Two images sharing a base layer store it once; deletions become
// overlay whiteouts; removing the last image frees its layers.
func TestLayersAreShared(t *testing.T) {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	base := tarOf(lentry{name: "etc/", dir: true}, lentry{name: "etc/a", body: "a"}, lentry{name: "etc/b", body: "b"},
		lentry{name: "var/", dir: true}, lentry{name: "var/x", body: "x"})
	top := tarOf(lentry{name: "etc/.wh.b"}, lentry{name: "var/.wh..wh..opq"}, lentry{name: "var/y", body: "y"})
	other := tarOf(lentry{name: "app", body: "other"})
	one, err := s.Import(saveArchive(t, "test/one:1", base, top), "")
	if err != nil {
		t.Fatal(err)
	}
	two, err := s.Import(saveArchive(t, "test/two:1", base, other), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(one.Lowers) != 2 || one.Lowers[1] != two.Lowers[1] {
		t.Fatalf("base layer not shared: %v %v", one.Lowers, two.Lowers)
	}
	fi, err := os.Lstat(filepath.Join(one.Lowers[0], "etc/b"))
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		t.Fatalf("etc/b should be a whiteout: %v %v", fi, err)
	}
	if st := fi.Sys().(*syscall.Stat_t); st.Rdev != 0 {
		t.Fatalf("whiteout device %d", st.Rdev)
	}
	buf := make([]byte, 8)
	if n, err := syscall.Getxattr(filepath.Join(one.Lowers[0], "var"), "user.overlay.opaque", buf); err != nil || string(buf[:n]) != "y" {
		t.Fatalf("var should be opaque: %q %v", buf[:n], err)
	}
	if _, err := os.Stat(filepath.Join(one.Lowers[0], "var/y")); err != nil {
		t.Fatal("var/y missing")
	}
	layers := func() int {
		e, _ := os.ReadDir(filepath.Join(s.root, "layers"))
		return len(e)
	}
	if n := layers(); n != 3 {
		t.Fatalf("layers = %d, want 3", n)
	}
	if _, err := s.Remove("test/one:1", nil); err != nil {
		t.Fatal(err)
	}
	if n := layers(); n != 2 {
		t.Fatalf("after removing one: %d layers, want 2", n)
	}
	if _, err := s.Remove("test/two:1", nil); err != nil {
		t.Fatal(err)
	}
	if n := layers(); n != 0 {
		t.Fatalf("after removing both: %d layers", n)
	}
}
