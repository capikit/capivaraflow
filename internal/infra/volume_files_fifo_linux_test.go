package infra

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"capivaraflow/internal/domain"
)

// Reading a FIFO in a volume is refused at once instead of waiting forever
// for a writer.
func TestVolumeFileFIFORefused(t *testing.T) {
	m, dir := volumeSetup(t)
	ctx := context.Background()
	if _, err := m.Supply().WriteVolumeFile(ctx, "ws", "v", "x", strings.NewReader("x")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "volumes", domain.VolumeDisk("ws", "v"), "pipe"), 0o644); errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.ENOTSUP) {
		t.Skip("no FIFOs on this file system:", err)
	} else if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		f, _, err := m.Supply().OpenVolumeFile(ctx, "ws", "v", "pipe")
		if f != nil {
			f.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("FIFO: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("opening a FIFO blocked")
	}
	f, fi, err := m.Supply().OpenVolumeFile(ctx, "ws", "v", "x")
	if err != nil || fi.Size() != 1 {
		t.Fatalf("regular file: %v", err)
	}
	f.Close()
}
