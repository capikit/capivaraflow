package agent_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/llm"
)

// At the step limit the person gets a message saying what was done, written
// by the model; a call repeated with the same result is pointed out to it.
func TestStepLimitLeavesASummary(t *testing.T) {
	f := setup(t)
	same := call("c1", "list_tables", map[string]any{})
	again := same
	again.ID = "c2"
	model := &scripted{turns: []llm.Message{
		{Role: "assistant", Parts: []llm.Part{same}},
		{Role: "assistant", Parts: []llm.Part{again}},
		{Role: "assistant", Parts: []llm.Part{{Type: "text", Text: "I made the table; the source refused, so nothing is saved yet."}}},
	}}
	a := agent.New(f.st, f.eng, model, f.bus, f.log)
	agent.SetMaxSteps(a, 2)
	done := make(chan error, 1)
	if _, err := a.Send(*f.u, *f.wf, f.conv, "rates every hour", agent.Options{Mode: domain.AgentAuto, OnDone: func(err error) { done <- err }}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "step limit") {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the turn did not end")
	}
	msgs, err := f.st.Messages(context.Background(), f.conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	last := msgs[len(msgs)-1]
	if last.Role != "assistant" || !strings.Contains(string(last.Parts), "the source refused") {
		t.Fatalf("last message: %s %s", last.Role, last.Parts)
	}
	if !strings.Contains(string(msgs[len(msgs)-2].Parts), "got exactly this result 2 times") {
		t.Errorf("the repeat was not pointed out: %s", msgs[len(msgs)-2].Parts)
	}
	// The model is told to stop calling tools.
	model.mu.Lock()
	defer model.mu.Unlock()
	if !strings.Contains(lastText(model.seen[len(model.seen)-1]), "step limit") {
		t.Error("the model was not told about the limit")
	}
}

// When the model has nothing to say at the limit, a plain message says so.
func TestStepLimitFallsBackToAPlainMessage(t *testing.T) {
	f := setup(t)
	model := &scripted{turns: []llm.Message{
		{Role: "assistant", Parts: []llm.Part{call("c1", "list_tables", map[string]any{})}},
		{Role: "assistant", Parts: []llm.Part{{Type: "text", Text: "  "}}},
	}}
	a := agent.New(f.st, f.eng, model, f.bus, f.log)
	agent.SetMaxSteps(a, 1)
	done := make(chan error, 1)
	if _, err := a.Send(*f.u, *f.wf, f.conv, "go", agent.Options{Mode: domain.AgentAuto, OnDone: func(err error) { done <- err }}); err != nil {
		t.Fatal(err)
	}
	<-done
	msgs, _ := f.st.Messages(context.Background(), f.conv.ID)
	if last := msgs[len(msgs)-1]; !strings.Contains(string(last.Parts), "step limit for one message") {
		t.Fatalf("last message: %s", last.Parts)
	}
}

func lastText(req llm.Request) string {
	var b strings.Builder
	m := req.Messages[len(req.Messages)-1]
	for _, p := range m.Parts {
		b.WriteString(p.Text)
	}
	return b.String()
}

// A turn that ends with pages of the site missing is sent on by itself, and
// ends when nothing more is asked of it (the last time is the look over what
// was saved).
func TestSiteOfTheDocumentationGoesOn(t *testing.T) {
	f := setup(t)
	var parts []llm.Part
	for i, p := range []string{"agent", "cli", "nodes", "security"} {
		parts = append(parts, call(string(rune('a'+i)), "product_docs", map[string]any{"page": p, "part": 1}))
	}
	say := func(s string) llm.Message {
		return llm.Message{Role: "assistant", Parts: []llm.Part{{Type: "text", Text: s}}}
	}
	save := func(id string) llm.Message { // the first one is answered with the guide
		return llm.Message{Role: "assistant", Parts: []llm.Part{call(id, "save_app", map[string]any{"app": map[string]any{"name": "Docs", "pages": []any{
			map[string]any{"title": "Home", "blocks": []any{map[string]any{"type": "text", "props": map[string]any{"text": "Hello"}}}}}}})}}
	}
	turns := []llm.Message{{Role: "assistant", Parts: parts}, save("s1"), save("s2")}
	for range 9 {
		turns = append(turns, say("Done."))
	}
	model := &scripted{turns: turns}
	a := agent.New(f.st, f.eng, model, f.bus, f.log)
	done := make(chan error, 1)
	if _, err := a.Send(*f.u, *f.wf, f.conv, "a site with the documentation", agent.Options{Mode: domain.AgentAuto, OnDone: func(err error) { done <- err }}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the turn did not end")
	}
	model.mu.Lock()
	defer model.mu.Unlock()
	if len(model.seen) != 13 || !strings.Contains(lastText(model.seen[4]), "The site is not finished") {
		t.Fatalf("asked %d times; the fifth: %s", len(model.seen), lastText(model.seen[min(4, len(model.seen)-1)]))
	}
}
