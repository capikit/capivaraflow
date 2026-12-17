# Command line

The `capivaraflow` binary, on the PATH as `capi`, groups its commands by what they act on
(`capi --help` shows them under these headings):

| Heading | Commands | Runs | Talks to |
|---|---|---|---|
| Automations | `workflows`, `executions`, `assistant` | anywhere | a server's REST API, with an API key |
| Data and apps | `tables`, `apps`, `media` | anywhere | the REST API |
| Integrations | `connections`, `providers`, `modules` | anywhere | the REST API |
| Infrastructure | `infra` (apps, routes, jobs, containers, images, volumes, networks, events) | anywhere | the REST API |
| Account and workspace | `auth` (login, logout, whoami), `workspace` (members, keys, projects, folders, audit), `admin` (users, invites, backups, update, https, manifests) | anywhere | the REST API |
| Files | `apply`, `export`, `explain`, `api` | anywhere | the REST API |
| Server | `server` (start, config, migrate, users, keygen, rotate-master-key, update, restore, service) | on the server | its config file and database |

Every group uses the same verbs: the group alone lists (also `list`, `ls`), and its
subcommands are `show` (also `get`), `create`, `edit`, `rename`, `delete` (also `rm`) and
the group's own actions. `-o table|json|yaml` chooses the output, `-f FILE` reads a file
(`-` for standard input) and `--yes` skips the question before a deletion.

