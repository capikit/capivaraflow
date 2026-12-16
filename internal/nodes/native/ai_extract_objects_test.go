package native

import "testing"

func TestStrictSchema(t *testing.T) {
	in := map[string]any{"type": "object", "properties": map[string]any{
		"texto":    map[string]any{"type": "string"},
		"lousa":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"destaque": map[string]any{"type": "object", "properties": map[string]any{"rotulo": map[string]any{"type": "string"}}},
	}, "required": []any{"texto"}}
	s := strictSchema(in)
	if s["additionalProperties"] != false || len(s["required"].([]any)) != 3 {
		t.Fatalf("not strict: %v", s)
	}
	props := s["properties"].(map[string]any)
	if _, ok := props["texto"].(map[string]any)["anyOf"]; ok {
		t.Fatal("a required key became nullable")
	}
	d := props["destaque"].(map[string]any)["anyOf"].([]any)[0].(map[string]any)
	if d["additionalProperties"] != false {
		t.Fatalf("nested object not strict: %v", d)
	}
}

func TestCoerceObjects(t *testing.T) {
	v, err := coerce([]any{`{"texto":"a"}`, map[string]any{"texto": "b"}}, "objects")
	if err != nil || len(v.([]any)) != 2 || v.([]any)[0].(map[string]any)["texto"] != "a" {
		t.Fatalf("%v %v", v, err)
	}
	if _, err := coerce([]any{"plain"}, "objects"); err == nil {
		t.Fatal("a list of texts was accepted as objects")
	}
	if v, err := coerce(`{"a":1}`, "object"); err != nil || v.(map[string]any)["a"] != 1.0 {
		t.Fatalf("%v %v", v, err)
	}
	if _, err := fieldSchema(`{"type":"object"}`); err == nil {
		t.Fatal("a schema without properties was accepted")
	}
}
