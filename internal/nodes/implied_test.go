package nodes_test

import (
	"reflect"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/nodes/native"
)

func builtIn() *nodes.Registry {
	reg := nodes.NewRegistry()
	reg.Register(core.All()...)
	reg.Register(native.All()...)
	return reg
}

// A setting that counts under one choice makes that choice when it is written
// alone: a cron is a schedule by cron, a json is a body of JSON.
func TestASettingMakesTheChoiceItIsFor(t *testing.T) {
	reg := builtIn()
	for _, c := range []struct {
		name          string
		typ           string
		given, stored map[string]any
		add           map[string]any
		idle          string
	}{
		{"cron alone", "trigger.schedule", map[string]any{"cron": "0 8 * * 1"}, nil, map[string]any{"mode": "cron"}, ""},
		{"minutes are the default", "trigger.schedule", map[string]any{"minutes": 15.0}, nil, nil, ""},
		{"a cron on a step that went by minutes", "trigger.schedule", map[string]any{"cron": "0 8 * * 1"}, map[string]any{"mode": "interval", "minutes": 60.0}, map[string]any{"mode": "cron"}, ""},
		{"a cron on a step that has one", "trigger.schedule", map[string]any{"cron": "0 9 * * *"}, map[string]any{"mode": "cron", "cron": "0 8 * * *"}, nil, ""},
		{"a blank cron", "trigger.schedule", map[string]any{"cron": " ", "minutes": 5.0}, nil, nil, ""},
		{"both, and the mode says which", "trigger.schedule", map[string]any{"mode": "interval", "minutes": 15.0, "cron": "*/15 * * * *"}, nil, nil, ""},
		{"a mode against the cron", "trigger.schedule", map[string]any{"mode": "interval", "cron": "0 8 * * 1"}, nil, nil, `"cron" does nothing while mode is "interval": it is for mode cron`},
		{"a body", "http.request", map[string]any{"url": "https://example.com", "json": `{"a":1}`}, nil, map[string]any{"bodyType": "json"}, ""},
		{"two bodies", "http.request", map[string]any{"json": `{"a":1}`, "raw": "a=1"}, nil, map[string]any{"bodyType": "json"}, `"raw" does nothing while bodyType is "json": it is for bodyType raw`},
		{"a comparison", "core.if", map[string]any{"value": "{{ $json.total }}", "operator": "greaterThan", "compareTo": "500"}, nil, map[string]any{"mode": "compare"}, ""},
		{"one of several choices", "table.query", map[string]any{"table": "t", "column": "price"}, nil, nil, `"column" does nothing while operation is "rows": it is for operation sum or avg or min or max`},
		{"find is for replace too", "core.text", map[string]any{"field": "name", "find": "a", "replaceWith": "b"}, nil, map[string]any{"operation": "replace"}, ""},
		{"minutes and a cron", "trigger.schedule", map[string]any{"minutes": 15.0, "cron": "0 8 * * 1"}, nil, nil, `"cron" does nothing while mode is "interval": it is for mode cron`},
		{"a detail is no choice", "ssh.user", map[string]any{"name": "ana", "removeHome": true}, nil, nil, `"removeHome" does nothing while state is "present": it is for state absent`},
		{"a choice known only when it runs", "redis.run", map[string]any{"operation": "{{ $json.op }}", "value": "1"}, nil, nil, ""},
		{"a switch", "core.rename", map[string]any{"pattern": "^x_"}, nil, map[string]any{"useRegex": true}, ""},
	} {
		n, ok := reg.Get(c.typ)
		if !ok {
			t.Fatalf("%s: no step %s", c.name, c.typ)
		}
		add, idle := nodes.Implied(n.Descriptor(), c.given, c.stored)
		if !reflect.DeepEqual(add, c.add) {
			t.Errorf("%s: adds %#v, want %#v", c.name, add, c.add)
		}
		var said []string
		for _, i := range idle {
			said = append(said, i.String())
		}
		if got := strings.Join(said, "; "); got != c.idle {
			t.Errorf("%s: says %q, want %q", c.name, got, c.idle)
		}
	}
}

func TestCountsGoesByTheChoiceOrItsDefault(t *testing.T) {
	n, _ := builtIn().Get("trigger.schedule")
	d := n.Descriptor()
	spec := map[string]nodes.ParamSpec{}
	for _, p := range d.Params {
		spec[p.Name] = p
	}
	if nodes.Counts(spec["cron"], d.Params, nil) || !nodes.Counts(spec["minutes"], d.Params, nil) || !nodes.Counts(spec["timezone"], d.Params, nil) {
		t.Fatal("with nothing chosen a schedule goes by minutes")
	}
	if !nodes.Counts(spec["cron"], d.Params, map[string]any{"mode": "cron"}) {
		t.Fatal("the cron counts when the mode is cron")
	}
	// A pattern is for a custom format, which is for the operations that read
	// a date: with another operation neither does anything.
	n, _ = builtIn().Get("core.datetime")
	d = n.Descriptor()
	for _, p := range d.Params {
		if p.Name != "inputPattern" {
			continue
		}
		if !nodes.Counts(p, d.Params, map[string]any{"operation": "parse", "inputFormat": "custom"}) ||
			nodes.Counts(p, d.Params, map[string]any{"operation": "now", "inputFormat": "custom"}) {
			t.Fatal("a setting counts only when the choice it depends on counts")
		}
	}
}

// A change completes the steps it adds and those it updates, also a step
// added a moment before in the same change.
func TestAChangeMakesTheChoices(t *testing.T) {
	g := domain.Graph{Nodes: []domain.Node{
		{ID: "s1", Name: "Every morning", Type: "trigger.schedule", Params: map[string]any{"mode": "interval", "minutes": 60.0}},
		{ID: "s2", Name: "Every day", Type: "trigger.schedule", Params: map[string]any{"mode": "cron", "cron": "0 7 * * *"}},
	}}
	ops := []domain.PatchOp{
		{Op: "update_node", ID: "Every morning", Params: map[string]any{"cron": "0 8 * * 1"}},
		{Op: "update_node", ID: "s2", Params: map[string]any{"cron": "0 9 * * *"}},
		{Op: "add_node", ID: "h", Type: "http.request", Params: map[string]any{"url": "https://example.com"}},
		{Op: "update_node", ID: "h", Params: map[string]any{"json": `{"a":1}`}},
		{Op: "update_node", ID: "h", Params: map[string]any{"json": `{"a":2}`}},
		{Op: "update_node", ID: "s2", ReplaceParams: true, Params: map[string]any{"cron": "0 9 * * *"}},
		{Op: "add_node", Type: "table.query", Params: map[string]any{"table": "t", "column": "price"}},
		{Op: "connect", Source: "s1", Target: "h"},
	}
	idle := builtIn().Imply(g, ops, func(ref string) string { return ref })
	for i, want := range []any{"cron", nil, nil, "json", nil, "cron", nil} {
		key := "mode"
		if ops[i].ID == "h" {
			key = "bodyType"
		}
		if got := ops[i].Params[key]; got != want {
			t.Errorf("operation %d: %s is %v, want %v", i, key, got, want)
		}
	}
	if len(idle) != 1 || len(idle[6]) != 1 || idle[6][0].Setting != "column" {
		t.Errorf("idle: %v", idle)
	}
}
