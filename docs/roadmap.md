# Roadmap

Order is provisional until the owner answers the open questions in
[vision.md](vision.md#open-questions). Each phase ships working software in small
commits.

## Done

- Process core: workflows, versions, publish/activate, executions, cron and webhooks.
- Engine: queue, worker goroutines, parallel branches, JS expressions.
- Assistant:
  - tools and modes (plan/ask/auto) with risk-based approvals;
  - subagents (researcher, tester, reviewer);
  - providers: Anthropic, OpenAI-compatible, Ollama, NVIDIA, ChatGPT via Codex CLI.
- Multi-user, workspaces, RBAC, API keys, audit log.
- Envelope-encrypted vault with the master key from the environment.
- Own visual identity with three themes; i18n en/pt-BR/es.
- Editor undo/redo (including the assistant's changes); embedded code editor
  (CodeMirror) with a full-screen mode.
- Code node in JavaScript (sandboxed) or Python (opt-in, local interpreter).
- SQLite, Postgres and MySQL via bun (Postgres and MySQL not yet verified against live
  servers).

## Phase 1: foundations for infrastructure

- `install.sh`: system user, `/opt/llmflow`, systemd unit, master key in systemd
  credentials.
- **Hosts**: inventory of local and SSH hosts with labels; connection health.
- **Docker nodes** over the Engine API: images, containers, networks, volumes, logs,
  exec.
- **Check/apply** in the node contract and a plan view in executions.
- Assistant prompt and catalogue updated for infrastructure workflows.

## Phase 2: server automation and jobs

- Idempotent SSH modules: file/template, package, service, user, cron, firewall.
- Jobs in ephemeral containers (CI), git webhook trigger, artifacts.
- Ansible/Helm/kubectl integration nodes.

## Phase 3: app builder MVP

- App object (spec, versions, publish), served at `/apps/<slug>`.
- First block catalogue: table, form, detail, chart, stat, button, layout.
- Page patch tools for the assistant; bindings to workflows.
- Built-in tables (if approved).

## Phase 4: desired state and networking

- Stacks with a reconciler (self-healing, drift reports).
- Reverse proxy with automatic TLS for containers and apps.
- Multi-node `llmflow agent` with mTLS; scheduling by labels; WireGuard.

## Phase 5: catalogue growth and escape hatches

- Manifest (YAML) integrations drafted by the assistant; MCP tools as nodes;
  sub-workflows.
- Custom blocks, app eject to a standalone SvelteKit project.
- Docker image and Helm chart for llmflow itself.

## Known gaps

- Postgres and MySQL need verification against live servers.
- Node display names are English-only (not translated).
- The expression syntax mirrors a familiar `$json` style by the owner's choice; it may
  get our own syntax later.
- Data key rotation per workspace is supported by the format but not exposed.
- Python runs on the host interpreter; once container support lands it should run in
  an ephemeral container (sandboxed, with per-workflow packages).
- Undo history is per editor session (not persisted).
