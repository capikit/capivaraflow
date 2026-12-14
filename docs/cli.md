# Command line

The `llmflow` binary has two kinds of commands:

| Kind | Commands | Runs | Talks to |
|---|---|---|---|
| Server administration | `serve`, `config`, `migrate`, `user`, `keygen`, `rotate-master-key`, `update` | on the server | its config file and database |
| Client | `llmflow ctl ...`, `llmflow infra ...` | anywhere | a server's REST API, with an API key |

`ctl` never reads the server's config file, so anyone can use it from a laptop or a CI
job. It is a thin client: everything it does goes through `/api/v1`, with the same
permissions as the panel (the API key acts as the user who created it).

## Connecting

Create an API key in the panel (Settings > API keys), then:

```bash
llmflow ctl login --server https://llmflow.example.com   # asks for the key, without echo
echo "$KEY" | llmflow ctl login --server https://llmflow.example.com --workspace Marketing
```

The login is saved in `~/.config/llmflow/ctl.yaml` (`0600`; `$LLMFLOW_CTL_CONFIG` names
another file). In CI and scripts, set `LLMFLOW_SERVER`, `LLMFLOW_TOKEN` and optionally
`LLMFLOW_WORKSPACE` instead; they win over the file. `--insecure` skips certificate
checks for self-signed test servers, and `login` warns about plain `http://` to a
remote host. The client never follows a redirect to another host with the token.

## Commands

| Command | Does |
|---|---|
| `login`, `logout` | connect, forget the saved login |
| `list workflows\|executions\|projects\|connections\|tables\|apps\|applications\|routes\|jobs\|types` | `--project`, `--workflow`, `--failed`, `--limit`, `-o table\|json\|yaml` |
| `show workflow NAME`, `show execution ID`, `show table NAME` | details, or a data table's rows; `-o json\|yaml` |
| `run WORKFLOW` | runs the draft, prints each step as it finishes and the last result; exits 1 when it fails. `--data '{...}'`, `--data-file`, `--no-wait`, `--timeout` |
| `logs EXECUTION` | each step; `--step NAME` for its full input and output, `-f` to follow |
| `export WORKFLOW`, `export --app SLUG`, `export --kind application\|route\|job NAME` | the workflow, app or infrastructure resource as a YAML file (`-o file`) |
| `apply -f FILE` | create or update workflows, apps (`app:`), tables (`table:`), applications (`application:`), routes (`route:`) and jobs (`job:`) images (`image:`) from YAML; `--dry-run`, `--publish`; several `-f`, or `-f -` |
| `delete workflow NAME` | asks to type the name, or `--yes` |
| `explain workflow\|app\|table\|application\|image\|types\|TYPE` | the file format, the step types, one type's settings with an example |

Workflows are found by name (any project, case-insensitive) or id; when two share a
name, the command lists their ids.

## App and table files

A file that starts with `app:` describes an app; applying it replaces the app with
the same slug. One that starts with `table:` creates the table or adds the columns it
lacks, never removing anything. `llmflow ctl explain app` and `explain table` print
the formats and every block (`internal/manifest/resources.go`).

## Infrastructure files

Files that start with `application:`, `route:`, `job:` or `image:` describe infrastructure
(`internal/manifest/infra.go`). The server applies them (`POST /infra/apply`, through
`internal/infra`, the same path the page and the MCP `apply_infra` tool take): the
resource with that name is created or updated in place, and applying the same file again
changes nothing. `llmflow ctl explain application` prints the four formats. A route with a
host takes `tls: auto | manual | off` (default `auto`, left out of exports); `ctl list
routes` shows each route's certificate state (the `tlsStatus` of `GET /routes`: `issued`
with its expiry, `pending`, `error` with the CA's message, `manual`, `off`, or `disabled`
when `acme.enabled` is off). An `image:`
file is built in the background when its definition changed; `llmflow infra images
builds NAME` shows the status and the build log.

### Configuration and secrets

Applications and jobs take configuration the way Kubernetes pods take ConfigMaps and
Secrets, in a smaller form:

```yaml
application: api
image: ghcr.io/me/api:1
env:
  MODE: production                                  # a plain value
  DB_PASSWORD: { secret: main-db, key: password }   # a field of the connection "main-db"
files:
  - path: /etc/api/config.yaml                      # text kept in the definition
    content: |
      level: info
    mode: "0644"                                    # optional, octal; default 0644
  - path: db-password                               # a bare name: /run/secrets/db-password
    secret: main-db
    key: password                                   # default mode 0400
```

- `secret` is a connection's name (Settings > Connections) and `key` one of its fields.
  The value is read from the vault when a container starts; the definition, `export`,
  the API and the audit log hold only names.
- Editing the connection, or the env and files, replaces the application's copies one
  by one (jobs use the new value on their next run).
- Only owners and admins (who manage connections) can add a reference; editors and the
  assistant can change an application that keeps its references. A connection in use
  cannot be deleted or renamed.
- At most 64 files and 1 MB of text together; use a volume for more.

## Infrastructure from the terminal: `llmflow infra`

`llmflow infra` does from the terminal everything the Infrastructure page does:
applications, routes, jobs, image definitions, containers, images, volumes and
networks, with the login of `llmflow ctl` and only through the REST API
(`internal/ctl/infra.go`, `internal/ctl/infra_resources.go`). Every subcommand has
`--help` with examples. Resources are found by name (or id).

