package container

import (
	"context"
	"errors"
)

// ErrVolumeFull: a volume holds more than its limit, so nothing that writes
// to it runs.
var ErrVolumeFull = errors.New("the volume is full")

// VolumeLimit is the most a named volume may hold.
type VolumeLimit struct {
	Name   string // as its owner knows it
	SizeMB int64
}

// VolumeLimiter is implemented by engines that hold volumes to a limit (the
// built-in one).
type VolumeLimiter interface {
	// KeepVolumeLimits watches the volumes limits returns (by the engine's
	// name for them) until ctx ends.
	KeepVolumeLimits(ctx context.Context, limits func(context.Context) (map[string]VolumeLimit, error))
	VolumesFull(ctx context.Context, s Spec) error
}
