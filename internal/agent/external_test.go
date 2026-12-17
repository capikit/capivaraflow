package agent_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/llm"
)

// external is a fake agent with its own loop (like the CLI providers): it
// starts session "s1", and later forgets it.
type external struct {
	scripted
	mu    sync.Mutex
	turns []llm.ExternalTurn
	lost  bool
}

func (e *external) Get(context.Context, string, string) (llm.Provider, llm.Info, error) {
	return e, llm.Info{ID: "ext", Kind: "fakecli", Name: "Fake CLI"}, nil
}

func (e *external) Turn(_ context.Context, t llm.ExternalTurn, on func(llm.ExternalEvent)) (llm.ExternalResult, error) {
	e.mu.Lock()
	e.turns = append(e.turns, t)
	n, lost := len(e.turns), e.lost
	e.mu.Unlock()
	if t.SessionID != "" && lost {
		return llm.ExternalResult{}, fmt.Errorf("fake: %w", llm.ErrSessionNotFound)
	}
	sid := t.SessionID
	if sid == "" {
		sid = fmt.Sprintf("s%d", n)
		on(llm.ExternalEvent{Type: "session", Text: sid})
	}
	text := fmt.Sprintf("answer %d", n)
	on(llm.ExternalEvent{Type: "text", Text: text})
	return llm.ExternalResult{SessionID: sid, Text: text}, nil
}

func TestExternalSessionLostKeepsTheNewAnswer(t *testing.T) {
	f := setup(t)
	ext := &external{}
	ag := agent.New(f.st, f.eng, ext, f.bus, f.log)
	ag.SetMCPURL("http://127.0.0.1:1/api/mcp/agent")
	send := func(text string) {
		t.Helper()
		if _, err := ag.Send(*f.u, *f.wf, f.conv, text, agent.Options{Mode: domain.AgentAuto, Effort: "low"}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
		for i := 0; ag.Busy(f.conv.ID); i++ {
			if i > 500 {
				t.Fatal("agent still busy")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	send("first")
	ext.mu.Lock()
	ext.lost = true
	ext.mu.Unlock()
	send("second")

	ext.mu.Lock()
	turns := append([]llm.ExternalTurn(nil), ext.turns...)
	ext.mu.Unlock()
	if len(turns) != 3 || turns[1].SessionID != "s1" || turns[2].SessionID != "" ||
		!strings.Contains(turns[2].Prompt, "answer 1") || turns[0].Effort != "low" {
		t.Fatalf("turns %+v", turns)
	}
	msgs, err := f.st.Messages(context.Background(), f.conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	last := string(msgs[len(msgs)-1].Parts)
	if !strings.Contains(last, "answer 3") || !strings.Contains(last, `"s3"`) {
		t.Errorf("the new session's answer was not kept: %s", last)
	}
}
