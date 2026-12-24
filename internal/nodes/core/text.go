package core

import (
	"fmt"
	"strconv"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/script"
)

// compareOperators are the comparisons of core.if's compare mode.
var compareOperators = []nodes.Option{
	{Value: "equals", Label: "Is equal to"},
	{Value: "notEquals", Label: "Is not equal to"},
	{Value: "contains", Label: "Contains"},
	{Value: "notContains", Label: "Does not contain"},
	{Value: "startsWith", Label: "Starts with"},
	{Value: "endsWith", Label: "Ends with"},
	{Value: "isEmpty", Label: "Is empty"},
	{Value: "isNotEmpty", Label: "Is not empty"},
	{Value: "greaterThan", Label: "Is greater than"},
	{Value: "lessThan", Label: "Is less than"},
}

// compareParams evaluates core.if's compare mode for item i.
func compareParams(c nodes.Context, i int) (bool, error) {
	v, err := c.Param("value", i)
	if err != nil {
		return false, fmt.Errorf("value: %w", err)
	}
	to, err := c.Param("compareTo", i)
	if err != nil {
		return false, fmt.Errorf("compareTo: %w", err)
	}
	op, _ := c.Raw("operator").(string)
	cs := true
	if b, ok := c.Raw("caseSensitive").(bool); ok {
		cs = b
	}
	return Compare(op, v, to, cs)
}

// Compare applies a comparison operator to two values as text (numbers for
// greaterThan and lessThan).
func Compare(op string, a, b any, caseSensitive bool) (bool, error) {
	as, bs := textOf(a), textOf(b)
	if !caseSensitive {
		as, bs = strings.ToLower(as), strings.ToLower(bs)
	}
	switch op {
	case "", "equals":
		return as == bs, nil
	case "notEquals":
		return as != bs, nil
	case "contains":
		return strings.Contains(as, bs), nil
	case "notContains":
		return !strings.Contains(as, bs), nil
	case "startsWith":
		return strings.HasPrefix(as, bs), nil
	case "endsWith":
		return strings.HasSuffix(as, bs), nil
	case "isEmpty":
		return strings.TrimSpace(as) == "", nil
	case "isNotEmpty":
		return strings.TrimSpace(as) != "", nil
	case "greaterThan", "lessThan":
		x, err1 := strconv.ParseFloat(strings.TrimSpace(as), 64)
		y, err2 := strconv.ParseFloat(strings.TrimSpace(bs), 64)
		if err1 != nil || err2 != nil {
			return false, nil
		}
		if op == "greaterThan" {
			return x > y, nil
		}
		return x < y, nil
	}
	return false, fmt.Errorf("unknown operator %q", op)
}

func textOf(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return script.Stringify(v)
}

var textOperations = []nodes.Option{
	{Value: "removePrefix", Label: "Remove text at the start"},
	{Value: "removeSuffix", Label: "Remove text at the end"},
	{Value: "replace", Label: "Replace text"},
	{Value: "trim", Label: "Trim spaces"},
	{Value: "lowercase", Label: "Lowercase"},
	{Value: "uppercase", Label: "Uppercase"},
}

