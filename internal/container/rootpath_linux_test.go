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
	if left, _ := os.ReadDir(outside); len(left) != 0 {
		t.Fatalf("created outside the root: %v", left)
	}
	if fi, _ := os.Stat(outside); fi.Mode().Perm() != 0o700 {
		t.Fatalf("mode of the outside folder changed: %v", fi.Mode())
	}
}
