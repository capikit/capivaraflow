# Vision

capivaraflow centralises three kinds of work in one self-hosted tool, all built and operated
by an AI assistant on a visual canvas:

| Pillar | What it is for | Comparable tools (ideas only) |
|---|---|---|
| **Process** | business rules and integrations: react to events, move data, notify people | n8n, Zapier, Node-RED |
| **Development** | build real application interfaces, assembled by the AI from prebuilt blocks | Appsmith, Retool, Budibase |
| **Infrastructure** | containers, servers, networks, domains and jobs, integrating with these tools and replacing part of their work | Ansible, Docker, k3s, Jenkins |

**Why it exists.** With AI, many people stopped believing in their own role in
building software. capivaraflow is a place where people and AI build and maintain things
together, with the same capabilities: everything the assistant can do, a person can do
on the canvas, and the other way round. Because the platform does the heavy work in
well-engineered blocks, even small local models can build applications and run
infrastructure: the AI only assembles workflows from blocks that already work.

This page records *how* we intended to build each pillar, written before most of it
existed. The "Today" section says what the code has now; each pillar's section keeps
the original plan and says where the built version differs. The decisions taken are
listed at the end. What is left to build is in [roadmap.md](roadmap.md).

## Long-term direction

The owner's goal (2026-12-16) is for capivaraflow to mature into the one platform where
systems and automations are built and run in production, with the AI as helper. Over
time it should cover, with its own design and code (ideas only, permissive licenses):

| Area | Work it should take over | Comparable tools (ideas only) |
|---|---|---|
| Runtime | containers, images, networks, scheduling across machines | Docker, Podman, Kubernetes |
| Automation | workflows and integrations | n8n |
| Delivery | builds, tests, releases, deployments from git | Jenkins, CI/CD services |
| Configuration | bringing hosts to a described state | Ansible |
| Editing | a full code editor inside the platform (Monaco, MIT), with the assistant | VS Code, Neovim |
| Observability | metrics, logs, dashboards and alerts for everything it runs | Prometheus, Grafana |
| Security | collecting and correlating security events, alerts | SIEM tools |

None of this is promised for a date; each area becomes roadmap steps when it is
picked. Designs taken now should leave room for it (for example: one store for
metrics, logs and events; the container engine usable from a short-lived local server).

## Principles shared by all pillars

1. **One engine, one canvas, one assistant.** Every pillar is expressed as graphs of
   typed blocks (nodes) that the engine runs and the assistant edits through validated
   patches. A new pillar adds node families and at most one new first-class object.
   It never adds a second engine.
2. **Heavy work lives in blocks, not in the model.** Each block is engineered code with
   a strict schema (`Descriptor`) and `AgentHints`. The model only chooses, configures
   and connects blocks. That keeps it reliable with small, local models
   (Ollama/llama-server).
3. **Draft → test → publish.** Drafts are free to edit; only published versions run on
   triggers. Every object is versioned and can be restored.
4. **Risk-aware autonomy.** Blocks declare `read`, `write` or `destructive`. The user's
   mode (plan/ask/auto) and the risk decide what needs approval. Infrastructure adds
   **plan/apply**: show the diff first, then change.
5. **Single binary, self-hosted.** One Go binary, by default one process (the
   assistant's model loop and the workers' computing steps can run in processes the
   server starts: `roles.*`). On a server it runs as a systemd daemon with its working
   directory in `/opt/capivaraflow`.

## Today

The three pillars exist (version 0.1.55). Details are in the page of each area.

- **Process:** workflows with versions, publishing and executions; triggers (manual,
  schedule, webhook, form, feed, e-mail, git, called, error, and the triggers of
  modules); logic, data, HTTP, e-mail, AI, table and database steps; integrations as
  modules ([modules.md](modules.md)); the assistant with subagents and several
  providers, on every screen, and agent rooms ([agent.md](agent.md)).
- **Infrastructure:** a built-in container engine (no Docker needed) and a model as
  simple as docker's and looked after as Kubernetes: containers in one or more copies,
  domains with HTTPS that lead to them, jobs, volumes, secrets, templates for databases
  and sites, and finer kinds for who needs them ([infrastructure.md](infrastructure.md));
  workflows that own the resources their steps declare; SSH command and idempotent SSH steps, Docker hosts, and Jenkins and AWX as modules.
- **Development:** low-code apps made of blocks, bound to the workspace's tables and
  workflows, served at `/apps/<id>` or at a domain's address, with a visual editor.

## Pillar 1: Process workflows

Keep growing the integration catalogue without hand-writing every node:
- **Manifest integrations** (built, as modules): an HTTP-based integration described
  as data (a `module.yaml`: auth, steps, parameters, output mapping), with JavaScript
  where a request is not enough. See [modules.md](modules.md). Not built: the
  assistant drafting new ones from API documentation.
