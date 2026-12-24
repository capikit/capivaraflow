// Package signals reads and names the Linux signals a container is stopped
// with (an image's STOPSIGNAL, a container's stop signal). It has no
// dependencies, so image builds and the engines share it.
package signals

import (
	"fmt"
	"strconv"
	"strings"
	"syscall"
)

// Linux numbers, the same on amd64 and arm64. Containers only run on Linux,
// so they are spelled out rather than taken from the build platform.
var byName = map[string]int{
	"HUP": 1, "INT": 2, "QUIT": 3, "ILL": 4, "TRAP": 5, "ABRT": 6, "IOT": 6, "BUS": 7,
	"FPE": 8, "KILL": 9, "USR1": 10, "SEGV": 11, "USR2": 12, "PIPE": 13, "ALRM": 14,
	"TERM": 15, "STKFLT": 16, "CHLD": 17, "CLD": 17, "CONT": 18, "STOP": 19, "TSTP": 20,
	"TTIN": 21, "TTOU": 22, "URG": 23, "XCPU": 24, "XFSZ": 25, "VTALRM": 26, "PROF": 27,
	"WINCH": 28, "IO": 29, "POLL": 29, "PWR": 30, "SYS": 31,
}

// names is the preferred name of each number below the real-time range.
var names = map[int]string{}

func init() {
	for n, v := range byName {
		switch n {
		case "IOT", "CLD", "POLL": // aliases
			continue
		}
		names[v] = n
	}
}

const (
	// RTMin is the first real-time signal programs may use: the kernel's 32
	// and 33 are kept by the C library's threads, so SIGRTMIN is 34 as
	// userspace sees it (systemd's SIGRTMIN+3 is 37).
	RTMin = 34
	// RTMax is the last signal number.
	RTMax = 64
)

// Default is what a container is stopped with when its image and spec name
// no signal.
const Default = syscall.Signal(15) // SIGTERM

// Parse reads a signal given as a name ("SIGQUIT", "quit", "SIGRTMIN+3") or
// a number ("3"). Signal 0 and numbers past RTMax are refused.
func Parse(s string) (syscall.Signal, error) {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return 0, fmt.Errorf("empty signal")
	}
	if n, err := strconv.Atoi(raw); err == nil {
		if n < 1 || n > RTMax {
			return 0, fmt.Errorf("signal %d is out of range (1 to %d)", n, RTMax)
		}
		return syscall.Signal(n), nil
	}
	name := strings.TrimPrefix(strings.ToUpper(raw), "SIG")
	if n, ok := byName[name]; ok {
		return syscall.Signal(n), nil
	}
	if n, ok := realtime(name); ok {
		return syscall.Signal(n), nil
	}
	return 0, fmt.Errorf("unknown signal %q", s)
}

// realtime reads RTMIN, RTMIN+n, RTMAX and RTMAX-n.
func realtime(name string) (int, bool) {
	base, sign, rest := 0, 1, ""
	switch {
	case strings.HasPrefix(name, "RTMIN"):
		base, rest = RTMin, strings.TrimPrefix(name, "RTMIN")
	case strings.HasPrefix(name, "RTMAX"):
		base, sign, rest = RTMax, -1, strings.TrimPrefix(name, "RTMAX")
	default:
		return 0, false
	}
	off := 0
	if rest != "" {
		want := "+"
		if sign < 0 {
			want = "-"
		}
		if !strings.HasPrefix(rest, want) {
			return 0, false
		}
		v, err := strconv.Atoi(rest[1:])
		if err != nil || v < 0 {
			return 0, false
		}
		off = v
	}
	n := base + sign*off
	if n < RTMin || n > RTMax {
		return 0, false
	}
	return n, true
}

// Name is the usual name of a signal ("SIGQUIT", "SIGRTMIN+3"), or its
// number when it has none.
func Name(sig syscall.Signal) string {
	n := int(sig)
	if s, ok := names[n]; ok {
		return "SIG" + s
	}
	if n >= RTMin && n <= RTMax {
		if n == RTMin {
			return "SIGRTMIN"
		}
		return "SIGRTMIN+" + strconv.Itoa(n-RTMin)
	}
	return strconv.Itoa(n)
}

// Normalize parses s and returns its usual name ("quit" becomes "SIGQUIT").
func Normalize(s string) (string, error) {
	sig, err := Parse(s)
	if err != nil {
		return "", err
	}
	return Name(sig), nil
}
