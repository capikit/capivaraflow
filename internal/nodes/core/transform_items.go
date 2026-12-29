package core

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// splitList turns a list inside each item into one item per element. It
// keeps the published type core.splitOut and extends its parameters.
func splitList() nodes.Node {
	return define(nodes.Descriptor{
		Type: "core.splitOut", DisplayName: "Expand list", Category: "data", Icon: "ungroup", Kind: nodes.KindAction,
		Description: "Turns a list inside an item into separate items, one per element.",
		Params: []nodes.ParamSpec{
			{Name: "field", Label: "List field", Type: nodes.TString, Required: true, NoExpr: true, Placeholder: "body.orders"},
			{Name: "shape", Label: "Each new item holds", Type: nodes.TOptions, Default: "element", NoExpr: true, Options: []nodes.Option{
				{Value: "element", Label: "The element's own fields"},
				{Value: "keep", Label: "The original fields plus the element"},
				{Value: "only", Label: "Only the element, under a name"}}},
			{Name: "elementField", Advanced: true, Label: "Element field name", Type: nodes.TString, NoExpr: true, Placeholder: "same as the list field",
				ShowIf:      map[string][]string{"shape": {"keep", "only"}},
				Description: "Where the element goes. Empty: the list field's own name, so the list is replaced by one element."},
			{Name: "include", Advanced: true, Label: "Keep parent fields under", Type: nodes.TString, NoExpr: true, Placeholder: "parent",
				ShowIf:      map[string][]string{"shape": {"element"}},
				Description: "Optional: copy the original item into this field of each new item."},
			{Name: "indexField", Advanced: true, Label: "Position field", Type: nodes.TString, NoExpr: true, Placeholder: "index",
				Description: "Optional: store the element's position in the list (from 0) in this field."},
			{Name: "keepEmpty", Advanced: true, Label: "Keep items without elements", Type: nodes.TBoolean, Default: false, NoExpr: true,
				Description: "An item whose list is empty or missing passes through once (without the list) instead of disappearing."},
		},
		AgentHints: `Typical after HTTP Request returns {"data":[...]}: {"field":"data"}. shape "element" (default): each element becomes the item (non-object elements become {"value": x}). ` +
			`shape "keep": the item keeps its other fields and the list field holds one element: {"field":"lines","shape":"keep"} turns {"id":1,"lines":[a,b]} into {"id":1,"lines":a} and {"id":1,"lines":b}. ` +
			`shape "only" with elementField "tag": {"tag": element}. indexField adds the position.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		field := rawString(c, "field")
		shape := rawString(c, "shape")
		name := rawString(c, "elementField")
		if name == "" {
			name = field
		}
		include := rawString(c, "include")
		indexField := rawString(c, "indexField")
		keepEmpty, _ := c.Raw("keepEmpty").(bool)
		out := []domain.Item{}
		for _, it := range c.Input() {
			var list []any
			switch v := GetPath(it, field).(type) {
			case []any:
				list = v
			case nil:
			default:
				list = []any{v} // a single value is a list of one
			}
			if len(list) == 0 {
				if keepEmpty {
					cp := copyDeep(it)
					DeletePath(cp, field)
					nodes.From(c, cp, it)
					out = append(out, cp)
				}
				continue
			}
			for idx, e := range list {
				var m domain.Item
				switch shape {
				case "keep":
					m = copyDeep(it)
					DeletePath(m, field)
					SetPath(m, name, deepCopy(e))
				case "only":
					m = domain.Item{}
					SetPath(m, name, deepCopy(e))
				default:
					if obj, ok := e.(map[string]any); ok {
						m = copyDeep(obj)
					} else {
						m = domain.Item{"value": e}
					}
					if include != "" {
						m[include] = it
					}
				}
				if indexField != "" {
					SetPath(m, indexField, idx)
				}
				nodes.From(c, m, it)
				out = append(out, m)
			}
		}
		return nodes.Main(out), nil
	})
}

var aggregateOps = []nodes.Option{
	{Value: "count", Label: "Count"},
	{Value: "countUnique", Label: "Count distinct values"},
	{Value: "sum", Label: "Sum"},
	{Value: "average", Label: "Average"},
	{Value: "min", Label: "Smallest"},
	{Value: "max", Label: "Largest"},
	{Value: "first", Label: "First value"},
	{Value: "last", Label: "Last value"},
	{Value: "concat", Label: "Join as text"},
	{Value: "list", Label: "List of values"},
	{Value: "listUnique", Label: "List of distinct values"},
}

func summarize() nodes.Node {
	return define(nodes.Descriptor{
		Type: "core.summarize", DisplayName: "Group and summarize", Category: "data", Icon: "sigma", Kind: nodes.KindAction,
		Description: "Groups items by fields and computes totals, averages, counts and lists per group: one item out per group.",
		Params: []nodes.ParamSpec{
			{Name: "groupBy", Label: "Group by", Type: nodes.TString, NoExpr: true, Placeholder: "customer.id, status",
				Description: "Fields separated by commas. Empty: all items form one group."},
			{Name: "aggregations", Label: "Calculations", Type: nodes.TCollection, Default: []any{map[string]any{"operation": "count"}}, Fields: []nodes.ParamSpec{
				{Name: "operation", Label: "Calculation", Type: nodes.TOptions, Default: "sum", NoExpr: true, Options: aggregateOps},
				{Name: "field", Label: "Field", Type: nodes.TString, NoExpr: true, Placeholder: "total"},
				{Name: "separator", Label: "Separator", Type: nodes.TString, Default: ", ", NoExpr: true, ShowIf: map[string][]string{"operation": {"concat"}}},
				{Name: "output", Label: "Result field", Type: nodes.TString, NoExpr: true, Placeholder: "automatic (sum_total)"},
			}},
			{Name: "skipEmpty", Advanced: true, Label: "Ignore empty values", Type: nodes.TBoolean, Default: true, NoExpr: true,
				Description: "Null and empty text are left out of every calculation except a count without a field."},
		},
		AgentHints: `One output item per group with the group fields and one field per calculation. Example (sales per customer): ` +
			`{"groupBy":"customer","aggregations":[{"operation":"sum","field":"total","output":"revenue"},{"operation":"count","output":"orders"},{"operation":"max","field":"date","output":"lastOrder"}]}. ` +
			`Operations: count (no field: counts items), countUnique, sum, average, min, max, first, last, concat (separator), list, listUnique. ` +
			`Default result field names are <operation>_<field> (dots become _), or "count". Groups come out in order of first appearance.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		groupBy := fieldList(c.Raw("groupBy"))
		aggs := listParam(c, "aggregations")
		skipEmpty := true
		if b, ok := c.Raw("skipEmpty").(bool); ok {
			skipEmpty = b
		}
		type group struct {
			keys  []any
			items []domain.Item
		}
		var order []string
		groups := map[string]*group{}
		for _, it := range c.Input() {
			keys := make([]any, len(groupBy))
			for i, f := range groupBy {
				keys[i] = GetPath(it, f)
			}
			k := canonical(keys)
			g, ok := groups[k]
			if !ok {
				g = &group{keys: keys}
				groups[k] = g
				order = append(order, k)
			}
			g.items = append(g.items, it)
		}
		if len(groupBy) == 0 && len(order) == 0 {
			groups[""] = &group{}
			order = append(order, "")
		}
		out := make([]domain.Item, 0, len(order))
		for _, k := range order {
			g := groups[k]
			m := domain.Item{}
			for i, f := range groupBy {
				SetPath(m, f, g.keys[i])
			}
			for _, a := range aggs {
				op, _ := a["operation"].(string)
				if op == "" {
					op = "sum"
				}
				field, _ := a["field"].(string)
				field = strings.TrimSpace(field)
				name, _ := a["output"].(string)
				if name = strings.TrimSpace(name); name == "" {
					name = op
					if field != "" {
						name = op + "_" + strings.ReplaceAll(field, ".", "_")
					}
				}
				sep, ok := a["separator"].(string)
				if !ok {
					sep = ", "
				}
				v, err := aggregate(op, field, sep, skipEmpty, g.items)
				if err != nil {
					return nil, err
				}
				SetPath(m, name, v)
			}
			nodes.From(c, m, g.items...)
			out = append(out, m)
		}
		return nodes.Main(out), nil
	})
}

