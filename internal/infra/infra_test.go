package infra

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"llmflow/internal/domain"
	"llmflow/internal/store"
)

func setup(t *testing.T) (*Manager, *store.Store) {
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return &Manager{Store: st}, st
}

// A restart is not in the file, so applying the exported file after one
// must not count as a change (nor restart every copy again).
func TestApplyAfterRestartIsUnchanged(t *testing.T) {
	m, st := setup(t)
	ctx := context.Background()
	now := time.Now().UTC()
	if _, _, err := st.SaveService(ctx, domain.Service{WorkspaceID: "ws", Name: "web", Image: "nginx", Replicas: 1, Restart: "always", Network: "private", RestartedAt: &now}); err != nil {
		t.Fatal(err)
	}
	file, err := m.Export(ctx, "ws", "application", "web")
	if err != nil {
		t.Fatal(err)
	}
	if res, err := m.Apply(ctx, "ws", "u", file, true); err != nil || res.Action != "unchanged" {
		t.Fatalf("apply the export after a restart: %+v %v", res, err)
	}
}

func TestApplyIsIdempotent(t *testing.T) {
	m, st := setup(t)
	ctx := context.Background()
	job := []byte("job: render\nimage: alpine\nschedule: \"0 * * * *\"\n")
	for i, want := range []string{"created", "unchanged"} {
		res, err := m.Apply(ctx, "ws", "u", job, false)
		if err != nil || res.Action != want {
			t.Fatalf("apply %d: %+v %v", i, res, err)
		}
	}
	res, err := m.Apply(ctx, "ws", "u", []byte("job: render\nimage: alpine:3\n"), true)
	if err != nil || res.Action != "updated" || !res.DryRun {
		t.Fatalf("dry run: %+v %v", res, err)
	}
	if j, _ := st.Job(ctx, "ws", "render"); j.Image != "alpine" {
		t.Fatalf("a dry run changed the job: %+v", j)
	}

	route := []byte("route: web\npath: /web\nto: { application: web, port: 80 }\n")
	if _, err := m.Apply(ctx, "ws", "u", route, false); err == nil {
		t.Fatal("a route to a missing application should fail")
	}
	if _, _, err := st.SaveService(ctx, domain.Service{WorkspaceID: "ws", Name: "web", Image: "nginx", Replicas: 1, Restart: "always", Network: "private"}); err != nil {
		t.Fatal(err)
	}
	if res, err := m.Apply(ctx, "ws", "u", route, false); err != nil || res.Action != "created" {
		t.Fatalf("route: %+v %v", res, err)
	}
	if out, err := m.Export(ctx, "ws", "route", "web"); err != nil || !strings.HasPrefix(string(out), "route: web\n") {
		t.Fatalf("export: %s %v", out, err)
	}
	if _, err := m.Apply(ctx, "ws", "u", []byte("application: x\nimage: y\n"), false); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("without containers: %v", err)
	}
}
