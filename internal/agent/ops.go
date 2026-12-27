package agent

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sort"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// Models know many ways of writing a change to a graph and mix them up. What
// can only mean one thing is read as that; the rest is refused with what is
// missing and how it is written, so the model gets it right in the same turn.

// opExample is what an operation looks like, for the errors.
const opExample = `{"op":"add_node","id":"orders","type":"table.query","name":"Read the orders","params":{"table":"orders"}} or {"op":"connect","source":"orders","target":"mail"}`

// opNames are other names of the operations.
var opNames = map[string]string{
	"add": "add_node", "addnode": "add_node", "create_node": "add_node", "createnode": "add_node", "add_step": "add_node", "insert_node": "add_node",
	"update": "update_node", "updatenode": "update_node", "edit_node": "update_node", "set_node": "update_node", "set_params": "update_node", "update_params": "update_node", "replace_node": "update_node", "update_step": "update_node",
	"remove": "remove_node", "removenode": "remove_node", "delete": "remove_node", "delete_node": "remove_node", "deletenode": "remove_node", "remove_step": "remove_node",
	"add_edge": "connect", "add_connection": "connect", "connect_nodes": "connect", "link": "connect",
	"remove_edge": "disconnect", "remove_connection": "disconnect", "delete_edge": "disconnect", "delete_connection": "disconnect", "unlink": "disconnect",
	"add_sticky": "add_note", "note": "add_note", "layout": "arrange",
}

// opFields are other names of the fields, for the operations that have them
// ("" for all).
var opFields = []struct {
	field string
	in    string
	other []string
}{
	{"op", "", []string{"operation", "action"}},
	{"params", "node", []string{"parameters", "param", "settings", "config", "with", "arguments"}},
	{"type", "node", []string{"nodeType", "node_type"}},
	{"name", "node", []string{"label", "title", "displayName"}},
	{"credential", "node", []string{"credentialId", "credential_id"}},
	{"pinnedData", "node", []string{"pinData", "pinned_data"}},
	{"text", "note", []string{"content", "markdown"}},
	{"around", "note", []string{"nodes", "nodeIds"}},
	{"source", "connect", []string{"from", "sourceNode", "source_node", "sourceId"}},
	{"target", "connect", []string{"to", "targetNode", "target_node", "targetId"}},
	{"sourcePort", "connect", []string{"fromPort", "source_port", "sourceOutput", "sourceHandle", "output", "port"}},
	{"targetPort", "connect", []string{"toPort", "target_port", "targetInput", "targetHandle", "input"}},
}

// readOps turns what was sent as "operations" into patch operations.
// problems are the ones that cannot be read.
func readOps(reg *nodes.Registry, g domain.Graph, raw any) (ops []domain.PatchOp, problems []string) {
	if s, ok := raw.(string); ok {
		_ = json.Unmarshal([]byte(s), &raw)
	}
	list, ok := raw.([]any)
	if !ok {
		if one, isOne := raw.(map[string]any); isOne {
			list = []any{one}
		} else {
			return nil, []string{"operations is a list of operations, such as [" + opExample + "]"}
		}
	}
	for i, e := range list {
		if s, isText := e.(string); isText {
			_ = json.Unmarshal([]byte(s), &e)
		}
		m, ok := e.(map[string]any)
		if !ok {
			problems = append(problems, fmt.Sprintf("op %d is %s, not an operation; write an object, such as %s", i, preview(e), opExample))
			continue
		}
		op, bad := readOp(reg, g, m, ops)
		for _, b := range bad {
			problems = append(problems, fmt.Sprintf("op %d: %s", i, b))
		}
		ops = append(ops, op) // kept in place, so the numbers of later messages match
	}
	return ops, problems
}

