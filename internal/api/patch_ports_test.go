package api

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// The editor adds a step after another without saying which input it arrives
// at: the server chooses one the step has. A connection to a port that is
// not there is refused, saved or not. A workflow that has one from before
// leaves it out of its file, which can be applied again.
func TestPatchConnectsPortsTheStepsHave(t *testing.T) {
	f := ctlServer(t)
	ctx := context.Background()
	wf := &domain.Workflow{WorkspaceID: f.ws, Name: "Rates", CreatedBy: f.admin.ID, Graph: domain.Graph{
		Nodes: []domain.Node{
			{ID: "t", Name: "Start", Type: "trigger.manual"},
			{ID: "f", Name: "Fetch", Type: "http.request", Params: map[string]any{"url": "https://example.com"}},
			{ID: "p", Name: "Plan B", Type: "core.set"},
		},
		Edges: []domain.Edge{
			{ID: "1", Source: "t", SourcePort: "main", Target: "f", TargetPort: "main"},
			{ID: "2", Source: "f", SourcePort: "fallback", Target: "p", TargetPort: "main"},
		},
	}}
	if err := f.st.CreateWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	patch := "/workflows/" + wf.ID + "/patch"
	add := []map[string]any{
		{"op": "add_node", "id": "m", "type": "core.merge", "name": "Join"},
		{"op": "connect", "source": "f", "sourcePort": "main", "target": "m"},
	}
	bad := []map[string]any{{"op": "connect", "source": "f", "sourcePort": "error", "target": "p"}}
	for _, dry := range []bool{true, false} {
		if code := f.post(t, patch, map[string]any{"operations": bad, "dryRun": dry}); code != http.StatusBadRequest {
			t.Errorf("a connection from an output that is not there (dry run %v): %d", dry, code)
		}
		if code := f.post(t, patch, map[string]any{"operations": add, "dryRun": dry}); code != http.StatusOK {
			t.Fatalf("a merge after a step (dry run %v): %d", dry, code)
		}
	}
	got, err := f.st.Workflow(ctx, f.ws, wf.ID)
	if err != nil || len(got.Graph.Edges) != 3 || got.Graph.Edges[2].TargetPort != "input1" {
		t.Fatalf("%v %+v", err, got.Graph.Edges)
	}

	file := ctlOK(t, "export", "Rates")
	has(t, file, `# Left out, because no run follows it: the connection from "Fetch" to "Plan B" ("Fetch" has no output "fallback").`, "type: core.merge")
	yaml := filepath.Join(t.TempDir(), "rates.yaml")
	if err := os.WriteFile(yaml, []byte(strings.Replace(file, "workflow: Rates", "workflow: Rates again", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	ctlOK(t, "apply", "-f", yaml)
	if again := ctlOK(t, "export", "Rates again"); strings.Contains(again, "Left out") || !strings.Contains(again, "name: Plan B") {
		t.Errorf("the file read back:\n%s", again)
	}
}
