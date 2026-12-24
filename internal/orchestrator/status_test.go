package orchestrator

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"capivaraflow/internal/container/containertest"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

// A copy seen running the definition from before a change is not ready for
// the new one, though no pass looked at it yet.
func TestStatusRightAfterAChange(t *testing.T) {
	o := New(nil, nil, nil)
	svc := domain.Service{ID: "s", Name: "db", Image: "db:1", Replicas: 1}
	st := o.stateOf(svc)
	st.replicas = []domain.ServiceReplica{{ID: "a", State: "running", Current: true, Ready: true}}
	if s := o.Status(svc); s.Ready != 1 || s.Updating {
		t.Errorf("before: %+v", s)
	}
	now := time.Now()
	svc.RestartedAt = &now
	for _, when := range []string{"saved", "being looked at"} {
		if s := o.Status(svc); s.Ready != 0 || !s.Updating || s.Replicas[0].Current {
			t.Errorf("%s: %+v", when, s)
		}
		o.stateOf(svc)
	}
}

// Copies that went down with the server come back with it: that is no
// restart of theirs, and nothing failed.
func TestServerBackIsNoCrash(t *testing.T) {
	eng := containertest.Engine(t)
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	before := New(st, eng, log)
	svc, _, err := before.Apply(ctx, domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "site", Image: "test/app:1", Replicas: 1})
	if err != nil {
		t.Fatal(err)
	}
	before.reconcile(ctx)
	copies := before.Status(svc).Replicas
	if len(copies) != 1 || copies[0].State != "running" {
		t.Fatalf("%+v", copies)
	}
	time.Sleep(10 * time.Millisecond)
	after := New(st, eng, log)
	for _, c := range []struct {
		what     string
		restarts int
	}{{"with the server", 0}, {"later, on its own", 1}} {
		if err := eng.Stop(ctx, copies[0].ID, 0); err != nil {
			t.Fatal(err)
		}
		after.reconcile(ctx)
		s := after.Status(svc)
		if s.Restarts != c.restarts || (s.LastError != "") != (c.restarts > 0) || len(s.Replicas) != 1 || s.Replicas[0].State != "running" {
			t.Errorf("%s: %+v", c.what, s)
		}
	}
}
