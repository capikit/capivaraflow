package container

import (
	"os"
	"path/filepath"
	"testing"
)

// A link inside the build context must not take a pattern out of it:
// "l*/file" with "l -> somewhere else" would copy the server's own files.
func TestContextMatchesStaysInside(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"src/a.go", "src/b.go"} {
		if err := os.WriteFile(filepath.Join(root, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, src := range []string{"l*/secret", "lin?/secret", "*/secret"} {
		if got, err := contextMatches(root, src); err == nil {
			t.Fatalf("%s: matched outside the context: %v", src, got)
		}
	}
	got, err := contextMatches(root, "src/*.go")
	if err != nil || len(got) != 2 {
		t.Fatalf("files of the context: %v %v", got, err)
	}
	// The link itself may be copied (as a link); what it points at is not read.
	if got, err := contextMatches(root, "lin*"); err != nil || len(got) != 1 {
		t.Fatalf("the link itself: %v %v", got, err)
	}
	if _, err := contextMatches(root, "nothing*"); err == nil {
		t.Fatal("no match must be an error")
	}
}
