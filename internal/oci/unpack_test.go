//go:build linux

package oci

import (
	"archive/tar"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// hent is one tar entry with a full header.
type hent struct {
	h    tar.Header
	body string
}

func reg(name, body string, mode int64) hent {
	return hent{h: tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: mode, Size: int64(len(body))}, body: body}
}
func dirE(name string, mode int64) hent {
	return hent{h: tar.Header{Name: name, Typeflag: tar.TypeDir, Mode: mode}}
}
func wh(name string) hent { return reg(name, "", 0o644) }
func linkE(name, target string, typ byte) hent {
	return hent{h: tar.Header{Name: name, Typeflag: typ, Linkname: target, Mode: 0o777}}
}

func tarH(t *testing.T, es ...hent) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, e := range es {
		h := e.h
		if h.Typeflag != tar.TypeReg {
			h.Size = 0
		}
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			tw.Write([]byte(e.body))
		}
	}
	tw.Close()
	return &b
}

// unpackStack unpacks layers bottom first, each into its own directory
// with the ones before it as lowers, and returns the directories top first.
func unpackStack(t *testing.T, chown bool, layers ...*bytes.Buffer) []string {
	t.Helper()
	base := t.TempDir()
	var lowers []string
	for i, l := range layers {
		dir := filepath.Join(base, string(rune('a'+i)))
		os.Mkdir(dir, 0o755)
		if err := ApplyDiff(dir, l, "", chown, lowers); err != nil {
			t.Fatalf("layer %d: %v", i, err)
		}
		lowers = append([]string{dir}, lowers...)
	}
	return lowers
}

func isCharWhiteout(t *testing.T, p string) {
	t.Helper()
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	st := fi.Sys().(*syscall.Stat_t)
	if fi.Mode()&fs.ModeCharDevice == 0 || st.Rdev != 0 || !IsWhiteout(p, fi) {
		t.Fatalf("%s is %v (rdev %d), want a 0/0 whiteout", p, fi.Mode(), st.Rdev)
	}
}

func xattr(p, name string) string {
	b := make([]byte, 64)
	n, err := unix.Lgetxattr(p, name, b)
	if err != nil {
		return ""
	}
	return string(b[:n])
}

// Whiteouts hide lower files; they never delete what the same layer wrote
// (a file stays, a directory becomes opaque); deleting inside a deleted
// directory ("rm -rf" layers) and writing into one both work.
func TestUnpackWhiteouts(t *testing.T) {
	lower := tarH(t, dirE("etc/", 0o750), reg("etc/a", "a", 0o644), reg("etc/b", "b", 0o644),
		dirE("foo/", 0o755), reg("foo/bar", "x", 0o644), dirE("gone/", 0o755), reg("gone/old", "o", 0o644))
	top := tarH(t,
		wh("etc/.wh.a"),
		reg("keep", "k", 0o644), wh(".wh.keep"),
		reg("d/x", "x", 0o644), wh(".wh.d"),
		wh(".wh.foo"), wh("foo/.wh.bar"),
		wh(".wh.gone"), reg("gone/new", "n", 0o644),
		wh("etc/.wh..wh.plnk"), reg(".wh..wh.plnk/123.4", "aufs", 0o644),
	)
	l := unpackStack(t, false, lower, top)[0]
	isCharWhiteout(t, filepath.Join(l, "etc/a"))
	// The directory made for the whiteout looks like the lower one.
	if fi, _ := os.Stat(filepath.Join(l, "etc")); fi.Mode().Perm() != 0o750 {
		t.Fatalf("etc mode %v, want the lower layer's 0750", fi.Mode().Perm())
	}
	if b, _ := os.ReadFile(filepath.Join(l, "keep")); string(b) != "k" {
		t.Fatal("a whiteout deleted a file of its own layer")
	}
	if b, _ := os.ReadFile(filepath.Join(l, "d/x")); string(b) != "x" || xattr(filepath.Join(l, "d"), xattrOpaque) != "y" {
		t.Fatal("a whiteout of a directory of its own layer should keep it and make it opaque")
	}
	isCharWhiteout(t, filepath.Join(l, "foo"))
	if xattr(filepath.Join(l, "gone"), xattrOpaque) != "y" {
		t.Fatal("a deleted directory written again must be opaque")
	}
	if b, _ := os.ReadFile(filepath.Join(l, "gone/new")); string(b) != "n" {
		t.Fatal("gone/new missing")
	}
	for _, p := range []string{".wh..wh.plnk", "etc/.wh.plnk", "etc/.wh..wh.plnk"} {
		if _, err := os.Lstat(filepath.Join(l, p)); err == nil {
			t.Fatalf("AUFS metadata %s was unpacked", p)
		}
	}
	for _, bad := range []string{".wh.", "etc/.wh..", "etc/.wh..."} {
		if err := ApplyDiff(t.TempDir(), tarH(t, wh(bad)), "", false, nil); err == nil {
			t.Fatalf("invalid whiteout %q accepted", bad)
		}
	}
}

