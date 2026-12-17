package agent

import (
	"context"
	"path/filepath"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/store"
	"capivaraflow/internal/userdata"
)

// A table the assistant creates while building a workflow goes into that
// workflow's project.
func TestCreateTableGoesIntoTheWorkflowsProject(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db")+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	u := &domain.User{Email: "a@example.test", Name: "A", PasswordHash: "x"}
	ws, err := st.Bootstrap(ctx, u, "W")
	if err != nil {
		t.Fatal(err)
	}
	p := &domain.Project{WorkspaceID: ws.ID, Name: "Billing"}
	if err := st.CreateProject(ctx, p); err != nil {
		t.Fatal(err)
	}
	wf := &domain.Workflow{WorkspaceID: ws.ID, ProjectID: p.ID, Name: "Invoices"}
	if err := st.CreateWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	data := userdata.New(t.TempDir())
	defer data.Close()
	a := &Agent{store: st, bus: eventbus.New(), asks: map[string]*interaction{}, data: data}
	r := &run{a: a, ctx: ctx, wsID: ws.ID, wfID: wf.ID, user: *u, opts: Options{Mode: domain.AgentAuto}}
	if _, err := r.createTable(map[string]any{"name": "invoices", "columns": []any{map[string]any{"name": "total", "type": "number"}}}); err != nil {
		t.Fatal(err)
	}
	tb, err := data.GetTable(ctx, ws.ID, "invoices")
	if err != nil || tb.ProjectID != p.ID || tb.FolderID != "" {
		t.Fatalf("table: %+v %v", tb, err)
	}
	got, err := r.listTables(nil)
	if err != nil {
		t.Fatal(err)
	}
	if l := got.(map[string]any)["tables"].([]map[string]any); len(l) != 1 || l[0]["inThisProject"] != true {
		t.Fatalf("list: %v", got)
	}
}
