# Development

## Requirements

| Tool | Notes |
|---|---|
| Go | see `go.mod` |
| bun | frontend package manager and runner |
| git | |
| Codex CLI (optional) | only to use a ChatGPT plan as an AI provider |

## First run

```bash
make build                                   # frontend + dist/llmflow
./dist/llmflow keygen > /tmp/dev.key         # a development master key
./dist/llmflow serve --data-dir data --master-key-file /tmp/dev.key
```

Then:
1. Open http://127.0.0.1:7731. An empty database shows the setup screen, where you
   create the owner account and the first workspace.
2. Add an AI provider in **Settings**. Environment variables also work:
   `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `OLLAMA_BASE_URL`, `NVIDIA_API_KEY`.

Keep the development key outside the data directory, and never commit it. With the
same data directory, a different key is rejected at startup.

## Configuration

Precedence: flags, then environment variables (`LLMFLOW_*`), then `llmflow.yaml`
(see [llmflow.example.yaml](../llmflow.example.yaml)), then defaults.
`llmflow config` prints the effective values with secrets hidden.

| Setting | Default |
|---|---|
| Address and port | `127.0.0.1:7731` |
| Data directory | `data/` |
| Database | SQLite at `data/llmflow.db`; `--db-driver postgres\|mysql --db-dsn …` for others |
| Master key | `LLMFLOW_MASTER_KEY`, `LLMFLOW_MASTER_KEY_FILE` or `--master-key-file` |
| Python in the Code node | off; `--allow-python` (needs `python3`, or set `python_bin`) |
| Container engine (Code languages, Container nodes) | `--container-engine auto` (built-in when the kernel allows unprivileged user namespaces), `builtin`, `docker`, `off` |
| Docker (Docker nodes, or the Docker engine) | off; `--allow-docker`, `docker_host` (default the local socket) |
| Extra Code languages | `code_runtimes` list in `llmflow.yaml` (see [architecture.md](architecture.md#execution-engine)) |

## Frontend loop

```bash
make dev-web        # Vite on :5173 with hot reload, proxies /api to :7731
```

The UI uses Svelte 5 runes, Tailwind v4, shadcn-svelte and @xyflow/svelte. Run
`bun run check` (svelte-check) before committing UI changes. `make web` builds into
`internal/ui/web/build`, which the Go binary embeds.

## Tests

```bash
go test ./...                     # all
go test -race ./internal/agent    # the agent runs goroutines; use -race when touching it
make check                        # tests + go vet + svelte-check
```

Testing conventions:
- **Agent tests** (`internal/agent/agent_test.go`) use scripted fake providers. `setup(t)`
  builds a full stack on a temporary SQLite database. `router` routes by system prompt
  to test subagents.
- **Engine tests** run real graphs against SQLite.
- **Container engine tests** (`internal/container`) build a static test program, pack it
  as an image and run real containers: no network or Docker needed, only unprivileged
  user namespaces. Test binaries that start containers handle `__container-init` in
  `TestMain`, because the engine re-executes the running binary as the container's init.
- **Docker tests** run against a real daemon only when `LLMFLOW_TEST_DOCKER_IMAGE` names
  an image already present locally (nothing is downloaded), e.g.
  `LLMFLOW_TEST_DOCKER_IMAGE=ubuntu:24.04 go test ./...`. `LLMFLOW_TEST_DOCKER_HOST`
  picks another daemon.
- **Vault tests**: `crypto.TestVault()` gives a vault with a random key and in-memory
  key storage.

New behaviour needs a test at the level where it lives (domain rule, then unit test;
engine/agent flow, then integration test with `setup`).

## Database migrations

Add a file `internal/store/<YYYYMMDDHHMMSS>_<name>.go` that registers an up and a down
function with `migrations.MustRegister`. Use bun's query builder (`NewCreateTable`,
`NewCreateIndex`…) so the DDL works on every dialect; for MySQL, skip `IfNotExists`
on indexes. Never edit an applied migration. Commands:
- `llmflow migrate` applies pending migrations;
- `llmflow migrate status` lists them.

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

`deploy/install.sh` (run as root) installs llmflow on a Linux server with systemd:

| Path | What |
|---|---|
| `/opt/llmflow/bin/llmflow` | the binary, root-owned, replaced atomically on upgrade |
| `/opt/llmflow/llmflow.yaml` | config, `root:llmflow 0640`, written once (`--address`, `--port`, `--docker`) |
| `/opt/llmflow/data/` | database, files, images, containers (`llmflow`, `0750`) |
| `/opt/llmflow/home/` | `HOME` of the service user, for CLI tools such as Codex |
| `/etc/systemd/system/llmflow.service` | the unit |
| `/etc/credstore.encrypted/llmflow.master_key` | the master key, encrypted by `systemd-creds` |

- The master key is generated by `llmflow keygen` and piped straight into
  `systemd-creds encrypt`, so it never touches disk in clear text. The unit loads it with
  `LoadCredentialEncrypted=` and llmflow reads it through `LLMFLOW_MASTER_KEY_FILE`.
  On systemd older than 250 it falls back to a root-only `/etc/credstore/` file and
  warns. The encrypted key is bound to the machine: back it up with
  `systemd-creds decrypt --name=master_key /etc/credstore.encrypted/llmflow.master_key -`.
- The service runs as the system user `llmflow` with `Delegate=yes`, so the built-in
  container engine enforces memory, CPU and process limits. `KillMode=process` keeps
  containers running across restarts and upgrades (they are adopted again);
  `--uninstall` ends them.
- Hardening keeps rootless containers working: `NoNewPrivileges`, `PrivateTmp`,
  `ProtectSystem=full`, `ProtectHome`, writes only to `data/` and `home/`. No
  `RestrictNamespaces` or system call filter, since containers need user namespaces
  and mounts.
- On Ubuntu 23.10+ (`kernel.apparmor_restrict_unprivileged_userns`) it installs an
  AppArmor profile that allows user namespaces for the binary.
- Running it again upgrades the binary and keeps config, data and key. `--uninstall`
  removes the service and keeps data; `--purge` (asks to type "delete", or `--yes`)
  deletes data, key and user.

It was tested in an Ubuntu 24.04 container with systemd (install, a Python Code block in
the built-in engine with limits enforced, upgrade, uninstall). systemd credentials do
not work inside Docker, so that test loaded the key from a file instead.

## Release build

`make build` produces `dist/llmflow`. The version comes from `git describe`
(`-X llmflow/internal/app.Version`). Cross-compile with `GOOS`/`GOARCH`; no C
toolchain is needed.
