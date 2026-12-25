package agent_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/llm"
)

// The model learns at once that a connection would go nowhere: a new one is
// refused with what to do instead, and one from before is pointed out when it
// reads the workflow and after every change.
func TestAgentIsToldOfConnectionsNoRunFollows(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	g := domain.Graph{
		Nodes: []domain.Node{
			{ID: "start", Name: "Start", Type: "trigger.manual"},
			{ID: "rate", Name: "Rate", Type: "core.code", Params: map[string]any{"code": "return []"}},
			{ID: "planb", Name: "Plan B", Type: "core.code", Params: map[string]any{"code": "return []"}},
		},
		Edges: []domain.Edge{
			{ID: "1", Source: "start", SourcePort: "main", Target: "rate", TargetPort: "main"},
			{ID: "2", Source: "rate", SourcePort: "fallback", Target: "planb", TargetPort: "main"},
		},
	}
	if _, err := f.st.SaveWorkflowGraph(ctx, f.wf.ID, f.wf.Revision, g); err != nil {
		t.Fatal(err)
	}
	patch := func(id string, ops ...any) llm.Message {
		return llm.Message{Role: "assistant", Parts: []llm.Part{call(id, "apply_patch", map[string]any{"summary": "s", "operations": ops})}}
	}
	link := func(source, port, target string) map[string]any {
		return map[string]any{"op": "connect", "source": source, "sourcePort": port, "target": target}
	}
	model := &scripted{turns: []llm.Message{
		{Role: "assistant", Parts: []llm.Part{call("read", "get_workflow", map[string]any{})}},
		patch("again", link("Rate", "fallback", "Plan B")),
		patch("fixed",
			map[string]any{"op": "disconnect", "source": "Rate", "target": "Plan B"},
			map[string]any{"op": "update_node", "id": "Rate", "continueOnFail": true},
			map[string]any{"op": "add_node", "id": "if", "type": "core.if", "name": "Failed?", "params": map[string]any{"condition": "{{ $json.error }}"}},
			map[string]any{"op": "add_node", "id": "join", "type": "core.merge", "name": "Join"},
			link("Rate", "", "Failed?"), link("Failed?", "true", "Plan B"), link("Plan B", "", "Join")),
		patch("whole", link("Failed?", "false", "Join")),
		{Role: "assistant", Parts: []llm.Part{{Type: "text", Text: "Done."}}},
	}}
	events, unsub := f.bus.Subscribe(eventbus.WorkflowTopic(f.wf.ID))
	defer unsub()
	if _, err := agent.New(f.st, f.eng, model, f.bus, f.log).Send(*f.u, *f.wf, f.conv, "fix the plan B", agent.Options{Mode: domain.AgentAuto}); err != nil {
		t.Fatal(err)
	}
	for ev := range events {
		if ev.Type == "agent.finished" {
			break
		}
	}

	told := map[string]llm.Part{}
	for _, req := range model.seen {
		for _, m := range req.Messages {
			for _, p := range m.Parts {
				if p.Type == "tool_result" {
					told[p.ID] = p
				}
			}
		}
	}
	unfinished := func(id string) string {
		var out struct{ Unfinished []string }
		if err := json.Unmarshal([]byte(told[id].Content), &out); err != nil {
			t.Fatalf("%s: %v in %+v", id, err, told[id])
		}
		return strings.Join(out.Unfinished, "\n")
	}
	const dead = `the connection from "Rate" to "Plan B" is never followed, because "Rate" has no output "fallback"`
	if got := unfinished("read"); !strings.Contains(got, dead) || !strings.Contains(got, `"Plan B" (core.code): nothing is connected to it`) {
		t.Errorf("reading the workflow: %s", got)
	}
	if r := told["again"]; !r.IsError || !strings.Contains(r.Content, "set continueOnFail on it and put a Condition (core.if)") {
		t.Errorf("a connection that goes nowhere: %+v", r)
	}
	if got := unfinished("fixed"); got != `"Join" (core.merge): nothing arrives at its input input2` {
		t.Errorf("half a merge: %s", got)
	}
	if got := unfinished("whole"); got != "" {
		t.Errorf("a whole workflow: %s", got)
	}
	wf, _ := f.st.Workflow(ctx, f.ws.ID, f.wf.ID)
	if l := wf.Graph.Loose(f.eng.Registry().Ports); len(l) != 0 || len(wf.Graph.Edges) != 5 {
		t.Errorf("saved: %v %+v", l, wf.Graph.Edges)
	}
}
