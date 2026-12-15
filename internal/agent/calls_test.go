package agent

import (
	"testing"

	"capivaraflow/internal/llm"
)

// A tool call left without a result (the turn was stopped, or the person
// wrote instead of answering) gets one before the conversation goes to a model.
func TestCloseCalls(t *testing.T) {
	call := func(id string) llm.Part { return llm.Part{Type: "tool_call", ID: id, Name: "ask_user"} }
	msgs := closeCalls([]llm.Message{
		{Role: "user", Parts: []llm.Part{{Type: "text", Text: "build it"}}},
		{Role: "assistant", Parts: []llm.Part{call("a"), call("b")}},
		{Role: "user", Parts: []llm.Part{{Type: "tool_result", ID: "a", Content: "{}"}}},
		{Role: "assistant", Parts: []llm.Part{call("c")}},
		{Role: "user", Parts: []llm.Part{{Type: "text", Text: "something else"}}},
		{Role: "assistant", Parts: []llm.Part{call("d")}},
	})
	if len(msgs) != 7 {
		t.Fatalf("%d messages", len(msgs))
	}
	if p := msgs[2].Parts; len(p) != 2 || p[0].ID != "b" || !p[0].IsError || p[1].ID != "a" {
		t.Fatalf("second call of a message not closed: %+v", p)
	}
	if p := msgs[4].Parts; len(p) != 2 || p[0].Type != "tool_result" || p[0].ID != "c" || p[1].Text != "something else" {
		t.Fatalf("call before a new message not closed: %+v", p)
	}
	if p := msgs[6].Parts; msgs[6].Role != "user" || len(p) != 1 || p[0].ID != "d" {
		t.Fatalf("last call not closed: %+v", msgs[6])
	}
}