| Command | Does |
|---|---|
| `infra apply -f FILE` | create or update applications, routes, jobs and image definitions from YAML (`POST /infra/apply`); a file may hold several separated by `---`; `--dry-run`, several `-f`, `-f -` |
| `infra export [--kind KIND] [NAME]` | a resource as YAML, or without NAME every resource of the kind (or of every kind) separated by `---`, ready for `infra apply`; `-o FILE` |
| `infra apps` | applications with ready copies, restarts and ports; `-o json\|yaml` |
| `infra apps get NAME` | the application's YAML file (`-o json`: the API record with its live state) |
| `infra apps status NAME` | copies, containers, port addresses and last error; `--wait` until every copy runs the latest definition and is ready (`--timeout`, fails after it) |
| `infra apps scale NAME COPIES` | set the replicas (keeps every other field); `--wait` |
| `infra apps restart\|stop\|start NAME` | rolling restart, stop (the definition stays), start; `--wait` |
| `infra apps logs NAME` | every copy's output merged by time, prefixed with the container (`--tail`) |
| `infra apps apply -f FILE`, `infra apps rm NAME` | apply an `application:` file; remove the application and its containers |
| `infra routes`, `infra routes get\|rm NAME`, `infra routes apply -f FILE` | routes with address and target; YAML or `-o json`; remove; apply a `route:` file |
| `infra routes check NAME [PATH]` | a test GET through the route as a visitor would (`GET /routes/{id}/check`); fails on 400 or more |
| `infra jobs`, `infra jobs get\|rm NAME`, `infra jobs apply -f FILE` | jobs with schedule, next and last run; YAML or `-o json`; remove (with its runs); apply a `job:` file |
| `infra jobs run NAME` | start a run; `--wait` prints its output and fails when the run fails (`--timeout`) |
| `infra jobs runs NAME` | the last 50 runs: status, exit code, trigger, duration, error |
| `infra jobs logs NAME [RUN]` | a run's output (default the latest); a run in progress shows its container's output so far |
| `infra jobs stop NAME [RUN]` | stop the runs in progress (or one) |
| `infra jobs pause\|resume NAME` | keep the schedule from starting runs, or let it again |
| `infra containers` (`ps`) | running containers and what they belong to; `-a` also stopped ones, `-o json\|yaml` |
| `infra containers logs\|stop\|start\|rm CONTAINER` | output (`--tail`; the built-in engine keeps the last 3 files of 10 MiB, older lines are dropped), stop (the image's `STOPSIGNAL`, else SIGTERM, then a kill after 10 seconds), start, remove |
| `infra containers exec CONTAINER -- CMD...` | run a command inside a running container and exit with its code; `-e K=V`, `-w DIR`, `-u USER`; piped input is passed on (no interactive terminal) |
| `infra images` | the server's images (shared by every workspace) |
| `infra images pull IMAGE` | download an image |
| `infra images build -t NAME [FOLDER]` | build `local/NAME` from a folder of this machine: `FOLDER/Dockerfile`, `-f FILE` or `--recipe FILE`; `--build-arg K=V`, `--no-cache`; `.dockerignore` honoured; the output streams as it builds |
| `infra images builds [NAME]` | the workspace's image definitions, or one with its last build log |
| `infra images rebuild NAME` | build a definition again in the background (`--no-cache`) |
| `infra images stop-build NAME`, `infra images rm-build NAME` | stop a build in progress; delete a definition (the image stays until `images rm`) |
| `infra images rm IMAGE` | remove an image (instance administrators) |
| `infra volumes`, `infra volumes rm VOLUME` | volumes with size and users; delete one nothing uses |
| `infra networks` | the workspace's networks, with each container's address |

## Workflow files

`internal/manifest` converts between a workflow and a short YAML file. The format is
explained in full by `llmflow ctl explain workflow` (the text is `manifest.Reference`).

```yaml
workflow: Daily dollar rate
project: General
steps:
  - name: Every morning
    type: trigger.schedule
    with: { cron: "0 8 * * 1-5" }
  - name: Get the rate
    type: http.request
    with: { url: https://api.example.com/usd }
  - name: Big change?
    type: core.if
    with: { condition: "{{ $json.change > 1 }}" }
    next:
      true: Tell the team
      false: end
  - name: Tell the team
    type: telegram.sendMessage
    connection: Team Telegram
    with: { text: "Dollar: {{ $json.bid }}" }
```

Rules:
- Steps run in the order written: a step without `next:` passes its result to the step
  below. `next:` is only for branches (one entry per output), jumps, fan-out (a list)
  and `next: end`. A step with several inputs takes `{ step: Merge, input: input2 }`.
- Positions are laid out automatically; on update, steps keep their position, id and
  test data by name, and unchanged links keep their ids, so applying the same file again
  changes nothing (no new revision).
- Connections are referred to by name. Secret settings are never exported and keep
  their saved value on apply. Settings left at their default are not exported.
- `notes:` adds canvas notes; `around:` frames steps.
- Errors carry the line: unknown fields, unknown types and missing steps get a
  suggestion ("did you mean http.request?"). Unknown settings are warnings.

Export orders the steps so the file reads top to bottom: after a step comes its only
successor when possible, otherwise the canvas order (left to right, then top to bottom).

API: `GET /api/v1/workspaces/{ws}/workflows/{id}/export` returns the YAML;
`POST /api/v1/workspaces/{ws}/workflows/apply` takes it as the body
(`?dry_run=1`, `?publish=1`) and answers `{workflow, created, changed, published,
problems}`, with status 422 when the file has errors. The workflow is matched by name
inside its project (`project:`, default the first project). Applying is recorded in
the audit log as `workflow.apply`.
