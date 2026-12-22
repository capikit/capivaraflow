package container

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultMemory(t *testing.T) {
	for _, c := range []struct {
		setting string
		total   int64
		want    int64
	}{
		{"auto", 8192, 8192 - 1228}, // 15% is more than 512
		{"", 2048, 1536},            // 512 is more than 15%
		{"auto", 768, 384},          // too small for the reserve: half
		{"auto", 0, 0},              // unknown machine: no default
		{"off", 8192, 0},
		{"0", 8192, 0},
		{" 1024 ", 8192, 1024},
	} {
		got, err := DefaultMemory(c.setting, c.total)
		if err != nil || got != c.want {
			t.Errorf("DefaultMemory(%q, %d) = %d, %v; want %d", c.setting, c.total, got, err, c.want)
		}
	}
	for _, bad := range []string{"lots", "-5", "1.5"} {
		if _, err := DefaultMemory(bad, 8192); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestMachineMemory(t *testing.T) {
	f := filepath.Join(t.TempDir(), "meminfo")
	if err := os.WriteFile(f, []byte("MemFree: 10 kB\nMemTotal:       8388608 kB\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := memTotalMB(f); got != 8192 {
		t.Fatalf("got %d", got)
	}
	if memTotalMB(filepath.Join(t.TempDir(), "none")) != 0 || memTotalMB(os.DevNull) != 0 {
		t.Fatal("a missing or empty file should give 0")
	}
}
