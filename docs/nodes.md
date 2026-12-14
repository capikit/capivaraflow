# Nodes and connections

A node is anything that can appear on the canvas. Every node implements one interface
([`internal/nodes/nodes.go`](../internal/nodes/nodes.go)):

```go
type Node interface {
    Descriptor() Descriptor            // what the UI renders and the agent reads
    Execute(c Context) (Result, error) // items in, items per output port out
}
```

## Descriptor

| Field | Meaning |
|---|---|
| `Type` | stable id, `<family>.<action>` (`http.request`, `ssh.command`). Never rename a published type; add a new version instead |
| `DisplayName`, `Description` | our own wording, never copied from other products |
| `Category` | `trigger`, `logic`, `data`, `ai`, `infra`, `communication`, `http`. Drives grouping |
| `Layer` | `flow`, `data`, `apps` or `infra`: the part of llmflow the step belongs to, shown by its wire colour and palette tab. Empty: `infra` for the infra category, `flow` otherwise |
| `Product` | Only for integrations with an outside product (`Docker`, `Telegram`, `Jenkins`, `AWX`): the palette lists them under Integrations by product. The rest of the interface never names other products |
| `Kind` | `trigger`, `action` or `logic` |
| `Risk` | `read`, `write` or `destructive`. Drives approvals (see [agent.md](agent.md)). Be honest: anything that changes external state is at least `write` |
| `RiskBy` | refines `Risk` by a parameter value (`operation`: list is read, remove destructive). `Risk` stays the highest level; `nodes.RiskFor` gives one node's level |
| `Params` | `ParamSpec` list. Code parameters set `Language`, or `LanguageFrom` (a sibling parameter that chooses the language) plus `LanguageDefaults` (starter code per language). Types: `string`, `number`, `boolean`, `options`, `json`, `code`, `collection`, `keyvalue`, `workflow` (a picker of the workspace's workflows). `ShowIf` hides fields conditionally, and `Secret` renders a password field |
| `Inputs`, `Outputs`, `DynamicOutputs` | port names; `main` is the default |
| `Credentials` | accepted connection types |
| `AgentHints` | usage notes and examples **for the model only**; write them carefully, since small models depend on them |

## Native node or module?

Compile a node into llmflow only when it needs what a module cannot reach: the engine,
containers, the user's tables, SSH, or several outputs. An integration that calls a web
API with a secret is a **module** ([modules.md](modules.md)): a `module.yaml` in
`modules/`, installed at run time, which keeps the binary small.

## Writing a native node

Native nodes live in `internal/nodes/native` (integrations) or `internal/nodes/core`
(logic, data and triggers). Pattern:

```go
func dockerRun() nodes.Node {
    return define(nodes.Descriptor{
        Type: "docker.run", DisplayName: "Docker: run container", Category: "infra", Product: "Docker",
        Icon: "container", Risk: nodes.RiskWrite,
        Description: "Starts a container from an image.",
        Credentials: []string{"dockerHost"},
        Params: []nodes.ParamSpec{{Name: "image", Label: "Image", Type: nodes.TString, Required: true}},
        AgentHints: "…",
    }, func(c nodes.Context) (nodes.Result, error) {
        out, err := perItem(c, 1, func(i int, it domain.Item) ([]domain.Item, error) {
            image, _ := c.String("image", i)
            // … do the work with c.Ctx() for cancellation
            return []domain.Item{{"id": "…"}}, nil
        })
        return nodes.Main(out), err
    })
}
```

To finish a node:
1. Register it in `All()` and any connection types in `Credentials()`.
2. Use `c.Ctx()` for every network call, so timeouts and stop work.
3. Return clear errors that tell the user what to fix; the agent reads them too.
4. Add the icon to `internal/ui/web/src/lib/node-meta.ts` if it is new.
5. Add a test for the logic that does not need the external system.

## AI steps

The AI steps live in `internal/nodes/native/ai_*.go` and reach models through
`Context.LLM()` (the `llm.Manager`). Each takes `provider`, `model` (empty: workspace and
provider defaults, as in `ai.llm`) and `temperature`. They are written to work with small
local models (llama.cpp with a 2B–4B model and an 8k context) as well as large hosted ones:

| Type | What it does |
|---|---|
| `ai.llm` | free prompt, text or JSON answer |
| `ai.classify` | one output per category (`DynamicOutputs` on `categories`) plus `fallback` for "none fits", empty text or an unusable answer; optional several categories and a confidence score |
| `ai.sentiment` | the same logic with positive/neutral/negative by default (custom list allowed) and an optional strength score |
| `ai.extract` | fields (string, number, boolean, date, list; description; required) become an object on the item |
| `ai.summarize` | per item or all items together; map-reduce in parts of `chunkChars` for long input; length, style (paragraphs or bullets), language |
| `ai.translate` | target and optional source language, keeps formatting, translates long texts in parts and joins them with the original whitespace |
| `ai.agent` | tool-calling loop with tools that are other workflows (`CallWorkflow`) or web requests, at most `maxSteps` rounds, then asks for the final answer |

How they stay reliable with small models (`ai_kit.go`):
- prompts are short, and long text is cut (`maxChars`) or split (`splitChunks`) to fit;
- answers that must be JSON send `CompleteRequest.Schema`: OpenAI-compatible servers get
  `response_format: json_schema` (llama.cpp turns it into a grammar), Anthropic gets
  structured outputs, other providers ignore it. Schemas list every key in `required`
  and make optional values nullable, as strict mode needs;
- the answer is parsed leniently (reasoning tags, code fences, text around the JSON,
  trailing commas, numbers written as text such as `R$ 1.234,50`, `yes`/`no`), checked,
  and retried once with the reason when it is wrong;
- when the server rejects a schema or temperature (HTTP 400/422), the manager sends the
  request once more without them.

`ai.agent` needs `nodes.ToolLLM` (`Manager.Chat`); API providers support it, while Codex CLI
and OpenCode providers return `nodes.ErrNoToolCalls`. Tool results are cut to 3000
characters each. `TestAILocalModel` runs the steps against a real server when
`LLMFLOW_TEST_LLM_URL` and `LLMFLOW_TEST_LLM_MODEL` are set; unit tests use a fake LLM.

## Connections (credential types)

A `CredentialType` describes a secret form (fields, and which fields are secret). Values
are encrypted by the vault ([security.md](security.md)) and given to nodes only through
`c.Credential()`. Secret fields are never returned by the API.

## Planned node sources

The `Descriptor.Source` field anticipates more node origins:
- **manifest**: declarative YAML or JSON integrations (HTTP calls described as data);
- **script**: JavaScript nodes;
- **mcp**: tools from external MCP servers.

The engine treats all sources the same way. See [roadmap.md](roadmap.md).
