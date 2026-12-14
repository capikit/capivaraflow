//go:build linux

package container

import "golang.org/x/sys/unix"

const auditArch = unix.AUDIT_ARCH_AARCH64

const x32Bit = 0

var archDeniedSyscalls = []uintptr{unix.SYS_NFSSERVCTL}
