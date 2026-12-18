package api

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// apply --strict refuses a file with an unknown setting, and publishing
// refuses a draft whose JavaScript does not parse, however it was saved.
func TestApplyStrictAndPublishChecks(t *testing.T) {
	f := ctlServer(t)
	token := os.Getenv("CAPIVARAFLOW_TOKEN")
	base := f.server + "/api/v1/workspaces/" + f.ws

	typo := "workflow: Typo\nsteps:\n  - name: Start\n    type: trigger.manual\n  - name: S\n    type: core.set\n    with:\n      typo: true\n"
	if code, body, _ := doReq(t, "POST", base+"/workflows/apply?strict=1&dry_run=1", token, strings.NewReader(typo)); code != http.StatusUnprocessableEntity {
		t.Fatalf("strict dry run: %d %s", code, body)
	}
	if code, body, _ := doReq(t, "POST", base+"/workflows/apply?strict=1&publish=1", token, strings.NewReader(typo)); code != http.StatusUnprocessableEntity {
		t.Fatalf("strict publish: %d %s", code, body)
	}
	if code, body, _ := doReq(t, "POST", base+"/workflows/apply", token, strings.NewReader(typo)); code != http.StatusCreated {
		t.Fatalf("without strict a warning is not fatal: %d %s", code, body)
	}

	bad := "workflow: BadJS\nsteps:\n  - name: Start\n    type: trigger.manual\n  - name: Code\n    type: core.code\n    with:\n      code: \"return !!!\"\n"
	if code, body, _ := doReq(t, "POST", base+"/workflows/apply", token, strings.NewReader(bad)); code != http.StatusUnprocessableEntity || !strings.Contains(body, "syntax") {
		t.Fatalf("bad JavaScript applied: %d %s", code, body)
	}

	// Saved from the editor (no file): publishing still checks it.
	good := strings.Replace(bad, "return !!!", "return items", 1)
	code, body, _ := doReq(t, "POST", base+"/workflows/apply", token, strings.NewReader(good))
	if code != http.StatusCreated {
		t.Fatalf("apply: %d %s", code, body)
	}
	var res struct {
		Workflow domain.Workflow `json:"workflow"`
	}
	_ = json.Unmarshal([]byte(body), &res)
	wf := mustWorkflow(t, f, res.Workflow.ID)
	for i := range wf.Graph.Nodes {
		if wf.Graph.Nodes[i].Type == "core.code" {
			wf.Graph.Nodes[i].Params["code"] = "return !!!"
		}
	}
	b, _ := json.Marshal(map[string]any{"revision": wf.Revision, "graph": wf.Graph})
	if code, body, _ := doReq(t, "PUT", base+"/workflows/"+wf.ID+"/graph", token, strings.NewReader(string(b))); code != http.StatusOK {
		t.Fatalf("save: %d %s", code, body)
	}
	if code, body, _ := doReq(t, "POST", base+"/workflows/"+wf.ID+"/publish", token, strings.NewReader(`{}`)); code < 400 || !strings.Contains(body, "syntax") {
		t.Fatalf("publish with bad JavaScript: %d %s", code, body)
	}
}
