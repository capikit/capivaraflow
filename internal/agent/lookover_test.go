package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/nodes/native"
	"capivaraflow/internal/userdata"
)

func say(text string) llm.Message {
	return llm.Message{Role: "assistant", Parts: []llm.Part{{Type: "text", Text: text}}}
}

func calls(cs ...llm.Part) llm.Message { return llm.Message{Role: "assistant", Parts: cs} }

func patch(id string, ops ...any) llm.Part {
	return call(id, "apply_patch", map[string]any{"summary": "s", "operations": ops})
}

// kept returns the messages the conversation keeps: what the person sees, and
// what is kept for the model alone.
func kept(t *testing.T, f *fixture) (seen, hidden []string) {
	t.Helper()
	msgs, err := f.st.Messages(context.Background(), f.conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		var parts []llm.Part
		if err := json.Unmarshal(m.Parts, &parts); err != nil {
			t.Fatal(err)
		}
		for _, p := range parts {
			switch {
			case p.Type != "text":
			case p.Hidden:
				hidden = append(hidden, p.Text)
			default:
				seen = append(seen, m.Role+": "+p.Text)
			}
		}
	}
	return seen, hidden
}

var weekly = []any{
	map[string]any{"op": "add_node", "id": "start", "type": "trigger.schedule", "name": "Toda segunda", "params": map[string]any{"minutes": 60}},
	map[string]any{"op": "add_node", "id": "set", "type": "core.set", "name": "Montar o aviso", "params": map[string]any{"fields": []any{map[string]any{"name": "a", "value": "1"}}}},
	map[string]any{"op": "connect", "source": "start", "target": "set"},
}

// A model that says it is done gets the facts next to what was asked: when
// the schedule really fires, what no test ran. What it mends counts, and the
// person sees none of the asking.
func TestATurnLooksOverItsWork(t *testing.T) {
	f := setup(t)
	model := &scripted{turns: []llm.Message{
		calls(patch("p1", weekly...)),
		say("Pronto! Roda toda segunda às 8h e foi testado com sucesso."),
		calls(patch("p2", map[string]any{"op": "update_node", "id": "start", "params": map[string]any{"cron": "0 8 * * 1", "timezone": "America/Sao_Paulo"}}),
			call("r1", "run_workflow", map[string]any{})),
		say("Agora sim: roda às segundas, às 8h. Testei."),
	}}
	converse(t, f, model, "Toda segunda às 8h monte o aviso")
	if len(model.seen) != 4 {
		t.Fatalf("asked %d times", len(model.seen))
	}
	look := lastText(model.seen[2])
	for _, want := range []string{"“Toda segunda às 8h monte o aviso”", "it starts every 60 minutes", "nothing was tested in this turn", "it is a draft", `"Montar o aviso" (core.set)`} {
		if !strings.Contains(look, want) {
			t.Errorf("the look does not say %q:\n%s", want, look)
		}
	}
	seen, hidden := kept(t, f)
	if len(seen) != 3 || !strings.HasPrefix(seen[2], "assistant: Agora sim") {
		t.Errorf("the person sees %q", seen)
	}
	if len(hidden) != 2 || hidden[1] != look { // the context note and the look, which led to something
		t.Errorf("hidden: %q", hidden)
	}
}

