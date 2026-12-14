//go:build linux && (amd64 || arm64)

package container

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/unix"
)

// The seccomp filter refuses what software in a container has no use for and
// what has been the way out of containers or into the kernel: mounting and
// namespaces, kernel modules and kexec, BPF and perf, keyrings, io_uring,
// userfaultfd, other processes' memory, the clock, swap and reboot. Refused
// calls fail with EPERM, as if a capability were missing, so programs handle
// it. Everything else is allowed: a list of what is refused keeps unusual
// software working where a list of what is allowed would break it.
var deniedSyscalls = append([]uintptr{
	// file systems and namespaces
	unix.SYS_MOUNT, unix.SYS_UMOUNT2, unix.SYS_PIVOT_ROOT, unix.SYS_FSOPEN, unix.SYS_FSCONFIG,
	unix.SYS_FSMOUNT, unix.SYS_FSPICK, unix.SYS_MOVE_MOUNT, unix.SYS_OPEN_TREE,
	unix.SYS_MOUNT_SETATTR, unix.SYS_SETNS, unix.SYS_UNSHARE, unix.SYS_SETHOSTNAME,
	unix.SYS_SETDOMAINNAME, unix.SYS_OPEN_BY_HANDLE_AT,
	// the kernel itself
	unix.SYS_KEXEC_LOAD, unix.SYS_KEXEC_FILE_LOAD, unix.SYS_INIT_MODULE, unix.SYS_FINIT_MODULE,
	unix.SYS_DELETE_MODULE, unix.SYS_REBOOT, unix.SYS_SWAPON, unix.SYS_SWAPOFF, unix.SYS_ACCT,
	unix.SYS_SYSLOG, unix.SYS_QUOTACTL, unix.SYS_QUOTACTL_FD, unix.SYS_LOOKUP_DCOOKIE,
	unix.SYS_BPF, unix.SYS_PERF_EVENT_OPEN, unix.SYS_FANOTIFY_INIT, unix.SYS_USERFAULTFD,
	unix.SYS_KEYCTL, unix.SYS_ADD_KEY, unix.SYS_REQUEST_KEY,
	unix.SYS_IO_URING_SETUP, unix.SYS_IO_URING_ENTER, unix.SYS_IO_URING_REGISTER,
	unix.SYS_SETTIMEOFDAY, unix.SYS_CLOCK_SETTIME, unix.SYS_VHANGUP,
	// other processes
	unix.SYS_KCMP, unix.SYS_PROCESS_VM_READV, unix.SYS_PROCESS_VM_WRITEV,
	unix.SYS_PIDFD_GETFD, unix.SYS_PROCESS_MADVISE,
}, archDeniedSyscalls...)

// nsFlags are clone flags that create namespaces: CLONE_NEWNS, NEWCGROUP,
// NEWUTS, NEWIPC, NEWUSER, NEWPID and NEWNET. Threads and forks stay allowed.
const nsFlags = unix.CLONE_NEWNS | unix.CLONE_NEWCGROUP | unix.CLONE_NEWUTS | unix.CLONE_NEWIPC |
	unix.CLONE_NEWUSER | unix.CLONE_NEWPID | unix.CLONE_NEWNET

// Offsets in struct seccomp_data.
const (
	offNr   = 0
	offArch = 4
	offArg0 = 16 // the low half on little-endian machines
)

// seccompFilter assembles the classic BPF program. Jumps are relative and
// short (up to 255 instructions), so the denied calls jump forward to shared
// return instructions at the end.
func seccompFilter() []unix.SockFilter {
	stmt := func(code uint16, k uint32) unix.SockFilter { return unix.SockFilter{Code: code, K: k} }
	var prog []unix.SockFilter
	type jump struct {
		at     int
		target string
		false_ bool
	}
	var jumps []jump
	jeq := func(k uint32, target string) {
		jumps = append(jumps, jump{at: len(prog), target: target})
		prog = append(prog, stmt(unix.BPF_JMP|unix.BPF_JEQ|unix.BPF_K, k))
	}

	// Calls from another ABI (32-bit, x32) have other numbers: refuse them.
	prog = append(prog, stmt(unix.BPF_LD|unix.BPF_W|unix.BPF_ABS, offArch))
	jumps = append(jumps, jump{at: len(prog), target: "deny", false_: true})
	prog = append(prog, stmt(unix.BPF_JMP|unix.BPF_JEQ|unix.BPF_K, auditArch))
	prog = append(prog, stmt(unix.BPF_LD|unix.BPF_W|unix.BPF_ABS, offNr))
	if x32Bit != 0 {
		jumps = append(jumps, jump{at: len(prog), target: "deny"})
		prog = append(prog, stmt(unix.BPF_JMP|unix.BPF_JGE|unix.BPF_K, x32Bit))
	}
	for _, nr := range deniedSyscalls {
		jeq(uint32(nr), "deny")
	}
	// clone3 passes its flags in memory a filter cannot read: say it does
	// not exist, and the C library falls back to clone, whose flags it can.
	jeq(unix.SYS_CLONE3, "enosys")
	jeq(unix.SYS_CLONE, "clone")
	prog = append(prog, stmt(unix.BPF_RET|unix.BPF_K, unix.SECCOMP_RET_ALLOW))

	labels := map[string]int{}
	labels["clone"] = len(prog)
	prog = append(prog, stmt(unix.BPF_LD|unix.BPF_W|unix.BPF_ABS, offArg0))
	jumps = append(jumps, jump{at: len(prog), target: "deny"})
	prog = append(prog, stmt(unix.BPF_JMP|unix.BPF_JSET|unix.BPF_K, nsFlags))
	prog = append(prog, stmt(unix.BPF_RET|unix.BPF_K, unix.SECCOMP_RET_ALLOW))
	labels["deny"] = len(prog)
	prog = append(prog, stmt(unix.BPF_RET|unix.BPF_K, unix.SECCOMP_RET_ERRNO|uint32(unix.EPERM)))
	labels["enosys"] = len(prog)
	prog = append(prog, stmt(unix.BPF_RET|unix.BPF_K, unix.SECCOMP_RET_ERRNO|uint32(unix.ENOSYS)))

	for _, j := range jumps {
		off := labels[j.target] - j.at - 1
		if off < 0 || off > 255 {
			panic(fmt.Sprintf("seccomp: jump of %d", off))
		}
		if j.false_ {
			prog[j.at].Jf = uint8(off)
		} else {
			prog[j.at].Jt = uint8(off)
		}
	}
	return prog
}

// applySeccomp installs the filter on every thread of init (Go runs several);
// the processes init starts inherit it and cannot remove it.
func applySeccomp() error {
	prog := seccompFilter()
	fprog := unix.SockFprog{Len: uint16(len(prog)), Filter: &prog[0]}
	_, _, errno := unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_SET_MODE_FILTER,
		unix.SECCOMP_FILTER_FLAG_TSYNC, uintptr(unsafe.Pointer(&fprog)))
	if errno != 0 {
		return fmt.Errorf("seccomp filter: %w", errno)
	}
	return nil
}
