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

// The workspace assistant (opened from any screen but a workflow's editor)
// belongs to no workflow: until it opens one a call to a workflow's tool fails
// and says how, the note names the screen, its events go to the
// conversation's own topic, and its questions are the person's.
func TestWorkspaceAssistant(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	conv, err := f.st.ConversationForWorkspace(ctx, f.ws.ID, f.u.ID)
	if err != nil {
		t.Fatal(err)
	}
	again, err := f.st.ConversationForWorkspace(ctx, f.ws.ID, f.u.ID)
	if err != nil || again.ID != conv.ID || conv.WorkflowID != "" {
		t.Fatalf("conversation %+v then %+v (%v): want the same one, about no workflow", conv, again, err)
	}
	gone, stop := context.WithCancel(ctx)
	stop()
	if _, err := f.st.ConversationForWorkspace(gone, f.ws.ID, "a-new-person"); err == nil {
		t.Error("no error from a cancelled lookup")
	}
	other, err := f.st.ConversationForWorkspace(ctx, f.ws.ID, "someone-else")
	if err != nil || other.ID == conv.ID {
		t.Fatalf("another person got conversation %q (%v): each person has their own", other.ID, err)
	}
	if wfConv, _ := f.st.ConversationForWorkflow(ctx, *f.wf, f.u.ID); wfConv.ID == conv.ID {
		t.Fatal("the workflow's conversation is the workspace one")
	}

	model := &scripted{turns: []llm.Message{
		{Role: "assistant", Parts: []llm.Part{call("c1", "apply_patch", map[string]any{"ops": []any{map[string]any{"op": "arrange"}}})}},
		{Role: "assistant", Parts: []llm.Part{call("c2", "ask_user", map[string]any{"questions": []any{map[string]any{"id": "q", "question": "Which?"}}})}},
	}}
	events, cancel := f.bus.Subscribe(eventbus.ConversationTopic(conv.ID))
	defer cancel()
	ag := agent.New(f.st, f.eng, model, f.bus, f.log)
	ag.SetPublicURL(func() string { return "https://flows.example.test" })
	ws := domain.Workflow{WorkspaceID: f.ws.ID}
	if info, err := ag.ContextUsage(ctx, *f.u, ws, conv, agent.Options{}); err != nil || info.Used <= 0 {
		t.Fatalf("context usage %+v (%v)", info, err)
	}
	page := &agent.Page{Kind: "app", ID: "app-1", Name: "Sales\nreport", Path: "/apps/app-1/edit?q=" + strings.Repeat("x", 400)}
	if _, err := ag.Send(*f.u, ws, conv, "add a chart", agent.Options{Mode: domain.AgentAuto, Page: page}); err != nil {
		t.Fatal(err)
	}

	// The question waits: only its person (or an administrator) answers it.
	var pending []map[string]any
	for i := 0; len(pending) == 0; i++ {
		if i > 200 {
			t.Fatal("the question never came")
		}
		time.Sleep(10 * time.Millisecond)
		pending = ag.PendingConversation(conv.ID)
	}
	// Waiting for the person's answer: a restart does not wait for it.
	if n := ag.Answering(); n != 0 {
		t.Errorf("answering = %d while the assistant waits for the person", n)
	}
	id := pending[0]["id"].(string)
	if err := ag.Resolve(f.ws.ID, id, agent.Answer{Approved: true, UserID: "someone-else"}); err == nil {
		t.Fatal("another member answered the person's question")
	}
	if err := ag.Resolve(f.ws.ID, id, agent.Answer{Approved: true, UserID: f.u.ID, Answers: map[string]any{"q": "this"}}); err != nil {
		t.Fatal(err)
	}
	for i := 0; ag.Busy(conv.ID); i++ {
		if i > 300 {
			t.Fatal("agent still busy")
		}
		time.Sleep(10 * time.Millisecond)
	}

	req := model.seen[0]
	if !strings.Contains(req.System, "This conversation is the workspace assistant") {
		t.Error("the prompt does not say where the assistant is")
	}
	offered := map[string]bool{}
	for _, tl := range req.Tools {
		offered[tl.Name] = true
	}
	if !offered["open_workflow"] || !offered["create_workflow"] || !offered["apply_patch"] {
		t.Errorf("tools offered: %v", offered)
	}
	note := req.Messages[0].Parts[1].Text
	if !strings.Contains(note, `screen: app "Sales report" (id app-1) at /apps/app-1/edit`) || !strings.Contains(note, "no workflow open") ||
		!strings.Contains(note, "https://flows.example.test") {
		t.Errorf("context note = %s", note)
	}
	msgs, _ := f.st.Messages(ctx, conv.ID)
	refused := false
	for _, m := range msgs {
		if strings.Contains(string(m.Parts), "no workflow is open: call open_workflow") && strings.Contains(string(m.Parts), `"isError":true`) {
			refused = true
		}
	}
	if !refused {
		t.Error("a call to apply_patch was not refused")
	}
	got := map[string]bool{}
	for done := false; !done; {
		select {
		case e := <-events:
			got[e.Type] = true
		default:
			done = true
		}
	}
	if !got["agent.started"] || !got["agent.finished"] {
		t.Errorf("events on the conversation's topic: %v", got)
	}
	if wf, _ := f.st.Workflow(ctx, f.ws.ID, f.wf.ID); wf.Name != "Untitled" {
		t.Errorf("a workflow was renamed: %q", wf.Name)
	}
}

// held is a model that answers only once released.
type held struct {
	*scripted
	release chan struct{}
}

func (h *held) Get(context.Context, string, string) (llm.Provider, llm.Info, error) {
	return h, llm.Info{ID: "fake", Kind: "fake", Name: "Fake"}, nil
}

func (h *held) Stream(ctx context.Context, req llm.Request, on func(llm.Event)) (*llm.Response, error) {
	select {
	case <-h.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return h.scripted.Stream(ctx, req, on)
}

// An answer at work counts: a restart lets it finish.
func TestAnsweringCountsAnswersAtWork(t *testing.T) {
	f := setup(t)
	conv, err := f.st.ConversationForWorkspace(context.Background(), f.ws.ID, f.u.ID)
	if err != nil {
		t.Fatal(err)
	}
	model := &held{scripted: &scripted{}, release: make(chan struct{})}
	ag := agent.New(f.st, f.eng, model, f.bus, f.log)
	if _, err := ag.Send(*f.u, domain.Workflow{WorkspaceID: f.ws.ID}, conv, "hi", agent.Options{Mode: domain.AgentAuto}); err != nil {
		t.Fatal(err)
	}
	for i := 0; ag.Answering() != 1; i++ {
		if i > 300 {
			t.Fatalf("answering = %d, want 1", ag.Answering())
		}
		time.Sleep(10 * time.Millisecond)
	}
	close(model.release)
	for i := 0; ag.Busy(conv.ID); i++ {
		if i > 300 {
			t.Fatal("still answering")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if ag.Answering() != 0 {
		t.Error("a finished answer still counts")
	}
}
