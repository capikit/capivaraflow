package container

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// A container's root can do a lot inside its user namespace: mount file
// systems, create more namespaces, load BPF, read kernel internals in /proc.
// Little of it is needed to run software, and every piece is kernel attack
// surface. Before the workload starts, init narrows it the way established
// runtimes do by default: kernel files in /proc and /sys are hidden or made
// read-only, the capabilities kept are the usual set for containers, and a
// seccomp filter refuses the system calls software inside one has no use for.
// init has finished mounting by then, so it gives these up too.

// maskedPaths are hidden: files behind /dev/null, folders behind an empty
// read-only tmpfs. They expose kernel memory, keys, timers and hardware.
var maskedPaths = []string{
	"/proc/acpi", "/proc/asound", "/proc/interrupts", "/proc/kcore", "/proc/keys",
	"/proc/latency_stats", "/proc/sched_debug", "/proc/scsi", "/proc/timer_list",
	"/proc/timer_stats", "/sys/devices/virtual/powercap", "/sys/firmware",
}

// readonlyPaths change kernel settings when written.
var readonlyPaths = []string{"/proc/bus", "/proc/fs", "/proc/irq", "/proc/sys", "/proc/sysrq-trigger"}

// keptCaps are the capabilities processes in a container may have: enough to
// install packages, change owners, switch users and bind low ports.
var keptCaps = map[int]bool{
	unix.CAP_CHOWN: true, unix.CAP_DAC_OVERRIDE: true, unix.CAP_FOWNER: true,
	unix.CAP_FSETID: true, unix.CAP_KILL: true, unix.CAP_SETGID: true,
	unix.CAP_SETUID: true, unix.CAP_SETPCAP: true, unix.CAP_NET_BIND_SERVICE: true,
	unix.CAP_NET_RAW: true, unix.CAP_SYS_CHROOT: true, unix.CAP_MKNOD: true,
	unix.CAP_AUDIT_WRITE: true, unix.CAP_SETFCAP: true,
}

// harden runs in init after pivot_root and before the workload. Hiding paths
// and dropping capabilities must work; the seccomp filter is reported by the
// caller when the kernel has none.
func harden() (seccompErr error, err error) {
	if err := maskPaths(maskedPaths); err != nil {
		return nil, err
	}
	for _, p := range readonlyPaths {
		if err := bindReadonly(p); err != nil {
			return nil, fmt.Errorf("read-only %s: %w", p, err)
		}
	}
	if err := dropCaps(); err != nil {
		return nil, err
	}
	return applySeccomp(), nil
}

func maskPaths(paths []string) error {
	var null unix.Stat_t
	// Hide behind the real /dev/null only, never a file the image put there.
	if err := unix.Stat("/dev/null", &null); err != nil || null.Mode&unix.S_IFMT != unix.S_IFCHR || null.Rdev != unix.Mkdev(1, 3) {
		return errors.New("mask paths: /dev/null is not the null device")
	}
	for _, p := range paths {
		var st unix.Stat_t
		if err := unix.Lstat(p, &st); err != nil {
			continue // not on this kernel
		}
		var err error
		if st.Mode&unix.S_IFMT == unix.S_IFDIR {
			err = unix.Mount("tmpfs", p, "tmpfs", unix.MS_RDONLY|unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOEXEC, "size=0")
		} else {
			err = unix.Mount("/dev/null", p, "", unix.MS_BIND, "")
		}
		if err != nil && !errors.Is(err, unix.ENOENT) {
			return fmt.Errorf("mask %s: %w", p, err)
		}
	}
	return nil
}

// bindReadonly makes path read-only by binding it onto itself. In a user
// namespace the remount must keep nosuid, nodev and noexec where the kernel
// locked them, so they are read back first.
func bindReadonly(path string) error {
	if err := unix.Mount(path, path, "", unix.MS_BIND|unix.MS_REC, ""); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return nil
		}
		return err
	}
	return remountReadonly(path)
}

// bindAtReadonly binds src read-only at target.
func bindAtReadonly(src, target string) error {
	if err := unix.Mount(src, target, "", unix.MS_BIND|unix.MS_REC, ""); err != nil {
		return err
	}
	return remountReadonly(target)
}

func remountReadonly(path string) error {
	var s unix.Statfs_t
	if err := unix.Statfs(path, &s); err != nil {
		return err
	}
	keep := uintptr(s.Flags) & (unix.MS_NOSUID | unix.MS_NODEV | unix.MS_NOEXEC)
	return unix.Mount("", path, "", keep|unix.MS_BIND|unix.MS_REMOUNT|unix.MS_RDONLY, "")
}

// dropCaps removes every capability but keptCaps from the bounding set:
// programs init starts can never get them, even as root or from file
// capabilities. init keeps its own until it exits.
func dropCaps() error {
	last := unix.CAP_LAST_CAP
	if raw, err := os.ReadFile("/proc/sys/kernel/cap_last_cap"); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil {
			last = n
		}
	}
	for c := 0; c <= last; c++ {
		if keptCaps[c] {
			continue
		}
		if err := unix.Prctl(unix.PR_CAPBSET_DROP, uintptr(c), 0, 0, 0); err != nil && !errors.Is(err, unix.EINVAL) {
			return fmt.Errorf("drop capability %d: %w", c, err)
		}
	}
	return nil
}
