//go:build linux

package container

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// After a restart under systemd the container's group is still there but its
// limits read "max": restore writes them again.
func TestCgroupRestoreWritesLimits(t *testing.T) {
	base := t.TempDir()
	id := "783ba02dc5e7003552888830a964d5b1"
	dir := filepath.Join(base, "c-"+id[:12])
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "memory.max"), []byte("max\n"), 0o644)
	cg := &cgroups{base: base, log: slog.New(slog.DiscardHandler)}
	if !cg.restore(id, os.Getpid(), Spec{MemoryMB: 5000, CPUs: 1.5}) {
		t.Fatal("restore failed")
	}
	for file, want := range map[string]string{"memory.max": "5242880000", "memory.swap.max": "0", "cpu.max": "150000 100000", "pids.max": "4096"} {
		b, _ := os.ReadFile(filepath.Join(dir, file))
		if strings.TrimSpace(string(b)) != want {
			t.Errorf("%s = %q, want %q", file, b, want)
		}
	}
	// A container without a limit gets the server's default (and keeps its
	// swap); without a default, all the memory.
	_ = os.WriteFile(filepath.Join(dir, "memory.swap.max"), []byte("max"), 0o644)
	for def, want := range map[int64]string{2048: "2147483648", 0: "max"} {
		cg.defaultMemMB = def
		cg.limit(dir, Spec{})
		b, _ := os.ReadFile(filepath.Join(dir, "memory.max"))
		sw, _ := os.ReadFile(filepath.Join(dir, "memory.swap.max"))
		if string(b) != want || string(sw) != "max" {
			t.Errorf("default %d: memory.max = %q (want %q), swap %q", def, b, want, sw)
		}
	}
	if (&cgroups{}).restore(id, 1, Spec{MemoryMB: 1}) {
		t.Error("restore without cgroups should report false")
	}
}
