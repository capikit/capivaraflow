package nodes_test

import (
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

func TestCheckOptions(t *testing.T) {
	reg := builtIn()
	for _, c := range []struct {
		typ    string
		params map[string]any
		want   string // "" for none
	}{
		{"trigger.schedule", map[string]any{"mode": "cron", "cron": "0 8 * * 1"}, ""},
		{"trigger.schedule", map[string]any{"mode": "everyMonth"}, `mode cannot be "everyMonth"; it is one of: interval, cron`},
		{"redis.run", map[string]any{"operation": "get", "side": "{{ $json.side }}"}, ""},
		{"table.query", map[string]any{"filters": []any{
			map[string]any{"column": "paid", "op": "eq", "value": "yes"}, map[string]any{"column": "total", "op": "bigger", "value": 3.0}}},
			`filters[1].op cannot be "bigger"; it is one of: eq, ne,`},
		{"table.query", map[string]any{"filters": "{{ $json.filters }}", "operation": ""}, ""},
	} {
		n, ok := reg.Get(c.typ)
		if !ok {
			t.Fatal(c.typ)
		}
		got := strings.Join(nodes.CheckOptions(n.Descriptor(), c.params), "; ")
		if c.want == "" && got != "" || !strings.HasPrefix(got, c.want) {
			t.Errorf("%s %v: %q, want %q", c.typ, c.params, got, c.want)
		}
	}
}

func step(id, name, typ string, params map[string]any) domain.Node {
	return domain.Node{ID: id, Name: name, Type: typ, Params: params}
}

func flow(steps []domain.Node, links ...string) domain.Graph {
	g := domain.Graph{Nodes: steps}
	for _, l := range links {
		from, to, _ := strings.Cut(l, ">")
		g.Edges = append(g.Edges, domain.Edge{ID: l, Source: from, SourcePort: "main", Target: to, TargetPort: "main"})
	}
	return g
}

func said(g domain.Graph) string {
	var out []string
	for _, p := range nodes.CheckFlow(g) {
		out = append(out, p.Step+" "+p.Message)
	}
	return strings.Join(out, "\n")
}

// A purchase over a limit that someone has to approve: the address to answer
// at has to reach that person, and the caller is answered before the pause.
func TestCheckFlowSeesPausesNobodyEnds(t *testing.T) {
	hook := step("hook", "Request", "trigger.webhook", map[string]any{"path": "buy"})
	mail := step("mail", "Ask the manager", "email.send", map[string]any{"text": "Approve: {{ $execution.approvalUrl }}"})
	ask := step("ask", "Approval", "core.approval", map[string]any{"message": "Buy?"})
	answer := step("answer", "Answer", "core.respond", map[string]any{"text": "ok"})

	got := said(flow([]domain.Node{hook, ask, answer}, "hook>ask", "ask>answer"))
	if !strings.Contains(got, "Approval tells nobody that it waits: whoever decides has to look in History, under Waiting, unless a step before it sends them {{ $execution.approvalUrl }}") ||
		!strings.Contains(got, "Approval holds back the answer to whoever called the webhook") {
		t.Errorf("said: %s", got)
	}
	if got := said(flow([]domain.Node{hook, answer, mail, ask}, "hook>answer", "answer>mail", "mail>ask")); got != "" {
		t.Errorf("a good flow is told off: %s", got)
	}
	late := step("wait", "Wait", "core.wait", map[string]any{"mode": "webhook"})
	tell := step("tell", "Tell", "core.respond", map[string]any{"text": "{{ $execution.resumeUrl }}"})
	// An approval is answered in the panel too: it works without a message. A
	// call from outside comes only from who has its address.
	for id, works := range map[string]bool{"ask": true, "wait": false} {
		for _, p := range nodes.CheckFlow(flow([]domain.Node{hook, answer, map[string]domain.Node{"ask": ask, "wait": late}[id]}, "hook>answer", "answer>"+id)) {
			if p.Works != works {
				t.Errorf("%s: works %v: %s", p.Step, p.Works, p.Message)
			}
		}
	}
	if got := said(flow([]domain.Node{hook, late, tell}, "hook>wait", "wait>tell")); !strings.Contains(got, "$execution.resumeUrl") {
		t.Errorf("an address sent only after the pause: %q", got)
	}
	short := step("wait", "Wait", "core.wait", map[string]any{"mode": "duration", "amount": 2.0})
	until := step("wait", "Wait", "core.wait", map[string]any{"mode": "until", "until": "2030-01-01"})
	if got := said(flow([]domain.Node{hook, short, answer}, "hook>wait", "wait>answer")); got != "" {
		t.Errorf("a short wait: %s", got)
	}
	if got := said(flow([]domain.Node{hook, until, answer}, "hook>wait", "wait>answer")); !strings.Contains(got, "holds back the answer") {
		t.Errorf("a wait until a date: %q", got)
	}
}

// A webhook that answers by itself leaves nobody waiting: a pause holds
// nothing back, and an answer step has no one to answer.
func TestCheckFlowSeesAnswersToNobody(t *testing.T) {
	hook := func(id string, respond any) domain.Node {
		return step(id, "Order "+id, "trigger.webhook", map[string]any{"path": id, "respond": respond})
	}
	mail := step("mail", "Ask the manager", "email.send", map[string]any{"text": "Approve: {{ $execution.approvalUrl }}"})
	ask := step("ask", "Approval", "core.approval", map[string]any{"message": "Buy?"})
	answer := step("answer", "Answer", "core.respond", map[string]any{"text": "ok"})
	if got := said(flow([]domain.Node{hook("a", "immediately"), mail, ask}, "a>mail", "mail>ask")); got != "" {
		t.Errorf("a pause nobody waits at: %s", got)
	}
	for _, respond := range []string{"immediately", "lastNode"} {
		want := `Answer answers nobody: "Order a" answers by itself (respond: ` + respond + `). Take that setting off`
		if got := said(flow([]domain.Node{hook("a", respond), answer}, "a>answer")); !strings.HasPrefix(got, want) {
			t.Errorf("respond %s: %q", respond, got)
		}
	}
	off := hook("b", "immediately")
	off.Disabled = true
	for name, g := range map[string]domain.Graph{
		"left on its own":      flow([]domain.Node{hook("a", "auto"), answer}, "a>answer"),
		"not said":             flow([]domain.Node{hook("a", nil), answer}, "a>answer"),
		"another waits for it": flow([]domain.Node{hook("a", "immediately"), hook("b", "respondNode"), answer}, "a>answer", "b>answer"),
		"one that is off":      flow([]domain.Node{hook("a", "auto"), off, answer}, "a>answer", "b>answer"),
	} {
		if got := said(g); got != "" {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestCheckFlowSeesReadsOfMissingSteps(t *testing.T) {
	steps := []domain.Node{
		step("a", "Start", "trigger.manual", nil),
		step("b", "Orders", "table.query", map[string]any{"table": "orders"}),
		step("c", "Text", "core.set", map[string]any{"fields": []any{map[string]any{"name": "x", "value": `{{ $("Orders").item.json.id }} {{ $node["Clients"].json.id }}`}}}),
		step("d", "Later", "core.set", nil),
	}
	got := said(flow(steps, "a>b", "b>c", "c>d"))
	if got != `Text reads the step "Clients", and there is none with this name (the steps are: "Later", "Orders", "Start", "Text")` {
		t.Errorf("said: %s", got)
	}
	steps[2].Params = map[string]any{"code": `return $("Later").all()`}
	if got := said(flow(steps, "a>b", "b>c", "c>d")); got != `Text reads the step "Later", which does not run before it` {
		t.Errorf("said: %s", got)
	}
	steps[2].Disabled = true
	if got := said(flow(steps, "a>b", "b>c", "c>d")); got != "" {
		t.Errorf("a step that is off: %s", got)
	}
}
