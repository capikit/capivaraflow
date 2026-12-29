# Development

## Requirements

| Tool | Notes |
|---|---|
| Go | see `go.mod` |
| bun | frontend package manager and runner |
| git | |
| Codex CLI (optional) | only to use a ChatGPT plan as an AI provider |
| Claude Code CLI (optional) | only to use a Claude plan as an AI provider |
| Antigravity CLI (optional) | only to use a Google AI plan as an AI provider |

## First run

```bash
make build                                # frontend + dist/capi
./dist/capi local keygen > /tmp/dev.key  # a development master key
./dist/capi local run --data-dir data --master-key-file /tmp/dev.key
```

Then:
1. Open http://127.0.0.1:7731. An empty database shows the setup screen, where you
   create the owner account and the first workspace.
2. Add an AI provider in **Settings**. Environment variables also work:
   `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `OLLAMA_BASE_URL`, `NVIDIA_API_KEY`.

Keep the development key outside the data directory, and never commit it. With the
same data directory, a different key is rejected at startup.

## Configuration

Precedence: flags, then environment variables (`CAPIVARAFLOW_*`), then `capivaraflow.env`
beside the YAML file (what the service gets from systemd, read by every `capi local`
command too), then the YAML file, then defaults. No file is required. The file is looked up as `--config`,
`$CAPIVARAFLOW_CONFIG`, `./capivaraflow.yaml`, the user config dir, `/etc/capivaraflow/capivaraflow.yaml`,
then `config.yaml` in the install folder of the binary (`/opt/capivaraflow/config.yaml`
for `/opt/capivaraflow/bin/capi`, so admin commands on a server need no flag).

**Where a server keeps its files.** One folder holds everything:

| Who runs it | Folder | Inside |
|---|---|---|
| root (and `capi local install`, the service) | `/opt/capivaraflow` | `bin/capi`, `config.yaml`, `data/` |
| anyone else | `~/.capivaraflow` | `bin/capi` (from install.sh), `config.yaml` (optional), `data/` |

`data_dir` (`--data-dir`, `CAPIVARAFLOW_DATA_DIR`, or the file) picks another folder. Releases
before 0.1.32 used `./data` in the folder the server was started from: when that folder holds
a database and the new place does not, the server keeps using it and says so in its log;
set `data_dir` to keep it, or move it (`mv data ~/.capivaraflow/data`).

| Command | Does |
|---|---|
| `capi local config init [-o file]` | writes a commented file with every key and its current value (never overwrites without `--force`; secrets left empty) |
| `capi local config validate [file]` | unknown keys (with a suggestion) and a 0 that means the default are warnings; wrong types, ports, durations and values, and a key written twice, are errors, with the line. Checks the `capivaraflow.env` beside the file too |
| `capi local config show [-o yaml\|json\|env]` | the settings in effect, secrets masked |
| `capi local config example` | the commented file with the defaults |

Every key, its default and its help live in one list, `internal/config/schema.go`:
add a key there and the example, `init` and `validate` follow. The repository's
[deploy/config.example.yaml](../deploy/config.example.yaml) is generated from it
(`go run . local config example > deploy/config.example.yaml`; a test fails when it is stale).
`capi local run` validates its file on start: errors stop it, unknown keys are logged.

HTTPS: set `tls.cert_file` and `tls.key_file` (PEM) and capivaraflow serves HTTPS itself
(TLS 1.2+, secure cookies on). Renewed certificates are picked up within a minute
without a restart. Behind a reverse proxy, leave them empty and set `secure_cookies`; a
proxy on the same machine also goes in `trusted_proxies` (`[127.0.0.1, ::1]`).

Outbound connections of workflows, the assistant and providers refuse loopback, link-local
and private addresses ([security.md](security.md#outbound-connections-ssrf-guard)). On a
development machine with a local model server or test services, open them in the
configuration of that server only:

```yaml
outbound:
  allow: [127.0.0.1/32, "::1"]  # Ollama on localhost, a local mock API
  allow_private: true           # services on the LAN
```

In tests, the httptest servers listen on loopback: a package whose tests reach them
through guarded clients calls `netguard.AllowLoopbackForTests()` from a `_test.go` file
(see `internal/llm/outbound_test.go`), and a test of the refusals uses `netguard.Swap`.
Production defaults are never changed for tests.

Automatic HTTPS (certificates from Let's Encrypt or another ACME CA for each domain;
see [architecture.md](architecture.md#public-listeners-and-automatic-https-routingpublicgo-routingacmego)):

```yaml
http_addr: ":80"               # ACME HTTP-01, redirects to HTTPS, domains with tls: off
https_addr: ":443"             # domains over HTTPS (both are the default once acme.enabled is set)
public_host: flow.example.com  # optional: capivaraflow's own pages on the public listeners
acme:
  enabled: true           # accepts the CA's subscriber agreement
  email: ops@example.com  # optional contact
  # try the staging CA first (untrusted certificates, high rate limits):
  directory: https://acme-staging-v02.api.letsencrypt.org/directory
