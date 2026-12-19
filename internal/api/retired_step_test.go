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

// A workflow saved while capivaraflow still had the media steps keeps
// working as data: it opens, exports, can be edited and deleted. Publishing
// it, or applying YAML that names such a step, says the step type is no
// longer part of capivaraflow.
func TestRetiredStepTypeInSavedWorkflow(t *testing.T) {
	f := ctlServer(t)
	ctx := context.Background()
	wf := &domain.Workflow{WorkspaceID: f.ws, Name: "Old video", CreatedBy: f.admin.ID, Graph: domain.Graph{
		Nodes: []domain.Node{
			{ID: "t", Name: "Start", Type: "trigger.manual"},
			{ID: "v", Name: "Video", Type: "media.video", Params: map[string]any{"volume": "media", "fps": 30}},
		},
		Edges: []domain.Edge{{ID: "e", Source: "t", Target: "v"}},
	}}
	if err := f.st.CreateWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	const gone = "step type media.video is no longer part of capivaraflow"

	var got domain.Workflow
	if code := f.get(t, "/workflows/"+wf.ID, &got); code != http.StatusOK || len(got.Graph.Nodes) != 2 {
		t.Fatalf("open: %d %+v", code, got.Graph)
	}
	has(t, ctlOK(t, "export", "Old video"), "type: media.video", "volume: media")

	ctlFails(t, gone, "workflows", "publish", "Old video", "--no-activate")

	// The draft can still be changed: the step is removed and the workflow publishes.
	if code := f.post(t, "/workflows/"+wf.ID+"/patch", map[string]any{"operations": []map[string]any{
		{"op": "remove_node", "id": "v"},
	}}); code != http.StatusOK {
		t.Fatalf("patch: %d", code)
	}
	has(t, ctlOK(t, "workflows", "publish", "Old video", "--no-activate"), "version 1")

	yaml := filepath.Join(t.TempDir(), "wf.yaml")
	if err := os.WriteFile(yaml, []byte("workflow: New video\nsteps:\n  - name: Start\n    type: trigger.manual\n  - name: Speak\n    type: media.speech\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctlFails(t, "step type media.speech is no longer part of capivaraflow", "apply", "-f", yaml)

	ctlOK(t, "workflows", "rm", "Old video", "--yes")
	if out := ctlOK(t, "workflows"); strings.Contains(out, "Old video") {
		t.Fatalf("still listed:\n%s", out)
	}
}
