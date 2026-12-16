package agent

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// Models often write a key/value parameter as an object ({"dolar": "..."})
// instead of the list of {name, value} pairs the steps read, and write
// expressions without their braces ($json.price). The first is turned into
// the list form; the second is refused with the fix, so the model learns it
// in the same turn instead of storing the text as is.

// bareExpr matches a whole value that is an expression without {{ }}.
var bareExpr = regexp.MustCompile(`^\s*\$(json|node|vars|now|today|execution|workflow|input|h)\b|^\s*\$\(\s*["']`)

// normalizeParams rewrites key/value parameters given as objects into
// lists, using the node type of each operation (from the op, or the node
// already in graph for update_node).
func normalizeParams(reg *nodes.Registry, g domain.Graph, ops []domain.PatchOp) {
	for i := range ops {
		op := &ops[i]
		// A step named after its type id ("http.request") reads badly on
		// the canvas; small models do it often. Use the type's own name.
		if op.Op == "add_node" && (op.Name == "" || op.Name == op.Type) {
			if node, ok := reg.Get(op.Type); ok && node.Descriptor().DisplayName != "" {
				op.Name = node.Descriptor().DisplayName
			}
		}
		if len(op.Params) == 0 {
			continue
		}
		typ := op.Type
		if typ == "" && op.Op == "update_node" {
			if n := g.Node(op.ID); n != nil {
				typ = n.Type
			}
		}
		node, ok := reg.Get(typ)
		if !ok {
			continue
		}
		liftStepSettings(op, node.Descriptor())
		renameFilters(op, node.Descriptor())
		for _, p := range node.Descriptor().Params {
			m, isMap := op.Params[p.Name].(map[string]any)
			if p.Type != nodes.TKeyValue || !isMap {
				continue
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
			op.Params[p.Name] = list
		}
	}
}

// liftStepSettings moves the step's own settings (retries, going on after
// an error) out of its parameters, where models often put them, into the
// operation, unless the step has a parameter of that name.
func liftStepSettings(op *domain.PatchOp, d nodes.Descriptor) {
	own := map[string]bool{}
	for _, p := range d.Params {
		own[p.Name] = true
	}
	for _, k := range []string{"retryOnFail", "retry", "retries"} {
		v, set := op.Params[k]
		if !set || own[k] || v == nil { // null removes a key stored there before
			continue
		}
		delete(op.Params, k)
		if n, ok := toInt(v); ok && op.RetryOnFail == nil {
			op.RetryOnFail = &n
		}
	}
	for _, k := range []string{"continueOnFail", "continue_on_error", "continueOnError"} {
		v, set := op.Params[k]
		if !set || own[k] || v == nil {
			continue
		}
		delete(op.Params, k)
		if op.ContinueOnFail == nil {
			b := nodes.Truthy(v)
			op.ContinueOnFail = &b
		}
	}
}

// renameFilters reads "where", the name models give table conditions, as
// the steps' "filters" parameter.
func renameFilters(op *domain.PatchOp, d nodes.Descriptor) {
	v, set := op.Params["where"]
	if !set || v == nil { // null removes a "where" stored before
		return
	}
	hasFilters := false
	for _, p := range d.Params {
		if p.Name == "where" {
			return
		}
		hasFilters = hasFilters || p.Name == "filters"
	}
	if _, both := op.Params["filters"]; hasFilters && !both {
		op.Params["filters"] = v
		delete(op.Params, "where")
	}
}

func toInt(v any) (int, bool) {
	switch x := v.(type) {
	case float64:
		return int(x), true
	case int:
		return x, true
	case string:
		var n int
		if _, err := fmt.Sscan(x, &n); err == nil {
			return n, true
		}
	}
	return 0, false
}

// unknownParams lists parameters the step does not have, so a typo or an
// invented option is refused instead of stored and silently ignored.
func unknownParams(reg *nodes.Registry, g domain.Graph, ops []domain.PatchOp) []string {
	var out []string
	for i, op := range ops {
		if op.Op != "add_node" && op.Op != "update_node" || len(op.Params) == 0 {
			continue
		}
		typ := op.Type
		if typ == "" {
			if n := g.Node(op.ID); n != nil {
				typ = n.Type
			}
		}
		node, ok := reg.Get(typ)
		if !ok || len(node.Descriptor().Params) == 0 {
			continue
		}
		names := map[string]bool{}
		list := make([]string, 0, len(node.Descriptor().Params))
		for _, p := range node.Descriptor().Params {
			names[p.Name] = true
			list = append(list, p.Name)
		}
		sort.Strings(list)
		keys := make([]string, 0, len(op.Params))
		for k := range op.Params {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if !names[k] && op.Params[k] != nil { // null removes an unknown key: allowed
				out = append(out, fmt.Sprintf("op %d: %s has no parameter %q (it has: %s)", i, typ, k, strings.Join(list, ", ")))
			}
		}
	}
	return out
}

// wholeTableUpdates lists new table.update steps without conditions that do
// not say they mean every row: a forgotten filter would change the whole table.
func wholeTableUpdates(ops []domain.PatchOp) []string {
	var out []string
	for i, op := range ops {
		if op.Op != "add_node" || op.Type != "table.update" {
			continue
		}
		filters, _ := op.Params["filters"].([]any)
		if len(filters) == 0 && !nodes.Truthy(op.Params["all"]) {
			out = append(out, fmt.Sprintf(`op %d: table.update without "filters" changes every row of the table; add a condition (usually the row's id) or set "all": true if that is the intent`, i))
		}
	}
	return out
}

// bareExpressions lists values that look like expressions missing {{ }}.
func bareExpressions(v any, path string, out *[]string) {
	switch x := v.(type) {
	case string:
		if bareExpr.MatchString(x) {
			*out = append(*out, fmt.Sprintf("%s is %q: an expression needs braces, like \"{{ %s }}\"", path, x, x))
		}
	case map[string]any:
		for k, e := range x {
			bareExpressions(e, path+"."+k, out)
		}
	case []any:
		for i, e := range x {
			bareExpressions(e, fmt.Sprintf("%s[%d]", path, i), out)
		}
	}
}
