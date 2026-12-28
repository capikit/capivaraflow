//go:build !linux

package container

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"

	"capivaraflow/internal/oci"
)

// InitArg is the hidden argument of the container init (Linux only).
const InitArg = "__container-init"

// InitMain is only meaningful on Linux.
func InitMain(string) {}

// Native is unavailable outside Linux.
type Native struct {
	Engine
	BeforePull func(ctx context.Context)
}

// LimitsNote is empty outside Linux.
func (*Native) LimitsNote() string { return "" }

// NewNative reports that the built-in engine needs Linux.
func NewNative(string, *slog.Logger) (*Native, error) {
	return nil, fmt.Errorf("%w: the built-in engine needs Linux", ErrUnsupported)
}

// Build needs the built-in engine.
func (*Native) Build(context.Context, BuildRequest) (BuildResult, error) {
	return BuildResult{}, fmt.Errorf("%w: building images needs Linux", ErrUnsupported)
}

// EnsureVolume needs the built-in engine.
func (*Native) EnsureVolume(string) (string, error) {
	return "", fmt.Errorf("%w: volumes need Linux", ErrUnsupported)
}

// VolumeDir needs the built-in engine.
func (*Native) VolumeDir(string) (string, error) { return "", ErrNotFound }

// OpenVolumeRoot needs the built-in engine.
func (*Native) OpenVolumeRoot(string, bool) (*os.Root, error) {
	return nil, fmt.Errorf("%w: volumes need Linux", ErrUnsupported)
}

// NetworkSubnet needs the built-in engine.
func (*Native) NetworkSubnet(string) string { return "" }

// ImageStore is nil outside Linux.
func (*Native) ImageStore() *oci.Store { return nil }

// VolumeRestorer needs the built-in engine.
type VolumeRestorer struct{}

// NewVolumeRestorer is nil outside Linux.
func NewVolumeRestorer() *VolumeRestorer { return nil }

// Move is never called: there is no restorer here.
func (*VolumeRestorer) Move(string, string) error { return ErrUnsupported }

// Unpack is never called: there is no restorer here.
func (*VolumeRestorer) Unpack(string, io.Reader) error { return ErrUnsupported }

// StopUsing has nothing to stop: only the built-in engine keeps volumes here.
func StopUsing(string, []string) ([]string, error) { return nil, nil }

// PackVolume is not available without the built-in engine.
func (n *Native) PackVolume(context.Context, string, io.Writer) error { return ErrUnsupported }

// PackLayer is not available without the built-in engine.
func (n *Native) PackLayer(context.Context, string, io.Writer) error { return ErrUnsupported }

// OpenImages needs the built-in engine.
func OpenImages(string) (*oci.Store, error) { return nil, ErrUnsupported }

// SetDefaultMemory does nothing outside Linux.
func (*Native) SetDefaultMemory(int64) {}

// DefaultMemoryMB is 0 outside Linux.
func (*Native) DefaultMemoryMB() int64 { return 0 }
