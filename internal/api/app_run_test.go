package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

// The work behind a form of an app belongs to the server, not to the page:
// it ends as it should when the person closes the page in the middle, and
// whoever is still there gets the answer.
func TestAppWorkGoesOnWithoutTheVisitor(t *testing.T) {
	f := ctlServer(t)
	f.api.Engine.Start(t.Context())
	dir := t.TempDir()
	for name, body := range map[string]string{"flow.yaml": `workflow: Take a request
steps:
  - name: Called
    type: trigger.called
  - name: A moment
    type: core.wait
    with: { amount: 1, unit: seconds }
  - name: Answer
    type: core.set
    with: { fields: [ { name: message, value: "Thank you, {{ $json.name }}" } ] }
`, "ask.yaml": `workflow: Ask the boss
steps:
  - name: Called
    type: trigger.called
  - name: Ask
    type: core.approval
    with: { message: "Agree?" }
`, "app.yaml": `app: Requests
slug: requests
access: public
pages:
  - title: Home
    blocks:
      - type: form
        with: { table: requests, workflow: Take a request, success: We got it, fields: [ { label: Name, column: name, required: true } ] }
      - type: button
        with: { label: Ask, workflow: Ask the boss, success: Agreed }
`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctlOK(t, "apply", "-f", filepath.Join(dir, "flow.yaml"), "-f", filepath.Join(dir, "ask.yaml"), "--publish")
	ctlOK(t, "apply", "-f", filepath.Join(dir, "app.yaml"))
	apps, err := f.st.ListApps(t.Context(), f.ws)
	if err != nil || len(apps) != 1 {
		t.Fatalf("apps: %v %v", apps, err)
	}
	blocks := apps[0].Pages[0].AllBlocks()
	call := func(ctx context.Context, block, verb, body string) (int, map[string]any, error) {
		req, _ := http.NewRequestWithContext(ctx, "POST", f.server+"/api/v1/apps/"+apps[0].ID+"/blocks/"+block+"/"+verb, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Requested-With", "capivaraflow")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		out := map[string]any{}
		_ = json.Unmarshal(b, &out)
		return res.StatusCode, out, nil
	}

	left, leave := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer leave()
	if _, _, err := call(left, blocks[0].ID, "submit", `{"values":{"name":"Ana"}}`); err == nil {
		t.Fatal("the answer came before the person left")
	}
	var run domain.Execution
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end) && !run.Status.Finished(); time.Sleep(50 * time.Millisecond) {
		list, err := f.st.ListExecutions(t.Context(), store.ExecutionFilter{WorkspaceID: f.ws})
		if err != nil {
			t.Fatal(err)
		}
		if len(list) == 1 {
			run, _ = f.st.Execution(t.Context(), f.ws, list[0].ID)
		}
	}
	if run.Status != domain.StatusSuccess || len(run.NodeRuns) != 3 || run.NodeRuns[2].Output["main"][0]["message"] != "Thank you, Ana" {
		t.Fatalf("the run of the person who left: %s %q %+v", run.Status, run.Error, run.NodeRuns)
	}

	code, out, err := call(t.Context(), blocks[0].ID, "submit", `{"values":{"name":"Bruno"}}`)
	if err != nil || code != http.StatusOK || out["output"] != "Thank you, Bruno" || out["message"] != "We got it" || out["running"] != false {
		t.Errorf("the one who stayed: %d %v %v", code, out, err)
	}
	if out := ctlOK(t, "table", "row", "list", "requests", "-o", "json"); !strings.Contains(out, "Ana") || !strings.Contains(out, "Bruno") {
		t.Errorf("rows: %s", out)
	}

	// Nobody is left looking at a page while somebody else decides.
	began := time.Now()
	code, out, err = call(t.Context(), blocks[1].ID, "press", "{}")
	if err != nil || code != http.StatusAccepted || out["running"] != true || out["output"] != "" {
		t.Errorf("a button that asks for an approval: %d %v %v", code, out, err)
	}
	if time.Since(began) > 20*time.Second {
		t.Errorf("the person waited %s", time.Since(began))
	}
	if ws := f.api.Engine.Waits(f.ws, ""); len(ws) != 1 {
		t.Errorf("what waits for an approval: %+v", ws)
	}
}
