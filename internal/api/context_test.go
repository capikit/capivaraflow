package api

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// A workspace without an AI provider is an ordinary state: asking how full
// the model's context is answers "nothing to measure", not a server error.
func TestContextWithoutProvider(t *testing.T) {
	f := ctlServer(t)
	call := func(method, path, body string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, f.server+"/api/v1/workspaces/"+f.ws+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+os.Getenv("CAPIVARAFLOW_TOKEN"))
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		return res
	}
	wf := &domain.Workflow{WorkspaceID: f.ws, Name: "W", CreatedBy: f.admin.ID}
	if err := f.st.CreateWorkflow(t.Context(), wf); err != nil {
		t.Fatal(err)
	}
	res := call("GET", "/workflows/"+wf.ID+"/conversation/context", "")
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("context without a provider: %d, want 204", res.StatusCode)
	}
}
