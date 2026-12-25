package agent

import (
	"reflect"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

type kvNode struct{}

func (kvNode) Descriptor() nodes.Descriptor {
	return nodes.Descriptor{Type: "test.kv", DisplayName: "Save rows", Params: []nodes.ParamSpec{{Name: "values", Type: nodes.TKeyValue}, {Name: "body", Type: nodes.TJSON}}}
}
func (kvNode) Execute(nodes.Context) (nodes.Result, error) { return nil, nil }

func TestNormalizeParams(t *testing.T) {
	reg := nodes.NewRegistry()
	reg.Register(kvNode{})
	g := domain.Graph{Nodes: []domain.Node{{ID: "n1", Name: "Save", Type: "test.kv"}}}
	ops := []domain.PatchOp{
		{Op: "add_node", Type: "test.kv", Params: map[string]any{"values": map[string]any{"b": "2", "a": "1"}, "body": map[string]any{"x": 1}}},
		{Op: "update_node", ID: "Save", Params: map[string]any{"values": map[string]any{"dolar": "{{ $json.bid }}"}}},
	}
	ops = append(ops, domain.PatchOp{Op: "add_node", Type: "test.kv", Name: "test.kv"})
	normalizeParams(reg, g, ops, nil)
	if ops[2].Name != "Save rows" || ops[0].Name != "Save rows" {
		t.Fatalf("steps named after their type should get its display name: %q %q", ops[0].Name, ops[2].Name)
	}
	want := []any{map[string]any{"name": "a", "value": "1"}, map[string]any{"name": "b", "value": "2"}}
	if !reflect.DeepEqual(ops[0].Params["values"], want) {
		t.Fatalf("add_node values: %#v", ops[0].Params["values"])
	}
	if _, ok := ops[0].Params["body"].(map[string]any); !ok {
		t.Fatal("a JSON parameter must stay an object")
	}
	if l, ok := ops[1].Params["values"].([]any); !ok || len(l) != 1 {
		t.Fatalf("update_node values: %#v", ops[1].Params["values"])
	}
}

func TestBareExpressions(t *testing.T) {
	var got []string
	bareExpressions(map[string]any{"a": "$json.USDBRL.bid", "b": "{{ $json.x }}", "c": "$5 off", "d": []any{`$("Fetch").item.json.x`}}, "values", &got)
	if len(got) != 2 {
		t.Fatalf("got %v", got)
	}
}

func TestStepSettingsAndUnknownParams(t *testing.T) {
	reg := nodes.NewRegistry()
	reg.Register(kvNode{})
	g := domain.Graph{Nodes: []domain.Node{{ID: "n1", Name: "Save", Type: "test.kv"}}}
	ops := []domain.PatchOp{
		{Op: "add_node", Type: "test.kv", Params: map[string]any{"retryOnFail": 2.0, "continueOnFail": true, "body": "x"}},
		{Op: "update_node", ID: "Save", Params: map[string]any{"valeus": "typo"}},
	}
	normalizeParams(reg, g, ops, nil)
	if ops[0].RetryOnFail == nil || *ops[0].RetryOnFail != 2 || ops[0].ContinueOnFail == nil || !*ops[0].ContinueOnFail {
		t.Fatalf("settings not lifted: %+v", ops[0])
	}
	if _, left := ops[0].Params["retryOnFail"]; left {
		t.Fatal("the setting stayed among the parameters")
	}
	bad, _ := patchProblems(reg, g, ops, asNamed)
	if len(bad) != 1 || !strings.Contains(bad[0], `"valeus"`) {
		t.Fatalf("unknown params: %v", bad)
	}
}

func TestWholeTableUpdates(t *testing.T) {
	ops := []domain.PatchOp{
		{Op: "add_node", Type: "table.update", Params: map[string]any{"table": "t"}},
		{Op: "add_node", Type: "table.update", Params: map[string]any{"table": "t", "all": true}},
		{Op: "add_node", Type: "table.update", Params: map[string]any{"table": "t", "filters": []any{map[string]any{"column": "id"}}}},
	}
	if bad := wholeTableUpdates(ops); len(bad) != 1 || !strings.HasPrefix(bad[0], "op 0") {
		t.Fatalf("%v", bad)
	}
}

type filterNode struct{}

func (filterNode) Descriptor() nodes.Descriptor {
	return nodes.Descriptor{Type: "test.filter", Params: []nodes.ParamSpec{{Name: "filters", Type: nodes.TCollection}}}
}
func (filterNode) Execute(nodes.Context) (nodes.Result, error) { return nil, nil }

func TestWhereBecomesFilters(t *testing.T) {
	reg := nodes.NewRegistry()
	reg.Register(filterNode{})
	ops := []domain.PatchOp{{Op: "add_node", Type: "test.filter", Params: map[string]any{"where": []any{"x"}}}}
	normalizeParams(reg, domain.Graph{}, ops, nil)
	if _, ok := ops[0].Params["filters"]; !ok || ops[0].Params["where"] != nil {
		t.Fatalf("%v", ops[0].Params)
	}
	if bad, _ := patchProblems(reg, domain.Graph{}, ops, asNamed); len(bad) != 0 {
		t.Fatalf("%v", bad)
	}
}

func TestNullRemovesUnknownKeys(t *testing.T) {
	reg := nodes.NewRegistry()
	reg.Register(kvNode{})
	g := domain.Graph{Nodes: []domain.Node{{ID: "n1", Name: "Save", Type: "test.kv", Params: map[string]any{"continueOnFail": true}}}}
	ops := []domain.PatchOp{{Op: "update_node", ID: "Save", Params: map[string]any{"continueOnFail": nil, "where": nil}}}
	normalizeParams(reg, g, ops, nil)
	if v, kept := ops[0].Params["continueOnFail"]; !kept || v != nil {
		t.Fatalf("null must stay to remove the key: %v", ops[0].Params)
	}
	if bad, _ := patchProblems(reg, g, ops, asNamed); len(bad) != 0 {
		t.Fatalf("%v", bad)
	}
}