// An opaque marker, before or after the directory's entries, marks it
// with the attribute the userxattr mount reads and keeps its new entries.
func TestUnpackOpaque(t *testing.T) {
	lower := tarH(t, dirE("var/", 0o755), reg("var/x", "x", 0o644), dirE("srv/", 0o755), reg("srv/x", "x", 0o644))
	top := tarH(t, wh("var/.wh..wh..opq"), reg("var/y", "y", 0o644), reg("srv/y", "y", 0o644), wh("srv/.wh..wh..opq"))
	ls := unpackStack(t, false, lower, top)
	for _, d := range []string{"var", "srv"} {
		if !IsOpaque(filepath.Join(ls[0], d)) {
			t.Fatalf("%s not opaque", d)
		}
		if _, err := os.Stat(filepath.Join(ls[0], d, "y")); err != nil {
			t.Fatalf("%s/y lost", d)
		}
		// Lookups through the stack stop at the opaque directory.
		if _, ok := lowerFile(ls, d+"/x"); ok {
			t.Fatalf("%s/x found below an opaque directory", d)
		}
	}
	if _, ok := lowerFile(ls[1:], "var/x"); !ok {
		t.Fatal("var/x not found in the lower layer")
	}
}

// Hard links: within the layer they share the file (a link to a symlink
// links the symlink); to a lower layer's file they get a copy, with the
// entry's mode; to a deleted or missing file, or outside the root, they fail.
func TestUnpackHardLinks(t *testing.T) {
	lower := tarH(t, dirE("bin/", 0o755), reg("bin/tool", "tool", 0o755), reg("bin/del", "d", 0o644))
	mid := tarH(t, wh("bin/.wh.del"))
	hl := linkE("bin/tool2", "bin/tool", tar.TypeLink)
	hl.h.Mode = 0o750
	top := tarH(t, reg("a", "A", 0o644), linkE("h", "a", tar.TypeLink),
		linkE("s", "/a", tar.TypeSymlink), linkE("hs", "s", tar.TypeLink), hl)
	ls := unpackStack(t, false, lower, mid, top)
	var sa, sh syscall.Stat_t
	syscall.Lstat(filepath.Join(ls[0], "a"), &sa)
	syscall.Lstat(filepath.Join(ls[0], "h"), &sh)
	if sa.Ino != sh.Ino || sh.Nlink != 2 {
		t.Fatal("h is not a hard link to a")
	}
	if target, err := os.Readlink(filepath.Join(ls[0], "hs")); err != nil || target != "/a" {
		t.Fatalf("hs should be the symlink itself: %q %v", target, err)
	}
	fi, err := os.Lstat(filepath.Join(ls[0], "bin/tool2"))
	if b, _ := os.ReadFile(filepath.Join(ls[0], "bin/tool2")); err != nil || string(b) != "tool" || fi.Mode().Perm() != 0o750 {
		t.Fatalf("link to a lower file: %q %v %v", b, fi, err)
	}
	for _, target := range []string{"bin/del", "nope", "../../../etc/passwd"} {
		dir := t.TempDir()
		err := ApplyDiff(dir, tarH(t, linkE("x", target, tar.TypeLink)), "", false, ls[1:])
		if err == nil {
			t.Fatalf("hard link to %s accepted", target)
		}
	}
}