- **MCP tools as nodes** (not built): any MCP server's tools appear as nodes.
- **Sub-workflows** (built): one workflow calls another as a block (`flow.call`).

## Pillar 3: Infrastructure

Built before the app builder (decision 1 below), and numbered 3 as in
[AGENTS.md](../AGENTS.md).

**Where it stands (2026-12-24):** the built-in layer runs on one server, on the built-in
container engine: containers (kept running in one or more copies), domains (where an
address leads and who may come in), jobs, volumes and secrets, and the finer kinds
(service, config, network, addresses, firewall, image, build), each a flat YAML resource
with the same verbs everywhere (`capi <kind> <verb>`, `capi apply`/`diff`, REST, MCP, the
assistant, the page). Resources owned by workflows, templates, an access log, helper
containers, containers that sleep when idle, and the path to what is wrong with its cause
and solution are built too. See [infrastructure.md](infrastructure.md).

What follows is the original direction. Where the built version differs:

- There is no **Host** or **Stack** object. A remote machine is an SSH or Docker host
  connection; what should exist is a set of resources, declared in YAML files or by
  the steps of a workflow.
- The container runtime is capivaraflow's own engine (decision 7 below). The Docker
  Engine API is used only for Docker hosts reached through a connection.
- The idempotent server modules are the `ssh.*` steps (file, line, package, service,
  user, cron, firewall), written as shell programs sent over SSH. They honour check
  runs.
- The reconciler is `internal/orchestrator`, for containers.
- The reverse proxy is capivaraflow's own (`internal/routing`), with automatic HTTPS.
- The server's service is installed by `capi local install` (below).
- Other machines (`capivaraflow agent`, WireGuard) are on hold.

### New first-class objects

- **Host**: a machine capivaraflow can act on. Two kinds:
  - the local host;
  - remote hosts reached over SSH, with key-based connections and pinned host keys.

  Later, hosts that run `capivaraflow agent` and connect back to the control plane (see
  multi-node below). Hosts carry labels (`role=web`, `env=prod`) so workflows target
  groups, like an inventory.
- **Stack**: a declarative description of what should exist, stored as data and
  versioned and published like workflows. It covers:
  - containers;
  - networks;
  - volumes;
  - files;
  - systemd services;
  - published ports and domains.

### How it works

- **Container runtime through the Docker Engine API** (the unix socket, spoken directly
  over HTTP from Go). This needs no `docker` CLI and also works with Podman's compatible
  API. Nodes cover:
  - images: pull and build;
  - containers: run, stop, logs, exec;
  - networks and volumes;
  - compose-like groups.
- **Idempotent server modules**, written natively in Go and run over SSH, in the spirit
  of Ansible but with no Python on the target:
  - `file` and `template`;
  - `package` (apt/dnf/apk);
  - `service` (systemd);
  - `user`;
  - `cron`;
  - `firewall` (nftables).

  Each module implements **check** (compute the diff) and **apply**, so a workflow can
  dry-run and show a plan before changing anything.
- **Plan/apply in the engine**: an infrastructure execution first runs every block in
  check mode and shows the plan (what will change on which host). After approval it
  applies. This also maps to the agent's approval cards.
- **Reconciler (the k3s-like part)**: for active stacks, a control loop periodically
  compares desired and actual state. It then:
  - restarts crashed containers;
  - recreates missing networks;
  - reports drift as executions.

  This starts on a single node; multi-node scheduling comes after.
- **Jobs (the Jenkins-like part)**: steps run inside ephemeral containers with a
  workspace volume, streamed logs and artifacts. Triggers come from git webhooks or a
  schedule. CI/CD is just a workflow.
- **Networking**:
  - Docker networks per stack;
  - a built-in reverse proxy with automatic TLS to publish containers and apps on
    domains (candidate: Caddy as a library, Apache-2.0);
  - later, WireGuard between hosts (wireguard-go, MIT).
- **Integrations stay first-class**: run Ansible playbooks, `kubectl`/Helm, Jenkins and
  AWX for teams that already use them. capivaraflow replaces part of that work without
  forcing anyone off their tools.

### Installation

Built: `deploy/install.sh` installs the binary and `capi local install`
(`internal/service`) does the rest:
1. creates a `capivaraflow` system user and `/opt/capivaraflow` (binary, data, workdir);
2. installs the systemd units;
3. generates the master key and protects it with **systemd credentials**
   (`systemd-creds encrypt`).

The built-in engine needs no Docker socket and no root. Privileged host changes go
through SSH to the host. See [development.md](development.md) and
[security.md](security.md).

