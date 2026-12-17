package agent_test

import (
	"errors"
	"testing"
	"time"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/llm"
)

// A room task's questions and approvals are answered only by the person
// it names (the room's creator) or a workspace administrator, and they stay
// out of the editor's pending list.
func TestApproveByLimitsWhoAnswers(t *testing.T) {
	f := setup(t)
	model := &scripted{turns: []llm.Message{
		{Role: "assistant", Parts: []llm.Part{call("q1", "ask_user", map[string]any{"questions": []any{
			map[string]any{"id": "go", "question": "Go on?", "options": []any{"yes", "no"}}}})}},
		{Role: "assistant", Parts: []llm.Part{{Type: "text", Text: "done"}}},
	}}
	a := agent.New(f.st, f.eng, model, f.bus, f.log)
	conv, err := f.st.CreateRoomConversation(t.Context(), *f.wf, "room1", "task", f.u.ID)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	opts := agent.Options{Mode: domain.AgentAsk, Topic: "room:room1", ApproveBy: "creator", OnDone: func(err error) { done <- err }}
	if _, err := a.Send(*f.u, *f.wf, conv, "task", opts); err != nil {
		t.Fatal(err)
	}
	var id string
	for deadline := time.Now().Add(5 * time.Second); id == ""; {
		if p := a.PendingConversation(conv.ID); len(p) > 0 {
			id = p[0]["id"].(string)
		}
		if time.Now().After(deadline) {
			t.Fatal("no question asked")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(a.Pending(f.wf.ID)) != 0 {
		t.Fatal("a room task's question showed in the editor")
	}
	err = a.Resolve(f.ws.ID, id, agent.Answer{Approved: true, UserID: "someone-else"})
	if !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("another editor answering: %v", err)
	}
	if err := a.Resolve(f.ws.ID, id, agent.Answer{Approved: true, UserID: "creator", Answers: map[string]any{"go": "yes"}}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the turn did not end")
	}
}
