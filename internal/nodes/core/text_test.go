package core

import (
	"testing"

	"capivaraflow/internal/domain"
)

func TestIfCompare(t *testing.T) {
	in := []domain.Item{{"text": "!ia Quanto é 7 vezes 8?"}, {"text": "oi"}, {"text": "!IA caps"}}
	p := func(op, to string, cs bool) map[string]any {
		return map[string]any{"mode": "compare", "value": "", "operator": op, "compareTo": to, "caseSensitive": cs}
	}
	// The fake context does not evaluate {{ }}: value is set per case below.
	count := func(params map[string]any) (int, int) {
		tr, fa := 0, 0
		for _, it := range in {
			params["value"] = it["text"]
			res := run(t, "core.if", params, it)
			tr += len(res["true"])
			fa += len(res["false"])
		}
		return tr, fa
	}
	if tr, fa := count(p("startsWith", "!ia ", true)); tr != 1 || fa != 2 {
		t.Errorf("startsWith case sensitive: %d/%d", tr, fa)
	}
	if tr, _ := count(p("startsWith", "!ia ", false)); tr != 2 {
		t.Errorf("startsWith any case: %d", tr)
	}
	if tr, _ := count(p("startsWith", "!teste ", true)); tr != 0 {
		t.Errorf("other prefix: %d", tr)
	}
	for _, c := range []struct {
		op   string
		a, b any
		want bool
	}{
		{"equals", "a", "a", true}, {"notEquals", "a", "b", true}, {"contains", "abc", "b", true},
		{"notContains", "abc", "z", true}, {"endsWith", "abc", "bc", true}, {"isEmpty", " ", nil, true},
		{"isNotEmpty", "x", nil, true}, {"greaterThan", "10", 9.5, true}, {"lessThan", "x", 3, false},
		{"equals", 3.0, "3", true},
	} {
		if got, err := Compare(c.op, c.a, c.b, true); err != nil || got != c.want {
			t.Errorf("%s %v %v = %v %v", c.op, c.a, c.b, got, err)
		}
	}
	if _, err := Compare("nope", "a", "b", true); err == nil {
		t.Error("unknown operator accepted")
	}
	// Steps saved before compare mode: the condition decides.
	res := run(t, "core.if", map[string]any{"condition": true}, domain.Item{"a": 1})
	if len(res["true"]) != 1 {
		t.Errorf("expression mode: %v", res)
	}
}

func TestChangeText(t *testing.T) {
	res := run(t, "core.text", map[string]any{"value": "!ia Quanto é 7 vezes 8?", "find": "!ia ", "field": "question"},
		domain.Item{"from": "5511999990000"})
	got := res["main"][0]
	if got["question"] != "Quanto é 7 vezes 8?" || got["from"] != "5511999990000" {
		t.Fatalf("removePrefix: %v", got)
	}
	for _, c := range []struct {
		op, s, find, with string
		cs                bool
		want              string
	}{
		{"removePrefix", "!IA oi", "!ia ", "", false, "oi"},
		{"removePrefix", "!IA oi", "!ia ", "", true, "!IA oi"},
		{"removePrefix", "oi", "!ia ", "", true, "oi"},
		{"removeSuffix", "file.txt", ".txt", "", true, "file"},
		{"replace", "a-b-c", "-", "+", true, "a+b+c"},
		{"replace", "Ab ab AB", "ab", "x", false, "x x x"},
		{"trim", "  x ", "", "", true, "x"},
		{"lowercase", "ÁB", "", "", true, "áb"},
		{"uppercase", "ab", "", "", true, "AB"},
	} {
		if got, err := ChangeText(c.op, c.s, c.find, c.with, c.cs); err != nil || got != c.want {
			t.Errorf("%s(%q, %q) = %q %v", c.op, c.s, c.find, got, err)
		}
	}
	if _, err := ChangeText("nope", "", "", "", true); err == nil {
		t.Error("unknown operation accepted")
	}
}
