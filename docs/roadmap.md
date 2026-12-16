# Roadmap

Decisions behind this order are in [vision.md](vision.md#decisions-2026-12-12).
Everything ships as working software in small commits. Releases before v1 (v0.x) are
betas: nothing in them is promised to stay. v1 is cut when everything planned here is
built, tested and has run in production.

## Order (2026-12-14)

Depth before breadth:

1. **Container engine maturity**: what runc, Podman and Moby do by default, studied
   from their source and written our own way.
2. **Infrastructure at k3s maturity**: applications that stay up the way they would on
   Kubernetes, on one server.
3. **Workflows, the main product**: many ready, specialist nodes with rich options, so
   the assistant assembles pieces instead of writing code.
4. **Apps**: escape hatches.

## What is left

### 1. Container engine

Done: hardening (capabilities, seccomp, masked kernel files), users mapped from a
subordinate range, shared layers with the overlay edge cases, signals and stopping,
log rotation, exec, private networks with TCP and UDP and DNS by name, published
ports, cgroup limits and usage, image builds with a cache, unused image collection,
private registries, and images kept to the workspaces that may have them.

- Nothing planned is open. New work comes from running real software on it.

### 2. Infrastructure

Done: applications (replicas, probes, rolling updates, rollback, restart with
back-off, secrets and files), routes with TLS (own certificates, ACME, and a DNS-proved wildcard certificate for servers on a private network), jobs
(schedule, retries, concurrency policy), volumes, events, quotas, backups, the
manifests folder, `apply` with a dry run, check runs of workflows with a plan (what
each infrastructure step would change), service install through `capi server service`.

- Nodes for external Kubernetes clusters, Helm and kubectl.

### 3. Workflows

Done: triggers (manual, schedule, webhook, form, feed, called, error), flow control,
data shaping, AI steps, tables, SQL databases, HTTP, e-mail, Telegram, SSH command and idempotent SSH modules (file, line, packages, service, user, cron, firewall; they honour check runs),
containers, applications and jobs, Docker, AWX and Jenkins; code in any language in
a container; media steps (text to speech, pictures, videos kept in volumes).

- Many more specialist nodes.
- CI: done: the git trigger (GitHub, GitLab, Gitea/Forgejo), getting the code into a volume, building an image from
  a workflow, marking a commit on GitHub. Left: artifacts kept per run, marking commits on GitLab and Gitea, cloning
  over SSH.
- Drag and drop between folders; connections and variables scoped to a project.
- Per-workflow packages for Code steps.

### 4. Apps

Done: apps served at `/apps/<id>` (internal or public), the block catalogue, the
visual editor, bindings to tables and workflows, the assistant's page tools. Pages are
made of sections with their own style; the app has a theme; the editor has a layers
outline, a style tab, phone/tablet/desktop preview with per-screen hiding, undo/redo,
copy/paste and ready-made sections; dashboards have page filters (period, choice,
search), a refresh interval, gauges, stacked series, sparklines and colour limits.

- Different sizes and positions per screen (today a block can only be hidden on one).
- Dragging a block from one section to another (today: copy and paste).
- Custom blocks.
- Eject to a standalone SvelteKit project.

#Sharing a server: apps open by id and get their public address from a route, a route's
address belongs to one workspace, capivaraflow's own workspace ("system") holds the panel's
route, and accounts come from single-use invite links. An app behind a route is shown
at the route's own address (domain or path), its pages under it. Still open: a
members-only app on its own domain has nowhere to sign in (cookies are per host), and there is
no disk or execution quota per workspace.

## Later, when it is needed

Not planned now (2026-12-14): capivaraflow runs on one server for one team.

- More than one machine: workers that join the control plane over mTLS, scheduling by
  labels, high availability, WireGuard between hosts.

### Known gaps

- Postgres and MySQL as capivaraflow's own database need verification against live
  servers.
- Node display names are English in the API (the interface translates the catalogue).
- Data key rotation per workspace is supported by the format but has no command.
- Undo history is per editor session (not persisted).
- The expression syntax mirrors a familiar `$json` style on purpose; it may
  get our own syntax later.

### Before v1

- End-to-end scenarios built by the assistant (a video factory with a results panel).
- Running in production.
- Then the first tag and release; maybe a Docker image and Helm chart of capivaraflow.

## Done, by area

- **Process core**: workflows, versions, publish/activate, executions, cron and
  webhooks; queue, worker goroutines, parallel branches, JS expressions; sub-workflows;
  projects and nested folders.
- **Assistant**: tools and modes (plan/ask/auto) with risk-based approvals; subagents
  (researcher, tester, reviewer); summaries of long conversations; providers:
  Anthropic, OpenAI-compatible, Ollama, NVIDIA, ChatGPT via Codex CLI.
- **Accounts**: multi-user, workspaces, RBAC, API keys, audit log, per-project
  activity; envelope-encrypted vault with the master key from the environment.
- **Data**: each workspace's own tables (a database apart from capivaraflow's), external
  SQL databases; SQLite, Postgres and MySQL for capivaraflow itself through bun.
- **Interface**: own visual identity with three themes; i18n en/pt-BR/es; editor
  undo/redo; embedded code editor.
- **Operations**: `deploy/install.sh` installs the binary, `capi server service` runs the
  systemd service; updates approved in the app; `capi` with `data_dir/ctl.yaml`
  on the server and browser sign-in elsewhere; backups and offline restore; manifests
  folder; MCP server.
