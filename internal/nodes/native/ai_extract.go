package native

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// extractField is one value the extract step looks for.
type extractField struct {
	name, typ, description string
	required               bool
	// schema describes an object (or each object of a list) as JSON Schema.
	schema map[string]any
}

func aiExtract() nodes.Node {
	return define(nodes.Descriptor{
		Type: "ai.extract", DisplayName: "AI: pull out information", Category: "ai", Icon: "list-filter", Risk: nodes.RiskRead,
		Description: "Has a model read each item's text and fill in the fields you list, as structured data.",
		Params: append([]nodes.ParamSpec{
			{Name: "text", Label: "Text", Type: nodes.TString, Required: true, Multiline: true, Default: "{{ $json.text }}"},
			{Name: "fields", Label: "Fields", Type: nodes.TCollection, Required: true, Fields: []nodes.ParamSpec{
				{Name: "name", Label: "Name", Type: nodes.TString, NoExpr: true, Required: true},
				{Name: "type", Label: "Type", Type: nodes.TOptions, Default: "string", NoExpr: true, Options: []nodes.Option{
					{Value: "string", Label: "Text"}, {Value: "number", Label: "Number"}, {Value: "boolean", Label: "Yes or no"},
					{Value: "date", Label: "Date"}, {Value: "list", Label: "List of texts"},
					{Value: "object", Label: "Object"}, {Value: "objects", Label: "List of objects"}}},
				{Name: "description", Label: "What it is", Type: nodes.TString, NoExpr: true},
				{Name: "schema", Label: "Shape (JSON Schema)", Type: nodes.TJSON, NoExpr: true, ShowIf: map[string][]string{"type": {"object", "objects"}},
					Description: `The keys of the object, e.g. {"type":"object","properties":{"name":{"type":"string"}},"required":["name"]}. For a list of objects, the shape of each one.`},
				{Name: "required", Label: "Required", Type: nodes.TBoolean, Default: false, NoExpr: true},
			}},
			{Name: "instructions", Label: "Extra instructions", Type: nodes.TString, Multiline: true, NoExpr: true},
			{Name: "field", Advanced: true, Label: "Output field", Type: nodes.TString, Default: "data", NoExpr: true,
				Description: "Where the values are written. Empty writes them at the top of the item."},
			{Name: "maxChars", Advanced: true, Label: "Longest text (characters)", Type: nodes.TNumber, Default: 12000, NoExpr: true,
				Description: "Longer texts are cut, so the prompt fits small context windows."},
		}, append(aiModelParams(0), concurrencyParam())...),
		AgentHints: `Adds an object under "field" (default "data") with one key per field. Types: string, number, boolean, date (written as YYYY-MM-DD), list (list of strings), object and objects (an object, or a list of objects, shaped by the field's "schema", a JSON Schema of one object; keys left out of its "required" may be null). Values not found in the text are null; a required field the model still leaves empty after one retry stays null and its name is listed in "<field>Missing". The answer is constrained by a JSON schema when the provider supports it (llama.cpp, OpenAI, Anthropic) and validated and corrected otherwise, so it works with small local models. Example: {"text":"{{ $json.email }}","fields":[{"name":"customer","type":"string","description":"person or company name","required":true},{"name":"amount","type":"number","description":"total in the invoice"},{"name":"due","type":"date"},{"name":"items","type":"list"}]}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		call, err := newAICaller(c)
		if err != nil {
			return nil, err
		}
		fields, err := extractFields(c)
		if err != nil {
			return nil, err
		}
		extra, _ := c.String("instructions", 0)
		field, _ := c.String("field", 0)
		maxChars := intParam(c, "maxChars", 12000)
		system := extractPrompt(fields, extra)
		schema := extractSchema(fields)
		out, err := perItem(c, intParam(c, "concurrency", 1), func(i int, it domain.Item) ([]domain.Item, error) {
			text, err := c.String("text", i)
			if err != nil {
				return nil, err
			}
			var missing []string
			var values map[string]any
			if strings.TrimSpace(text) == "" {
				values = map[string]any{}
				for _, f := range fields {
					values[f.name] = nil
				}
			} else {
				v, err := call.json(system, clip(text, maxChars), schema, func(v any, _ string, final bool) (any, error) {
					obj, miss, err := checkExtract(v, fields, final)
					missing = miss
					return obj, err
				})
				if err != nil {
					return nil, err
				}
				values = v.(map[string]any)
			}
			for _, f := range fields {
				if f.required && values[f.name] == nil && !contains(missing, f.name) {
					missing = append(missing, f.name)
				}
			}
			res := copyItem(it)
			if field == "" {
				for k, v := range values {
					res[k] = v
				}
			} else {
				res[field] = values
			}
			if len(missing) > 0 {
				key := field + "Missing"
				if field == "" {
					key = "missing"
				}
				res[key] = missing
			}
			return []domain.Item{res}, nil
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func extractFields(c nodes.Context) ([]extractField, error) {
	list, err := collection(c, "fields", 0)
	if err != nil {
		return nil, err
	}
	var out []extractField
	seen := map[string]bool{}
	for _, m := range list {
		f := extractField{name: str(m["name"]), typ: str(m["type"]), description: str(m["description"]), required: nodes.Truthy(m["required"])}
		if f.typ == "object" || f.typ == "objects" {
			sc, err := fieldSchema(m["schema"])
			if err != nil {
				return nil, fmt.Errorf("field %s: %w", f.name, err)
			}
			f.schema = sc
		}
		if f.name == "" {
			continue
		}
		if seen[f.name] {
			return nil, fmt.Errorf("fields: %q appears twice", f.name)
		}
		seen[f.name] = true
		switch f.typ {
		case "":
			f.typ = "string"
		case "string", "number", "boolean", "date", "list", "object", "objects":
		default:
			return nil, fmt.Errorf("field %s: unknown type %q (use string, number, boolean, date, list, object or objects)", f.name, f.typ)
		}
		out = append(out, f)
	}
	if len(out) == 0 {
		return nil, errors.New("add at least one field to extract")
	}
	return out, nil
}

func extractPrompt(fields []extractField, extra string) string {
	var b strings.Builder
	b.WriteString("Extract these fields from the text. Use null when a value is not in the text; never invent values.\nFields:\n")
	for _, f := range fields {
		typ := f.typ
		switch f.typ {
		case "date":
			typ = "date YYYY-MM-DD"
		case "list":
			typ = "list of strings"
		case "object", "objects":
			shape, _ := json.Marshal(f.schema)
			typ = "object shaped like " + string(shape)
			if f.typ == "objects" {
				typ = "list of objects, each shaped like " + string(shape)
			}
		}
		b.WriteString("- " + f.name + " (" + typ)
		if f.required {
			b.WriteString(", required")
		}
		b.WriteString(")")
		if f.description != "" {
			b.WriteString(": " + f.description)
		}
		b.WriteString("\n")
	}
	if extra != "" {
		b.WriteString(strings.TrimSpace(extra) + "\n")
	}
	b.WriteString("Reply with one JSON object with exactly these keys and nothing else.")
	return b.String()
}

// extractSchema lists every field as required (strict schemas need it); a
// value the text may lack is nullable instead.
func extractSchema(fields []extractField) map[string]any {
	props := map[string]any{}
	req := make([]string, 0, len(fields))
	for _, f := range fields {
		var t map[string]any
		switch f.typ {
		case "number":
			t = map[string]any{"type": "number"}
		case "boolean":
			t = map[string]any{"type": "boolean"}
		case "date":
			t = map[string]any{"type": "string", "format": "date"}
		case "list":
			t = map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
		case "object":
			t = strictSchema(f.schema)
		case "objects":
			t = map[string]any{"type": "array", "items": strictSchema(f.schema)}
		default:
			t = map[string]any{"type": "string"}
		}
		if f.description != "" {
			t["description"] = f.description
		}
		if f.required {
			props[f.name] = t
		} else {
			props[f.name] = map[string]any{"anyOf": []any{t, map[string]any{"type": "null"}}}
		}
		req = append(req, f.name)
	}
	return map[string]any{"type": "object", "properties": props, "required": req, "additionalProperties": false}
}

// checkExtract validates and converts the answer. On the final attempt a
// value that cannot be read becomes null instead of failing the item, and
// the missing required fields are reported.
func checkExtract(v any, fields []extractField, final bool) (map[string]any, []string, error) {
	obj, ok := v.(map[string]any)
	if !ok {
		if l, isList := v.([]any); isList && len(l) == 1 { // [{...}]
			obj, ok = l[0].(map[string]any)
		}
		if !ok {
			return nil, nil, errors.New("expected one JSON object")
		}
	}
	out := map[string]any{}
	var missing, problems []string
	for _, f := range fields {
		raw, present := obj[f.name]
		if !present {
			raw = lookupLoose(obj, f.name)
		}
		val, err := coerce(raw, f.typ)
		if err != nil {
			if !final {
				problems = append(problems, f.name+": "+err.Error())
			}
			val = nil
		}
		if val == nil && f.required {
			if !final {
				problems = append(problems, f.name+" is required")
			}
			missing = append(missing, f.name)
		}
		out[f.name] = val
	}
	if len(problems) > 0 {
		return nil, nil, errors.New(strings.Join(problems, "; "))
	}
	return out, missing, nil
}

// lookupLoose finds a key written with other case or separators.
func lookupLoose(obj map[string]any, name string) any {
	want := normName(name)
	for k, v := range obj {
		if normName(k) == want || strings.ReplaceAll(normName(k), " ", "") == strings.ReplaceAll(want, " ", "") {
			return v
		}
	}
	return nil
}

var numberClean = regexp.MustCompile(`[^0-9eE+\-.,]`)

// coerce converts a model's value to the field type; small models often
// answer numbers as text ("R$ 1.234,50") or booleans as "yes".
// fieldSchema reads an object field's JSON Schema (an object or its JSON text).
func fieldSchema(v any) (map[string]any, error) {
	if s, ok := v.(string); ok {
		if strings.TrimSpace(s) == "" {
			return nil, errors.New("describe the object's keys in schema")
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(s), &m); err != nil {
			return nil, fmt.Errorf("schema is not JSON: %w", err)
		}
		v = m
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("describe the object's keys in schema")
	}
	if props, _ := m["properties"].(map[string]any); len(props) == 0 {
		return nil, errors.New(`schema needs "properties"`)
	}
	return m, nil
}

// strictSchema copies a JSON Schema into the form strict providers accept:
// every object lists all its keys as required and allows no others, and a
// key that was not required becomes nullable.
func strictSchema(v any) map[string]any {
	in, ok := v.(map[string]any)
	if !ok {
		return map[string]any{"type": "string"}
	}
	out := map[string]any{}
	for k, x := range in {
		out[k] = x
	}
	if items, ok := in["items"]; ok {
		out["items"] = strictSchema(items)
	}
	props, isObj := in["properties"].(map[string]any)
	if !isObj {
		if in["type"] == "object" {
			out["properties"], out["required"], out["additionalProperties"] = map[string]any{}, []any{}, false
		}
		return out
	}
	req := map[string]bool{}
	if list, ok := in["required"].([]any); ok {
		for _, r := range list {
			req[fmt.Sprint(r)] = true
		}
	}
	np := map[string]any{}
	keys := make([]any, 0, len(props))
	for k, p := range props {
		sp := strictSchema(p)
		if !req[k] {
			sp = map[string]any{"anyOf": []any{sp, map[string]any{"type": "null"}}}
		}
		np[k] = sp
		keys = append(keys, k)
	}
	out["type"], out["properties"], out["required"], out["additionalProperties"] = "object", np, keys, false
	return out
}

// jsonish turns a value the model wrote as JSON text into the value.
func jsonish(v any) any {
	if s, ok := v.(string); ok {
		t := strings.TrimSpace(s)
		if strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
			var x any
			if json.Unmarshal([]byte(t), &x) == nil {
				return x
			}
		}
	}
	return v
}

func coerce(v any, typ string) (any, error) {
	if v == nil {
		return nil, nil
	}
	if s, ok := v.(string); ok {
		t := strings.ToLower(strings.TrimSpace(s))
		if t == "" || t == "null" || t == "none" || t == "n/a" || t == "unknown" {
			return nil, nil
		}
	}
	switch typ {
	case "object":
		if m, ok := jsonish(v).(map[string]any); ok {
			return m, nil
		}
		return nil, fmt.Errorf("expected an object, got %v", v)
	case "objects":
		list, ok := jsonish(v).([]any)
		if !ok {
			if m, isObj := jsonish(v).(map[string]any); isObj {
				return []any{m}, nil
			}
			return nil, fmt.Errorf("expected a list of objects, got %v", v)
		}
		out := make([]any, 0, len(list))
		for _, e := range list {
			m, ok := jsonish(e).(map[string]any)
			if !ok {
				return nil, fmt.Errorf("expected a list of objects, got an element %v", e)
			}
			out = append(out, m)
		}
		return out, nil
	case "number":
		switch x := v.(type) {
		case float64:
			return x, nil
		case string:
			return parseNumber(x)
		}
		return nil, fmt.Errorf("expected a number, got %v", v)
	case "boolean":
		switch x := v.(type) {
		case bool:
			return x, nil
		case string:
			switch strings.ToLower(strings.TrimSpace(x)) {
			case "true", "yes", "y", "sim", "sí", "si", "1":
				return true, nil
			case "false", "no", "n", "não", "nao", "0":
				return false, nil
			}
		case float64:
			return x != 0, nil
		}
		return nil, fmt.Errorf("expected true or false, got %v", v)
	case "date":
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("expected a date as YYYY-MM-DD, got %v", v)
		}
		return parseDate(s)
	case "list":
		switch x := v.(type) {
		case []any:
			out := make([]any, 0, len(x))
			for _, e := range x {
				if s := str(e); s != "" {
					out = append(out, s)
				}
			}
			return out, nil
		case string:
			var out []any
			for _, p := range strings.Split(x, ",") {
				if p = strings.TrimSpace(p); p != "" {
					out = append(out, p)
				}
			}
			return out, nil
		}
		return []any{str(v)}, nil
	}
	switch x := v.(type) {
	case string:
		return x, nil
	case []any, map[string]any:
		return nil, fmt.Errorf("expected text, got %v", v)
	}
	return str(v), nil
}

func parseNumber(s string) (any, error) {
	c := numberClean.ReplaceAllString(s, "")
	if c == "" {
		return nil, fmt.Errorf("expected a number, got %q", s)
	}
	dot, comma := strings.LastIndex(c, "."), strings.LastIndex(c, ",")
	switch {
	case dot >= 0 && comma >= 0 && comma > dot: // 1.234,50
		c = strings.ReplaceAll(c, ".", "")
		c = strings.Replace(c, ",", ".", 1)
	case comma >= 0 && dot < 0 && len(c)-comma-1 != 3: // 12,5
		c = strings.Replace(c, ",", ".", 1)
	default: // 1,234.50 or 1,234
		c = strings.ReplaceAll(c, ",", "")
	}
	f, err := strconv.ParseFloat(c, 64)
	if err != nil {
		return nil, fmt.Errorf("expected a number, got %q", s)
	}
	return f, nil
}

func parseDate(s string) (any, error) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2006-01-02", time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006/01/02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02"), nil
		}
	}
	return nil, fmt.Errorf("expected a date as YYYY-MM-DD, got %q", s)
}