func isEmptyValue(v any) bool {
	if v == nil {
		return true
	}
	s, ok := v.(string)
	return ok && s == ""
}

func aggregate(op, field, sep string, skipEmpty bool, items []domain.Item) (any, error) {
	if op == "count" && field == "" {
		return len(items), nil
	}
	if field == "" {
		return nil, fmt.Errorf("calculation %q needs a field", op)
	}
	var vals []any
	for _, it := range items {
		v := GetPath(it, field)
		if skipEmpty && isEmptyValue(v) {
			continue
		}
		vals = append(vals, v)
	}
	switch op {
	case "count":
		return len(vals), nil
	case "countUnique", "listUnique":
		seen := map[string]bool{}
		uniq := []any{}
		for _, v := range vals {
			k := canonical(v)
			if !seen[k] {
				seen[k] = true
				uniq = append(uniq, v)
			}
		}
		if op == "countUnique" {
			return len(uniq), nil
		}
		return uniq, nil
	case "sum", "average":
		sum := 0.0
		for _, v := range vals {
			f, ok := toFloat(v)
			if !ok {
				if v == nil {
					continue
				}
				return nil, fmt.Errorf("%s of %s: %q is not a number", op, field, stringValue(v))
			}
			sum += f
		}
		if op == "average" {
			if len(vals) == 0 {
				return nil, nil
			}
			return sum / float64(len(vals)), nil
		}
		return sum, nil
	case "min", "max":
		var best any
		for _, v := range vals {
			if v == nil {
				continue
			}
			if best == nil {
				best = v
				continue
			}
			r := compare(v, best)
			if (op == "min" && r < 0) || (op == "max" && r > 0) {
				best = v
			}
		}
		return best, nil
	case "first":
		if len(vals) == 0 {
			return nil, nil
		}
		return vals[0], nil
	case "last":
		if len(vals) == 0 {
			return nil, nil
		}
		return vals[len(vals)-1], nil
	case "concat":
		parts := make([]string, len(vals))
		for i, v := range vals {
			parts[i] = stringValue(v)
		}
		return strings.Join(parts, sep), nil
	case "list":
		if vals == nil {
			vals = []any{}
		}
		return vals, nil
	}
	return nil, fmt.Errorf("unknown calculation %q", op)
}

