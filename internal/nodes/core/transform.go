package core

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// transform returns the data-shaping nodes: lists, groups, duplicates,
// renames, comparisons, dates, crypto, text formats and files. They are the
// building blocks the assistant combines instead of writing Code.
func transform() []nodes.Node {
	return []nodes.Node{
		splitList(), summarize(), dedupe(), renameFields(), compareInputs(), textNode(),
		datetimeNode(), cryptoNode(), jwtNode(),
		htmlNode(), xmlNode(), markdownNode(), csvNode(), jsonNode(),
		fileMake(), fileRead(),
	}
}

// Credentials returns the connection types used by core nodes.
func Credentials() []nodes.CredentialType {
	return []nodes.CredentialType{{
		Name: "secretKey", DisplayName: "Secret key", Icon: "key-round",
		Fields: []nodes.ParamSpec{{Name: "secret", Label: "Secret", Type: nodes.TString, Required: true, Secret: true,
			Description: "Used to sign and verify (HMAC, tokens). Stored encrypted."}},
		Secret: []string{"secret"},
	}}
}

// Shared option lists.
var compareModeOptions = []nodes.Option{
	{Value: "all", Label: "All fields"},
	{Value: "fields", Label: "Only these fields"},
	{Value: "except", Label: "All fields except these"},
}

// rawString is a parameter that is never an expression (field paths).
func rawString(c nodes.Context, name string) string {
	switch v := c.Raw(name).(type) {
	case string:
		return strings.TrimSpace(v)
	case nil:
		return ""
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

// fieldList reads a list of field paths written as "a, b.c" (or a JSON list).
func fieldList(v any) []string {
	var parts []string
	switch x := v.(type) {
	case string:
		parts = strings.Split(x, ",")
	case []any:
		for _, e := range x {
			parts = append(parts, fmt.Sprint(e))
		}
	case []string:
		parts = x
	}
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// deepCopy copies maps and lists so a node never changes its input items.
func deepCopy(v any) any {
	switch x := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, e := range x {
			m[k] = deepCopy(e)
		}
		return m
	case []any:
		l := make([]any, len(x))
		for i, e := range x {
			l[i] = deepCopy(e)
		}
		return l
	}
	return v
}

func copyDeep(it domain.Item) domain.Item { return deepCopy(map[string]any(it)).(map[string]any) }

// DeletePath removes a dotted path and reports whether it existed.
func DeletePath(m map[string]any, path string) bool {
	parts := strings.Split(path, ".")
	cur := m
	for _, p := range parts[:len(parts)-1] {
		next, ok := cur[p].(map[string]any)
		if !ok {
			return false
		}
		cur = next
	}
	last := parts[len(parts)-1]
	_, ok := cur[last]
	delete(cur, last)
	return ok
}

// hasPath tells whether a dotted path exists (even holding null).
func hasPath(m map[string]any, path string) bool {
	parts := strings.Split(path, ".")
	cur := m
	for _, p := range parts[:len(parts)-1] {
		next, ok := cur[p].(map[string]any)
		if !ok {
			return false
		}
		cur = next
	}
	_, ok := cur[parts[len(parts)-1]]
	return ok
}

// normalize turns numbers of any Go type into float64, so values that came
// from JSON, expressions or Go code compare equal.
func normalize(v any) any {
	switch x := v.(type) {
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case int32:
		return float64(x)
	case float32:
		return float64(x)
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, e := range x {
			m[k] = normalize(e)
		}
		return m
	case []any:
		l := make([]any, len(x))
		for i, e := range x {
			l[i] = normalize(e)
		}
		return l
	}
	return v
}

func equalValues(a, b any, loose bool) bool {
	if loose {
		return looseKey(a) == looseKey(b)
	}
	return reflect.DeepEqual(normalize(a), normalize(b))
}

// canonical is a stable text form of a value (map keys sorted).
func canonical(v any) string {
	b, err := json.Marshal(normalize(v))
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// looseKey compares scalars by their text, so 1 and "1" match.
func looseKey(v any) string {
	switch x := normalize(v).(type) {
	case nil:
		return ""
	case string:
		return x
	case float64, bool:
		return fmt.Sprint(x)
	default:
		return canonical(x)
	}
}

// lowerStrings lowercases every string inside a value.
func lowerStrings(v any) any {
	switch x := v.(type) {
	case string:
		return strings.ToLower(x)
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, e := range x {
			m[k] = lowerStrings(e)
		}
		return m
	case []any:
		l := make([]any, len(x))
		for i, e := range x {
			l[i] = lowerStrings(e)
		}
		return l
	}
	return v
}

// flatten lists the leaves of nested objects as dotted paths. Lists are
// leaves: they are compared as a whole.
func flatten(prefix string, v any, out map[string]any) {
	m, ok := v.(map[string]any)
	if !ok || (len(m) == 0 && prefix != "") {
		out[prefix] = v
		return
	}
	for k, e := range m {
		p := k
		if prefix != "" {
			p = prefix + "." + k
		}
		flatten(p, e, out)
	}
}

// selectFields keeps the parts of an item a comparison looks at.
func selectFields(it domain.Item, mode string, fields []string) any {
	switch mode {
	case "fields":
		m := map[string]any{}
		for _, f := range fields {
			m[f] = GetPath(it, f)
		}
		return m
	case "except":
		cp := copyDeep(it)
		for _, f := range fields {
			DeletePath(cp, f)
		}
		return map[string]any(cp)
	}
	return map[string]any(it)
}

// outputName is the output field parameter, or def when it is empty.
func outputName(c nodes.Context, i int, def string) (string, error) {
	s, err := c.String("output", i)
	if err != nil {
		return "", err
	}
	if s = strings.TrimSpace(s); s == "" {
		return def, nil
	}
	return s, nil
}

// itemsOrEmpty runs per item even when a node is first after a trigger
// that gave no items.
func itemsOrEmpty(c nodes.Context) []domain.Item {
	in := c.Input()
	if len(in) == 0 {
		return []domain.Item{{}}
	}
	return in
}

// stringValue reads a value as text for text-processing nodes.
func stringValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	case map[string]any, []any:
		b, _ := json.Marshal(x)
		return string(b)
	}
	return fmt.Sprint(v)
}

func nonNil(items []domain.Item) []domain.Item {
	if items == nil {
		return []domain.Item{}
	}
	return items
}
