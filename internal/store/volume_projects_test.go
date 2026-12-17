package store

import (
	"context"
	"path/filepath"
	"testing"

	"capivaraflow/internal/domain"
)

// A server from before volumes had a project: its volumes table has no
// project_id. The migration adds it and keeps every row, in no project, and
// the applications, routes and jobs it already holds (project_id empty)
// list under no project too, until they are moved.
func TestVolumeProjectMigrationKeepsRows(t *testing.T) {
	ctx := context.Background()
	st, err := Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	admin := &domain.User{Email: "a@x.test", Name: "A", PasswordHash: "x"}
	ws, err := st.Bootstrap(ctx, admin, "Mine")
	if err != nil {
		t.Fatal(err)
	}
	// Back to the shape before the migration, with rows in it.
	const name = "20261217000002"
	if _, err := st.db.ExecContext(ctx, "ALTER TABLE volumes DROP COLUMN project_id"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, "DELETE FROM bun_migrations WHERE name = ?", name); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, "INSERT INTO volumes (name, workspace_id, created_at) VALUES ('old-data', ?, CURRENT_TIMESTAMP)", ws.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.SaveService(ctx, domain.Service{WorkspaceID: ws.ID, Name: "web", Image: "nginx", Replicas: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveJob(ctx, domain.Job{WorkspaceID: ws.ID, Name: "nightly", Image: "busybox"}); err != nil {
		t.Fatal(err)
	}

	applied, err := st.Migrate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) != 1 || applied[0] != name {
		t.Fatalf("applied %v", applied)
	}
	vols, err := st.VolumeEntries(ctx, ws.ID)
	if err != nil || len(vols) != 1 || vols[0].Name != "old-data" || vols[0].ProjectID != "" {
		t.Fatalf("volumes after the migration: %+v %v", vols, err)
	}
	if names, _ := st.Volumes(ctx, ws.ID); len(names) != 1 {
		t.Fatalf("names: %v", names)
	}

	// Each kind moves into a project and back out of it.
	p := &domain.Project{WorkspaceID: ws.ID, Name: "Shop"}
	if err := st.CreateProject(ctx, p); err != nil {
		t.Fatal(err)
	}
	svc, _ := st.Service(ctx, ws.ID, "web")
	job, _ := st.Job(ctx, ws.ID, "nightly")
	for kind, key := range map[string]string{"application": svc.ID, "job": job.ID, "volume": "old-data"} {
		if err := st.SetProject(ctx, kind, ws.ID, key, p.ID); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
	}
	c, err := st.CountInProject(ctx, ws.ID, p.ID)
	if err != nil || c.Applications != 1 || c.Jobs != 1 || c.Volumes != 1 || c.Infra() != 3 {
		t.Fatalf("counts: %+v %v", c, err)
	}
	if err := st.DeleteProject(ctx, ws.ID, p.ID); err == nil {
		t.Fatal("a project with infrastructure was deleted")
	}
	if err := st.SetProject(ctx, "volume", ws.ID, "old-data", ""); err != nil {
		t.Fatal(err)
	}
	if vols, _ := st.VolumeEntries(ctx, ws.ID); vols[0].ProjectID != "" {
		t.Fatalf("volume out of its project: %+v", vols)
	}
	if err := st.SetProject(ctx, "volume", "another-workspace", "old-data", p.ID); err != domain.ErrNotFound {
		t.Fatalf("another workspace's volume: %v", err)
	}
	// The same names still find them.
	if s, err := st.Service(ctx, ws.ID, "web"); err != nil || s.ProjectID != p.ID {
		t.Fatalf("web: %+v %v", s, err)
	}
}
