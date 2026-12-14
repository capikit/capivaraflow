package store

import (
	"context"
	"strings"
	"testing"
	"time"

	"llmflow/internal/domain"
)

// Scaling and stopping make no revision; only the last RevisionsKept stay;
// deleting the application removes them.
func TestRevisionsKept(t *testing.T) {
	st, err := Open("sqlite", "file:"+t.TempDir()+"/t.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	svc := domain.Service{WorkspaceID: "ws", Name: "web", Image: "x:0", Replicas: 1}
	saved, _, err := st.SaveService(ctx, svc)
	if err != nil {
		t.Fatal(err)
	}
	svc.Replicas, svc.Stopped = 3, true
	if s, _, _ := st.SaveService(ctx, svc); s.Revision != 1 {
		t.Fatalf("scaling made revision %d", s.Revision)
	}
	for i := 1; i <= 12; i++ {
		svc.Image = "x:" + string(rune('a'+i))
		s, _, err := st.SaveService(ctx, svc)
		if err != nil {
			t.Fatal(err)
		}
		if s.Revision != i+1 {
			t.Fatalf("revision %d, want %d", s.Revision, i+1)
		}
	}
	revs, _ := st.ServiceRevisions(ctx, saved.ID)
	if len(revs) != domain.RevisionsKept || revs[0].Number != 13 || revs[len(revs)-1].Number != 4 ||
		strings.Join(revs[0].Changes, ",") != "image" || revs[0].Spec.Image != "x:m" {
		t.Fatalf("kept %d: first %+v", len(revs), revs[0])
	}
	if err := st.DeleteService(ctx, "ws", saved.ID); err != nil {
		t.Fatal(err)
	}
	if revs, _ := st.ServiceRevisions(ctx, saved.ID); len(revs) != 0 {
		t.Fatalf("left after delete: %d", len(revs))
	}
}

// The migration gives every existing application its definition as
// revision 1, once.
func TestSeedRevisions(t *testing.T) {
	st, err := Open("sqlite", "file:"+t.TempDir()+"/t.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	row := serviceRow{ID: "a", WorkspaceID: "ws", Name: "web", CreatedAt: now, UpdatedAt: now,
		Spec: domain.Service{Image: "nginx:1", Replicas: 2, CreatedBy: "u1"}}
	if _, err := st.db.NewInsert().Model(&row).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := seedRevisions(ctx, st.db); err != nil {
			t.Fatal(err)
		}
	}
	svc, _ := st.Service(ctx, "ws", "web")
	revs, _ := st.ServiceRevisions(ctx, "a")
	if svc.Revision != 1 || len(revs) != 1 || revs[0].Number != 1 || revs[0].Source != domain.RevisionExisting ||
		revs[0].Actor != "u1" || revs[0].Spec.Image != "nginx:1" || revs[0].State != domain.RolloutProgressing {
		t.Fatalf("service %+v, revisions %+v", svc, revs)
	}
	// The next change is revision 2 and names what changed.
	svc.Image = "nginx:2"
	ctx2 := domain.WithRevisionInfo(ctx, domain.RevisionInfo{Source: domain.RevisionCLI, Actor: "u2"})
	if s, _, err := st.SaveService(ctx2, svc); err != nil || s.Revision != 2 {
		t.Fatalf("save: %v %+v", err, s)
	}
	r, err := st.ServiceRevision(ctx, "a", 2)
	if err != nil || r.Source != domain.RevisionCLI || r.Actor != "u2" || strings.Join(r.Changes, ",") != "image" {
		t.Fatalf("revision 2: %v %+v", err, r)
	}
	if err := st.SetRevisionState(ctx, "a", 2, domain.RolloutFailed, "why"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetRevisionState(ctx, "a", 2, domain.RolloutComplete, ""); err != nil {
		t.Fatal(err)
	}
	if r, _ := st.ServiceRevision(ctx, "a", 2); r.State != domain.RolloutComplete || r.Reason != "why" {
		t.Fatalf("state: %+v", r)
	}
}
