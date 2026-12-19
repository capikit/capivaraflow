package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/container"
)

// restVolumes keeps volumes as folders and has no images.
type restVolumes struct{ folderVolumes }

func (restVolumes) Images(context.Context) ([]container.ImageInfo, error) { return nil, nil }

// restMCP calls an MCP tool with a key of the mcp scope of a user.
func (s *restSetup) restMCP(t *testing.T, userID string) func(tool string, args map[string]any) (string, error) {
	t.Helper()
	token, hash, err := auth.NewToken("lf_")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.CreateAPIKey(context.Background(), userID, "agent", token[:10], hash, []string{"mcp"}, false); err != nil {
		t.Fatal(err)
	}
	return func(tool string, args map[string]any) (string, error) {
		r := httptest.NewRequest("POST", "/mcp", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		return s.api.mcpTool(r, tool, args)
	}
}

func restHas(t *testing.T, out string, err error, wants ...string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%v (%s)", err, out)
	}
	has(t, out, wants...)
}

func restFails(t *testing.T, out string, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("want an error with %q, got %v (%s)", want, err, out)
	}
}

// The MCP infrastructure tools go through the REST API: each one's work
// and its errors.
func TestMCPInfraTools(t *testing.T) {
	s := restServer(t)
	s.api.Infra.Engine = restVolumes{folderVolumes{dir: t.TempDir()}}
	mcp := s.restMCP(t, s.ctlFixture.admin.ID)

	// infra_kinds: all, one (by any spelling), an unknown one.
	out, err := mcp("infra_kinds", map[string]any{})
	restHas(t, out, err, `"deployment"`, `"volume"`)
	out, err = mcp("infra_kinds", map[string]any{"kind": "Volumes"})
	restHas(t, out, err, `"name": "volume"`, `"write"`)
	if strings.Contains(out, `"name": "deployment"`) {
		t.Fatalf("one kind: %s", out)
	}
	out, err = mcp("infra_kinds", map[string]any{"kind": "gizmo"})
	restFails(t, out, err, `unknown kind "gizmo"`)

	// create_infra: dry run, for real, several documents refused, bad YAML.
	out, err = mcp("create_infra", map[string]any{"yaml": "kind: volume\nname: data\n", "dry_run": true})
	restHas(t, out, err, `"dryRun": true`)
	out, err = mcp("create_infra", map[string]any{"yaml": "kind: volume\nname: data\nsizeMb: 5\n"})
	restHas(t, out, err, `"action": "created"`)
	out, err = mcp("create_infra", map[string]any{"yaml": "kind: config\nname: site\ndata:\n  MODE: blue\n"})
	restHas(t, out, err, `"action": "created"`)
	out, err = mcp("create_infra", map[string]any{"yaml": "kind: volume\nname: a\n---\nkind: volume\nname: b\n"})
	restFails(t, out, err, "apply_infra takes several")
	out, err = mcp("create_infra", map[string]any{"yaml": "kind: [broken"})
	if err == nil {
		t.Fatalf("broken YAML: %s", out)
	}
	out, err = mcp("create_infra", map[string]any{"yaml": "kind: volume\nname: data\n"})
	if err == nil {
		t.Fatalf("a second volume with the same name: %s", out)
	}

	// list_infra: everything, one kind, one project, an unknown kind.
	out, err = mcp("list_infra", map[string]any{})
	restHas(t, out, err, `"data"`, `"site"`)
	out, err = mcp("list_infra", map[string]any{"kind": "config"})
	restHas(t, out, err, `"site"`)
	if strings.Contains(out, `"data"`) {
		t.Fatalf("configs only: %s", out)
	}
	out, err = mcp("list_infra", map[string]any{"project": "General"})
	restHas(t, out, err, `"resources"`)
	out, err = mcp("list_infra", map[string]any{"kind": "gizmo"})
	restFails(t, out, err, "unknown kind")

	// get_infra: YAML with the status; a missing one.
	out, err = mcp("get_infra", map[string]any{"kind": "config", "name": "site"})
	restHas(t, out, err, "kind: config", "MODE: blue", "# status:")
	out, err = mcp("get_infra", map[string]any{"kind": "config", "name": "ghost"})
	restFails(t, out, err, "not found")

	// edit_infra: the changed fields as YAML.
	out, err = mcp("edit_infra", map[string]any{"kind": "volume", "name": "data", "changes": "kind: volume\nname: data\nsizeMb: 9\n", "dry_run": true})
	restHas(t, out, err, `"dryRun": true`, "sizeMb")
	out, err = mcp("edit_infra", map[string]any{"kind": "volume", "name": "data", "changes": "kind: volume\nname: data\nsizeMb: 9\n"})
	restHas(t, out, err, `"action": "updated"`)
	out, err = mcp("edit_infra", map[string]any{"kind": "volume", "name": "ghost", "changes": "kind: volume\nname: ghost\nsizeMb: 9\n"})
	restFails(t, out, err, "not found")

	// apply_infra and diff_infra.
	doc := "kind: volume\nname: more\n---\nkind: config\nname: site\ndata:\n  MODE: green\n"
	out, err = mcp("diff_infra", map[string]any{"yaml": doc})
	restHas(t, out, err, `"results"`, `"created"`, `"updated"`)
	out, err = mcp("apply_infra", map[string]any{"yaml": doc, "dry_run": true})
	restHas(t, out, err, `"dryRun": true`)
	out, err = mcp("apply_infra", map[string]any{"yaml": doc})
	restHas(t, out, err, `"created"`, `"updated"`)
	out, err = mcp("apply_infra", map[string]any{"yaml": ""})
	restFails(t, out, err, "nothing to apply")

	// infra_action: on a resource, on a whole kind, and errors.
	out, err = mcp("infra_action", map[string]any{"kind": "volume", "name": "data", "action": "write", "args": map[string]any{"path": "a.txt", "content": "hello"}})
	restHas(t, out, err)
	out, err = mcp("infra_action", map[string]any{"kind": "volume", "name": "data", "action": "read", "args": map[string]any{"path": "a.txt"}})
	restHas(t, out, err, "hello")
	out, err = mcp("infra_action", map[string]any{"kind": "volume", "name": "data", "action": "remove", "args": map[string]any{"path": "a.txt"}, "dry_run": true})
	_ = out
	out, err = mcp("infra_action", map[string]any{"kind": "volume", "name": "data", "action": "explode"})
	restFails(t, out, err, "explode")
	out, err = mcp("infra_action", map[string]any{"kind": "image", "action": "tag"})
	restFails(t, out, err, "needs a name")

	// delete_infra: dry run, for real, missing.
	out, err = mcp("delete_infra", map[string]any{"kind": "volume", "name": "more", "dry_run": true})
	restHas(t, out, err, `"dryRun": true`)
	out, err = mcp("delete_infra", map[string]any{"kind": "volume", "name": "more"})
	restHas(t, out, err, `"deleted"`)
	out, err = mcp("delete_infra", map[string]any{"kind": "volume", "name": "more"})
	restFails(t, out, err, "not found")

	// The audit log says the changes came through MCP.
	evs := s.restAudit(t, "infra.volume.deleted")
	if len(evs) != 1 || evs[0].Via != "mcp" {
		t.Fatalf("audit: %+v", evs)
	}
	var d map[string]any
	if b, _ := json.Marshal(evs[0].Details); json.Unmarshal(b, &d) != nil || d["via"] != "api" {
		t.Fatalf("details: %+v", evs[0].Details)
	}
}

// An editor's agent cannot touch secrets; a viewer's cannot change anything.
func TestMCPInfraRoles(t *testing.T) {
	s := restServer(t)
	ed := s.restMCP(t, s.editorUser.ID)
	out, err := ed("create_infra", map[string]any{"yaml": "kind: secret\nname: db\ndata:\n  A: b\n"})
	restFails(t, out, err, "cannot change")
	out, err = ed("apply_infra", map[string]any{"yaml": "kind: secret\nname: db\ndata:\n  A: b\n"})
	restFails(t, out, err, "cannot change secrets")
	out, err = ed("create_infra", map[string]any{"yaml": "kind: volume\nname: ok\n"})
	restHas(t, out, err, "created")

	// A kind that fails to list is left out of the list of everything, and
	// its error comes back when it is asked for alone.
	s.api.Infra.Engine = brokenImages{}
	out, err = ed("list_infra", map[string]any{})
	restHas(t, out, err, `"ok"`)
	out, err = ed("list_infra", map[string]any{"kind": "image"})
	restFails(t, out, err, "something went wrong")
}
