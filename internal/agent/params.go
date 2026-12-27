package agent

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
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

// normalizeParams repairs the settings of the steps a patch adds or updates,
// in place, with the node type of each operation (from the op, or the node
// already in graph for update_node): what was written in another tool's form,
// or by another name, and can only mean one thing. expr checks an expression.
func normalizeParams(reg *nodes.Registry, g domain.Graph, ops []domain.PatchOp, expr func(string) error) {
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
		typ, stored := nodes.StepAt(g, ops, i)
		node, ok := reg.Get(typ)
		if !ok {
			continue
		}
		d := node.Descriptor()
		liftStepSettings(op, d)
		renameFilters(op, d)
		renameSettings(op.Params, d, stored)
		for _, p := range d.Params {
			v, set := op.Params[p.Name]
			if !set {
				continue
			}
			if p.Type != nodes.TCode {
				v = cleanValue(v, expr)
			}
			switch p.Type {
			case nodes.TKeyValue:
				v = nodes.KeyValueList(pairsOf(p.Name, asRows(v)))
			case nodes.TOptions:
				v = chooseOption(p, v)
			case nodes.TCollection:
				v = proseRows(p, chooseOption(p, asRows(onlyList(v))))
			case nodes.TString:
				v = prose(p, v)
			}
			op.Params[p.Name] = v
		}
	}
}

// cleanValue takes the wrapping other tools put around a value off it: an
// "=" before an expression ("={{ $json.id }}"), a chosen item as an object
// ({"mode": "list", "value": "orders"}), and quotes escaped once more than
// needed inside an expression, when it only parses without that.
func cleanValue(v any, expr func(string) error) any {
	switch x := v.(type) {
	case string:
		if t := strings.TrimSpace(x); strings.HasPrefix(t, "={{") {
			x = t[1:]
		}
		if strings.Contains(x, "{{") && strings.Contains(x, `\"`) && expr != nil && expr(x) != nil {
			if plain := strings.ReplaceAll(x, `\"`, `"`); expr(plain) == nil {
				x = plain
			}
		}
		return x
	case map[string]any:
		if inner, ok := x["value"]; ok && x["__rl"] != nil {
			return cleanValue(inner, expr)
		}
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = cleanValue(e, expr)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = cleanValue(e, expr)
		}
		return out
	}
	return v
}

// asRows reads a list written as text, or one whose objects are texts
// (["{\"label\": …}"]).
func asRows(v any) any {
	if s, ok := v.(string); ok && strings.HasPrefix(strings.TrimSpace(s), "[") {
		var list []any
		if json.Unmarshal([]byte(s), &list) != nil {
			return v
		}
		v = list
	}
	list, ok := v.([]any)
	if !ok {
		return v
	}
	out := slices.Clone(list)
	for i, e := range list {
		var row map[string]any
		if s, isText := e.(string); isText && strings.HasPrefix(strings.TrimSpace(s), "{") && json.Unmarshal([]byte(s), &row) == nil {
			out[i] = row
		}
	}
	return out
}

// proseSettings are the settings that hold words for people, where \n written
// as two characters is a line break. In a file, a key or a command it may be
// what was meant.
var proseSettings = []string{"text", "message", "description", "instructions", "prompt", "system", "html", "options", "caption"}

// prose mends the line breaks of a text for people that were escaped twice,
// and gives a setting with one thing per line its lines when they came as a
// list. What is inside {{ }} is code, where \n is right.
func prose(p nodes.ParamSpec, v any) any {
	if p.Type != nodes.TString || !p.Multiline || !slices.Contains(proseSettings, p.Name) {
		return v
	}
	if list, ok := v.([]any); ok {
		lines := make([]string, 0, len(list))
		for _, e := range list {
			lines = append(lines, fmt.Sprint(e))
		}
		return strings.Join(lines, "\n")
	}
	s, ok := v.(string)
	if t := strings.TrimSpace(s); !ok || strings.Contains(s, "\n") || strings.HasPrefix(t, "[") || strings.HasPrefix(t, "{") && !strings.HasPrefix(t, "{{") {
		return v // it has its breaks, or it is data
	}
	var b strings.Builder
	for {
		from := strings.Index(s, "{{")
		if from < 0 {
			break
		}
		n := strings.Index(s[from:], "}}")
		if n < 0 {
			break
		}
		b.WriteString(realBreaks(s[:from]))
		b.WriteString(s[from : from+n+2])
		s = s[from+n+2:]
	}
	return b.String() + realBreaks(s)
}

