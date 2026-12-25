package agent_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/nodes/native"
)

// The workspace assistant makes a workflow, builds and tests it, goes on to
// another one, and in the next message still has it open.
func TestWorkspaceAssistantBuildsWorkflows(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	conv, err := f.st.ConversationForWorkspace(ctx, f.ws.ID, f.u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.st.CreateProject(ctx, &domain.Project{WorkspaceID: f.ws.ID, Name: "Vendas"}); err != nil {
		t.Fatal(err)
	}
	manual := []any{map[string]any{"op": "add_node", "id": "start", "type": "trigger.manual", "name": "Começar"}, weekly[1], weekly[2]}
	f.conv = conv
	first := &scripted{turns: []llm.Message{
		calls(call("new", "create_workflow", map[string]any{"name": "Aviso semanal", "description": "Avisa", "project": "vendas"}), patch("p1", manual...), call("run", "run_workflow", map[string]any{})),
		calls(call("twice", "create_workflow", map[string]any{"name": "aviso SEMANAL"}), call("empty", "create_workflow", map[string]any{"name": "Atualizar agora"}), call("get", "get_workflow", map[string]any{})),
		calls(call("back", "open_workflow", map[string]any{"workflow": "Aviso semanal"}), call("none", "open_workflow", map[string]any{"workflow": "Nenhum destes"}), call("which", "open_workflow", map[string]any{})),
		say("Fiz os dois."), say("Falta montar o segundo."),
	}}
	told := converse(t, f, first, "Monte um aviso semanal e um botão")
	for id, want := range map[string]string{
		"new": `"address":"/workflow/`, "p1": `"ok":true`, "run": `"status":"success"`, "twice": `there is a workflow named "Aviso semanal" already`,
		"empty": `"open":true`, "get": `"name":"Atualizar agora"`, "back": `"published":false`, "none": "no single workflow is called", "which": "say which workflow",
	} {
		if !strings.Contains(told[id], want) {
			t.Errorf("%s: %s", id, told[id])
		}
	}
	list, _ := f.st.ListWorkflows(ctx, f.ws.ID, "")
	made := map[string]string{}
	for _, w := range list {
		made[w.Name] = w.ID
		if w.Name == "Aviso semanal" && (w.NodeCount != 2 || w.Description != "Avisa") {
			t.Errorf("%+v", w)
		}
	}
	projects, _ := f.st.ListProjects(ctx, f.ws.ID)
	for _, p := range projects {
		if p.Name == "Vendas" && p.Workflows != 1 {
			t.Errorf("the workflow is not in its project: %+v", projects)
		}
	}
	// The look tells the two apart and sees the one left empty.
	look := lastText(first.seen[len(first.seen)-1])
	if !strings.Contains(look, `workflow "Aviso semanal": the tests of this turn ran every other step`) || !strings.Contains(look, `the workflow "Atualizar agora" is empty`) {
		t.Errorf("look:\n%s", look)
	}

	second := &scripted{turns: []llm.Message{calls(patch("p2", map[string]any{"op": "update_node", "id": "set", "name": "Montar"})), say("Pronto."), say("OK")}}
	told = converse(t, f, second, "Muda o nome do passo")
	if !strings.Contains(told["p2"], `"ok":true`) {
		t.Errorf("p2: %s", told["p2"])
	}
	note := second.seen[0].Messages[len(second.seen[0].Messages)-1].Parts[1].Text
	if !strings.Contains(note, `workflow still open: "Aviso semanal" (id `+made["Aviso semanal"]+`, 2 steps)`) {
		t.Errorf("note: %s", note)
	}
	if wf, _ := f.st.Workflow(ctx, f.ws.ID, made["Aviso semanal"]); wf.Graph.Node("Montar") == nil {
		t.Error("the step was not renamed")
	}
}

// Asked to approve, a person is told which workflow it is about and which
// steps are added, changed and taken out.
func TestApprovalsSayWhatTheyAreAbout(t *testing.T) {
	f := setup(t)
	f.eng.Registry().Register(native.All()...)
	ctx := context.Background()
	conv, err := f.st.ConversationForWorkspace(ctx, f.ws.ID, f.u.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.conv, f.mode = conv, domain.AgentAsk
	model := &scripted{turns: []llm.Message{
		calls(call("new", "create_workflow", map[string]any{"name": "Avisos"}), patch("p1",
			map[string]any{"op": "add_node", "id": "start", "type": "trigger.manual", "name": "Começar"},
			map[string]any{"op": "add_node", "id": "old", "type": "core.noop", "name": "Provisório"},
			map[string]any{"op": "connect", "source": "start", "target": "old"})),
		calls(patch("p2", map[string]any{"op": "remove_node", "id": "old"},
			map[string]any{"op": "update_node", "id": "start", "name": "Começar à mão"},
			map[string]any{"op": "add_node", "id": "mail", "type": "email.send", "name": "Avisar", "params": map[string]any{"to": "team@example.com", "subject": "Oi"}},
			map[string]any{"op": "connect", "source": "start", "target": "mail"}), call("run", "run_workflow", map[string]any{})),
	}}
	a := agent.New(f.st, f.eng, model, f.bus, f.log)
	events, unsub := f.bus.Subscribe(eventbus.ConversationTopic(f.conv.ID))
	defer unsub()
	asked := make(chan map[string]any, 8)
	go func() {
		for ev := range events {
			if m, ok := ev.Data.(map[string]any); ok && ev.Type == "agent.interaction" {
				asked <- m
				_ = a.Resolve(f.ws.ID, m["id"].(string), agent.Answer{Approved: m["kind"] == "patch", UserID: f.u.ID, Admin: true})
			}
		}
	}()
	told := converseWith(t, f, a, model, "Monte os avisos")
	if !strings.Contains(told["run"], "did not allow this test run") {
		t.Errorf("run: %s", told["run"])
	}
	for _, want := range []struct {
		kind  string
		steps map[string][]string
	}{
		{"patch", map[string][]string{"added": {"Começar", "Provisório"}}},
		{"patch", map[string][]string{"added": {"Avisar"}, "changed": {"Começar à mão"}, "removed": {"Provisório"}}},
		{"run", nil},
	} {
		m := <-asked
		wf, _ := m["workflow"].(map[string]any)
		steps, _ := m["steps"].(map[string][]string)
		if m["kind"] != want.kind || wf["name"] != "Avisos" || wf["id"] == "" || !reflect.DeepEqual(steps, want.steps) {
			t.Errorf("asked %v about %v, steps %v; want %s, %v", m["kind"], wf, steps, want.kind, want.steps)
		}
	}
}

// In a workflow's own conversation no other one can be opened.
func TestAWorkflowsConversationStaysOnIt(t *testing.T) {
	f := setup(t)
	model := &scripted{turns: []llm.Message{calls(call("o", "open_workflow", map[string]any{"workflow": "Untitled"}))}}
	a := agent.New(f.st, f.eng, model, f.bus, f.log)
	told := converseWith(t, f, a, model, "go")
	if !strings.Contains(told["o"], "unknown tool") {
		t.Errorf("o: %s", told["o"])
	}
	for _, tl := range model.seen[0].Tools {
		if tl.Name == "open_workflow" || tl.Name == "create_workflow" {
			t.Errorf("%s offered in a workflow's conversation", tl.Name)
		}
	}
}
