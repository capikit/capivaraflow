package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/llm"
)

func msg(id, role string, parts ...llm.Part) domain.Message {
	b, _ := json.Marshal(parts)
	return domain.Message{ID: id, Role: role, Parts: b}
}

func TestBuildHistoryUsesLatestSummary(t *testing.T) {
	meta, _ := json.Marshal(summaryMeta{KeepFrom: "u2", Messages: 2})
	msgs := []domain.Message{
		msg("u1", "user", llm.Part{Type: "text", Text: "old request"}),
		msg("a1", "assistant", llm.Part{Type: "text", Text: "old answer"}),
		msg("u2", "user", llm.Part{Type: "text", Text: "recent request"}),
		msg("a2", "assistant", llm.Part{Type: "text", Text: "recent answer"}),
		msg("s1", "user", llm.Part{Type: summaryPart, Text: "the gist", Meta: meta}),
		msg("u3", "user", llm.Part{Type: "text", Text: "new request"}),
	}
	got := buildHistory(msgs).models()
	if len(got) != 3 {
		t.Fatalf("want summary+u2, a2, u3; got %d messages: %+v", len(got), got)
	}
	if !strings.Contains(got[0].Parts[0].Text, "the gist") || got[0].Parts[1].Text != "recent request" {
		t.Fatalf("summary should open the history merged with the first kept user message: %+v", got[0])
	}
	if got[2].Role != "user" || got[2].Parts[0].Text != "new request" {
		t.Fatalf("messages after the summary follow: %+v", got[2])
	}
	for _, m := range got {
		for _, p := range m.Parts {
			if p.Type == summaryPart || strings.Contains(p.Text, "old request") || strings.Contains(p.Text, "old answer") {
				t.Fatalf("summarised messages must not reach the model: %+v", got)
			}
		}
	}
}

func TestBuildHistoryWithoutSummary(t *testing.T) {
	msgs := []domain.Message{msg("u1", "user", llm.Part{Type: "text", Text: "hi"})}
	if got := buildHistory(msgs).models(); len(got) != 1 || got[0].Parts[0].Text != "hi" {
		t.Fatalf("got %+v", got)
	}
}

func TestTranscriptDropsOldestPastBudget(t *testing.T) {
	msgs := []domain.Message{
		msg("u1", "user"), msg("a1", "assistant"), msg("u2", "user"),
	}
	parts := [][]llm.Part{
		{{Type: "text", Text: strings.Repeat("a", 500)}, {Type: "text", Text: "canvas note", Hidden: true}},
		{{Type: "tool_call", Name: "get_workflow", Input: json.RawMessage(`{}`)}},
		{{Type: "tool_result", Name: "get_workflow", Content: strings.Repeat("r", 5000)}},
	}
	out := transcript("before", msgs, parts, 2000, true)
	if !strings.HasPrefix(out, "Earlier summary:\nbefore") {
		t.Fatalf("the earlier summary must stay: %q", out[:40])
	}
	if strings.Contains(out, "canvas note") {
		t.Fatal("hidden context notes are left out")
	}
	if !strings.Contains(out, "get_workflow result") || len(out) > 2000 {
		t.Fatalf("tool results are cut and the text fits the budget (%d): %q", len(out), out)
	}
}

func TestPolicyBySize(t *testing.T) {
	small, big := policyFor(8192), policyFor(200000)
	if small.trigger >= big.trigger || small.words >= big.words || small.keep >= big.keep {
		t.Fatalf("small models summarise earlier and shorter: %+v %+v", small, big)
	}
}
