package nodes

import "sort"

// KeyValueList returns a key/value parameter in the form the steps read: a
// list of {name, value} pairs. People and models often write one as an
// object ({customer: "{{ $json.name }}"}), in a workflow file as much as in
// a tool call; such an object becomes the list, ordered by name. Anything
// else is returned as it is.
//
// A list whose pairs use "key" instead of "name" ({key: amount, value: 21})
// is read as the same list with "name", since that is the other common way
// of writing a pair.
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

// keyToName returns list with every {key, value} pair written as {name,
// value}; a list that has none is returned as it is.
func keyToName(list []any) []any {
	var out []any
	for i, it := range list {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		k, hasKey := m["key"]
		if _, hasName := m["name"]; !hasKey || hasName {
			continue
		}
		if out == nil {
			out = append([]any(nil), list...)
		}
		p := make(map[string]any, len(m))
		for f, v := range m {
			if f != "key" {
				p[f] = v
			}
		}
		p["name"] = k
		out[i] = p
	}
	if out == nil {
		return list
	}
	return out
}