Only `capi server ...` reads the server's config file and takes its flags (`--config`,
`--db-driver`, `--db-dsn`, and `--port`, `--address`... on `server start`); every other
command is a thin client of `/api/v1` that anyone can run from a laptop or a CI job (on
the server itself it can read the server's `ctl.yaml`, below), with the same permissions
as the panel (the API key acts as the user who created it).

Older forms keep working, hidden from the help, so services and scripts written for them
do not break: `capi serve`, `capi user ...`, `capi config ...`, `capi update`,
`capi service ...` and `capi ctl ...` (which prints once where its commands went; set
`CAPIVARAFLOW_NO_NOTICE=1` to silence it).

## Connecting

On the machine where the server runs, nothing is needed, like `kubectl` on a k3s node:
the server writes `data_dir/ctl.yaml` (`0600`, setting `ctl_file`), with its address
and an API key of its first administrator, and `capi` uses it when you have no
login of your own. It looks in `$CAPIVARAFLOW_DATA_DIR`, `./data` and `/opt/capivaraflow/data`
(there, run it as the service's user: `sudo -u capivaraflow capi ...`). To use the
same access from another machine, copy that file to `~/.config/capivaraflow/ctl.yaml` and
change `server`. The key is listed in Settings > API keys as "This server's ctl.yaml";
a revoked one is replaced at the next start, unless `ctl_file: false`.

From anywhere else, sign in through the browser, like `gh auth login`:

```bash
capi auth login https://capivaraflow.example.com
```

It prints a code and opens the panel's "Sign in a terminal" page; check the code and
press Authorize. The terminal then gets its own API key ("Terminal: <machine>",
revocable in Settings > API keys) for the workspace chosen there. With no browser on
that machine, open the printed address on any device. The request lasts 10 minutes, and
only the terminal that started it can collect the key (it holds a secret the page
never sees).

For scripts, pipe a key made in Settings > API keys, or use the environment:

```bash
echo "$KEY" | capi auth login https://capivaraflow.example.com --workspace Marketing
```

The login is saved in `~/.config/capivaraflow/ctl.yaml` (`0600`; `$CAPIVARAFLOW_CTL_CONFIG` names
another file). In CI and scripts, set `CAPIVARAFLOW_SERVER`, `CAPIVARAFLOW_TOKEN` and optionally
`CAPIVARAFLOW_WORKSPACE` instead; they win over the file. `--insecure` skips certificate
checks for self-signed test servers, and `login` warns about plain `http://` to a
remote host. The client never follows a redirect to another host with the token.

## Commands

Workflows are found by name (any project, case-insensitive) or id; when two share a
name, the command lists their ids. Every command has `--help` with examples.

### Automations

| Command | Does | REST |
|---|---|---|
| `workflows` | list (`--project`) | `GET /workflows` |
| `workflows show NAME` | steps, versions and state; `-o json\|yaml` | `GET /workflows/{id}` |
| `workflows run NAME` | runs the draft, prints each step as it finishes and the last result; exits 1 when it fails. `--data '{...}'`, `--data-file`, `--no-wait`, `--timeout`; `--check` changes nothing and prints what the run would change (the plan) | `POST /workflows/{id}/run` |
| `workflows export NAME` | the workflow as a YAML file (`-o file`) | `GET /workflows/{id}/export` |
| `workflows create NAME` | an empty workflow; `--project`, `--folder`, `--description` | `POST /workflows` |
| `workflows edit NAME`, `workflows rename NAME NEW` | name, description, `--error-workflow NAME` (`""` clears) | `PATCH /workflows/{id}` |
| `workflows move NAME` | `--project`, `--folder` (id, name or path `A/B`), `--root` | `PATCH /workflows/{id}` |
| `workflows publish NAME` | a new version, and turn the triggers on (`--no-activate`); `-m` | `POST /workflows/{id}/publish` |
| `workflows activate\|deactivate NAME` | triggers on or off | `POST /workflows/{id}/activate` |
| `workflows versions NAME`, `workflows restore NAME VERSION` | published versions; put one back as the draft | `GET /versions`, `POST /versions/{v}/restore` |
| `workflows delete NAME` | asks to type the name, or `--yes` | `DELETE /workflows/{id}` |
| `executions`, `executions stop ID` | list (`--workflow`, `--failed`, `--limit`); stop a running one | `GET /executions`, `POST /executions/{id}/stop` |
| `executions show ID` | what each step did | `GET /executions/{id}` |
| `executions logs ID` | each step; `--step NAME` for its full input and output, `-f` to follow | `GET /executions/{id}` |
| `executions waits` | paused runs: approvals, waits for a call or a date (`--execution`) | `GET /waits` |
| `executions waits approve\|reject ID`, `executions waits resume ID` | answer an approval (`-m` written answer); resume a wait (`--data KEY=VALUE`) or end a timed one now | `POST /waits/{id}` |
| `assistant WORKFLOW` | the conversation (`--last`) | `GET /workflows/{id}/conversation` |
| `assistant ask WORKFLOW TEXT` | send and print the answer as it comes, with any request it waits on; `--mode plan\|ask\|auto`, `--provider`, `--model`, `--effort off\|low\|medium\|high\|max`, `--no-wait`, `--timeout`, `--replace-last` (in the place of your last message) | `POST /conversation/messages` |
| `assistant stop\|clear WORKFLOW` | stop the answer; forget the conversation | `POST /conversation/stop\|clear` |
| `assistant compact WORKFLOW` | summarise the older messages for the model now; `--focus` what to keep in detail, `--provider`, `--model` | `POST /conversation/compact` |
| `assistant interactions WORKFLOW` | what the assistant waits for (approval, risky run, questions, a connection) | `GET /workflows/{id}/conversation` (`pending`) |
| `assistant interactions approve\|reject\|answer ID` | answer it; `-m`, `--answer ID=VALUE` (repeat for several choices), `--connection NAME` | `POST /interactions/{id}` |

### Data and apps

| Command | Does | REST |
|---|---|---|
| `tables`, `tables show NAME` | list; columns of one | `GET /tables`, `GET /tables/{t}` |
| `tables alter NAME` | `--add NAME[:TYPE]`, `--rename OLD=NEW`, `--drop COL` | `PATCH /tables/{t}` |
| `tables delete NAME` | drop the table and its rows | `DELETE /tables/{t}` |
| `tables rows TABLE` | `--where JSON`, `--sort col,-col`, `--limit`, `--offset` | `GET /tables/{t}/rows` |
| `tables rows insert TABLE` | `--set COL=VALUE` (JSON values), or an object or list with `--data`/`-f FILE` (`-` stdin) | `POST /tables/{t}/rows` |
| `tables rows update TABLE ID`, `tables rows delete TABLE ID...` | change columns of a row; delete rows | `PATCH`/`DELETE /tables/{t}/rows/{id}` |
| `tables import TABLE FILE.csv` | add CSV rows (header names the columns; missing ones added as text); `--create`; `-` stdin | `POST /tables/{t}/import` |
| `tables export TABLE` | every row as CSV; `-o FILE` | `GET /tables/{t}/export.csv` |
| `apps`, `apps show SLUG`, `apps access SLUG internal\|restricted\|public`, `apps delete SLUG` | low-code apps: list; the `app:` file; who can open it; delete | `GET /apps`, `GET`/`PUT`/`DELETE /apps/{id}` |
| `apps links APP`, `apps links create APP --for NAME`, `apps links delete APP ID` | personal links to a restricted app: list; make one (printed once); take one back | `GET`/`POST /apps/{id}/links`, `DELETE /apps/{id}/links/{link}` |
| `media`, `media upload FILE`, `media delete ID` | the pictures the workspace's apps use | `GET`/`POST /media`, `DELETE /media/{id}` |

### Integrations

| Command | Does | REST |
|---|---|---|
| `connections`, `connections types [TYPE]` | list; connection types and their fields (`*` secret, `!` required) | `GET /credentials`, `GET /credential-types` |
| `connections show NAME` | type and non-secret fields; secrets show only as set | `GET /credentials/{id}` |
| `connections create TYPE`, `connections edit NAME` | `--name`, `--set F=V`, `--from-file FILE` (`-` stdin), `--stdin-field F`, `--ask F`; required fields left out are asked on a terminal (secrets without echo) | `POST`/`PATCH /credentials` |
| `connections delete NAME` | delete | `DELETE /credentials/{id}` |
| `connections connect NAME`, `connections disconnect NAME` | for connections that sign in to an account: prints the callback address and the address to open in a browser, then waits (`--wait 10m`, `0` only prints); `disconnect` forgets the account | `POST /credentials/{id}/oauth/start`, `DELETE /credentials/{id}/oauth` |
| `providers`, `providers kinds` | AI providers; the kinds and what each needs | `GET /providers`, `GET /provider-kinds` |
| `providers create KIND`, `providers edit NAME` | `--name`, `--base-url`, `--model`, `--api-key-file FILE` (`-` stdin) or `--ask-key`; a required key is asked for | `POST`/`PATCH /providers` |
| `providers models NAME`, `providers delete NAME` | the models it offers; remove | `GET /providers/{id}/models`, `DELETE` |
| `modules` | node modules: the included ones and those installed | `GET /modules` |

### Account and workspace

| Command | Does | REST |
|---|---|---|
| `auth login [SERVER]`, `auth logout` | connect (below), forget the saved login | `POST /cli-auth` |
| `auth whoami` (also `status`) | server, account and workspace of this login | `GET /auth/me` |
| `workspace`, `workspace create NAME` | yours (`*` in use); create one | `GET`/`POST /workspaces` |
| `workspace quota [--cpus N] [--memory MB] [--replicas N] [--clear]` | the workspace's quota and what is in use; instance administrators set it, in any workspace, with a key that is not read-only (0 removes a cap) | `GET`/`PUT /workspaces/{ws}/quota` |
| `workspace members`, `workspace members add EMAIL --role R`, `workspace members set-role MEMBER ROLE`, `workspace members delete MEMBER` | members and roles (admin, editor, viewer) | `/members` |
| `workspace keys` | your API keys (start, scopes, last use) | `GET /api-keys` |
| `workspace projects`, `workspace projects show NAME` | list; a project's folders and workflows | `GET /projects`, `GET /projects/{id}` |
| `workspace projects create NAME`, `workspace projects edit\|rename`, `workspace projects delete NAME` | `--description`; a workspace keeps at least one project | `POST`/`PATCH`/`DELETE /projects` |
| `workspace folders` (`--project`) | folders by path, with workflow counts | `GET /projects/{id}` |
| `workspace folders create NAME`, `workspace folders rename FOLDER NEW`, `workspace folders move FOLDER`, `workspace folders delete FOLDER` | `--parent`, `--root`; only empty folders are deleted | `POST`/`PATCH`/`DELETE /projects/{id}/folders` |
| `workspace audit` | activity log; `--project`, `--workflow`, `--action PREFIX`, `--actor`, `--limit`, `-o csv` | `GET /audit` |
| `admin users` | the server's accounts, with who is an administrator, who is disabled and the last sign-in (instance administrators) | `GET /users` |
| `admin users show EMAIL`, `admin users edit EMAIL [--name N] [--email E]` | an account and its workspaces; change its name or e-mail | `GET`/`PATCH /users/{id}` |
| `admin users disable\|enable EMAIL`, `admin users signout EMAIL` | switch an account off (no sign-in; its sessions and API keys stop; nothing is deleted) and back on; end every session and revoke its API keys | `PATCH /users/{id}`, `POST /users/{id}/signout` |
| `admin invites`, `admin invites delete ID` | invites to create an account: list, cancel | `GET`/`DELETE /invites` |
| `admin update`, `admin update --install` | the release the server runs and the latest one; `--install` has the server back up, install the latest release and restart, and waits for it to answer (`--timeout`); an administrator's key that is not read-only. `capi server update` is for the binary on this machine | `GET`/`POST /update` |
| `admin backups`, `admin backups create\|download NAME\|delete NAME`, `admin backups settings [--schedule CRON\|--off] [--keep N] [--keep-days D]` | the server's backups (administrators), when they are made and how long they are kept; `create` waits until it is done (`--no-wait`). Restoring runs on the server with capivaraflow stopped: `capi server restore FILE` | `/backups` |
| `admin https`, `admin https set --provider duckdns\|desec --domain NAME [--ip A] [--token-file F]`, `admin https renew`, `admin https off` | HTTPS on a private network (administrators): a name at a DNS service pointed at the server, with a certificate proved through DNS. The token is asked without echo or read from a file, never passed as an argument | `/https` |
| `admin manifests` | the server's manifests folder and what each file did (administrators); files there are applied like `apply --publish` when they change | `GET /manifests` |

### Files

| Command | Does |
|---|---|
| `apply -f FILE` | create or update workflows, apps (`app:`), tables (`table:`), applications (`application:`), routes (`route:`), jobs (`job:`) and images (`image:`) from YAML; `--dry-run`, `--publish`; several `-f`, or `-f -` |
| `export WORKFLOW`, `export --app SLUG`, `export --kind application\|route\|job NAME` | the workflow, app or infrastructure resource as a YAML file (`-o file`) |
| `explain workflow\|app\|table\|application\|image\|types\|TYPE` | the file format, the step types, one type's settings with an example |
| `api [FILTER]` | the REST API reference: every route, who may call it and what it does (`--json`) |

Secrets: the client never prints a secret value back (connections, provider keys). Give
them in a file, on standard input or at the prompt; `--set` with a secret field works
but warns that flags can stay in the shell history and the process list.

### What only a person signed in to the panel can do

Some actions are refused to every API key on purpose (`signedIn` in
`internal/api/api.go`), so a leaked key cannot widen its own access. The client, which only
uses API keys, therefore has no command for them:

| Action | Where instead |
|---|---|
| create or revoke an API key (`POST /api-keys`, `DELETE /api-keys/{id}`) | panel: Settings > API keys |
| install or remove a node module (`POST /modules`, `DELETE /modules/{m}`) | panel: Settings > Modules |
| create an account (`POST /users`) or an invite (`POST /invites`) | panel, or `capi server users create` / `capi server users invite` on the server |
| change your own name or password, or see the tour again (`PATCH /auth/me`, `welcomed`) | panel, or `capi server users` on the server |
| install an update (`POST /update`) | panel, `capi admin update --install` from anywhere, or `capi server update` on the server |

Invites follow the same rule: making one needs a person (Settings in the panel, or
`capi server users invite --for NAME --days 7` on the server, which prints the link's path);
`capi admin invites` lists them and `capi admin invites delete ID` cancels one.

`capi infra routes -A` lists the routes of every workspace, capivaraflow's own (the
system workspace, which holds the panel's route) included; instance administrators only.

## Parity: panel action, REST endpoint, command

Every action of the panel, by the endpoint it calls (`internal/ui/web/src`), and the
command that does the same. Infrastructure is in the `capi infra` table below.

| Panel action | REST | Command |
|---|---|---|
| sign in, sign out, first setup | `POST /auth/login`, `/auth/logout`, `/setup` | `ctl login`/`logout` (API key); `capi server users` |
| profile, password | `GET`/`PATCH /auth/me` | `ctl whoami`; change: panel only (see above) |
| API keys | `GET`/`POST /api-keys`, `DELETE /api-keys/{id}` | `ctl keys`; create/revoke: panel only |
| users | `GET`/`POST /users`, `GET`/`PATCH /users/{id}`, `POST /users/{id}/password`, `/signout` | `ctl users` (list, show, edit, disable, enable, signout); create, new password and the administrator role: panel, or `capi server users` on the server |
| updates | `GET`/`POST /update` | `capi admin update [--install]` (the server signed in to), `capi server update` (this binary) |
| modules | `GET`/`POST /modules`, `DELETE /modules/{m}` | `ctl modules`; install/remove: panel only |
| workspaces | `GET`/`POST /workspaces` | `ctl workspaces [create]` |
| members | `GET`/`POST /members`, `PATCH`/`DELETE /members/{u}` | `ctl members [add\|set-role\|rm]` |
| AI providers | `GET`/`POST /providers`, `PATCH`/`DELETE /providers/{id}`, `GET /provider-kinds`, `/providers/{id}/models` | `ctl providers [kinds\|create\|edit\|models\|rm]` |
| connections | `GET`/`POST /credentials`, `GET`/`PATCH`/`DELETE /credentials/{id}`, `GET /credential-types` | `ctl connections [types\|get\|create\|edit\|rm]` |
| projects | `GET`/`POST /projects`, `GET`/`PATCH`/`DELETE /projects/{id}` | `ctl projects [get\|create\|edit\|rename\|rm]` |
| folders | `POST /projects/{id}/folders`, `PATCH`/`DELETE /folders/{f}` | `ctl folders [create\|rename\|move\|rm]` |
| workflows: list, create, duplicate | `GET`/`POST /workflows` | `ctl workflows [create]`; duplicate: `ctl export` + edit + `ctl apply` |
| workflow: rename, move | `PATCH /workflows/{id}` | `ctl workflows edit\|rename\|move` |
| workflow settings: description, error workflow | `PATCH /workflows/{id}` (`errorWorkflowId`) | `ctl workflows edit --error-workflow`, `ctl apply` (`settings:`) |
| approval page, resume address (public) | `GET`/`POST /approvals/{execution}/{token}`, `/webhook-resume/{execution}/{token}` | `ctl waits [approve\|reject\|resume]` |
| workflow: delete | `DELETE /workflows/{id}` | `ctl workflows rm`, `ctl delete workflow` |
| editor: save the canvas, patch | `PUT /graph`, `POST /patch` | `ctl apply -f` (the YAML file) |
| editor: publish, activate | `POST /publish`, `/activate` | `ctl workflows publish\|activate\|deactivate` |
| editor: versions, restore | `GET /versions`, `POST /versions/{v}/restore` | `ctl workflows versions\|restore` |
| editor: run | `POST /workflows/{id}/run` | `ctl run` |
| editor: executions, stop | `GET /executions[/{id}]`, `POST /executions/{id}/stop` | `ctl executions [stop]`, `ctl show execution`, `ctl logs` |
| editor: assistant | `GET /conversation`, `POST /conversation/messages\|stop\|clear` | `ctl assistant [ask\|stop\|clear]` |
| editor: approve, answer the assistant | `POST /interactions/{id}` | `ctl interactions [approve\|reject\|answer]` |
| data tables | `GET`/`POST /tables`, `GET`/`PATCH`/`DELETE /tables/{t}` | `ctl tables [get\|alter\|rm]`, `ctl apply` (`table:`) |
| table rows | `GET`/`POST /tables/{t}/rows`, `PATCH`/`DELETE /rows/{id}` | `ctl tables rows [ls\|insert\|update\|rm]` |
| CSV import, export | `POST /tables/{t}/import`, `GET /export.csv` | `ctl tables import\|export` |
| apps: list, open the editor, save | `GET`/`POST /apps`, `GET`/`PUT /apps/{id}` | `ctl apps [get]`, `ctl apply` (`app:`) |
| apps: delete | `DELETE /apps/{id}` | `ctl apps rm` |
| apps: personal links (restricted access) | `GET`/`POST /apps/{id}/links`, `DELETE /apps/{id}/links/{link}` | `ctl apps links [create\|rm]` |
| apps: pictures (media library) | `GET`/`POST /media`, `DELETE /media/{id}` | `ctl media [upload\|rm]` |
| apps: change rows in an editable table | `POST /apps/{id}/blocks/{b}/rows`, `PATCH`/`DELETE …/rows/{row}` | `ctl tables rows insert\|update\|rm` (the table itself) |
| activity log, CSV | `GET /audit[?format=csv]` | `ctl audit [-o csv]` |
| live editor events | `GET /workflows/{id}/events` (SSE) | `ctl logs -f`, `ctl assistant ask` (polling) |

## App and table files

A file that starts with `app:` describes an app; applying it replaces the app with
the same slug. One that starts with `table:` creates the table or adds the columns it
lacks, never removing anything. `capi explain app` and `explain table` print
the formats and every block (`internal/manifest/resources.go`).

## Infrastructure files

Files that start with `application:`, `route:`, `job:` or `image:` describe infrastructure
(`internal/manifest/infra.go`). The server applies them (`POST /infra/apply`, through
`internal/infra`, the same path the page and the MCP `apply_infra` tool take): the
resource with that name is created or updated in place, and applying the same file again
changes nothing. `capi explain application` prints the four formats. A route with a
host takes `tls: auto | manual | off` (default `auto`, left out of exports); `ctl list
routes` shows each route's certificate state (the `tlsStatus` of `GET /routes`: `issued`
with its expiry, `pending`, `error` with the CA's message, `manual`, `off`, or `disabled`
when `acme.enabled` is off). An `image:`
file is built in the background when its definition changed; `capi infra images
builds NAME` shows the status and the build log.

### Health checks, stopping and logs

Applications take health checks like Kubernetes probes, and applications and jobs take
stop and log settings (all optional; empty means the defaults):

```yaml
application: api
image: ghcr.io/me/api:2
ports:
  - target: 8080
    port: 9090
health:
  startup:                    # the other checks wait until it passes once;
    type: exec                # after failure_threshold failures the copy restarts
    command: [cat, /tmp/started]
    period_seconds: 2
    failure_threshold: 30
  readiness:                  # failing copies get no traffic
    type: http                # http (path, port) | tcp (port) | exec (command)
    path: /ready              # 2xx/3xx passes; port defaults to the first one
  liveness:                   # a failing copy is restarted
    type: tcp
    port: 8080
    initial_delay_seconds: 10 # defaults: 0, period 5, timeout 3, failures 3
stop_signal: SIGQUIT          # default: the image's STOPSIGNAL, else SIGTERM
stop_timeout_seconds: 30      # grace period before the kill (default 10)
log_max_size_mb: 20           # log rotation (default 10 MB x 3 files)
log_max_files: 5
progress_deadline_seconds: 600 # an update fails when no new copy gets ready for this long
auto_rollback: false          # default true: a failed update goes back to the last
                              # revision that completed
```

`health: {path: /health, port: 80}` is the short form of an HTTP readiness check (the
only check before) and exports that way; without a readiness check the first port must
accept connections. Jobs take the same four `stop_*`/`log_*` keys: the stop signal and
grace period apply when a run hits `timeout_seconds` or is stopped.

### Job retries, overlapping runs and history

```yaml
job: nightly-report
image: ghcr.io/me/report:1
schedule: "0 3 * * *"
timeout_seconds: 900
retries: 3            # a failed run is tried again up to 3 times (default 0, at most 20)
concurrency: queue    # a scheduled run while one runs: skip (default) | queue | replace
history_limit: 100    # runs kept (default 50, at most 1000)
```

- `retries`: a run that fails (non-zero exit, time limit, image or start error) is
  tried again after 10s, 20s, 40s… (doubling, at most 5 minutes). A run stopped by hand
  is not. Each attempt is its own run, listed as `attempt 2/4` by `infra jobs runs`
  and in the runs sheet; `infra jobs run NAME --wait` and the *Run job* step wait for
  the last attempt. Stopping a run that waits for its next attempt cancels the retry.
- `concurrency` applies to scheduled runs only: `skip` drops the new run, `queue`
  starts it when the current one ends (at most one waits; more are dropped), `replace`
  stops the runs in progress (grace period, no retry) and starts the new one. Runs by
  hand or from a workflow always start, even beside a run in progress.
- Defaults (`concurrency: skip`, `history_limit: 50`, `retries: 0`) are left out of
  exports.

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
- Only owners and admins (who manage connections) can add a reference; editors can
  change an application that keeps its references. The assistant may propose a new
  reference: the change is always shown to a person (auto mode included) and only an
  owner's or admin's approval applies it. A connection in use
  cannot be deleted or renamed.
- At most 64 files and 1 MB of text together; use a volume for more.

### Private images

An image from a private registry needs only a *Container registry* connection
(`dockerRegistry`: server, username, password or token) in the workspace. Applications,
jobs and image builds then pull from that registry with its login by themselves; the
file does not change. The connection's server is matched to the image's registry host:
an empty server, `docker.io`, `index.docker.io` and `registry-1.docker.io` all mean
Docker Hub, a port is part of the host (`localhost:5000`), and a scheme or path
(`https://ghcr.io/`) is ignored.

```yaml
application: api
image: ghcr.io/me/api:1
registry: ghcr-deploy     # optional: which registry connection to pull with
```

- `registry` is needed only when two connections are for the same registry (without
  it the first by name is used). It must be a registry connection for the image's
  registry, since a login is never sent to another one, and a connection in use cannot
  be deleted or renamed. Jobs take the same key.
- Changing `registry` does not replace an application's copies (it changes only how
  the image is pulled).
- A pull the registry refuses (401/403) fails with an event that names the host to add
  a connection for, or the connection whose login to check.

## Infrastructure from the terminal: `capi infra`

`capi infra` does from the terminal everything the Infrastructure page does:
applications, routes, jobs, image definitions, containers, images, volumes and
networks, with the login of `capi` and only through the REST API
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
| `infra apps history NAME` | the application's revisions (`GET /services/{id}/revisions`): number (`*` current), when, who, source (form, cli, yaml, workflow, assistant, restart, rollback, auto-rollback), rollout state, image, what changed; `-o json\|yaml` with each full definition |
| `infra apps rollback NAME [--to N]` | bring back an earlier revision (default the one before) as a new revision (`POST /services/{id}/rollback {"revision": N}`); copies and stopped state stay; `--wait` |
| `infra apps top` | CPU (percent of one core) and memory each running application uses, its copies summed (`GET /infra/usage`); needs cgroups delegated to capivaraflow or the Docker engine; `-o json\|yaml` |
| `infra apps logs NAME` | every copy's output merged by time, prefixed with the container (`--tail`) |
| `infra apps describe NAME` | like `kubectl describe`: the definition (image, copies, ports, volumes, checks, limits), the live state (each copy, ports, last error) and the last 30 events, oldest first (`GET /services/{id}`, `GET /services/{id}/events`) |
| `infra apps apply -f FILE`, `infra apps rm NAME` | apply an `application:` file; remove the application and its containers |
| `infra routes`, `infra routes get\|rm NAME`, `infra routes apply -f FILE` | routes with address and target; YAML or `-o json` (`GET /routes/{id}`); remove; apply a `route:` file |
| `infra routes check NAME [PATH]` | a test GET through the route as a visitor would (`GET /routes/{id}/check`); fails on 400 or more |
| `infra jobs`, `infra jobs get\|rm NAME`, `infra jobs apply -f FILE` | jobs with schedule, next and last run; YAML or `-o json` (`GET /jobs/{id}`); remove (with its runs); apply a `job:` file |
| `infra jobs run NAME` | start a run; `--wait` follows its retries, prints the last attempt's output and fails when it fails (`--timeout`) |
| `infra jobs runs NAME` | the runs kept (`history_limit`, default 50): status (`retrying` while a retry waits), attempt, exit code, trigger, duration, error |
| `infra jobs logs NAME [RUN]` | a run's output (default the latest); a run in progress shows its container's output so far |
| `infra jobs stop NAME [RUN]` | stop the runs in progress (or one), and cancel retries waiting to start |
| `infra jobs pause\|resume NAME` | keep the schedule from starting runs, or let it again |
| `infra jobs describe NAME` | the definition, the last 5 runs and the last 30 events (`GET /jobs/{id}/events`) |
| `infra events` | the workspace's events (`GET /infra/events`): last seen, type, reason, object, count, message, oldest first; `--warnings`, `--kind application\|job\|route\|image`, `--limit`, `-o json\|yaml`; `-w`/`--watch` keeps printing new and updated events (polls with `?since=`) |
| `infra containers` (`ps`) | running containers and what they belong to; `-a` also stopped ones, `-o json\|yaml` |
| `infra containers logs\|stop\|start\|rm CONTAINER` | output (`--tail`; the built-in engine keeps the last 3 files of 10 MiB, older lines are dropped), stop (the image's `STOPSIGNAL`, else SIGTERM, then a kill after 10 seconds), start, remove |
| `infra containers top` | CPU and memory of each running container, with its limits |
| `infra containers exec CONTAINER -- CMD...` | run a command inside a running container and exit with its code; `-e K=V`, `-w DIR`, `-u USER`; piped input is passed on; `-it` joins a terminal to this one (a shell, an editor) |
| `infra apps shell NAME [-- CMD...]` | a terminal in a running copy of the application (bash where the image has it, else sh): keys as typed, the window's size, the exit code; `-u USER`, `--copy CONTAINER`; audited, closed after 30 minutes idle (`GET /containers/{id}/shell`, a WebSocket) |
| `infra images` | the images this workspace may use (administrators: all) |
| `infra images pull IMAGE` | download an image |
| `infra images build -t NAME [FOLDER]` | build `local/NAME` from a folder of this machine: `FOLDER/Dockerfile`, `-f FILE` or `--recipe FILE`; `--build-arg K=V`, `--no-cache`; `.dockerignore` honoured; the output streams as it builds. The context may weigh up to `containers.build_context_max_mb` (1024 MB), sent and unpacked |
| `infra images builds [NAME]` | the workspace's image definitions, or one with its last build log |
| `infra images rebuild NAME` | build a definition again in the background (`--no-cache`) |
| `infra images stop-build NAME`, `infra images rm-build NAME` | stop a build in progress; delete a definition (the image stays until `images rm`) |
| `infra images rm IMAGE` | remove an image (instance administrators) |
| `infra images prune` | remove every image no container uses and no application, job or image definition names (instance administrators; `POST /images/prune`). The server also does it on its own, least recently used first, when the disk is above `containers.image_gc_high` |
| `infra volumes`, `infra volumes rm VOLUME` | volumes with size and users; delete one nothing uses |
| `infra volumes files VOLUME [DIR]` | the files and folders in a folder of a volume, with size and modification time (`GET /volumes/{vol}/files?path=`; `-o json`) |
| `infra volumes cp SRC DST` | copy a file or folder into a volume or out of it; one side is `VOLUME:PATH` (`VOLUME:` is its root). Like `cp -r`: into an existing folder (or a DST ending in `/`) it keeps its name. Uploads make the volume and missing folders and replace files (`PUT /volumes/{vol}/files/content?path=`, up to `containers.volume_upload_max_mb`, 512 MB); a file downloaded to `-` goes to standard output. Built-in engine only |
| `infra volumes rm VOLUME:PATH [-r]` | delete a file of a volume, or a folder and what it holds with `-r` (`DELETE /volumes/{vol}/files?path=`) |
| `infra networks` | the workspace's networks, with each container's address |

## Workflow files

`internal/manifest` converts between a workflow and a short YAML file. The format is
explained in full by `capi explain workflow` (the text is `manifest.Reference`).

```yaml
workflow: Daily dollar rate
project: General
settings:
  error_workflow: Alert on failures   # optional; by name or id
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
- `settings:` holds the workflow's options. `error_workflow` names the workflow (in any
  project of the workspace; a name must be unique, else use the id) that runs when a
  published run fails, starting at its `trigger.error` step. Leaving it out clears it.
- A loop's body hangs from its `batch` output:
  `next: { batch: Enrich, done: Report }`; the body's last step ends with `next: end`
  (never back to the loop: graphs have no cycles).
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
