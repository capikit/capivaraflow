package llm

import "testing"

func TestReasoningFields(t *testing.T) {
	local := NewOpenAICompat("ollama", "http://x/v1", "", "")
	cloud := NewOpenAICompat("openai", "http://x/v1", "", "")
	b := map[string]any{}
	local.reasoning(b, "")
	if len(b) != 0 {
		t.Fatalf("no choice sends nothing: %v", b)
	}
	local.reasoning(b, "off")
	if b["reasoning_effort"] != "none" || b["chat_template_kwargs"] == nil {
		t.Fatalf("off turns thinking off on local servers: %v", b)
	}
	b = map[string]any{}
	cloud.reasoning(b, "off")
	if _, ok := b["chat_template_kwargs"]; ok || b["reasoning_effort"] != "none" {
		t.Fatalf("cloud APIs get only reasoning_effort: %v", b)
	}
	cloud.reasoning(b, "max")
	if b["reasoning_effort"] != "high" {
		t.Fatalf("max maps to high: %v", b)
	}
}
