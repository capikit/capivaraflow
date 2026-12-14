//go:build linux

package container

import (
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
