package nodes

import (
	"fmt"
	"sort"
	"strings"
)

// KeyValueList returns a key/value parameter in the form the steps read: a
// list of {name, value} pairs. People and models often write one as an
// object ({customer: "{{ $json.name }}"}), in a workflow file as much as in
// a tool call; such an object becomes the list, ordered by name. Anything
// else is returned as it is.
//
// A list whose pairs name the first half otherwise ({key: amount, value: 21},
// or {column: amount, value: 21} for a table's columns) is read as the same
// list with "name", since those are the other common ways of writing a pair.
func KeyValueList(v any) any {
	if list, ok := v.([]any); ok {
		return keyToName(list)
	}
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	list := make([]any, 0, len(keys))
	for _, k := range keys {
		list = append(list, map[string]any{"name": k, "value": m[k]})
	}
	return list
}

// pairNames are the words a pair's name also comes under.
var pairNames = []string{"key", "column", "field"}

// keyToName returns list with every {key, value} pair written as {name,
// value}; a list that has none is returned as it is.
func keyToName(list []any) []any {
	var out []any
	for i, it := range list {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		word := pairWord(m)
		if word == "" {
			continue
		}
		if out == nil {
			out = append([]any(nil), list...)
		}
		p := make(map[string]any, len(m))
		for f, v := range m {
			if f != word {
				p[f] = v
			}
		}
		p["name"] = m[word]
		out[i] = p
	}
	if out == nil {
		return list
	}
	return out
}

// pairWord is the word a pair has its name under when that is not "name"
// ("" when it is, or when the entry is no such pair).
func pairWord(m map[string]any) string {
	if _, ok := m["name"]; ok {
		return ""
	}
	for _, w := range pairNames {
		if _, ok := m[w]; ok {
			return w
		}
	}
	return ""
}

// Pair is one entry of a name/value setting, its expression worked out.
type Pair struct {
	Name  string
	Value any
}

// Pairs reads a name/value setting for an item, in the order it was written;
// rows left blank in the editor are skipped. The whole setting may also be
// one expression that yields the pairs, as an object or as a list. The error
// names the pair whose expression failed.
func Pairs(c Context, setting string, item int) ([]Pair, error) {
	raw := c.Raw(setting)
	_, whole := raw.(string)
	if whole {
		v, err := c.Param(setting, item)
		if err != nil {
			return nil, err
		}
		raw = v
	}
	raw = KeyValueList(raw)
	if raw == nil || raw == "" {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("expected pairs, got %s; %s", kindOf(raw), keyValueShape)
	}
	var out []Pair
	for _, r := range list {
		m, _ := r.(map[string]any)
		name, _ := m["name"].(string)
		if strings.TrimSpace(name) == "" {
			continue
		}
		v := m["value"]
		if s, ok := v.(string); ok && !whole { // what an expression yields is data, not another expression
			var err error
			if v, err = c.Template(s, item); err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
		}
		out = append(out, Pair{Name: name, Value: v})
	}
	return out, nil
}