// proseRows does the same inside the rows of a list.
func proseRows(p nodes.ParamSpec, v any) any {
	list, _ := v.([]any)
	for _, e := range list {
		row, _ := e.(map[string]any)
		for _, f := range p.Fields {
			if x, set := row[f.Name]; set {
				row[f.Name] = prose(f, x)
			}
		}
	}
	return v
}

// onlyList takes a list out of an object that has nothing else:
// {"filters": [{…}]} for the filters of a step.
func onlyList(v any) any {
	if m, ok := v.(map[string]any); ok && len(m) == 1 {
		for _, inner := range m {
			if list, isList := inner.([]any); isList {
				return list
			}
		}
	}
	return v
}

// pairsOf finds the pairs in {"mappingMode": …, "value": {…}}: with no value,
// or with every field mapped on its own, there are none (which means every
// field of the item). A list of pairs alone under the setting's own name, or
// under another it goes by, is those pairs, not a field with a list in it:
// {"fields": {"fields": [{name, value}]}}.
func pairsOf(setting string, v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	if _, has := m["mappingMode"]; !has {
		for k, inner := range m {
			if list, isList := inner.([]any); isList && len(m) == 1 && len(pairNames(list)) == len(list) &&
				(k == setting || k == "pairs" || slices.Contains(settingNames[nodes.TKeyValue], k)) {
				return list
			}
		}
		return v
	}
	if inner := m["value"]; inner != nil {
		return inner
	}
	return []any{}
}

// settingNames are other names of a kind of setting, in steps that have one
// setting of that kind only.
var settingNames = map[nodes.ParamType][]string{
	nodes.TCode:     {"js", "jsCode", "javascript", "script", "pythonCode", "source", "functionCode"},
	nodes.TTable:    {"tableName", "table_name", "tableId"},
	nodes.TKeyValue: {"columns", "fields", "assignments", "data", "row", "record", "set", "values"},
}

// renameSettings gives a setting written by another name its own, when the
// step has no setting of that name and only one it can be.
func renameSettings(params map[string]any, d nodes.Descriptor, stored map[string]any) {
	own := map[string]bool{}
	kind := map[nodes.ParamType][]string{}
	for _, p := range d.Params {
		own[p.Name] = true
		kind[p.Type] = append(kind[p.Type], p.Name)
	}
	for t, names := range settingNames {
		if len(kind[t]) != 1 {
			continue
		}
		to := kind[t][0]
		for _, k := range names {
			v, written := params[k]
			if _, set := params[to]; !written || own[k] || set || v == nil || stored[k] != nil {
				continue
			}
			params[to] = v
			delete(params, k)
		}
	}
	// "keyColumns" for "key", "cronExpression" for "cron", "bodyJson" for
	// "json": a longer name built on the setting's own.
	for _, k := range sortedKeys(params) {
		if own[k] || params[k] == nil || stored[k] != nil {
			continue
		}
		to := ""
		for _, p := range d.Params {
			if _, set := params[p.Name]; set || !extends(k, p.Name) || !fits(p, params[k]) {
				continue
			}
			if to != "" {
				to = "" // it could be two
				break
			}
			to = p.Name
		}
		if to != "" {
			params[to] = params[k]
			delete(params, k)
		}
	}
	// ["a", "b"] for a text setting that takes "a, b".
	for _, p := range d.Params {
		list, ok := params[p.Name].([]any)
		if !ok || p.Type != nodes.TString || p.Multiline {
			continue
		}
		words := make([]string, 0, len(list))
		for _, e := range list {
			if s, ok := e.(string); ok && !strings.Contains(s, ",") {
				words = append(words, s)
			}
		}
		if len(words) == len(list) {
			params[p.Name] = strings.Join(words, ", ")
		}
	}
}

// extends reports whether a name is another with a word before or after it.
func extends(long, short string) bool {
	if len(long) <= len(short) || len(short) < 3 {
		return false
	}
	if rest, ok := strings.CutPrefix(long, short); ok {
		return rest[0] == '_' || rest[0] >= 'A' && rest[0] <= 'Z'
	}
	return strings.HasSuffix(long, "_"+short) || strings.HasSuffix(long, strings.ToUpper(short[:1])+short[1:])
}

// fits reports whether a value can be one of a setting.
func fits(p nodes.ParamSpec, v any) bool {
	if s, ok := v.(string); ok && strings.Contains(s, "{{") {
		return !p.NoExpr
	}
	switch p.Type {
	case nodes.TNumber:
		_, num := v.(float64)
		return num
	case nodes.TBoolean:
		_, yes := v.(bool)
		return yes
	case nodes.TOptions:
		s, _ := chooseOption(p, v).(string)
		return slices.ContainsFunc(p.Options, func(o nodes.Option) bool { return o.Value == s })
	case nodes.TCollection:
		_, list := v.([]any)
		return list
	case nodes.TKeyValue:
		_, text := v.(string)
		return !text
	case nodes.TJSON:
		return true
	}
	_, isMap := v.(map[string]any)
	return !isMap
}

