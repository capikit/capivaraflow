package native

import (
	"os"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/nodes"
)

// TestAILocalModel runs the AI steps against a real OpenAI-compatible
// server, such as llama.cpp with a small model. It is skipped unless
// CAPIVARAFLOW_TEST_LLM_URL (e.g. http://127.0.0.1:8080/v1) and
// CAPIVARAFLOW_TEST_LLM_MODEL are set.
func TestAILocalModel(t *testing.T) {
	base, model := os.Getenv("CAPIVARAFLOW_TEST_LLM_URL"), os.Getenv("CAPIVARAFLOW_TEST_LLM_MODEL")
	if base == "" || model == "" {
		t.Skip("set CAPIVARAFLOW_TEST_LLM_URL and CAPIVARAFLOW_TEST_LLM_MODEL to run against a local model")
	}
	m := llm.NewManager(nil, nil, llm.EnvConfig{OpenAIKey: "local", OpenAIBaseURL: base})
	common := map[string]any{"provider": "env-openai", "model": model}
	with := func(p map[string]any) map[string]any {
		for k, v := range common {
			p[k] = v
		}
		return p
	}
	exec := func(n nodes.Node, p map[string]any, in ...domain.Item) nodes.Result {
		c := &fakeCtx{desc: n.Descriptor(), params: with(p), in: in, llm: m,
			flows: func(string, []domain.Item) ([]domain.Item, error) {
				return []domain.Item{{"order": "A1", "status": "shipped on Monday"}}, nil
			}}
		res, err := n.Execute(c)
		if err != nil {
			t.Fatalf("%s: %v", n.Descriptor().Type, err)
		}
		return res
	}

	res := exec(aiClassify(), map[string]any{"categories": ticketCats},
		domain.Item{"text": "The app crashes every time I press save."},
		domain.Item{"text": "How do I export my data to CSV?"},
		domain.Item{"text": "Please add a dark mode."})
	t.Logf("classify: bug=%d question=%d feature=%d fallback=%d", len(res["0"]), len(res["1"]), len(res["2"]), len(res["fallback"]))
	if len(res["0"]) != 1 || len(res["1"]) != 1 || len(res["2"]) != 1 {
		t.Errorf("classify routes = %v", res)
	}

	res = exec(aiExtract(), map[string]any{"fields": invoiceFields},
		domain.Item{"text": "Invoice for ACME Corp: 3 boxes of bolts and 2 of nuts, total $1,250.00, due March 1st 2026. Not paid yet."})
	t.Logf("extract: %v", res["main"][0]["data"])
	d := res["main"][0]["data"].(map[string]any)
	if d["amount"] != 1250.0 || d["due"] != "2026-03-01" || d["paid"] != false {
		t.Errorf("extract = %v", d)
	}

	res = exec(aiSentiment(), map[string]any{"score": true}, domain.Item{"text": "Terrible support, I want a refund."})
	t.Logf("sentiment: %v", res["2"])
	if len(res["2"]) != 1 {
		t.Errorf("sentiment routes = %v", res)
	}

	res = exec(aiAgent(), map[string]any{"prompt": "What is the status of order A1? Answer in one sentence.",
		"tools": []any{map[string]any{"name": "order_status", "description": "Looks up the status of an order by its number",
			"workflow": "w", "arguments": map[string]any{"type": "object",
				"properties": map[string]any{"order": map[string]any{"type": "string"}}, "required": []any{"order"}}}},
		"keepSteps": true}, domain.Item{})
	t.Logf("agent: %v steps=%v", res["main"][0]["answer"], res["main"][0]["answerSteps"])
	if steps, _ := res["main"][0]["answerSteps"].([]any); len(steps) == 0 {
		t.Errorf("the agent did not call its tool")
	}
}
