package native

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

func llmNode() nodes.Node {
	return define(nodes.Descriptor{
		Type: "ai.llm", DisplayName: "AI: prompt a model", Category: "ai", Icon: "sparkles", Risk: nodes.RiskRead,
		Description: "Sends a prompt to Claude, ChatGPT, Ollama or another configured model for each item.",
		Params: []nodes.ParamSpec{
			{Name: "prompt", Label: "Prompt", Type: nodes.TString, Required: true, Multiline: true,
				Placeholder: "Classify this ticket as bug, question or feature: {{ $json.text }}"},
			{Name: "system", Label: "System instructions", Type: nodes.TString, Multiline: true},
			{Name: "output", Label: "Output", Type: nodes.TOptions, Default: "text", NoExpr: true, Options: []nodes.Option{
				{Value: "text", Label: "Text"}, {Value: "json", Label: "JSON object"}}},
			{Name: "field", Advanced: true, Label: "Output field", Type: nodes.TString, Default: "ai", NoExpr: true},
			{Name: "provider", Label: "Provider", Type: nodes.TString, NoExpr: true, Description: "Empty uses the workspace default."},
			{Name: "model", Label: "Model", Type: nodes.TString, NoExpr: true, Description: "Empty uses the provider default."},
			concurrencyParam(),
		},
		AgentHints: `Adds the answer to each item under "field" (default "ai"). With output="json" the model must answer with a JSON object, which is parsed (describe the keys in the prompt). Use for classification, extraction, summarisation and drafting text inside a workflow.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		llm := c.LLM()
		if llm == nil {
			return nil, errors.New("no AI provider is configured")
		}
		field, _ := c.String("field", 0)
		if field == "" {
			field = "ai"
		}
		mode, _ := c.String("output", 0)
		provider, _ := c.String("provider", 0)
		model, _ := c.String("model", 0)
		out, err := perItem(c, intParam(c, "concurrency", 1), func(i int, it domain.Item) ([]domain.Item, error) {
			prompt, err := c.String("prompt", i)
			if err != nil {
				return nil, err
			}
			system, _ := c.String("system", i)
			if mode == "json" {
				system = strings.TrimSpace(system + "\n\nAnswer with a single JSON object and nothing else.")
			}
			text, err := llm.Complete(c.Ctx(), nodes.CompleteRequest{WorkspaceID: c.WorkspaceID(), ProviderID: provider,
				Model: model, System: system, Prompt: prompt, JSON: mode == "json"})
			if err != nil {
				return nil, err
			}
			res := domain.Item{}
			for k, v := range it {
				res[k] = v
			}
			if mode == "json" {
				var v any
				clean := strings.TrimSpace(text)
				clean = strings.TrimPrefix(strings.TrimPrefix(clean, "```json"), "```")
				clean = strings.TrimSuffix(strings.TrimSpace(clean), "```")
				if err := json.Unmarshal([]byte(strings.TrimSpace(clean)), &v); err != nil {
					return nil, fmt.Errorf("the model did not return valid JSON: %s", truncate(text, 300))
				}
				res[field] = v
			} else {
				res[field] = text
			}
			return []domain.Item{res}, nil
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}
