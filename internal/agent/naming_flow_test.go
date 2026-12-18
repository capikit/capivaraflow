package agent_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/llm"
)

// namer answers the naming call like a model would ("-" while it cannot
// tell what the automation does) and any other call with a short reply.
type namer struct {
	mu    sync.Mutex
	calls int
}

func (n *namer) Kind() string                             { return "fake" }
func (n *namer) DefaultModel() string                     { return "fake-1" }
func (n *namer) Models(context.Context) ([]string, error) { return []string{"fake-1"}, nil }
func (n *namer) Get(context.Context, string, string) (llm.Provider, llm.Info, error) {
	return n, llm.Info{ID: "fake", Kind: "fake", Name: "Fake"}, nil
}
func (n *namer) Stream(_ context.Context, req llm.Request, _ func(llm.Event)) (*llm.Response, error) {
	text := "Hello!"
	if strings.Contains(req.System, "You name automations") {
		n.mu.Lock()
		n.calls++
		n.mu.Unlock()
		text = "-"
		if strings.Contains(req.Messages[0].Parts[0].Text, "dólar") {
			text = "\"Cotação do dólar\"."
		}
	}
	return &llm.Response{Message: llm.Message{Role: "assistant", Parts: []llm.Part{{Type: "text", Text: text}}}, StopReason: "end_turn"}, nil
}

// A first "hi" does not name the workflow; the message that says what it
// should do does, and a named workflow is left alone.
func TestUnnamedWorkflowIsNamedWhenItIsClear(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.wf.Name = "Fluxo sem nome"
	if err := f.st.UpdateWorkflowMeta(ctx, f.wf.ID, f.wf.Name, ""); err != nil {
		t.Fatal(err)
	}
	model := &namer{}
	ag := agent.New(f.st, f.eng, model, f.bus, f.log)
	events, unsub := f.bus.Subscribe(eventbus.WorkflowTopic(f.wf.ID))
	defer unsub()
	send := func(text string) {
		t.Helper()
		wf, _ := f.st.Workflow(ctx, f.ws.ID, f.wf.ID)
		if _, err := ag.Send(*f.u, wf, f.conv, text, agent.Options{Mode: domain.AgentAuto}); err != nil {
			t.Fatal(err)
		}
		deadline := time.After(10 * time.Second)
		for {
			select {
			case ev := <-events:
				if ev.Type == "agent.finished" {
					time.Sleep(200 * time.Millisecond) // the naming call runs beside the turn
					return
				}
			case <-deadline:
				t.Fatal("agent did not finish")
			}
		}
	}
	name := func() string { wf, _ := f.st.Workflow(ctx, f.ws.ID, f.wf.ID); return wf.Name }

	send("oi")
	if got := name(); got != "Fluxo sem nome" {
		t.Fatalf("a greeting named it %q", got)
	}
	send("quero saber a cotação do dólar a cada 15 minutos")
	if got := name(); got != "Cotação do dólar" {
		t.Fatalf("name = %q", got)
	}
	model.mu.Lock()
	before := model.calls
	model.mu.Unlock()
	send("e manda no Telegram")
	model.mu.Lock()
	after := model.calls
	model.mu.Unlock()
	if name() != "Cotação do dólar" || after != before {
		t.Fatalf("a named workflow was named again (%q, %d naming calls)", name(), after-before)
	}
}
