package container

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Helpers share the copy's network and the volumes they name: one that runs
// once fills a volume before the main container starts, one beside it
// answers on localhost; their output is in the copy's log with their names.
func TestPodHelpers(t *testing.T) {
	n := engine(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	vol := []Mount{{Source: "shared", Target: "/data"}}
	res, err := n.RunOnce(ctx, Spec{Image: "test/app:1", Name: "pod1", Cmd: []string{"/bin/app", "get", "127.0.0.1:9090"}, Mounts: vol,
		Helpers: []Helper{
			{Name: "fill", Image: "test/app:1", Cmd: []string{"/bin/app", "write", "/data/x", "from the helper"}, Mounts: vol, Once: true},
			{Name: "side", Image: "test/app:1", Cmd: []string{"/bin/app", "serve", "9090"}},
		}})
	if err != nil {
		t.Fatal(err)
	}
	if res.ExitCode != 0 || !strings.Contains(res.Stdout, "hello from pod1") || !strings.Contains(res.Stdout, "[side] listening") {
		t.Fatalf("beside helper: %+v", res)
	}
	// A volume made for a copy is open to every user of its containers (a
	// web server's worker is not root).
	if fi, err := os.Stat(filepath.Join(n.root, "volumes", "shared")); err != nil || fi.Mode().Perm() != 0o755 {
		t.Fatalf("new volume folder: %v %v", fi.Mode(), err)
	}
	res, err = n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "cat", "/data/x"}, Mounts: vol})
	if err != nil || !strings.Contains(res.Stdout, "from the helper") {
		t.Fatalf("the helper's file: %+v %v", res, err)
	}

	// A helper that runs once and fails keeps the main container from
	// starting.
	res, err = n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "echo", "main ran"},
		Helpers: []Helper{{Name: "check", Image: "test/app:1", Cmd: []string{"/bin/app", "exit"}, Once: true}}})
	if err != nil || res.ExitCode != 7 || strings.Contains(res.Stdout, "main ran") || !strings.Contains(res.Stderr, "helper check ended with exit code 7") {
		t.Fatalf("failed helper: %+v %v", res, err)
	}

	// A helper beside the main container that ends ends the copy.
	start := time.Now()
	res, err = n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "trap", "15", "0"},
		Helpers: []Helper{{Name: "short", Image: "test/app:1", Cmd: []string{"/bin/app", "exit"}}}})
	if err != nil || res.ExitCode != 7 || !strings.Contains(res.Stderr, "helper short ended (exit code 7)") || time.Since(start) > 30*time.Second {
		t.Fatalf("ended helper: %+v %v", res, err)
	}

	for _, bad := range []Spec{
		{Image: "test/app:1", Helpers: []Helper{{Name: "Bad!", Image: "test/app:1"}}},
		{Image: "test/app:1", Helpers: []Helper{{Name: "a", Image: "test/app:1"}, {Name: "a", Image: "test/app:1"}}},
		{Image: "test/app:1", Network: NetworkHost, Helpers: []Helper{{Name: "a", Image: "test/app:1"}}},
		{Image: "test/app:1", Helpers: []Helper{{Name: "a", Image: "test/app:1", Mounts: []Mount{{Source: "../x", Target: "/x"}}}}},
		{Image: "test/app:1", Helpers: []Helper{{Name: "a", Image: "nope/none:1"}}},
	} {
		if _, err := n.Run(ctx, bad); err == nil {
			t.Fatalf("accepted: %+v", bad.Helpers)
		}
	}
	if _, err := (Docker{}).Run(ctx, Spec{Helpers: []Helper{{Name: "a"}}}); err != ErrNoHelpers {
		t.Fatalf("docker: %v", err)
	}
}
