package native

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// agentToolResultChars caps what one tool call adds to the conversation, so
// a few calls still fit a small model's context window.
const agentToolResultChars = 3000

// agentTool is a tool the agent step offers the model: another workflow or
// an HTTP request.
type agentTool struct {
	spec     nodes.ToolSpec
	kind     string // workflow | http
	workflow string
	method   string
	url      string
}

func aiAgent() nodes.Node {
	return define(nodes.Descriptor{
		Type: "ai.agent", DisplayName: "AI: agent with tools", Category: "ai", Icon: "sparkles", Risk: nodes.RiskWrite,
		Description: "Gives a model a task and tools (other workflows or web requests); it calls them as needed and returns its final answer.",
		Params: append([]nodes.ParamSpec{
			{Name: "prompt", Label: "Task", Type: nodes.TString, Required: true, Multiline: true, Default: "{{ $json.text }}",
				Description: "What to do for each item."},
			{Name: "instructions", Label: "Instructions", Type: nodes.TString, Multiline: true, NoExpr: true,
				Placeholder: "You answer customers of a bakery. Check stock before promising anything."},
			{Name: "tools", Label: "Tools", Type: nodes.TCollection, Fields: []nodes.ParamSpec{
				{Name: "name", Label: "Name", Type: nodes.TString, NoExpr: true, Required: true, Placeholder: "check_stock"},
				{Name: "description", Label: "What it does", Type: nodes.TString, NoExpr: true, Required: true,
					Description: "The model decides when to use the tool from this text."},
				{Name: "kind", Label: "Runs", Type: nodes.TOptions, Default: "workflow", NoExpr: true, Options: []nodes.Option{
					{Value: "workflow", Label: "Another workflow"}, {Value: "http", Label: "A web request"}}},
				{Name: "workflow", Label: "Workflow", Type: nodes.TWorkflow, NoExpr: true, ShowIf: map[string][]string{"kind": {"workflow"}}},
				{Name: "method", Label: "Method", Type: nodes.TOptions, Default: "GET", NoExpr: true, ShowIf: map[string][]string{"kind": {"http"}},
					Options: []nodes.Option{{Value: "GET", Label: "GET"}, {Value: "POST", Label: "POST"}, {Value: "PUT", Label: "PUT"},
						{Value: "PATCH", Label: "PATCH"}, {Value: "DELETE", Label: "DELETE"}}},
				{Name: "url", Label: "URL", Type: nodes.TString, ShowIf: map[string][]string{"kind": {"http"}},
					Placeholder: "https://api.example.com/stock/{product}",
					Description: "{name} is replaced by that argument. Other arguments go in the query (GET, DELETE) or the JSON body."},
				{Name: "arguments", Label: "Arguments", Type: nodes.TJSON, NoExpr: true,
					Description: `JSON schema of the arguments, e.g. {"type":"object","properties":{"product":{"type":"string"}},"required":["product"]}. Empty: one text argument "input".`},
			}},
			{Name: "maxSteps", Advanced: true, Label: "Most tool rounds", Type: nodes.TNumber, Default: 5, NoExpr: true,
				Description: "Stops the model after this many rounds of tool calls."},
			{Name: "field", Advanced: true, Label: "Output field", Type: nodes.TString, Default: "answer", NoExpr: true},
			{Name: "keepSteps", Advanced: true, Label: "Record tool calls", Type: nodes.TBoolean, Default: false, NoExpr: true,
				Description: "Adds <field>Steps with each call, its arguments and a short result."},
		}, append(aiModelParams(nil), concurrencyParam())...),
		AgentHints: `Runs a tool-calling loop per item and adds "field" (default "answer") with the model's final text. Tools are other workflows of the workspace (kind "workflow": the arguments object becomes the called workflow's input item, and the items it returns are the result) or web requests (kind "http": {name} in the URL takes that argument; the rest goes in the query for GET/DELETE or in the JSON body). For APIs that need a secret, build a small workflow with an HTTP step and a connection and offer that workflow as the tool. Needs an API provider (Anthropic, OpenAI, Ollama, NVIDIA, OpenAI-compatible such as llama.cpp started with --jinja); Codex CLI, Claude Code CLI, Antigravity CLI and OpenCode providers cannot call workflow tools. Keep tools few (1-4) with clear descriptions and simple arguments for small local models. Example: {"prompt":"{{ $json.question }}","instructions":"Answer in one short paragraph.","tools":[{"name":"order_status","description":"Looks up an order by its number","kind":"workflow","workflow":"<workflow id>","arguments":{"type":"object","properties":{"order":{"type":"string","description":"order number"}},"required":["order"]}},{"name":"weather","description":"Current weather of a city","kind":"http","method":"GET","url":"https://wttr.in/{city}?format=3","arguments":{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}}],"maxSteps":4}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		call, err := newAICaller(c)
		if err != nil {
			return nil, err
		}
		chat, ok := call.llm.(nodes.ToolLLM)
		if !ok {
			return nil, nodes.ErrNoToolCalls
		}
		instructions, _ := c.String("instructions", 0)
		field, _ := c.String("field", 0)
		if field == "" {
			field = "answer"
		}
		keep, _ := c.Bool("keepSteps", 0)
		maxSteps := intParam(c, "maxSteps", 5)
		out, err := perItem(c, intParam(c, "concurrency", 1), func(i int, it domain.Item) ([]domain.Item, error) {
			prompt, err := c.String("prompt", i)
			if err != nil {
				return nil, err
			}
			tools, err := agentTools(c, i)
			if err != nil {
				return nil, err
			}
			answer, steps, err := runAgent(c, chat, call, instructions, prompt, tools, maxSteps)
			if err != nil {
				return nil, err
			}
			res := copyItem(it)
			res[field] = answer
			if keep {
				res[field+"Steps"] = steps
			}
			return []domain.Item{res}, nil
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

var toolNameRe = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)

// agentTools reads the tools collection for item i.
func agentTools(c nodes.Context, i int) ([]agentTool, error) {
	list, err := collection(c, "tools", i)
	if err != nil {
		return nil, err
	}
	var out []agentTool
	seen := map[string]bool{}
	for n, m := range list {
		name := strings.Trim(toolNameRe.ReplaceAllString(str(m["name"]), "_"), "_")
		if name == "" {
			return nil, fmt.Errorf("tool %d needs a name", n+1)
		}
		if len(name) > 64 {
			name = name[:64]
		}
		if seen[name] {
			return nil, fmt.Errorf("two tools are named %s", name)
		}
		seen[name] = true
		t := agentTool{kind: str(m["kind"]), workflow: str(m["workflow"]), method: strings.ToUpper(str(m["method"])), url: str(m["url"])}
		if t.kind == "" {
			t.kind = "workflow"
		}
		schema, err := toolSchema(m["arguments"])
		if err != nil {
			return nil, fmt.Errorf("tool %s: %w", name, err)
		}
		t.spec = nodes.ToolSpec{Name: name, Description: str(m["description"]), Schema: schema}
		if t.spec.Description == "" {
			return nil, fmt.Errorf("tool %s needs a description so the model knows when to use it", name)
		}
		switch t.kind {
		case "workflow":
			if t.workflow == "" {
				return nil, fmt.Errorf("tool %s: choose the workflow it runs", name)
			}
		case "http":
			if t.url == "" {
				return nil, fmt.Errorf("tool %s: set the URL", name)
			}
			if t.method == "" {
				t.method = http.MethodGet
			}
		default:
			return nil, fmt.Errorf("tool %s: unknown kind %q (workflow or http)", name, t.kind)
		}
		out = append(out, t)
	}
	return out, nil
}

// toolSchema reads an arguments schema given as an object or JSON text.
func toolSchema(v any) (map[string]any, error) {
	if s, ok := v.(string); ok {
		if strings.TrimSpace(s) == "" {
			v = nil
		} else if err := json.Unmarshal([]byte(s), &v); err != nil {
			return nil, errors.New("arguments must be a JSON schema object")
		}
	}
	if v == nil {
		return map[string]any{"type": "object", "properties": map[string]any{
			"input": map[string]any{"type": "string", "description": "what to look up or do"}}, "required": []string{"input"}}, nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("arguments must be a JSON schema object")
	}
	if m["type"] == nil {
		m["type"] = "object"
	}
	if m["properties"] == nil {
		m["properties"] = map[string]any{}
	}
	return m, nil
}

// runAgent is the tool-calling loop: ask, run the tools the model asks for,
// feed back the results, until the model answers without tools or the
// rounds run out (then it is asked for its answer one last time).
func runAgent(c nodes.Context, chat nodes.ToolLLM, call *aiCaller, system, prompt string, tools []agentTool, maxSteps int) (string, []any, error) {
	byName := map[string]agentTool{}
	specs := make([]nodes.ToolSpec, 0, len(tools))
	for _, t := range tools {
		byName[t.spec.Name] = t
		specs = append(specs, t.spec)
	}
	req := nodes.ChatRequest{WorkspaceID: c.WorkspaceID(), ProviderID: call.provider, Model: call.model,
		System: system, Tools: specs, Temperature: call.temp,
		Messages: []nodes.ChatMessage{{Role: "user", Text: prompt}}}
	steps := []any{}
	for round := 0; ; round++ {
		if round == maxSteps {
			req.Messages = append(req.Messages, nodes.ChatMessage{Role: "user",
				Text: "Stop calling tools now. Give your final answer with what you have."})
		}
		resp, err := chat.Chat(c.Ctx(), req)
		if err != nil {
			return "", nil, err
		}
		if len(resp.ToolCalls) == 0 {
			return strings.TrimSpace(stripThinking(resp.Text)), steps, nil
		}
		if round >= maxSteps {
			return "", steps, fmt.Errorf("the model kept calling tools after %d rounds; raise \"Most tool rounds\" or simplify the task", maxSteps)
		}
		req.Messages = append(req.Messages, nodes.ChatMessage{Role: "assistant", Text: resp.Text, ToolCalls: resp.ToolCalls})
		for _, tc := range resp.ToolCalls {
			result, isErr := runAgentTool(c, byName, tc)
			c.Log("tool %s → %s", tc.Name, truncate(result, 200))
			req.Messages = append(req.Messages, nodes.ChatMessage{Role: "tool", ToolCallID: tc.ID, Text: result, IsError: isErr})
			var a any
			_ = json.Unmarshal(tc.Arguments, &a)
			steps = append(steps, map[string]any{"tool": tc.Name, "arguments": a, "result": truncate(result, 500), "error": isErr})
		}
		if err := c.Ctx().Err(); err != nil {
			return "", nil, err
		}
	}
}

// runAgentTool runs one call; failures go back to the model as an error
// result, so it can correct its arguments.
func runAgentTool(c nodes.Context, byName map[string]agentTool, tc nodes.ToolCall) (string, bool) {
	t, ok := byName[tc.Name]
	if !ok {
		names := make([]string, 0, len(byName))
		for n := range byName {
			names = append(names, n)
		}
		sort.Strings(names)
		return fmt.Sprintf("unknown tool %q; available: %s", tc.Name, strings.Join(names, ", ")), true
	}
	args := map[string]any{}
	if len(tc.Arguments) > 0 {
		if err := json.Unmarshal(tc.Arguments, &args); err != nil {
			return "the arguments must be a JSON object", true
		}
	}
	var res any
	var err error
	switch t.kind {
	case "workflow":
		var items []domain.Item
		items, err = c.CallWorkflow(t.workflow, []domain.Item{args})
		if err == nil {
			switch len(items) {
			case 0:
				res = "done (no output)"
			case 1:
				res = items[0]
			default:
				res = items
			}
		}
	case "http":
		res, err = agentHTTP(c, t, args)
	}
	if err != nil {
		return truncate(err.Error(), agentToolResultChars), true
	}
	if s, ok := res.(string); ok {
		return truncate(s, agentToolResultChars), false
	}
	b, _ := json.Marshal(res)
	return truncate(string(b), agentToolResultChars), false
}

var urlArgRe = regexp.MustCompile(`\{([a-zA-Z0-9_]+)\}`)

func agentHTTP(c nodes.Context, t agentTool, args map[string]any) (any, error) {
	rest := map[string]any{}
	for k, v := range args {
		rest[k] = v
	}
	// Each argument fills only its own place: one piece of the path or one
	// value of the query.
	var missing []string
	var wrong error
	fill := func(part string, escape func(string) string) string {
		return urlArgRe.ReplaceAllStringFunc(part, func(m string) string {
			name := m[1 : len(m)-1]
			v, ok := args[name]
			if !ok {
				missing = append(missing, name)
				return m
			}
			delete(rest, name)
			return escape(str(v))
		})
	}
	path, query, _ := strings.Cut(t.url, "?")
	target := fill(path, func(v string) string {
		if v == "." || v == ".." {
			wrong = fmt.Errorf("%q cannot be part of the address", v)
		}
		return url.PathEscape(v)
	})
	if query != "" {
		target += "?" + fill(query, nodes.QueryEscape)
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("missing argument(s): %s", strings.Join(missing, ", "))
	}
	if wrong != nil {
		return nil, wrong
	}
	u, err := url.Parse(target)
	if err != nil {
		return nil, err
	}
	q := nodes.QueryOf(u)
	var body any
	if t.method == http.MethodGet || t.method == http.MethodDelete {
		for _, k := range slices.Sorted(maps.Keys(rest)) {
			q.Set(k, str(rest[k]))
		}
	} else {
		body = rest
	}
	u.RawQuery = q.Encode()
	code, out, _, err := doJSON(c.Ctx(), nil, t.method, u.String(), nil, body)
	if err != nil {
		return nil, err
	}
	if code >= 400 {
		return nil, statusErr(code, out)
	}
	return out, nil
}
