package store

import (
	"context"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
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

// A version keeps the image its copies run. Another version starts without
// one, and one brought back with the image it had.
func TestRevisionImage(t *testing.T) {
	st, err := Open("sqlite", "file:"+t.TempDir()+"/t.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	svc := domain.Service{WorkspaceID: "ws", Name: "web", Image: "local/web:latest", Replicas: 1}
	first, _, err := st.SaveService(ctx, svc)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetRevisionImage(ctx, first.ID, 1, "sha256:one"); err != nil {
		t.Fatal(err)
	}
	next := svc
	next.Env = map[string]string{"A": "1"}
	if _, _, err := st.SaveService(ctx, next); err != nil {
		t.Fatal(err)
	}
	if r, err := st.ServiceRevision(ctx, first.ID, 2); err != nil || r.ImageID != "" {
		t.Fatalf("version 2: %q %v", r.ImageID, err)
	}
	back := domain.WithRevisionInfo(ctx, domain.RevisionInfo{Source: domain.RevisionRollback, RestoredFrom: 1, ImageID: "sha256:one"})
	if _, _, err := st.SaveService(back, svc); err != nil {
		t.Fatal(err)
	}
	revs, err := st.ServiceRevisions(ctx, first.ID)
	if err != nil || len(revs) != 2 || revs[0].Number != 3 || revs[0].ImageID != "sha256:one" || revs[1].ImageID != "" {
		t.Fatalf("versions: %+v %v", revs, err)
	}
}
