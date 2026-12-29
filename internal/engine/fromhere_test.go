package engine_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/engine"
)

// runNow runs a graph of the workflow "wf" and answers how it went.
func runNow(t *testing.T, eng *engine.Engine, ex *domain.Execution) (domain.Execution, map[string]domain.NodeRun) {
	t.Helper()
	ex.WorkspaceID, ex.WorkflowID, ex.Mode = "ws", "wf", domain.ModeManual
	if err := eng.Submit(t.Context(), ex); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	res, err := eng.Wait(ctx, "", ex.ID)
	if err != nil {
		t.Fatal(err)
	}
	runs := map[string]domain.NodeRun{}
	for _, r := range res.NodeRuns {
		runs[r.NodeName] = r
	}
	return res, runs
}

// A run that starts in the middle goes on from what the steps before gave the
// last time they worked.
func TestRunFromHere(t *testing.T) {
	eng, _ := setup(t)
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "ask", Type: "trigger.form", Name: "Ask", Params: map[string]any{"path": "ask", "fields": []any{map[string]any{"name": "who"}}}},
		{Op: "add_node", ID: "big", Type: "core.if", Name: "Big?", Params: map[string]any{"condition": "{{ $json.total > 10 }}"}},
		{Op: "add_node", ID: "say", Type: "core.set", Name: "Say", Params: map[string]any{"fields": []any{
			map[string]any{"name": "text", "value": `{{ $json.total }} of {{ $("Ask").first().json.who }}`}}}},
		{Op: "add_node", ID: "small", Type: "core.set", Name: "Small"},
		{Op: "connect", Source: "ask", Target: "big"},
		{Op: "connect", Source: "big", SourcePort: "true", Target: "say"},
		{Op: "connect", Source: "big", SourcePort: "false", Target: "small"},
	})
	text := func(when string, ex *domain.Execution, want string) {
		t.Helper()
		res, runs := runNow(t, eng, ex)
		if res.Status != domain.StatusSuccess || len(runs["Say"].Output["main"]) == 0 {
			t.Fatalf("%s: %s %s %+v", when, res.Status, res.Error, runs["Say"])
		}
		if got := fmt.Sprint(runs["Say"].Output["main"][0]["text"]); got != want {
			t.Errorf("%s: %q, want %q", when, got, want)
		}
		if _, again := runs["Ask"]; again && ex.StartNode == "say" {
			t.Errorf("%s: the steps before ran again", when)
		}
	}
	// Nothing ran yet: it starts with an empty item, as always.
	if res, runs := runNow(t, eng, &domain.Execution{Graph: g, StartNode: "small"}); res.Status != domain.StatusSuccess || len(runs["Small"].Input) != 1 {
		t.Errorf("nothing to go on from: %s %+v", res.Status, runs["Small"])
	}
	text("the whole workflow", &domain.Execution{Graph: g, TriggerData: domain.Item{"who": "Ana Lima", "total": 20}}, "20 of Ana Lima")
	text("from here", &domain.Execution{Graph: g, StartNode: "say"}, "20 of Ana Lima")
	// A check run says what steps would do: nothing to go on from.
	if res, _ := runNow(t, eng, &domain.Execution{Graph: g, Check: true, TriggerData: domain.Item{"who": "Bruno Reis", "total": 90}}); res.Status != domain.StatusSuccess {
		t.Fatal(res.Error)
	}
	text("after a check run", &domain.Execution{Graph: g, StartNode: "say"}, "20 of Ana Lima")
	text("given what to start with", &domain.Execution{Graph: g, StartNode: "big", TriggerData: domain.Item{"total": 30}}, "30 of Ana Lima")
	pinned := g.Clone()
	pinned.Node("ask").PinnedData = []map[string]any{{"who": "Carla Dias", "total": 40}}
	text("with sample data in a step before", &domain.Execution{Graph: pinned, StartNode: "big"}, "40 of Carla Dias")
	// The other way out of the condition gave nothing.
	if res, runs := runNow(t, eng, &domain.Execution{Graph: g, StartNode: "small"}); res.Status != domain.StatusSuccess || len(runs["Small"].Input[0]) != 0 {
		t.Errorf("the way not taken: %s %+v", res.Status, runs["Small"])
	}
}
