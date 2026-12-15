package container

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A link in the image never leads init out of the container's root: /tmp
// and a mount target that point at a server folder stay inside it.
func TestRootPathsStayInside(t *testing.T) {
	base := t.TempDir()
	root, outside := filepath.Join(base, "root"), filepath.Join(base, "outside")
	for _, d := range []string{root, outside} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"cache", "srv", "etc"} {
		if err := os.Symlink(outside, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"/cache", "/srv/data", "/etc", "/../../x"} {
		got, err := rootDir(root, p)
		if err != nil || !strings.HasPrefix(got, root+"/") {
			t.Fatalf("%s resolved to %q (%v)", p, got, err)
		}
	}
	if f, err := rootFile(root, "/srv/key"); err != nil || !strings.HasPrefix(f, root+"/") {
		t.Fatalf("file: %q %v", f, err)
	}
	if left, _ := os.ReadDir(outside); len(left) != 0 {
		t.Fatalf("created outside the root: %v", left)
	}
	if fi, _ := os.Stat(outside); fi.Mode().Perm() != 0o700 {
		t.Fatalf("mode of the outside folder changed: %v", fi.Mode())
	}
	// The mount itself refuses a place outside the root and a link.
	called := false
	if err := mountInRoot(root, outside, func(string) error { called = true; return nil }); err == nil || called {
		t.Fatal("mounted outside the root")
	}
	if err := mountInRoot(root, filepath.Join(root, "cache"), func(string) error { called = true; return nil }); err == nil || called {
		t.Fatal("mounted on a link")
	}
	inside, _ := rootDir(root, "/data")
	if err := mountInRoot(root, inside, func(string) error { called = true; return nil }); err != nil || !called {
		t.Fatalf("a folder inside: %v", err)
	}
}
