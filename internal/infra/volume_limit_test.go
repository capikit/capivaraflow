package infra

import (
	"context"
	"strings"
	"testing"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
)

type limitedEngine struct {
	volumeEngine
	sizes  []container.VolumeInfo
	limits func(context.Context) (map[string]container.VolumeLimit, error)
}

func (e *limitedEngine) Volumes(context.Context) ([]container.VolumeInfo, error) { return e.sizes, nil }
func (e *limitedEngine) RemoveVolume(context.Context, string) error              { return nil }
func (e *limitedEngine) VolumesFull(context.Context, container.Spec) error       { return nil }
func (e *limitedEngine) KeepVolumeLimits(_ context.Context, f func(context.Context) (map[string]container.VolumeLimit, error)) {
	e.limits = f
}

// The engine is told each volume's size, and an upload must fit in what is
// left of it.
func TestVolumeSizeLimits(t *testing.T) {
	m, _ := volumeSetup(t)
	ctx := context.Background()
	e := &limitedEngine{volumeEngine: m.Engine.(volumeEngine)}
	m.Engine = e
	if _, err := m.Edit(ctx, "ws", "volume", "v", resource.Object{Spec: map[string]any{"sizeMb": 1}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	m.Supply().StartVolumeLimits(ctx)
	disk := domain.VolumeDisk("ws", "v")
	got, err := e.limits(ctx)
	if err != nil || len(got) != 1 || got[disk] != (container.VolumeLimit{Name: "v", SizeMB: 1}) {
		t.Fatalf("%v, %v", got, err)
	}
	put := func(vol string, n int) error {
		_, err := m.Supply().WriteVolumeFile(ctx, "ws", vol, "a.bin", strings.NewReader(strings.Repeat("x", n)))
		return err
	}
	if err := put("v", 1<<20); err != nil {
		t.Errorf("one that just fits: %v", err)
	}
	e.sizes = []container.VolumeInfo{{Name: disk, SizeMB: 0.5}}
	if err := put("v", 600<<10); err == nil || !strings.Contains(err.Error(), "does not fit") {
		t.Errorf("one that does not fit: %v", err)
	}
	if err := put("assets", 2<<20); err != nil {
		t.Errorf("a volume with no limit: %v", err)
	}
}
