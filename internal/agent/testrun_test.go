package agent_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/nodes/native"
)

// tested builds a workflow in the fixture and makes the assistant test it
// with each of the inputs; it returns what each test told it.
func tested(t *testing.T, f *fixture, ops []domain.PatchOp, inputs ...map[string]any) []map[string]any {
	t.Helper()
	ctx := context.Background()
	wf, err := f.st.Workflow(ctx, f.ws.ID, f.wf.ID)
	if err != nil {
		t.Fatal(err)
	}
	g, _, err := domain.ApplyPatch(domain.Graph{}, ops)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.SaveWorkflowGraph(ctx, wf.ID, wf.Revision, g); err != nil {
		t.Fatal(err)
	}
	model := &scripted{}
	for i, in := range inputs {
		model.turns = append(model.turns, llm.Message{Role: "assistant", Parts: []llm.Part{call(string(rune('a'+i)), "run_workflow", in)}})
	}
	told := converse(t, f, model, "Test it")
	out := make([]map[string]any, len(inputs))
	for i := range inputs {
		text := told[string(rune('a'+i))]
		if json.Unmarshal([]byte(text), &out[i]) != nil {
			out[i] = map[string]any{"refused": text}
		}
	}
	return out
}

// at walks a JSON answer: at(m, "nodes", 1, "sample").
func at(v any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, _ := v.(map[string]any)
			v = m[k]
		case int:
			l, _ := v.([]any)
			if k >= len(l) {
				return nil
			}
			v = l[k]
		}
	}
	return v
}

// A test that waits for a person comes back at once and says so; answers end
// the pauses, so each path is tested without anybody clicking.
func TestATestRunDoesNotWaitForPeople(t *testing.T) {
	f := setup(t)
	began := time.Now()
	got := tested(t, f, []domain.PatchOp{
		{Op: "add_node", ID: "hook", Type: "trigger.webhook", Name: "Pedido", Params: map[string]any{"path": "buy"}},
		{Op: "add_node", ID: "ask", Type: "core.approval", Name: "Aprovar compra", Params: map[string]any{"message": "Buy {{ $json.body.item }}?"}},
		{Op: "add_node", ID: "yes", Type: "core.set", Name: "Aprovada", Params: map[string]any{"fields": map[string]any{"state": "aprovado"}}},
		{Op: "add_node", ID: "no", Type: "core.set", Name: "Recusada", Params: map[string]any{"fields": map[string]any{"state": "recusado"}}},
		{Op: "connect", Source: "hook", Target: "ask"},
		{Op: "connect", Source: "ask", SourcePort: "approved", Target: "yes"},
		{Op: "connect", Source: "ask", SourcePort: "rejected", Target: "no"},
	},
		map[string]any{"triggerData": map[string]any{"item": "desk"}},
		map[string]any{"triggerData": map[string]any{"body": map[string]any{"item": "desk"}}, "answers": map[string]any{"Aprovar compra": "rejected"}},
		map[string]any{"answers": map[string]any{"ask": "approved"}},
		map[string]any{"answers": map[string]any{"ask": "maybe"}},
		map[string]any{"answers": map[string]any{"Pedido": "approved"}},
		map[string]any{"startNode": "Pedidos"},
		map[string]any{"answers": map[string]any{"ask": "timeout"}},
		map[string]any{"answers": map[string]any{"Aprovar compra": map[string]any{"decision": "Aprovada", "comment": "pode"}}},
		map[string]any{"answers": map[string]any{"Aprovar compra": map[string]any{"comment": "pode"}}},
	)
	if took := time.Since(began); took > 20*time.Second {
		t.Errorf("it waited %s", took)
	}
	p := got[0]
	if at(p, "status") != "waiting" || at(p, "paused", 0, "step") != "Aprovar compra" || !strings.Contains(at(p, "paused", 0, "page").(string), "/approval/") ||
		!strings.Contains(at(p, "next").(string), `answers {"Aprovar compra":"approved"}`) {
		t.Errorf("the pause: %v", p)
	}
	if at(p, "nodes", 0, "sample", 0, "body", "item") != "desk" || !strings.Contains(at(p, "note").(string), "$json.body") {
		t.Errorf("data without the shape of a request: %v", p)
	}
	if at(p, "answer", "status") != 202.0 {
		t.Errorf("what the caller gets: %v", at(p, "answer"))
	}
	if r := got[1]; at(r, "status") != "success" || at(r, "notRun", 0) != "Aprovada" || !strings.Contains(string(mustJSON(r)), `"state":"recusado"`) {
		t.Errorf("rejected: %v", r)
	}
	if r := got[2]; at(r, "status") != "success" || at(r, "notRun", 0) != "Recusada" {
		t.Errorf("approved: %v", r)
	}
	if r := got[6]; at(r, "status") != "success" || !strings.Contains(fmt.Sprint(at(r, "notRun")), "Aprovada Recusada") || !strings.Contains(string(mustJSON(r)), `"decision":"timeout"`) {
		t.Errorf("nobody answered in time: %v", r)
	}
	if r := got[7]; at(r, "status") != "success" || at(r, "notRun", 0) != "Recusada" || !strings.Contains(string(mustJSON(r)), `"comment":"pode"`) {
		t.Errorf("approved with a comment: %v", r)
	}
	for i, want := range map[int]string{3: `"approved", "rejected" or "timeout", not "maybe"`, 4: `"Pedido" is not a step that pauses; the ones that do: Aprovar compra`,
		5: `step "Pedidos" (the steps are: hook "Pedido"`, 8: `"approved", "rejected" or "timeout", not {"comment":"pode"}`} {
		if refused, _ := at(got[i], "refused").(string); !strings.Contains(refused, want) {
			t.Errorf("test %d: %v, want %s", i, got[i], want)
		}
	}
	// The test left waiting gave way to the next one.
	list, err := f.eng.Execution(context.Background(), f.ws.ID, at(p, "executionId").(string))
	if err != nil || list.Status != domain.StatusCanceled {
		t.Errorf("the paused test: %s %v", list.Status, err)
	}
}

