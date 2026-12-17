package api

import (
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

func (f *ctlFixture) projectID(t *testing.T, name string) string {
	t.Helper()
	ps, _ := f.st.ListProjects(context.Background(), f.ws)
	for _, p := range ps {
		if p.Name == name {
			return p.ID
		}
	}
	t.Fatalf("no project %s", name)
	return ""
}

func names(t *testing.T, f *ctlFixture, path string) string {
	t.Helper()
	var list []map[string]any
	if code := f.get(t, path, &list); code != 200 {
		t.Fatalf("GET %s: %d", path, code)
	}
	var out []string
	for _, x := range list {
		out = append(out, x["name"].(string))
	}
	return strings.Join(out, ",")
}

// Apps and infrastructure sit in projects: lists filter by project, a move
// is checked against the workspace and audited, files carry project:, and
// a project that still holds them is not deleted.
func TestInfraInProjects(t *testing.T) {
	f := ctlServer(t)
	ctx := context.Background()
	dir := t.TempDir()
	ctlOK(t, "projects", "create", "Shop")
	ctlOK(t, "projects", "create", "Ops")
	shop, ops := f.projectID(t, "Shop"), f.projectID(t, "Ops")
	other, err := f.st.CreateWorkspace(ctx, "Other", f.admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	foreign := &domain.Project{WorkspaceID: other.ID, Name: "Theirs"}
	if err := f.st.CreateProject(ctx, foreign); err != nil {
		t.Fatal(err)
	}

	// An application from before: no project.
	if _, _, err := f.st.SaveService(ctx, domain.Service{WorkspaceID: f.ws, Name: "legacy", Image: "nginx", Replicas: 1}); err != nil {
		t.Fatal(err)
	}
	// An app in Shop; another workspace's project is refused.
	page := []map[string]any{{"title": "Home", "sections": []any{}}}
	if code := f.post(t, "/apps", map[string]any{"name": "Landing", "slug": "landing", "access": "internal", "pages": page, "projectId": shop}); code != 201 {
		t.Fatalf("create app: %d", code)
	}
	if code := f.post(t, "/apps", map[string]any{"name": "X", "slug": "x", "access": "internal", "pages": page, "projectId": foreign.ID}); code != 400 {
		t.Fatalf("app in a foreign project: %d", code)
	}

	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	route := write("route.yaml", "route: landing\nproject: Shop\nhost: shop.example.com\nto: { app: landing }\n")
	has(t, mustCLI(t, "apply", "-f", route), "created")
	has(t, mustCLI(t, "apply", "-f", write("job.yaml", "job: nightly\nimage: busybox\nvolumes: [{ source: scratch, target: /s }]\n")), "created")
	has(t, mustCLI(t, "apply", "-f", write("ops.yaml", "job: backup\nimage: busybox\nvolumes: [{ source: dumps, target: /d }]\n"), "--project", "Ops"), "created")
	if out, err := infraCLI(t, "apply", "-f", write("bad.yaml", "job: bad\nproject: Nope\nimage: busybox\n")); err == nil {
		t.Fatalf("unknown project: %v\n%s", err, out)
	}

	// Lists filter by project id, name or none.
	if got := names(t, f, "/routes?project=Shop"); got != "landing" {
		t.Fatalf("routes of Shop: %s", got)
	}
	if got := names(t, f, "/routes?project="+ops); got != "" {
		t.Fatalf("routes of Ops: %s", got)
	}
	if got := names(t, f, "/jobs?project=none"); got != "nightly" {
		t.Fatalf("jobs in no project: %s", got)
	}
	if got := names(t, f, "/jobs?project=ops"); got != "backup" {
		t.Fatalf("jobs of Ops: %s", got)
	}
	if got := names(t, f, "/volumes?project=Ops"); got != "dumps" { // a new volume goes with what mounts it
		t.Fatalf("volumes of Ops: %s", got)
	}
	// (Without containers this server lists no applications; the CLI test
	// over the built-in engine covers that list.)
	if got := names(t, f, "/apps?project=Shop"); got != "Landing" {
		t.Fatalf("apps of Shop: %s", got)
	}
	if code := f.get(t, "/jobs?project=Nope", nil); code != 400 {
		t.Fatalf("unknown project filter: %d", code)
	}
	has(t, mustCLI(t, "jobs"), "PROJECT", "nightly", "backup", "Ops")
	has(t, mustCLI(t, "volumes", "--project", "none"), "PROJECT", "scratch")

	// Moves: checked against the workspace, audited.
	for _, c := range []struct {
		path string
		body map[string]any
		code int
	}{
		{"/services/legacy/move", map[string]any{"projectId": shop}, 200},
		{"/services/legacy/move", map[string]any{"projectId": foreign.ID}, 400},
		{"/services/legacy/move", map[string]any{"projectId": "nope"}, 400},
		{"/services/legacy/move", map[string]any{}, 400},
		{"/services/ghost/move", map[string]any{"projectId": shop}, 404},
		{"/volumes/scratch/move", map[string]any{"projectId": ops}, 200},
		{"/apps/landing/move", map[string]any{"projectId": ops}, 200},
		{"/apps/landing/move", map[string]any{"projectId": foreign.ID}, 400},
	} {
		if code := f.post(t, c.path, c.body); code != c.code {
			t.Fatalf("POST %s %v: %d, want %d", c.path, c.body, code, c.code)
		}
	}
	mustCLI(t, "jobs", "move", "nightly", "--project", "Shop")
	if j, _ := f.st.Job(ctx, f.ws, "nightly"); j.ProjectID != shop {
		t.Fatalf("job after move: %q", j.ProjectID)
	}
	if s, _ := f.st.Service(ctx, f.ws, "legacy"); s.ProjectID != shop || s.Name != "legacy" {
		t.Fatalf("application after move: %+v", s)
	}
	moves := map[string]int{}
	events, _ := f.st.ListAudit(ctx, domain.AuditQuery{WorkspaceID: f.ws, Limit: 200})
	for _, e := range events {
		if strings.HasSuffix(e.Action, ".move") {
			moves[e.Action]++
		}
	}
	if moves["infra.application.move"] != 1 || moves["infra.volume.move"] != 1 || moves["infra.job.move"] != 1 || moves["app.move"] != 1 {
		t.Fatalf("move events: %v", moves)
	}

	// Counts on the project.
	var detail struct {
		Counts map[string]int `json:"counts"`
	}
	f.get(t, "/projects/"+shop, &detail)
	if detail.Counts["infra"] != 3 || detail.Counts["applications"] != 1 || detail.Counts["routes"] != 1 || detail.Counts["jobs"] != 1 || detail.Counts["apps"] != 0 {
		t.Fatalf("counts of Shop: %v", detail.Counts)
	}

	// Files round-trip the project; a file without project: leaves it.
	out := ctlOK(t, "export", "--kind", "route", "landing")
	if !strings.HasPrefix(out, "route: landing\nproject: Shop\n") {
		t.Fatalf("export:\n%s", out)
	}
	exported := write("exported.yaml", out)
	has(t, mustCLI(t, "apply", "-f", exported), "unchanged")
	mustCLI(t, "routes", "move", "landing", "--no-project")
	has(t, mustCLI(t, "apply", "-f", exported, "--dry-run"), "would be updated")
	has(t, mustCLI(t, "apply", "-f", exported), "updated")
	if r, _ := f.st.Route(ctx, f.ws, "landing"); r.ProjectID != shop {
		t.Fatalf("route after apply: %q", r.ProjectID)
	}
	has(t, mustCLI(t, "apply", "-f", write("plain.yaml", "route: landing\nhost: shop.example.com\nto: { app: landing }\n")), "unchanged")
	if r, _ := f.st.Route(ctx, f.ws, "landing"); r.ProjectID != shop {
		t.Fatalf("a file without project: moved the route: %q", r.ProjectID)
	}
	// An app file names its project too.
	app := ctlOK(t, "export", "--kind", "app", "landing")
	has(t, app, "app: Landing\nproject: Ops\n")
	appFile := write("app.yaml", strings.Replace(app, "project: Ops", "project: Shop", 1))
	ctlOK(t, "apply", "-f", appFile)
	if a, _ := f.st.App(ctx, f.ws, "landing"); a.ProjectID != shop {
		t.Fatalf("app after apply: %q", a.ProjectID)
	}

	// A project that holds apps or infrastructure is not deleted.
	ctlFails(t, "apps first", "projects", "rm", "Shop", "--yes")
	has(t, ctlOK(t, "apps", "move", "landing", "--no-project"), "out of its project")
	has(t, ctlOK(t, "projects"), "INFRA")
	ctlFails(t, "infrastructure", "projects", "rm", "Shop", "--yes")
	for _, p := range []string{"/services/legacy/move", "/routes/landing/move", "/jobs/nightly/move"} {
		if code := f.post(t, p, map[string]any{"projectId": ""}); code != 200 {
			t.Fatalf("%s: %d", p, code)
		}
	}
	ctlOK(t, "projects", "rm", "Shop", "--yes")
	if l, _ := f.st.Services(ctx, f.ws, ""); len(l) != 1 {
		t.Fatalf("applications after deleting the project: %+v", l)
	}
}

// MCP's list_infra names each resource's project and filters by it.
func TestMCPListInfraByProject(t *testing.T) {
	f := ctlServer(t)
	ctx := context.Background()
	ctlOK(t, "projects", "create", "Shop")
	shop := f.projectID(t, "Shop")
	for _, j := range []domain.Job{{WorkspaceID: f.ws, Name: "in-shop", Image: "busybox", ProjectID: shop}, {WorkspaceID: f.ws, Name: "loose", Image: "busybox"}} {
		if _, err := f.st.SaveJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	token, hash, err := auth.NewToken("lf_")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.CreateAPIKey(ctx, f.admin.ID, "agent", token[:10], hash, []string{"mcp"}, false); err != nil {
		t.Fatal(err)
	}
	call := func(args map[string]any) ([]map[string]any, error) {
		r := httptest.NewRequest("POST", "/mcp", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		out, err := f.api.mcpTool(r, "list_infra", args)
		if err != nil {
			return nil, err
		}
		var v struct {
			Jobs []map[string]any `json:"jobs"`
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return v.Jobs, nil
	}
	all, err := call(map[string]any{})
	if err != nil || len(all) != 2 {
		t.Fatalf("all: %v %v", all, err)
	}
	in, _ := call(map[string]any{"project": "shop"})
	if len(in) != 1 || in[0]["name"] != "in-shop" || in[0]["project"] != "Shop" {
		t.Fatalf("shop: %v", in)
	}
	none, _ := call(map[string]any{"project": "none"})
	if len(none) != 1 || none[0]["name"] != "loose" || none[0]["project"] != nil {
		t.Fatalf("none: %v", none)
	}
	if _, err := call(map[string]any{"project": "Nope"}); err == nil {
		t.Fatal("unknown project accepted")
	}
}
