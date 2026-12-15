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
