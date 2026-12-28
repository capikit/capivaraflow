package ctl

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// A workflow that manages infrastructure is deleted only with a choice of
// what happens to it; orphans lists what workflows let go.
func TestWorkflowDeleteAndOrphans(t *testing.T) {
	var mu sync.Mutex
	var deleted []string
	held := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		send := func(v any) { json.NewEncoder(w).Encode(v) }
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/workspaces/" + testWorkspace + "/workflows":
			send([]map[string]any{{"id": "wf1", "name": "Shop"}})
		case "GET /api/v1/workspaces/" + testWorkspace + "/workflows/wf1/infra":
			if held {
				send([]map[string]any{{"kind": "container", "name": "api"}, {"kind": "volume", "name": "data"}})
			} else {
				send([]any{})
			}
		case "DELETE /api/v1/workspaces/" + testWorkspace + "/workflows/wf1":
			deleted = append(deleted, r.URL.RawQuery)
			w.WriteHeader(http.StatusNoContent)
		case "GET /api/v1/workspaces/" + testWorkspace + "/infra/orphans":
			send([]map[string]any{{"kind": "volume", "name": "data", "meta": map[string]any{"releasedFrom": "Shop", "createdAt": "2026-12-01T00:00:00Z"}}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	scratch(t)
	t.Setenv("CAPIVARAFLOW_SERVER", srv.URL)
	t.Setenv("CAPIVARAFLOW_TOKEN", "lf_ok")
	t.Setenv("CAPIVARAFLOW_WORKSPACE", testWorkspace)

	// No terminal to ask on, and no choice: refused, naming what it holds.
	if _, _, err := run(t, "workflow", "delete", "Shop", "--yes"); err == nil || !strings.Contains(err.Error(), "container/api, volume/data") || !strings.Contains(err.Error(), "--resources") {
		t.Fatalf("no choice: %v", err)
	}
	if _, _, err := run(t, "workflow", "delete", "Shop", "--yes", "--resources", "maybe"); err == nil {
		t.Fatal("a wrong choice accepted")
	}
	out, _, err := run(t, "workflow", "delete", "Shop", "--yes", "--resources", "keep")
	if err != nil || !strings.Contains(out, `Deleted workflow "Shop"`) {
		t.Fatalf("keep: %q %v", out, err)
	}
	if _, _, err := run(t, "workflow", "rm", "Shop", "--yes", "--resources", "delete"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	held = false
	mu.Unlock()
	if _, _, err := run(t, "workflow", "delete", "Shop", "--yes"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(deleted, "|") != "resources=keep|resources=delete|" {
		t.Fatalf("deleted: %q", deleted)
	}

	out, _, err = run(t, "infra", "orphans")
	if err != nil || !strings.Contains(out, "LET GO BY") || !strings.Contains(out, "volume") || !strings.Contains(out, "Shop") {
		t.Fatalf("orphans: %q %v", out, err)
	}
}
