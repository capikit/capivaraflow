//go:build linux

package container

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenVolumeFileStaysInside(t *testing.T) {
	root := t.TempDir()
	vol := filepath.Join(root, "volumes", "videos")
	if err := os.MkdirAll(filepath.Join(vol, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(vol, "out", "a.mp4"), []byte("movie"), 0o644)
	secret := filepath.Join(root, "secret")
	os.WriteFile(secret, []byte("nope"), 0o600)
	os.Symlink(secret, filepath.Join(vol, "link.mp4"))
	n := &Native{root: root}

	f, err := n.OpenVolumeFile("videos", "/out/a.mp4")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(f)
	f.Close()
	if string(b) != "movie" {
		t.Fatalf("read %q", b)
	}
	for _, p := range []string{"../../secret", "link.mp4", "out/../../../secret"} {
		if f, err := n.OpenVolumeFile("videos", p); err == nil {
			b, _ := io.ReadAll(f)
			f.Close()
			if string(b) == "nope" {
				t.Fatalf("%s escaped the volume", p)
			}
		}
	}
	if _, err := n.OpenVolumeFile("../volumes", "x"); err == nil {
		t.Fatal("a bad volume name should fail")
	}
}

// A volume goes only when nothing mounts it: neither a container nor a helper
// that runs beside one.
func TestRemoveVolumeInUse(t *testing.T) {
	root := t.TempDir()
	volume := func(name string) string { return filepath.Join(root, "volumes", name) }
	for _, name := range []string{"orders", "copies", "old"} {
		if err := os.MkdirAll(volume(name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	shop := &native{}
	shop.Spec.Mounts = []Mount{{Source: volume("orders"), Target: "/data"}}
	shop.Spec.Helpers = []Helper{{Name: "copier", Mounts: []Mount{{Source: volume("copies"), Target: "/copies"}}}}
	n := &Native{root: root, ctrs: map[string]*native{"shop": shop}}
	for _, name := range []string{"orders", "copies"} {
		if err := n.RemoveVolume(t.Context(), name); !errors.Is(err, ErrVolumeInUse) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := os.Stat(volume(name)); err != nil {
			t.Errorf("%s is gone: %v", name, err)
		}
	}
	if err := n.RemoveVolume(t.Context(), "old"); err != nil {
		t.Errorf("a volume nothing uses: %v", err)
	}
	if _, err := os.Stat(volume("old")); !os.IsNotExist(err) {
		t.Errorf("it is still there: %v", err)
	}
}
