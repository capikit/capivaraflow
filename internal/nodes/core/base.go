// Package core implements the built-in trigger, logic and data nodes.
package core

import (
	"fmt"
	"strconv"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// fn adapts a descriptor and a function into a nodes.Node.
type fn struct {
	d    nodes.Descriptor
	exec func(c nodes.Context) (nodes.Result, error)
}

func (f fn) Descriptor() nodes.Descriptor                  { return f.d }
func (f fn) Execute(c nodes.Context) (nodes.Result, error) { return f.exec(c) }

func define(d nodes.Descriptor, exec func(c nodes.Context) (nodes.Result, error)) nodes.Node {
	if d.Version == 0 {
		d.Version = 1
	}
	if d.Source == "" {
		d.Source = "core"
	}
	if d.Risk == "" {
		d.Risk = nodes.RiskRead
	}
	if d.Inputs == nil && d.Kind != nodes.KindTrigger {
		d.Inputs = []string{"main"}
	}
	if d.Outputs == nil && d.DynamicOutputs == nil {
		d.Outputs = []string{"main"}
	}
	if d.Params == nil {
		d.Params = []nodes.ParamSpec{}
	}
	return fn{d: d, exec: exec}
}

// All returns every core node.
func All() []nodes.Node {
	out := []nodes.Node{}
	out = append(out, triggers()...)
	out = append(out, logic()...)
	out = append(out, data()...)
	out = append(out, transform()...)
	out = append(out, flow()...)
	out = append(out, extraTriggers()...)
	return out
}

// GetPath reads a dotted path ("a.b.0.c") from an item.
func GetPath(m map[string]any, path string) any {
	if path == "" {
		return m
	}
	var cur any = m
	for _, p := range strings.Split(path, ".") {
		switch x := cur.(type) {
		case map[string]any:
			cur = x[p]
		case []any:
			i, err := strconv.Atoi(p)
			if err != nil || i < 0 || i >= len(x) {
				return nil
			}
			cur = x[i]
		default:
			return nil
		}
	}
	return cur
}

// SetPath writes a dotted path, creating intermediate objects.
func SetPath(m map[string]any, path string, v any) {
	parts := strings.Split(path, ".")
	cur := m
	for _, p := range parts[:len(parts)-1] {
		next, ok := cur[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			cur[p] = next
		}
		cur = next
	}
	cur[parts[len(parts)-1]] = v
}

func copyItem(it domain.Item) domain.Item {
	out := make(domain.Item, len(it))
	for k, v := range it {
		out[k] = v
	}
	return out
}

func listParam(c nodes.Context, name string) []map[string]any {
	raw, _ := c.Raw(name).([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, r := range raw {
		if m, ok := r.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func compare(a, b any) int {
	af, aok := toFloat(a)
	bf, bok := toFloat(b)
	if aok && bok {
		switch {
		case af < bf:
			return -1
		case af > bf:
			return 1
		}
		return 0
	}
	return strings.Compare(fmt.Sprint(a), fmt.Sprint(b))
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	case float64:
		return x, true
	case string:
		f, err := strconv.ParseFloat(x, 64)
		return f, err == nil
	}
	return 0, false
}
