package nodes

import "testing"

func TestCheckParams(t *testing.T) {
	d := Descriptor{Params: []ParamSpec{
		{Name: "fields", Type: TKeyValue},
		{Name: "language", Type: TOptions},
		{Name: "code", Type: TCode, LanguageFrom: "language"},
	}}
	ok := []map[string]any{
		{"fields": map[string]any{"a": 1}},
		{"fields": []any{map[string]any{"name": "a", "value": 1}}},
		{"fields": []any{map[string]any{"key": "a", "value": 1}}},
		{"fields": []any{map[string]any{"name": "", "value": ""}}}, // the editor's blank row
		{"fields": "{{ $json.pairs }}"},
		{"code": "return items"},
		{"language": "python", "code": "return !!!"},
	}
	for _, p := range ok {
		if probs := CheckParams(d, p); len(probs) > 0 {
			t.Errorf("%v refused: %v", p, probs)
		}
	}
	bad := []map[string]any{
		{"fields": "amount"},
		{"fields": 21.0},
		{"fields": []any{"a"}},
		{"fields": []any{map[string]any{"value": 21}}},
		{"fields": []any{map[string]any{"foo": 1}}},
		{"code": "return !!!"},
		{"language": "javascript", "code": "if ("},
	}
	for _, p := range bad {
		if probs := CheckParams(d, p); len(probs) == 0 {
			t.Errorf("%v accepted", p)
		}
	}
}

func TestCheckJavaScriptCountsTheUsersLines(t *testing.T) {
	if got := CheckJavaScript("const a = 1\nreturn !!!"); got != "JavaScript syntax error: Unexpected token } on line 2" {
		t.Fatal(got)
	}
	if got := CheckJavaScript("const a = (\nreturn a"); got == "" {
		t.Fatal("accepted")
	}
}
