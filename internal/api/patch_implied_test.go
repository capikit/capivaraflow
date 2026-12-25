package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"capivaraflow/internal/domain"
)

// Whoever writes a cron expression means it: a step added or changed with
// `cron` alone runs by it, in the trial as in the saved workflow, instead of
// keeping the interval it starts with.
func TestPatchOfCronAloneRunsByIt(t *testing.T) {
	f := ctlServer(t)
	ctx := context.Background()
	wf := &domain.Workflow{WorkspaceID: f.ws, Name: "Rates", CreatedBy: f.admin.ID, Graph: domain.Graph{
		Nodes: []domain.Node{{ID: "t", Name: "Every hour", Type: "trigger.schedule", Params: map[string]any{"mode": "interval", "minutes": 60}}},
	}}
	if err := f.st.CreateWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	url := f.server + "/api/v1/workspaces/" + f.ws + "/workflows/" + wf.ID + "/patch"
	headers := map[string]string{"Authorization": "Bearer " + os.Getenv("CAPIVARAFLOW_TOKEN"), "Content-Type": "application/json"}
	ops := []map[string]any{
		{"op": "update_node", "id": "t", "params": map[string]any{"cron": "0 9 * * *"}},
		{"op": "add_node", "id": "n", "type": "trigger.schedule", "name": "At night", "params": map[string]any{"cron": "0 22 * * *"}},
	}
	mode := func(g domain.Graph, id string) any {
		for _, n := range g.Nodes {
			if n.ID == id {
				return n.Params["mode"]
			}
		}
		return "no step " + id
	}
	for _, dry := range []bool{true, false} {
		var out struct {
			Graph domain.Graph `json:"graph"`
		}
		in, _ := json.Marshal(map[string]any{"operations": ops, "dryRun": dry})
		code, body := send(t, http.MethodPost, url, string(in), headers)
		if err := json.Unmarshal([]byte(body), &out); code != http.StatusOK || err != nil {
			t.Fatalf("dry run %v: %d %s %v", dry, code, body, err)
		}
		if mode(out.Graph, "t") != "cron" || mode(out.Graph, "n") != "cron" {
			t.Errorf("dry run %v answers %v and %v", dry, mode(out.Graph, "t"), mode(out.Graph, "n"))
		}
		saved, err := f.st.Workflow(ctx, f.ws, wf.ID)
		if err != nil {
			t.Fatal(err)
		}
		if want := map[bool]any{true: "interval", false: "cron"}[dry]; mode(saved.Graph, "t") != want {
			t.Errorf("after dry run %v the step holds %v", dry, mode(saved.Graph, "t"))
		}
	}
}

// People, files and the assistant name a workflow; what is stored is its id,
// so giving the workflow another name breaks nothing that calls it.
func TestWorkflowsAreCalledByName(t *testing.T) {
	f := ctlServer(t)
	dir := t.TempDir()
	file := func(name, text string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	orders := file("orders.yaml", "workflow: Orders\nsteps:\n  - {name: Start, type: trigger.manual}\n  - name: Bill\n    type: flow.call\n    with: {workflowId: Bill the client}\n")
	desk := file("desk.yaml", "app: Desk\npages:\n  - title: Home\n    blocks:\n      - {type: button, x: 0, y: 0, w: 2, h: 1, with: {label: Bill, workflow: Bill the client}}\n")
	// The workflow both call is not there yet: told, not refused.
	has(t, ctlOK(t, "apply", "-f", orders), `there is no workflow named "Bill the client"`)
	ctlOK(t, "apply", "-f", desk)
	ctlOK(t, "apply", "-f", file("bill.yaml", "workflow: Bill the client\nsteps:\n  - {name: Called, type: trigger.called}\n"))
	ctlOK(t, "apply", "-f", orders, "-f", desk)

	var list []domain.Workflow
	f.get(t, "/workflows", &list)
	ids := map[string]string{}
	for _, w := range list {
		ids[w.Name] = w.ID
	}
	called := func() (step, button any) {
		t.Helper()
		var wf domain.Workflow
		var app domain.App
		f.get(t, "/workflows/"+ids["Orders"], &wf)
		f.get(t, "/apps/desk", &app)
		return wf.Graph.Node("Bill").Params["workflowId"], app.Pages[0].AllBlocks()[0].Props["workflow"]
	}
	if step, button := called(); step != ids["Bill the client"] || button != ids["Bill the client"] {
		t.Errorf("the step calls %v and the button %v, not %v", step, button, ids["Bill the client"])
	}
	has(t, ctlOK(t, "diff", "-f", orders, "-f", desk), "unchanged")

	// It gets another name, and the files that are written name it so.
	ctlOK(t, "workflow", "edit", "Bill the client", "--name", "Send the bill")
	if step, button := called(); step != ids["Bill the client"] || button != ids["Bill the client"] {
		t.Errorf("after the new name the step calls %v and the button %v", step, button)
	}
	has(t, ctlOK(t, "export", "Orders"), "workflowId: Send the bill")
	has(t, ctlOK(t, "export", "--kind", "app", "desk"), "workflow: Send the bill")

	// A change over REST may name it too.
	if code := f.post(t, "/workflows/"+ids["Orders"]+"/patch", map[string]any{"operations": []map[string]any{
		{"op": "update_node", "id": "Bill", "params": map[string]any{"workflowId": "send the bill"}}}}); code != 200 {
		t.Fatalf("the change: %d", code)
	}
	if step, _ := called(); step != ids["Bill the client"] {
		t.Errorf("named in a change, the step calls %v", step)
	}
}
