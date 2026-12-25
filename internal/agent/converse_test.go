package agent_test

import (
	"context"
	"strings"
	"testing"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/nodes/native"
)

// converse sends a message to the assistant of the fixture's workflow (or of
// the workspace, when the fixture's conversation belongs to none), waits for
// the turn to end and returns what each call was answered, by its id.
func converse(t *testing.T, f *fixture, model *scripted, text string) map[string]string {
	t.Helper()
	return converseWith(t, f, agent.New(f.st, f.eng, model, f.bus, f.log), model, text)
}

func converseWith(t *testing.T, f *fixture, a *agent.Agent, model *scripted, text string) map[string]string {
	t.Helper()
	wf, topic := domain.Workflow{WorkspaceID: f.ws.ID}, eventbus.ConversationTopic(f.conv.ID)
	if f.conv.WorkflowID != "" {
		var err error
		if wf, err = f.st.Workflow(context.Background(), f.ws.ID, f.wf.ID); err != nil {
			t.Fatal(err)
		}
		topic = eventbus.WorkflowTopic(f.wf.ID)
	}
	events, unsub := f.bus.Subscribe(topic)
	defer unsub()
	mode := f.mode
	if mode == "" {
		mode = domain.AgentAuto
	}
	if _, err := a.Send(*f.u, wf, f.conv, text, agent.Options{Mode: mode}); err != nil {
		t.Fatal(err)
	}
	for ev := range events {
		if ev.Type == "agent.finished" {
			break
		}
	}
	told := map[string]string{}
	for _, req := range model.seen {
		for _, m := range req.Messages {
			for _, p := range m.Parts {
				if p.Type == "tool_result" {
					told[p.ID] = p.Content
				}
			}
		}
	}
	return told
}

// A step added without a name goes by its type's, and the workflow keeps the
// name the person gave it: the assistant is told both.
func TestNamesAreGivenAndKept(t *testing.T) {
	f := setup(t)
	model := &scripted{turns: []llm.Message{
		{Role: "assistant", Parts: []llm.Part{call("bare", "apply_patch", map[string]any{"summary": "s", "operations": []any{
			map[string]any{"op": "add_node", "id": "start", "type": "trigger.manual", "name": "Início"},
			map[string]any{"op": "add_node", "id": "label", "type": "core.set", "params": map[string]any{"fields": map[string]any{"a": "1"}}},
			map[string]any{"op": "connect", "source": "start", "target": "label"},
		}})}},
		{Role: "assistant", Parts: []llm.Part{call("named", "apply_patch", map[string]any{"summary": "s", "operations": []any{
			map[string]any{"op": "update_node", "id": "label", "name": "Marcar o pedido"},
		}})}},
		{Role: "assistant", Parts: []llm.Part{call("info", "set_workflow_info", map[string]any{"name": "Another", "description": "Marks orders."})}},
	}}
	told := converse(t, f, model, "Marque os pedidos")
	if !strings.Contains(told["bare"], `these steps have no name of their own: label (\"Set fields\"); give each a short one`) {
		t.Errorf("an unnamed step: %s", told["bare"])
	}
	if strings.Contains(told["named"], "no name of their own") {
		t.Errorf("still told after it has one: %s", told["named"])
	}
	if !strings.Contains(told["info"], "keeps the name the user gave it") {
		t.Errorf("the workflow's name: %s", told["info"])
	}
	if wf, _ := f.st.Workflow(context.Background(), f.ws.ID, f.wf.ID); wf.Name != "Untitled" || wf.Description != "Marks orders." {
		t.Errorf("workflow: %q, %q", wf.Name, wf.Description)
	}
}

// A step that changes kind goes by the name of what it is now, and every edit
// says which steps have no connection and what there is to give them.
func TestAStepOfAnotherKindAndWithoutConnection(t *testing.T) {
	f := setup(t)
	f.eng.Registry().Register(native.All()...)
	f.eng.Registry().RegisterCredential(native.Credentials()...)
	credential := func(name, typ string) string {
		c := &domain.Credential{WorkspaceID: f.ws.ID, Name: name, Type: typ, Data: []byte("x"), CreatedBy: f.u.ID}
		if err := f.st.CreateCredential(context.Background(), c); err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	credential("Database", "postgres")
	model := &scripted{turns: []llm.Message{
		calls(patch("none", map[string]any{"op": "add_node", "id": "start", "type": "trigger.manual", "name": "Começar"},
			map[string]any{"op": "add_node", "id": "mail", "type": "email.send", "name": "Avisar", "params": map[string]any{"to": "team@example.com", "subject": "Oi"}},
			map[string]any{"op": "add_node", "id": "rows", "type": "table.query", "params": map[string]any{"table": "orders"}},
			map[string]any{"op": "add_node", "id": "more", "type": "table.query", "name": "Ler os pedidos", "params": map[string]any{"table": "orders"}})),
		calls(patch("swap", map[string]any{"op": "update_node", "id": "rows", "type": "table.insert", "params": map[string]any{"table": "orders"}},
			map[string]any{"op": "update_node", "id": "more", "type": "table.insert", "params": map[string]any{"table": "orders"}})),
		calls(patch("unknown", map[string]any{"op": "update_node", "id": "rows", "type": "table.nothing"})),
	}}
	told := converse(t, f, model, "Avise a equipe")
	name := func(typ string) string {
		n, _ := f.eng.Registry().Get(typ)
		return n.Descriptor().DisplayName
	}
	if !strings.Contains(told["none"], `\"Avisar\" needs a connection (smtp) and there is none here: ask for it once`) {
		t.Errorf("no connection: %s", told["none"])
	}
	if !strings.Contains(told["swap"], `rows (\"`+name("table.insert")+`\")`) || strings.Contains(told["swap"], `"name":"`+name("table.query")+`"`) || !strings.Contains(told["swap"], `"name":"Ler os pedidos"`) {
		t.Errorf("another kind: %s", told["swap"])
	}
	if !strings.Contains(told["unknown"], "table.nothing") || !strings.Contains(told["unknown"], "nothing was changed") {
		t.Errorf("a kind that does not exist: %s", told["unknown"])
	}
	id := credential("Work mail", "smtp")
	model = &scripted{turns: []llm.Message{calls(call("get", "get_workflow", map[string]any{})), calls(patch("given", map[string]any{"op": "update_node", "id": "mail", "credential": id}))}}
	told = converse(t, f, model, "E agora?")
	if !strings.Contains(told["get"], `(\"Work mail\", id `+id+`)`) || strings.Contains(told["get"], "Database") {
		t.Errorf("a connection to use: %s", told["get"])
	}
	if strings.Contains(told["given"], `"withoutCredential"`) || !strings.Contains(told["given"], `"ok":true`) {
		t.Errorf("with its connection: %s", told["given"])
	}
}