func readOp(reg *nodes.Registry, g domain.Graph, in map[string]any, before []domain.PatchOp) (op domain.PatchOp, problems []string) {
	m := map[string]any{}
	for k, v := range in {
		m[k] = v
	}
	// {"op": "add_node", "node": {"id": …, "type": …}}
	if inner, ok := m["node"].(map[string]any); ok {
		delete(m, "node")
		for k, v := range inner {
			if _, has := m[k]; !has {
				m[k] = v
			}
		}
	}
	for _, k := range sortedKeys(m) { // {"Name": …}
		for f := range opKeys {
			if _, set := m[f]; !set && !opKeys[k] && strings.EqualFold(f, k) {
				m[f] = m[k]
				delete(m, k)
				break
			}
		}
	}
	name := ""
	for i, f := range opFields {
		if f.in != "" && !strings.HasSuffix(name, f.in) {
			continue
		}
		for _, other := range f.other {
			v, has := m[other]
			if _, set := m[f.field]; !has || set {
				continue
			}
			m[f.field] = v
			delete(m, other)
		}
		if i > 0 {
			continue
		}
		name, _ = m["op"].(string) // the first: the other fields depend on it
		name = strings.TrimSpace(name)
		if to, ok := opNames[strings.ToLower(name)]; ok {
			name = to
		}
		m["op"] = name
	}
	exists := func(ref any) bool {
		s, _ := ref.(string)
		return s != "" && (g.Node(s) != nil || slices.ContainsFunc(before, func(o domain.PatchOp) bool {
			return o.Op == "add_node" && (o.ID == s || o.Name == s)
		}))
	}
	if (name == "update_node" || name == "remove_node") && blankValue(m["id"]) {
		for _, k := range []string{"node", "nodeId", "node_id", "step", "stepId", "target", "source", "name"} {
			if exists(m[k]) {
				m["id"] = m[k]
				delete(m, k)
				break
			}
		}
	}
	if s, ok := m["params"].(string); ok && strings.HasPrefix(strings.TrimSpace(s), "{") {
		var decoded map[string]any
		if json.Unmarshal([]byte(s), &decoded) == nil {
			m["params"] = decoded
		}
	}
	if name == "add_node" || name == "update_node" {
		stepFields(reg, g, m, before)
	}
	coerceOp(m)
	problems = append(problems, unknownFields(reg, g, m, before)...)
	b, _ := json.Marshal(m)
	if err := json.Unmarshal(b, &op); err != nil {
		msg := strings.TrimPrefix(err.Error(), "json: ")
		msg = strings.ReplaceAll(msg, "Go struct field PatchOp.", "")
		msg = strings.ReplaceAll(msg, "Go value of type ", "")
		problems = append(problems, msg)
	}
	op.Op = name
	if name == "" {
		problems = append(problems, `say what to do in "op", such as `+opExample)
	}
	return op, problems
}

// besideFields are what a step has beside its settings; otherFields are those
// of the operations that are not about a step.
var (
	besideFields = []string{"name", "notes", "credential", "disabled", "pinnedData"}
	otherFields  = []string{"text", "color", "width", "height", "around", "source", "sourcePort", "target", "targetPort"}
)

// stepFields puts what an operation says about a step in its place. "params"
// may hold what goes beside them, the step's name ({"id": "mail", "params":
// {"name": "Tell the team"}}) or the whole step once more, its type and its
// settings too; and a setting may be beside "params" under the name of a field
// of another operation ("text"). What the kind of step has a setting for is a
// setting.
func stepFields(reg *nodes.Registry, g domain.Graph, m map[string]any, before []domain.PatchOp) {
	given, _ := m["params"].(map[string]any)
	params := maps.Clone(given)
	if params == nil {
		params = map[string]any{}
	}
	if s, _ := params["type"].(string); blankValue(m["type"]) && m["op"] == "add_node" {
		if _, known := reg.Get(s); known {
			m["type"] = s
		}
	}
	n, known := reg.Get(typeOf(g, m, before))
	if !known {
		return
	}
	d := n.Descriptor()
	own := func(k string) bool {
		return slices.ContainsFunc(d.Params, func(p nodes.ParamSpec) bool { return p.Name == k })
	}
	if params["type"] == d.Type && !own("type") {
		delete(params, "type")
	}
	for _, k := range besideFields {
		v := params[k]
		if v == nil || own(k) { // null removes a key stored there before
			continue
		}
		if blankValue(m[k]) {
			m[k] = v
		}
		delete(params, k)
	}
	for _, k := range []string{"params", "parameters"} {
		inner, ok := params[k].(map[string]any)
		if !ok || own(k) {
			continue
		}
		delete(params, k)
		for name, v := range inner {
			if _, set := params[name]; !set {
				params[name] = v
			}
		}
	}
	for _, k := range otherFields {
		v, set := m[k]
		if _, both := params[k]; !set || both {
			continue
		}
		switch {
		case own(k):
			params[k] = v
		case k == "text" && blankValue(m["name"]):
			m["name"] = v
		default:
			continue
		}
		delete(m, k)
	}
	if given != nil || len(params) > 0 {
		m["params"] = params
	}
}

