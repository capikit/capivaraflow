package puppet

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// omap is a mapping that keeps the order its keys were written in, so
// parts, channels and presets come out in the author's order.
type omap struct {
	keys []string
	vals map[string]any
}

func (m *omap) get(k string) any {
	if m == nil {
		return nil
	}
	return m.vals[k]
}

func (m *omap) has(k string) bool {
	if m == nil {
		return false
	}
	_, ok := m.vals[k]
	return ok
}

// unknown returns the keys that are not in allowed, for clear errors.
func (m *omap) unknown(allowed ...string) error {
	if m == nil {
		return nil
	}
	ok := map[string]bool{}
	for _, a := range allowed {
		ok[a] = true
	}
	for _, k := range m.keys {
		if !ok[k] {
			hint := ""
			if c := closest(k, allowed); c != "" {
				hint = fmt.Sprintf(" (did you mean %q?)", c)
			}
			sorted := append([]string(nil), allowed...)
			sort.Strings(sorted)
			return fmt.Errorf("unknown field %q%s; the fields are %s", k, hint, strings.Join(sorted, ", "))
		}
	}
	return nil
}

// decodeOrdered reads YAML (or JSON, which is YAML) into plain values with
// ordered mappings.
func decodeOrdered(b []byte) (any, error) {
	var n yaml.Node
	if err := yaml.Unmarshal(b, &n); err != nil {
		return nil, err
	}
	if n.Kind == 0 {
		return nil, fmt.Errorf("the file is empty")
	}
	return fromNode(&n)
}

func fromNode(n *yaml.Node) (any, error) {
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			return nil, nil
		}
		return fromNode(n.Content[0])
	case yaml.AliasNode:
		return fromNode(n.Alias)
	case yaml.MappingNode:
		m := &omap{vals: map[string]any{}}
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if k.Tag == "!!merge" { // <<: *anchor
				src, err := fromNode(v)
				if err != nil {
					return nil, err
				}
				if sm, ok := src.(*omap); ok {
					for _, key := range sm.keys {
						if !m.has(key) {
							m.keys = append(m.keys, key)
							m.vals[key] = sm.vals[key]
						}
					}
				}
				continue
			}
			val, err := fromNode(v)
			if err != nil {
				return nil, err
			}
			if !m.has(k.Value) {
				m.keys = append(m.keys, k.Value)
			}
			m.vals[k.Value] = val
		}
		return m, nil
	case yaml.SequenceNode:
		out := make([]any, 0, len(n.Content))
		for _, c := range n.Content {
			v, err := fromNode(c)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case yaml.ScalarNode:
		switch n.Tag {
		case "!!int", "!!float":
			f, err := strconv.ParseFloat(strings.ReplaceAll(n.Value, "_", ""), 64)
			if err != nil {
				return nil, fmt.Errorf("line %d: %q is not a number", n.Line, n.Value)
			}
			return f, nil
		case "!!bool":
			var b bool
			_ = n.Decode(&b)
			return b, nil
		case "!!null":
			return nil, nil
		}
		return n.Value, nil
	}
	return nil, fmt.Errorf("line %d: unsupported YAML", n.Line)
}

// fromPlain turns values decoded by encoding/json (map[string]any, sorted
// keys) into the ordered form, for scenes that arrive as step parameters.
func fromPlain(v any) any {
	switch x := v.(type) {
	case *omap:
		return x
	case map[string]any:
		m := &omap{vals: map[string]any{}}
		for k := range x {
			m.keys = append(m.keys, k)
		}
		sort.Strings(m.keys)
		for _, k := range m.keys {
			m.vals[k] = fromPlain(x[k])
		}
		return m
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = fromPlain(e)
		}
		return out
	case int:
		return float64(x)
	case int64:
		return float64(x)
	}
	return v
}

func asMap(v any, what string) (*omap, error) {
	if v == nil {
		return &omap{vals: map[string]any{}}, nil
	}
	m, ok := v.(*omap)
	if !ok {
		return nil, fmt.Errorf("%s must be a mapping of names to values", what)
	}
	return m, nil
}

func asSlice(v any, what string) ([]any, error) {
	if v == nil {
		return nil, nil
	}
	l, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("%s must be a list", what)
	}
	return l, nil
}

func asString(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	}
	return "", false
}

func asFloat(v any, what string) (float64, error) {
	switch x := v.(type) {
	case float64:
		return x, nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err == nil {
			return f, nil
		}
	}
	return 0, fmt.Errorf("%s must be a number, got %v", what, v)
}
