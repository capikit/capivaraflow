# Roadmap

Decisions behind this order are in [vision.md](vision.md#decisions-owner-2026-12-12). Each phase ships working software in small
commits.

## Order now (owner, 2026-12-14)

Depth before breadth:

1. **Container engine maturity**: what runc, Podman and Moby do by default, studied
   from their source and written our own way (hardening and UDP between containers
   done; next: log rotation, signals and stop, layer edge cases, multi-user ranges).
2. **Infrastructure at k3s maturity**: applications that stay up the way they would on
   Kubernetes (probes, rollouts and rollbacks, resource limits, restarts with backoff,
   secrets and config, volumes that survive, routes with TLS).
3. **Workflows, the main product**: many ready, specialist nodes with rich options, so
   the assistant assembles pieces instead of writing code.

## Done

- The install script installs only the binary (a laptop for `llmflow ctl` gets no
  service); `llmflow service install|start|stop|status|logs|uninstall` sets up and runs
  the systemd service, and machines without systemd get a hint instead of a failure.
- `llmflow ctl` without copying keys: on the server it reads `data_dir/ctl.yaml` (like
  k3s.yaml); elsewhere `llmflow ctl login URL` signs in through the browser.
- Manifests folder (k3s style): YAML files in `data_dir/manifests` (a subfolder per
  workspace) applied through the API when they change.
- Workspace quotas (Kubernetes ResourceQuota): CPUs, memory and replicas per
  workspace, enforced for applications and job runs, set by instance administrators.
- Backups of the whole server (k3s etcd-snapshot style): one `.tar.gz` with the SQLite
  database, the workspaces' tables, named volumes, certificates and modules, on a cron
  schedule (newest N kept) or on demand from Settings, `llmflow ctl backups` or the API;
  offline `llmflow backup restore` moves what it replaces aside.
- Per-object event history for applications, jobs and routes (Kubernetes-style
  events with merged repeats, bounded and expiring), in the API, `llmflow infra
  events`/`describe` and the Infrastructure page.

- Process core: workflows, versions, publish/activate, executions, cron and webhooks.
- Engine: queue, worker goroutines, parallel branches, JS expressions.
- Assistant:
  - tools and modes (plan/ask/auto) with risk-based approvals;
  - subagents (researcher, tester, reviewer);
  - providers: Anthropic, OpenAI-compatible, Ollama, NVIDIA, ChatGPT via Codex CLI.
- Multi-user, workspaces, RBAC, API keys, audit log.
- Per-project activity (audit of edits, runs and infrastructure changes, CSV export) and
  stored step logs.
- Envelope-encrypted vault with the master key from the environment.
- Own visual identity with three themes; i18n en/pt-BR/es.
- Editor undo/redo (including the assistant's changes); embedded code editor
  (CodeMirror) with a full-screen mode.
- Code node in JavaScript (sandboxed) or Python (opt-in, local interpreter).
- SQLite, Postgres and MySQL via bun (Postgres and MySQL not yet verified against live
  servers).

## Phase 0.5: organisation (done)

- Projects and nested folders; existing workflows moved to a default project.
- "When called by another workflow" trigger and "Call workflow" block.
- Assistant can list workflows across projects to reuse them.
- Next: drag and drop between folders; connections and variables scoped to a project;
  apps and stacks as project items.

## Phase 1: foundations for infrastructure

- `install.sh` (done, `deploy/install.sh`): system user, `/opt/llmflow`, systemd unit
  with cgroup delegation, master key in systemd credentials, AppArmor profile for user
  namespaces. It runs as `curl | bash`, downloads releases checked against `SHA256SUMS`, and is idempotent. Releases are built by GitHub Actions on `v*` tags; administrators approve updates in the app.
- **Control plane on the local machine** first; hosts inventory (local now; remote
  workers later) with labels and health.
- **Built-in container engine** (done): rootless namespaces + overlayfs + cgroups v2,
  own OCI registry client; Docker as an optional engine.
- **Services** (done): desired state, replicas, restart policies with backoff, rolling
  updates, load-balanced service ports, Infrastructure page, startup/readiness/liveness
  checks (http, tcp, exec) and per-application stop signal, grace period and log
  rotation (also on jobs), revision history (last 10) with manual rollback and
  automatic rollback of updates that miss their progress deadline or crash-loop. Next: ingress (host/path routing and TLS through llmflow's own HTTP server), service
  discovery between services, exec, seccomp, private-registry credentials for services.
- **Docker nodes** over the Engine API: images, containers, networks, volumes, logs,
  exec. (done: idempotent run/ensure with `changed`/`action` results)
- **Check/apply** in the node contract and a plan view in executions.
- Code block runs any language through runtime images (open-ended language list).
  (done: Python, Node.js, Shell, Go, Ruby, PHP built in; `code_runtimes` adds more;
  next: per-workflow packages/dependencies)
- Simplified Deployments, Services and Ingress managed by llmflow (internal or public).
- Kubernetes integration nodes for external clusters.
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
- Worker nodes (llmflow on other machines) joining the control plane over mTLS;
  scheduling by labels; high availability; WireGuard.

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
