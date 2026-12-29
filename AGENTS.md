# AGENTS.md

Guidance for AI coding agents (Claude, Codex, Gemini, local models…) working on
**capivaraflow**. Read this first, then the docs it points to. Keep this file current:
when a change alters a rule, a command or the architecture, update this file and the
matching page in `docs/` in the same commit.

## What capivaraflow is

The product is **capivaraflow**; its command is **`capi`** (the binary is installed as
`/opt/capivaraflow/bin/capi` and linked on the PATH as `capi`). Settings from the
environment are `CAPIVARAFLOW_*`.

A self-hosted, single-binary platform where an AI assistant builds and runs
automations on a visual canvas. It aims to centralise three kinds of work in one tool:

1. **Process workflows**: business rules and integrations (send a message when X happens).
2. **Application development**: the AI assembles real interfaces from prebuilt blocks.
3. **Infrastructure**: containers, domains, servers, networks.

Pillar 1 is implemented. Integrations beyond the built-in core come as node modules
(a `module.yaml` per product: the official ones in `modules/` are downloaded when an administrator installs them and checked against a signed list (catalog.go, choice.go); changing one means a new `version` and `make modules`, community ones are
installed at run time once an administrator allows them; a product's own API is a module, an open protocol or a stable
system is built in; see [docs/modules.md](docs/modules.md)), so the
binary does not grow with every product. Pillar 2 has started with low-code Apps: pages of blocks
(numbers, charts, tables, forms, buttons) bound to the workspace's tables and workflows,
served at `/apps/<id>` to members or to anyone (a domain gives one an address of one's choice). Projects group a workspace's workflows, tables, apps and infrastructure (names stay unique per workspace, so moving between projects changes nothing that refers to them); the panel shows one project or all of them. Pillar 3 (infrastructure) is its own layer on the Infrastructure page, as simple as docker and
looked after as Kubernetes. Everything is a flat YAML resource of a kind. The everyday ones:
containers (a program kept running in one or more copies, with health checks and rolling
updates; it knows nothing of the internet), domains (where an address leads and who may come
in), jobs (run to completion, on a schedule or from a workflow), volumes and secrets. For finer
control: services, configs, networks, firewalls and addresses lists that keep themselves
current, images and builds. All have the same verbs (`capi container|domain|job|volume|secret`,
`capi infra <kind>` for the others; `capi apply`/`diff`; see
[docs/infrastructure.md](docs/infrastructure.md)). Templates (`templates/`, outside the binary)
fill in what a database or a site needs, and `capi container show` follows the path to a container and
names what is wrong and what solves it. It runs on a built-in container engine (no Docker or root needed: private networks with
names and internet run on an embedded network stack, and images are built from a
Dockerfile or a YAML recipe), plus idempotent Container and Docker nodes, a Code block that
runs many languages in containers, plus SSH nodes (Jenkins and AWX are modules). There is no kind pod, deployment or route: do not bring them back. Nothing is switched on by
server flags: code always runs in containers, commands on a host go through SSH, and Docker
is an integration reached through a Docker host connection. The vision and how each pillar will be built are in
[docs/vision.md](docs/vision.md), and the plan is in [docs/roadmap.md](docs/roadmap.md).

## How work is done here

- Code, comments, docs, commit messages and UI keys are written in **English**. Talk to
  the person you are working with in their own language.
- A request says *what* is wanted; the agent explains and implements *how*. Deliver
  working software in small commits and let feedback steer it. Ask only about real
  decisions (product direction, irreversible choices).
- Never ask for, print or commit secrets, and keep personal data (names, e-mail
  addresses, paths of someone's machine) out of code, docs and commits. Downloads of
  large models or new external services need the maintainers' OK.

## Hard rules

- **Nothing is committed straight to `main`.** Work on a branch (`feat/...`, `fix/...`,
  `chore/...`), open a pull request so CI runs, and try the change on a development
  server (never on production). Merge into `main` only when a block that makes sense to
  the people using it is done and tested. **The merge is the release**: when the `VERSION`
  file on `main` holds a version not yet published, CI publishes it. Raise `VERSION` in
  the branch that completes a release; a merge that leaves it alone publishes nothing.
  Production is updated only from a published release.
- **Few releases, each with a batch of changes.** Production restarts on every update and
  every release is one more version for people to follow, so pull requests are merged into
  `main` **without** raising `VERSION`, and the work piles up there, tested. A release is
  its own small pull request that only raises `VERSION`, made when a batch is worth it:
  before v1 as often as that is, from v1.0.0 on about **once a week**. An urgent security
  fix may be released alone at once. The owner signs by hand each release that goes to
  servers, so leave no more of them to sign than needed. Say in each pull request that
  it is "unreleased"; say in the release pull request what the batch brings, in plain words.

- **Every change is reviewed for security before its pull request**, following
  [docs/security-review.md](docs/security-review.md): the code (authorization scoped to the
  workspace, input limits, `internal/netguard` for outbound connections, audited writes)
  *and* everything that could leak in the diff, commit messages, comments, docs, test data
  and error messages (secrets, personal data, details of real servers). Write the review in
  the pull request (the template asks for it). CI's Security workflow (gitleaks and
  `scripts/check-private.sh`) must pass. A new large part gets a full security review.
- **Conventional Commits, in English**:
  - format: `type(scope): summary`;
  - types: `feat`, `fix`, `docs`, `refactor`, `perf`, `test`, `build`, `ci`, `chore`;
  - scopes: package or area (`agent`, `engine`, `crypto`, `ui`, `editor`, `nodes`, `api`, `store`, `cli`, `docs`);
  - body explains the why;
  - no `!` or `BREAKING CHANGE:` before v1: until the first release nothing is promised,
    so changes are just `feat`/`fix`/`refactor` (from v1 on, a breaking change takes them).
- **No copying n8n** (or any other product): take ideas only, never their UI,
  names, layout or code. This is a legal concern. Node names, screens and terms must be
  our own. Existing exception, kept on purpose: the `{{ $json }}` expression
  syntax.
- **Look for a proven component before writing one.** Before building anything that is not
  specific to capivaraflow (containers, networking, protocols, parsers, cryptography,
  sign-in, queues, editors…), search for a library or project that already does it and is
  widely used, and compare: maintenance and security history, license (see below), size,
  whether the binary still works alone, and how much of our code it would replace. Say in
  the pull request what was looked at and why it was used or not. Write our own only when
  nothing fits or the need is small; then study how mature projects solve it (their public
  source) and never copy code. Replacing something we already wrote is a proposal to the
  owner first, with a practical test, not a change made in passing.
- **One way in for every feature: the REST API.** The interface, the CLI (`capi`),
  YAML files (`capi apply`/`export`), MCP and the assistant all go through
  `/api/v1`, and the handlers call one service per area (`internal/infra.Manager` for
  infrastructure). Nothing may exist only in the interface: every field is in the REST API
  and in the YAML format (so `apply`/`export` round-trip it), and every action has a CLI
  command or is reachable with `apply`. Handlers never change state themselves; they
  validate, call the service and audit. Every route has an entry in `internal/api/reference.go`
  (served at `GET /api/v1/reference` and by `capi api`); a test fails when one is missing.
- **Every fix and every feature comes with tests, so what was fixed stays fixed.**
  A fix has a test that fails without it (unit, at the level where the bug lived) and,
  when people could see the bug, a browser test (`internal/ui/web/e2e`, Playwright, on a
  desktop and a phone screen) that walks through it. A feature has unit tests for its
  rules and an end-to-end test of its main path (the API driven over HTTP, as the
  `internal/api` tests do, and a browser test when it has a screen). **Coverage: at least
  85% of the Go statements a change adds or edits are run by tests**, and the total
  never falls below `.coverage-baseline` (raise it when it goes up). CI checks both
  (`scripts/covercheck`, `make cover` locally) and runs the browser tests (`make e2e`).
  How to write them: [docs/development.md](docs/development.md#tests).
- **Every screen a change touches is checked on a desktop and on a phone** before its
  pull request: at 1280 px or wider and at 390 px (also 360 px when the screen is dense),
  in the dark and the light theme. Not just "it renders": use it there. Every action
  can be reached and tapped (targets of at least 40 px, nothing hidden behind the
  bottom bar or the keyboard), dialogs and sheets fit and scroll, nothing scrolls the
  page sideways, text and buttons do not overlap or get cut off. A screen that cannot be
  used on a phone is a bug, not a polish item. The checklist is in
  [docs/frontend.md](docs/frontend.md#checking-a-screen-on-desktop-and-phone); the pull
  request says which screens were checked at which widths.
- **Every picture is reviewed before it enters the project** (logo, icons, favicon,
  mascot poses, illustrations, screenshots): follow the checklist in
  [docs/frontend.md](docs/frontend.md#reviewing-pictures) on the picture itself, at full
  size and at the smallest size the panel shows it, and show the owner the result
  before merging. For the capybara the mouth is the usual mistake: it sits inside the
  lower snout, under the nostril, never on the cheek. A picture that fails is fixed
  (regenerated as a picture, never redrawn as SVG) or left out.
- **Permissive licenses only** (MIT, BSD, Apache-2.0, ISC, MPL-2.0 at most). No GPL,
  AGPL, SSPL or BSL dependencies. capivaraflow itself is Apache-2.0 (`LICENSE`).
  One exception, accepted by the owner on 2026-12-24: the official runc binary, which
  capivaraflow carries and runs as a program of its own, has libseccomp (LGPL-2.1) built
  in. `NOTICE` names it and where its source is; keep it current when runc changes. It
  covers runc only, and never code linked into capivaraflow.
- **ChatGPT access only through the official Codex CLI**; never use unofficial or
  internal ChatGPT APIs.
- **The master key never touches disk through capivaraflow**. It comes only from
  `CAPIVARAFLOW_MASTER_KEY`, `CAPIVARAFLOW_MASTER_KEY_FILE` or `--master-key-file`. Never add a
  fallback that generates or stores it. See [docs/security.md](docs/security.md).
- **Single self-contained binary**, and it must keep working without external software
  (no Docker, no system libraries): optional integrations degrade gracefully.
- Binary details:
  - Go with `CGO_ENABLED=0`, frontend embedded;
  - one binary, several roles (`server`, `worker`, `assistant`): they run together in
    one process by default and may run apart as containers of the `system` workspace;
    a role reaches another through an interface, never through shared memory. Today
    the assistant's model loop may run as a process of its own (`roles.assistant:
    process`; `internal/agent/turn.go` is the interface, `remote.go` the link) and
    so may the workers' steps that only compute (`roles.worker: process`;
    `internal/engine/remote.go`); the run itself and every other step stay in the
    server, and running a role as a container is not built yet; see the direction in
    [docs/roadmap.md](docs/roadmap.md#direction-2026-12-21);
  - the core keeps the embedded SQLite database: capivaraflow never runs a database,
    cache or key-value store for itself;
  - the panel and its API answer on capivaraflow's own port, apart from domains, so a
    wrong domain never locks the administrator out;
  - the CLI uses **cobra + viper**.
- The schema is **bun migrations in Go**, in `internal/store/migrations`, one per file
  `<YYYYMMDDHHMMSS>_<what>.go`, working on SQLite, Postgres and MySQL. The first files
  create one resource each (`…_create_users.go`…); a migration that creates a table
  declares its own frozen copy of it, never the row types of `internal/store`. A
  released migration is never edited: a change is a new file (`…_alter_users_add_phone.go`)
  in a transaction, and `internal/store/schema_test.go` must still pass. In
  `internal/store`, one file per resource named after its table holds its row type and
  queries. See [docs/development.md](docs/development.md#database-migrations).
- **Stored data is kept.** A change to the schema, to the stored format of workflows,
  steps, apps or executions, to configuration keys or to data files must keep working
  with what servers already hold (a migration, or reading the old form). Prefer
  additions; ask the owner before a change that cannot keep old data. When a stored
  form changes, the migration converts it (`20261224000001_containers_and_domains.go` turned
  pods, deployments and routes into containers and domains).
- Every user-visible string goes through i18n with **en, pt-BR and es** entries
  (`internal/ui/web/src/lib/i18n/dict.ts`).
- **Documentation moves with the code.** A change that alters what people see or do (a
  command, a flag, a setting, a default, a screen, a step, an install or update path) updates
  in the same pull request every place that describes it: `README.md` (the three
  languages), `AGENTS.md` and the pages in `docs/`, the user guide in `docs/guide/` (it is
  inside the program: the assistant tells people what it says, and makes sites with it; rules
  in [docs/conventions.md](docs/conventions.md#the-user-guide)), and `deploy/config.example.yaml`. Look
  for the old wording (`grep`) instead of trusting memory, and remove what is no longer
  true. The pull request says which docs changed, or why none had to.
- **Every change ends with a look at the docs, the pictures and the videos.** Before a
  pull request, ask of the change: does a page in `docs/`, the `README.md`, `AGENTS.md`
  or the example configuration describe what it changed? Does a screenshot in
  `docs/images/` (or a recording, when the project has one) show a screen it changed, or
  is the new part worth a picture of its own? When the answer is yes, the text is updated
  and the pictures are taken again in the same pull request, with
  `internal/ui/web/screenshots` on a demo server (see
  [docs/development.md](docs/development.md#readme-screenshots)), never by hand and never
  from a real install. The release pull request reads the README once more against the
  whole batch. "Nothing to update" is a valid answer, and the pull request says so.
- `README.md` holds three languages (English, Portuguese, Spanish, each a section
  reached from the links at the top): change the three together. It names no other
  product (no container tools, chat apps, AI vendors or coding agents): say what capivaraflow
  does in plain words. Its screenshots (`docs/images/`) come from
  a demo server with made-up data, never from a real install.

## Commands

| Task | Command |
|---|---|
| Build everything | `make build` (frontend, then `dist/capi`) |
| Backend only | `make backend` (gets runc first; for a plain `go build` or `go test`, run `make runc` once) |
| Frontend only | `make web` |
| Tests | `go test ./...` (`go test -race ./internal/agent` for concurrency) |
| Coverage rule | `make cover` (85% of what the branch changes, total not below `.coverage-baseline`) |
| Measure the assistant | `capi workflow assistant check scenarios/*.yaml` (on a test server with a model; the workflows really run and tokens are spent; see docs/agent.md) |
| Limits of containers | `make limits` (memory, CPU and processes, on real cgroups) |
| Browser tests | `make e2e` (Playwright on a throwaway server; first time: `cd internal/ui/web && bunx playwright install chromium`) |
| Full check | `make check` (tests, `go vet`, `svelte-check`) |
| Frontend type-check | `cd internal/ui/web && bun run check` |
| Frontend unit tests | `cd internal/ui/web && bun test src` (pure logic in `*.test.ts`) |
| Run | `CAPIVARAFLOW_MASTER_KEY=$(./dist/capi local keygen) ./dist/capi local run` (throwaway key: only for a scratch data dir) |
| Frontend hot reload | `make dev-web` (Vite proxies the API on :7731) |
| Release binaries | `make web && make release` (Linux amd64 and arm64 + SHA256SUMS in `dist/release`) |
| Publish a release | a pull request that only raises `VERSION` (when a batch is worth it; from v1.0.0 on about once a week), merged into `main`; `.github/workflows/release.yml` builds and publishes it |

The frontend uses **bun**. Before committing, run at least `make cover`, and
`bun run check` and `make e2e` when the UI changed.

## Where things are

```
main.go                 cobra entry point
internal/cli            the root command (root.go: help headings, --context, --workspace), `capi local update` (localupdate.go: this machine's server when it runs one, else its capi) and `capi local` (this machine's server): the service (install, uninstall, start, stop, restart, enable, disable, status, logs), run (in the foreground), migrate, config, user (create, invite, password, list, disable, enable, admin), keygen, rotate-master-key, recover, restore; version
internal/ctl            the client commands, REST clients (api_reference.go: capi api; diff.go: capi diff; files.go: files that belong together, checked as a whole and applied in order (infra.apply); contexts.go: saved server logins in ctl.yaml, the current one, `local`, the target line and the version warning; ctl_workspaces.go: use, --workspace, the hint under an empty list; ctl_workspace_cmds.go: a whole workspace: show, create, edit, leave, delete; context_cmds.go: status; update.go: `capi admin update [VERSION|list]` on the current context's server; tree.go: the command tree, grouped like the panel (workflow, table, app, infra, room, workspace (one workspace), admin (the whole server)) with the same verbs list/show/create/edit/delete; commands.go: login, logout, run, logs, export, apply, explain, api; ctl_resources.go, ctl_data.go, ctl_workspace.go: workflows, executions, assistant, tables, apps, connections, providers, workspace, admin; rooms.go: `capi room`; resources.go: `capi infra <kind> <verb>` for every infrastructure kind, built from the catalog; infra*.go: `capi infra` (events, top, containers))
internal/manifest       workflows (`workflow:`), apps (`app:`) and tables (`table:`) as simple YAML files (export/apply), the `explain` references, and split.go (a file cut into its documents and the order they are applied in); infrastructure documents (`kind:`) go to internal/infra/resource
internal/config         viper config (flags > env CAPIVARAFLOW_* > YAML > defaults); every key in schema.go
internal/app            composition root (wires everything), vault bootstrap; roles.go (starts and restarts the processes of the roles that run apart); files.go (the files a workflow's step applies, through the API as a person)
internal/domain         entities and pure rules (workflow graph, patches, RBAC)
internal/store          bun persistence: one file per resource (row type + queries); migrations/: the schema, one migration per file
internal/engine         workflow executor (queue, workers, readiness scheduling; flow.go: loop bodies, pauses, webhook answers, error workflows; live.go: what a run that has not ended did so far and waits for; drain.go: finishing running work before a stop; remote.go: the worker role, steps that only compute in a process of their own)
internal/rolelink       the wire between the server and the roles that run in their own process (JSON lines over a local socket)
internal/nodes          Node interface, registry; core/ (logic, data, triggers; transform*.go: data shaping, dates, crypto, formats, files; flow.go, form.go, feed.go: loops, stop, answers, forms, feeds, approvals), native/ (integrations; infra_steps.go: the infra.<kind> steps that declare a workflow's infrastructure and infra.action; infra_apply.go: infra.apply, the YAML files of a repository applied during a run as the person who published the workflow; intent_steps.go: the run.* steps (an API, a site, a database, a scheduled task) that declare the resources each needs)
internal/modules        node modules: module.yaml (declarative HTTP or sandboxed JS steps, and triggers: webhook calls at /hooks/m/<workflow id> with a declared handshake and signature, a JS events script, filters and deduplication; trigger.go), the official ones (modules/) downloaded from a signed list (catalog.go, source.go, choice.go), the folder watched for modules put by hand (watch.go) and the community ones installed at run time from GitHub, GitLab or a .zip after a preview (manager.go), each with its own logo and translations (face.go); the check of a folder without a server behind `capi module check` (check.go), and errors that name the line and the step (lines.go)
internal/netguard       the one way out for addresses users choose: a dialer and HTTP client that check the resolved address (loopback, link-local, private ranges refused unless outbound.allow / outbound.allow_private open them); every outbound client of steps, the assistant, providers and connections uses it
internal/oauthconn      connections that sign in to an account (OAuth 2 with PKCE on golang.org/x/oauth2): authorization address, callback, sealed tokens, renewal before use
internal/script         goja JavaScript for expressions and the Code node; Code languages run in containers (runtimes.go)
internal/gitevent       events of git hosts (GitHub, GitLab, Gitea/Forgejo): signature check and one common shape, for the trigger.git step
internal/mailbox        reads a mailbox over IMAP (go-imap, go-message): newest, unread or after a known message; for email.read and trigger.email
internal/media          the workspaces' pictures for apps: uploads checked by their bytes (PNG, JPEG, GIF, WebP), files under data_dir/media, served by id
internal/userdata       the users' own data: tables in an SQLite file per workspace, apart from capivaraflow's database
internal/sheet          reads spreadsheets saved as text (CSV) and typed numbers as each country writes them: separator, decimals, dates, the type of a column
internal/runc           the official runc binary inside capivaraflow's: version, sums, unpacking into the data folder; upstream/: a go.mod of its own that only names the version, for Dependabot
internal/container      container engines: built-in (namespaces, overlayfs, cgroups v2, gVisor netstack networks, isolation by runc; no Docker) and Docker; runc_linux.go: how a copy's init calls runc; usage.go: CPU/memory per container (top); imagegc*.go: unused image collection; default_memory.go: the memory limit of containers that set none; pod_linux.go: helper containers started by the copy's init; native_control_linux.go: signal, pause/resume (cgroup freezer), limits changed while running
internal/oci            image pulls (through go-containerregistry) and layered image store (import, unpack, commit); access.go: which workspaces may use each stored image; pack.go: an image taken to another store (backups)
internal/build          image build plans from a Dockerfile or capivaraflow's YAML recipe (run by container.Native.Build)
internal/orchestrator   keeps containers (stored as services; a copy is a replica) in their desired state (copies, health, restarts, rolling updates, ports); rollout.go: progress deadline, crash loops, automatic rollback to the last complete revision; sleep.go: containers that sleep when nobody reaches them and wake on the next connection
internal/routing        where a request goes: a host (exact, wildcard or .localhost) and path to a service, shared among services, sent to an app (which on a path lives whole under it) or on to another domain; accesslog.go: every request of a domain, written in batches; tcp.go: published ports (a server port within routes.tcp_ports passed to a container, each connection logged); public :80/:443 listeners with automatic HTTPS (acme.go, through certmagic)
internal/firewall       who may come in: a domain's allow and deny, and firewalls (through, allow, deny, observe), compiled into a table the router asks, and addresses lists typed in, resolved from host names or fetched from a published list, refreshed and kept on disk
internal/dnscert        HTTPS on a private network: a name at a DNS service (DuckDNS, deSEC) pointed at the server and a wildcard certificate proved through DNS (ACME DNS-01); internal/app/dnscert.go wires it (one port for HTTP and HTTPS)
internal/jobs           jobs: containers run to completion, on demand, on a cron schedule or from a workflow; retry.go: retries with back-off; concurrency.go: overlapping scheduled runs (skip, queue, replace)
internal/runconfig      configuration and secrets of containers and jobs: env and files from secret and config resources, resolved at container start; registry.go: the registry connection (login) each image pull uses
internal/events         event history of infrastructure resources (containers, jobs, domains…) (Kubernetes-style: type, reason, merged count), coalesced and written in batches
internal/infra          the one place that changes infrastructure (API, CLI, YAML files, MCP, the assistant): Manager with List/Get/Create/Edit/Delete/Apply/Diff/Act/Export over the catalog; objects.go: the front desk, which sends each kind to the part that has it; resource/: the catalog of kinds (kinds.go), objects, merge, diff and the reference; template.go: what a template file is; templates.go: filling in a new container from one; why.go: the path to a container or from a domain, the cause and what solves it; projects.go: which project a resource is in; managed.go: infrastructure a workflow owns (its infra.<kind> steps applied on publish, attach/detach, what a step taken out or a deleted workflow lets go)
internal/infra/{supply,workload,gateway,access}   the four parts behind Manager (docs/architecture.md, "The four parts"); infra/desk is what they share
internal/parts          the test that keeps the parts apart: a part that reaches another it may not use fails it
internal/docker         Docker Engine API client (containers, images, networks, volumes, exec)
internal/mdpage         reads a page written in Markdown as the things it is made of and compares a page written from another with it (headings, rows, code, links, names); mends what needs no model
internal/agent          AI assistant harness: tools, modes, subagents, MCP for external agents; site.go and site_write.go (write_site: a site with the user guide, one request per page, each held against its source); openflow.go (the workflow the workspace assistant has open), ops.go/params.go (reading what models write), unfinished.go (what keeps a workflow from working), testrun.go (test runs), lookover.go (the look at the end of a turn); compact.go (small models), summarize.go (conversation summaries, reasoning level); turn.go (the model loop of a turn and the host interface it needs from the server), remote.go (the assistant role: that loop in a process of its own, over a local socket)
internal/room           agent rooms: several agents (provider, model, instruction) and people in one discussion; who answers, each agent's context (context.go), rounds, approved tasks through the assistant (tasks.go)
internal/llm            model providers (Anthropic, OpenAI-compatible, Ollama, NVIDIA; Codex CLI, Claude Code CLI, Antigravity CLI and OpenCode adapters)
internal/crypto         envelope-encryption vault
internal/auth           password hashing, session and API-key tokens
internal/scheduler      trigger activation: cron, webhooks, hosted forms, polling of feeds, mailboxes and module triggers that ask for news (poll.go), longer waits for a schedule that keeps failing (failing.go)
internal/wallcron       the cron runner of everything on a schedule (workflows, jobs, backups): by the clock on the wall, also on a machine that slept; use it instead of cron.New
internal/eventbus       in-memory pub/sub for live UI events (SSE)
internal/api            REST /api/v1, SSE, webhooks (hook_handlers.go: module triggers' /hooks/m/), /mcp for external agents (mcp_handlers.go) and its browser sign-in (mcp_oauth.go: OAuth 2.1 metadata, registration, consent, tokens that are API keys), /api/mcp/agent for the assistant
internal/ui/web         SvelteKit SPA (embedded via internal/ui)
internal/autodeploy     the manifests folder: YAML files applied through the API (ctl.Apply in process) when they change: tables, then infrastructure (`kind:`) in one apply, then workflows and apps
internal/backup         backups of the whole server (tar.gz: SQLite database, users' tables, volumes, certificates, modules, the images built on it) on a schedule, and the offline restore
internal/update         release checks and verified updates (GitHub releases, SHA256SUMS); releases.go: the list of releases; machine.go: whether this machine runs a server
scenarios/              requests people make to the assistant and what must work afterwards; `capi workflow assistant check` builds them and uses what was built (docs/agent.md)
brand/                  the mascot: masters of every pose (mascot/), the reference sheet, the rules (README.md) and tools/ that cut new art and make every icon and picture the product shows
modules/                official node modules, not in the binary: packed by scripts/modules, published by make sign-modules, recorded in versions.json (one folder per module with module.yaml, scripts, icon.svg, locales/ and testdata/samples.json; see docs/modules.md)
deploy/install.sh       installs the binary (/opt/capivaraflow/bin as root, ~/.capivaraflow/bin as a user); --server then runs `capi local install` (also `capi local install`)
internal/service        `capi local`: installs capivaraflow as a systemd service under /opt/capivaraflow (user, units, the socket unit that keeps the ports open across restarts, master key; idempotent) and starts/stops/uninstalls it
.github/workflows       CI (tests on pull requests and on main), Security (gitleaks and scripts/check-private.sh on every pull request and push) and releases (Linux amd64/arm64 binaries when main gets a new VERSION)
scripts/                check-private.sh: personal and server data in a change's added lines and commit messages; covercheck/: the coverage rule (changed statements and the total); pack/: compresses what the binary embeds
internal/ui/web/screenshots  the README screenshots: seed/ (made-up data of a demo workspace) and shots.mjs, which takes docs/images from a demo server; guide.mjs, which takes the user guide's pictures in each language
internal/ui/web/e2e     browser tests (Playwright): serve.sh starts a throwaway server, auth.setup.ts signs in once, specs run on a desktop and a phone project
docs/                   documentation for those who change the code, humans and agents
docs/guide/             the user guide, in English: what the assistant answers from and what write_site makes a site of. README.md is its index (groups, titles, a line about each page); names.json: the names on the screen in each language, written by internal/ui/web/scripts/guide-names.ts; terms.json: what each thing is called in each language and the names of the examples; ../guide.go reads them
```

## Read next

- [docs/guide/README.md](docs/guide/README.md): the user guide, for the people who use capivaraflow.
- [docs/architecture.md](docs/architecture.md): how the pieces fit, request and execution flow.
- [docs/development.md](docs/development.md): setup, running, testing, migrations, releases.
- [docs/conventions.md](docs/conventions.md): Go, frontend, i18n, UI design rules.
- [docs/nodes.md](docs/nodes.md): how to add a node or connection type.
- [docs/modules.md](docs/modules.md): node modules: the module.yaml format, installing, limits.
- [docs/cli.md](docs/cli.md): `capi` and the workflow YAML format.
- [docs/infrastructure.md](docs/infrastructure.md): the infrastructure model: kinds, the YAML format, `capi infra <kind> <verb>`, merge rules, REST and MCP.
- [docs/mcp.md](docs/mcp.md): the MCP endpoint for external agents and its security.
- [docs/agent.md](docs/agent.md): the AI assistant, its tools, modes and subagents.
- [docs/frontend.md](docs/frontend.md): UI structure, visual identity, editor.
- [docs/security.md](docs/security.md): vault, auth, RBAC, risk levels.
- [docs/security-review.md](docs/security-review.md): the security checklist for every change and what CI checks.
- [docs/vision.md](docs/vision.md) and [docs/roadmap.md](docs/roadmap.md): where the product is going.
