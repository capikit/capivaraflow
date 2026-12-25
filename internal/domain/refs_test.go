package domain

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func refGraph() Graph {
	return Graph{Nodes: []Node{
		{ID: "read", Name: "Read orders", Type: "table.query", Params: map[string]any{}},
		{ID: "tell", Name: "Tell", Type: "http.request", Params: map[string]any{
			"url":  `https://example.com/{{ $("Read orders").item.json.id }}?q={{ $node['Read orders'].json.q }}`,
			"json": map[string]any{"list": []any{`{{ $node["Read orders"].json.total }}`, 3.0}},
			"raw":  `$("Read orders") is text here`,
		}},
		{ID: "sum", Name: "Sum", Type: "core.code", Params: map[string]any{"code": `const o = $("Read orders").all(); return $node.Tell.json`}},
		{ID: "py", Name: "Py", Type: "core.code", Params: map[string]any{"language": "python", "code": `return nodes["Read orders"]`}},
	}}
}

func TestStepRefs(t *testing.T) {
	g := refGraph()
	if got := StepRefs(g.Node("tell").Params); !reflect.DeepEqual(got, []string{"Read orders"}) {
		t.Errorf("of the request: %q", got)
	}
	if got := StepRefs(g.Node("sum").Params); !reflect.DeepEqual(got, []string{"Read orders", "Tell"}) {
		t.Errorf("of the code: %q", got)
	}
}

// Renaming a step keeps what other steps read from it: before, every
// expression that named it failed in the next run.
func TestRenamingAStepKeepsWhatReadsIt(t *testing.T) {
	out, _, err := ApplyPatch(refGraph(), []PatchOp{
		{Op: "update_node", ID: "read", Name: `Pedidos "novos"`},
		{Op: "update_node", ID: "Tell", Name: "Avisar o time"},
	})
	if err != nil {
		t.Fatal(err)
	}
	tell := out.Node("tell").Params
	if tell["url"] != `https://example.com/{{ $("Pedidos \"novos\"").item.json.id }}?q={{ $node['Pedidos "novos"'].json.q }}` {
		t.Errorf("url: %v", tell["url"])
	}
	if got := tell["json"].(map[string]any)["list"].([]any)[0]; got != `{{ $node["Pedidos \"novos\""].json.total }}` {
		t.Errorf("inside a list: %v", got)
	}
	if tell["raw"] != `$("Read orders") is text here` {
		t.Errorf("text outside an expression changed: %v", tell["raw"])
	}
	if got := out.Node("sum").Params["code"]; got != `const o = $("Pedidos \"novos\"").all(); return $node["Avisar o time"].json` {
		t.Errorf("code: %v", got)
	}
	if got := out.Node("py").Params["code"]; got != `return nodes["Pedidos \"novos\""]` {
		t.Errorf("Python: %v", got)
	}
}

// A patch works with ids, a run with names: a step named by its id in an
// expression is the same step.
func TestAnIdInAnExpressionBecomesTheName(t *testing.T) {
	out, _, err := ApplyPatch(refGraph(), []PatchOp{
		{Op: "add_node", ID: "save", Type: "table.update", Name: "Save", Params: map[string]any{
			"filters": []any{map[string]any{"column": "id", "value": `{{ $('read').item.json.id }}`}}}},
		{Op: "connect", Source: "read", Target: "save"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := out.Node("save").Params["filters"].([]any)[0].(map[string]any)["value"]; got != `{{ $('Read orders').item.json.id }}` {
		t.Errorf("reference: %v", got)
	}
}

// Another type turns a step into one of that kind, in its place: settings
// of the old kind do not stay behind. Before, the type was ignored without a
// word and the new settings went to the old step.
func TestUpdateChangesTheTypeOfAStep(t *testing.T) {
	g := refGraph()
	g.Edges = []Edge{{ID: "e", Source: "read", SourcePort: "main", Target: "tell", TargetPort: "main"}}
	g.Nodes[1].Credential = "c1"
	out, _, err := ApplyPatch(g, []PatchOp{{Op: "update_node", ID: "tell", Type: "email.send", Params: map[string]any{"to": "ana@example.com"}}})
	if err != nil {
		t.Fatal(err)
	}
	n := out.Node("tell")
	if n.Type != "email.send" || n.Credential != "" || len(n.Params) != 1 || n.Params["to"] != "ana@example.com" || len(out.Edges) != 1 {
		t.Fatalf("step: %+v, connections %v", n, out.Edges)
	}
}

func TestAMissingStepIsToldWithTheOnesThereAre(t *testing.T) {
	for _, op := range []PatchOp{{Op: "update_node", ID: "reed"}, {Op: "remove_node", ID: "reed"}, {Op: "move_node", ID: "reed"},
		{Op: "connect", Source: "reed", Target: "tell"}, {Op: "disconnect", Source: "read", Target: "reed"}} {
		_, _, err := ApplyPatch(refGraph(), []PatchOp{op})
		if !errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), `step "reed" (the steps are: read "Read orders", tell "Tell"`) {
			t.Errorf("%s: %v", op.Op, err)
		}
	}
	if _, _, err := ApplyPatch(Graph{}, []PatchOp{{Op: "remove_node", ID: "x"}}); err == nil || !strings.Contains(err.Error(), "no steps yet") {
		t.Errorf("an empty workflow: %v", err)
	}
}
