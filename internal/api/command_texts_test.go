package api

import (
	"encoding/json"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// The addresses outside /api/v1 are found like any route, in full, and stay
// apart in JSON: their paths do not follow the base.
func TestAPICommandFindsOutsideAddresses(t *testing.T) {
	ctlServer(t)
	has(t, ctlOK(t, "api"), "Outside /api/v1")
	out := ctlOK(t, "api", "webhook")
	has(t, out, "OUTSIDE /API/V1", "/webhook/*", "/webhook-test/*")
	has(t, ctlOK(t, "api", "/webhook/*"), "the address that starts a published workflow")
	var ref struct {
		Endpoints []struct{ Path, Group string } `json:"endpoints"`
		Outside   []struct{ Path, Group string } `json:"outside"`
	}
	if err := json.Unmarshal([]byte(ctlOK(t, "api", "webhook", "-o", "json")), &ref); err != nil {
		t.Fatal(err)
	}
	if len(ref.Outside) < 2 {
		t.Errorf("outside: %+v", ref.Outside)
	}
	for _, e := range ref.Endpoints {
		if strings.HasPrefix(e.Path, "/webhook") {
			t.Errorf("%s is given as a route under the base", e.Path)
		}
	}
	has(t, ctlOK(t, "api", "/domains"), "Who: administrators of the server")
}

// A folder says how many tables it holds, as it does of workflows, and a
// project with something in it is not deleted.
func TestFoldersCountTables(t *testing.T) {
	ctlServer(t)
	ctlOK(t, "workspace", "project", "create", "Finance")
	ctlOK(t, "workspace", "folder", "create", "Reports", "--project", "Finance")
	ctlOK(t, "workflow", "create", "Closing", "--project", "Finance", "--folder", "Reports")
	for _, name := range []string{"invoices", "payments"} {
		ctlOK(t, "table", "create", name, "--column", "total:number")
		ctlOK(t, "table", "move", name, "--project", "Finance", "--folder", "Reports")
	}
	var row []string
	for _, line := range strings.Split(ctlOK(t, "workspace", "folder", "--project", "Finance"), "\n") {
		if strings.HasPrefix(line, "Reports") {
			row = strings.Fields(line)
		}
	}
	if len(row) != 4 || row[1] != "1" || row[2] != "2" {
		t.Errorf("the folder's line (name, workflows, tables, id): %q", row)
	}
	ctlFails(t, "first", "workspace", "project", "delete", "Finance", "--yes")
}

// --copies caps the copies of containers; --replicas, its older name, too.
func TestQuotaOfCopies(t *testing.T) {
	ctlServer(t)
	has(t, ctlOK(t, "workspace", "quota", "--copies", "4"), "copies", "0 of 4")
	has(t, ctlOK(t, "workspace", "quota", "--replicas", "6"), "0 of 6")
	has(t, ctlOK(t, "workspace", "quota", "--cpus", "2"), "0 of 6", "0 of 2")
	if out := ctlOK(t, "workspace", "quota", "--clear"); strings.Contains(out, "of 6") {
		t.Errorf("cleared: %s", out)
	}
}

// An agent that asks how apps are written gets the rules for a model too.
func TestAgentsReadTheRulesOfApps(t *testing.T) {
	f := ctlServer(t)
	f.api.MCP = true
	has(t, f.tool(t, "explain", map[string]any{"topic": "app"}), strings.TrimSpace(domain.AppRules)[:40], "App files")
}
