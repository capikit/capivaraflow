package container

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func archive(t *testing.T, hdrs ...tar.Header) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, h := range hdrs {
		body := ""
		if h.Typeflag == tar.TypeReg {
			body = "body"
			h.Size = int64(len(body))
		}
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(tw, body)
	}
	tw.Close()
	return &b
}

// What an entry says is what the file gets: mode with its special bits,
// time, link target; and nothing is written outside the folder.
func TestRestoreTree(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	uid, gid := os.Getuid(), os.Getgid()
	err := restoreTree(dir, archive(t,
		tar.Header{Name: "./", Typeflag: tar.TypeDir, Mode: 0o750, Uid: uid, Gid: gid, ModTime: at},
		tar.Header{Name: "base/", Typeflag: tar.TypeDir, Mode: 0o2700, Uid: uid, Gid: gid, ModTime: at},
		tar.Header{Name: "base/f", Typeflag: tar.TypeReg, Mode: 0o600, Uid: uid, Gid: gid, ModTime: at},
		tar.Header{Name: "deep/er/f", Typeflag: tar.TypeReg, Mode: 0o644, Uid: uid, Gid: gid, ModTime: at},
		tar.Header{Name: "l", Typeflag: tar.TypeSymlink, Linkname: "base/f", Uid: uid, Gid: gid},
		tar.Header{Name: "pipe", Typeflag: tar.TypeFifo, Uid: uid, Gid: gid},
		tar.Header{Name: "l", Typeflag: tar.TypeSymlink, Linkname: "deep", Uid: uid, Gid: gid},
	))
	if err != nil {
		t.Fatal(err)
	}
	for name, mode := range map[string]os.FileMode{".": os.ModeDir | 0o750, "base": os.ModeDir | os.ModeSetgid | 0o700, "base/f": 0o600, "deep/er/f": 0o644} {
		fi, err := os.Stat(filepath.Join(dir, name))
		if err != nil || fi.Mode() != mode {
			t.Errorf("%s: %v %v, want %v", name, fi, err, mode)
		} else if !fi.ModTime().Equal(at) {
			t.Errorf("%s changed at %s", name, fi.ModTime())
		}
	}
	if l, _ := os.Readlink(filepath.Join(dir, "l")); l != "deep" {
		t.Errorf("the link leads to %q", l)
	}
	if _, err := os.Lstat(filepath.Join(dir, "pipe")); err == nil {
		t.Error("a pipe was made")
	}
	out := t.TempDir()
	for _, bad := range [][]tar.Header{
		{{Name: "../x", Typeflag: tar.TypeReg, Mode: 0o600}},
		{{Name: "out", Typeflag: tar.TypeSymlink, Linkname: out, Uid: uid, Gid: gid}, {Name: "out/x", Typeflag: tar.TypeReg, Mode: 0o600}},
	} {
		if err := restoreTree(dir, archive(t, bad...)); err == nil {
			t.Errorf("%s was written", bad[len(bad)-1].Name)
		}
	}
	if left, _ := os.ReadDir(out); len(left) > 0 {
		t.Error("something was written outside")
	}
	if err := restoreTree(dir, strings.NewReader("not an archive, but long enough to be read as one"+strings.Repeat("x", 600))); err == nil {
		t.Error("garbage was accepted")
	}
	if err := restoreTree(filepath.Join(dir, "none"), nil); err == nil {
		t.Error("a missing folder was accepted")
	}
}

// A volume of a container user goes out and comes back with its owners, and
// can be moved, though the server's own user cannot open it.
func TestVolumeRestorer(t *testing.T) {
	n := engine(t)
	r := NewVolumeRestorer()
	if r == nil {
		t.Skip("containers have a single user on this machine")
	}
	dir, err := n.EnsureVolume("pg")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "PG_VERSION"), []byte("17\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := n.ids.helper(helperChown, "70:70:"+dir, 0, time.Minute); err != nil {
		t.Fatal(err)
	}
	var first, second bytes.Buffer
	if err := n.PackVolume(context.Background(), "pg", &first); err != nil {
		t.Fatal(err)
	}
	aside := filepath.Join(t.TempDir(), "pg")
	t.Cleanup(func() { _ = n.removeTree(aside); _ = n.removeTree(dir) })
	if err := r.Move(dir, aside); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := r.Unpack(dir, bytes.NewReader(first.Bytes())); err != nil {
		t.Fatal(err)
	}
	// The volume's own folder gets its owner back too.
	if err := r.Unpack(dir, archive(t, tar.Header{Name: "./", Typeflag: tar.TypeDir, Mode: 0o700, Uid: 70, Gid: 70})); err != nil {
		t.Fatal(err)
	}
	if err := n.PackVolume(context.Background(), "pg", &second); err != nil {
		t.Fatal(err)
	}
	owners := map[string]int{}
	for tr := tar.NewReader(&second); ; {
		h, err := tr.Next()
		if err != nil {
			break
		}
		owners[h.Name] = h.Uid
	}
	if owners["./"] != 70 || owners["PG_VERSION"] != 70 {
		t.Errorf("owners after the restore: %v", owners)
	}
	if err := r.Move("relative", aside); err == nil {
		t.Error("a relative path was accepted")
	}
	err = r.Unpack(dir, archive(t, tar.Header{Name: "f", Typeflag: tar.TypeReg, Mode: 0o600, Uid: 1 << 30}))
	if err == nil || !strings.Contains(err.Error(), "/etc/subuid") {
		t.Errorf("a user that does not exist here: %v", err)
	}
}
