package agent

import (
	"strings"
	"testing"

	"capivaraflow/internal/llm"
)

func TestFitHistory(t *testing.T) {
	big := strings.Repeat("x", 5000)
	var hist []llm.Message
	for i := 0; i < 6; i++ {
		hist = append(hist,
			llm.Message{Role: "user", Parts: []llm.Part{{Type: "text", Text: "ask"}}},
			llm.Message{Role: "assistant", Parts: []llm.Part{{Type: "tool_call", ID: "c", Name: "get_workflow"}}},
			llm.Message{Role: "user", Parts: []llm.Part{{Type: "tool_result", ID: "c", Content: big}}},
		)
	}
	out := fitHistory(hist, 6000)
	if size(out) > 6000 {
		t.Fatalf("history not fitted: %d", size(out))
	}
	if !plainUser(out[0]) {
		t.Fatal("must start at a plain user message, so no tool result is orphaned")
	}
	last := out[len(out)-1].Parts[0].Content
	if len(last) > 2600 || len(last) < 2000 {
		t.Fatalf("recent tool result should keep about 2500 chars, got %d", len(last))
	}
	if hist[2].Parts[0].Content != big {
		t.Fatal("the stored history must not change")
	}
}

func TestCompactTools(t *testing.T) {
	r := &run{wfID: "wf"} // a workflow's assistant: every tool
	got := compactToolList(r.tools())
	if len(got) != len(compactTools) {
		t.Fatalf("got %d compact tools, want %d (a name in compactTools does not exist?)", len(got), len(compactTools))
	}
	if size([]llm.Message{{Parts: []llm.Part{{Text: compactPrompt}}}}) > 2500 {
		t.Fatal("compact prompt grew too large for small models")
	}
}
