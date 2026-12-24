//go:build !linux

package cli

import "runtime/debug"

// limitMemory: only Linux bounds a process's memory; elsewhere the runtime
// is asked to stay under it.
func limitMemory(mb int) error {
	if mb > 0 {
		debug.SetMemoryLimit(int64(mb) << 20)
	}
	return nil
}
