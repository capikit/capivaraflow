package api

import (
	"context"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// Publishing a workflow applies the infrastructure its steps declare; the
// plan says what it would change; deleting it asks what to do with it.
func TestWorkflowInfrastructure(t *testing.T) {
	s := restServer(t)
	ctx := context.Background()
	wf := domain.Workflow{WorkspaceID: s.ws, Name: "Shop", Graph: domain.Graph{Nodes: []domain.Node{
		{ID: "t", Type: "trigger.manual", Name: "Start"},
		{ID: "c", Type: "infra.config", Name: "Settings", Params: map[string]any{"resource": "name: cfg\ndata: {LOG: info}"}},
		{ID: "v", Type: "infra.volume", Name: "Data", Params: map[string]any{"resource": "name: data"}},
	}, Edges: []domain.Edge{}}}
	if err := s.st.CreateWorkflow(ctx, &wf); err != nil {
		t.Fatal(err)
	}
	base := "/workflows/" + wf.ID

	code, body := s.restDo(t, "POST", base+"/infra/plan", s.viewer, "")
	restWant(t, code, body, 200, `"name":"cfg"`, `"action":"created"`)
	code, body = s.restDo(t, "GET", "/infra/config/cfg", s.viewer, "")
	restWant(t, code, body, 404)

	code, body = s.restDo(t, "POST", base+"/publish", s.editor, `{"message":"first"}`)
	restWant(t, code, body, 200)
	code, body = s.restDo(t, "GET", "/infra/config/cfg", s.viewer, "")
	restWant(t, code, body, 200, `"workflowName":"Shop"`)
	code, body = s.restDo(t, "GET", base+"/infra", s.viewer, "")
	restWant(t, code, body, 200, `"name":"cfg"`, `"name":"data"`)
	if len(s.restAudit(t, "infra.config.created")) != 1 {
		t.Fatal("not audited")
	}
	// By hand: refused, naming the workflow.
	code, body = s.restDo(t, "PATCH", "/infra/config/cfg", s.editor, `{"data":{"LOG":"debug"}}`)
	restWant(t, code, body, 409, "Shop")

	// A step that cannot be applied: nothing is published.
	bad := domain.Workflow{WorkspaceID: s.ws, Name: "Bad", Graph: domain.Graph{Nodes: []domain.Node{
		{ID: "c", Type: "infra.config", Name: "Mine too", Params: map[string]any{"resource": "name: cfg"}},
	}, Edges: []domain.Edge{}}}
	if err := s.st.CreateWorkflow(ctx, &bad); err != nil {
		t.Fatal(err)
	}
	code, body = s.restDo(t, "POST", "/workflows/"+bad.ID+"/publish", s.editor, `{}`)
	restWant(t, code, body, 409, "Shop")
	code, body = s.restDo(t, "POST", "/workflows/"+bad.ID+"/infra/plan", s.editor, "")
	restWant(t, code, body, 409, "Shop")

	// Deleting asks; volumes are kept either way.
	code, body = s.restDo(t, "DELETE", base, s.editor, "")
	restWant(t, code, body, 409, "has_resources", `"name":"cfg"`)
	code, body = s.restDo(t, "DELETE", base+"?resources=maybe", s.editor, "")
	restWant(t, code, body, 400)
	code, body = s.restDo(t, "DELETE", base+"?resources=delete", s.editor, "")
	if code != 204 && code != 200 {
		t.Fatalf("delete: %d %s", code, body)
	}
	code, body = s.restDo(t, "GET", "/infra/config/cfg", s.viewer, "")
	restWant(t, code, body, 404)
	code, body = s.restDo(t, "GET", "/infra/orphans", s.viewer, "")
	restWant(t, code, body, 200, `"name":"data"`, `"releasedFrom":"Shop"`)
	if strings.Contains(body, `"cfg"`) {
		t.Fatalf("orphans: %s", body)
	}
	// A workflow with no infrastructure is deleted as before.
	code, _ = s.restDo(t, "DELETE", "/workflows/"+bad.ID, s.editor, "")
	if code != 204 && code != 200 {
		t.Fatalf("plain delete: %d", code)
	}
}
