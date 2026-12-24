package store

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// oldServer is a database written by an earlier release (testdata/*.sql,
// made-up data saved by that release's own code).
func oldServer(t *testing.T, file string) *Store {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", file))
	if err != nil {
		t.Fatal(err)
	}
	st, err := Open("sqlite", "file:"+filepath.Join(t.TempDir(), "old.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.db.ExecContext(context.Background(), string(b)); err != nil {
		t.Fatal(err)
	}
	return st
}

// What a server of an earlier release holds is there, readable, after the
// update.
func TestUpgradeKeepsData(t *testing.T) {
	ctx := context.Background()
	st := oldServer(t, "v0.1.45.sql")
	applied, err := st.Migrate(ctx)
	if err != nil || len(applied) == 0 {
		t.Fatalf("applied %v: %v", applied, err)
	}
	u, err := st.UserByEmail(ctx, "ana@example.com")
	must(t, err)
	list, err := st.UserWorkspaces(ctx, u.ID)
	if err != nil || len(list) != 1 || list[0].Name != "Home" {
		t.Fatalf("workspaces: %+v %v", list, err)
	}
	ws := list[0].ID
	projects, err := st.ListProjects(ctx, ws)
	must(t, err)
	shop := ""
	for _, p := range projects {
		if p.Name == "Shop" {
			shop = p.ID
		}
	}
	wfs, err := st.AllWorkflows(ctx)
	if err != nil || len(wfs) != 1 {
		t.Fatalf("workflows: %+v %v", wfs, err)
	}
	wf, err := st.Workflow(ctx, ws, wfs[0].ID)
	if err != nil || wf.Name != "Orders" || shop == "" || wf.ProjectID != shop || wf.PublishedVersionID == nil || len(wf.Graph.Nodes) != 2 || wf.Graph.Nodes[1].Params["url"] != "https://example.com" {
		t.Errorf("workflow: %+v %v", wf, err)
	}
	cred, err := st.Credential(ctx, ws, wf.Graph.Nodes[1].Credential)
	if err != nil || cred.Name != "lab" || string(cred.Data) != "sealed bytes" {
		t.Errorf("connection: %+v %v", cred, err)
	}
	app, err := st.App(ctx, ws, "shop")
	if err != nil || app.Access != "public" || len(app.Pages) != 1 || app.Pages[0].AllBlocks()[0].Props["text"] != "Welcome" {
		t.Errorf("app: %+v %v", app, err)
	}
	if v, err := st.Setting(ctx, "made.up"); err != nil || v != "kept" {
		t.Errorf("setting: %q %v", v, err)
	}
	var id string
	must(t, st.db.QueryRowContext(ctx, "SELECT id FROM executions").Scan(&id))
	ex, err := st.Execution(ctx, ws, id)
	if err != nil || ex.WorkflowID != wf.ID || len(ex.NodeRuns) != 1 || ex.NodeRuns[0].DurationMs != 12 {
		t.Errorf("execution: %+v %v", ex, err)
	}
	if again, err := st.Migrate(ctx); err != nil || len(again) != 0 {
		t.Errorf("a second start applied %v: %v", again, err)
	}
}

// A server stopped while it migrated starts again: the lock went with it,
// also the row earlier releases left.
func TestMigrateAfterAnInterruptedOne(t *testing.T) {
	ctx := context.Background()
	st := oldServer(t, "v0.1.45.sql")
	if _, err := st.db.ExecContext(ctx, "INSERT INTO bun_migration_locks (table_name) VALUES ('bun_migrations')"); err != nil {
		t.Fatal(err)
	}
	if applied, err := st.Migrate(ctx); err != nil || len(applied) == 0 {
		t.Fatalf("applied %v: %v", applied, err)
	}

	// While another server migrates, this one waits, and says so in the end.
	unlock, err := st.lockMigrations(ctx)
	must(t, err)
	old := migrationWait
	migrationWait = 300 * time.Millisecond
	defer func() { migrationWait = old }()
	if _, err := st.Migrate(ctx); err == nil || !strings.Contains(err.Error(), "another server is migrating") {
		t.Errorf("two at once: %v", err)
	}
	cut, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, err := st.lockMigrations(cut); err == nil {
		t.Error("a cancelled wait got the lock")
	}
	migrationWait = old
	go func() { time.Sleep(300 * time.Millisecond); unlock() }()
	if _, err := st.Migrate(ctx); err != nil {
		t.Errorf("after the other one: %v", err)
	}
}

// Going back a version works on the database the newer one left, and the
// older one can tell.
func TestNewerMigrations(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	if newer, err := st.NewerMigrations(ctx); err != nil || len(newer) != 0 {
		t.Fatalf("a database of this version: %v %v", newer, err)
	}
	if _, err := st.db.ExecContext(ctx, "INSERT INTO bun_migrations (name, group_id, migrated_at) VALUES ('29990101000001', 9, CURRENT_TIMESTAMP)"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if newer, err := st.NewerMigrations(ctx); err != nil || len(newer) != 1 || newer[0] != "29990101000001" {
		t.Errorf("got %v %v", newer, err)
	}
	st.Close()
	if _, err := st.NewerMigrations(ctx); err == nil {
		t.Error("a closed database answered")
	}
}

// The same lock on the other databases: CAPIVARAFLOW_TEST_DB_DRIVER and
// CAPIVARAFLOW_TEST_DB_DSN name an empty one to try it on.
func TestMigrationLockElsewhere(t *testing.T) {
	driver, dsn := os.Getenv("CAPIVARAFLOW_TEST_DB_DRIVER"), os.Getenv("CAPIVARAFLOW_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("no database named in CAPIVARAFLOW_TEST_DB_DSN")
	}
	ctx := context.Background()
	st, err := Open(driver, dsn)
	must(t, err)
	defer st.Close()
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	unlock, err := st.lockMigrations(ctx)
	must(t, err)
	old := migrationWait
	migrationWait = 300 * time.Millisecond
	defer func() { migrationWait = old }()
	if _, err := st.Migrate(ctx); err == nil {
		t.Error("two at once")
	}
	unlock()
	if _, err := st.Migrate(ctx); err != nil {
		t.Error(err)
	}
	// Times come back as exact as they were written, from any time zone.
	at := time.Date(2030, 1, 2, 3, 4, 5, 678901000, time.FixedZone("", -3*60*60))
	id := "exact-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	if _, err := st.db.NewInsert().Model(&agentTurnRow{ID: id, WorkspaceID: "w", ConversationID: "c", UserID: "u", Status: "done", StartedAt: at}).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	var got agentTurnRow
	if err := st.db.NewSelect().Model(&got).Where("id = ?", id).Scan(ctx); err != nil || !got.StartedAt.Equal(at) {
		t.Errorf("%v came back as %v (%v)", at, got.StartedAt, err)
	}
}