// When all is well the model says OK and nothing of it is kept nor shown.
func TestALookThatFindsNothingLeavesNoTrace(t *testing.T) {
	f := setup(t)
	model := &scripted{turns: []llm.Message{
		calls(patch("p", append([]any{map[string]any{"op": "add_node", "id": "start", "type": "trigger.schedule", "name": "Toda segunda",
			"params": map[string]any{"cron": "0 8 * * 1", "timezone": "America/Sao_Paulo"}}}, weekly[1:]...)...), call("r", "run_workflow", map[string]any{})),
		say("Pronto: roda às segundas."),
		say("OK."),
	}}
	events, unsub := f.bus.Subscribe(eventbus.WorkflowTopic(f.wf.ID))
	defer unsub()
	converse(t, f, model, "Toda segunda às 8h monte o aviso")
	if len(model.seen) != 3 {
		t.Fatalf("asked %d times", len(model.seen))
	}
	look := lastText(model.seen[2])
	if !strings.Contains(look, "it starts on Monday ") || !strings.Contains(look, " at 08:00, then on Monday ") || !strings.Contains(look, "(America/Sao_Paulo)") ||
		!strings.Contains(look, "ran every other step as it is now") || strings.Contains(look, "Not right yet") {
		t.Errorf("the look says:\n%s", look)
	}
	seen, hidden := kept(t, f)
	if len(seen) != 2 || !strings.HasPrefix(seen[1], "assistant: Pronto") || len(hidden) != 1 {
		t.Errorf("kept %q, hidden %q", seen, hidden)
	}
	for {
		select {
		case ev := <-events:
			if b, _ := json.Marshal(ev); ev.Type == "agent.delta" && strings.Contains(string(b), "OK") {
				t.Errorf("the person was shown %s", b)
			}
			continue
		default:
		}
		break
	}
}

// What is known to be wrong is said once: a model that cannot mend it says so
// to the person, and the turn ends.
func TestALookIsNotRepeatedInVain(t *testing.T) {
	f := setup(t)
	model := &scripted{turns: []llm.Message{
		calls(patch("p", weekly...)),
		say("Pronto."),
		say("Montei, mas não testei: preciso saber quem recebe o aviso."),
	}}
	converse(t, f, model, "Toda segunda às 8h monte o aviso")
	seen, _ := kept(t, f)
	if len(model.seen) != 3 || len(seen) != 3 || !strings.Contains(seen[2], "não testei") {
		t.Errorf("asked %d times, the person sees %q", len(model.seen), seen)
	}
}

// Talking changes nothing, so there is nothing to look over.
func TestAnAnswerIsNotLookedOver(t *testing.T) {
	f := setup(t)
	model := &scripted{turns: []llm.Message{calls(call("g", "get_workflow", map[string]any{})), say("É um fluxo vazio.")}}
	converse(t, f, model, "O que este fluxo faz?")
	if len(model.seen) != 2 {
		t.Errorf("asked %d times", len(model.seen))
	}
}

// A step without the connection the person did not give stays, is not
// counted as untested, and the person is told; one never asked for is.
func TestALookKnowsAboutConnections(t *testing.T) {
	mail := []any{
		map[string]any{"op": "add_node", "id": "start", "type": "trigger.manual", "name": "Começar"},
		map[string]any{"op": "add_node", "id": "mail", "type": "email.send", "name": "Avisar a equipe", "params": map[string]any{"to": "team@example.com", "subject": "Oi"}},
		map[string]any{"op": "connect", "source": "start", "target": "mail"},
	}
	for name, closed := range map[string]bool{"never asked": false, "form closed": true} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			f.eng.Registry().Register(native.All()...)
			f.eng.Registry().RegisterCredential(native.Credentials()...)
			turns := []llm.Message{calls(patch("p", mail...))}
			if closed {
				turns = append(turns, calls(call("c", "request_credential", map[string]any{"type": "smtp", "reason": "mandar"})))
			}
			model := &scripted{turns: append(turns, say("Pronto."), say("OK"))}
			a := agent.New(f.st, f.eng, model, f.bus, f.log)
			events, unsub := f.bus.Subscribe(eventbus.WorkflowTopic(f.wf.ID))
			defer unsub()
			go func() {
				for ev := range events {
					if m, ok := ev.Data.(map[string]any); ok && ev.Type == "agent.interaction" {
						_ = a.Resolve(f.ws.ID, m["id"].(string), agent.Answer{UserID: f.u.ID, Admin: true})
					}
				}
			}()
			told := converseWith(t, f, a, model, "Avise a equipe (team@example.com)")
			look := lastText(model.seen[len(model.seen)-1])
			if closed {
				if !strings.Contains(told["c"], "keep the step in the workflow without a connection") || !strings.Contains(look, "the person did not give one when asked") ||
					strings.Contains(look, "Not right yet") {
					t.Errorf("told %s\nlook: %s", told["c"], look)
				}
				return
			}
			if !strings.Contains(look, `"Avisar a equipe" needs a connection (smtp) and there is none here`) || strings.Contains(look, "no test of this turn") {
				t.Errorf("look: %s", look)
			}
		})
	}
}