```

Point each domain (DNS A/AAAA) to the server and open ports 80 and 443. Ports
below 1024 need `CAP_NET_BIND_SERVICE` (the installer's `--public-ports`), or use high
ports behind a port forward. `--http-addr` and `--https-addr` (or `CAPIVARAFLOW_HTTP_ADDR`,
`CAPIVARAFLOW_HTTPS_ADDR`) set the listeners from the command line. With `public_host`
behind HTTPS, requests for it get Secure cookies by themselves while `secure_cookies` is
left unset; set `secure_cookies: true` for every address, or `false` if `public_host` is
plain HTTP. How each certificate is shows on the domain's page and in
`capi domain show NAME`.

| Setting | Default |
|---|---|
| Address and port | `127.0.0.1:7731` |
| Data directory | `/opt/capivaraflow/data` for root, `~/.capivaraflow/data` for anyone else (`data_dir`) |
| Database | SQLite at `capivaraflow.db` in the data directory; `--db-driver postgres\|mysql --db-dsn …` for others |
| Master key | `CAPIVARAFLOW_MASTER_KEY`, `CAPIVARAFLOW_MASTER_KEY_FILE` or `--master-key-file` |
| Container engine (Code languages, Container nodes) | `--container-engine auto` (built-in when the kernel allows unprivileged user namespaces), `builtin`, `docker`, `off` |
| Image cleanup (built-in engine) | `containers.image_gc_high` (85) and `image_gc_low` (80): disk use in percent at which unused images are removed and where it stops; `image_gc_interval` (5m); high 0 turns it off |
| Memory of containers without a limit (built-in engine) | `containers.default_memory_mb` (`auto`: the machine less a reserve of 15%, at least 512 MB; `off`; or megabytes) |
| Uploads into volumes | `containers.volume_upload_max_mb` (512): largest file one upload writes into a volume |
| Build contexts | `containers.build_context_max_mb` (1024): largest build context an image build may upload, and the most its files may add up to once unpacked |
| Look at a copy of a server | `--paused` (`paused`): nothing starts by itself (schedules, runs that waited, containers, automatic backups and updates, new certificates, the manifests folder), so a restored backup does not do the real server's work again |
| Docker engine | `docker_host` (default the local socket), used by `container_engine: docker`; Docker steps use a *Docker host* connection |
| Management port and domains | `routes.own_port` (`auto`): whether domains also answer on capivaraflow's own port. `auto`: only while no public listener (`http_addr`, `https_addr`) is set, so a server with public ports keeps its own port for the panel alone; `always`; `never`. The panel always answers there at the machine's own addresses |
| Roles | `roles.assistant` (`together`) and `roles.worker` (`process`, with `roles.worker_memory_mb`): `process` runs the assistant's model loop, or the workflow steps that only compute, in a process of its own that the server starts and restarts; what that process cannot take runs in the server |
| Stopping | `exec.drain_timeout` (10m): how long a stop waits for running executions and assistant answers |
| Extra Code languages | `code_runtimes` list in the config file (see [architecture.md](architecture.md#execution-engine)) |

## Frontend loop

```bash
make dev-web        # Vite on :5173 with hot reload, proxies /api to :7731
```

The UI uses Svelte 5 runes, Tailwind v4, shadcn-svelte and @xyflow/svelte. Run
`bun run check` (svelte-check) before committing UI changes. `make web` builds into
`internal/ui/web/build`, which the Go binary embeds.

## Tests

```bash
go test ./...                   # all
go test -race ./internal/agent  # the agent runs goroutines; use -race when touching it
make check                      # tests + go vet + svelte-check
make cover                      # the coverage rule against origin/main
make limits                     # memory, CPU and process limits on real cgroups
make e2e                        # browser tests on a throwaway server
```

### The rule: what was fixed stays fixed

Every fix comes with a test that fails without it, and every feature with tests of
its rules and of its main path, so a later change cannot bring a solved problem back.

- **Unit tests** sit next to the code (`*_test.go`), at the level where the behaviour
  lives: a domain rule, a parser, a node.
  The web interface's pure logic has its own (`*.test.ts`, run with `bun test src` in
  `internal/ui/web`; CI runs them in the web job).
- **End-to-end tests of the API** start the real HTTP handlers on a temporary database
  and drive them as a client would (`internal/api`: `ctlServer`, `restServer`; `resource_*_test.go` drive the infrastructure through REST, `capi` and MCP), or
  run the assistant with a scripted model (`internal/agent`: `setup`).
- **Tests with real containers** skip where the machine cannot run them. In CI they must
  run: `CAPIVARAFLOW_TEST_REQUIRE` names what may not be missing (`engine`: containers;
  `limits`: cgroups). Limits need the test program alone in a cgroup of its own, which
  `scripts/with-cgroup.sh` gives it (`make limits`).
- **What belongs to a workspace stays there.** `internal/api/foreign_ids_test.go` makes one
  object of each kind in two workspaces and asks for one's under the other, on every route
  of the reference. A route with a new kind of object fails it until `tenant()` makes one.
- **Updates** are tried on a database an earlier release wrote
  (`internal/store/testdata/v0.1.45.sql`, made-up data, `upgrade_test.go`): a migration
  that loses something fails there.
- **Browser tests** (`internal/ui/web/e2e`, Playwright) walk through a screen on a
  desktop (1280 px) and a phone (390 px). A bug people could see gets one that repeats
  what they did; name the version in a comment (`// v0.1.41: ...`).
  Touch gestures use raw touch events (`Input.dispatchTouchEvent`, see
  `e2e/phone-touch.spec.ts`); only Chromium runs in CI, so a bug seen in Safari on an
  iPhone is repeated by checking what the fix does (a cancelled drag) in Chromium.

