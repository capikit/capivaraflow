package agent_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/llm"
)

// failing is a model that refuses every call until fixed.
type failing struct {
	scripted
	broken bool
}

func (f *failing) Get(context.Context, string, string) (llm.Provider, llm.Info, error) {
	return f, llm.Info{ID: "fake", Kind: "fake", Name: "Fake"}, nil
}

func (f *failing) Stream(ctx context.Context, req llm.Request, on func(llm.Event)) (*llm.Response, error) {
	if f.broken {
		return nil, errors.New("the model refused: bad request")
	}
	return f.scripted.Stream(ctx, req, on)
}

// Why a turn failed is stored: another process (a restart) still says it,
// and it stays in the history after the next turn ends well.
func TestTurnsAreStoredWithWhyTheyEnded(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	model := &failing{broken: true}
	events, unsub := f.bus.Subscribe(eventbus.WorkflowTopic(f.wf.ID))
	defer unsub()
	ag := agent.New(f.st, f.eng, model, f.bus, f.log)
	opts := agent.Options{Mode: domain.AgentPlan}

	if _, err := ag.Send(*f.u, *f.wf, f.conv, "build it", opts); err != nil {
		t.Fatal(err)
	}
	waitFinished(t, events)
	if got := ag.LastError(f.conv.ID); !strings.Contains(got, "bad request") {
		t.Fatalf("last error: %q", got)
	}
	// A new agent on the same database (as after a restart) still knows.
	again := agent.New(f.st, f.eng, model, f.bus, f.log)
	if got := again.LastError(f.conv.ID); !strings.Contains(got, "bad request") {
		t.Fatalf("after a restart the reason is gone: %q", got)
	}
	turns := again.Turns(f.conv.ID, 10)
	if len(turns) != 1 || turns[0].Status != domain.TurnFailed || turns[0].EndedAt == nil {
		t.Fatalf("turns: %+v", turns)
	}

	// The next turn ends well: no last error, and the failed one is kept.
	model.broken = false
	if _, err := again.Send(*f.u, *f.wf, f.conv, "try again", opts); err != nil {
		t.Fatal(err)
	}
	waitFinished(t, events)
	if got := again.LastError(f.conv.ID); got != "" {
		t.Fatalf("last error after a good turn: %q", got)
	}
	turns = again.Turns(f.conv.ID, 10)
	if len(turns) != 2 || turns[0].Status != domain.TurnDone || turns[1].Status != domain.TurnFailed {
		t.Fatalf("turns after the second: %+v", turns)
	}

	// A turn the server died in is closed at the next start, with the reason.
	left := domain.AgentTurn{WorkspaceID: f.ws.ID, ConversationID: f.conv.ID, UserID: f.u.ID}
	if err := f.st.StartAgentTurn(ctx, &left); err != nil {
		t.Fatal(err)
	}
	if n, err := f.st.InterruptAgentTurns(ctx); err != nil || n != 1 {
		t.Fatalf("interrupted %d turns, %v", n, err)
	}
	if got := again.LastError(f.conv.ID); got != domain.TurnInterruptedText {
		t.Fatalf("after an interrupted turn: %q", got)
	}
}
