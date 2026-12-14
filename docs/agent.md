# The AI assistant

The assistant builds workflows by chatting with the user while they watch the canvas.
It lives in [`internal/agent`](../internal/agent).

## Turn loop

1. `Agent.Send` stores the user's message and starts a goroutine for the turn. Each
   conversation has at most one active turn; `Stop` cancels it.
2. `loop()` resolves the provider and model (per message, chosen in the UI). It then
   streams the model's answer with the tool list and runs the requested tools. Tool
   results are fed back until the model stops calling tools or the iteration limit
   is hit.
3. Every step (text, thinking, tool call, tool result) is persisted as `llm.Part`s and
   published on the event bus, so the UI renders it live and after a reload.

The system prompt (`prompt.go`) is stable so providers can cache it. Per-turn facts
(mode, graph revision) travel in a hidden context note.

## Tools

| Tool | Purpose |
|---|---|
| `get_workflow` | current graph, compact |
| `search_node_types`, `get_node_type` | discover nodes and read their parameter schema and `AgentHints` |
| `apply_patch` | change the graph through domain patch operations, validated server-side; also adds canvas notes (`add_note` with `around` frames a part of the workflow, which the prompt asks for in workflows of more than about six steps) |
| `set_workflow_info` | rename, describe |
| `pin_data` | pin sample output on a node (for example, a webhook trigger) |
| `run_workflow`, `get_execution` | test and inspect |
| `list_workflows` | find existing workflows (and which are callable) to reuse with `flow.call` |
| `list_tables`, `query_table` | see the workspace's data tables and check what a workflow stored |
| `create_table` | create a data table (blocked in plan mode); `table.insert`/`table.upsert` can also create it |
| `list_apps`, `get_app`, `save_app` | read and build low-code apps from blocks (`save_app` is blocked in plan mode). The block reference is `domain.AppGuide`; the prompt tells the assistant to keep data in tables and screens in apps, never HTML from a Code step |
| `list_infra`, `get_infra`, `apply_infra`, `run_job`, `get_job_runs`, `check_route` | see and change applications, routes and jobs through YAML files (`internal/infra.Manager`, the same path as the API and `ctl apply`). `apply_infra` checks the file with a dry run first, does nothing when it is unchanged, and otherwise asks the user to approve the change (an `infra` interaction showing the YAML) unless the conversation is in auto mode; `run_job` asks the same way. Both are blocked in plan mode. `check_route` sends a GET through the router in-process, as a visitor would |
| `list_credentials`, `request_credential` | use existing connections, or ask the user for a new one through a secure form; the agent never sees secrets |
| `ask_user` | structured questions with options |
| `fetch_url` | read documentation pages |
| `delegate_task` | start a subagent |

## Modes (chosen by the user per message)

| Mode | Behaviour |
|---|---|
| `plan` | talk and propose; no graph changes, no runs |
| `ask` | every patch needs the user's approval |
| `auto` | edits the draft freely |

Running a workflow asks for approval based on node **risk** (`nodes.Risk`):
- `destructive` nodes always need approval;
- `write` nodes need approval except in `auto` mode;
- `read` nodes never do.

Approvals, questions and connection requests are **interactions**, shown as cards in the
chat. `Resolve` answers them. Publishing is always done by the user.

## Subagents

`delegate_task {role, title, task}` starts a child run with its own private history and
a restricted tool list. Several delegations in one model response run in parallel.

| Role | Tools | Use |
|---|---|---|
| researcher | search/get node types, get_workflow, list_credentials, list_workflows, list_tables, query_table, fetch_url | learn an unknown API |
| tester | + apply_patch, pin_data, run_workflow, get_execution | test-and-fix cycles |
| reviewer | get_workflow, get_node_type, get_execution, list_credentials | risk review before finishing |

Each role can use its own provider and model (`Options.Subagents`, kept in the browser).
The subagent's record (steps, report) is stored in the tool result's `Meta`, which is
never sent to models. The UI shows it as a collapsible block.

## Provider groups

`llm.Kinds` (`internal/llm/kinds.go`) describes every provider kind: name, whether it
needs a key or a base URL, a model hint, and its **access**:
- `api`: official HTTP APIs (Anthropic, OpenAI, NVIDIA, Ollama, OpenAI-compatible) that
  need only a key or a server address;
- `cli`: coding tools installed on the server that llmflow adapts (Codex CLI, OpenCode),
  with their own login, plan and agent loop.

`GET /api/v1/provider-kinds` returns the catalog, with `installed` for CLI kinds
(looked up on `PATH`); the providers list carries `access` and `installed` too. The
settings screen and the model picker show the two groups apart, and provider creation
validates against the catalog. A new kind is added there first.

## Small local models (compact mode)

Before each run the assistant asks self-hosted servers how large the model's context
window is: llama.cpp answers `/props` (also through its model router), Ollama answers
`/api/show` (`num_ctx`, 4096 when the model sets none). Cloud APIs are not asked. Below
24,576 tokens the run is compact (`internal/agent/compact.go`):

- a short prompt instead of the full builder prompt;
- 11 tools (search and read node types, read and patch the workflow, name it, run it,
  read an execution, ask the user, list connections and tables, create a table); no
  infrastructure, apps or subagents;
- answers capped at 2048 tokens (a quarter of the window when smaller);
- tool results cut (old ones hard) and the oldest turns dropped so the conversation fits,
  always restarting at a plain user message. The stored conversation is not changed.

Prompt and tools take about 2,200 tokens instead of about 7,900.

## External agents (Codex CLI, OpenCode)

Providers implementing `llm.ExternalAgent` run their own loop. llmflow uses this to work
with a ChatGPT plan through the official Codex CLI (`codex exec --json`), and the flow
is:
1. Each turn binds a random bearer token to the run and passes it with the MCP URL
   (`/api/mcp/agent`).
2. Codex calls our tools over MCP JSON-RPC. The handlers, modes and approvals are the
   same as for built-in providers.
3. The Codex thread id is stored as a `session` part, so later turns resume the same
   thread.
4. Codex's own shell, browser and file tools are disabled by flags.

OpenCode (`llm/opencode.go`) works the same way through `opencode run --standalone
--format json`, so each turn gets a private OpenCode server with the llmflow token in its
environment. llmflow writes a project `opencode.json` into a directory keyed by the
instructions (so resumed sessions find it again):
- an `llmflow` agent whose `system` is llmflow's prompt (it replaces OpenCode's own);
- `permissions`: deny `*`, then allow `llmflow_*`, so only llmflow's MCP tools run;
- the `llmflow` remote MCP server with `Authorization: Bearer {env:LLMFLOW_MCP_TOKEN}`.

Inside workflows, these providers serve plain completions only: the `ai.agent` step
(tool calls to other workflows and web requests) needs an API provider, and says so
when given Codex or OpenCode.

OpenCode resolves its project from `$PWD`, so the adapter sets it. Models are
`provider/model` as `opencode models` lists them, using the logins of the user llmflow
runs as (`opencode auth login`).

## Adding a tool

1. Declare it in `baseTools()` (`tools.go`): name, description written for the model,
   and JSON schema.
2. Implement the handler and register it in `allHandlers()`.
3. Decide which subagent roles may use it (`subRoles[].Tools`).
4. Add an i18n label `tool.<name>` (en, pt-BR, es) for the chat UI.
5. Test it with the scripted fake provider in `agent_test.go`.
