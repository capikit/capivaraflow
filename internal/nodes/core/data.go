package core

import (
	"fmt"
	"sort"
	"time"

	"llmflow/internal/domain"
	"llmflow/internal/nodes"
)

func data() []nodes.Node {
	return []nodes.Node{
		define(nodes.Descriptor{
			Type: "core.set", DisplayName: "Set fields", Category: "data", Icon: "pen-line", Kind: nodes.KindAction,
			Description: "Adds or changes fields on each item.",
			Params: []nodes.ParamSpec{
				{Name: "fields", Label: "Fields", Type: nodes.TKeyValue, Description: "Field names accept dot paths (customer.name)."},
				{Name: "keepOnlySet", Label: "Keep only these fields", Type: nodes.TBoolean, Default: false, NoExpr: true},
			},
			AgentHints: `Example: {"fields":[{"name":"fullName","value":"{{ $json.first + ' ' + $json.last }}"},{"name":"total","value":"{{ $json.price * $json.qty }}"}]}. A value that is a single {{ }} keeps its type (number, object...).`,
		}, func(c nodes.Context) (nodes.Result, error) {
			fields := listParam(c, "fields")
			only, _ := c.Bool("keepOnlySet", 0)
			in := c.Input()
			out := make([]domain.Item, 0, len(in))
			for i, it := range in {
				var m domain.Item
				if only {
					m = domain.Item{}
				} else {
					m = copyItem(it)
				}
				for _, f := range fields {
					name, _ := f["name"].(string)
					if name == "" {
						continue
					}
					v := f["value"]
					if s, ok := v.(string); ok {
						ev, err := evalValue(c, s, i)
						if err != nil {
							return nil, fmt.Errorf("field %s: %w", name, err)
						}
						v = ev
					}
					SetPath(m, name, v)
				}
				out = append(out, m)
			}
			return nodes.Main(out), nil
		}),
		define(nodes.Descriptor{
			Type: "core.code", DisplayName: "Code", Category: "data", Icon: "code", Kind: nodes.KindAction,
			Description: "Runs JavaScript or Python to transform items.",
			Params: []nodes.ParamSpec{
				{Name: "language", Label: "Language", Type: nodes.TOptions, Default: "javascript", NoExpr: true, Options: []nodes.Option{
					{Value: "javascript", Label: "JavaScript"}, {Value: "python", Label: "Python"}}},
				{Name: "mode", Label: "Mode", Type: nodes.TOptions, Default: "all", NoExpr: true, Options: []nodes.Option{
					{Value: "all", Label: "Run once for all items"}, {Value: "each", Label: "Run once for each item"}}},
				{Name: "code", Label: "Code", Type: nodes.TCode, Language: "javascript", LanguageFrom: "language", NoExpr: true,
					Default: codeDefaults["javascript"], LanguageDefaults: codeDefaults},
			},
			AgentHints: `language "javascript" (default, sandboxed) or "python" (only if the server enables it).
JavaScript — mode "all": the code gets "items" (array of {json}) and must return an array of {json} objects. Mode "each": gets "$json" / "item" and returns one object. Also available: $node, $("Node name"), $vars, $now, $h (uuid, sha256, base64, slug, formatDate, addDays), console.log. No network or filesystem access — use HTTP Request for APIs.
Python — same contract with Python globals: "items" (list of {"json": dict}), "item" (mode "each"), "nodes" (name -> list of {"json": dict}), "vars", "execution", "workflow"; the code body must "return" the result; print() goes to the execution log. Standard library only unless the server has more packages.`,
		}, func(c nodes.Context) (nodes.Result, error) {
			code, _ := c.Raw("code").(string)
			mode, _ := c.String("mode", 0)
			lang, _ := c.Raw("language").(string)
			run := c.RunCode
			if lang == "python" {
				run = c.RunPython
			}
			if mode == "each" {
				var out []domain.Item
				for i := range c.Input() {
					v, err := run(code, i, false)
					if err != nil {
						return nil, fmt.Errorf("item %d: %w", i, err)
					}
					items, err := nodes.ToItems(v)
					if err != nil {
						return nil, err
					}
					out = append(out, items...)
				}
				return nodes.Main(out), nil
			}
			v, err := run(code, 0, true)
			if err != nil {
				return nil, err
			}
			items, err := nodes.ToItems(v)
			if err != nil {
				return nil, err
			}
			return nodes.Main(items), nil
		}),
		define(nodes.Descriptor{
			Type: "core.wait", DisplayName: "Wait", Category: "data", Icon: "timer", Kind: nodes.KindLogic,
			Description: "Pauses before continuing.",
			Params: []nodes.ParamSpec{
				{Name: "seconds", Label: "Seconds", Type: nodes.TNumber, Default: 5},
			},
		}, func(c nodes.Context) (nodes.Result, error) {
			s, _ := c.Number("seconds", 0)
			if s > 3600 {
				s = 3600
			}
			select {
			case <-time.After(time.Duration(s * float64(time.Second))):
			case <-c.Ctx().Done():
				return nil, c.Ctx().Err()
			}
			return nodes.Main(c.Input()), nil
		}),
		define(nodes.Descriptor{
			Type: "core.limit", DisplayName: "Limit", Category: "data", Icon: "list-end", Kind: nodes.KindAction,
			Description: "Keeps only the first or last N items.",
			Params: []nodes.ParamSpec{
				{Name: "max", Label: "Max items", Type: nodes.TNumber, Default: 10},
				{Name: "keep", Label: "Keep", Type: nodes.TOptions, Default: "first", NoExpr: true, Options: []nodes.Option{
					{Value: "first", Label: "First items"}, {Value: "last", Label: "Last items"}}},
			},
		}, func(c nodes.Context) (nodes.Result, error) {
			n, _ := c.Number("max", 0)
			keep, _ := c.String("keep", 0)
			in := c.Input()
			if int(n) >= len(in) {
				return nodes.Main(in), nil
			}
			if keep == "last" {
				return nodes.Main(in[len(in)-int(n):]), nil
			}
			return nodes.Main(in[:int(n)]), nil
		}),
		define(nodes.Descriptor{
			Type: "core.sort", DisplayName: "Sort", Category: "data", Icon: "arrow-up-down", Kind: nodes.KindAction,
			Description: "Sorts items by a field.",
			Params: []nodes.ParamSpec{
				{Name: "field", Label: "Field", Type: nodes.TString, Required: true, NoExpr: true, Placeholder: "createdAt"},
				{Name: "order", Label: "Order", Type: nodes.TOptions, Default: "asc", NoExpr: true, Options: []nodes.Option{
					{Value: "asc", Label: "Ascending"}, {Value: "desc", Label: "Descending"}}},
			},
		}, func(c nodes.Context) (nodes.Result, error) {
			field, _ := c.String("field", 0)
			order, _ := c.String("order", 0)
			out := append([]domain.Item{}, c.Input()...)
			sort.SliceStable(out, func(i, j int) bool {
				r := compare(GetPath(out[i], field), GetPath(out[j], field))
				if order == "desc" {
					return r > 0
				}
				return r < 0
			})
			return nodes.Main(out), nil
		}),
		define(nodes.Descriptor{
			Type: "core.splitOut", DisplayName: "Expand list", Category: "data", Icon: "ungroup", Kind: nodes.KindAction,
			Description: "Turns a list inside an item into separate items.",
			Params: []nodes.ParamSpec{
				{Name: "field", Label: "List field", Type: nodes.TString, Required: true, NoExpr: true, Placeholder: "body.orders"},
				{Name: "include", Label: "Keep parent fields under", Type: nodes.TString, NoExpr: true, Placeholder: "parent",
					Description: "Optional: copy the original item into this field of each new item."},
			},
			AgentHints: `Typical after HTTP Request returns {"data":[...]}: {"field":"data"}. Each array element becomes an item (non-object elements become {"value": x}).`,
		}, func(c nodes.Context) (nodes.Result, error) {
			field, _ := c.String("field", 0)
			include, _ := c.String("include", 0)
			var out []domain.Item
			for _, it := range c.Input() {
				list, ok := GetPath(it, field).([]any)
				if !ok {
					continue
				}
				for _, e := range list {
					m, ok := e.(map[string]any)
					if !ok {
						m = domain.Item{"value": e}
					} else {
						m = copyItem(m)
					}
					if include != "" {
						m[include] = it
					}
					out = append(out, m)
				}
			}
			return nodes.Main(out), nil
		}),
		define(nodes.Descriptor{
			Type: "core.aggregate", DisplayName: "Group into one", Category: "data", Icon: "group", Kind: nodes.KindAction,
			Description: "Combines all items into a single item with a list.",
			Params: []nodes.ParamSpec{
				{Name: "field", Label: "Only this field", Type: nodes.TString, NoExpr: true, Description: "Leave empty to collect whole items."},
				{Name: "output", Label: "Output field", Type: nodes.TString, Default: "items", NoExpr: true},
			},
		}, func(c nodes.Context) (nodes.Result, error) {
			field, _ := c.String("field", 0)
			name, _ := c.String("output", 0)
			if name == "" {
				name = "items"
			}
			list := []any{}
			for _, it := range c.Input() {
				if field != "" {
					list = append(list, GetPath(it, field))
				} else {
					list = append(list, it)
				}
			}
			return nodes.Main([]domain.Item{{name: list, "count": len(list)}}), nil
		}),
	}
}

// evalValue evaluates a template string for item i (non-templates pass).
func evalValue(c nodes.Context, s string, i int) (any, error) {
	return c.Template(s, i)
}

// codeDefaults is the starter program of the Code node per language.
var codeDefaults = map[string]string{
	"javascript": "// items: [{ json: {...} }]\nreturn items.map(item => ({ json: { ...item.json, processed: true } }));",
	"python":     "# items: [{\"json\": {...}}]\nfor item in items:\n    item[\"json\"][\"processed\"] = True\nreturn items",
}
