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

## Release build

`make build` produces `dist/llmflow`. The version comes from `git describe`
(`-X llmflow/internal/app.Version`). Cross-compile with `GOOS`/`GOARCH`; no C
toolchain is needed.
