package manifest

import (
	"fmt"
	"strconv"

	"go.yaml.in/yaml/v3"

	"capivaraflow/internal/infra/resource"
)

// Changes lists what differs between two files of the same thing, field by
// field. Steps, columns and pages are matched by their name, not by their
// place, so one put in the middle is one change and not a change of every
// one after it.
func Changes(before, after []byte) ([]resource.Change, error) {
	var a, b map[string]any
	if err := yaml.Unmarshal(before, &a); err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(after, &b); err != nil {
		return nil, err
	}
	x, y := align(a, b)
	am, _ := x.(map[string]any)
	bm, _ := y.(map[string]any)
	return resource.Diff(am, bm), nil
}

// align turns the lists of maps both sides have into maps by name.
func align(a, b any) (any, any) {
	if am, ok := a.(map[string]any); ok {
		bm, ok := b.(map[string]any)
		if !ok {
			return a, b
		}
		x, y := map[string]any{}, map[string]any{}
		for k, v := range am {
			x[k] = v
		}
		for k, v := range bm {
			y[k] = v
			if old, ok := am[k]; ok {
				x[k], y[k] = align(old, v)
			}
		}
		return x, y
	}
	al, ok := a.([]any)
	if !ok {
		return a, b
	}
	bl, ok := b.([]any)
	if !ok || len(al) == 0 || len(bl) == 0 {
		return a, b
	}
	for _, key := range []string{"name", "title", ""} {
		x, xs := byName(al, key)
		y, ys := byName(bl, key)
		if x == nil || y == nil {
			continue
		}
		p, q := align(x, y)
		if xo, yo := common(xs, y), common(ys, x); fmt.Sprint(xo) != fmt.Sprint(yo) {
			p.(map[string]any)["(order)"], q.(map[string]any)["(order)"] = xo, yo
		}
		return p, q
	}
	return a, b
}

// byName keys a list of maps by a field each has with its own value ("" for
// their place in the list); nil when they cannot be told apart by it.
func byName(list []any, key string) (map[string]any, []string) {
	out := map[string]any{}
	var names []string
	for i, v := range list {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, nil
		}
		name := strconv.Itoa(i + 1)
		if key != "" {
			name, _ = m[key].(string)
		}
		if name == "" || out[name] != nil {
			return nil, nil
		}
		out[name] = m
		names = append(names, name)
	}
	return out, names
}

// common is the names that are also in the other side, in order.
func common(names []string, other map[string]any) []string {
	var out []string
	for _, n := range names {
		if other[n] != nil {
			out = append(out, n)
		}
	}
	return out
}
