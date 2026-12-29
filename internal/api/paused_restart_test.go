package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/engine"
)

// The link of an approval that was sent before the server restarted still
// opens the question, and the run goes on with the answer.
func TestAnApprovalLinkAfterARestart(t *testing.T) {
	f := ctlServer(t)
	ctx, stop := context.WithCancel(context.Background())
	first := f.api.Engine
	first.Start(ctx)
	wf := &domain.Workflow{WorkspaceID: f.ws, Name: "Refund", Graph: domain.Graph{
		Nodes: []domain.Node{{ID: "t", Type: "trigger.manual", Name: "Start"},
			{ID: "a", Type: "core.approval", Name: "Ask Ana", Params: map[string]any{"message": "Refund 30?"}},
			{ID: "d", Type: "core.set", Name: "Done", Params: map[string]any{"fields": map[string]any{"said": "{{ $json.approval.comment }}"}}}},
		Edges: []domain.Edge{{ID: "1", Source: "t", SourcePort: "main", Target: "a", TargetPort: "main"},
			{ID: "2", Source: "a", SourcePort: "approved", Target: "d", TargetPort: "main"}},
	}}
	if err := f.st.CreateWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	ex := &domain.Execution{WorkspaceID: f.ws, WorkflowID: wf.ID, Mode: domain.ModeManual, Graph: wf.Graph}
	if err := first.Submit(ctx, ex); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); len(first.Waits(f.ws, "")) == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it never asked")
		}
	}
	_, path, _ := strings.Cut(first.Links(ex.ID).Approval, "/approval/")
	stop()
	first.Stop()

	second := engine.New(first.Registry(), first.Script(), f.st, f.api.Bus, f.api.Vault, f.api.LLM, engine.Options{Workers: 1}, f.api.Log)
	ctx, stop = context.WithCancel(context.Background())
	defer func() { stop(); second.Stop() }()
	second.Start(ctx)
	f.api.Engine = second

	page := f.server + "/api/v1/approvals/" + path
	res, err := http.Get(page)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var asked struct {
		Approvals []engine.Wait `json:"approvals"`
	}
	if err := json.NewDecoder(res.Body).Decode(&asked); err != nil || len(asked.Approvals) != 1 || asked.Approvals[0].Info["message"] != "Refund 30?" {
		t.Fatalf("%d %v %+v", res.StatusCode, err, asked)
	}
	answer, _ := json.Marshal(map[string]any{"waitId": asked.Approvals[0].ID, "decision": "approved", "comment": "fine"})
	said, err := http.Post(page, "application/json", strings.NewReader(string(answer)))
	if err != nil {
		t.Fatal(err)
	}
	said.Body.Close()
	if said.StatusCode != http.StatusOK {
		t.Fatalf("the answer: %d", said.StatusCode)
	}
	wait, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	got, err := second.Wait(wait, f.ws, ex.ID)
	if err != nil || got.Status != domain.StatusSuccess || got.NodeRuns[len(got.NodeRuns)-1].Output["main"][0]["said"] != "fine" {
		t.Errorf("%v %s %s", err, got.Status, got.Error)
	}
}

// Whoever calls back a run that waits, on a copy of the server opened paused,
// hears that the run goes on in the server it was copied from.
func TestACallToACopyOfTheServer(t *testing.T) {
	f := ctlServer(t)
	ctx, stop := context.WithCancel(context.Background())
	first := f.api.Engine
	first.Start(ctx)
	wf := &domain.Workflow{WorkspaceID: f.ws, Name: "Payment", Graph: domain.Graph{
		Nodes: []domain.Node{{ID: "t", Type: "trigger.manual", Name: "Start"},
			{ID: "w", Type: "core.wait", Name: "The bank answers", Params: map[string]any{"mode": "webhook"}}},
		Edges: []domain.Edge{{ID: "1", Source: "t", SourcePort: "main", Target: "w", TargetPort: "main"}},
	}}
	if err := f.st.CreateWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	ex := &domain.Execution{WorkspaceID: f.ws, WorkflowID: wf.ID, Mode: domain.ModeManual, Graph: wf.Graph}
	if err := first.Submit(ctx, ex); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); len(first.Waits(f.ws, "")) == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it never waited")
		}
	}
	_, path, _ := strings.Cut(first.Links(ex.ID).Resume, "/webhook-resume/")
	stop()
	first.Stop()

	copied := engine.New(first.Registry(), first.Script(), f.st, f.api.Bus, f.api.Vault, f.api.LLM, engine.Options{Workers: 1, Paused: true}, f.api.Log)
	ctx, stop = context.WithCancel(context.Background())
	defer func() { stop(); copied.Stop() }()
	copied.Start(ctx)
	f.api.Engine = copied

	res, err := http.Post(f.server+"/webhook-resume/"+path, "application/json", strings.NewReader(`{"paid": true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	said, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusConflict || !strings.Contains(string(said), "goes on in the server it was copied from") {
		t.Errorf("%d %s", res.StatusCode, said)
	}
	if n := len(copied.Waits(f.ws, "")); n != 1 {
		t.Errorf("%d waits left", n)
	}
}
