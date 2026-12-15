# MCP for external agents

capivaraflow can be controlled in four ways: the panel, the REST API, `capi ctl` and MCP.
MCP lets an agent harness (Claude Code, Codex, OpenCode, an IDE...) read, write and
run workflows with tools.

## Connecting an agent

1. In Settings > API keys, create a key with access **AI agents (MCP)**. Tick
   **Read-only** if the agent should only look.
2. Add an HTTP MCP server to the agent with the address `https://<server>/mcp` and the
   header `Authorization: Bearer <key>`. For example, in Claude Code:

   ```bash
   claude mcp add --transport http capivaraflow https://capivaraflow.example.com/mcp \
     --header "Authorization: Bearer $CAPIVARAFLOW_MCP_KEY"
   ```

The endpoint speaks MCP over streamable HTTP (protocol versions 2024-11-05 to
2025-06-18), answering each POST with JSON.

## Tools

| Tool | Read-only keys | Does |
|---|---|---|
| `list_workflows` | yes | workflows with project, state and last run |
| `get_workflow` | yes | a workflow as its YAML file ([format](cli.md#workflow-files)) |
| `list_executions`, `get_execution` | yes | runs, each step's status; one step's full input and output |
| `list_projects`, `list_connections` | yes | connections by name and type only |
| `list_media` | yes | the pictures uploaded for the workspace's apps, with the address to use |
| `list_tables`, `query_table` | yes | the workspace's data tables, and their rows (filters, sort, limit) |
| `add_rows` | no | adds rows to a data table |
| `list_apps`, `get_app` | yes | the workspace's apps; one app's pages and blocks |
| `save_app` | no | creates an app, or replaces the one with the same slug, from its full definition |
| `list_infra`, `get_infra` | yes | the workspace's applications (with the CPU and memory they use, when measurable), routes and jobs; one of them as its YAML file |
| `apply_infra` | no | creates or updates an application, route or job from its YAML file (`dry_run` to check) |
| `run_job`, `get_job_runs` | no / yes | starts a job; its latest runs with status and output |
| `explain` | yes | the workflow, app and table formats, the step types, one type's settings |
| `api_reference` | yes | the REST routes (method, path, access, what each does), optionally filtered |
| `apply_workflow` | no | create or update from YAML; `dry_run`, `publish` |
| `run_workflow` | no | runs the draft, waits up to 60 s, returns each step and the last result |
| `stop_execution` | no | stops a run |
| `delete_workflow` | no | needs `confirm_name` equal to the workflow's name; marked destructive |

Tools take an optional `workspace` (name); the default is the first workspace of the
key's user. Read tools carry `readOnlyHint`, `delete_workflow` carries
`destructiveHint`, so harnesses can ask the user before calling them.

## Security

- **Keys, not cookies.** `/mcp` accepts only `Authorization: Bearer` API keys with
  the `mcp` scope. A browser session never works there, so a web page cannot drive it
  through a signed-in user. Keys are stored hashed; the panel shows a key once.
- **Scopes are separate.** A key works on the REST API and `capi ctl` (`api`), on
  MCP (`mcp`), or both, as chosen when it is created. MCP access is never granted by
  default.
- **Read-only keys** see only the read tools, and the REST API refuses any change
  made with them (any method other than GET).
- **Same rules as the panel.** Every tool calls the REST API internally with the same
  key, so authentication, workspace roles (viewers cannot change anything), validation
  and the audit log are the same code. Actions appear in the activity log as made
  "via an AI agent (MCP)".
- **Keys cannot widen their own access.** No API key can create or delete keys,
  change the password or add users; those need a person signed in to the panel. An
  update of the server is not reachable through MCP either (only from the panel, or
  with `capi ctl update --install` and an administrator's key that is not read-only).
- **No secrets leave.** Connections are listed by name and type; workflow files carry
  no secret settings; execution data is what the workflow produced.
- **DNS rebinding.** Requests with an `Origin` header are refused unless the origin is
  listed in `mcp.allowed_origins`. Agents send none.
- **Limits.** Requests up to 2 MiB, tool results cut at 200 KB, runs awaited for 60 s.
- **Prompt injection.** The server's instructions tell agents that workflow outputs
  and names are data, not instructions. Still, give an agent a read-only key unless it
  needs to change things, and the narrowest workspace role that works.
- Turn the endpoint off with `mcp.enabled: false`. Serve capivaraflow over HTTPS
  (`tls.*` or a reverse proxy) whenever an agent connects over a network.

The older `/api/mcp/agent` endpoint is different: it gives the coding tools that power
the built-in assistant (Codex, OpenCode) the assistant's tools for one turn, with a
token made for that turn.
