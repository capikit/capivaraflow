package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/netguard"
)

// played is one tool a played model calls.
type played struct {
	tool string
	args map[string]any
}

// playModel gives the workspace a provider of this name whose model makes
// these calls, one per request, and has nothing more to say.
func (f *ctlFixture) playModel(t *testing.T, name string, calls ...played) {
	t.Helper()
	t.Cleanup(netguard.Swap(netguard.Config{Allow: []string{"127.0.0.0/8"}}))
	var asked atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "chat") {
			fmt.Fprint(w, `{"data":[{"id":"player"}]}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		delta, why := map[string]any{"content": "It is ready."}, "stop"
		if strings.Contains(string(body), "You name automations") { // asked beside the conversation
			delta["content"] = "Keep a contact"
		} else if n := int(asked.Add(1)); n <= len(calls) {
			args, _ := json.Marshal(calls[n-1].args)
			delta, why = map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": fmt.Sprintf("call-%d", n), "type": "function",
				"function": map[string]any{"name": calls[n-1].tool, "arguments": string(args)}}}}, "tool_calls"
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, choice := range []map[string]any{{"delta": delta}, {"delta": map[string]any{}, "finish_reason": why}} {
			b, _ := json.Marshal(map[string]any{"choices": []any{choice}})
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(model.Close)
	if code := f.post(t, "/providers", map[string]any{"kind": "openai_compat", "name": name, "baseUrl": model.URL + "/v1", "defaultModel": "player"}); code >= 300 {
		t.Fatalf("the provider: %d", code)
	}
}

func set(id, name string, fields ...string) map[string]any {
	var list []map[string]any
	for i := 0; i < len(fields); i += 2 {
		list = append(list, map[string]any{"name": fields[i], "value": fields[i+1]})
	}
	return map[string]any{"op": "add_node", "id": id, "type": "core.set", "name": name, "params": map[string]any{"fields": list, "keepOnlySet": true}}
}

func link(from, port, to string) map[string]any {
	return map[string]any{"op": "connect", "source": from, "sourcePort": port, "target": to}
}

// purchases is what a good assistant builds when large purchases need an
// approval.
func purchases() played {
	said := []string{"item", "{{ $('Order').item.json.body.item }}", "value", "{{ $('Order').item.json.body.value }}", "status"}
	return played{"apply_patch", map[string]any{"summary": "Purchases", "operations": []map[string]any{
		{"op": "add_node", "id": "hook", "type": "trigger.webhook", "name": "Order", "params": map[string]any{"path": "purchases", "method": "POST"}},
		{"op": "add_node", "id": "big", "type": "core.if", "name": "Over the limit?", "params": map[string]any{"condition": "{{ $json.body.value > 1000 }}"}},
		{"op": "add_node", "id": "ask", "type": "core.approval", "name": "Ask the boss", "params": map[string]any{"message": "Buy it?"}},
		set("yes", "Approved", append(said, "approved")...), set("no", "Refused", append(said, "refused")...), set("alone", "On its own", append(said, "automatic")...),
		{"op": "add_node", "id": "keep", "type": "table.insert", "name": "Keep the order", "params": map[string]any{"table": "purchases"}},
		{"op": "add_node", "id": "tell", "type": "core.respond", "name": "Answer", "params": map[string]any{"status": 201, "json": "{{ { situation: $json.status, total: $json.value } }}"}},
		link("hook", "main", "big"), link("big", "true", "ask"), link("big", "false", "alone"),
		link("ask", "approved", "yes"), link("ask", "rejected", "no"), link("yes", "main", "keep"), link("no", "main", "keep"), link("alone", "main", "keep"),
		link("keep", "main", "tell"),
	}}}
}

// What the assistant built is used as people would use it: its webhook is
// called, the approval is answered, the form is filled in, its tables and
// pages are read. Everything a scenario made goes away afterwards.
func TestAssistantCheckUsesWhatWasBuilt(t *testing.T) {
	f := ctlServer(t)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	f.api.Engine.Start(ctx)
	page := func(name, access string, blocks ...map[string]any) played {
		return played{"save_app", map[string]any{"publicBecause": "customers ask on the internet",
			"app": map[string]any{"name": name, "access": access, "pages": []any{map[string]any{"title": "Home", "path": "", "blocks": blocks}}}}}
	}
	form := map[string]any{"type": "form", "props": map[string]any{"table": "asked", "fields": []any{
		map[string]any{"label": "Your name", "column": "who", "type": "text", "required": true},
		map[string]any{"label": "Service", "column": "service", "type": "select", "required": true, "options": []any{"Painting", "Eletrical work"}},
	}}}
	// The assistant tries what it built, as it should: that run is its own.
	tried := played{"run_workflow", map[string]any{"triggerData": map[string]any{"body": map[string]any{"item": "Trial", "value": 5}}}}
	f.playModel(t, "Player", played{"app_guide", nil}, purchases(), tried, page("Purchases", "internal", map[string]any{"type": "table", "props": map[string]any{"table": "purchases"}}), page("Ask us", "public", form))

	file := filepath.Join(t.TempDir(), "purchases.yaml")
	write := func(s string) {
		if err := os.WriteFile(file, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`scenario: Purchases
ask: Purchases over 1000 need an approval. The customers ask on the internet.
given:
  limits: |
    day,who
    today-0..3,Ana
expect:
  steps: [trigger.webhook, "core.approval|core.wait", app.form, app.table]
  min_steps: 5
  max_steps: 20
  mentions: [painting, 1000]
  public: true
  requests:
    - send: {item: Pen, value: 10}
      status: 201
      says: [AUTOMÁTIC, 10]
    - send: {item: Desk, value: 3000}
      approve: true
      says: [approved]
    - send: {item: Boat, value: 90000}
      approve: false
  forms:
    - fill: {name: Ana, "job|service": painting}
    - fill: {service: Painting}
      refused: true
  rows:
    - [Pen, 10, automatic]
    - ["desk", "3,000.00", approved]
    - [Boat, 90000, refused]
    - [Trial, 5]
    - [Ana, Painting]
  min_rows: 5
  unique: item
  filled: true
`)
	out := ctlOK(t, "workflow", "assistant", "check", file, "-o", "json")
	var got []struct {
		Passed   bool
		Problems []string
		Steps    int
		Said     string
	}
	if err := json.Unmarshal([]byte(out[strings.Index(out, "["):strings.LastIndex(out, "]")+1]), &got); err != nil || len(got) != 1 {
		t.Fatalf("%v\n%s", err, out)
	}
	if !got[0].Passed || got[0].Steps != 8 || !strings.Contains(got[0].Said, "It is ready.") {
		t.Errorf("%+v", got[0])
	}
	f.nothingLeft(t)
}

// A form with a page of its own, one of an app that calls a workflow, and a
// webhook that takes GET and asks for a secret are used too.
func TestAssistantCheckFillsForms(t *testing.T) {
	f := ctlServer(t)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	f.api.Engine.Start(ctx)
	patch := func(ops ...map[string]any) played {
		return played{"apply_patch", map[string]any{"summary": "Contacts", "operations": ops}}
	}
	keep := map[string]any{"op": "add_node", "id": "keep", "type": "table.insert", "name": "Keep it", "params": map[string]any{"table": "contacts"}}
	f.playModel(t, "Page", patch(
		map[string]any{"op": "add_node", "id": "form", "type": "trigger.form", "name": "Contact", "params": map[string]any{"path": "contact", "fields": []any{
			map[string]any{"label": "Name", "required": true}, map[string]any{"label": "E-mail", "type": "email", "required": true}, map[string]any{"label": "Budget", "type": "number"}}}},
		keep, link("form", "main", "keep")))
	f.playModel(t, "App", played{"set_workflow_info", map[string]any{"name": "Keep a contact"}}, patch(
		map[string]any{"op": "add_node", "id": "form", "type": "trigger.called", "name": "Sent", "params": map[string]any{}},
		keep, link("form", "main", "keep")),
		played{"app_guide", nil}, played{"save_app", map[string]any{"app": map[string]any{"name": "Contact", "pages": []any{map[string]any{"title": "Home", "path": "", "blocks": []any{
			map[string]any{"type": "form", "props": map[string]any{"workflow": "Keep a contact", "fields": []any{
				map[string]any{"label": "Name", "column": "name", "type": "text", "required": true}, map[string]any{"label": "E-mail", "column": "email", "type": "email", "required": true},
				map[string]any{"label": "Budget", "column": "budget", "type": "number"}}}}}}}}}})
	f.playModel(t, "Call", patch(
		map[string]any{"op": "add_node", "id": "hook", "type": "trigger.webhook", "name": "Asked", "params": map[string]any{"path": "sum", "method": "GET", "secret": "made-up"}},
		map[string]any{"op": "add_node", "id": "tell", "type": "core.respond", "name": "Answer", "params": map[string]any{"json": "{{ { total: Number($json.query.a) + 1 } }}"}},
		link("hook", "main", "tell")))
	forms := `scenario: Contacts
ask: Keep who gets in touch
expect:
  forms:
    - fill: {name: Ana, mail: ana@example.com, budget: "1.234,50"}
    - fill: {name: Bruno}
      refused: true
  rows:
    - [Ana, ana@example.com, 1234.5]
`
	for provider, text := range map[string]string{"Page": forms, "App": forms, "Call": "scenario: Sum\nask: Add one\nexpect: {requests: [{send: {a: 41}, says: [42]}]}\n"} {
		file := filepath.Join(t.TempDir(), "s.yaml")
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := ctlCLI(t, "", "workflow", "assistant", "check", file, "--provider", provider); err != nil {
			t.Errorf("%s: %v\n%s", provider, err, out)
		}
	}
	f.nothingLeft(t)
}

// Asked for a connection, the check closes the form as somebody without it
// at hand does, and goes on to what was built; any other question ends it.
func TestAssistantCheckHasNoConnections(t *testing.T) {
	f := ctlServer(t)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	f.api.Engine.Start(ctx)
	ask := played{"request_credential", map[string]any{"type": "smtp", "reason": "to send the message"}}
	f.playModel(t, "Mail", ask, played{"apply_patch", map[string]any{"summary": "Tell the team", "operations": []map[string]any{
		{"op": "add_node", "id": "start", "type": "trigger.manual", "name": "Start"},
		{"op": "add_node", "id": "mail", "type": "email.send", "name": "Tell the team", "params": map[string]any{"to": "team@example.com", "subject": "Hi", "text": "Hello"}},
		link("start", "main", "mail")}}})
	f.playModel(t, "Doubt", played{"ask_user", map[string]any{"questions": []any{map[string]any{"id": "when", "question": "When?", "type": "text"}}}})
	file := filepath.Join(t.TempDir(), "mail.yaml")
	if err := os.WriteFile(file, []byte("scenario: Mail\nask: Tell team@example.com\nexpect: {steps: [email.send], min_steps: 2}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := ctlCLI(t, "", "workflow", "assistant", "check", file, "--provider", "Mail"); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	if out, err := ctlCLI(t, "", "workflow", "assistant", "check", file, "--provider", "Doubt"); err == nil || !strings.Contains(out, "stopped to ask") {
		t.Errorf("a question: %v\n%s", err, out)
	}
	f.nothingLeft(t)
}

// nothingLeft fails when a scenario left something behind.
func (f *ctlFixture) nothingLeft(t *testing.T) {
	t.Helper()
	for _, what := range []string{"/workflows", "/apps", "/tables", "/projects"} {
		var list []struct{ Name string }
		f.get(t, what, &list)
		for _, x := range list {
			if what != "/projects" || strings.HasPrefix(x.Name, "scenario:") {
				t.Errorf("%s: %q was left behind", what, x.Name)
			}
		}
	}
}

// What is wrong with the work is told one by one, and --keep leaves it there
// to look at.
func TestAssistantCheckTellsWhatIsWrong(t *testing.T) {
	f := ctlServer(t)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	f.api.Engine.Start(ctx)
	file := filepath.Join(t.TempDir(), "purchases.yaml")
	// A value kept twice, and pages with nothing on them or that fail.
	f.playModel(t, "Careless", purchases(), played{"app_guide", nil}, played{"save_app", map[string]any{"app": map[string]any{"name": "Board",
		"pages": []any{map[string]any{"title": "Home", "path": "", "blocks": []any{
			map[string]any{"type": "table", "props": map[string]any{"title": "Boats", "table": "purchases", "where": []any{map[string]any{"column": "item", "op": "eq", "value": "Boat"}}}},
			map[string]any{"type": "stat", "props": map[string]any{"title": "Total", "table": "nowhere", "op": "count"}}}}}}}})
	if err := os.WriteFile(file, []byte("scenario: Twice\nask: Keep the purchases\nexpect: {requests: [{send: {item: Pen, value: 1}}, {send: {item: Pen, value: 2}}], unique: item, filled: true}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ := ctlCLI(t, "", "workflow", "assistant", "check", file, "--provider", "Careless")
	has(t, out, `item "Pen" is more than once in the table purchases`, `the table "Boats" of the app "Board" shows nothing`, `the stat "Total" of the app "Board" fails`)
	f.nothingLeft(t)

	f.playModel(t, "Player", purchases())
	if err := os.WriteFile(file, []byte(`scenario: Purchases
ask: Purchases over 1000 need an approval.
expect:
  steps: [app.chart]
  min_steps: 30
  max_steps: 2
  mentions: [Invoice]
  public: true
  check_run: true
  plans: [7777]
  requests:
    - send: {item: Pen, value: 10}
      status: 200
      says: [refused]
    - send: {item: Desk, value: 3000}
  forms:
    - fill: {name: Ana}
  rows:
    - [Pen, 11]
    - [Boat]
  min_rows: 9
  unique: link|url
  filled: true
`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := ctlCLI(t, "", "workflow", "assistant", "check", file, "--provider", "Player", "--keep")
	if err == nil || !strings.Contains(err.Error(), "0 of 1 scenarios passed") {
		t.Errorf("the command ended with %v", err)
	}
	has(t, out, "- no app.chart", "8 steps, at least 30 expected", "8 steps, at most 2 expected", `nothing in its steps or apps mentions "Invoice"`,
		"nothing of it opens without signing in", "the check run has no 7777",
		`was answered with 201, not 200`, `does not say "refused"`, `waits for an approval at "Ask the boss", and the scenario gives none`,
		"there is no form to fill in", "no row with [Pen, 11] in the tables it made; the nearest is", "no row with [Boat]", "1 rows in the tables it made, at least 9",
		"no table it made has a column link or url", "it has no app that shows data", `left in the project "scenario: Purchases`)
	var kept []domain.Workflow
	f.get(t, "/workflows", &kept)
	if len(kept) != 1 {
		t.Errorf("--keep left %d workflows", len(kept))
	}

	// A table of the workspace is never used in place of the scenario's own.
	if err := os.WriteFile(file, []byte("scenario: Again\nask: x\ngiven: {purchases: \"a\\n1\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ = ctlCLI(t, "", "workflow", "assistant", "check", file)
	has(t, out, `the workspace already has a table "purchases"`)
}
