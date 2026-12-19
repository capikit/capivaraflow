package jobs

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/build"
	"capivaraflow/internal/container"
	"capivaraflow/internal/container/containertest"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

// A run's helpers prepare its data first; a helper image another workspace
// built is refused.
func TestJobHelpers(t *testing.T) {
	eng := containertest.Engine(t)
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	r := New(st, eng, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	plan, _ := build.ParseDockerfile([]byte("FROM test/app:1\n"))
	if _, err := eng.Build(ctx, container.BuildRequest{Plan: plan, Tag: "local/prep:1", Scope: "ws-a"}); err != nil {
		t.Fatal(err)
	}
	vol := []domain.ServiceVolume{{Source: "jobdata", Target: "/data"}}
	helpers := []domain.Helper{{Name: "prep", Image: "local/prep:1", Command: []string{"/bin/app", "write", "/data/in", "prepared"}, Volumes: vol, Once: true}}

	j, err := st.SaveJob(ctx, domain.Job{WorkspaceID: "ws-a", Name: "use", Image: containertest.Image, Command: []string{"/bin/app", "cat", "/data/in"},
		Volumes: vol, Helpers: helpers})
	if err != nil {
		t.Fatal(err)
	}
	run, err := r.Run(ctx, j, "manual", nil)
	if err != nil || run.Status != "success" || !strings.Contains(run.Output, "prepared") {
		t.Fatalf("run: %+v %v", run, err)
	}

	other, err := st.SaveJob(ctx, domain.Job{WorkspaceID: "ws-b", Name: "use", Image: containertest.Image, Command: []string{"/bin/app", "echo", "hi"}, Helpers: helpers})
	if err != nil {
		t.Fatal(err)
	}
	run, err = r.Run(ctx, other, "manual", nil)
	if err != nil || run.Status != "error" || !strings.Contains(run.Error, "helper prep") {
		t.Fatalf("another workspace's image: %+v %v", run, err)
	}
}
