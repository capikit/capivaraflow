package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// The tools that make, turn off and delete the everyday things, and what each
// leaves in the log.
var mcpEveryday = []struct{ tool, action string }{
	{"create_project", "project.create"}, {"create_table", "table.create"},
	{"activate_workflow", "workflow.activate"}, {"delete_app", "app.delete"},
}

// An external agent makes a project with a table and an app in it, and
// deletes the app: the same as a person with capi, and in the log as MCP.
func TestMCPEverydayTools(t *testing.T) {
	s := restServer(t)
	mcp := s.restMCP(t, s.editorUser.ID)

	out, err := mcp("create_project", map[string]any{"name": " Harbor Coffee ", "description": "Orders and beans"})
	restHas(t, out, err, `"name": "Harbor Coffee"`, `"created": true`)
	var project struct{ ID string }
	if err := json.Unmarshal([]byte(out), &project); err != nil || project.ID == "" {
		t.Fatalf("no id: %v %s", err, out)
	}
	out, err = mcp("create_project", map[string]any{"name": "harbor coffee"})
	restHas(t, out, err, `"id": "`+project.ID+`"`, `"name": "Harbor Coffee"`, `"existed": true`)
	out, err = mcp("create_project", map[string]any{"description": "no name"})
	restFails(t, out, err, "name")
	out, err = mcp("list_projects", nil)
	restHas(t, out, err, "Orders and beans")

	columns := []any{map[string]any{"name": "drink", "type": "text"}, map[string]any{"name": "price", "type": "number"}}
	out, err = mcp("create_table", map[string]any{"name": "orders", "columns": columns, "project": "Harbor Coffee"})
	restHas(t, out, err, `"created": "orders"`, `"price"`)
	out, err = mcp("create_table", map[string]any{"name": "loose", "columns": columns})
	restHas(t, out, err, `"created": "loose"`)
	out, err = mcp("list_tables", map[string]any{"project": "Harbor Coffee"})
	restHas(t, out, err, "orders")
	if strings.Contains(out, "loose") {
		t.Fatalf("a table of no project: %s", out)
	}
	out, err = mcp("create_table", map[string]any{"name": "orders", "columns": columns})
	restFails(t, out, err, "already exists")
	out, err = mcp("create_table", map[string]any{"name": "other", "columns": columns, "project": "Nope"})
	restFails(t, out, err, `no project named "Nope"`)
	out, err = mcp("create_table", map[string]any{"name": "other", "columns": []any{map[string]any{"name": "a", "type": "colour"}}})
	restFails(t, out, err, "colour")

	page := map[string]any{"title": "Menu", "path": "", "blocks": []any{}}
	out, err = mcp("save_app", map[string]any{"app": map[string]any{"name": "Coffee menu", "slug": "menu", "projectId": project.ID, "pages": []any{page}}})
	restHas(t, out, err, `"saved": "menu"`)
	out, err = mcp("list_apps", nil)
	restHas(t, out, err, `"project": "Harbor Coffee"`)
	out, err = mcp("delete_app", map[string]any{"confirm_name": "Coffee menu"})
	restFails(t, out, err, "app is required")
	out, err = mcp("delete_app", map[string]any{"app": "nope", "confirm_name": "nope"})
	restFails(t, out, err, `app "nope": not found (see list_apps)`)
	out, err = mcp("delete_app", map[string]any{"app": "menu", "confirm_name": "menu"})
	restFails(t, out, err, `confirm_name must be exactly "Coffee menu"; nothing was deleted`)
	out, err = mcp("get_app", map[string]any{"app": "menu"})
	restHas(t, out, err, "Coffee menu")
	out, err = mcp("delete_app", map[string]any{"app": "menu", "confirm_name": "Coffee menu"})
	restHas(t, out, err, `deleted app "Coffee menu"`)
	out, err = mcp("list_apps", nil)
	restHas(t, out, err, "[]")
	out, err = mcp("list_tables", nil)
	restHas(t, out, err, "orders", "loose")
}

// An external agent turns a published workflow off and on again without
// deleting it; one never published is not turned on.
func TestMCPTurnsAWorkflowOnAndOff(t *testing.T) {
	s := restServer(t)
	mcp := s.restMCP(t, s.editorUser.ID)
	file := "workflow: Morning report\nsteps:\n  - name: Start\n    type: trigger.manual\n"
	out, err := mcp("apply_workflow", map[string]any{"yaml": file})
	restHas(t, out, err, "created")
	turn := func(on any) (string, error) {
		return mcp("activate_workflow", map[string]any{"workflow": "Morning report", "active": on})
	}
	out, err = turn(true)
	restFails(t, out, err, "publish the workflow before activating it")
	out, err = mcp("apply_workflow", map[string]any{"yaml": file, "publish": true})
	restHas(t, out, err, "and active")

	out, err = turn(false)
	restHas(t, out, err, `workflow "Morning report" is off`)
	out, err = mcp("get_workflow", map[string]any{"workflow": "Morning report"})
	restHas(t, out, err, "# state: published (not active)")
	out, err = turn(true)
	restHas(t, out, err, `workflow "Morning report" is on`)
	out, err = mcp("get_workflow", map[string]any{"workflow": "Morning report"})
	restHas(t, out, err, "# state: active")

	// What to do is said, never guessed.
	for _, on := range []any{nil, "off"} {
		out, err = turn(on)
		restFails(t, out, err, "active is required")
	}
	out, err = mcp("activate_workflow", map[string]any{"workflow": "nope", "active": false})
	restFails(t, out, err, `no workflow named "nope"`)
}

// Each of them asks for the role that the panel and capi ask for, and is in
// the log with the way it came.
func TestMCPEverydayToolsRolesAndLog(t *testing.T) {
	s := restServer(t)
	code, body := s.restDo(t, "POST", "/apps", s.editor, `{"name":"Menu","slug":"menu","pages":[{"title":"Menu","path":"","blocks":[]}]}`)
	restWant(t, code, body, http.StatusCreated)
	viewer, err := s.st.UserByEmail(t.Context(), "vi@example.com")
	if err != nil {
		t.Fatal(err)
	}
	look, change := s.restMCP(t, viewer.ID), s.restMCP(t, s.editorUser.ID)
	out, err := change("apply_workflow", map[string]any{"yaml": "workflow: Report\nsteps:\n  - name: Start\n    type: trigger.manual\n", "publish": true})
	restHas(t, out, err, "created")

	args := map[string]map[string]any{
		"create_project":    {"name": "Beans"},
		"create_table":      {"name": "beans", "columns": []any{map[string]any{"name": "origin", "type": "text"}}},
		"activate_workflow": {"workflow": "Report", "active": false},
		"delete_app":        {"app": "menu", "confirm_name": "Menu"},
	}
	for _, e := range mcpEveryday {
		before := len(s.restAudit(t, e.action))
		out, err := look(e.tool, args[e.tool])
		restFails(t, out, err, whoMay[domain.ActEdit])
		if n := len(s.restAudit(t, e.action)); n != before {
			t.Errorf("%s: a viewer's agent changed something", e.tool)
		}
		if out, err = change(e.tool, args[e.tool]); err != nil {
			t.Errorf("%s: %v %s", e.tool, err, out)
		}
		if evs := s.restAudit(t, e.action); len(evs) != before+1 || !slices.ContainsFunc(evs, func(ev domain.AuditEvent) bool { return ev.Via == "mcp" }) {
			t.Errorf("%s: in the log: %+v", e.tool, evs)
		}
	}
}