// typeOf is the kind of step an operation is about: the one it adds, or that
// of the step it changes.
func typeOf(g domain.Graph, m map[string]any, before []domain.PatchOp) string {
	op, _ := m["op"].(string)
	id, _ := m["id"].(string)
	typ, _ := m["type"].(string)
	if op == "update_node" {
		typ, _ = nodes.StepAt(g, append(slices.Clone(before), domain.PatchOp{Op: op, ID: id, Type: typ}), len(before))
	}
	return typ
}

// coerceOp gives the step's own settings the type they have: retryOnFail
// written as true means "try again", numbers and yes/no may come as text.
func coerceOp(m map[string]any) {
	switch v := m["retryOnFail"].(type) {
	case bool:
		m["retryOnFail"] = 0
		if v {
			m["retryOnFail"] = 2
		}
	case string, float64:
		if n, ok := toInt(v); ok {
			m["retryOnFail"] = n
		}
	}
	for _, k := range []string{"continueOnFail", "disabled", "replaceParams"} {
		if s, ok := m[k].(string); ok {
			m[k] = nodes.Truthy(s)
		}
	}
	if one, ok := m["pinnedData"].(map[string]any); ok {
		m["pinnedData"] = []any{one}
	}
	if s, ok := m["around"].(string); ok {
		m["around"] = []any{s}
	}
	if s, ok := m["text"].(string); ok { // of a note
		m["text"] = realBreaks(s)
	}
}

// opKeys are the fields an operation has.
var opKeys = func() map[string]bool {
	keys := map[string]bool{}
	t := reflect.TypeOf(domain.PatchOp{})
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		keys[name] = true
	}
	return keys
}()

// unknownFields finds what an operation has beside its fields: a setting of
// the step written next to "params" goes into them, a comment is let go, and
// the rest is told, because it would be dropped without a word.
func unknownFields(reg *nodes.Registry, g domain.Graph, m map[string]any, before []domain.PatchOp) []string {
	var out []string
	for _, k := range sortedKeys(m) {
		if opKeys[k] {
			continue
		}
		v := m[k]
		delete(m, k)
		switch k {
		case "summary", "description", "comment", "reason", "step", "index":
			continue
		}
		op, _ := m["op"].(string)
		if op == "add_node" || op == "update_node" {
			if n, ok := reg.Get(typeOf(g, m, before)); ok && slices.ContainsFunc(n.Descriptor().Params, func(p nodes.ParamSpec) bool { return p.Name == k }) {
				params, _ := m["params"].(map[string]any)
				if params == nil {
					params = map[string]any{}
					m["params"] = params
				}
				if _, set := params[k]; !set {
					params[k] = v
				}
				continue
			}
			out = append(out, fmt.Sprintf(`%s has no field %q; the settings of a step go inside "params"`, op, k))
			continue
		}
		out = append(out, fmt.Sprintf("%s has no field %q", op, k))
	}
	return out
}

func blankValue(v any) bool {
	s, isText := v.(string)
	return v == nil || isText && strings.TrimSpace(s) == ""
}

func preview(v any) string {
	b, _ := json.Marshal(v)
	return truncate(string(b), 60)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
