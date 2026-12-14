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
