package nodes

import "sort"

// KeyValueList returns a key/value parameter in the form the steps read: a
// list of {name, value} pairs. People and models often write one as an
// object ({customer: "{{ $json.name }}"}), in a workflow file as much as in
// a tool call; such an object becomes the list, ordered by name. Anything
// else is returned as it is.
func KeyValueList(v any) any {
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