// conditions are other ways of writing the conditions of a filter.
var conditions = map[string]string{
	"=": "eq", "==": "eq", "===": "eq", "is": "eq", "equal": "eq", "equals": "eq",
	"!=": "ne", "<>": "ne", "!==": "ne", "neq": "ne", "notequals": "ne", "not_equals": "ne", "isnot": "ne",
	">": "gt", "greaterthan": "gt", "greater_than": "gt", "larger": "gt", "after": "gt",
	">=": "gte", "ge": "gte", "greaterthanorequal": "gte", "larger_equal": "gte",
	"<": "lt", "lessthan": "lt", "less_than": "lt", "smaller": "lt", "before": "lt",
	"<=": "lte", "le": "lte", "lessthanorequal": "lte", "smaller_equal": "lte",
	"like": "contains", "ilike": "contains", "includes": "contains", "starts_with": "startsWith", "startswith": "startsWith",
	"isempty": "empty", "is_empty": "empty", "isnull": "empty", "null": "empty",
	"isnotempty": "notEmpty", "is_not_empty": "notEmpty", "not_empty": "notEmpty", "exists": "notEmpty", "notnull": "notEmpty",
}

// chooseOption reads a choice written in another case or by its label as the
// choice it is, also inside the rows of a list.
func chooseOption(p nodes.ParamSpec, v any) any {
	if p.Type == nodes.TCollection {
		list, ok := v.([]any)
		if !ok {
			return v
		}
		for _, e := range list {
			row, ok := e.(map[string]any)
			if !ok {
				continue
			}
			for _, f := range p.Fields {
				if x, set := row[f.Name]; set && f.Type == nodes.TOptions {
					row[f.Name] = chooseOption(f, x)
				}
			}
		}
		return v
	}
	s, ok := v.(string)
	if !ok {
		return v
	}
	s = strings.TrimSpace(s)
	for _, o := range p.Options {
		if o.Value == s {
			return s
		}
	}
	other := conditions[strings.ToLower(s)]
	for _, o := range p.Options {
		if strings.EqualFold(o.Value, s) || strings.EqualFold(o.Label, s) || o.Value == other {
			return o.Value
		}
	}
	return v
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

// patchProblems lists what a patch asks for that its steps would not do:
// settings they do not have, values that are none of the choices, settings
// that do nothing under the choice made, pairs and code that cannot be read.
// Stored as they are, they would be ignored without a word. types are the
// step types they are about; workflow finds a workflow by its name or id.
func patchProblems(reg *nodes.Registry, g domain.Graph, ops []domain.PatchOp, workflow func(ref string) (string, error)) (out, types []string) {
	idle := reg.Imply(g, ops, func(ref string) string {
		id, err := workflow(ref)
		if err != nil {
			out = append(out, err.Error()+" (list_workflows has them)")
			return ref
		}
		return id
	})
	for i, op := range ops {
		if op.Op != "add_node" && op.Op != "update_node" || len(op.Params) == 0 {
			continue
		}
		typ, stored := nodes.StepAt(g, ops, i)
		node, ok := reg.Get(typ)
		if !ok || len(node.Descriptor().Params) == 0 {
			continue
		}
		d := node.Descriptor()
		was := len(out)
		names := map[string]bool{}
		list := make([]string, 0, len(d.Params))
		given := d
		given.Params = nil // the settings this operation gives
		all := map[string]any{}
		for k, v := range stored {
			all[k] = v
		}
		for _, p := range d.Params {
			names[p.Name] = true
			list = append(list, p.Name)
			if v, set := op.Params[p.Name]; set {
				all[p.Name] = v
				given.Params = append(given.Params, p)
			}
		}
		sort.Strings(list)
		for _, k := range sortedKeys(op.Params) {
			if !names[k] && op.Params[k] != nil { // null removes an unknown key: allowed
				out = append(out, fmt.Sprintf("op %d: %s has no parameter %q (it has: %s)", i, typ, k, strings.Join(list, ", ")))
			}
		}
		for _, left := range idle[i] {
			out = append(out, fmt.Sprintf("op %d: %s: %s", i, typ, left))
		}
		for _, msg := range append(nodes.CheckOptions(given, all), nodes.CheckParams(given, all)...) {
			out = append(out, fmt.Sprintf("op %d: %s: %s", i, typ, msg))
		}
		if len(out) > was && !slices.Contains(types, typ) {
			types = append(types, typ)
		}
	}
	return out, types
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
