package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/nodes"
)

const hookSecret = "s3cret-value-for-the-test"

// The secret of a webhook trigger is never read back: not by the API, the
// YAML export, MCP, the version list, a publish answer or the execution
// history. Writing the placeholder back (the editor saving the whole graph,
// a file applied again) keeps the stored value.
func TestWebhookSecretRedacted(t *testing.T) {
	f := ctlServer(t)
	ctx := context.Background()
	token := os.Getenv("CAPIVARAFLOW_TOKEN")
	base := f.server + "/api/v1/workspaces/" + f.ws

	yml := "workflow: Hook\nsteps:\n  - name: In\n    type: trigger.webhook\n    with:\n      path: hook-a\n      secret: " + hookSecret + "\n  - name: Out\n    type: core.noop\n"
	code, body, _ := doReq(t, "POST", base+"/workflows/apply?publish=1", token, strings.NewReader(yml))
	if code != http.StatusCreated {
		t.Fatalf("apply: %d %s", code, body)
	}
	leak := func(where, s string) {
		t.Helper()
		if strings.Contains(s, hookSecret) {
			t.Errorf("%s shows the secret: %s", where, s)
		}
	}
	leak("apply answer", body)
	var res ApplyResult
	_ = json.Unmarshal([]byte(body), &res)
	id := res.Workflow.ID
	stored := func() string {
		wf, err := f.st.Workflow(ctx, f.ws, id)
		if err != nil {
			t.Fatal(err)
		}
		v, _ := wf.Graph.Node("In").Params["secret"].(string)
		return v
	}
	if stored() != hookSecret {
		t.Fatalf("stored %q", stored())
	}
	// Live events of the editor (saves, patches, publishes) carry the mark.
	events, unsub := f.api.Bus.Subscribe(eventbus.WorkflowTopic(id))
	defer unsub()
	defer func() {
		for {
			select {
			case ev := <-events:
				b, _ := json.Marshal(ev.Data)
				leak("event "+ev.Type, string(b))
			default:
				return
			}
		}
	}()

	_, wfJSON, _ := doReq(t, "GET", base+"/workflows/"+id, token, nil)
	leak("GET workflow", wfJSON)
	if !strings.Contains(wfJSON, nodes.SecretPlaceholder) {
		t.Errorf("GET workflow has no placeholder: %s", wfJSON)
	}
	_, y, _ := doReq(t, "GET", base+"/workflows/"+id+"/export", token, nil)
	leak("export", y)
	if !strings.Contains(y, nodes.SecretPlaceholder) {
		t.Errorf("export has no placeholder: %s", y)
	}
	_, vs, _ := doReq(t, "GET", base+"/workflows/"+id+"/versions", token, nil)
	leak("versions", vs)
	code, pub, _ := doReq(t, "POST", base+"/workflows/"+id+"/publish", token, strings.NewReader(`{}`))
	if code != http.StatusOK {
		t.Fatalf("publish %d %s", code, pub)
	}
	leak("publish", pub)

	// MCP get_workflow.
	mtoken, hash, err := auth.NewToken("lf_")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.CreateAPIKey(ctx, f.admin.ID, "agent", mtoken[:10], hash, []string{"mcp"}, false); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/mcp", nil)
	r.Header.Set("Authorization", "Bearer "+mtoken)
	out, err := f.api.mcpTool(r, "get_workflow", map[string]any{"workflow": "Hook"})
	if err != nil {
		t.Fatal(err)
	}
	leak("MCP get_workflow", out)

	// Execution history.
	ex := &domain.Execution{WorkspaceID: f.ws, WorkflowID: id, Mode: domain.ModeManual, Graph: mustWorkflow(t, f, id).Graph}
	if err := f.st.CreateExecution(ctx, ex); err != nil {
		t.Fatal(err)
	}
	_, exJSON, _ := doReq(t, "GET", base+"/executions/"+ex.ID, token, nil)
	leak("execution", exJSON)

	// The editor saves the whole graph back with the placeholder.
	var wf domain.Workflow
	_ = json.Unmarshal([]byte(wfJSON), &wf)
	b, _ := json.Marshal(map[string]any{"revision": wf.Revision, "graph": wf.Graph})
	code, saved, _ := doReq(t, "PUT", base+"/workflows/"+id+"/graph", token, strings.NewReader(string(b)))
	if code != http.StatusOK {
		t.Fatalf("save: %d %s", code, saved)
	}
	leak("save answer", saved)
	if stored() != hookSecret {
		t.Fatalf("saving the placeholder changed the secret to %q", stored())
	}
	// A patch that replaces the params with what the editor holds.
	patch := `{"operations":[{"op":"update_node","id":"` + wf.Graph.Node("In").ID + `","params":{"path":"hook-a","secret":"` + nodes.SecretPlaceholder + `"},"replaceParams":true}]}`
	code, pb, _ := doReq(t, "POST", base+"/workflows/"+id+"/patch", token, strings.NewReader(patch))
	if code != http.StatusOK {
		t.Fatalf("patch: %d %s", code, pb)
	}
	leak("patch answer", pb)
	if stored() != hookSecret {
		t.Fatalf("patching with the placeholder changed the secret to %q", stored())
	}
	// The exported file applied again.
	code, ab, _ := doReq(t, "POST", base+"/workflows/apply", token, strings.NewReader(y))
	if code != http.StatusOK {
		t.Fatalf("apply export: %d %s", code, ab)
	}
	if stored() != hookSecret {
		t.Fatalf("applying the export changed the secret to %q", stored())
	}
	// After every round trip the webhook still checks the stored secret:
	// the draft's test address and, once published, the production one.
	hook := func(path, sent string) int {
		t.Helper()
		req, _ := http.NewRequest("POST", f.server+path, strings.NewReader(`{"a":1}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Webhook-Secret", sent)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if c := hook("/webhook-test/hook-a", hookSecret); c != http.StatusAccepted {
		t.Errorf("test webhook with the secret: %d", c)
	}
	if c := hook("/webhook-test/hook-a", nodes.SecretPlaceholder); c != http.StatusUnauthorized {
		t.Errorf("test webhook with the mark: %d", c)
	}
	code, pub, _ = doReq(t, "POST", base+"/workflows/"+id+"/publish", token, strings.NewReader(`{"activate":true}`))
	if code != http.StatusOK {
		t.Fatalf("publish %d %s", code, pub)
	}
	if err := f.api.Scheduler.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if c := hook("/webhook/hook-a", hookSecret); c != http.StatusAccepted {
		t.Errorf("webhook with the secret: %d", c)
	}
	if c := hook("/webhook/hook-a", "wrong"); c != http.StatusUnauthorized {
		t.Errorf("webhook with a wrong secret: %d", c)
	}

	// The editor's dry run with auto-save off: the graph it sends holds a
	// newly typed secret, which must come back for the save that follows;
	// a dry run on the saved draft hides it.
	cur := mustWorkflow(t, f, id)
	g := cur.Graph.Clone()
	g.Node("In").Params["secret"] = "typed-in-editor"
	b, _ = json.Marshal(map[string]any{"dryRun": true, "graph": g, "operations": []map[string]any{{"op": "move_node", "id": g.Node("In").ID, "position": map[string]any{"x": 10, "y": 10}}}})
	code, dry, _ := doReq(t, "POST", base+"/workflows/"+id+"/patch", token, strings.NewReader(string(b)))
	if code != http.StatusOK || !strings.Contains(dry, "typed-in-editor") {
		t.Errorf("dry run lost the typed secret: %d %s", code, dry)
	}
	code, dry, _ = doReq(t, "POST", base+"/workflows/"+id+"/patch", token, strings.NewReader(`{"dryRun":true,"operations":[]}`))
	if code != http.StatusOK {
		t.Fatalf("dry run: %d %s", code, dry)
	}
	leak("dry run on the draft", dry)

	// The audit log records what changed, never the parameters.
	code, audit, _ := doReq(t, "GET", base+"/audit", token, nil)
	if code != http.StatusOK || !strings.Contains(audit, "workflow.save") {
		t.Errorf("audit: %d %s", code, audit)
	}
	leak("audit log", audit)

	// A new step cannot take the placeholder as its secret.
	newWF := strings.Replace(y, "workflow: Hook", "workflow: Other", 1)
	code, nb, _ := doReq(t, "POST", base+"/workflows/apply", token, strings.NewReader(newWF))
	if code != http.StatusUnprocessableEntity || !strings.Contains(nb, "hidden mark") {
		t.Fatalf("placeholder in a new workflow: %d %s", code, nb)
	}
	// And a changed secret is saved.
	code, _, _ = doReq(t, "POST", base+"/workflows/apply", token, strings.NewReader(strings.Replace(yml, hookSecret, "new-one", 1)))
	if code != http.StatusOK || stored() != "new-one" {
		t.Fatalf("new secret: %d %q", code, stored())
	}
}

func mustWorkflow(t *testing.T, f *ctlFixture, id string) domain.Workflow {
	t.Helper()
	wf, err := f.st.Workflow(context.Background(), f.ws, id)
	if err != nil {
		t.Fatal(err)
	}
	return wf
}