// textNode changes a piece of text without code: strip a prefix or a
// suffix, replace, trim, change case.
func textNode() nodes.Node {
	return define(nodes.Descriptor{
		Type: "core.text", DisplayName: "Change text", Category: "data", Icon: "type", Kind: nodes.KindAction,
		Description: "Removes a prefix or a suffix, replaces, trims or changes the case of a text, and puts the result in a field.",
		Params: []nodes.ParamSpec{
			{Name: "value", Label: "Text", Type: nodes.TString, Required: true, Placeholder: "{{ $json.text }}"},
			{Name: "operation", Label: "Operation", Type: nodes.TOptions, Default: "removePrefix", NoExpr: true, Options: textOperations},
			{Name: "find", Label: "Text to remove or replace", Type: nodes.TString, Placeholder: "!ai",
				ShowIf: map[string][]string{"operation": {"removePrefix", "removeSuffix", "replace"}}},
			{Name: "replaceWith", Label: "Replace with", Type: nodes.TString, ShowIf: map[string][]string{"operation": {"replace"}}},
			{Name: "caseSensitive", Advanced: true, Label: "Case sensitive", Type: nodes.TBoolean, Default: true, NoExpr: true,
				ShowIf: map[string][]string{"operation": {"removePrefix", "removeSuffix", "replace"}}},
			{Name: "trim", Advanced: true, Label: "Trim spaces from the result", Type: nodes.TBoolean, Default: true, NoExpr: true},
			{Name: "field", Advanced: true, Label: "Output field", Type: nodes.TString, Default: "text", NoExpr: true,
				Description: "Where the result goes on the item (dot paths allowed). The other fields stay."},
		},
		AgentHints: `No code needed for text. Example, strip a command prefix: {"value":"{{ $json.text }}","operation":"removePrefix","find":"!ai ","field":"question"}. ` +
			`removePrefix/removeSuffix leave the text as it is when it does not start/end with "find". replace changes every occurrence. ` +
			`The item keeps its fields; the result is set in "field" (default "text").`,
	}, func(c nodes.Context) (nodes.Result, error) {
		op, _ := c.Raw("operation").(string)
		if op == "" {
			op = "removePrefix"
		}
		field, _ := c.Raw("field").(string)
		if strings.TrimSpace(field) == "" {
			field = "text"
		}
		cs, trim := true, true
		if b, ok := c.Raw("caseSensitive").(bool); ok {
			cs = b
		}
		if b, ok := c.Raw("trim").(bool); ok {
			trim = b
		}
		in := c.Input()
		out := make([]domain.Item, 0, len(in))
		for i, it := range in {
			v, err := c.Param("value", i)
			if err != nil {
				return nil, fmt.Errorf("value: %w", err)
			}
			find, err := c.String("find", i)
			if err != nil {
				return nil, fmt.Errorf("find: %w", err)
			}
			with, err := c.String("replaceWith", i)
			if err != nil {
				return nil, fmt.Errorf("replaceWith: %w", err)
			}
			res, err := ChangeText(op, textOf(v), find, with, cs)
			if err != nil {
				return nil, err
			}
			if trim {
				res = strings.TrimSpace(res)
			}
			m := copyItem(it)
			SetPath(m, strings.TrimSpace(field), res)
			out = append(out, m)
		}
		return nodes.Main(out), nil
	})
}

// ChangeText applies a text operation.
func ChangeText(op, s, find, with string, caseSensitive bool) (string, error) {
	eq := func(a, b string) bool {
		if caseSensitive {
			return a == b
		}
		return strings.EqualFold(a, b)
	}
	switch op {
	case "removePrefix":
		if find != "" && len(s) >= len(find) && eq(s[:len(find)], find) {
			return s[len(find):], nil
		}
		return s, nil
	case "removeSuffix":
		if find != "" && len(s) >= len(find) && eq(s[len(s)-len(find):], find) {
			return s[:len(s)-len(find)], nil
		}
		return s, nil
	case "replace":
		if find == "" {
			return s, nil
		}
		if caseSensitive {
			return strings.ReplaceAll(s, find, with), nil
		}
		var b strings.Builder
		low, lf := strings.ToLower(s), strings.ToLower(find)
		i := 0
		for {
			j := strings.Index(low[i:], lf)
			if j < 0 || len(low) != len(s) { // case folding changed the length: plain replace
				if j >= 0 {
					return strings.ReplaceAll(s, find, with), nil
				}
				break
			}
			b.WriteString(s[i : i+j])
			b.WriteString(with)
			i += j + len(find)
		}
		b.WriteString(s[i:])
		return b.String(), nil
	case "trim":
		return strings.TrimSpace(s), nil
	case "lowercase":
		return strings.ToLower(s), nil
	case "uppercase":
		return strings.ToUpper(s), nil
	}
	return "", fmt.Errorf("unknown operation %q", op)
}
