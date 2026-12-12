//go:build unix

package update

import "syscall"

const syscallNoFollow = syscall.O_NOFOLLOW
