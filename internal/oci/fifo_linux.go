package oci

import "syscall"

func mkfifo(p string, mode uint32) error { return syscall.Mkfifo(p, mode) }

// mkWhiteout records a deletion the way overlayfs reads it: a character
// device 0/0 (allowed without privileges since Linux 5.8).
func mkWhiteout(p string) error { return syscall.Mknod(p, syscall.S_IFCHR, 0) }

// markOpaque hides what lower layers have in a directory. Rootless overlay
// mounts (userxattr) read the user.* attribute.
func markOpaque(dir string) error {
	return syscall.Setxattr(dir, "user.overlay.opaque", []byte("y"), 0)
}
