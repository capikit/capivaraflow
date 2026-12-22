package container

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// The default memory limit: what a container that sets none may use. Without
// it one container that leaks takes the whole machine, and the server that
// would notice and restart it goes down with it. It is a net, not a budget:
// "auto" leaves the server and the system a reserve and gives a container
// the rest, so nothing that ran before stops fitting.

// DefaultMemory resolves the containers.default_memory_mb setting against
// the machine's memory (totalMB; 0 when it is not known): "auto", "off"
// (or 0) or a number of megabytes.
func DefaultMemory(setting string, totalMB int64) (int64, error) {
	switch s := strings.ToLower(strings.TrimSpace(setting)); s {
	case "", "auto":
		return autoMemory(totalMB), nil
	case "off", "0", "none":
		return 0, nil
	default:
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("containers.default_memory_mb must be auto, off or a number of megabytes (got %q)", setting)
		}
		return n, nil
	}
}

// autoMemory keeps the larger of 512 MB and 15% of the machine for the
// server and the system; on a machine too small for that, half of it.
func autoMemory(totalMB int64) int64 {
	if totalMB <= 0 {
		return 0
	}
	reserve := max(totalMB*15/100, 512)
	if totalMB-reserve < totalMB/2 {
		return totalMB / 2
	}
	return totalMB - reserve
}

// MachineMemoryMB reads the machine's memory (0 when it cannot be read).
func MachineMemoryMB() int64 { return memTotalMB("/proc/meminfo") }

func memTotalMB(file string) int64 {
	f, err := os.Open(file)
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && fields[0] == "MemTotal:" {
			kb, _ := strconv.ParseInt(fields[1], 10, 64)
			return kb / 1024
		}
	}
	return 0
}