func dedupe() nodes.Node {
	return define(nodes.Descriptor{
		Type: "core.dedupe", DisplayName: "Remove duplicates", Category: "data", Icon: "copy-minus", Kind: nodes.KindAction,
		Description: "Keeps one item of each set of items that are the same, compared on all fields or on chosen ones.",
		Outputs:     []string{"main", "duplicates"},
		Params: []nodes.ParamSpec{
			{Name: "compare", Label: "Compare", Type: nodes.TOptions, Default: "all", NoExpr: true, Options: compareModeOptions},
			{Name: "fields", Label: "Fields", Type: nodes.TString, NoExpr: true, Placeholder: "email, address.city",
				ShowIf: map[string][]string{"compare": {"fields", "except"}}, Description: "Separated by commas; dot paths allowed."},
			{Name: "keep", Advanced: true, Label: "Keep", Type: nodes.TOptions, Default: "first", NoExpr: true, Options: []nodes.Option{
				{Value: "first", Label: "The first one seen"}, {Value: "last", Label: "The last one seen"}}},
			{Name: "ignoreCase", Advanced: true, Label: "Ignore upper and lower case", Type: nodes.TBoolean, Default: false, NoExpr: true},
		},
		AgentHints: `Example (one contact per e-mail): {"compare":"fields","fields":"email","ignoreCase":true}. ` +
			`compare "except" with fields "id, createdAt" treats items as equal when everything but those fields matches. ` +
			`Kept items go to "main" in their original order; the removed ones go to the "duplicates" output (optional to connect).`,
	}, func(c nodes.Context) (nodes.Result, error) {
		mode := rawString(c, "compare")
		fields := fieldList(c.Raw("fields"))
		if mode != "all" && mode != "" && len(fields) == 0 {
			return nil, fmt.Errorf("choose the fields to compare")
		}
		keepLast := rawString(c, "keep") == "last"
		ignoreCase, _ := c.Raw("ignoreCase").(bool)
		in := c.Input()
		keys := make([]string, len(in))
		chosen := map[string]int{}
		for i, it := range in {
			v := selectFields(it, mode, fields)
			if ignoreCase {
				v = lowerStrings(v)
			}
			keys[i] = canonical(v)
			if _, seen := chosen[keys[i]]; !seen || keepLast {
				chosen[keys[i]] = i
			}
		}
		res := nodes.Result{"main": {}, "duplicates": {}}
		for i, it := range in {
			if chosen[keys[i]] == i {
				res["main"] = append(res["main"], it)
			} else {
				res["duplicates"] = append(res["duplicates"], it)
			}
		}
		return res, nil
	})
}

