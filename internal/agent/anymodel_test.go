package agent_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/llm"
)

// smallPlan is a hosted model whose plan refuses a request larger than
// limit tokens, the way Groq's free one does.
type smallPlan struct {
	scripted
	kind    string
	limit   int
	refused int
}

func (s *smallPlan) Kind() string { return s.kind }
func (s *smallPlan) Get(context.Context, string, string) (llm.Provider, llm.Info, error) {
	return s, llm.Info{ID: "small", Kind: s.kind, Name: "Small"}, nil
}
func (s *smallPlan) Stream(ctx context.Context, req llm.Request, on func(llm.Event)) (*llm.Response, error) {
	n := len(req.System)
	for _, t := range req.Tools {
		n += len(t.Name) + len(t.Description) + 40
	}
	if n/4 > s.limit {
		s.refused++
		return nil, &llm.HTTPError{Provider: s.kind, Status: 413, Body: `{"error":{"message":"Request too large on tokens per minute (TPM): Limit 4000, Requested 9000"}}`}
	}
	return s.scripted.Stream(ctx, req, on)
}

// A plan that takes only small requests gets smaller ones, the next message
// starts small, and the answer to "why did it fail" comes from the runs.
func TestSmallPlanStillAnswers(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if err := f.st.UpdateWorkflowMeta(ctx, f.wf.ID, "Quotes panel", ""); err != nil {
		t.Fatal(err)
	}
	ex := &domain.Execution{WorkspaceID: f.ws.ID, WorkflowID: f.wf.ID, Mode: "schedule"}
	if err := f.st.CreateExecution(ctx, ex); err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	if err := f.st.SaveNodeRuns(ctx, []domain.NodeRun{{ExecutionID: ex.ID, NodeID: "n1", NodeName: "Fetch", Status: domain.StatusError, Error: "HTTP 429 QuotaExceeded", StartedAt: at}}); err != nil {
		t.Fatal(err)
	}
	if err := f.st.FinishExecution(ctx, ex.ID, domain.StatusError, "Fetch: HTTP 429 QuotaExceeded", at); err != nil {
		t.Fatal(err)
	}
	conv, err := f.st.ConversationForWorkspace(ctx, f.ws.ID, f.u.ID)
	if err != nil {
		t.Fatal(err)
	}
	model := &smallPlan{kind: "fake-small-plan", limit: 4000}
	model.turns = []llm.Message{
		{Role: "assistant", Parts: []llm.Part{
			call("c1", "list_executions", map[string]any{"workflow": "quotes PANEL", "status": "error", "limit": 1}),
			call("c2", "list_executions", map[string]any{"workflow": "nothing like it"}),
			call("c3", "list_executions", map[string]any{"workflow": "quotes"}),
			call("c4", "get_execution", map[string]any{"executionId": ex.ID}),
			call("c5", "get_execution", map[string]any{"executionId": "last"}),
			call("c6", "app_guide", map[string]any{}),
		}},
	}
	events, cancel := f.bus.Subscribe(eventbus.ConversationTopic(conv.ID))
	defer cancel()
	ag := agent.New(f.st, f.eng, model, f.bus, f.log)
	ask := func() {
		t.Helper()
		if _, err := ag.Send(*f.u, domain.Workflow{WorkspaceID: f.ws.ID}, conv, "why did it fail?", agent.Options{Mode: domain.AgentAuto, Model: "tiny"}); err != nil {
			t.Fatal(err)
		}
		waitFinished(t, events)
	}
	ask()
	msgs, err := f.st.Messages(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	for _, m := range msgs {
		all.WriteString(string(m.Parts) + "\n")
	}
	for _, want := range []string{`"executions\":[{`, `Fetch: HTTP 429 QuotaExceeded`, `no single workflow is called`, `\"steps\":[{`, `list_executions gives the ids`, `\"guide\":`, `"done"`} {
		if !strings.Contains(all.String(), want) {
			t.Errorf("the conversation lacks %s", want)
		}
	}
	if model.refused != 1 {
		t.Errorf("%d requests refused, want the first only", model.refused)
	}
	// The limit is remembered: the next message is small from the start.
	time.Sleep(50 * time.Millisecond)
	ask()
	if model.refused != 1 {
		t.Errorf("%d requests refused after the limit was known", model.refused)
	}
}

// When nothing fits, the turn ends with a reason instead of trying forever.
func TestPlanTooSmall(t *testing.T) {
	f := setup(t)
	model := &smallPlan{kind: "fake-no-room", limit: 1}
	events, cancel := f.bus.Subscribe(eventbus.WorkflowTopic(f.wf.ID))
	defer cancel()
	ag := agent.New(f.st, f.eng, model, f.bus, f.log)
	if _, err := ag.Send(*f.u, *f.wf, f.conv, "hello", agent.Options{Mode: domain.AgentAuto, Model: "tiny"}); err != nil {
		t.Fatal(err)
	}
	waitFinished(t, events)
	time.Sleep(50 * time.Millisecond)
	turns := ag.Turns(f.conv.ID, 1)
	if len(turns) != 1 || turns[0].Status != domain.TurnFailed || turns[0].Reason != llm.ProblemTooLarge {
		t.Fatalf("%+v", turns)
	}
	if model.refused > 5 {
		t.Errorf("asked %d times", model.refused)
	}
}
