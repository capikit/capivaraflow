package container

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A volume whose files belong to a container user, closed to everyone else
// (a database's data), is still archived, with the container's owners.
func TestPackVolumeOfAnotherUser(t *testing.T) {
	n := engine(t)
	dir, err := n.EnsureVolume("pgdata")
	if err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "base")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "PG_VERSION"), []byte("17\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wantUID := 0
	if n.ids.Multi() {
		wantUID = 70
		if err := n.ids.helper(helperChown, "70:70:"+dir, 0, time.Minute); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = n.removeTree(dir) })
		if _, err := os.ReadDir(sub); err == nil {
			t.Fatal("the folder should be closed to the server's own user")
		}
	}
	var buf bytes.Buffer
	if err := n.PackVolume(context.Background(), "pgdata", &buf); err != nil {
		t.Fatal(err)
	}
	found := false
	tr := tar.NewReader(&buf)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if hdr.Name == "base/PG_VERSION" {
			b, _ := io.ReadAll(tr)
			found = string(b) == "17\n" && hdr.Uid == wantUID
		}
	}
	if !found {
		t.Fatal("base/PG_VERSION is not in the archive with its content and owner")
	}
}

// What an archive gives back is the volume when its programs stood still:
// changed, new, replaced and deleted things included, each sent once more at
// most, and what was at rest sent only once.
func TestPackTreeIsOneInstant(t *testing.T) {
	src := t.TempDir()
	old := time.Now().Add(-time.Hour)
	write := func(name, body string) {
		t.Helper()
		p := filepath.Join(src, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rest := []string{"base/rest", "base/changes", "base/goes", "gone/deep/f", "was-a-folder/f", "was-a-file"}
	for _, f := range rest {
		write(f, "first")
	}
	if err := os.Symlink("base/rest", filepath.Join(src, "link")); err != nil {
		t.Fatal(err)
	}
	// Only the time it changed says that a file is at rest: the clock of the
	// kernel gives it, so the test waits for it to be old enough.
	for _, f := range rest {
		if err := os.Chtimes(filepath.Join(src, f), old, old); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(2100 * time.Millisecond)
	write("busy", "first")

	do := func(errs ...error) {
		t.Helper()
		if err := errors.Join(errs...); err != nil {
			t.Fatal(err)
		}
	}
	var buf, out bytes.Buffer
	err := packTree(src, &buf, func() error {
		write("base/changes", "second")
		do(os.Chtimes(filepath.Join(src, "base/changes"), old, old)) // the same time as before, on purpose
		write("base/new", "second")
		write("busy", "second")
		do(os.Remove(filepath.Join(src, "base/goes")), os.RemoveAll(filepath.Join(src, "gone")),
			os.RemoveAll(filepath.Join(src, "was-a-folder")), os.WriteFile(filepath.Join(src, "was-a-folder"), []byte("second"), 0o640),
			os.Remove(filepath.Join(src, "was-a-file")), os.Mkdir(filepath.Join(src, "was-a-file"), 0o750),
			os.Remove(filepath.Join(src, "link")), os.Symlink("busy", filepath.Join(src, "link")))
		return nil
	})
	do(err)
	tw := tar.NewWriter(&out)
	do(relayPack(&buf, tw), relayPack(&buf, tw), tw.Close())
	times := map[string]int{}
	for tr := tar.NewReader(bytes.NewReader(out.Bytes())); ; {
		h, err := tr.Next()
		if err != nil {
			break
		}
		if h.PAXRecords[packStill] != "" {
			t.Error("the mark between the parts left with the archive")
		}
		if h.Typeflag == tar.TypeReg {
			times[h.Name]++
		}
	}
	if times["base/rest"] != 1 || times["busy"] != 1 || times["base/changes"] != 2 {
		t.Errorf("how many times each file was sent: %v", times)
	}

	dst := t.TempDir()
	do(restoreTree(dst, &out))
	if want, got := tree(t, src), tree(t, dst); want != got {
		t.Errorf("came back as\n%s\nwant\n%s", got, want)
	}
	if err := packTree("relative", io.Discard, nil); err == nil {
		t.Error("a relative path was accepted")
	}
	no := errors.New("no")
	if err := packTree(src, io.Discard, func() error { return no }); !errors.Is(err, no) {
		t.Errorf("nobody stood still, and the archive went on: %v", err)
	}
}

// tree says what a folder holds: names, kinds, modes and contents.
func tree(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := walkVolume(root, func(rel string, info os.FileInfo) error {
		body := ""
		switch info.Mode().Type() {
		case 0:
			raw, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				return err
			}
			body = string(raw)
		case os.ModeSymlink:
			body, _ = os.Readlink(filepath.Join(root, rel))
		}
		if rel != "." {
			fmt.Fprintln(&b, rel, info.Mode(), body)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// A program that never stops writing is copied as it was at one instant: the
// two files it keeps equal are never more than one step apart. It goes on
// right after, nobody sees it paused, and one that somebody paused stays so.
// It needs a cgroup of its own: make limits.
func TestPackVolumeInUse(t *testing.T) {
	n := engine(t)
	if n.cg.base == "" {
		skipOrFail(t, "limits", n.cg.note)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	dir, err := n.EnsureVolume("books")
	if err != nil {
		t.Fatal(err)
	}
	// What lies between the two files makes the copy take its time.
	if err := os.WriteFile(filepath.Join(dir, "m"), make([]byte, 128<<20), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := n.Run(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "ledger", "/data"}, Mounts: []Mount{{Source: "books", Target: "/data"}}})
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, n, info.ID)
	number := func(name string, from io.Reader) int {
		t.Helper()
		b, _ := io.ReadAll(from)
		// Not Sscan: with zeros before it, it reads a number in base 8, up to
		// the first 8 or 9.
		v, err := strconv.Atoi(string(b))
		if err != nil {
			t.Fatalf("%s: %q", name, b)
		}
		return v
	}
	now := func() int {
		t.Helper()
		f, err := os.Open(filepath.Join(dir, "a"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		return number("a", f)
	}
	pack := func() (a, z int) {
		t.Helper()
		var buf bytes.Buffer
		if err := n.PackVolume(ctx, "books", &buf); err != nil {
			t.Fatal(err)
		}
		for tr := tar.NewReader(&buf); ; {
			h, err := tr.Next()
			if err != nil {
				return a, z
			}
			switch h.Name {
			case "a":
				a = number(h.Name, tr)
			case "z":
				z = number(h.Name, tr)
			}
		}
	}
	// writes tells whether the program writes, however busy this machine is.
	writes := func() bool {
		t.Helper()
		before := now()
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if now() != before {
				return true
			}
		}
		return false
	}
	began := time.Now()
	for range 3 {
		if a, z := pack(); a != z && a != z+1 {
			t.Errorf("the copy is of two instants: %d and %d", a, z)
		}
		if got, _ := n.Inspect(ctx, info.ID); got.State != "running" {
			t.Errorf("after the copy it is %s", got.State)
		}
		if !writes() {
			t.Error("the program did not go on")
		}
	}
	if !n.HeldSince(info.ID, began) || n.HeldSince(info.ID, time.Now()) || n.HeldSince("nobody", began) {
		t.Error("when it stood still is not told")
	}

	stands := func(state, when string) {
		t.Helper()
		before := now()
		time.Sleep(50 * time.Millisecond)
		if got, _ := n.Inspect(ctx, info.ID); got.State != state || now() != before {
			t.Errorf("%s it is %s, and wrote %d after %d", when, got.State, now(), before)
		}
	}
	goesOn := func(when string) {
		t.Helper()
		wrote := writes()
		if got, _ := n.Inspect(ctx, info.ID); got.State != "running" || !wrote {
			t.Errorf("%s it is %s, and wrote: %v", when, got.State, wrote)
		}
	}
	if err := n.Pause(ctx, info.ID); err != nil {
		t.Fatal(err)
	}
	pack()
	stands(StatePaused, "paused, then copied,")

	// Somebody resumes it in the middle of a copy: it goes on after it.
	release := n.hold("books")
	if err := n.Resume(ctx, info.ID); err != nil {
		t.Fatal(err)
	}
	stands("running", "resumed in the middle of a copy")
	release()
	goesOn("after that copy")

	// And no program begins in the middle of one.
	release = n.hold("books")
	begun := make(chan error, 1)
	go func() {
		_, err := n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "exists", "/data/a"}, Mounts: []Mount{{Source: "books", Target: "/data"}}})
		begun <- err
	}()
	select {
	case err := <-begun:
		t.Errorf("a program ran in the middle of a copy (%v)", err)
	case <-time.After(500 * time.Millisecond):
	}
	release()
	if err := <-begun; err != nil {
		t.Error(err)
	}

	// A server that ended in the middle of a copy leaves nobody standing.
	n.hold("books")
	again, err := NewNative(n.root, n.log)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := again.Inspect(ctx, info.ID); got.State != "running" {
		t.Errorf("for the next server it is %s", got.State)
	}
	goesOn("with the next server")
	n.copying.Unlock()

	cancel()
	if err := n.PackVolume(ctx, "books", io.Discard); !errors.Is(err, context.Canceled) {
		t.Errorf("given up, the copy went on: %v", err)
	}
}

// A volume whose folders only a container user may read (a database's data)
// still shows what it holds: it used to read as empty, so its size limit was
// never noticed.
func TestVolumeSizeOfAnotherUser(t *testing.T) {
	n := engine(t)
	dir, err := n.EnsureVolume("pgsize")
	if err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "base")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "data"), make([]byte, 3<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	if n.ids.Multi() {
		if err := n.ids.helper(helperChown, "70:70:"+dir, 0, time.Minute); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = n.removeTree(dir) })
		if _, complete := treeBytes(context.Background(), dir); complete {
			t.Fatal("the folder should be closed to the server's own user")
		}
	}
	size := func() float64 {
		t.Helper()
		vols, err := n.Volumes(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range vols {
			if v.Name == "pgsize" {
				return v.SizeMB
			}
		}
		t.Fatal("the volume is not listed")
		return 0
	}
	if got := size(); got < 3 || got > 3.1 {
		t.Fatalf("size = %.2f MB, want 3 MB", got)
	}
	// The count from inside the namespace, whoever owns the files.
	if inside, err := n.insideBytes(dir); err != nil || inside != 3<<20 {
		t.Fatalf("inside = %d, %v; want %d", inside, err, 3<<20)
	}
	// Measured a moment ago: the next list reuses it.
	if got := size(); got < 3 || got > 3.1 {
		t.Fatalf("second size = %.2f MB, want 3 MB", got)
	}
}

// treeBytes says when it could not read everything.
func TestTreeBytes(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a"), make([]byte, 10), 0o644)
	os.Mkdir(filepath.Join(dir, "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "sub", "b"), make([]byte, 5), 0o644)
	if size, complete := treeBytes(context.Background(), dir); size != 15 || !complete {
		t.Fatalf("size %d complete %v, want 15 true", size, complete)
	}
	if os.Getuid() == 0 {
		return
	}
	os.Chmod(filepath.Join(dir, "sub"), 0)
	t.Cleanup(func() { os.Chmod(filepath.Join(dir, "sub"), 0o755) })
	if size, complete := treeBytes(context.Background(), dir); size != 10 || complete {
		t.Fatalf("size %d complete %v, want 10 false", size, complete)
	}
}

// A size measured from inside the namespace is reused for a moment; a measure
// that fails, or that finds less than the server saw, gives way to what it saw.
func TestSizeCache(t *testing.T) {
	var c sizeCache
	calls := 0
	measure := func(n int64, err error) func() (int64, error) {
		return func() (int64, error) { calls++; return n, err }
	}
	if got := c.get("/v/a", 10, measure(0, os.ErrPermission)); got != 10 {
		t.Fatalf("a failed measure gave %d, want what was seen (10)", got)
	}
	if got := c.get("/v/a", 10, measure(4, nil)); got != 10 {
		t.Fatalf("a smaller measure gave %d, want what was seen (10)", got)
	}
	if got := c.get("/v/a", 10, measure(300, nil)); got != 300 {
		t.Fatalf("measured %d, want 300", got)
	}
	before := calls
	if got := c.get("/v/a", 10, measure(999, nil)); got != 300 || calls != before {
		t.Fatalf("got %d after %d more measures, want the kept 300 and none", got, calls-before)
	}
	if got := c.get("/v/b", 0, measure(7, nil)); got != 7 {
		t.Fatalf("another volume gave %d, want 7", got)
	}
}
