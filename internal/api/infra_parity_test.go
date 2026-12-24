package api

import (
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/ctl"
	"capivaraflow/internal/infra/resource"
)

// Everything the kinds catalog holds is reachable from every way in: capi
// has a command per kind, verb and action; the REST API serves the catalog
// and has a route for every kind of action; MCP takes every kind. A kind,
// verb or action added to the catalog without one of them fails here.
func TestInfraParity(t *testing.T) {
	f := ctlServer(t)

	// capi <kind> <verb|action>.
	cmds := map[string][]string{}
	for _, c := range ctl.KindCommands() {
		for _, sub := range c.Commands() {
			cmds[c.Name()] = append(cmds[c.Name()], sub.Name())
			if c.Name() == "volume" && sub.Name() == "file" { // the actions on its files are a group
				for _, f := range sub.Commands() {
					cmds["volume file"] = append(cmds["volume file"], f.Name())
				}
			}
		}
	}
	for _, k := range resource.Kinds() {
		want := []string{"list", "show"}
		if k.Create {
			verb := "create"
			if k.Name == "container" {
				verb = "run" // create is another word for it
			}
			want = append(want, verb)
		}
		if k.Edit {
			want = append(want, "edit")
		}
		if k.Delete {
			want = append(want, "delete")
		}
		for _, a := range k.Actions {
			if verb := map[string]string{"files": "list", "read": "show", "write": "write", "remove": "delete"}[a.Name]; k.Name == "volume" && verb != "" {
				if !slices.Contains(cmds["volume file"], verb) {
					t.Errorf("capi volume file %s is missing (has %v)", verb, cmds["volume file"])
				}
				continue
			}
			want = append(want, a.Name)
		}
		for _, w := range want {
			if !slices.Contains(cmds[k.Name], w) {
				t.Errorf("capi %s %s is missing (has %v)", k.Name, w, cmds[k.Name])
			}
		}
	}

	// REST: the catalog as the server serves it, and a route for each mode.
	code, body, _ := doReq(t, "GET", f.server+"/api/v1/workspaces/"+f.ws+"/infra/kinds", os.Getenv("CAPIVARAFLOW_TOKEN"), nil)
	var served []resource.Kind
	if code != http.StatusOK || json.Unmarshal([]byte(body), &served) != nil {
		var wrapped struct{ Kinds []resource.Kind }
		if json.Unmarshal([]byte(body), &wrapped) != nil || len(wrapped.Kinds) == 0 {
			t.Fatalf("kinds: %d %s", code, body)
		}
		served = wrapped.Kinds
	}
	if len(served) != len(resource.Kinds()) {
		t.Fatalf("served %d kinds, the catalog has %d", len(served), len(resource.Kinds()))
	}
	routes := map[string]bool{}
	chi.Walk(f.api.Handler().(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		routes[method+" "+strings.TrimSuffix(route, "/")] = true
		return nil
	})
	base := "/api/v1/workspaces/{ws}/infra/{kind}"
	for _, r := range []string{"GET " + base, "POST " + base, "POST " + base + "/actions/{action}",
		"GET " + base + "/{name}", "PATCH " + base + "/{name}", "DELETE " + base + "/{name}",
		"POST " + base + "/{name}/actions/{action}", "GET " + base + "/{name}/logs", "POST " + base + "/{name}/exec"} {
		if !routes[r] {
			t.Errorf("no route %s", r)
		}
	}
	for _, k := range resource.Kinds() {
		for _, a := range k.Actions {
			if a.Mode == resource.ModeTerminal || a.Mode == resource.ModeTunnel {
				if !routes["GET "+base+"/{name}/"+a.Name] {
					t.Errorf("%s %s opens a connection but has no GET route", k.Name, a.Name)
				}
			}
		}
	}

	// MCP: the infrastructure tools, and every kind in their enums.
	tools := map[string]mcpTool{}
	for _, tl := range mcpTools() {
		tools[tl.Name] = tl
	}
	for _, name := range []string{"infra_kinds", "list_infra", "get_infra", "create_infra", "edit_infra", "delete_infra", "apply_infra", "diff_infra", "infra_action"} {
		if _, ok := tools[name]; !ok {
			t.Errorf("MCP has no %s", name)
		}
	}
	props, _ := tools["get_infra"].InputSchema["properties"].(map[string]any)
	kind, _ := props["kind"].(map[string]any)
	enum, _ := kind["enum"].([]string)
	if !slices.Equal(enum, resource.KindNames()) {
		t.Errorf("get_infra kinds %v, catalog %v", enum, resource.KindNames())
	}
}
