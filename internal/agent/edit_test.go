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

// waitFinished waits for the assistant's turn to end.
func waitFinished(t *testing.T, events <-chan eventbus.Event) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.Type == "agent.finished" {
				return
			}
		case <-deadline:
			t.Fatal("the assistant did not finish")
		}
	}
}

// An edited message takes the place of the old one: it and the answers
// after it leave the conversation, and the model answers the new text.
func TestEditedMessageReplacesWhatFollowed(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	model := &scripted{}
	events, unsub := f.bus.Subscribe(eventbus.WorkflowTopic(f.wf.ID))
	defer unsub()
	ag := agent.New(f.st, f.eng, model, f.bus, f.log)
	opts := agent.Options{Mode: domain.AgentPlan}

	if _, err := ag.Send(*f.u, *f.wf, f.conv, "first", opts); err != nil {
		t.Fatal(err)
	}
	waitFinished(t, events)
	second, err := ag.Send(*f.u, *f.wf, f.conv, "secnd, with a typo", opts)
	if err != nil {
		t.Fatal(err)
	}
	waitFinished(t, events)

	if _, err := ag.SendFrom(*f.u, *f.wf, f.conv, second.ID, "second", opts); err != nil {
		t.Fatal(err)
	}
	waitFinished(t, events)

	msgs, err := f.st.Messages(ctx, f.conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, m := range msgs {
		texts = append(texts, m.Role+":"+string(m.Parts))
	}
	all := strings.Join(texts, "\n")
	if len(msgs) != 4 || strings.Contains(all, "typo") || !strings.Contains(all, `"second"`) || !strings.Contains(all, `"first"`) {
		t.Fatalf("conversation after the edit:\n%s", all)
	}

	// Only a message of the person can be replaced.
	if _, err := ag.SendFrom(*f.u, *f.wf, f.conv, msgs[1].ID, "x", opts); err == nil {
		t.Fatal("replacing an answer of the assistant was accepted")
	}
	if _, err := ag.SendFrom(*f.u, *f.wf, f.conv, "nope", "x", opts); err == nil {
		t.Fatal("replacing a message that does not exist was accepted")
	}
}

// Who hears that a turn ended may send the next message at once, however long
// what follows the turn takes.
func TestTheNextMessageAfterTheEnd(t *testing.T) {
	f := setup(t)
	events, unsub := f.bus.Subscribe(eventbus.WorkflowTopic(f.wf.ID))
	defer unsub()
	ag := agent.New(f.st, f.eng, &scripted{}, f.bus, f.log)
	opts := agent.Options{Mode: domain.AgentPlan, OnDone: func(error) { time.Sleep(50 * time.Millisecond) }}
	for _, text := range []string{"first", "second", "third"} {
		if _, err := ag.Send(*f.u, *f.wf, f.conv, text, opts); err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		waitFinished(t, events)
	}
}

// A model that answers with nothing is asked again instead of ending the
// turn in silence.
func TestEmptyAnswerIsAskedAgain(t *testing.T) {
	f := setup(t)
	model := &scripted{turns: []llm.Message{{Role: "assistant"}, {Role: "assistant", Parts: []llm.Part{{Type: "thinking", Text: "hm"}}},
		{Role: "assistant", Parts: []llm.Part{{Type: "text", Text: "here it is"}}}}}
	events, unsub := f.bus.Subscribe(eventbus.WorkflowTopic(f.wf.ID))
	defer unsub()
	ag := agent.New(f.st, f.eng, model, f.bus, f.log)
	if _, err := ag.Send(*f.u, *f.wf, f.conv, "build it", agent.Options{Mode: domain.AgentPlan}); err != nil {
		t.Fatal(err)
	}
	waitFinished(t, events)
	msgs, err := f.st.Messages(context.Background(), f.conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || !strings.Contains(string(msgs[1].Parts), "here it is") {
		t.Fatalf("messages: %d, last %s", len(msgs), msgs[len(msgs)-1].Parts)
	}
}
