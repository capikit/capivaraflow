package infra

import (
	"context"
	"encoding/json"
	"math"

	"capivaraflow/internal/container"
	"capivaraflow/internal/infra/resource"
)

// volumeLimits are the size limits of every workspace's volumes, by the
// engine's name for each.
func (m *Manager) volumeLimits(ctx context.Context) (map[string]container.VolumeLimit, error) {
	rows, err := m.Store.InfraResourcesOfKind(ctx, "volume")
	if err != nil {
		return nil, err
	}
	out := map[string]container.VolumeLimit{}
	for _, r := range rows {
		var spec resource.VolumeSpec
		if json.Unmarshal(r.Spec, &spec) == nil && spec.SizeMB > 0 {
			out[r.Ref] = container.VolumeLimit{Name: r.Name, SizeMB: spec.SizeMB}
		}
	}
	return out, nil
}

// StartVolumeLimits has the engine hold the volumes to their size until ctx
// ends (the built-in engine; Docker keeps its volumes out of reach).
func (m *Manager) StartVolumeLimits(ctx context.Context) {
	if vl, ok := m.Engine.(container.VolumeLimiter); ok {
		vl.KeepVolumeLimits(ctx, m.volumeLimits)
	}
}

// volumeRoom is how many bytes a volume still takes.
func (m *Manager) volumeRoom(ctx context.Context, ws, name string) (int64, error) {
	const noLimit = math.MaxInt64 - 1
	r, err := m.row(ctx, ws, "volume", name)
	if err != nil {
		return 0, err
	}
	var spec resource.VolumeSpec
	if err := json.Unmarshal(r.Spec, &spec); err != nil || spec.SizeMB <= 0 {
		return noLimit, nil
	}
	vs, ok := m.Engine.(container.VolumeStore)
	if !ok {
		return noLimit, nil
	}
	list, err := vs.Volumes(ctx)
	if err != nil {
		return 0, err
	}
	for _, v := range list {
		if v.Name == r.Ref {
			return max(0, int64((float64(spec.SizeMB)-max(v.SizeMB, 0))*(1<<20))), nil
		}
	}
	return spec.SizeMB << 20, nil
}
