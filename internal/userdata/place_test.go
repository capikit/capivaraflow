package userdata

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/uptrace/bun/driver/sqliteshim"
)

// A workspace file written before tables had a place keeps working: its
// tables read as "no project", take rows, and can be moved.
func TestOlderFileGetsPlaces(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := sql.Open(sqliteshim.ShimName, "file:"+filepath.Join(dir, "ws1.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE _capivaraflow_tables (name TEXT PRIMARY KEY, columns TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE "t_old" ("id" INTEGER PRIMARY KEY AUTOINCREMENT, "created_at" TEXT NOT NULL, "updated_at" TEXT NOT NULL, "coin" TEXT)`,
		`INSERT INTO _capivaraflow_tables VALUES ('old', '[{"name":"coin","type":"text"}]', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		`INSERT INTO "t_old" (created_at, updated_at, coin) VALUES ('2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', 'USD')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()

	s := New(dir)
	defer s.Close()
	list, err := s.ListTables(ctx, "ws1")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Name != "old" || list[0].Rows != 1 || list[0].ProjectID != "" || list[0].FolderID != "" {
		t.Fatalf("old table: %+v", list)
	}
	if _, err := s.Insert(ctx, "ws1", "old", []map[string]any{{"coin": "EUR"}}); err != nil {
		t.Fatal(err)
	}
	got, err := s.MoveTable(ctx, "ws1", "old", Place{ProjectID: "p1", FolderID: "f1"})
	if err != nil {
		t.Fatal(err)
	}
	if got.ProjectID != "p1" || got.FolderID != "f1" || got.Rows != 2 {
		t.Fatalf("moved: %+v", got)
	}
	// Opening again does not add the columns twice.
	s.Close()
	s2 := New(dir)
	defer s2.Close()
	if tb, err := s2.GetTable(ctx, "ws1", "old"); err != nil || tb.ProjectID != "p1" {
		t.Fatalf("reopened: %+v %v", tb, err)
	}
}

func TestCreateAndMoveTable(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	defer s.Close()
	if _, err := s.CreateTableAt(ctx, "ws", "x", nil, Place{FolderID: "f"}); err == nil {
		t.Fatal("folder without project accepted")
	}
	tb, err := s.CreateTableAt(ctx, "ws", "x", []Column{{"a", Text}}, Place{ProjectID: "p", FolderID: "f"})
	if err != nil || tb.ProjectID != "p" || tb.FolderID != "f" {
		t.Fatalf("created: %+v %v", tb, err)
	}
	// The name stays unique in the workspace, whatever the project.
	if _, err := s.CreateTableAt(ctx, "ws", "x", nil, Place{ProjectID: "q"}); err == nil {
		t.Fatal("same name in another project accepted")
	}
	if tb, err = s.MoveTable(ctx, "ws", "x", Place{}); err != nil || tb.ProjectID != "" || tb.FolderID != "" {
		t.Fatalf("to no project: %+v %v", tb, err)
	}
	if _, err := s.MoveTable(ctx, "ws", "nope", Place{ProjectID: "p"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing table: %v", err)
	}
	// Rows are still found by name after a move.
	if _, err := s.Insert(ctx, "ws", "x", []map[string]any{{"a": "1"}}); err != nil {
		t.Fatal(err)
	}
}
