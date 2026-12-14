package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// A service stored with the older one-check health form reads back with
// that check as its readiness check, and the rest of its spec intact.
func TestUpgradeHealthChecks(t *testing.T) {
	st, err := Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, r := range []serviceRow{
		{ID: "a", WorkspaceID: "ws", Name: "web", CreatedAt: now, UpdatedAt: now},
		{ID: "b", WorkspaceID: "ws", Name: "db", CreatedAt: now, UpdatedAt: now},
		{ID: "c", WorkspaceID: "ws", Name: "worker", CreatedAt: now, UpdatedAt: now},
	} {
		if _, err := st.db.NewInsert().Model(&r).Exec(ctx); err != nil {
			t.Fatal(err)
		}
	}
	legacy := map[string]string{
		"a": `{"image":"nginx","replicas":2,"cpus":0.5,"ports":[{"port":8080,"target":80,"public":false}],"health":{"path":"/health","port":80}}`,
		"b": `{"image":"postgres","replicas":1,"health":{"port":5432}}`,
		"c": `{"image":"worker","replicas":1}`,
	}
	for id, spec := range legacy {
		if _, err := st.db.NewUpdate().Table("services").Set("spec = ?", spec).Where("id = ?", id).Exec(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := upgradeHealthChecks(ctx, st.db); err != nil {
		t.Fatal(err)
	}
	web, err := st.Service(ctx, "ws", "web")
	if err != nil {
		t.Fatal(err)
	}
	if h := web.Health; h == nil || h.Path != "" || h.Readiness == nil || h.Readiness.Type != "http" || h.Readiness.Path != "/health" ||
		h.Readiness.Port != 80 || web.Replicas != 2 || web.CPUs != 0.5 || len(web.Ports) != 1 {
		t.Fatalf("web: %+v %+v", web, web.Health)
	}
	db, _ := st.Service(ctx, "ws", "db")
	if h := db.Health; h == nil || h.Readiness == nil || h.Readiness.Type != "tcp" || h.Readiness.Port != 5432 {
		t.Fatalf("db: %+v", db.Health)
	}
	worker, _ := st.Service(ctx, "ws", "worker")
	if worker.Health != nil || worker.Image != "worker" {
		t.Fatalf("worker: %+v", worker)
	}
	// Running it again changes nothing.
	if err := upgradeHealthChecks(ctx, st.db); err != nil {
		t.Fatal(err)
	}
	if again, _ := st.Service(ctx, "ws", "web"); again.Health.Readiness.Path != "/health" {
		t.Fatalf("second pass: %+v", again.Health)
	}
}
