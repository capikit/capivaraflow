package core

import (
	"testing"

	"capivaraflow/internal/domain"
)

// A webhook left on its own answers with the "Answer the request" step when a
// run from it can get to one, and at once when none can; what the trigger
// says wins over both.
func TestAWebhookAnswersWithTheStepThatIsThere(t *testing.T) {
	off := true
	for _, c := range []struct {
		name    string
		respond any
		ops     []domain.PatchOp
		want    string
	}{
		{"no answer step", nil, nil, RespondNow},
		{"one after another step", nil, []domain.PatchOp{
			{Op: "add_node", ID: "a", Type: "core.set", Name: "Check"},
			{Op: "add_node", ID: "r", Type: AnswerStep, Name: "Answer"},
			{Op: "connect", Source: "t", Target: "a"}, {Op: "connect", Source: "a", Target: "r"}}, RespondStep},
		{"the choice of the editor", RespondAuto, []domain.PatchOp{
			{Op: "add_node", ID: "r", Type: AnswerStep, Name: "Answer"}, {Op: "connect", Source: "t", Target: "r"}}, RespondStep},
		{"one no run gets to", nil, []domain.PatchOp{
			{Op: "add_node", ID: "r", Type: AnswerStep, Name: "Answer"}}, RespondNow},
		{"one switched off", nil, []domain.PatchOp{
			{Op: "add_node", ID: "r", Type: AnswerStep, Name: "Answer", Disabled: &off}, {Op: "connect", Source: "t", Target: "r"}}, RespondNow},
		{"at once, on purpose", RespondNow, []domain.PatchOp{
			{Op: "add_node", ID: "r", Type: AnswerStep, Name: "Answer"}, {Op: "connect", Source: "t", Target: "r"}}, RespondNow},
		{"the last step", RespondLast, nil, RespondLast},
	} {
		params := map[string]any{"path": "x"}
		if c.respond != nil {
			params["respond"] = c.respond
		}
		g, _, err := domain.ApplyPatch(domain.Graph{}, append([]domain.PatchOp{{Op: "add_node", ID: "t", Type: "trigger.webhook", Name: "Hook", Params: params}}, c.ops...))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := RespondOf(g, *g.Node("t")); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
