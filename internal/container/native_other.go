//go:build !linux

package container

import (
	"fmt"
	"log/slog"
)

// InitArg is the hidden argument of the container init (Linux only).
const InitArg = "__container-init"

// InitMain is only meaningful on Linux.
func InitMain(string) {}

// Native is unavailable outside Linux.
type Native struct{ Engine }

// LimitsNote is empty outside Linux.
func (*Native) LimitsNote() string { return "" }

// NewNative reports that the built-in engine needs Linux.
func NewNative(string, *slog.Logger) (*Native, error) {
	return nil, fmt.Errorf("%w: the built-in engine needs Linux", ErrUnsupported)
}
