package store

import (
	"context"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
)

func dropTable(t *testing.T, st *Store, name string) {
	t.Helper()
	if _, err := st.db.ExecContext(context.Background(), "DROP TABLE "+name); err != nil {
		t.Fatal(err)
	}
}

func TestInfraResourceWritesFailCov(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	// A write the database refuses (not for a taken name) is reported as it is.
	if _, err := st.db.ExecContext(ctx, `CREATE TRIGGER no_insert BEFORE INSERT ON infra_resources BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	_, _, err := st.SaveInfraResource(ctx, InfraResource{WorkspaceID: "w1", Kind: "config", Name: "app"})
	if err == nil || !strings.Contains(err.Error(), "disk full") || strings.Contains(err.Error(), "exists") {
		t.Fatalf("insert: %v", err)
	}
	if err := st.SetInfraOwner(ctx, "w1", "volume", "data", "wf1", "n1", ""); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("owner of a new row: %v", err)
	}
	if _, err := st.db.ExecContext(ctx, `DROP TRIGGER no_insert`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.SaveInfraResource(ctx, InfraResource{WorkspaceID: "w1", Kind: "config", Name: "app"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, `CREATE TRIGGER no_update BEFORE UPDATE ON infra_resources BEGIN SELECT RAISE(ABORT, 'read only'); END`); err != nil {
		t.Fatal(err)
	}
	if err := st.SetInfraOwner(ctx, "w1", "config", "app", "wf1", "n1", ""); err == nil || !strings.Contains(err.Error(), "read only") {
		t.Fatalf("owner: %v", err)
	}
	if _, _, err := st.SaveInfraResource(ctx, InfraResource{WorkspaceID: "w1", Kind: "config", Name: "app", Spec: []byte(`{"a":1}`)}); err == nil {
		t.Fatal("an update the database refuses")
	}
}

func TestInfraReadsFailCov(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	dropTable(t, st, "volumes")
	// A new volume needs the old table to name its folder.
	if _, err := st.EnsureVolumes(ctx, "w1", []string{"data"}); err == nil {
		t.Fatal("ensure volumes without the volumes table")
	}
	dropTable(t, st, "infra_resources")
	if _, err := st.InfraResourcesOfKind(ctx, "volume"); err == nil {
		t.Fatal("resources of a kind")
	}
	if _, err := st.ReleasedInfra(ctx, "w1"); err == nil {
		t.Fatal("released resources")
	}
	if _, err := st.CountInProject(ctx, "w1", "p1"); err == nil {
		t.Fatal("count in project")
	}
}

func TestRouteAccessReadsFailCov(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	dropTable(t, st, "route_access")
	if _, err := st.RouteAccess(ctx, "w1", domain.RouteAccessQuery{Route: "shop"}); err == nil {
		t.Fatal("route access")
	}
	if _, err := st.RouteUsage(ctx, "w1", time.Now().Add(-time.Hour)); err == nil {
		t.Fatal("route usage")
	}
	if n, err := st.PruneRouteAccess(ctx, time.Now()); err == nil || n != 0 {
		t.Fatalf("prune: %d %v", n, err)
	}
}

// A read that fails (not for a missing row) stops the save.
func TestSaveInfraResourceReadFailsCov(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	if _, err := st.db.ExecContext(ctx, `ALTER TABLE infra_resources DROP COLUMN released_from`); err != nil {
		t.Skip("this SQLite cannot drop a column:", err)
	}
	_, _, err := st.SaveInfraResource(ctx, InfraResource{WorkspaceID: "w1", Kind: "config", Name: "app"})
	if err == nil || !strings.Contains(err.Error(), "released_from") {
		t.Fatalf("save: %v", err)
	}
}
