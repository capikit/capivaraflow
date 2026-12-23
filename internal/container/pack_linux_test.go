package container

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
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
