package api

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// A published workflow that keeps failing says so in the lists, with when
// its schedule tries again.
func TestFailingWorkflowIsSaid(t *testing.T) {
	f := ctlServer(t)
	ctx := context.Background()
	wf := domain.Workflow{WorkspaceID: f.ws, Name: "Rates", Graph: domain.Graph{Nodes: []domain.Node{
		{ID: "a", Name: "Every minute", Type: "trigger.schedule", Params: map[string]any{"mode": "interval", "minutes": 1.0}}}}}
	if err := f.st.CreateWorkflow(ctx, &wf); err != nil {
		t.Fatal(err)
	}
	v, err := f.st.PublishWorkflow(ctx, wf, "", f.admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.st.SetWorkflowActive(ctx, wf.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := f.api.Scheduler.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		ex := &domain.Execution{WorkspaceID: f.ws, WorkflowID: wf.ID, VersionID: &v.ID, Mode: domain.ModeSchedule, StartNode: "a"}
		if err := f.st.CreateExecution(ctx, ex); err != nil {
			t.Fatal(err)
		}
		if err := f.st.FinishExecution(ctx, ex.ID, domain.StatusError, "answered 429", ex.CreatedAt); err != nil {
			t.Fatal(err)
		}
	}
	out, err := ctlCLI(t, "", "workflow", "list")
	if err != nil || !strings.Contains(out, "(4 in a row), next try ") {
		t.Errorf("%s %v", out, err)
	}
	req, _ := http.NewRequest("GET", f.server+"/api/v1/workspaces/"+f.ws+"/workflows/"+wf.ID, nil)
	req.Header.Set("Authorization", "Bearer "+os.Getenv("CAPIVARAFLOW_TOKEN"))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if out := string(b); !strings.Contains(out, "answered 429") || !strings.Contains(out, "nextTry") || !strings.Contains(out, `"graph"`) {
		t.Error(out)
	}
}
