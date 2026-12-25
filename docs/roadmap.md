# Roadmap

Decisions behind this order are in [vision.md](vision.md#decisions-2026-12-12).
Everything ships as working software in small commits. Releases before v1 (v0.x) are
betas: nothing in them is promised to stay. v1 is cut when everything planned here is
built, tested and has run in production.

## Direction (2026-12-21)

Decided with the owner. It sits above the order below and wins where they differ.

**What capivaraflow is for.** Someone talks to the assistant, the thing is built inside
the platform, it is visible in one place and it keeps itself running. Workflows, apps
and infrastructure are the three parts of that; the single binary, low resource use
and one place for everything are how it is done. It must stay simple enough for one
person to maintain.

**What gets built.** A feature enters when it passes at least one of these:

- it shortens the way from asking the assistant to having something running;
- it lowers the upkeep of a server instead of adding to it;
- it makes capivaraflow more useful, or safer, for other people to run (2026-12-24, in
  place of what the owner would use or learn from).

Ideas from Kubernetes are welcome when they pass this; kinds and options added only
to match it are not.

**Architecture.**

- *Two planes.* The management plane is the panel and its API on capivaraflow's own
  port (7731 by default), served by the core itself and never through domains, so a
  wrong domain or certificate cannot lock the administrator out. The
  application plane is the public ports (80, 443 and published ports), run by domains.
  The panel may also have a domain; the management port stays.
- *One binary, several roles* (as k3s does): `server` (the core: database, container
  engine, orchestrator, domains), `worker` (runs workflows) and `assistant` (the
  assistant's turns). The roles talk through an interface, never through shared
  memory. By default they run together in one process; as an option the core starts
  `worker` and `assistant` as containers of the `system` workspace on its own engine,
  with the binary itself as the image (nothing is downloaded), where they show on the
  Infrastructure page like any other container.
- *The core depends on nothing.* It keeps the embedded SQLite database and creates
  everything else. capivaraflow does not run a Postgres, Redis or etcd for itself. A
  Postgres the core starts from a file on disk before anything else may be tried later
  as an option, off by default.
- *Few things to know in infrastructure* (2026-12-24, replaces the layer of intent steps).
  A container, a domain, a job, a volume and a secret are what people and the assistant
  work with; templates fill in what they would have to look up; the finer kinds are there
  for who needs them.

**Order of work.**

1. *(Done 2026-12-21.)* Foundation: SQLite with separate readers, the test standard back with a fast
   pull request cycle, the assistant's turn state (and why a turn ended) kept in the
   database.
2. The assistant as its own role of the binary, together or as a system container.
   *Done so far (2026-12-22):* the model loop behind an interface and
   `roles.assistant: process` (a process the server starts). *Left:* the same process
   as a container of the `system` workspace on the built-in engine, and subagents and
   summaries on the role's side.
3. *(Done 2026-12-22: `routes.own_port`.)* The two planes: the management port apart from the domains.
4. A dependable assistant, measured on real requests on every release. *Done so far
   (2026-12-25):* the measure (`scenarios/`, `capi workflow assistant check`), which uses
   what was built instead of only looking at it; seven requests measured with a hosted
   model, and what they showed fixed: the assistant looks over its work before it ends,
   tests each way a run can go, and builds workflows from any screen. *Left:* the same
   round on every release, with the model people use.
5. Workers as their own role. *Done so far (2026-12-22):* `roles.worker: process`, the
   steps that only compute in a process the server starts. *Left:* steps of modules,
   and the role as a container of the `system` workspace.
6. A server that looks after itself. *Done (2026-12-22):* secrets with generated keys,
   containers that sleep when nobody uses them and wake on the next connection (`sleepAfterMin`),
   and a default memory limit for containers that set none
   (`containers.default_memory_mb`). Firewalls as resources
   (`kind: firewall`, `kind: addresses`): who may come in, with lists that
   keep themselves current and an observe mode.
7. *(Done 2026-12-24.)* Infrastructure as simple as docker, looked after as Kubernetes: one
   kind `container` in place of pod and deployment, the domain says where it leads in
   place of the route, templates outside the binary, and `show` with the path, the cause and
   what solves it.
8. *(Done 2026-12-24.)* A measured proof of an embedded Caddy as the front door: not kept.
   The proxy stays capivaraflow's own, and certmagic gets and renews the certificates.
9. Ready for v1: see [Before v1](#before-v1).

**On hold until asked for:** more than one machine, more kinds copied from Kubernetes,
local models, more multi-user work (workspaces, roles and invites stay as they are),
ejecting an app to a standalone project, custom blocks, steps for external Kubernetes
and Helm.

## Order (2026-12-14)

Depth before breadth:

1. **Container engine maturity**: what runc, Podman and Moby do by default, studied
   from their source and written our own way.
2. **Infrastructure at k3s maturity**: containers that stay up the way they would on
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

Done: the resource model rebuilt on one catalog (2026-12-18, see
[infrastructure.md](infrastructure.md)) and made simpler (2026-12-24): containers (copies,
health checks, rolling or recreate updates, rollback, restart with back-off), services,
domains with TLS (own
certificates, ACME, and a DNS-proved wildcard certificate for servers on a private
network), jobs (schedule, retries, concurrency policy), volumes, secrets, configs,
networks, images and builds; one grammar for every kind (`capi <kind> <verb>`, generic
REST routes, MCP and assistant tools, one page list per kind), `apply`/`diff` that merge
instead of replacing, port-forward and requests from inside; events, quotas, backups,
the manifests folder, check runs of workflows with a plan (what each infrastructure step
would change), service install through `capi local`; workflows that own the
resources their steps declare (attach, detach, resources with no owner); domains by
name, wildcard and path with an access log, and published ports; helper containers (once
and beside), pause, resume, signals and limits changed while running; templates.

- Nodes for external Kubernetes clusters, Helm and kubectl.
- **Resources under pressure** (designed 2026-12-16). So a heavy container (a local
  model, a voice server) does not hold the server's memory all day nor take it down.
  Done (2026-12-22, see [infrastructure.md](infrastructure.md)): a container sleeps
  after `sleepAfterMin` minutes with no connection and the next connection wakes it
  (events *Asleep* and *Woken*), and a container that sets no memory limit gets the
  server's default (`containers.default_memory_mb`). Still open:
  - *Autoscaling*: the counters that put a container to sleep could later scale it
    between a `min` and a `max` number of copies.
  - *Default limits per workspace* (LimitRange): the default memory is one value for
    the server; add a default per workspace, a default CPU, and a maximum per
    container.
  - *Priority on memory pressure*: a `priority` per container (`critical`,
    `normal`, `low`; jobs default to `low`). Set as `memory.oom.group` and
    `oom_score_adj` on the cgroup, so the kernel kills low ones first, and watched
    through cgroup `memory.events`/PSI: under pressure capivaraflow puts idle
    low-priority containers to sleep before the kernel has to kill anything.
    capivaraflow itself is never chosen.
- **Firewalls: what is left** (the first part is done, 2026-12-22: `kind: firewall`
  and `kind: addresses`, see [infrastructure.md](infrastructure.md#who-may-come-in-allow-deny-and-firewalls)).
  Still open, to be decided with the owner before building:
  - *The panel's own domain* and who may reach it (today a firewall never covers
    capivaraflow's pages).
  - *`trusted_proxies` from a list*, so the proxy's ranges are typed once.
  - *Proof that a request came through the proxy* (mTLS from the proxy), so another
    account at the same provider pointed at the server is refused too.
  - *The system's packet filter*, only if refusing inside capivaraflow proves not
    enough: a root-owned unit that manages its own nftables table and nothing else.
  - *Outbound rules per workspace or container*, on the embedded network stack.
- **Later from Kubernetes, when a real need shows**: network policies between the
  containers of a workspace (on our own network stack), a pre-stop hook.
- **Local models** (idea 2026-12-16; **on hold**, decided 2026-12-16: not built as
  first proposed, and never the default provider). Running open models (GGUF from
  Hugging Face on a pinned, MIT llama.cpp server image, as a managed container that
  sleeps when idle and has a memory limit, shown as a provider of kind `local`) only pays off
  on servers with room to spare. Measured on the reference server (2 vCPU, 8 GB,
  no GPU, with a voice server holding about 6 GB): a 4B model at Q4 needs 3 GB plus
  its context cache and does not fit; on 2 cores it would write about 5 to 8 tokens a
  second and take minutes just to read the assistant's 15k-token prompt, while
  holding every core the workflows need; and a 4B model is too weak to build
  workflows (large hosted models still make mistakes there). When it comes back:
  - optional, never downloaded by default; downloads need the owner's OK each time;
  - for small, short tasks only: classify, extract fields, name conversations,
    summaries, embeddings (small embedding models of under 1 GB run well on a CPU),
    and as the last fallback when hosted providers are down or out of quota;
  - the panel says up front how much memory and how many cores a model needs and
    refuses one that would not fit next to the running containers;
  - it relies on containers that sleep when idle (done, above), so the model and
    other heavy ones sleep while unused.
  - Same idea later for speech, pictures and transcription (a runtime image per kind).
- **AI that works from the first minute** (idea 2026-12-16, not started). Free, with
  no local model:
  - *Guided setup*: a fixed wizard on first start helps the person add a provider
    from a free tier that needs only a sign-up (opens the provider's page, the key is
    typed into a form field and goes straight to the vault, then it is tested and set
    as default). The key never enters a conversation or a model's context.
  - *Routing with fallbacks*: each task goes to a fitting model (a small model for
    short steps, a large model for building workflows) with a chain of fallbacks
    (busy, quota exhausted, no internet → next provider; model lists in a field
    already fall back), and the panel shows which model answered and how much free
    quota is left. No shared capivaraflow key is ever shipped.

### 3. Workflows

Done: triggers (manual, schedule, webhook, form, feed, e-mail, git, called, error, and the
triggers of modules), flow control,
data shaping, AI steps, tables, SQL databases, HTTP, e-mail, SSH command and idempotent SSH modules (file, line, packages, service, user, cron, firewall; they honour check runs),
containers and jobs, Docker; code in any language in
a container; Telegram, Jenkins, AWX and dozens of other products as official modules.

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

Sharing a server: apps open by id and get their public address from a domain, a
domain belongs to one workspace, capivaraflow's own workspace ("system") holds the panel's
domain, and accounts come from single-use invite links. An app a domain leads to is shown
at that address (or path), its pages under it. Still open: a
members-only app on its own domain has nowhere to sign in (cookies are per host), and there is
no disk or execution quota per workspace.

## Later, when it is needed

Not planned now (2026-12-14): capivaraflow runs on one server for one team.

- More than one machine: workers that join the control plane over mTLS, scheduling by
  labels, high availability, WireGuard between hosts.

### Known gaps

- Postgres and MySQL as capivaraflow's own database need verification against live
  servers.
- SQLite is the default database (as k3s does); Postgres is an external option for
  many machines, never a container capivaraflow runs for itself (decided 2026-12-16).
- Node display names are English in the API (the interface translates the catalogue).
- Data key rotation per workspace is supported by the format but has no command.
- Undo history is per editor session (not persisted).
- The expression syntax mirrors a familiar `$json` style on purpose; it may
  get our own syntax later.

### Before v1

- End-to-end scenarios built by the assistant (a video factory with a results panel).
- Running in production.
- A firm module format (2026-12-24): what a module can do is defined and does not break
  afterwards, so a new step rarely needs a change in the program. Near v1 the official
  modules move to one repository, `capikit/capivaraflow-modules`, and come out at their own
  pace. The interface stays in this one.
- Then v1 (the 0.x releases are betas); maybe a Docker image and Helm chart of capivaraflow.

## Done, by area

- **Process core**: workflows, versions, publish/activate, executions, cron and
  webhooks; queue, worker goroutines, parallel branches, JS expressions; sub-workflows;
  projects and nested folders.
- **Assistant**: tools and modes (plan/ask/auto) with risk-based approvals; subagents
  (researcher, tester, reviewer); summaries of long conversations; providers:
  Anthropic, OpenAI-compatible, Ollama, NVIDIA, Groq, Gemini, Cerebras, OpenRouter, ChatGPT via Codex CLI, Claude plans via
  Claude Code CLI, Google AI plans via Antigravity CLI, OpenCode; a workspace assistant
  on every screen and agent rooms; stored turns (why a turn ended); the model loop
  optionally in a process of its own (`roles.assistant`); scenarios that measure it
  (`capi workflow assistant check`).
- **Accounts**: multi-user, workspaces, RBAC, API keys, audit log, per-project
  activity; envelope-encrypted vault with the master key from the environment.
- **Data**: each workspace's own tables (a database apart from capivaraflow's), external
  SQL databases; SQLite, Postgres and MySQL for capivaraflow itself through bun.
- **Interface**: own visual identity in a dark (default) and a light theme; i18n
  en/pt-BR/es; usable on phones; editor undo/redo; embedded code editor.
- **Operations**: `deploy/install.sh` installs the binary, `capi local` runs the
  systemd service; updates approved in the app; `capi` with `data_dir/ctl.yaml`
  on the server and browser sign-in elsewhere; backups and offline restore; manifests
  folder; MCP server with browser sign-in; the management port apart from the domains
  (`routes.own_port`); firewalls and addresses lists.
- **Integrations**: node modules (`module.yaml`), the official ones downloaded
  from a signed list ([modules.md](modules.md)).
