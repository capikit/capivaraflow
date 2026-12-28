package engine_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/engine"
	"capivaraflow/internal/nodes"
)

// orders are four orders of four people: whoever reads $("Orders").item later
// must get the person of that order.
var orders = domain.PatchOp{Op: "add_node", ID: "o", Type: "core.code", Name: "Orders", Params: map[string]any{"code": `
	return [["Ana", 100], ["Bruno", 900], ["Carla", 600], ["Davi", 50]].map(([who, total], i) => ({json: {
		id: i + 1, who, total, vip: total > 500, kind: total > 500 ? "big" : "small",
		lines: [{id: i + 1, sku: "a"}, {id: i + 1, sku: "b"}].slice(i % 2),
		csv: "id,sku\n" + (i + 1) + ",a\n" + (i + 1) + ",b", list: JSON.stringify([{id: i + 1}, {id: i + 1}].slice(i % 2)),
	}}))`}}

var people = map[string]string{"1": "Ana", "2": "Bruno", "3": "Carla", "4": "Davi"}

// say is the last step: the order an item is about, and the person of the
// item of Orders it came from.
func say(id string) domain.PatchOp {
	return domain.PatchOp{Op: "add_node", ID: "s", Type: "core.set", Name: "Say", Params: map[string]any{"keepOnlySet": true, "fields": map[string]any{
		"id": id, "who": `{{ $("Orders").item.json.who }}`}}}
}

func step(id, typ string, params map[string]any) domain.PatchOp {
	return domain.PatchOp{Op: "add_node", ID: id, Type: typ, Name: strings.ToUpper(id), Params: params}
}

func code(js string) map[string]any { return map[string]any{"code": js} }

// answers replies about each item with something else, several at a time, as a
// step that calls an address does. The item it fails on goes on with the error
// when the step says so.
type answers struct{}

func (answers) Descriptor() nodes.Descriptor {
	return nodes.Descriptor{Type: "test.call", Outputs: []string{"main"}, Inputs: []string{"main"}}
}

func (answers) Execute(c nodes.Context) (nodes.Result, error) {
	out, err := nodes.PerItem(c, c.Input(), 3, func(i int, it domain.Item) ([]domain.Item, error) {
		switch it["who"] {
		case "Ana":
			return nil, nil
		case "Bruno":
			return []domain.Item{{"about": it["id"]}, {"about": it["id"]}}, nil
		case "Davi":
			if c.Node().ContinueOnFail {
				return nil, errors.New("no answer")
			}
		}
		return []domain.Item{{"about": it["id"]}}, nil
	})
	return nodes.Main(out), err
}

// broken fails as a whole; the run goes on with its items and the error.
type broken struct{}

func (broken) Descriptor() nodes.Descriptor {
	return nodes.Descriptor{Type: "test.broken", Outputs: []string{"main"}, Inputs: []string{"a", "main"}}
}
func (broken) Execute(nodes.Context) (nodes.Result, error) { return nil, errors.New("down") }

// question asks something once, whatever the items: four answers for four
// orders are not one for each.
type question struct{}

func (question) Descriptor() nodes.Descriptor {
	return nodes.Descriptor{Type: "test.question", Outputs: []string{"main"}, Inputs: []string{"main"}}
}

func (question) Execute(c nodes.Context) (nodes.Result, error) {
	out := []domain.Item{{"id": 4}, {"id": 3}, {"id": 2}, {"id": 1}}
	for _, it := range out {
		nodes.From(c, it)
	}
	return nodes.Main(out), nil
}