### Multi-node (later)

`capivaraflow agent` runs on other machines:
- it dials the control plane over mutual TLS and executes container and module work
  locally;
- the control plane schedules stack containers onto agents by labels and capacity;
- this is the small-scale replacement for a k3s cluster.

## Pillar 2: Application development

### New first-class object: App

An **App** is a set of pages plus data sources and actions. It is stored as a JSON
spec and served by capivaraflow at `/apps/<id>`, or at the address of a domain. This is
built; the paragraphs below are the original plan, and these parts differ today:

- the blocks are a fixed catalogue (numbers, charts, tables, forms, buttons…;
  `domain.AppGuide`, `lib/apps/blocks.ts`); there are no login or navigation blocks;
- the assistant reads and saves an app as a whole (`get_app`, `save_app`), validated
  by the server, instead of page patches;
- who can open an app is a setting: workspace members, personal links or anyone.
  Separate app users are still an open question;
- custom blocks and eject are not built ([roadmap.md](roadmap.md)).

### Blocks ("cubes")

A catalogue of prebuilt UI blocks written in real framework code (Svelte with our
component library), for example:
- data: table, form, detail view, chart, stat, list or kanban, file upload;
- page structure: login, layout, navigation.

Each block declares a schema, exactly like a node `Descriptor`:
- **props**: typed and validated;
- **events**: `submit`, `rowClick`…;
- **data bindings**: what it reads.

The assistant builds a page with **page patches** (`add_block`, `set_prop`,
`bind_data`, `on_event`), the same validated-patch idea as the workflow graph. It never
writes free-form HTML/CSS/JS, which is why a small local model can do it: the hard
parts are already inside the blocks.

### Data and logic

- **Workflows are the backend.** A block event calls a workflow, and a workflow can
  serve data to a block. The process pillar already provides triggers, integrations
  and connections.
- **Built-in tables**: a simple per-workspace data store (schema, CRUD, filters) for
  apps that need their own data, plus external databases through connections.
- **App users**: authentication for people who use an app without being capivaraflow
  editors (open question below).

### Escape hatches (later)

- **Custom block**: the assistant writes a new block's code in a sandbox; a human
  reviews it and it joins the catalogue.
- **Eject**: export an App as a standalone SvelteKit project (real source code) and
  deploy it with the infrastructure pillar.

## How the pillars meet

Example: "a page where the support team sees failed deployments and restarts them".

1. Development: an App with a table block and a "Restart" button.
2. Process: workflows feed the table and handle the button.
3. Infrastructure: the button's workflow uses container blocks on the right host, with
   plan/apply and approval.

One assistant builds all three on the same canvas.

## Decisions (2026-12-12)

1. **Order:** both remaining pillars are needed and complement each other. Infrastructure
   comes first, then the app builder.
2. **Topology:** the first capivaraflow installation acts on its own machine and is the
   **control plane**. Later, other machines run capivaraflow as **workers**, and the cluster
   provides high availability, the way Kubernetes does.
3. **Containers:** capivaraflow manages its own containers *and* integrates with external
   Kubernetes clusters.
4. **Exposure:** pages and services can be internal or public on the internet.
   capivaraflow manages simplified equivalents of Kubernetes Deployments, Services and
   Ingress itself.
5. **Code block:** a single Code block where the user picks the language. JavaScript and
   Python were only examples. The language list must be open-ended. Once containers
   exist, each language runs in its runtime image.
6. **Organisation:** **projects** with **folders**, like a software repository, so
   large automations are split into workflows that call each other.
7. **Own container runtime:** capivaraflow orchestrates its own containers the way k3s
   does, without depending on Docker being installed: the binary keeps working with no
   external software, as SQLite keeps it free of system libraries. Implemented as the
   built-in engine (Linux namespaces, overlayfs, cgroups v2, runc for isolation, go-containerregistry for pulls);
   Docker is an optional engine.
8. **Audit:** detailed logs and an audit trail per project, beyond executions: who
   changed, ran or published what, and every infrastructure change.

## How organisation works

- **Workspace**: the team. It holds members, permissions, connections and AI providers.
- **Project**: a unit of work inside a workspace, like a repository. It holds folders
  and items.
- **Folder**: nested directories inside a project.
- **Items**: workflows and tables (in folders), apps and infrastructure resources
  (in the project).

The editor's header shows the breadcrumb `project / folders / workflow`.

Workflows **call each other**:
- A workflow that starts with the trigger "When called by another workflow" is a
  reusable unit, like a function.
- The **Call workflow** block runs it, passes items in and continues with the items it
  returns.
- Calls run inline and are limited in depth.
- The callee's published version runs. While testing a draft, an unpublished callee
  runs its draft.
