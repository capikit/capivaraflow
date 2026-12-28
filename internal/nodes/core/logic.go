package core

import (
	"fmt"
	"maps"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

func logic() []nodes.Node {
	return []nodes.Node{
		define(nodes.Descriptor{
			Type: "flow.call", DisplayName: "Call workflow", Category: "logic", Icon: "workflow", Kind: nodes.KindAction,
			Description: "Runs another workflow of this workspace and continues with the items it returns.",
			Risk:        nodes.RiskWrite,
			Check:       true, // the called workflow is checked too
			Resumes:     true,
			Params: []nodes.ParamSpec{
				{Name: "workflowId", Label: "Workflow", Type: nodes.TWorkflow, Required: true, NoExpr: true,
					Description: "Best started with the trigger \"When called by another workflow\"."},
				{Name: "mode", Label: "Call", Type: nodes.TOptions, Default: "once", NoExpr: true, Options: []nodes.Option{
					{Value: "once", Label: "Once with all items"}, {Value: "each", Label: "Once for each item"}}},
			},
			AgentHints: `Splits big automations into reusable workflows. params: {"workflowId":"<its name or id>","mode":"once"|"each"}. ` +
				`The called workflow should start with trigger.called; its last steps' items become this step's output. ` +
				`Risk is write because the called workflow may change things.`,
		}, callWorkflow),
		define(nodes.Descriptor{
			Type: "core.if", DisplayName: "Condition", Category: "logic", Icon: "git-branch", Kind: nodes.KindLogic,
			Description: "Routes each item to true or false based on a condition.",
			Outputs:     []string{"true", "false"},
			Params: []nodes.ParamSpec{
				{Name: "mode", Label: "Check", Type: nodes.TOptions, Default: "expression", NoExpr: true, Options: []nodes.Option{
					{Value: "expression", Label: "An expression"}, {Value: "compare", Label: "Compare a value"}}},
				{Name: "condition", Label: "Condition", Type: nodes.TString, Required: true, ShowIf: map[string][]string{"mode": {"expression"}},
					Placeholder: "{{ $json.total > 500 }}", Description: "A JavaScript expression evaluated for each item."},
				{Name: "value", Label: "Value", Type: nodes.TString, Placeholder: "{{ $json.text }}", ShowIf: map[string][]string{"mode": {"compare"}},
					Description: "Usually a field of the item."},
				{Name: "operator", Label: "Operator", Type: nodes.TOptions, Default: "equals", NoExpr: true, ShowIf: map[string][]string{"mode": {"compare"}},
					Options: compareOperators},
				{Name: "compareTo", Label: "Compare to", Type: nodes.TString, ShowIf: map[string][]string{"mode": {"compare"}}},
				{Name: "caseSensitive", Advanced: true, Label: "Case sensitive", Type: nodes.TBoolean, Default: true, NoExpr: true, ShowIf: map[string][]string{"mode": {"compare"}}},
			},
			AgentHints: `Connect from sourcePort "true" or "false". Expression mode (default): {"condition":"{{ $json.status === 'paid' && $json.total > 500 }}"}. ` +
				`Compare mode needs no code: {"mode":"compare","value":"{{ $json.text }}","operator":"startsWith","compareTo":"!ai "}; ` +
				`operators: equals, notEquals, contains, notContains, startsWith, endsWith, isEmpty, isNotEmpty, greaterThan, lessThan (numbers); caseSensitive defaults to true.`,
		}, func(c nodes.Context) (nodes.Result, error) {
			res := nodes.Result{"true": {}, "false": {}}
			mode, _ := c.Raw("mode").(string)
			if mode == "" {
				// Steps saved before compare mode existed have only a condition.
				mode = "expression"
			}
			for i, it := range c.Input() {
				var ok bool
				if mode == "compare" {
					v, err := compareParams(c, i)
					if err != nil {
						return nil, err
					}
					ok = v
				} else {
					v, err := c.Param("condition", i)
					if err != nil {
						return nil, err
					}
					ok = nodes.Truthy(v)
				}
				if ok {
					res["true"] = append(res["true"], it)
				} else {
					res["false"] = append(res["false"], it)
				}
			}
			return res, nil
		}),
		define(nodes.Descriptor{
			Type: "core.switch", DisplayName: "Route by rules", Category: "logic", Icon: "split", Kind: nodes.KindLogic,
			Description:    "Routes each item to the first rule whose condition is true.",
			DynamicOutputs: &nodes.DynamicOutputs{Param: "rules", LabelKey: "name", Fallback: true},
			Params: []nodes.ParamSpec{
				{Name: "rules", Label: "Rules", Type: nodes.TCollection, Fields: []nodes.ParamSpec{
					{Name: "name", Label: "Output name", Type: nodes.TString, NoExpr: true},
					{Name: "condition", Label: "Condition", Type: nodes.TString, Placeholder: "{{ $json.priority === 'high' }}"},
				}},
				{Name: "allMatches", Advanced: true, Label: "Send to every matching rule", Type: nodes.TBoolean, Default: false, NoExpr: true},
			},
			AgentHints: `Output ports are the rule index as a string ("0", "1", ...) plus "fallback". Example: {"rules":[{"name":"high","condition":"{{ $json.priority === 'high' }}"},{"name":"low","condition":"{{ true }}"}]}.`,
		}, func(c nodes.Context) (nodes.Result, error) {
			rules := listParam(c, "rules")
			all, _ := c.Bool("allMatches", 0)
			res := nodes.Result{"fallback": {}}
			for i := range rules {
				res[fmt.Sprint(i)] = []domain.Item{}
			}
			for i, it := range c.Input() {
				matched := false
				for r, rule := range rules {
					cond, _ := rule["condition"].(string)
					v, err := evalTemplate(c, cond, i)
					if err != nil {
						return nil, fmt.Errorf("rule %d: %w", r, err)
					}
					if nodes.Truthy(v) {
						res[fmt.Sprint(r)] = append(res[fmt.Sprint(r)], it)
						matched = true
						if !all {
							break
						}
					}
				}
				if !matched {
					res["fallback"] = append(res["fallback"], it)
				}
			}
			return res, nil
		}),
		define(nodes.Descriptor{
			Type: "core.filter", DisplayName: "Filter", Category: "logic", Icon: "filter", Kind: nodes.KindLogic,
			Description: "Keeps only the items that match a condition.",
			Params: []nodes.ParamSpec{
				{Name: "condition", Label: "Keep items where", Type: nodes.TString, Required: true, Placeholder: "{{ $json.active }}"},
			},
		}, func(c nodes.Context) (nodes.Result, error) {
			var out []domain.Item
			for i, it := range c.Input() {
				v, err := c.Param("condition", i)
				if err != nil {
					return nil, err
				}
				if nodes.Truthy(v) {
					out = append(out, it)
				}
			}
			return nodes.Main(out), nil
		}),
		define(nodes.Descriptor{
			Type: "core.merge", DisplayName: "Join branches", Category: "logic", Icon: "merge", Kind: nodes.KindLogic,
			Description: "Combines items from two inputs.",
			Inputs:      []string{"input1", "input2"},
			Params: []nodes.ParamSpec{
				{Name: "mode", Label: "Mode", Type: nodes.TOptions, Default: "append", NoExpr: true, Options: []nodes.Option{
					{Value: "append", Label: "Append (input 1 then input 2)"},
					{Value: "position", Label: "Combine by position"},
					{Value: "field", Label: "Combine by matching field"},
					{Value: "wait", Label: "Wait for both, output input 1"}}},
				{Name: "field1", Label: "Field in input 1", Type: nodes.TString, NoExpr: true, ShowIf: map[string][]string{"mode": {"field"}}},
				{Name: "field2", Label: "Field in input 2", Type: nodes.TString, NoExpr: true, ShowIf: map[string][]string{"mode": {"field"}}},
			},
			AgentHints: `Connect with targetPort "input1" and "input2". Runs when both upstream branches finished.`,
		}, func(c nodes.Context) (nodes.Result, error) {
			in := c.Inputs()
			a, b := in["input1"], in["input2"]
			mode, _ := c.String("mode", 0)
			switch mode {
			case "position":
				n := len(a)
				if len(b) > n {
					n = len(b)
				}
				out := make([]domain.Item, n)
				for i := 0; i < n; i++ {
					m := domain.Item{}
					var from []domain.Item
					for _, side := range [][]domain.Item{a, b} {
						if i < len(side) {
							from = append(from, side[i])
							maps.Copy(m, side[i])
						}
					}
					nodes.From(c, m, from...)
					out[i] = m
				}
				return nodes.Main(out), nil
			case "field":
				f1, _ := c.String("field1", 0)
				f2, _ := c.String("field2", 0)
				idx := map[string]domain.Item{}
				for _, it := range b {
					idx[fmt.Sprint(GetPath(it, f2))] = it
				}
				var out []domain.Item
				for _, it := range a {
					if match, ok := idx[fmt.Sprint(GetPath(it, f1))]; ok {
						m := copyItem(it)
						for k, v := range match {
							if _, exists := m[k]; !exists {
								m[k] = v
							}
						}
						nodes.From(c, m, it, match)
						out = append(out, m)
					}
				}
				return nodes.Main(out), nil
			case "wait":
				return nodes.Main(a), nil
			default:
				return nodes.Main(append(append([]domain.Item{}, a...), b...)), nil
			}
		}),
		define(nodes.Descriptor{
			Type: "core.noop", DisplayName: "Pass through", Category: "logic", Icon: "circle-dashed", Kind: nodes.KindLogic,
			Description: "Passes items through unchanged. Useful as a placeholder or end marker.",
		}, func(c nodes.Context) (nodes.Result, error) { return nodes.Main(c.Input()), nil }),
	}
}

func evalTemplate(c nodes.Context, cond string, i int) (any, error) {
	if strings.TrimSpace(cond) == "" {
		return nil, nil
	}
	if strings.Contains(cond, "{{") {
		return c.Template(cond, i)
	}
	return c.Eval(cond, i)
}

func callWorkflow(c nodes.Context) (nodes.Result, error) {
	id, _ := c.Raw("workflowId").(string)
	mode, _ := c.Raw("mode").(string)
	in := c.Input()
	if mode != "each" {
		out, err := c.CallWorkflow(id, in)
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	}
	var all []domain.Item
	for _, it := range in {
		out, err := c.CallWorkflow(id, []domain.Item{it})
		if err != nil {
			return nil, err
		}
		all = append(all, out...)
	}
	if all == nil {
		all = []domain.Item{}
	}
	return nodes.Main(all), nil
}