// told runs a workflow and returns the orders and people its step Say named.
func told(t *testing.T, eng *engine.Engine, ops ...domain.PatchOp) (string, domain.Execution) {
	t.Helper()
	eng.Registry().Register(answers{}, broken{}, question{})
	g := graph(t, append([]domain.PatchOp{{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"}, orders, link("t", "", "o")}, ops...))
	res := run(t, eng, &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: g})
	return said(res), res
}

func said(res domain.Execution) string {
	var out []string
	for _, r := range runsOf(res, "s") {
		for _, it := range r.Output["main"] {
			out = append(out, fmt.Sprintf("%v %v", it["id"], it["who"]))
		}
	}
	return strings.Join(out, ", ")
}

type passage struct {
	name string
	ops  []domain.PatchOp
	id   string // where the item before Say says which order it is about
	want string
}

// passages are the ways between Orders and Say.
var passages = []passage{
	{"filtered", []domain.PatchOp{step("m", "core.filter", map[string]any{"condition": "{{ $json.vip }}"})}, "", "2 Bruno, 3 Carla"},
	{"sorted", []domain.PatchOp{step("m", "core.sort", map[string]any{"field": "total"})}, "", "4 Davi, 1 Ana, 3 Carla, 2 Bruno"},
	{"the last ones", []domain.PatchOp{step("m", "core.limit", map[string]any{"max": 1, "keep": "last"})}, "", "4 Davi"},
	{"one of two branches", []domain.PatchOp{step("m", "core.if", map[string]any{"condition": "{{ $json.vip }}"}), link("o", "", "m"), link("m", "false", "s")}, "", "1 Ana, 4 Davi"},
	{"both branches", []domain.PatchOp{step("m", "core.if", map[string]any{"condition": "{{ $json.vip }}"}), link("o", "", "m"), link("m", "false", "s"), link("m", "true", "s")},
		"", "1 Ana, 4 Davi, 2 Bruno, 3 Carla"},
	{"through a step that changes them", []domain.PatchOp{step("f", "core.filter", map[string]any{"condition": "{{ !$json.vip }}"}),
		step("m", "core.set", map[string]any{"keepOnlySet": true, "fields": map[string]any{"id": "{{ $json.id }}"}}), link("o", "", "f"), link("f", "", "m"), link("m", "", "s")},
		"", "1 Ana, 4 Davi"},
	{"split", []domain.PatchOp{step("m", "core.splitOut", map[string]any{"field": "lines"})}, "", "1 Ana, 1 Ana, 2 Bruno, 3 Carla, 3 Carla, 4 Davi"},
	{"rows of a text", []domain.PatchOp{step("f", "core.filter", map[string]any{"condition": "{{ $json.id > 2 }}"}),
		step("m", "core.csv", map[string]any{"field": "csv"}), link("o", "", "f"), link("f", "", "m"), link("m", "", "s")}, "", "3 Carla, 3 Carla, 4 Davi, 4 Davi"},
	{"a list in a text", []domain.PatchOp{step("m", "core.json", map[string]any{"field": "list", "splitLists": true, "merge": true})}, "",
		"1 Ana, 1 Ana, 2 Bruno, 3 Carla, 3 Carla, 4 Davi"},
	{"groups of one person", []domain.PatchOp{step("m", "core.summarize", map[string]any{"groupBy": "id"})}, "", "1 Ana, 2 Bruno, 3 Carla, 4 Davi"},
	{"repeated ones left out", []domain.PatchOp{step("m", "core.dedupe", map[string]any{"compare": "fields", "fields": "kind"})}, "", "1 Ana, 2 Bruno"},
	{"answers about each", []domain.PatchOp{step("m", "test.call", nil)}, "{{ $json.about }}", "2 Bruno, 2 Bruno, 3 Carla, 4 Davi"},
	{"an answer that failed", []domain.PatchOp{{Op: "add_node", ID: "m", Type: "test.call", Name: "Call", ContinueOnFail: &on}},
		"{{ $json.about ?? $json.id }}", "2 Bruno, 2 Bruno, 3 Carla, 4 Davi"},
	{"a step that failed", []domain.PatchOp{step("a", "core.filter", map[string]any{"condition": "{{ !$json.vip }}"}),
		{Op: "add_node", ID: "m", Type: "test.broken", Name: "Broken", ContinueOnFail: &on}, link("o", "", "a"), link("o", "", "m"),
		{Op: "connect", Source: "a", Target: "m", TargetPort: "a"}, link("m", "", "s")}, "", "1 Ana, 2 Bruno, 3 Carla, 4 Davi"},
	{"code that picks and sorts", []domain.PatchOp{step("m", "core.code", code(`return items.filter(i => i.json.id > 1).sort((a, b) => a.json.total - b.json.total)`))},
		"", "4 Davi, 3 Carla, 2 Bruno"},
	{"code that changes them on the way", []domain.PatchOp{step("m", "core.code", code(`
		for (const i of items) i.json.id = String(i.json.id);
		return Promise.resolve(items.reverse().slice(1).map(i => i.json));`))}, "", "3 Carla, 2 Bruno, 1 Ana"},
	{"code that makes one for each", []domain.PatchOp{step("m", "core.code", code(`return items.map(i => ({json: {id: i.json.id}}))`))}, "", "1 Ana, 2 Bruno, 3 Carla, 4 Davi"},
	{"code run for each", []domain.PatchOp{step("m", "core.code", map[string]any{"mode": "each", "code": `return Array($json.id % 3).fill(0).map(() => ({json: {id: $json.id}}))`})},
		"", "1 Ana, 2 Bruno, 2 Bruno, 4 Davi"},
	{"joined by position", []domain.PatchOp{step("a", "core.set", nil), step("b", "core.set", nil), step("m", "core.merge", map[string]any{"mode": "position"}),
		link("o", "", "a"), link("o", "", "b"), {Op: "connect", Source: "a", Target: "m", TargetPort: "input1"}, {Op: "connect", Source: "b", Target: "m", TargetPort: "input2"},
		link("m", "", "s")}, "", "1 Ana, 2 Bruno, 3 Carla, 4 Davi"},
	{"joined by a field", []domain.PatchOp{step("a", "core.sort", map[string]any{"field": "total"}), step("b", "core.set", nil),
		step("m", "core.merge", map[string]any{"mode": "field", "field1": "id", "field2": "id"}),
		link("o", "", "a"), link("o", "", "b"), {Op: "connect", Source: "a", Target: "m", TargetPort: "input1"}, {Op: "connect", Source: "b", Target: "m", TargetPort: "input2"},
		link("m", "", "s")}, "", "4 Davi, 1 Ana, 3 Carla, 2 Bruno"},
	{"compared", []domain.PatchOp{step("a", "core.sort", map[string]any{"field": "total"}), step("b", "core.set", map[string]any{"fields": map[string]any{"total": 0}}),
		step("m", "core.compare", map[string]any{"keyA": "id"}),
		link("o", "", "a"), link("o", "", "b"), {Op: "connect", Source: "a", Target: "m", TargetPort: "a"}, {Op: "connect", Source: "b", Target: "m", TargetPort: "b"},
		link("m", "different", "s")}, "", "4 Davi, 1 Ana, 3 Carla, 2 Bruno"},
	{"in a loop", []domain.PatchOp{step("f", "core.filter", map[string]any{"condition": "{{ $json.id > 1 }}"}), step("l", "core.loop", map[string]any{"batchSize": 2}),
		step("r", "core.sort", map[string]any{"field": "id", "order": "desc"}), link("o", "", "f"), link("f", "", "l"), link("l", "batch", "r"), link("r", "", "s")},
		"", "3 Carla, 2 Bruno, 4 Davi"},
	{"after a loop", []domain.PatchOp{step("f", "core.filter", map[string]any{"condition": "{{ $json.id > 1 }}"}), step("l", "core.loop", map[string]any{"batchSize": 2}),
		step("r", "core.sort", map[string]any{"field": "id", "order": "desc"}), step("c", "core.set", map[string]any{"keepOnlySet": true, "fields": map[string]any{"id": "{{ $json.id }}"}}),
		link("o", "", "f"), link("f", "", "l"), link("l", "batch", "r"), link("r", "", "c"), link("l", "done", "s")}, "", "3 Carla, 2 Bruno, 4 Davi"},
	{"a turn of a loop that failed", []domain.PatchOp{step("l", "core.loop", map[string]any{"batchSize": 1, "stopOnError": false}),
		step("c", "core.code", code(`if (items[0].json.id == 3) throw new Error("no"); return items`)), link("o", "", "l"), link("l", "batch", "c"), link("l", "done", "s")},
		"{{ $json.id ?? $json.batch }}", "1 Ana, 2 Bruno, 3 Carla, 4 Davi"},
}

var on = true

func (p passage) all() []domain.PatchOp {
	id := p.id
	if id == "" {
		id = "{{ $json.id }}"
	}
	ops := append([]domain.PatchOp{say(id)}, p.ops...)
	if p.ops[len(p.ops)-1].Op != "connect" {
		ops = append(ops, link("o", "", "m"), link("m", "", "s"))
	}
	return ops
}

// $("Step").item is the item of that step the current one came from, whatever
// the steps between them did to the list.
func TestTheItemAnotherCameFrom(t *testing.T) {
	eng, _ := setup(t)
	for _, p := range passages {
		if got, res := told(t, eng, p.all()...); got != p.want {
			t.Errorf("%s: %s, want %s (%s %s)", p.name, got, p.want, res.Status, res.Error)
		}
	}
}

// When an item was made from several, or nothing tells from which, there is no
// single one to give: the run says so instead of answering with another's.
func TestNoSingleItemToGive(t *testing.T) {
	eng, _ := setup(t)
	const several = `this item was made from several items of "Orders", so there is no single one: use .all() for all of them or .first() for the first`
	whole := []domain.PatchOp{link("o", "", "m"), link("m", "", "s")}
	for name, ops := range map[string][]domain.PatchOp{
		"grouped into one":     append([]domain.PatchOp{step("m", "core.aggregate", nil)}, whole...),
		"groups of several":    append([]domain.PatchOp{step("m", "core.summarize", map[string]any{"groupBy": "kind"})}, whole...),
		"asked once for all":   append([]domain.PatchOp{step("m", "test.question", nil)}, whole...),
		"code that makes more": append([]domain.PatchOp{step("m", "core.code", code(`return [...items, ...items].map(i => ({json: {...i.json}}))`))}, whole...),
		"code that makes some of them": append([]domain.PatchOp{step("m", "core.code",
			code(`return [items[3], items[2], {json: {id: 1}}, {json: {id: 2}}]`))}, whole...),
		"different ones joined": {step("a", "core.set", nil), step("b", "core.sort", map[string]any{"field": "total"}),
			step("m", "core.merge", map[string]any{"mode": "position"}), link("o", "", "a"), link("o", "", "b"),
			{Op: "connect", Source: "a", Target: "m", TargetPort: "input1"}, {Op: "connect", Source: "b", Target: "m", TargetPort: "input2"}, link("m", "", "s")},
	} {
		got, res := told(t, eng, append([]domain.PatchOp{say("{{ $json.id }}")}, ops...)...)
		if res.Status != domain.StatusError || !strings.Contains(res.Error, several) || strings.Contains(res.Error, "Error:") || got != "" {
			t.Errorf("%s: %s %s, want no single item", name, got, res.Error)
		}
	}

	// A step that gave a single item is about all of the others; one on a
	// branch the item did not come through is not.
	second := func(js string) []domain.PatchOp {
		return []domain.PatchOp{step("s", "core.set", map[string]any{"keepOnlySet": true, "fields": map[string]any{
			"id": "{{ $json.id ?? 0 }}", "who": `{{ $("X").item.json.who }}`}}),
			step("x", "core.code", code(js)), link("t", "", "x"), link("x", "", "s"), link("o", "", "s")}
	}
	if got, res := told(t, eng, second(`return [{json: {who: "Edu"}}]`)...); strings.Count(got, "Edu") != 5 {
		t.Errorf("one item for all: %s (%s)", got, res.Error)
	}
	if got, res := told(t, eng, second(`return []`)...); got != "1 <nil>, 2 <nil>, 3 <nil>, 4 <nil>" {
		t.Errorf("a step that gave nothing: %s (%s)", got, res.Error)
	}
	_, res := told(t, eng, second(`return [{json: {who: "Edu"}}, {json: {who: "Fe"}}]`)...)
	if want := `nothing tells which of the 2 items of "X" this one came from`; !strings.Contains(res.Error, want) {
		t.Errorf("another branch: %s", res.Error)
	}
	// What the message says to use works.
	ops := []domain.PatchOp{step("m", "core.aggregate", nil), step("s", "core.set", map[string]any{"keepOnlySet": true, "fields": map[string]any{
		"id": `{{ $("Orders").first().json.who }}`, "who": `{{ $("Orders").all().map(i => i.json.who).join("+") }}`}}), link("o", "", "m"), link("m", "", "s")}
	if got, res := told(t, eng, ops...); got != "Ana Ana+Bruno+Carla+Davi" {
		t.Errorf("all and first: %s (%s)", got, res.Error)
	}
}

// The worker process works out the same, asking the server where an item came
// from.
func TestTheItemAnotherCameFromInTheWorkerProcess(t *testing.T) {
	eng, _ := setup(t)
	_, ran, _ := workerLink(t, eng)
	for _, p := range passages {
		if got, res := told(t, eng, p.all()...); got != p.want {
			t.Errorf("%s: %s, want %s (%s %s)", p.name, got, p.want, res.Status, res.Error)
		}
	}
	if ran.Load() < int64(2*len(passages)) {
		t.Errorf("the worker ran only %d steps", ran.Load())
	}
	_, res := told(t, eng, say("{{ $json.id }}"), step("m", "core.aggregate", nil), link("o", "", "m"), link("m", "", "s"))
	if !strings.Contains(res.Error, `made from several items of "Orders"`) {
		t.Errorf("grouped into one: %s", res.Error)
	}
}

// What a called workflow gives back came from what it was given.
func TestTheItemAnotherCameFromThroughACalledWorkflow(t *testing.T) {
	s := newServer(t)
	callee := &domain.Workflow{ID: domain.NewID(), WorkspaceID: "ws", Name: "Pick", Graph: graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.called", Name: "Called"},
		step("f", "core.filter", map[string]any{"condition": "{{ $json.id != 2 }}"}),
		step("r", "core.sort", map[string]any{"field": "id", "order": "desc"}),
		step("k", "core.set", map[string]any{"keepOnlySet": true, "fields": map[string]any{"id": "{{ $json.id }}"}}),
		link("t", "", "f"), link("f", "", "r"), link("r", "", "k")})}
	if err := s.st.CreateWorkflow(context.Background(), callee); err != nil {
		t.Fatal(err)
	}
	for mode, want := range map[string]string{"once": "4 Davi, 3 Carla, 1 Ana", "each": "1 Ana, 3 Carla, 4 Davi"} {
		got, res := told(t, s.eng, say("{{ $json.id }}"), step("m", "flow.call", map[string]any{"workflowId": callee.ID, "mode": mode}),
			link("o", "", "m"), link("m", "", "s"))
		if got != want {
			t.Errorf("called %s: %s, want %s (%s %s)", mode, got, want, res.Status, res.Error)
		}
	}
}

// A run that goes on after a restart still knows where its items came from:
// in the turn of a loop it was in, and in what the turns before gave.
func TestTheItemAnotherCameFromAfterARestart(t *testing.T) {
	s := newServer(t)
	callee := &domain.Workflow{ID: domain.NewID(), WorkspaceID: "ws", Name: "Reverse", Graph: graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.called", Name: "Called"},
		step("r", "core.sort", map[string]any{"field": "id", "order": "desc"}), link("t", "", "r")})}
	if err := s.st.CreateWorkflow(context.Background(), callee); err != nil {
		t.Fatal(err)
	}
	who := func(id, name string) domain.PatchOp {
		op := say("{{ $json.id }}")
		op.ID, op.Name = id, name
		return op
	}
	g := graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"}, orders, link("t", "", "o"),
		step("f", "core.filter", map[string]any{"condition": "{{ $json.id > 1 }}"}), link("o", "", "f"),
		step("c", "flow.call", map[string]any{"workflowId": callee.ID}), link("f", "", "c"),
		step("l", "core.loop", map[string]any{"batchSize": 2}), link("c", "", "l"),
		step("r", "core.sort", map[string]any{"field": "id"}), link("l", "batch", "r"),
		ask("a", "Boss"), link("r", "", "a"), who("in", "Inside"), link("a", "approved", "in"),
		who("s", "Say"), link("l", "done", "s"),
	})
	id := s.submit(&domain.Execution{Graph: g})
	yes(t, s.eng, waitFor(t, s.eng, "approval"))
	for s.eng.Waits("ws", id) == nil || len(s.eng.Waits("ws", id)) == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	s.restart()
	yes(t, s.eng, waitFor(t, s.eng, "approval"))
	res := s.end(id)
	if res.Status != domain.StatusSuccess {
		t.Fatalf("status %s: %s", res.Status, res.Error)
	}
	if got := said(res); got != "3 Carla, 4 Davi, 2 Bruno" {
		t.Errorf("after the loop: %s", got)
	}
	var in []string
	for _, r := range runsOf(res, "in") {
		for _, it := range r.Output["main"] {
			in = append(in, fmt.Sprint(it["who"]))
		}
	}
	if got := strings.Join(in, ", "); got != "Carla, Davi, Bruno" {
		t.Errorf("inside the loop: %s", got)
	}
}