**Coverage.** CI runs `go test -coverpkg=./... -coverprofile=cover.out ./...`, so code
counts as covered when any package's tests run it, then `scripts/covercheck`:

- at least **85%** of the statements the pull request adds or edits (non-test Go files,
  compared with the base branch) must be run by a test; the failure lists the lines that
  no test runs;
- the total must not fall below `.coverage-baseline`. When it goes up by half a point or
  more the check says so: raise the file in the same pull request, so the floor only
  climbs. The goal is 80% overall. The file holds the number **CI** measures: some
  tests (containers, Docker) run only where the machine allows them, so a local total
  can be higher; take the number from the CI log.

Locally: `make cover` (compares with `origin/main`; fetch first).

**Browser tests.** `make e2e` builds the binary and runs Playwright. The first time,
install the browser: `cd internal/ui/web && bunx playwright install chromium`.
`e2e/serve.sh` starts a throwaway server (fresh data folder, throwaway master key, one
administrator whose password is made at each run) on port 7891 (`E2E_PORT`).
`auth.setup.ts` signs in once, skips the tour and the cookie notice, and saves the
session; the other tests reuse it (the server allows only a few sign-ins a minute per
account). Helpers are in `e2e/fixtures.ts` (`createWorkflow`, `theme`,
`noSidewaysScroll`). Tests run on the `desktop` and the `phone` project; a test for one
layout skips the other with `test.skip(({ isMobile }) => ...)`. Two spec files run at a
time on the same server (the tests of one file stay in order), so a spec makes what it
needs under its own names and never counts on what another left. A failure in CI keeps
the Playwright report as a build artifact for a week.

Testing conventions:
- **Agent tests** (`internal/agent/agent_test.go`) use scripted fake providers. `setup(t)`
  builds a full stack on a temporary SQLite database. `router` routes by system prompt
  to test subagents.
- **Engine tests** run real graphs against SQLite.
- **Container engine tests** (`internal/container`) build a static test program, pack it
  as an image and run real containers: no network or Docker needed, only unprivileged
  user namespaces. Test binaries that start containers handle `__container-init` in
  `TestMain`, because the engine re-executes the running binary as the container's init.
  They need the runc binary the build embeds: `make runc` fetches it once. `make cover`
  also counts what init runs in its own processes (`scripts/cover-init.sh`).
- **Docker tests** run against a real daemon only when `CAPIVARAFLOW_TEST_DOCKER_IMAGE` names
  an image already present locally (nothing is downloaded), e.g.
  `CAPIVARAFLOW_TEST_DOCKER_IMAGE=ubuntu:24.04 go test ./...`. `CAPIVARAFLOW_TEST_DOCKER_HOST`
  picks another daemon.
- **Vault tests**: `crypto.TestVault()` gives a vault with a random key and in-memory
  key storage.

New behaviour needs a test at the level where it lives (domain rule, then unit test;
engine/agent flow, then integration test with `setup`).

## README screenshots

The pictures in `docs/images/` come from a demo server with made-up data, taken by a
script, so they can be taken again whenever a screen changes (the rule is in
[AGENTS.md](../AGENTS.md)). `internal/ui/web/screenshots/seed` holds the demo: a table
of orders, an app that reads it, the README's example workflow, a workflow that
declares a small stack (a database, an API, a site, a nightly task) and a firewall.

```bash
make build
# 1. A throwaway server, with its own key and data folder, on a free port.
./dist/capi local keygen > /tmp/shots.key
./dist/capi local run --data-dir /tmp/shots-data --master-key-file /tmp/shots.key --port 7814
# 2. In another terminal: the demo account (the password comes from the environment),
#    then restart the server once so the CLI finds it.
CAPIVARAFLOW_DATA_DIR=/tmp/shots-data CAPIVARAFLOW_NEW_PASSWORD=... \
  ./dist/capi local user create --admin --email ana@harbor.example --name "Ana Moreira"
# 3. A workspace named Harbor Coffee, the CLI signed in to it, and the seed.
CAPIVARAFLOW_CTL_CONFIG=/tmp/shots-data/ctl.yaml ./dist/capi workspace create "Harbor Coffee"
export CAPIVARAFLOW_CTL_CONFIG=/tmp/shots-ctl.yaml
./dist/capi login http://127.0.0.1:7814 --name shots   # choose Harbor Coffee when authorizing
cd internal/ui/web/screenshots/seed
capi="../../../../../dist/capi"
$capi apply -f orders.yaml && $capi table import orders orders.csv
$capi workspace connection create smtp --name "Team mailbox" --from-file mailbox.yaml --set password=example
$capi apply -f sales.yaml -f order.yaml -f stack.yaml --publish
$capi apply -f fw.yaml        # after the stack's domains exist
# 4. The pictures (1280 px wide, dark theme), written to docs/images.
cd .. && SHOT_EMAIL=ana@harbor.example SHOT_PASSWORD=... bun shots.mjs
```