// A read that found nothing ran without an error, and still may never find
// anything: a month that ends before it begins. The turn is told.
func TestALookSeesReadsThatFindNothing(t *testing.T) {
	f := setup(t)
	f.eng.Registry().Register(native.All()...)
	ctx := context.Background()
	if _, err := f.data.CreateTable(ctx, f.ws.ID, "sales", []userdata.Column{{Name: "day", Type: userdata.Date}, {Name: "value", Type: userdata.Number}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.data.Insert(ctx, f.ws.ID, "sales", []map[string]any{{"day": "2026-11-10", "value": 10}, {"day": "2026-11-20", "value": 5}}); err != nil {
		t.Fatal(err)
	}
	period := func(id, op, from, to string) llm.Part {
		read := map[string]any{"op": op, "id": "read", "params": map[string]any{"table": "sales", "operation": "sum", "column": "value", "filters": []any{
			map[string]any{"column": "day", "op": "gte", "value": from}, map[string]any{"column": "day", "op": "lt", "value": to}}}}
		if op == "update_node" {
			return patch(id, read)
		}
		read["type"], read["name"] = "table.query", "Sum the month"
		return patch(id, map[string]any{"op": "add_node", "id": "start", "type": "trigger.manual", "name": "Start"}, read, map[string]any{"op": "connect", "source": "start", "target": "read"})
	}
	run := func(id string) llm.Part { return call(id, "run_workflow", map[string]any{}) }
	look := func(p llm.Part) string {
		t.Helper()
		model := &scripted{turns: []llm.Message{calls(p), calls(run("r")), say("Done."), say("OK")}}
		a := agent.New(f.st, f.eng, model, f.bus, f.log)
		a.SetUserData(f.data)
		converseWith(t, f, a, model, "How much was sold last month?")
		return lastText(model.seen[len(model.seen)-1])
	}
	if got := look(period("p1", "add_node", "2026-12-01", "2026-11-30")); !strings.Contains(got, `Not right yet:
- "Sum the month" can find nothing as it is set: 0 of 2 rows: day ≥ 2026-12-01 and day < 2026-11-30: no row can be all of that. Correct its conditions, for any day it may run`) {
		t.Errorf("a period that ends before it begins:\n%s", got)
	}
	if got := look(period("p2", "update_node", "2026-12-01", "2027-01-01")); !strings.Contains(got, `"Sum the month" found no row when it last ran by itself: 0 of 2 rows: day ≥ 2026-12-01 and day < 2027-01-01`) || strings.Contains(got, "Not right yet") {
		t.Errorf("a period with nothing in it:\n%s", got)
	}
	if got := look(period("p3", "update_node", "2026-11-01", "2026-12-01")); strings.Contains(got, "rows") {
		t.Errorf("a period with rows:\n%s", got)
	}
}

// What a test puts in a table that it made itself is the turn's to take out:
// the look says so, and the person finds no made-up order among theirs.
func TestALookSeesTheRowsOfItsTests(t *testing.T) {
	f := setup(t)
	f.eng.Registry().Register(native.All()...)
	ctx := context.Background()
	if _, err := f.data.CreateTable(ctx, f.ws.ID, "clients", []userdata.Column{{Name: "name", Type: userdata.Text}}); err != nil {
		t.Fatal(err)
	}
	add := func(id, table string) map[string]any {
		return map[string]any{"op": "add_node", "id": id, "type": "table.insert", "name": "Keep in " + table,
			"params": map[string]any{"table": table, "values": []any{map[string]any{"name": "name", "value": "Test"}}}}
	}
	model := &scripted{turns: []llm.Message{
		calls(patch("p", map[string]any{"op": "add_node", "id": "start", "type": "trigger.manual", "name": "Start"}, add("a", "orders"), add("b", "clients"),
			map[string]any{"op": "connect", "source": "start", "target": "a"}, map[string]any{"op": "connect", "source": "a", "target": "b"})),
		calls(call("r", "run_workflow", map[string]any{})),
		say("Done: it keeps each order."),
		calls(call("e", "edit_table", map[string]any{"table": "orders", "empty": true})),
		say("Done: it keeps each order. I took out what my test had left."),
	}}
	a := agent.New(f.st, f.eng, model, f.bus, f.log)
	a.SetUserData(f.data)
	converseWith(t, f, a, model, "Keep each order in a table")
	if len(model.seen) != 5 {
		t.Fatalf("asked %d times", len(model.seen))
	}
	if look := lastText(model.seen[3]); !strings.Contains(look, "the table orders, made in this turn, holds rows that your tests put there (1)") || strings.Contains(look, "the table clients") {
		t.Errorf("the look:\n%s", look)
	}
	for table, want := range map[string]int64{"orders": 0, "clients": 1} {
		if tb, err := f.data.GetTable(ctx, f.ws.ID, table); err != nil || tb.Rows != want {
			t.Errorf("%s: %d rows, want %d (%v)", table, tb.Rows, want, err)
		}
	}
}

// An address kept for examples is nobody's: a message to it goes nowhere, and
// nobody hears of it. The person's own words, and what was there, stay.
func TestAddressesMadeUpAreNamed(t *testing.T) {
	const nobodys = "exemplo.com"
	f := setup(t)
	f.eng.Registry().Register(native.All()...)
	mail := func(id, to string) map[string]any {
		return map[string]any{"op": "add_node", "id": id, "type": "email.send", "name": "Tell " + id, "params": map[string]any{"to": to, "subject": "Hi"}}
	}
	model := &scripted{turns: []llm.Message{
		calls(call("about", "get_node_type", map[string]any{"types": []any{"email.send", "http.request"}})),
		calls(patch("p1", map[string]any{"op": "add_node", "id": "start", "type": "trigger.webhook", "name": "Asked", "params": map[string]any{"path": "ask"}},
			mail("boss", "boss@"+nobodys), mail("team", "team@example.com"), mail("them", "{{ $json.body.email }}"),
			map[string]any{"op": "add_node", "id": "get", "type": "http.request", "name": "Get the price", "params": map[string]any{"url": "https://api.your-company.com/v1/price"}},
			map[string]any{"op": "add_node", "id": "code", "type": "core.code", "name": "Compare", "params": map[string]any{"code": "return items.filter(i => i.json.to !== 'nobody@example.org')"}})),
	}}
	told := converse(t, f, model, "Tell team@example.com, the boss and whoever asked")
	if !strings.Contains(told["about"], "own address is a@example.test") {
		t.Errorf("about e-mail: %s", told["about"])
	}
	for _, want := range []string{`\"Tell boss\" has the address boss@` + nobodys + `, which is an example and nobody's: use the person's own (a@example.test) and tell them so at the end`,
		`\"Get the price\" has the address https://api.your-company.com, which is an example and nobody's: put the real one, or ask the person for it (ask_user)`} {
		if !strings.Contains(told["p1"], want) {
			t.Errorf("not said: %s\n%s", want, told["p1"])
		}
	}
	for _, theirs := range []string{"address team@example.com", "address nobody@example.org"} {
		if strings.Contains(told["p1"], theirs) {
			t.Errorf("said of %q: %s", theirs, told["p1"])
		}
	}
	// In another turn it is how the workflow was found.
	model = &scripted{turns: []llm.Message{calls(patch("p2", map[string]any{"op": "update_node", "id": "boss", "name": "Tell the boss"}))}}
	if told = converse(t, f, model, "Give it a better name"); strings.Contains(told["p2"], "exemplo.com, which is") {
		t.Errorf("what was there: %s", told["p2"])
	}
}

// The same call with the same result is refused after a while, and a model
// that does nothing else is stopped with a word to the person.
func TestGoingRoundInCirclesEnds(t *testing.T) {
	f := setup(t)
	var turns []llm.Message
	for i := range 9 {
		turns = append(turns, calls(call(string(rune('a'+i)), "get_workflow", map[string]any{})))
	}
	turns[6] = say("Não consegui: falta saber qual sistema usar.") // what it writes when it is stopped
	model := &scripted{turns: turns}
	a := agent.New(f.st, f.eng, model, f.bus, f.log)
	done := make(chan error, 1)
	if _, err := a.Send(*f.u, *f.wf, f.conv, "go", agent.Options{Mode: domain.AgentAuto, OnDone: func(err error) { done <- err }}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "repeating the same calls") {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the turn did not end")
	}
	seen, _ := kept(t, f)
	if len(model.seen) != 7 || !strings.Contains(seen[len(seen)-1], "Não consegui") || !strings.Contains(lastText(model.seen[6]), "already answered") {
		t.Errorf("asked %d times, last seen %q", len(model.seen), seen[len(seen)-1])
	}
}

// After something was changed the same call is worth making again.
func TestAChangeMakesTheSameCallWorthIt(t *testing.T) {
	f := setup(t)
	look := func(id string) llm.Message { return calls(call(id, "list_workflows", map[string]any{})) }
	model := &scripted{turns: []llm.Message{look("a"), look("b"), look("c"), calls(patch("p", weekly...)), look("d"), look("e"), look("f"), look("g")}}
	told := converse(t, f, model, "go")
	for id, refused := range map[string]bool{"a": false, "c": false, "d": false, "f": false, "g": true} {
		if got := strings.HasPrefix(told[id], "Not run"); got != refused {
			t.Errorf("%s: %s", id, told[id])
		}
	}
}

// An app opens to everybody only with the person's own words, and a change
// keeps what it does not name.
func TestAppsOpenToEverybodyOnlyWhenAsked(t *testing.T) {
	f := setup(t)
	project, err := f.st.DefaultProject(context.Background(), f.ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.st.MoveWorkflow(context.Background(), f.ws.ID, f.wf.ID, project.ID, ""); err != nil {
		t.Fatal(err)
	}
	app := func(more map[string]any) map[string]any {
		out := map[string]any{"name": "Orçamentos", "access": "public"}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	home := []any{map[string]any{"title": "Início", "blocks": []any{map[string]any{"type": "text", "props": map[string]any{"text": "Olá"}}}}}
	model := &scripted{turns: []llm.Message{
		calls(call("guide", "app_guide", map[string]any{})),
		calls(call("bare", "save_app", map[string]any{"app": app(map[string]any{"pages": home})})),
		calls(call("made up", "save_app", map[string]any{"app": app(nil), "publicBecause": "the user wants customers to reach it"})),
		calls(call("theirs", "save_app", map[string]any{"app": app(nil), "publicBecause": "clientes possam abrir sem login"})),
		calls(call("again", "save_app", map[string]any{"app": app(map[string]any{"description": "d"})})),
	}}
	a := agent.New(f.st, f.eng, model, f.bus, f.log)
	a.SetUserData(userdata.New(t.TempDir()))
	told := converseWith(t, f, a, model, "Quero um painel que os clientes possam abrir sem login")
	for id, want := range map[string]string{"bare": `{"app": {"slug": "orcamentos", "access": "public"}`, "made up": "takes the user's own words", "theirs": `"opensFor":"anyone who has the address`, "again": `"access":"public"`} {
		if !strings.Contains(strings.ReplaceAll(told[id], `\"`, `"`), want) {
			t.Errorf("%s: %s", id, told[id])
		}
	}
	got, err := f.st.App(context.Background(), f.ws.ID, "orcamentos")
	if err != nil || got.Access != domain.AppPublic || got.Description != "d" || len(got.Pages) != 1 || got.Pages[0].Title != "Início" {
		t.Errorf("%+v %v", got, err)
	}
	if got.ProjectID != project.ID { // where the workflow it is for is
		t.Errorf("the app is in the project %q, its workflow in %q", got.ProjectID, project.ID)
	}
	if look := lastText(model.seen[len(model.seen)-1]); !strings.Contains(look, `the app "Orçamentos"`) || !strings.Contains(look, "anyone who has the address, without signing in") {
		t.Errorf("look: %s", look)
	}
}

// flaky is a model that thinks aloud, and fails at the requests it is told to.
type flaky struct {
	*scripted
	fails map[int]error
	asked int
}

func (m *flaky) Get(context.Context, string, string) (llm.Provider, llm.Info, error) {
	return m, llm.Info{ID: "fake", Kind: "fake", Name: "Fake"}, nil
}

func (m *flaky) Stream(ctx context.Context, req llm.Request, on func(llm.Event)) (*llm.Response, error) {
	m.asked++
	on(llm.Event{Type: "thinking_delta", Text: fmt.Sprintf("thought %d.", m.asked)})
	if err := m.fails[m.asked]; err != nil {
		return nil, err
	}
	return m.scripted.Stream(ctx, req, on)
}

// The person has the message when the look begins: they are told the work is
// being checked, not what the model thinks of it, and a provider that fails
// then ends nothing badly, unless something is known to be wrong.
func TestALookThatFails(t *testing.T) {
	good := append([]any{map[string]any{"op": "add_node", "id": "start", "type": "trigger.manual", "name": "Agora"}}, weekly[1:]...)
	broken := errors.New("the provider is down")
	for name, c := range map[string]struct {
		calls []llm.Part
		want  string
	}{
		"well":  {[]llm.Part{patch("p", good...), call("r", "run_workflow", map[string]any{})}, ""},
		"wrong": {[]llm.Part{patch("p", good...)}, "the provider is down"},
	} {
		f := setup(t)
		model := &flaky{scripted: &scripted{turns: []llm.Message{calls(c.calls...), say("Pronto.")}}, fails: map[int]error{3: broken}}
		a := agent.New(f.st, f.eng, model, f.bus, f.log)
		events, unsub := f.bus.Subscribe(eventbus.WorkflowTopic(f.wf.ID))
		converseWith(t, f, a, model.scripted, "Monte o aviso")
		if got := a.LastError(f.conv.ID); model.asked != 3 || got != c.want {
			t.Errorf("%s: asked %d times, the turn ended with %q", name, model.asked, got)
		}
		checking := false
		for done := false; !done; {
			select {
			case ev := <-events:
				b, _ := json.Marshal(ev)
				checking = checking || ev.Type == "agent.checking"
				if strings.Contains(string(b), "thought 3") {
					t.Errorf("%s: the person was shown %s", name, b)
				}
			default:
				done = true
			}
		}
		if !checking {
			t.Errorf("%s: nobody was told that the work is being checked", name)
		}
		unsub()
	}
}

// An id is 36 letters and figures. A model copies one wrong now and then, and
// the address it gives the person opens nothing.
func TestAnAddressCopiedWrongIsPutRight(t *testing.T) {
	f := setup(t)
	flow := f.wf.ID
	app, err := f.st.SaveApp(t.Context(), domain.App{WorkspaceID: f.ws.ID, Name: "News", Slug: "news", Access: domain.AppInternal, Pages: []domain.AppPage{{Title: "Today"}}})
	if err != nil {
		t.Fatal(err)
	}
	twice := func(id string) string { return id[:14] + id[9:13] + id[18:] } // the third group is the second again
	const elsewhere = "https://pages.example.org/apps/01a2bfb4-3e53-776b-81cd-8bf41452511c"
	model := &scripted{turns: []llm.Message{say("A página: **http://127.0.0.1:7731/apps/" + twice(app.ID) + "**\nO fluxo: [abrir](/workflow/" + twice(flow) + "?tab=runs)\nA sua: " + elsewhere)}}
	converse(t, f, model, "Onde estão?")
	seen, _ := kept(t, f)
	want := "assistant: A página: **http://127.0.0.1:7731/apps/" + app.ID + "**\nO fluxo: [abrir](/workflow/" + flow + "?tab=runs)\nA sua: " + elsewhere
	if len(seen) != 2 || seen[1] != want {
		t.Errorf("the person reads\n%q\nwant\n%q", seen, want)
	}
}
