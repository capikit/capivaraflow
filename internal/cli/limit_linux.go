package cli

import (
	"bytes"
	"fmt"
	"os"
	"runtime/debug"

	"golang.org/x/sys/unix"
)

// limitMemory bounds what this process may take on top of what it has
// already. Past it the kernel gives it
// no more and the process ends; when the whole machine runs out, it is the
// one the kernel ends first.
func limitMemory(mb int) error {
	_ = os.WriteFile("/proc/self/oom_score_adj", []byte("1000"), 0o644)
	if mb <= 0 {
		return nil
	}
	n := int64(mb) << 20
	debug.SetMemoryLimit(n / 10 * 8) // collect harder before reaching it
	// RLIMIT_DATA counts the memory the process may write to (its threads'
	// stacks too, used or not), not the address space the Go runtime sets
	// aside.
	status, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return err
	}
	var now int64
	_, line, _ := bytes.Cut(status, []byte("VmData:"))
	if _, err := fmt.Sscan(string(line), &now); err != nil {
		return fmt.Errorf("reading the memory in use: %w", err)
	}
	n += now << 10
	return unix.Setrlimit(unix.RLIMIT_DATA, &unix.Rlimit{Cur: uint64(n), Max: uint64(n)})
}
