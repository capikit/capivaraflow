package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/domain"
)

// Tables belong to a project and a folder, like workflows: the CLI creates,
// lists, filters and moves them through the API, the place is checked
// against the workspace, and a project or folder that holds tables is not
// deleted.
func TestTablesInProjects(t *testing.T) {
	f := ctlServer(t)
	ctx := context.Background()
	ctlOK(t, "workspace", "project", "create", "Finance")
	ctlOK(t, "workspace", "project", "create", "Ops")
	ctlOK(t, "workspace", "folder", "create", "Reports", "--project", "Finance")
	ctlOK(t, "workspace", "folder", "create", "Daily", "--parent", "Reports", "--project", "Finance")
	ctlOK(t, "workspace", "folder", "create", "Logs", "--project", "Ops")

	// A table from before projects: no project.
	if _, err := f.api.UserData.CreateTable(ctx, f.ws, "legacy", nil); err != nil {
		t.Fatal(err)
	}
	ctlOK(t, "table", "create", "invoices", "--column", "total:number", "--project", "Finance", "--folder", "Reports/Daily")
	ctlOK(t, "table", "create", "incidents", "--project", "Ops")

	// From a file, whose first line names the columns.
	file := filepath.Join(t.TempDir(), "visits.csv")
	if err := os.WriteFile(file, []byte("Name;Came\nAna;sim\nBruno;não\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctlOK(t, "table", "import", "visits", file, "--create", "--project", "Finance", "--folder", "Reports")
	if tb, _ := f.api.UserData.GetTable(ctx, f.ws, "visits"); tb.ProjectID == "" || tb.FolderID == "" || len(tb.Columns) != 2 || tb.Columns[1].Type != "boolean" {
		t.Fatalf("a table made from a file: %+v", tb)
	}
	ctlFails(t, "no project", "table", "import", "elsewhere", file, "--create", "--project", "Nope")
	ctlOK(t, "table", "delete", "visits", "--yes")

	list := ctlOK(t, "table")
	has(t, list, "PROJECT", "FOLDER", "legacy", "invoices", "Finance", "Reports/Daily", "incidents", "Ops")
	fin := ctlOK(t, "table", "--project", "Finance")
	has(t, fin, "invoices")
	if strings.Contains(fin, "incidents") || strings.Contains(fin, "legacy") {
		t.Fatalf("--project Finance:\n%s", fin)
	}
	if none := ctlOK(t, "table", "--project", "none"); !strings.Contains(none, "legacy") || strings.Contains(none, "invoices") {
		t.Fatalf("--project none:\n%s", none)
	}
	ctlFails(t, "no project", "table", "--project", "Nope")

	// Names stay unique in the workspace, whatever the project.
	ctlFails(t, "already exists", "table", "create", "invoices", "--project", "Ops")

	// The place is checked: a folder of another project, a project of
	// another workspace, a folder without a project.
	pid := func(name string) string {
		ps, _ := f.st.ListProjects(ctx, f.ws)
		for _, p := range ps {
			if p.Name == name {
				return p.ID
			}
		}
		t.Fatalf("no project %s", name)
		return ""
	}
	folderID := func(project, name string) string {
		fs, _ := f.st.ListFolders(ctx, pid(project))
		for _, x := range fs {
			if x.Name == name {
				return x.ID
			}
		}
		t.Fatalf("no folder %s", name)
		return ""
	}
	other, err := f.st.CreateWorkspace(ctx, "Other", f.admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	foreign := &domain.Project{WorkspaceID: other.ID, Name: "Theirs"}
	if err := f.st.CreateProject(ctx, foreign); err != nil {
		t.Fatal(err)
	}
	for _, body := range []map[string]any{
		{"projectId": pid("Ops"), "folderId": folderID("Finance", "Reports")},
		{"projectId": foreign.ID},
		{"projectId": "", "folderId": folderID("Ops", "Logs")},
		{"folderId": folderID("Ops", "Logs")}, // invoices is in Finance
	} {
		if code := f.patch(t, "/tables/invoices", body); code != 400 {
			t.Fatalf("PATCH %v: %d, want 400", body, code)
		}
	}
	if code := f.post(t, "/tables", map[string]any{"name": "x", "projectId": foreign.ID}); code != 400 {
		t.Fatalf("create in a foreign project: %d", code)
	}

	// Moving keeps the name, the rows and the steps that use it.
	if _, err := f.api.UserData.Insert(ctx, f.ws, "invoices", []map[string]any{{"total": 10}}); err != nil {
		t.Fatal(err)
	}
	ctlOK(t, "table", "move", "invoices", "--project", "Ops", "--folder", "Logs")
	tb, _ := f.api.UserData.GetTable(ctx, f.ws, "invoices")
	if tb.ProjectID != pid("Ops") || tb.FolderID != folderID("Ops", "Logs") || tb.Rows != 1 {
		t.Fatalf("moved: %+v", tb)
	}
	ctlOK(t, "table", "move", "invoices", "--root")
	if tb, _ = f.api.UserData.GetTable(ctx, f.ws, "invoices"); tb.ProjectID != pid("Ops") || tb.FolderID != "" {
		t.Fatalf("to root: %+v", tb)
	}
	ctlOK(t, "table", "move", "legacy", "--project", "Finance", "--folder", "Daily")
	if _, err := f.api.UserData.Insert(ctx, f.ws, "legacy", []map[string]any{}); err != nil {
		t.Fatal(err)
	}
	var moves int
	events, _ := f.st.ListAudit(ctx, domain.AuditQuery{WorkspaceID: f.ws, Limit: 100})
	for _, e := range events {
		if e.Action == "table.move" {
			moves++
		}
	}
	if moves != 3 {
		t.Fatalf("%d table.move events, want 3", moves)
	}

	// A project or folder with tables is not deleted; the tables are not lost.
	ctlFails(t, "tables first", "workspace", "project", "rm", "Ops", "--yes")
	ctlFails(t, "not empty", "workspace", "folder", "rm", "Daily", "--project", "Finance")
	ctlOK(t, "table", "move", "invoices", "--no-project")
	ctlOK(t, "table", "move", "incidents", "--no-project")
	ctlOK(t, "workspace", "folder", "rm", "Logs", "--project", "Ops")
	ctlOK(t, "workspace", "project", "rm", "Ops", "--yes")
	if l, _ := f.api.UserData.ListTables(ctx, f.ws); len(l) != 3 {
		t.Fatalf("tables after deleting the project: %+v", l)
	}
}

// A table file carries its project and folder; export and apply round-trip it.
func TestTableFileWithProject(t *testing.T) {
	f := ctlServer(t)
	dir := t.TempDir()
	ctlOK(t, "workspace", "project", "create", "Finance")
	ctlOK(t, "workspace", "folder", "create", "Reports", "--project", "Finance")
	p := filepath.Join(dir, "t.yaml")
	if err := os.WriteFile(p, []byte("table: quotes\nproject: Finance\nfolder: Reports\ncolumns:\n  - { name: coin, type: text }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	has(t, ctlOK(t, "apply", "-f", p), "created")
	out := ctlOK(t, "export", "--kind", "table", "quotes")
	has(t, out, "table: quotes", "project: Finance", "folder: Reports", "name: coin")
	has(t, ctlOK(t, "apply", "-f", p), "unchanged")

	// Moved elsewhere, the file brings it back; without project: it stays.
	ctlOK(t, "table", "move", "quotes", "--no-project")
	has(t, ctlOK(t, "apply", "-f", p, "--dry-run"), "table/quotes would be updated", "project: \"Finance/Reports\"")
	has(t, ctlOK(t, "apply", "-f", p), "moved to project Finance")
	tb, _ := f.api.UserData.GetTable(context.Background(), f.ws, "quotes")
	if tb.ProjectID == "" || tb.FolderID == "" {
		t.Fatalf("after apply: %+v", tb)
	}
	if err := os.WriteFile(p, []byte("table: quotes\ncolumns:\n  - { name: coin, type: text }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	has(t, ctlOK(t, "apply", "-f", p), "unchanged")
	// A table in no project exports without the keys.
	if err := os.WriteFile(p, []byte("table: loose\ncolumns: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctlOK(t, "apply", "-f", p)
	if out := ctlOK(t, "export", "--kind", "table", "loose"); strings.Contains(out, "project") {
		t.Fatalf("loose:\n%s", out)
	}
}

// MCP's list_tables names each table's project and filters by it.
func TestMCPListTablesByProject(t *testing.T) {
	f := ctlServer(t)
	ctlOK(t, "workspace", "project", "create", "Finance")
	ctlOK(t, "workspace", "folder", "create", "Reports", "--project", "Finance")
	ctlOK(t, "table", "create", "invoices", "--project", "Finance", "--folder", "Reports")
	ctlOK(t, "table", "create", "loose")
	token, hash, err := auth.NewToken("lf_")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.CreateAPIKey(context.Background(), f.admin.ID, "agent", token[:10], hash, []string{"mcp"}, false); err != nil {
		t.Fatal(err)
	}
	call := func(args map[string]any) []map[string]any {
		t.Helper()
		r := httptest.NewRequest("POST", "/mcp", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		out, err := f.api.mcpTool(r, "list_tables", args)
		if err != nil {
			t.Fatal(err)
		}
		var list []map[string]any
		if err := json.Unmarshal([]byte(out), &list); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return list
	}
	all := call(map[string]any{})
	if len(all) != 2 {
		t.Fatalf("all: %v", all)
	}
	fin := call(map[string]any{"project": "finance"})
	if len(fin) != 1 || fin[0]["name"] != "invoices" || fin[0]["project"] != "Finance" || fin[0]["folder"] != "Reports" {
		t.Fatalf("finance: %v", fin)
	}
	none := call(map[string]any{"project": "none"})
	if len(none) != 1 || none[0]["name"] != "loose" || none[0]["project"] != nil {
		t.Fatalf("none: %v", none)
	}
	r := httptest.NewRequest("POST", "/mcp", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	if _, err := f.api.mcpTool(r, "list_tables", map[string]any{"project": "Nope"}); err == nil {
		t.Fatal("unknown project accepted")
	}
}

// send calls the workspace's API with the CLI's key and returns the status.
func (f *ctlFixture) send(t *testing.T, method, path string, body any) int {
	t.Helper()
	b, _ := json.Marshal(body)
	req, err := http.NewRequest(method, f.server+"/api/v1/workspaces/"+f.ws+path, bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv("CAPIVARAFLOW_TOKEN"))
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func (f *ctlFixture) patch(t *testing.T, path string, body any) int {
	return f.send(t, "PATCH", path, body)
}

func (f *ctlFixture) post(t *testing.T, path string, body any) int {
	return f.send(t, "POST", path, body)
}

// get reads a workspace route with the CLI's key into out.
func (f *ctlFixture) get(t *testing.T, path string, out any) int {
	t.Helper()
	req, _ := http.NewRequest("GET", f.server+"/api/v1/workspaces/"+f.ws+path, nil)
	req.Header.Set("Authorization", "Bearer "+os.Getenv("CAPIVARAFLOW_TOKEN"))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if out != nil {
		json.NewDecoder(res.Body).Decode(out)
	}
	return res.StatusCode
}