// Modes (set-ID only when owners are kept, sticky always), times, absolute
// symlinks kept as written but confined while unpacking, devices left out
// without failing, FIFOs made, and only the allowed extended attributes.
func TestUnpackFileAttributes(t *testing.T) {
	when := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	suid := reg("bin/su", "su", 0o4755)
	suid.h.Uid, suid.h.Gid = os.Getuid(), os.Getgid() // chown works on our own files
	sgid := reg("bin/wall", "w", 0o2755)
	sgid.h.Uid, sgid.h.Gid = os.Getuid(), os.Getgid()
	tmp := dirE("tmp/", 0o1777)
	tmp.h.ModTime = when
	file := reg("etc/f", "f", 0o640)
	file.h.ModTime = when
	file.h.PAXRecords = map[string]string{
		"SCHILY.xattr.user.note":           "kept",
		"SCHILY.xattr.user.overlay.opaque": "y",
		"SCHILY.xattr.trusted.overlay.x":   "y",
	}
	abs := linkE("lib", "/usr/lib", tar.TypeSymlink)
	abs.h.ModTime = when
	dev := hent{h: tar.Header{Name: "dev/null", Typeflag: tar.TypeChar, Mode: 0o666, Devmajor: 1, Devminor: 3}}
	blk := hent{h: tar.Header{Name: "dev/sda", Typeflag: tar.TypeBlock, Mode: 0o660, Devmajor: 8}}
	fifo := hent{h: tar.Header{Name: "run/pipe", Typeflag: tar.TypeFifo, Mode: 0o600}}
	layer := func() *bytes.Buffer {
		return tarH(t, dirE("usr/", 0o755), dirE("usr/lib/", 0o755), abs,
			reg("lib/libx.so", "x", 0o644), linkE("etc/root", "/", tar.TypeSymlink), reg("etc/root/escape", "e", 0o644),
			suid, sgid, tmp, file, dev, blk, linkE("dev/null2", "dev/null", tar.TypeLink), fifo)
	}
	for _, chown := range []bool{false, true} {
		l := t.TempDir()
		if err := ApplyDiff(l, layer(), "", chown, nil); err != nil {
			t.Fatalf("chown=%v: %v", chown, err)
		}
		fi, _ := os.Stat(filepath.Join(l, "bin/su"))
		if got := fi.Mode()&fs.ModeSetuid != 0; got != chown {
			t.Fatalf("chown=%v: setuid=%v", chown, got)
		}
		fi, _ = os.Stat(filepath.Join(l, "bin/wall"))
		if got := fi.Mode()&fs.ModeSetgid != 0; got != chown {
			t.Fatalf("chown=%v: setgid=%v", chown, got)
		}
		fi, _ = os.Stat(filepath.Join(l, "tmp"))
		if fi.Mode()&fs.ModeSticky == 0 || fi.Mode().Perm() != 0o777 || !fi.ModTime().Equal(when) {
			t.Fatalf("tmp: %v %v", fi.Mode(), fi.ModTime())
		}
		fi, _ = os.Stat(filepath.Join(l, "etc/f"))
		if fi.Mode().Perm() != 0o640 || !fi.ModTime().Equal(when) {
			t.Fatalf("etc/f: %v %v", fi.Mode(), fi.ModTime())
		}
		if target, _ := os.Readlink(filepath.Join(l, "lib")); target != "/usr/lib" {
			t.Fatalf("absolute symlink rewritten to %q", target)
		}
		if fi, _ := os.Lstat(filepath.Join(l, "lib")); !fi.ModTime().Equal(when) {
			t.Fatalf("symlink time %v", fi.ModTime())
		}
		if b, _ := os.ReadFile(filepath.Join(l, "usr/lib/libx.so")); string(b) != "x" {
			t.Fatal("write through an absolute symlink did not land inside the layer")
		}
		if b, _ := os.ReadFile(filepath.Join(l, "escape")); string(b) != "e" {
			t.Fatal("symlink to / should resolve to the layer root")
		}
		for _, p := range []string{"dev/null", "dev/sda", "dev/null2"} {
			if _, err := os.Lstat(filepath.Join(l, p)); err == nil {
				t.Fatalf("device %s was made", p)
			}
		}
		if fi, err := os.Lstat(filepath.Join(l, "run/pipe")); err != nil || fi.Mode()&fs.ModeNamedPipe == 0 {
			t.Fatalf("fifo: %v %v", fi, err)
		}
		f := filepath.Join(l, "etc/f")
		if xattr(f, "user.note") != "kept" || xattr(f, "user.overlay.opaque") != "" {
			t.Fatalf("xattrs: note=%q overlay=%q", xattr(f, "user.note"), xattr(f, "user.overlay.opaque"))
		}
	}
}

