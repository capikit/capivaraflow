package api

import (
	"encoding/json"
	"fmt"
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

// What a step of a workflow declares is read when its file is applied, down
// to each field, and the answer points to the line.
func TestApplyReadsWhatAStepDeclares(t *testing.T) {
	f := ctlServer(t)
	token := os.Getenv("CAPIVARAFLOW_TOKEN")
	base := f.server + "/api/v1/workspaces/" + f.ws
	file := func(resource string) string {
		return "workflow: Shop\nsteps:\n  - name: Start\n    type: trigger.manual\n  - name: Site\n    type: infra.container\n    with:\n      resource: |\n        name: site\n" + resource
	}
	for _, c := range []struct{ resource, says string }{
		{"        image: nginx:1\n        prot: 80\n", "line 11: prot: unknown field"},
		{"        image: nginx:1\n        copies: many\n", "line 11: copies: expected"},
		{"        - x\n", "line 5: has a container that cannot be read"},
	} {
		code, body, _ := doReq(t, "POST", base+"/workflows/apply?strict=1&dry_run=1", token, strings.NewReader(file(c.resource)))
		var out struct {
			Problems []struct {
				Line    int
				Step    string
				Message string
			}
		}
		if err := json.Unmarshal([]byte(body), &out); err != nil || code != http.StatusUnprocessableEntity || len(out.Problems) != 1 || out.Problems[0].Step != "Site" {
			t.Fatalf("%s: %d %s", c.says, code, body)
		}
		if got := fmt.Sprintf("line %d: %s", out.Problems[0].Line, out.Problems[0].Message); !strings.HasPrefix(got, c.says) {
			t.Errorf("says %q, not %q", got, c.says)
		}
	}
	if code, body, _ := doReq(t, "POST", base+"/workflows/apply?strict=1&dry_run=1", token, strings.NewReader(file("        image: nginx:1\n        port: 80\n"))); code != http.StatusOK {
		t.Fatalf("a good file: %d %s", code, body)
	}
}