func renameFields() nodes.Node {
	return define(nodes.Descriptor{
		Type: "core.rename", DisplayName: "Rename fields", Category: "data", Icon: "replace", Kind: nodes.KindAction,
		Description: "Renames or moves fields of each item, by name or by a pattern.",
		Params: []nodes.ParamSpec{
			{Name: "renames", Label: "Renames", Type: nodes.TCollection, Fields: []nodes.ParamSpec{
				{Name: "from", Label: "Current name", Type: nodes.TString, NoExpr: true, Placeholder: "customer_name"},
				{Name: "to", Label: "New name", Type: nodes.TString, NoExpr: true, Placeholder: "customer.name"},
			}, Description: "Dot paths move a field into or out of an object."},
			{Name: "useRegex", Advanced: true, Label: "Also rename by pattern", Type: nodes.TBoolean, Default: false, NoExpr: true},
			{Name: "pattern", Advanced: true, Label: "Pattern (regular expression)", Type: nodes.TString, NoExpr: true, Placeholder: "^col_(.*)$",
				ShowIf: map[string][]string{"useRegex": {"true"}}},
			{Name: "replacement", Advanced: true, Label: "Replace with", Type: nodes.TString, NoExpr: true, Placeholder: "$1",
				ShowIf: map[string][]string{"useRegex": {"true"}}, Description: "$1, $2… insert the pattern's groups."},
			{Name: "deep", Advanced: true, Label: "Rename inside nested objects too", Type: nodes.TBoolean, Default: false, NoExpr: true,
				ShowIf: map[string][]string{"useRegex": {"true"}}},
		},
		AgentHints: `Example: {"renames":[{"from":"first_name","to":"firstName"},{"from":"addr.zip","to":"zipCode"}]}. ` +
			`Pattern rename (field names only, applied after the list): {"useRegex":true,"pattern":"^data_","replacement":""} drops a prefix. A missing source field is skipped; an existing target is overwritten.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		renames := listParam(c, "renames")
		useRegex, _ := c.Raw("useRegex").(bool)
		deep, _ := c.Raw("deep").(bool)
		var re *regexp.Regexp
		if useRegex {
			pattern := rawString(c, "pattern")
			if pattern == "" {
				return nil, fmt.Errorf("pattern is empty")
			}
			var err error
			if re, err = regexp.Compile(pattern); err != nil {
				return nil, fmt.Errorf("pattern: %w", err)
			}
		}
		replacement, _ := c.Raw("replacement").(string)
		out := make([]domain.Item, 0, len(c.Input()))
		for _, it := range c.Input() {
			m := copyDeep(it)
			for _, r := range renames {
				from, _ := r["from"].(string)
				to, _ := r["to"].(string)
				from, to = strings.TrimSpace(from), strings.TrimSpace(to)
				if from == "" || to == "" || from == to || !hasPath(m, from) {
					continue
				}
				v := GetPath(m, from)
				DeletePath(m, from)
				SetPath(m, to, v)
			}
			if re != nil {
				m = renameKeys(m, re, replacement, deep)
			}
			out = append(out, m)
		}
		return nodes.Main(out), nil
	})
}

func renameKeys(m map[string]any, re *regexp.Regexp, repl string, deep bool) map[string]any {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys) // deterministic when two names collide
	out := make(map[string]any, len(m))
	for _, k := range keys {
		v := m[k]
		if deep {
			v = renameDeep(v, re, repl)
		}
		nk := k
		if re.MatchString(k) {
			nk = re.ReplaceAllString(k, repl)
		}
		if nk == "" {
			nk = k
		}
		out[nk] = v
	}
	return out
}

func renameDeep(v any, re *regexp.Regexp, repl string) any {
	switch x := v.(type) {
	case map[string]any:
		return renameKeys(x, re, repl, true)
	case []any:
		for i, e := range x {
			x[i] = renameDeep(e, re, repl)
		}
	}
	return v
}

func compareInputs() nodes.Node {
	return define(nodes.Descriptor{
		Type: "core.compare", DisplayName: "Compare lists", Category: "data", Icon: "git-compare", Kind: nodes.KindLogic,
		Description: "Matches the items of inputs A and B by key fields and sorts them into: only in A, only in B, the same, and different.",
		Inputs:      []string{"a", "b"},
		Outputs:     []string{"onlyA", "onlyB", "same", "different"},
		Params: []nodes.ParamSpec{
			{Name: "keyA", Label: "Key fields in A", Type: nodes.TString, Required: true, NoExpr: true, Placeholder: "id",
				Description: "Separated by commas. Items with the same key values are compared."},
			{Name: "keyB", Label: "Key fields in B", Type: nodes.TString, NoExpr: true, Placeholder: "same as A"},
			{Name: "compare", Label: "Compare", Type: nodes.TOptions, Default: "all", NoExpr: true, Options: compareModeOptions},
			{Name: "fields", Label: "Fields", Type: nodes.TString, NoExpr: true, Placeholder: "price, stock",
				ShowIf: map[string][]string{"compare": {"fields", "except"}}},
			{Name: "looseTypes", Advanced: true, Label: "Treat 1 and \"1\" as equal", Type: nodes.TBoolean, Default: false, NoExpr: true},
			{Name: "different", Advanced: true, Label: "For different items output", Type: nodes.TOptions, Default: "both", NoExpr: true, Options: []nodes.Option{
				{Value: "both", Label: "A and B side by side"},
				{Value: "a", Label: "The item from A"},
				{Value: "b", Label: "The item from B"}}},
		},
		AgentHints: `Sync helper: connect the source list to targetPort "a" and the current list to targetPort "b"; then onlyA = create, different = update, onlyB = delete. ` +
			`Example: {"keyA":"sku","compare":"except","fields":"updatedAt"}. Output ports: "onlyA", "onlyB", "same" (item from A), "different". ` +
			`"different" items (mode both) are {<keys>, "a": {...}, "b": {...}, "changed": ["price","address.city"]}; modes a/b output that item plus "changed". Nested objects are compared field by field (dot paths); lists as a whole.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		keyA := fieldList(c.Raw("keyA"))
		keyB := fieldList(c.Raw("keyB"))
		if len(keyA) == 0 {
			return nil, fmt.Errorf("key fields in A are required")
		}
		if len(keyB) == 0 {
			keyB = keyA
		}
		if len(keyA) != len(keyB) {
			return nil, fmt.Errorf("A has %d key fields and B has %d: give the same number", len(keyA), len(keyB))
		}
		mode := rawString(c, "compare")
		fields := fieldList(c.Raw("fields"))
		loose, _ := c.Raw("looseTypes").(bool)
		diffOut := rawString(c, "different")
		in := c.Inputs()
		a, b := in["a"], in["b"]
		keyOf := func(it domain.Item, keys []string) string {
			vals := make([]any, len(keys))
			for i, k := range keys {
				vals[i] = GetPath(it, k)
				if loose {
					vals[i] = looseKey(vals[i])
				}
			}
			return canonical(vals)
		}
		pending := map[string][]int{}
		for j, it := range b {
			k := keyOf(it, keyB)
			pending[k] = append(pending[k], j)
		}
		used := make([]bool, len(b))
		res := nodes.Result{"onlyA": {}, "onlyB": {}, "same": {}, "different": {}}
		for _, ia := range a {
			k := keyOf(ia, keyA)
			q := pending[k]
			if len(q) == 0 {
				res["onlyA"] = append(res["onlyA"], ia)
				continue
			}
			j := q[0]
			pending[k] = q[1:]
			used[j] = true
			ib := b[j]
			changed := diffFields(ia, ib, mode, fields, loose)
			if len(changed) == 0 {
				res["same"] = append(res["same"], ia)
				continue
			}
			var m domain.Item
			switch diffOut {
			case "a":
				m = copyDeep(ia)
				m["changed"] = changed
			case "b":
				m = copyDeep(ib)
				m["changed"] = changed
			default:
				m = domain.Item{}
				for _, kf := range keyA {
					SetPath(m, kf, GetPath(ia, kf))
				}
				m["a"], m["b"], m["changed"] = ia, ib, changed
			}
			nodes.From(c, m, ia, ib)
			res["different"] = append(res["different"], m)
		}
		for j, ib := range b {
			if !used[j] {
				res["onlyB"] = append(res["onlyB"], ib)
			}
		}
		return res, nil
	})
}

// diffFields lists the dotted paths whose values differ between two items.
func diffFields(a, b domain.Item, mode string, fields []string, loose bool) []any {
	changed := []any{}
	if mode == "fields" {
		for _, f := range fields {
			if !equalValues(GetPath(a, f), GetPath(b, f), loose) {
				changed = append(changed, f)
			}
		}
		return changed
	}
	fa, fb := map[string]any{}, map[string]any{}
	flatten("", selectFields(a, mode, fields), fa)
	flatten("", selectFields(b, mode, fields), fb)
	paths := map[string]bool{}
	for p := range fa {
		paths[p] = true
	}
	for p := range fb {
		paths[p] = true
	}
	sorted := make([]string, 0, len(paths))
	for p := range paths {
		sorted = append(sorted, p)
	}
	sort.Strings(sorted)
	for _, p := range sorted {
		if !equalValues(fa[p], fb[p], loose) {
			changed = append(changed, p)
		}
	}
	return changed
}

// round keeps results readable when a float is really an integer.
func round(f float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(f*p) / p
}
