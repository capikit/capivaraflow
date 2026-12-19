package migrations

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/migrate"
)

const infraResourcesMigration = "20261218120000"

// only is a set of the package's migrations whose names keep says.
func only(keep func(name string) bool) *migrate.Migrations {
	sub := migrate.NewMigrations()
	for _, m := range Migrations.Sorted() {
		if keep(m.Name) {
			sub.Add(m)
		}
	}
	return sub
}

func migrateWith(ctx context.Context, db *bun.DB, ms *migrate.Migrations) error {
	m := migrate.NewMigrator(db, ms)
	if err := m.Init(ctx); err != nil {
		return err
	}
	_, err := m.Migrate(ctx)
	return err
}

// The volumes a server held before resources are copied, each keeping its
// folder (ref) and its project.
func TestInfraResourcesCopiesVolumesCov(t *testing.T) {
	ctx := context.Background()
	db := open(t)
	if err := migrateWith(ctx, db, only(func(n string) bool { return n < infraResourcesMigration })); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for _, v := range []volumes{
		{Name: "data", WorkspaceID: "w1", ProjectID: "p1", CreatedAt: at},
		{Name: "cache", WorkspaceID: "w2", CreatedAt: at.Add(time.Hour)},
	} {
		if _, err := db.NewInsert().Model(&v).Exec(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrateWith(ctx, db, Migrations); err != nil {
		t.Fatal(err)
	}
	var rows []infraResources
	if err := db.NewSelect().Model(&rows).Order("name ASC").Scan(ctx); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows: %+v", rows)
	}
	cache, data := rows[0], rows[1]
	if data.Kind != "volume" || data.Ref != "data" || data.WorkspaceID != "w1" || data.ProjectID != "p1" || data.Version != 1 || data.Spec != "{}" || !data.CreatedAt.Equal(at) {
		t.Fatalf("data: %+v", data)
	}
	if cache.WorkspaceID != "w2" || cache.ProjectID != "" || cache.Ref != "cache" || cache.ID == data.ID {
		t.Fatalf("cache: %+v", cache)
	}
}

func TestInfraResourcesMigrationFailuresCov(t *testing.T) {
	ctx := context.Background()
	target := func(n string) bool { return strings.HasPrefix(n, infraResourcesMigration) }

	// No volumes table to read.
	db := open(t)
	if err := migrateWith(ctx, db, only(target)); err == nil || !strings.Contains(err.Error(), "read volumes") {
		t.Fatalf("no volumes table: %v", err)
	}

	// The table exists already: the tables cannot be made.
	db = open(t)
	if _, err := db.NewCreateTable().Model((*infraResources)(nil)).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err := migrateWith(ctx, db, only(target)); err == nil || strings.Contains(err.Error(), "read volumes") {
		t.Fatalf("table exists: %v", err)
	}

	// Two volumes of one name in a workspace cannot both be copied.
	db = open(t)
	if _, err := db.ExecContext(ctx, `CREATE VIEW volumes AS
		SELECT 'data' AS name, 'w1' AS workspace_id, NULL AS project_id, '2026-12-01 10:00:00+00:00' AS created_at
		UNION ALL SELECT 'data', 'w1', NULL, '2026-12-01 11:00:00+00:00'`); err != nil {
		t.Fatal(err)
	}
	if err := migrateWith(ctx, db, only(target)); err == nil || !strings.Contains(err.Error(), "copy volume data") {
		t.Fatalf("duplicate volume: %v", err)
	}
}