// Whoever allows a test that goes past a decision is told what the assistant
// answers there, and the record of what it did keeps that.
func TestATestSaysWhatTheAssistantDecides(t *testing.T) {
	f := setup(t)
	f.eng.Registry().Register(native.All()...)
	f.mode = domain.AgentAsk
	ctx := context.Background()
	g, _, err := domain.ApplyPatch(domain.Graph{}, []domain.PatchOp{
		{Op: "add_node", ID: "start", Type: "trigger.manual", Name: "Começar"},
		{Op: "add_node", ID: "ask", Type: "core.approval", Name: "Aprovar compra", Params: map[string]any{"message": "Buy it?"}},
		{Op: "add_node", ID: "paid", Type: "core.wait", Name: "Esperar o pagamento", Params: map[string]any{"mode": "webhook"}},
		{Op: "add_node", ID: "mail", Type: "email.send", Name: "Avisar", Params: map[string]any{"to": "team@example.com", "subject": "Oi"}},
		{Op: "connect", Source: "start", Target: "ask"},
		{Op: "connect", Source: "ask", SourcePort: "approved", Target: "paid"},
		{Op: "connect", Source: "paid", Target: "mail"},
	})
	if err != nil {
		t.Fatal(err)
	}
	wf, err := f.st.Workflow(ctx, f.ws.ID, f.wf.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.SaveWorkflowGraph(ctx, wf.ID, wf.Revision, g); err != nil {
		t.Fatal(err)
	}
	model := &scripted{turns: []llm.Message{calls(
		call("a", "run_workflow", map[string]any{"answers": map[string]any{"ask": "rejected", "Esperar o pagamento": map[string]any{"paid": true}}}),
		call("b", "run_workflow", map[string]any{}),
	)}}
	a := agent.New(f.st, f.eng, model, f.bus, f.log)
	events, unsub := f.bus.Subscribe(eventbus.WorkflowTopic(f.wf.ID))
	defer unsub()
	asked := make(chan map[string]any, 8)
	go func() {
		for ev := range events {
			if m, ok := ev.Data.(map[string]any); ok && ev.Type == "agent.interaction" {
				asked <- m
				_ = a.Resolve(f.ws.ID, m["id"].(string), agent.Answer{Approved: m["answers"] != nil, UserID: f.u.ID, Admin: true})
			}
		}
	}()
	told := converseWith(t, f, a, model, "Teste o fluxo")
	if !strings.Contains(told["a"], `"status":"success"`) || !strings.Contains(told["b"], "did not allow") {
		t.Errorf("the tests: %v", told)
	}
	want := `[{"answer":"rejected","step":"Aprovar compra"},{"answer":"call","step":"Esperar o pagamento"}]`
	if m := <-asked; string(mustJSON(m["answers"])) != want || string(mustJSON(m["acts"])) != `[{"step":"Avisar","type":"email.send","risk":"write"}]` {
		t.Errorf("asked about %s with %s, want %s", mustJSON(m["acts"]), mustJSON(m["answers"]), want)
	}
	if m := <-asked; m["answers"] != nil {
		t.Errorf("a test that decides nothing says %v", m["answers"])
	}
	list, err := f.st.ListAudit(ctx, domain.AuditQuery{WorkspaceID: f.ws.ID, ActionPrefix: "execution."})
	if err != nil || len(list) != 1 || list[0].ExecutionID == "" || string(mustJSON(list[0].Details["answers"])) != want {
		t.Errorf("the record: %+v %v", list, err)
	}
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// The test of a webhook shows the answer its caller gets.
func TestATestRunShowsWhatTheCallerGets(t *testing.T) {
	f := setup(t)
	ops := []domain.PatchOp{
		{Op: "add_node", ID: "hook", Type: "trigger.webhook", Name: "Consulta", Params: map[string]any{"path": "cep"}},
		{Op: "add_node", ID: "ok", Type: "core.if", Name: "Existe?", Params: map[string]any{"condition": "{{ $json.body.cep.length === 8 }}"}},
		{Op: "add_node", ID: "yes", Type: "core.respond", Name: "Devolver", Params: map[string]any{"json": `{"rua": "{{ $json.body.cep }}"}`}},
		{Op: "add_node", ID: "no", Type: "core.respond", Name: "Avisar", Params: map[string]any{"json": `{"erro": "não existe"}`, "status": 404}},
		{Op: "connect", Source: "hook", Target: "ok"},
		{Op: "connect", Source: "ok", SourcePort: "true", Target: "yes"},
		{Op: "connect", Source: "ok", SourcePort: "false", Target: "no"},
	}
	got := tested(t, f, ops,
		map[string]any{"triggerData": map[string]any{"body": map[string]any{"cep": "01001000"}}},
		map[string]any{"triggerData": map[string]any{"body": map[string]any{"cep": "1"}}})
	if a := at(got[0], "answer"); at(a, "status") != 200.0 || at(a, "body", "rua") != "01001000" {
		t.Errorf("found: %v", got[0])
	}
	if a := at(got[1], "answer"); at(a, "status") != 404.0 || at(a, "body", "erro") != "não existe" {
		t.Errorf("not found: %v", got[1])
	}
	// The answer step is on one path only: the other caller gets something else.
	got = tested(t, setup(t), append(ops[:len(ops)-1:len(ops)-1], domain.PatchOp{Op: "add_node", ID: "end", Type: "core.noop", Name: "Fim"},
		domain.PatchOp{Op: "connect", Source: "ok", SourcePort: "false", Target: "end"}),
		map[string]any{"triggerData": map[string]any{"body": map[string]any{"cep": "1"}}})
	if note, _ := at(got[0], "answer", "note").(string); !strings.Contains(note, `no "Answer the request" step was reached`) {
		t.Errorf("no answer on that path: %v", got[0])
	}
}

// Every field of what a step gave is there, however long the texts are.
func TestATestRunShowsEveryField(t *testing.T) {
	f := setup(t)
	got := tested(t, f, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Início"},
		{Op: "add_node", ID: "news", Type: "core.code", Name: "Notícias", Params: map[string]any{
			"code": `console.log("read 30"); return Array.from({length: 30}, (_, i) => ({json: {description: "x".repeat(5000), link: "https://example.com/" + i, tags: ["a","b","c","d","e","f","g"], title: "News " + i}}))`}},
		{Op: "add_node", ID: "none", Type: "core.filter", Name: "Nenhuma", Params: map[string]any{"condition": "{{ false }}"}},
		{Op: "add_node", ID: "end", Type: "core.noop", Name: "Fim"},
		{Op: "connect", Source: "t", Target: "news"},
		{Op: "connect", Source: "news", Target: "none"},
		{Op: "connect", Source: "none", Target: "end"},
	}, map[string]any{})[0]
	step := at(got, "nodes", 1)
	first := at(step, "sample", 0)
	if at(first, "title") != "News 0" || at(first, "link") != "https://example.com/0" || !strings.HasSuffix(at(first, "description").(string), "… (5000 characters)") {
		t.Errorf("the sample: %v", first)
	}
	if tags, _ := at(first, "tags").([]any); len(tags) != 6 || tags[5] != "… and 2 more" {
		t.Errorf("a list: %v", at(first, "tags"))
	}
	if at(step, "items", "main") != 30.0 || at(step, "log", 0) != "read 30" || at(got, "notRun", 0) != "Fim" {
		t.Errorf("the step: %v, not run: %v", step, at(got, "notRun"))
	}
}

func TestAPastRunByTheIDOfAStep(t *testing.T) {
	f := setup(t)
	first := tested(t, f, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Início"},
		{Op: "add_node", ID: "ask", Type: "core.approval", Name: "Perguntar", Params: map[string]any{"message": "ok?"}},
		{Op: "add_node", ID: "end", Type: "core.noop", Name: "Fim"},
		{Op: "connect", Source: "t", Target: "ask"},
		{Op: "connect", Source: "ask", SourcePort: "approved", Target: "end"},
	}, map[string]any{})[0]
	id := at(first, "executionId")
	model := &scripted{turns: []llm.Message{{Role: "assistant", Parts: []llm.Part{
		call("whole", "get_execution", map[string]any{"executionId": id}),
		call("byID", "get_execution", map[string]any{"executionId": id, "node": "t"}),
		call("late", "get_execution", map[string]any{"executionId": id, "node": "end"}),
		call("none", "get_execution", map[string]any{"executionId": id, "node": "Fins"}),
	}}}}
	told := converse(t, f, model, "What happened?")
	for id, want := range map[string]string{"whole": `"status":"waiting"}`, "byID": `"node":"Início"`, "late": `step "Fim" did not run`, "none": `step "Fins" (the steps are:`} {
		if !strings.Contains(told[id], want) {
			t.Errorf("%s: %s, want %s", id, told[id], want)
		}
	}
	if !strings.Contains(told["whole"], `"waitsFor":"a person to approve or reject"`) {
		t.Errorf("where it waits: %s", told["whole"])
	}
}
