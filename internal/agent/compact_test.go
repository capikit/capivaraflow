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
	got := compactToolList(r.tools(), compactTools)
	if len(got) != len(compactTools) {
		t.Fatalf("got %d compact tools, want %d (a name in compactTools does not exist?)", len(got), len(compactTools))
	}
	if size([]llm.Message{{Parts: []llm.Part{{Text: compactPrompt}}}}) > 2500 {
		t.Fatal("compact prompt grew too large for small models")
	}
}

// Every tool a compact run names exists, and what is sent before the
// conversation leaves room in the smallest plan we know (8000 tokens a
// minute): the workspace assistant's full request does not fit one.
func TestCompactRunFits(t *testing.T) {
	for wf, keep := range map[string]map[string]bool{"": compactWorkspaceTools, "wf": compactTools} {
		r := &run{a: &Agent{}, wfID: wf}
		p := plan{System: r.system(), Tools: r.tools(), MaxOut: 64000}
		full := len(p.System) + toolsSize(p.Tools)
		tighten(&p, 8000)
		if len(p.Tools) != len(keep) {
			t.Errorf("wf=%q: %d tools of the %d named", wf, len(p.Tools), len(keep))
		}
		fixed := len(p.System) + toolsSize(p.Tools)
		t.Logf("wf=%q: %d characters, compact %d", wf, full, fixed)
		if fixed > 11500 || smallBudget(p) < 5000 {
			t.Errorf("wf=%q: %d characters before the conversation, %d left for it", wf, fixed, smallBudget(p))
		}
	}
	// A subagent keeps its own tools; a middling limit only cuts the history.
	p := plan{System: "s", Tools: []llm.Tool{{Name: "fetch_url"}}, MaxOut: 64000, Sub: true}
	tighten(&p, 8000)
	if len(p.Tools) != 1 || p.System != "s" || p.Small != 8000 {
		t.Errorf("subagent: %+v", p)
	}
	p = plan{System: "s", Tools: []llm.Tool{{Name: "fetch_url"}}, MaxOut: 64000}
	tighten(&p, 30000)
	if len(p.Tools) != 1 || p.System != "s" {
		t.Errorf("middling limit: %+v", p)
	}
}

// One long turn loses its oldest steps, never the person's message, and
// every tool result keeps its call.
func TestDropSteps(t *testing.T) {
	hist := []llm.Message{{Role: "user", Parts: []llm.Part{{Type: "text", Text: "build it"}}}}
	for i := range 20 {
		id := string(rune('a' + i))
		hist = append(hist,
			llm.Message{Role: "assistant", Parts: []llm.Part{{Type: "tool_call", ID: id, Name: "x"}}},
			llm.Message{Role: "user", Parts: []llm.Part{{Type: "tool_result", ID: id, Content: strings.Repeat("r", 300)}}})
	}
	got := fitHistory(hist, 2500)
	if size(got) > 2900 || got[0].Parts[0].Text != "build it" || !strings.Contains(got[0].Parts[1].Text, "left out") {
		t.Fatalf("%d characters, first %+v", size(got), got[0])
	}
	if got[1].Parts[0].ID != got[2].Parts[0].ID || got[len(got)-1].Parts[0].ID != "t" || len(hist[0].Parts) != 1 {
		t.Fatal("a call lost its result, the newest step left, or the stored history changed")
	}
}
