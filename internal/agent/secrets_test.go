package agent_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/nodes"
)

// The assistant never reads a step's secret: get_workflow and apply_patch
// answer with the mark, the live events carry the mark, and an update that
// sends the mark back keeps the stored secret.
func TestAgentNeverSeesStepSecrets(t *testing.T) {
	const secret = "agent-test-secret-value"
	f := setup(t)
	ctx := context.Background()
	g := domain.Graph{Nodes: []domain.Node{{ID: "hook", Name: "In", Type: "trigger.webhook",
		Params: map[string]any{"path": "agent-hook", "secret": secret}}}}
	if _, err := f.st.SaveWorkflowGraph(ctx, f.wf.ID, f.wf.Revision, g); err != nil {
		t.Fatal(err)
	}
	wf, _ := f.st.Workflow(ctx, f.ws.ID, f.wf.ID)

	model := &scripted{turns: []llm.Message{
		{Role: "assistant", Parts: []llm.Part{call("c1", "get_workflow", map[string]any{})}},
		{Role: "assistant", Parts: []llm.Part{call("c2", "apply_patch", map[string]any{"summary": "rename", "operations": []any{
			map[string]any{"op": "update_node", "id": "hook", "name": "Incoming",
				"params": map[string]any{"path": "agent-hook", "secret": nodes.SecretPlaceholder}, "replaceParams": true},
		}})}},
		{Role: "assistant", Parts: []llm.Part{call("c3", "apply_patch", map[string]any{"summary": "copy", "operations": []any{
			map[string]any{"op": "add_node", "type": "trigger.webhook", "name": "Copy",
				"params": map[string]any{"path": "agent-hook-2", "secret": nodes.SecretPlaceholder}},
		}})}},
		{Role: "assistant", Parts: []llm.Part{{Type: "text", Text: "done"}}},
	}}
	events, unsub := f.bus.Subscribe(eventbus.WorkflowTopic(wf.ID))
	defer unsub()
	ag := agent.New(f.st, f.eng, model, f.bus, f.log)
	if _, err := ag.Send(*f.u, wf, f.conv, "rename the trigger", agent.Options{Mode: domain.AgentAuto}); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(10 * time.Second)
wait:
	for {
		select {
		case ev := <-events:
			if strings.Contains(toJSON(ev.Data), secret) {
				t.Errorf("event %s carries the secret", ev.Type)
			}
			if ev.Type == "agent.finished" {
				break wait
			}
		case <-deadline:
			t.Fatal("agent did not finish")
		}
	}
	results := map[string]llm.Part{}
	for _, req := range model.seen {
		for _, m := range req.Messages {
			for _, p := range m.Parts {
				if strings.Contains(p.Text+p.Content, secret) {
					t.Errorf("the model was sent the secret: %+v", p)
				}
				if p.Type == "tool_result" {
					results[p.ID] = p
				}
			}
		}
	}
	if r := results["c1"]; r.IsError || !strings.Contains(r.Content, nodes.SecretPlaceholder) {
		t.Errorf("get_workflow: %+v", r)
	}
	if r := results["c2"]; r.IsError {
		t.Errorf("update with the mark refused: %+v", r)
	}
	if r := results["c3"]; !r.IsError || !strings.Contains(r.Content, "hidden mark") {
		t.Errorf("mark copied to a new step: %+v", r)
	}
	got, _ := f.st.Workflow(ctx, f.ws.ID, f.wf.ID)
	n := got.Graph.Node("hook")
	if n == nil || n.Name != "Incoming" || n.Params["secret"] != secret {
		t.Fatalf("stored step after the update: %+v", n)
	}
	for i := 0; ag.Busy(f.conv.ID); i++ {
		if i > 100 {
			t.Fatal("agent still busy")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func toJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
