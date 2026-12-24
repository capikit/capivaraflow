package container

import (
	"runtime"

	specs "github.com/opencontainers/runtime-spec/specs-go"
	"golang.org/x/sys/unix"
)

// A container's root can do a lot inside its user namespace: mount file
// systems, create more namespaces, load BPF, read kernel internals in /proc.
// Little of it is needed to run software, and every piece is kernel attack
// surface. These lists say what runc takes away before the program starts.

// maskedPaths are hidden: they expose kernel memory, keys, timers and
// hardware.
var maskedPaths = []string{
	"/proc/acpi", "/proc/asound", "/proc/interrupts", "/proc/kcore", "/proc/keys",
	"/proc/latency_stats", "/proc/sched_debug", "/proc/scsi", "/proc/timer_list",
	"/proc/timer_stats", "/sys/devices/virtual/powercap", "/sys/firmware",
}

// readonlyPaths change kernel settings when written.
var readonlyPaths = []string{"/proc/bus", "/proc/fs", "/proc/irq", "/proc/sys", "/proc/sysrq-trigger"}

// keptCaps are the capabilities processes in a container may have: enough to
// install packages, change owners, switch users and bind low ports.
var keptCaps = []string{
	"CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_FOWNER", "CAP_FSETID", "CAP_KILL", "CAP_SETGID", "CAP_SETUID",
	"CAP_SETPCAP", "CAP_NET_BIND_SERVICE", "CAP_NET_RAW", "CAP_SYS_CHROOT", "CAP_MKNOD", "CAP_AUDIT_WRITE", "CAP_SETFCAP",
}

// deniedSyscalls is what software in a container has no use for and what has
// been the way out of containers or into the kernel: mounting and
// namespaces, kernel modules and kexec, BPF and perf, keyrings, io_uring,
// userfaultfd, other processes' memory, the clock, swap and reboot. Refused
// calls fail with EPERM, as if a capability were missing, so programs handle
// it. Everything else is allowed: a list of what is refused keeps unusual
// software working where a list of what is allowed would break it. runc
// leaves out the names a machine does not have.
var deniedSyscalls = []string{
	// file systems and namespaces
	"mount", "umount", "umount2", "pivot_root", "fsopen", "fsconfig", "fsmount", "fspick", "move_mount",
	"open_tree", "open_tree_attr", "mount_setattr", "setns", "unshare", "sethostname", "setdomainname", "open_by_handle_at",
	// the kernel itself
	"kexec_load", "kexec_file_load", "init_module", "finit_module", "delete_module", "reboot", "swapon",
	"swapoff", "acct", "syslog", "quotactl", "quotactl_fd", "lookup_dcookie", "bpf", "perf_event_open",
	"fanotify_init", "userfaultfd", "keyctl", "add_key", "request_key", "io_uring_setup", "io_uring_enter",
	"io_uring_register", "settimeofday", "clock_settime", "vhangup", "nfsservctl",
	// other processes
	"kcmp", "process_vm_readv", "process_vm_writev", "pidfd_getfd", "process_madvise",
	// old calls of amd64
	"iopl", "ioperm", "uselib", "_sysctl", "ustat", "sysfs", "create_module", "get_kernel_syms", "query_module", "afs_syscall",
}

// nsFlags are clone flags that create namespaces. Threads and forks stay
// allowed.
const nsFlags = unix.CLONE_NEWNS | unix.CLONE_NEWCGROUP | unix.CLONE_NEWUTS | unix.CLONE_NEWIPC |
	unix.CLONE_NEWUSER | unix.CLONE_NEWPID | unix.CLONE_NEWNET

// seccompRules is the system call filter.
func seccompRules() *specs.LinuxSeccomp {
	eperm, enosys := uint(unix.EPERM), uint(unix.ENOSYS)
	arch := map[string]specs.Arch{"amd64": specs.ArchX86_64, "arm64": specs.ArchAARCH64}[runtime.GOARCH]
	rules := []specs.LinuxSyscall{
		{Names: deniedSyscalls, Action: specs.ActErrno, ErrnoRet: &eperm},
		// clone3 passes its flags in memory a filter cannot read: say it does
		// not exist, and the C library falls back to clone, whose flags it can.
		{Names: []string{"clone3"}, Action: specs.ActErrno, ErrnoRet: &enosys},
	}
	// One rule per flag: a rule matches when all of the bits it names are set.
	for bit := uint64(1); bit <= nsFlags; bit <<= 1 {
		if nsFlags&bit != 0 {
			rules = append(rules, specs.LinuxSyscall{Names: []string{"clone"}, Action: specs.ActErrno, ErrnoRet: &eperm,
				Args: []specs.LinuxSeccompArg{{Index: 0, Value: bit, ValueTwo: bit, Op: specs.OpMaskedEqual}}})
		}
	}
	return &specs.LinuxSeccomp{DefaultAction: specs.ActAllow, Architectures: []specs.Arch{arch}, Syscalls: rules}
}
