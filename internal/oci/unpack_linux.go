package oci

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Overlay attributes. Containers mount their layers with userxattr (they
// run in a user namespace, where trusted.* cannot be read), so layers carry
// the user.* forms.
const (
	xattrOpaque   = "user.overlay.opaque"
	xattrWhiteout = "user.overlay.whiteout"
)

func mkfifo(p string, mode uint32) error { return syscall.Mkfifo(p, mode) }

// mkWhiteout records a deletion the way overlayfs reads it: a character
// device 0/0, which needs no privilege since Linux 5.8. Where mknod is
// refused (a seccomp filter, an LSM), it falls back to the other form
// overlayfs reads in lower layers since Linux 6.8: an empty regular file
// with the whiteout attribute, whose directory must then be marked (see
// markXWhiteouts). xattr reports that form.
func mkWhiteout(p string) (xattr bool, err error) {
	if !forceXWhiteout {
		err := unix.Mknod(p, unix.S_IFCHR, 0)
		if err == nil {
			return false, nil
		}
		if !errors.Is(err, unix.EPERM) && !errors.Is(err, unix.EACCES) && !errors.Is(err, unix.EOPNOTSUPP) {
			return false, err
		}
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false, err
	}
	f.Close()
	if err := unix.Lsetxattr(p, xattrWhiteout, []byte("y"), 0); err != nil {
		_ = os.Remove(p)
		return false, err
	}
	return true, nil
}

// forceXWhiteout makes mkWhiteout use the attribute form (tests).
var forceXWhiteout bool

// markOpaque hides what lower layers have in a directory.
func markOpaque(dir string) error { return unix.Lsetxattr(dir, xattrOpaque, []byte("y"), 0) }

// markXWhiteouts tells overlayfs that dir holds attribute whiteouts (it
// only looks for them in directories marked so).
func markXWhiteouts(dir string) error { return unix.Lsetxattr(dir, xattrOpaque, []byte("x"), 0) }

// IsWhiteout reports whether the layer entry p (with fi from Lstat) is an
// overlay whiteout in either form.
func IsWhiteout(p string, fi fs.FileInfo) bool {
	switch {
	case fi.Mode()&fs.ModeCharDevice != 0:
		st, ok := fi.Sys().(*syscall.Stat_t)
		return ok && st.Rdev == 0
	case fi.Mode().IsRegular() && fi.Size() == 0:
		_, err := unix.Lgetxattr(p, xattrWhiteout, nil)
		return err == nil
	}
	return false
}

// IsOpaque reports whether a layer's directory hides the lower layers' one
// (overlay.opaque "y"; "x" only marks attribute whiteouts).
func IsOpaque(dir string) bool {
	b := make([]byte, 4)
	n, err := unix.Lgetxattr(dir, xattrOpaque, b)
	return err == nil && n == 1 && b[0] == 'y'
}

// lutimes sets a symlink's own times.
func lutimes(p string, t time.Time) error {
	ts := unix.NsecToTimespec(t.UnixNano())
	return unix.UtimesNanoAt(unix.AT_FDCWD, p, []unix.Timespec{ts, ts}, unix.AT_SYMLINK_NOFOLLOW)
}

func setxattr(p, name string, v []byte) error { return unix.Lsetxattr(p, name, v, 0) }

// xattrs reads the extended attributes of p (a link's own).
func xattrs(p string) map[string]string {
	list := make([]byte, 64<<10)
	n, err := unix.Llistxattr(p, list)
	if err != nil {
		return nil
	}
	out := map[string]string{}
	for _, name := range strings.Split(strings.TrimRight(string(list[:n]), "\x00"), "\x00") {
		value := make([]byte, 64<<10)
		if n, err := unix.Lgetxattr(p, name, value); err == nil && name != "" {
			out[name] = string(value[:n])
		}
	}
	return out
}

// fileID tells files apart: two names with the same one are the same file.
type fileID struct{ dev, inode uint64 }

// fileIDOf also says whether the file has more than one name.
func fileIDOf(info fs.FileInfo) (id fileID, several bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileID{}, false
	}
	return fileID{uint64(st.Dev), st.Ino}, st.Nlink > 1 //nolint:unconvert // Dev is 32 bits on some systems
}
