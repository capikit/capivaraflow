package container

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"capivaraflow/internal/build"
	"capivaraflow/internal/oci"
)

// An image built by one engine runs on another one's: what a layer deleted
// stays deleted, and a file closed to everyone but its user is still that
// user's.
func TestImageMovesToAnotherEngine(t *testing.T) {
	n := engine(t)
	ctx := context.Background()
	user := 0
	if n.ids.Multi() {
		user = 70
	}
	plan, err := build.ParseDockerfile(fmt.Appendf(nil, `FROM test/app:1
RUN ["/bin/app", "write", "/old.txt", "still here"]
RUN ["/bin/app", "rm", "/old.txt"]
COPY --chown=%[1]d:%[1]d --chmod=700 <<END /private/key.txt
only for its user
END
USER %[1]d
CMD ["/bin/app", "cat", "/private/key.txt", "/old.txt"]
`, user))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := n.Build(ctx, BuildRequest{Plan: plan, Tag: "local/app", Scope: "ws"}); err != nil {
		t.Fatal(err)
	}
	if out, err := n.RunOnce(ctx, Spec{Image: "local/app"}); err != nil || !strings.Contains(out.Stdout, "only for its user") {
		t.Fatalf("where it was built: %s%s %v", out.Stdout, out.Stderr, err)
	}
	made, err := n.ImageStore().MadeHere([]string{"local/app"})
	if err != nil || len(made) != 1 {
		t.Fatalf("made here: %+v %v", made, err)
	}

	root := filepath.Join(t.TempDir(), "containers")
	images, err := OpenImages(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range made[0].Layers {
		l, err := n.ImageStore().Layer(id)
		if err != nil {
			t.Fatal(err)
		}
		r, w := io.Pipe()
		go func() { w.CloseWithError(n.PackLayer(ctx, id, w)) }()
		if err := images.PutLayer(l, r); err != nil {
			t.Fatal(err)
		}
	}
	if err := images.Receive(made[0]); err != nil {
		t.Fatal(err)
	}
	if err := n.PackLayer(ctx, "sha256:none", &bytes.Buffer{}); !errors.Is(err, oci.ErrNotFound) {
		t.Fatalf("a layer that is not here: %v", err)
	}

	other, err := NewNative(root, n.log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = other.removeTree(root) // files of a container user, which the test's own cannot remove
		_ = n.removeTree(n.root)
	})
	out, err := other.RunOnce(ctx, Spec{Image: "local/app"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Stdout, "/private/key.txt: only for its user") || strings.Contains(out.Stdout, "still here") {
		t.Fatalf("on the other engine: %s%s", out.Stdout, out.Stderr)
	}
	if n.ids.Multi() {
		if out, _ := other.RunOnce(ctx, Spec{Image: "local/app", User: "71"}); strings.Contains(out.Stdout, "only for its user") {
			t.Fatal("somebody else reads the file")
		}
	}
}
