package agent

import (
	"fmt"
	"regexp"
	"sort"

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
