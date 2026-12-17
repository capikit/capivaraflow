package agent

import (
	"testing"

	"capivaraflow/internal/llm"
)

func TestUnwrapJSONText(t *testing.T) {
	tools := []llm.Tool{{Name: "apply_patch", Schema: map[string]any{"properties": map[string]any{
		"operations": map[string]any{"type": "array"},
		"summary":    map[string]any{"type": "string"},
		"meta":       map[string]any{"type": "object"},
	}}}}
	in := map[string]any{
		"operations": `[{"op":"arrange"}]`,
		"summary":    `[not a list for a string field]`,
		"meta":       ` {"a": 1}`,
	}
	unwrapJSONText(tools, "apply_patch", in)
	ops, ok := in["operations"].([]any)
	if !ok || len(ops) != 1 {
		t.Fatalf("operations not unwrapped: %#v", in["operations"])
	}
	if _, ok := in["summary"].(string); !ok {
		t.Fatalf("a string field must stay text: %#v", in["summary"])
	}
	if m, ok := in["meta"].(map[string]any); !ok || m["a"] != float64(1) {
		t.Fatalf("meta not unwrapped: %#v", in["meta"])
	}
	bad := map[string]any{"operations": `[{"op":`}
	unwrapJSONText(tools, "apply_patch", bad)
	if _, ok := bad["operations"].(string); !ok {
		t.Fatal("invalid JSON text must be left alone so the tool reports it")
	}
}