// Where mknod is refused, deletions use overlayfs' attribute whiteouts:
// an empty file with user.overlay.whiteout in a directory marked "x";
// in an opaque directory they are not needed and removed.
func TestUnpackXattrWhiteouts(t *testing.T) {
	forceXWhiteout = true
	defer func() { forceXWhiteout = false }()
	lower := tarH(t, dirE("etc/", 0o755), reg("etc/a", "a", 0o644), dirE("var/", 0o755), reg("var/x", "x", 0o644), reg("top", "t", 0o644))
	top := tarH(t, wh("etc/.wh.a"), wh("var/.wh.x"), wh("var/.wh..wh..opq"), wh(".wh.top"))
	ls := unpackStack(t, true, lower, top)
	for _, p := range []string{"etc/a", "top"} {
		q := filepath.Join(ls[0], p)
		fi, err := os.Lstat(q)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() != 0 || !IsWhiteout(q, fi) {
			t.Fatalf("%s: %v %v, want an attribute whiteout", p, fi, err)
		}
		if _, ok := lowerFile(ls, p); ok {
			t.Fatalf("%s still found through the stack", p)
		}
	}
	for d, want := range map[string]string{"etc": "x", ".": "x", "var": "y"} {
		if got := xattr(filepath.Join(ls[0], d), xattrOpaque); got != want {
			t.Fatalf("%s opaque=%q, want %q", d, got, want)
		}
	}
	if _, err := os.Lstat(filepath.Join(ls[0], "var/x")); err == nil {
		t.Fatal("attribute whiteout left in an opaque directory")
	}
}

// Directories get their attributes once every entry is in; one replaced
// by a symlink in the meantime (itself or a parent) is left alone, so the
// host's files the symlink names are never changed.
func TestUnpackReplacedDirNotFollowed(t *testing.T) {
	outside := t.TempDir()
	os.Mkdir(filepath.Join(outside, "b"), 0o755)
	when := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
	d := dirE("d/", 0o700)
	d.h.ModTime = when
	b := dirE("a/b/", 0o700)
	b.h.ModTime = when
	l := t.TempDir()
	err := ApplyDiff(l, tarH(t, d, dirE("a/", 0o755), b, wh("d/.wh..wh..opq"),
		linkE("d", outside, tar.TypeSymlink), linkE("a", outside, tar.TypeSymlink)), "", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{outside, filepath.Join(outside, "b")} {
		fi, _ := os.Stat(p)
		if fi.Mode().Perm() == 0o700 || fi.ModTime().Equal(when) || xattr(p, xattrOpaque) != "" {
			t.Fatalf("%s was changed through a symlink: %v %v", p, fi.Mode(), fi.ModTime())
		}
	}
}