The stack pulls three small public images the first time. Look at every picture before committing it
([the checklist](frontend.md#reviewing-pictures)): no real names, addresses or data, no
warning banner of the machine it was taken on, nothing cut off. A new picture is added
to `shots.mjs` and to the three languages of the README.

### Pictures of the user guide

The pages of `docs/guide` show pictures too, one of each per language of the interface, in
`internal/ui/web/static/guide/<language>`. One command takes them all. It starts a server
of its own in a temporary folder, fills it with a made-up shop in each language
(`screenshots/guide-shop.mjs`; the words are in `guide-words.mjs`), plays the AI provider
and the mail server, and stops everything at the end. The pictures `container` and `domain`
run a small program, `traefik/whoami`, which is downloaded:

```bash
make build
cd internal/ui/web
CAPI_BIN=../../../dist/capi bun screenshots/guide.mjs               # all, in every language
CAPI_BIN=../../../dist/capi bun screenshots/guide.mjs pt-BR canvas  # one, in one language
```

Take a picture again when its screen changes. A new one is a function in `guide.mjs`
that opens the screen, and a line in the page: the pages name the English picture, and a
site written in another language shows the one of that language. Pictures go inside the
binary, so each stays small (about 25 KB): a small window, and only the screens that words
alone do not explain. Look at each one, as above.

## Database migrations

The schema lives in its own package, [`internal/store/migrations`](../internal/store/migrations),
one migration per file named `<YYYYMMDDHHMMSS>_<what>.go` (lower snake case; a test
checks the name and that no two share a timestamp). bun applies them in that order and
records each in `bun_migrations`; the server applies pending ones when it starts
(`auto_migrate`), which is how an update brings the schema along.

- **The first files create one resource each**, with all its columns and indexes:
  `…_create_users.go` (users, sessions, API keys, invites), `…_create_workflows.go`,
  `…_create_executions.go`, `…_create_services.go` and so on.
- **A migration that creates a table declares its own copy of it** as a Go struct,
  inside the migration file. That copy never changes, so a migration makes the same
  table on every server whatever version runs it. The row types in `internal/store`
  are another thing: they change with the code. bun turns the struct into the DDL of
  SQLite, Postgres and MySQL, so one file serves the three.
- **A released migration is never edited.** A change is a new file:
  `…_alter_users_add_phone.go` (bun's `NewAddColumn`, `NewCreateIndex`…), or
  `…_create_<table>.go` for a new resource. It must keep what servers already store.
- **Each migration runs in a transaction** (`createTables` does it for new tables):
  one that fails leaves nothing behind. MySQL commits DDL on its own, so there a
  failure may leave part of it.
- **One server migrates at a time.** The lock (`migrate_lock.go`) belongs to the process (the
  data folder, on SQLite) or to its connection (Postgres, MySQL), so a server stopped in the
  middle does not keep the next one from starting. An older version put back on a newer
  database works, as migrations only add, and says so in the log.
- **On the other databases too.** `scripts/test-databases.sh` starts a Postgres, a MySQL and
  a MariaDB with Docker, runs the migrations and the store's tests whose names end in
  `Elsewhere` on each and removes them; CI runs it when Go changes. MySQL's times get their microseconds after the
  migrations (`internal/store/mysql_times.go`), and a text column there takes a default only
  between parentheses (`default:('')`).
- **Row types and migrations must agree.** `internal/store/schema_test.go` migrates an
  empty database and fails when a row type has a column no migration made, or the
  other way round. A new table also adds its row type to `rowModels` there.

The schema started over after v0.1.44 (the files dated 2026-12-18). A database made by
v0.1.44 or older is refused when the server starts, with a message saying to install
on an empty data directory: its tables came from migrations this version no longer has.

In `internal/store`, one file per resource, named after its table (`users.go`,
`api_keys.go`, `jobs.go`…), holds the row type and its queries, with its tests beside
it. Commands:
- `capi local migrate` applies pending migrations;
- `capi local migrate status` lists them.

## Commits

Use Conventional Commits in English (see [AGENTS.md](../AGENTS.md)). Example:

```
feat(nodes): add docker.container node

Runs a container through the Docker Engine API with pull, env and volume
options. Marked destructive because it can replace running containers.
```

Commit small, working steps and push. Update the docs in the same commit when
behaviour, commands or architecture change.

## Installing as a service

Installing is two separate things:

1. `deploy/install.sh` puts the **binary** on the machine, and nothing else. As root it
   goes to `/opt/capivaraflow/bin/capi` with a link at `/usr/local/bin/capi` (on the
   `PATH` at once, `sudo` included); as a user, to `~/.capivaraflow/bin` with a link in
   `~/.local/bin`. That is all a laptop needs for `capi`.
2. `capi local install` (in `internal/service`) sets the binary up as a **systemd
   service**. `install.sh --server` runs it after placing the binary, and an earlier
   server (its unit exists) is upgraded as one without the flag.

```bash
# three separate cases; run only the one you need
curl -fsSL https://raw.githubusercontent.com/capikit/capivaraflow/main/deploy/install.sh | sh  # only capi, on a laptop
curl -fsSL .../install.sh | sudo sh -s -- --server --port 8000 --address 0.0.0.0                        # a server
sudo capi local install --public-ports                                                                  # a server, from a binary already here
```

The binary owns the service so the units always match it, an offline machine needs only
the binary (`scp` it, then `sudo ./capi local install`), and the setup is Go with
tests instead of bash. The service commands are `install`, `uninstall [--purge]`,
`start`, `stop`, `restart`, `enable`, `disable`, `status` (systemd's view plus whether
`/api/v1/health` answers) and `logs [-f] [-n N]` (journalctl).

Without systemd (a plain `ubuntu:24.04` container, where `/run/systemd/system` does not
exist) `capi local install` refuses with a hint and `install.sh --server` installs the
binary and prints the same hint: run `capi local run` in the foreground and let the
container runtime restart it.

Until 0.1.49 the binary was called `capivaraflow` (`capivaraflow_linux_<arch>` in releases);
from 0.1.50 it is `capi`. The installer and `capi local install` remove the old
file. A server on 0.1.49 or earlier cannot update itself to 0.1.50 (it looks for the old
file name): run the install script again.

Without `--binary` the script downloads `capi_linux_<amd64|arm64>` from the latest
release (or `--version vX.Y.Z`) and checks it against the release's `SHA256SUMS`; from a
checkout it uses the build next to it (`dist/capi`). It is POSIX `sh`, and runs from a
`main` function called on its last line, so a download cut short never runs half of it.
`CAPIVARAFLOW_REPO` and `CAPIVARAFLOW_DOWNLOAD_URL` point it at a fork or a mirror.

| Path | What |
|---|---|
| `/opt/capivaraflow/bin/capi` | the binary, root-owned, replaced atomically on upgrade |
| `/usr/local/bin/capi` | a link to it, the only file on the `PATH` outside `/opt/capivaraflow` (replaces the old `/etc/profile.d/capivaraflow.sh`, removed on upgrade) |
| `/opt/capivaraflow/config.yaml` | settings, `root:capivaraflow 0640`, written once by `capi local config init` with every key commented (`--address`, `--port`, `--docker` of `capi local install` set its first values) |
| `/opt/capivaraflow/capivaraflow.env` | secrets and overrides as `CAPIVARAFLOW_*` (or `ANTHROPIC_API_KEY`…) lines, `root:capivaraflow 0640`, read by the unit with `EnvironmentFile=` and by the `capi local` commands typed on the server |
| `/opt/capivaraflow/data/` | database, files, images, containers (`capivaraflow`, `0750`) |
| `/opt/capivaraflow/home/` | `HOME` of the service user, for CLI tools such as Codex, Claude Code, Antigravity and OpenCode (log in to them as that user) |
| `/etc/systemd/system/capivaraflow.service` | the unit |
| `/etc/systemd/system/capivaraflow.socket` | the ports (the panel's and, when set, `http_addr`/`https_addr`), held by systemd so they stay open while capivaraflow restarts; written from the settings by `capi local install`, and by `capi local restart` and `start` when an address or a port changed (`internal/service/ports.go`). Restarted another way, the server answers only what the settings say, closes what comes in on a port they no longer name, and says in its log that `capi local restart` is missing (`internal/app/inherit.go`) |
| `/etc/systemd/system/capivaraflow-update.{path,service}` | installs updates approved in the app (root) |
| `/etc/credstore.encrypted/capivaraflow.master_key` | the master key, encrypted by `systemd-creds` |

- The master key is generated by `capi local keygen` and piped straight into
  `systemd-creds encrypt`, so it never touches disk in clear text. The unit loads it with
  `LoadCredentialEncrypted=` and capivaraflow reads it through `CAPIVARAFLOW_MASTER_KEY_FILE`.
  On systemd older than 250 it falls back to a root-only `/etc/credstore/` file and
  warns. The encrypted key is bound to the machine: back it up with
  `systemd-creds decrypt --name=master_key /etc/credstore.encrypted/capivaraflow.master_key -`.
- The service runs as the system user `capivaraflow` with `Delegate=yes`, so the built-in
  container engine enforces memory, CPU and process limits. `KillMode=process` keeps
  containers running across restarts and upgrades (they are adopted again);
  `capi local uninstall` ends them.
- Hardening keeps rootless containers working: `PrivateTmp`, `ProtectSystem=full`,
  `ProtectHome`, writes only to `data/` and `home/`. No `RestrictNamespaces` or system
  call filter, since containers need user namespaces and mounts, and no
  `NoNewPrivileges`, since the setuid helpers `newuidmap`/`newgidmap` give containers
  their users (as with rootless Podman).
- `--public-ports` adds `AmbientCapabilities=CAP_NET_BIND_SERVICE` to the unit, so the
  service (still the `capivaraflow` user) can listen on :80 and :443 for domains with
  automatic HTTPS (`http_addr`, `https_addr`). Without it the line stays commented; once
  granted it is kept on later runs. The capability is inherited by processes capivaraflow
  starts, so a container with `network: host` could also bind low ports.
- It installs those helpers (package `uidmap`, or `shadow-utils`/`shadow` elsewhere;
  on a new server, after bringing the list of packages up to date)
  and gives the `capivaraflow` user 65536 ids in `/etc/subuid` and `/etc/subgid`, the first
  free range from 100000. Containers then have users 0..65535 (`USER postgres`, apt's
  `_apt` work); without them they still run, with root as their only user.
- On Ubuntu 23.10+ (`kernel.apparmor_restrict_unprivileged_userns`) it installs an
  AppArmor profile that allows user namespaces for the binary. A binary installed for one
  person (`~/.capivaraflow/bin`, `capi local run`) needs one of its own, which only root can
  write: `install.sh` and the server's log say so and give the command
  (`capi local allow-containers`, `internal/service/apparmor.go`).
- The service runs `/opt/capivaraflow/bin/capi local run --config /opt/capivaraflow/config.yaml`.
  To change a setting, edit `config.yaml` (or put secrets in `capivaraflow.env`), check it
  with `sudo capi local config validate` and `sudo capi local restart`, which refuses a
  file the server would not start with and leaves it running.
  On the server the binary finds `config.yaml` by itself (it sits next to `bin/`), so
  admin commands need no `--config`.
- Installs from before this layout had `capivaraflow.yaml`; the installer renames it.
- It is idempotent: running it again changes only what differs (the binary, the units,
  the AppArmor profile), keeps config, data and key, and restarts capivaraflow only when
  something changed. `capi local uninstall` removes the service and the binary and
  keeps data; `--purge` asks to type "delete" on the terminal (or takes `--yes`) and
  deletes `/opt/capivaraflow`, the key, the user and its id ranges: nothing else is left.

It was tested in an Ubuntu 24.04 container with systemd: install, a Python Code block in
the built-in engine with limits enforced, a piped (`curl | bash`) download checked
against `SHA256SUMS`, a tampered binary refused, a second run that changed nothing, an
update approved through the API and installed by `capivaraflow-update`, uninstall and purge. systemd credentials do
not work inside Docker, so that test loaded the key from a file instead.
After the split into `install.sh` and `capi local`, both were tested again in
Ubuntu 24.04 containers: without systemd (binary only as root and as a user, `--server`
falling back to the hint, uninstall), and with systemd (`--server`, a second run that
changed nothing, `start`/`stop`/`status`/`logs`, `capi` on the server through
`ctl.yaml`, and `uninstall --purge` leaving nothing behind).

## Commit identity

Commits are public, so they carry a noreply address, not a personal one. After cloning:

```sh
git config core.hooksPath .githooks
git config user.email "ID+USER@users.noreply.github.com"   # GitHub: Settings > Emails
```

The `pre-commit` hook in `.githooks` refuses a commit whose author address is anything
else. On GitHub, "Block command line pushes that expose my email" does the same on the
server side.

## Updates

The server looks up the latest GitHub release a minute after start and then twice a
day (`update.check`, on by default; `update.repository`, `update.api_url`,
`update.download_url` for forks and mirrors; the address the project had until
2026-12-25 still counts as the official one). Administrators of the server see a banner and
the Updates section in Settings, with the release notes. Nothing installs until an
administrator approves it (or chose automatic updates, below):

1. The server makes a backup of everything (trigger `update`, listed in Backups); if
   the backup fails, nothing is installed.
2. The app writes the version to `CAPIVARAFLOW_UPDATE_REQUEST_FILE`
   (`/opt/capivaraflow/data/update/request`, set by the installer's unit). Without that
   variable (a server started by hand) it only reports the release and shows
   `capi local update`.
3. `capivaraflow-update.path` sees the file and starts `capivaraflow-update.service` as root, which
   runs `capi local recover --request FILE --restart capivaraflow.service`.
4. That command accepts only a small regular file (no symlinks) holding a release
   version newer than the installed one, downloads the binary for this platform, checks
   the signature of the release's sums (see "Signing a release" below) and
   its SHA-256 against `SHA256SUMS` and that it reports the version, keeps the binary it
   replaces as `capivaraflow.previous`, replaces it atomically and restarts capivaraflow.
   Containers keep running. The restart cuts nothing short: the old server first lets
   running executions and assistant answers finish (up to `exec.drain_timeout`, 10
   minutes; Settings > Server > Updates says what it waits for and until when, and its "Restart
   now" button, `capi admin update --now` or `sudo capi local restart --now` stop the
   wait), queues what arrives meanwhile for the new one, and the ports stay open
   through `capivaraflow.socket`, so requests made in those seconds wait instead of
   failing (see "Stopping without cutting work short" in architecture.md).
5. The new server applies its database migrations on start (`auto_migrate`). The
   updater asks `/api/v1/health` for up to two minutes: when the new version does not
   answer, it puts `capivaraflow.previous` back and restarts again, so the server is not left
   down. Either way it writes how it ended beside the request (`update/result`), which
   `GET /api/v1/update` returns as `last`.
6. The page polls `/api/v1/health` and reloads when the new version answers; after a
   rollback it shows what went wrong and that the previous version is running.

The rollback covers the binary. Data is not restored on its own: if a release changed
the database before failing and the previous version cannot read it, restore the backup
from step 1 with `capi local restore`.

From any machine, `capi admin update` asks the server of the current context to do all of the
above (after a question naming the target; `capi admin update list` shows the releases it can
install). On the server's machine, for recovery with the server down: `capi local recover`
prints the installed and latest release; `sudo capi local recover --install latest`
installs it over this machine's binary. `capi local update` updates
this machine: its server the same way, or, when it runs none, the capi file.
It prints each step as it runs (latest release, checksums, download, SHA-256, a trial
run of the new binary, the replacement, and with `--restart` the restart and the health
check): on a terminal the download is a bar redrawn in place with its speed, elsewhere
(a pipe, the journal of the update unit) a line every 25%. `update.Client.Progress`
is where the steps come from.

### Automatic updates

Settings > Server > Updates has a choice, "Only notify" (the default) or "Install
automatically" on a schedule, in the server's local time. The schedule is picked in plain
words with the shared schedule picker (`SchedulePicker.svelte`, also used by Backups):
every day, weekdays, certain days of the week, once a week, once a month (day 1 to 28, the
last day or the last weekday) or a custom cron line, with the next three runs previewed by
`GET /api/v1/schedule/next`. It is stored as a cron line of 5 fields (minute hour day month
weekday). Every schedule of the server is read by `domain.ParseSchedule`: as the day, `L` is
the last one of the month and `LW` the last from Monday to Friday (it does not know the
holidays), alone or in a list (`15,L`), with `*` as the weekday.

The same setting is `GET`/`PUT /api/v1/update/auto` (administrators of the server; a change
needs a person in the panel or a capi key that is not read-only, never MCP). `PUT` takes
`{mode: notify | auto, schedule: "0 4 * * 1-5"}`, or the older `{mode, at: "04:00"}`
meaning every day at that time; a schedule that is not 5 valid fields (robfig/cron's
standard parser; descriptors such as `@daily` are refused) answers 400. `GET` returns
`mode`, `schedule` (always filled: from `at` when only a time of day was saved), `at`,
`next`, `source`, `available` and `last`. Settings saved before schedules existed hold
only `{mode, at}` and keep working as every day at `at`.

Precedence: what was saved in the panel or through the API (the instance setting
`update.auto` in the database) wins; then the configuration key `update.auto_schedule`
(a cron line, default empty); then `update.auto_at` (every day at that time). `update.auto`
gives the mode. The configuration keys only give the value while nothing was saved
(`source` in the answer says which: `panel` or `config`). An invalid configuration value
falls back to "only notify".

A goroutine (`update.Auto`, wired in `internal/app`) looks once a minute. `update.Decide`
is the whole rule, a pure function of the time, the setting, the checker's view and the
last attempt; it installs only when all of these hold:

- the mode is `auto` and the server was installed as a service (the request file is
  set; otherwise the panel says why it is unavailable and `PUT` refuses `auto`);
- the latest scheduled time at or before now is less than an hour ago (so a restart at
  that very minute does not skip the run); at the start of that hour the release is
  looked up again once;
- the latest GitHub release is newer than the running version, and no update is
  already asked for;
- that release was not already tried in this scheduled run (an attempt at or after the
  scheduled time; a restart inside the hour does not try again), and it never failed
  before.

It then takes exactly the panel's path (`Checker.RequestWithBackup`: the backup, then
the request file; steps 1 to 5 above), so only a verified GitHub release is installed
and an unhealthy one rolls back. The attempt is recorded (instance setting
`update.auto.last`) before asking, because the server restarts; the next server, or the
same one after a rollback, reads the updater's result and records `ok` or `failed`.
A failed release is never tried again on its own: the panel shows the error until the
server runs that release or a newer one (a manual update, or the next release). When
another backup is under way (an administrator updating by hand at the same moment),
the attempt is not a failure: nothing is recorded and the next minute looks again. Audit log: `instance.update.settings` (a
change of the setting), `instance.update.auto` (an attempt starts),
`instance.update.auto.ok` and `instance.update.auto.failed`, the last three with the
system as the actor.

## Branches and releases

Nobody commits to `main`. The path of a change:

1. A branch off `main` (`feat/...`, `fix/...`, `chore/...`), in small Conventional Commits.
2. A pull request: CI runs on it. It updates the docs that describe what it changes
   (README in its three languages, `AGENTS.md`, `docs/`, the example config).
3. A try on a development server (a scratch data directory, a throwaway master key).
4. A merge into `main` when the block is done, **without** raising `VERSION`: nothing is
   published, and the work waits in `main` for the next release.
5. A release: a small pull request that only raises `VERSION` and says, in plain words,
   what the batch brings. Before v1 as often as a batch is worth it, from v1.0.0 on about
   once a week: every update restarts the servers that install it, and every version is one
   more to follow. An urgent security fix, or a fix for something broken in production, is
   released at once.
6. Servers install the published release (Settings > Server > Updates, automatically at the time
   chosen there, or `capi admin update`).


`make build` produces `dist/capi`; the version comes from `git describe`
(`-X capivaraflow/internal/app.Version`). `make release` (after `make web`) cross-compiles
`dist/release/capi_linux_amd64` and `capi_linux_arm64`, plus `SHA256SUMS`: releases
are Linux only, where capivaraflow runs as a service. No C toolchain is needed; other targets
still build with `make release PLATFORMS="darwin/arm64 windows/amd64"`.

**What the binary carries.** The interface's text files and runc are embedded compressed
(`scripts/pack`, called by `make web` and `make runc`): browsers get the interface's files as
they are kept, and runc is opened when it is put in the data folder. When a library is
added, compare the binary's size before and after: the linker keeps every exported method
of the types in use, so a client with hundreds of calls costs megabytes for the one that is
needed.

**runc.** The binary carries the official runc builds for amd64 and arm64
(`internal/runc`): `make runc`, which the other targets call, fetches them into
`internal/runc/bin` (git-ignored, compressed) and refuses files whose sums are not in
`internal/runc/SHA256SUMS`. To take a new version, usually from Dependabot's pull request on
`internal/runc/upstream/go.mod`: run `scripts/fetch-runc.sh --update`, which checks the
list of sums against the keys of runc's maintainers, run the engine's tests and commit
`VERSION` and `SHA256SUMS`. A security fix of runc is released at once.

Signing a release (its owner, on their own machine): after GitHub publishes it,
`make sign-release VERSION=v1.2.3` asks for the key's password first and needs nothing more
from you. It then builds the same version again (under a minute, once the tools are cached), goes on only when the files are byte for byte the published ones (the build is reproducible: `-trimpath`,
`-buildvcs=false`, the compiler named in `go.mod`, and a web build named after its files), signs `SHA256SUMS`
and uploads `SHA256SUMS.minisig`. Until then the release is a pre-release on GitHub; signing
makes it the latest one, which servers are offered and `deploy/install.sh` takes. The key is
made once with `go run ./scripts/release-sign new`: the public half goes in
`internal/update/release.pub`, the private one stays encrypted in the user's configuration
folder (`CAPIVARAFLOW_RELEASE_KEY` for another place). A server
that carries the key is neither offered nor able to install a release that is not signed,
so every release is signed before the servers are updated. Losing the key or its password
means installing the next version by hand on each server: keep a copy of both.

Publishing the official modules (the same person, with the same key): after a change to
`modules/` is merged, `make sign-modules` packs the modules of `main`, signs their list and
uploads both to the `modules` release, which is marked as a pre-release so that it is never
taken for a version of capivaraflow. It needs no release of capivaraflow. Packages already
published stay as they are: lists signed before name them. `make sign-release` refuses a
version whose modules are not published yet, because a server that updates downloads them.

GitHub Actions:
- every action is named by its full commit, with its version in a comment, so what runs is
  what was reviewed. `.github/dependabot.yml` proposes the newer ones once a month, in one
  pull request; a new action is added the same way.
- `.github/workflows/ci.yml` runs on pushes to `main` and pull requests: gofmt, vet,
  tests with the coverage rule, the race detector on the concurrent packages, `sh -n`
  and shellcheck on the installer, and `make release` (Linux amd64 and arm64) in the
  `test` job; `svelte-check` and the interface's unit tests in `web`; the browser tests
  in `e2e`; the container engine's tests on an arm64 machine in `arm64`.
- `.github/workflows/security.yml` runs gitleaks and `scripts/check-private.sh` on
  every pull request and every push to `main` (the `leaks` check).
- `main` is protected on GitHub (a ruleset): changes only through pull requests, whose
  `test`, `web`, `e2e` (CI) and `leaks` (Security) checks must pass; no force pushes, no
  deleting it. A pull request runs only the jobs its files need (the `changes` job sorts
  them), and a job skipped that way counts as passed: only `LICENSE` or
  `VERSION` (a release) skips them all; only documentation runs `test` with just the
  test that reads the docs (the commands a page mentions must exist); only `internal/ui/web` runs `web` and `e2e`;
  anything else runs `test` and `e2e`, plus `web` when the interface changed. `leaks`
  always runs.
- `.github/workflows/release.yml` runs on every push to `main` and reads the `VERSION`
  file (`1.2.3`, or `1.2.3-rc.1` for a pre-release). When that version has no release
  yet: tests (skipped when the commit changes only `VERSION` and CI passed on `main`
  for the commit before it: the same code), `make release`, a check that the binary reports the version, then
  `gh release create` (which also creates the `v1.2.3` tag on that commit) with generated
  notes and the binaries. Otherwise it does nothing. The installer and the updater
  download from these releases.
- Both are kept short by caches: Go's build and test cache and the modules (saved on
  `main` after every CI run, so only what changed is compiled and tested again; a tag
  reuses them), and the built web interface (rebuilt only when `internal/ui/web`
  changes). `svelte-check` runs in a job of its own beside the Go one. A push to `main`
  that touches only `docs/`, Markdown files, `LICENSE` or `VERSION` does not run CI. A run right after
  a change to `go.sum`, or one that touches most packages, is the slow one.

To release: merge a pull request that raises `VERSION`; the workflow creates the tag.
Pre-releases are not offered as updates. Versions follow semver; commit types drive the
generated notes.
