//go:build linux

package container

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestVolumesAContainerWrites(t *testing.T) {
	n := &Native{root: "/srv"}
	got := n.writes(Spec{Mounts: []Mount{{Source: "data"}, {Source: "conf", ReadOnly: true}, {Source: "/host"}, {Source: "/srv/volumes/made"}},
		Helpers: []Helper{{Mounts: []Mount{{Source: "cache"}, {Source: "data"}}}}})
	if !slices.Equal(got, []string{"cache", "data", "made"}) {
		t.Fatal(got)
	}
}

// Room set aside but never written takes no disk, so it does not count.
func TestTreeBytesCountsTheDisk(t *testing.T) {
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "sparse"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(1 << 30); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if n, _ := treeBytes(context.Background(), dir); n > 1<<20 {
		t.Errorf("%d bytes", n)
	}
}

// A container that fills its volume past the limit is stopped, and starts
// again only when the volume fits.
func TestVolumeLimit(t *testing.T) {
	old := volumeCheckEvery
	volumeCheckEvery = 100 * time.Millisecond
	t.Cleanup(func() { volumeCheckEvery = old })
	n := engine(t)
	dir, err := n.EnsureVolume("full")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	n.KeepVolumeLimits(ctx, func(context.Context) (map[string]VolumeLimit, error) {
		return map[string]VolumeLimit{"full": {Name: "photos", SizeMB: 2}}, nil
	})
	spec := Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "trap", "15", "3"},
		Mounts: []Mount{{Source: "full", Target: "/data"}}, Labels: map[string]string{LabelManaged: "true"}}
	made := spec
	made.Mounts = append([]Mount(nil), spec.Mounts...) // Run fills in the folders
	info, err := n.Run(ctx, made)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = n.Remove(context.Background(), info.ID, true) })
	waitReady(t, n, info.ID) // it takes the signal only from then on
	if err := os.WriteFile(filepath.Join(dir, "big"), make([]byte, 4<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	wait, done := context.WithTimeout(ctx, 40*time.Second)
	defer done()
	if code, err := n.Wait(wait, info.ID); err != nil || code != 3 {
		t.Fatalf("exit %d, %v: it was not asked to stop", code, err)
	}
	for what, err := range map[string]error{"start": n.Start(ctx, info.ID), "check": n.VolumesFull(ctx, spec)} {
		if !errors.Is(err, ErrVolumeFull) || !strings.Contains(err.Error(), "photos holds 4 MB of 2 MB") {
			t.Errorf("%s: %v", what, err)
		}
	}
	if _, err := n.Run(ctx, spec); !errors.Is(err, ErrVolumeFull) {
		t.Errorf("another container: %v", err)
	}
	reader := spec
	reader.Mounts, reader.Cmd = []Mount{{Source: "full", Target: "/data", ReadOnly: true}}, []string{"/bin/app", "exists", "/data"}
	if r, err := n.RunOnce(ctx, reader); err != nil || r.ExitCode != 0 {
		t.Errorf("one that only reads: %+v, %v", r, err)
	}
	if err := os.Truncate(filepath.Join(dir, "big"), 10); err != nil {
		t.Fatal(err)
	}
	n.sizes.mu.Lock()
	n.sizes.sizes = nil // measured a moment ago
	n.sizes.mu.Unlock()
	if err := n.Start(ctx, info.ID); err != nil {
		t.Errorf("with room again: %v", err)
	}
}
