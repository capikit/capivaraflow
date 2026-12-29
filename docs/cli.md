# Command line

The `capivaraflow` binary, on the PATH as `capi`, is both the server and the client that
controls servers. **Every command says what it acts on**:

- most commands act on **one workspace of one server**, the ones in use (below), through
  the server's REST API, from any machine;
- `capi local ...` acts on **this machine**, and never through a context.

`capi --help` shows the commands under these headings:

| Heading | Commands | Acts on |
|---|---|---|
| Servers | `login`, `logout`, `use`, `status` | your servers and workspaces; a server's REST API |
| Work (the sections of the panel) | `workflow` (with `execution` and `assistant`), `table`, `app` (with `links` and `media`), `infra` (one group per kind, plus `status`, `events`, `top`, `orphans`, `containers`), `room` | the current context's server, with its API key |
| Your keys, the workspace and the server | `key`: your API keys; `workspace`: what belongs to one workspace (`connection`, `provider`, `member`, `project`, `folder`, `quota`, `audit`), `admin`: the whole server (`update`, `user`, `invite`, `backup`, `https`, `module`, `manifest`) | the current context's server |
| Files and reference | `apply`, `diff`, `export`, `explain`, `api`; `module` (`new`, `check`): write a module | the current context's server; `module` only files of this machine |
| This machine | `local`: `update`, the service (`install`, `uninstall`, `start`, `stop`, `restart`, `enable`, `disable`, `status`, `logs`), `run` (in the foreground), `allow-containers`, `config`, `migrate`, `user`, `keygen`, `rotate-master-key`, `recover`, `restore` | this machine: its config file and database |

`capi version` prints this capi's version and the server's.

Every group uses the same verbs: the group alone lists (also `list`, `ls`), and its
subcommands are `show` (also `get`), `create`, `edit` (a new name too: `--name`), `delete` (also `rm`) and
the group's own actions. The short forms work everywhere the verb exists. `-o table|json|yaml` chooses the output, `-f FILE` reads a file
(`-` for standard input) and `--yes` skips the question before a deletion or an update.

Only `capi local ...` reads the server's config file and takes its flags
(`--config`, `--db-driver`, `--db-dsn`, and `--port`, `--address`... on `local run`);
every other command is a thin client of `/api/v1`, with the same permissions as the panel
(the API key acts as the user who created it).


## Servers and workspaces: where a command acts

Like `kubectl` with clusters, `capi` keeps one **context** per server you sign in to: a name,
the server's address, an API key and the workspace in use there. One of them is the **current
context**, and every command acts on it. A login is good for **every workspace** of your
account in that server, so going from one to another never signs in again.

```bash
capi login https://capi.example.com --name prod   # opens the browser; prod becomes current
capi login https://staging.example.com            # named "staging.example.com" (host[:port])
capi status                                       # your servers and workspaces, * on the ones in use
capi use Marketing                                # another workspace of the current server
capi use staging.example.com                      # another server, in the workspace last used there
capi use prod/Marketing                           # both at once
capi workflow --workspace System                  # one command elsewhere, without switching
capi workflow --context staging.example.com       # the same with a server
capi logout staging.example.com                   # forget one (without a name: the current one)
```

`capi use NAME` takes the name of a workspace (or its id) or of a server; when both have the
same name the server is meant, and `capi workspace use NAME` always means a workspace. A name
that is not here but is a workspace of another server you are signed in to is answered with the
command that goes there. The shell completes these names (`capi completion --help`).

`capi status` (also `capi use` alone) lists the servers, with `*` on the current one, its name,
address, account, the version it runs and "available" when it reports a newer release (only
administrators are told), and then the workspaces of each. A server that does not answer shows
"unreachable"; the others are still listed. The last line is this capi's own version:

```
   SERVER   ADDRESS                      ACCOUNT            VERSION  UPDATE
*  prod     https://capi.example.com     ana@example.com    v0.1.28  v0.1.29 available
   local    http://127.0.0.1:7731        admin@example.com  v0.1.28
   staging  https://staging.example.com  -                  unreachable

   WORKSPACE  SERVER  ROLE
   Main       prod    owner
*  Marketing  prod    editor
   Main       local   owner

Switch, without a new login: capi use WORKSPACE, or capi use SERVER/WORKSPACE

capi v0.1.28 (this machine)
```

**The target is always visible.** Every command that changes something on a server first
prints one line on standard error, `→ SERVER (address), workspace NAME`, before any question (a
change to the whole server, as in `capi admin`, names only the server):

```
$ capi workflow delete "Daily report"
→ prod (https://capi.example.com), workspace Marketing
This deletes workflow "Daily report" for good. Type its name to go on:
```

**An empty list says where it looked**, on standard error, and which other workspaces have
something, because being in another one is the usual reason:

```
$ capi container list
NAME  STATE  SUMMARY  PROJECT  AGE
Nothing here: this is the workspace Main.
There is something in: Marketing (4). Switch with: capi use Marketing
```

Reading prints nothing extra, and with `-o json` or `-o yaml` nothing but the data is printed.

**Version warning.** A server tells signed-in callers its version (the
`X-Capivaraflow-Version` header on authenticated `/api/v1` answers; anonymous callers never
get it). When this capi is older than the server, a command prints, once:
`Warning: your capi is vX and the server is vY. Run: capi local update` (never with
`-o json`/`yaml`). `capi version` prints this capi's version on the first line and, when there
is a context, its server's version on the second.

### Logging in

`capi login URL` signs in through the browser, like `gh auth login`: it prints a code and
opens the panel's "Sign in a terminal" page; check the code and press Authorize. The
terminal then gets its own API key ("Terminal: <machine>", revocable in Settings > API
keys) for the workspace chosen there. With no browser on that machine, open the printed
address on any device. The request lasts 10 minutes, and only the terminal that started it
can collect the key (it holds a secret the page never sees). The new context is named
`--name`, or after the server's host[:port] (logging in again to a saved server keeps its
name and replaces its key), and becomes the current one. The workspace chosen on the page (or
with `--workspace`) is only where it starts: `capi use` goes to the others.

For scripts, pipe a key made in Settings > My account > API keys:

```bash
echo "$KEY" | capi login https://capivaraflow.example.com --name ci --workspace Marketing
```

The contexts are saved in `~/.config/capivaraflow/ctl.yaml` (`0600`; `$CAPIVARAFLOW_CTL_CONFIG`
names another file, for scripts; it is never required):

```yaml
current: prod
contexts:
  - name: prod
    server: https://capi.example.com
    token: lf_...
    workspace: 0b6c...
    workspace_name: Marketing
```

A file in the older single-server form (`server`, `token`, `workspace` at the top) is read as
one context named after its host, and written in the new form at the next change (`login`,
`logout`, `use`), keeping its key. In CI, `CAPIVARAFLOW_SERVER`, `CAPIVARAFLOW_TOKEN` and
`CAPIVARAFLOW_WORKSPACE` (a name or an id) win over the file, and `--context` and
`--workspace` over them all; `capi status` then marks the server they name as the one in
use. The workspace may be left out when the key reaches only one: with several, the
command says which there are and changes nothing. `--insecure` skips
certificate checks for self-signed test servers, and `login` warns about plain `http://` to
a remote host. The client never follows a redirect to another host with the token.

### On the server itself: the context `local`

On the machine where a server runs, nothing is needed: the
server writes `data_dir/ctl.yaml` (`0600`, setting `ctl_file`), with its address and an API
key of its first administrator, and `capi` offers it as the context **`local`**, without any
login. It is used when there is no current context (root on the server, with no
`~/.config` file), and `capi use local` or `--context local` pick it like any other
(`capi use local/Marketing` for one of its workspaces; the choice is kept in your own file). It is
looked for in `$CAPIVARAFLOW_DATA_DIR`, `~/.capivaraflow/data`, `./data` (older releases) and
`/opt/capivaraflow/data` (there, run as
root or as the service's user: `sudo capi ...`). The key is listed in Settings > My account > API keys
as "This server's ctl.yaml"; a revoked one is replaced at the next start, unless
`ctl_file: false`.

## Updates: `capi admin update` (a server) and `capi local update` (this machine)

The client and the server are the same release, so they stay compatible; the CLI only
warns when it is older than the server.

**`capi admin update`, `capi admin update VERSION`, `capi admin update list [--all]`** act on the **server of the current
context** (or `--context NAME`), through the API. `admin update list` shows the releases the server
can install, newest first, marking the one it runs and the newer ones. `update` names the
target and asks first:

`capi admin update --auto` makes the server install new releases on its own, with the same backup and rollback, on a schedule of the server's clock:

| Form | Means |
|---|---|
| `capi admin update --auto 04:00` | every day at 04:00 |
| `capi admin update --auto 04:00 --days mon-fri` | weekdays at 04:00 (`--days` also takes `mon,wed,fri`, `sat`, `weekends`, and ranges such as `fri-mon`) |
| `capi admin update --auto "0 4 * * 1"` | a cron line of 5 fields: minute hour day month weekday (here every Monday at 04:00) |
| `capi admin update --auto show` | the schedule in plain words and the next run, for example `every Monday at 04:00 (next: Mon 21 Dec 04:00, server time)` |
| `capi admin update --auto off` | back to only telling you (the schedule is kept for next time) |

The panel has the same choice in Settings > Server > Updates.

```
$ capi admin update
→ prod (https://capi.example.com)
Server: v0.1.28 → v0.1.29. Back up, install and restart? [y/N] y
Backing up and asking for v0.1.29...
backup: capivaraflow-2026-12-17T10-00-00-update.tar.gz
Installing and restarting; waiting for v0.1.29 to answer...
The server runs v0.1.29.
This machine's capi is v0.1.28, older than the server now: capi local update
```

`--yes` skips the question; without a terminal and without `--yes` it refuses. The server
backs up, installs the release (SHA-256 checked) and restarts, and the command waits until
the new version answers (`--timeout`, 5 minutes by default, plus however long the server
lets running work finish); if it does not come up, the
server puts the previous binary back and the command says so. Only newer published releases
are accepted. It needs a server administrator's API key that is not read-only, and a
server installed as a service. Afterwards, when this machine's capi is older and this
machine is not a server, it suggests `capi local update`.

Before it restarts, the server lets running executions and assistant answers finish (up
to `exec.drain_timeout`, 10 minutes; one waiting for a person's answer is not waited
for, and goes on when the server is back). The command prints what it waits for (`Note: the server is restarting; it lets 1
assistant answer finish first (until 22:25 at the latest)`) and waits as long. **`capi admin
update --now`** restarts at once and cuts them; on a server that is already restarting
(an update asked for in the panel) it only stops that wait (`POST /restart/now`). On the
server's machine the same is `sudo capi local restart --now`.

**`capi local update`, `capi local update VERSION`, `capi local update list`** act on **this
machine**, whatever the current context is (a `--context` is refused):

- on a computer that only has the command, it downloads the release from GitHub releases,
  checks its SHA-256 and that it runs, and replaces the running executable (symlinks
  resolved), keeping the old one as `.previous`. When the file is not writable by you, it
  says so (`sudo capi local update`, or reinstall with `deploy/install.sh`); it never asks for
  more rights by itself;
- on a machine that runs a server, it updates that server through its API, as `capi admin
  update` does: the question (`--yes`), the backup, the restart (`--now`, `--timeout`) and
  the way back. It reads the server's key, so there it is `sudo capi local update`. With the
  server down it points to `capi local recover`.

The machine counts as a server when the running
binary is the service's (`/opt/capivaraflow/bin/capi`), a `capivaraflow.service`
unit is installed (`/etc/systemd/system`, `/lib/systemd/system`, `/usr/lib/systemd/system`),
or a server's database (`capivaraflow.db`) is in `/opt/capivaraflow/data`, in
`$CAPIVARAFLOW_DATA_DIR` or in the `data` folder beside the binary's `bin` folder.

## This machine: `capi local`

`capi local ...` acts on this machine's own server, never through a context:

| Command | Does |
|---|---|
| `capi local update [VERSION]`, `capi local update list [--all]` | this machine's capi, or its server when it runs one (above) |
| `sudo capi local install` | turns this machine into a server: a systemd service under `/opt/capivaraflow` (what `deploy/install.sh --server` runs); run it again after replacing the binary. `--address` and `--port` (first install), `--public-ports`, `--docker`, `--no-start` |
| `sudo capi local uninstall` | removes the service and the binary and keeps the data; `--purge` deletes everything (`--yes`) |
| `sudo ~/.capivaraflow/bin/capi local allow-containers` | for a capi installed for one person, to try `capi local run`: puts it on the list of the programs that Ubuntu 23.10 and later let run containers (an AppArmor profile for this program alone); `--remove` takes it off. A server does not need it |
| `sudo capi local start\|stop\|restart`, `capi local enable\|disable` | the service. `restart` (and `start`) applies what changed in `config.yaml` and `capivaraflow.env`, addresses and ports included, and refuses a file the server would not start with; `restart --now` does not wait for running work, also when a restart is already waiting |
| `capi local status`, `capi local logs` | the service and whether the API answers; its log (`-f`, `-n N`) |
| `capi local run` | the server in the foreground, without a service (`--port`, `--address`, `--data-dir`, `--master-key-file`, `--http-addr`, `--https-addr`, `--workers`, `--container-engine`; `--paused` to look at a copy of a server, with nothing starting by itself) |
| `capi local config init\|validate\|show\|example` | the config file: write one, check it, what is in effect, the defaults (see [development.md](development.md#configuration)) |
| `capi local migrate`, `capi local migrate status` | apply the pending database migrations; list them |
| `capi local user create\|invite\|password\|list\|disable\|enable\|admin` | accounts, straight in the database (the way back in when nobody can sign in); `create --language pt-BR` names the workspace it starts with in that language |
| `capi local keygen`, `capi local rotate-master-key` | print a new master key; wrap every workspace's data key again under a new one, in the database of the server's settings (with the server stopped) |
| `capi local restore FILE` | put a backup back, with the server stopped: database, tables, volumes, certificates, modules and the images built on that server. Containers that use a volume of the backup are stopped, and start again with the server |
| `capi local recover` | the recovery path: prints the installed and the latest release; `sudo capi local recover --install v0.1.29` installs one over this machine's binary while the server is down |

## Commands

Workflows are found by name (any project, case-insensitive) or id; when two share a
name, the command lists their ids. Every command has `--help` with examples. The tables
leave out the leading `capi`.

### Servers and updates

| Command | Does | REST |
|---|---|---|
| `login URL` | sign in through the browser and save a context (`--name`, `--workspace`, `--with-token`, `--insecure`); it becomes the current one, for all your workspaces | `POST /cli-auth`, `GET /auth/me` |
| `logout [NAME]` | forget a context (default: the current one); the key itself is revoked in the panel | none |
| `use NAME` | switch the workspace, the server (`local`: this machine's) or both (`SERVER/WORKSPACE`), without a new login; alone, the same as `status` | `GET /workspaces` |
| `status` | your servers (current, name, address, account, version, whether it is paused, update available; unreachable ones too) and the workspaces of each; then this capi's version; `-o json\|yaml` | `GET /auth/me`, `GET /update` (administrators) |
| `admin update [VERSION]` | update the current context's server to the latest or a newer release, after a question naming the target (`--yes`, `--timeout`, `--now`); `--auto` (with `--days`) sets or shows the schedule of automatic updates | `GET /update`, `GET /update/releases`, `POST /update` |
| `admin update list` | the releases that server can install, newest first (installed and newer marked): the newer ones, the installed one and the 3 before it; `--all` lists every one; `-o json\|yaml` always lists every one | `GET /update/releases` |
| `version` | this capi's version, and the current context's server's | `GET /auth/me` |
| `--context NAME` | global flag: one command against another context, without switching | |

### Automations

| Command | Does | REST |
|---|---|---|
| `workflow` | list (`--project`), each `active`, `inactive` (published, switched off) or `draft` | `GET /workflows` |
| `workflow show NAME` | steps, versions and state; `-o json\|yaml` | `GET /workflows/{id}` |
| `workflow run NAME` | runs the draft, prints each step as it finishes and the last result; exits 1 when it fails. A step that waits for a person, a call or a date says so, with the command that answers it. `--data '{...}'`, `--data-file`, `--no-wait`, `--timeout`; `--up-to STEP` stops after that step and `--from STEP` begins with it, going on from what the steps before it gave last; `--check` changes nothing and prints what the run would change (the plan); a step that would have changed something is marked `plan`, not `ok` | `POST /workflows/{id}/run` |
| `workflow export NAME` | the workflow as a YAML file (`-o file`) | `GET /workflows/{id}/export` |
| `workflow create NAME` | an empty workflow; `--project`, `--folder`, `--description` | `POST /workflows` |
| `workflow edit NAME` | `--name`, `--description`, `--error-workflow NAME` (`""` clears) | `PATCH /workflows/{id}` |
| `workflow move NAME` | `--project`, `--folder` (id, name or path `A/B`), `--root` | `PATCH /workflows/{id}` |
| `workflow publish NAME` | a new version, and turn the triggers on (`--no-activate`); `-m` | `POST /workflows/{id}/publish` |
| `workflow plan NAME` | what publishing would create, update or delete in the infrastructure its steps declare, changing nothing | `POST /workflows/{id}/infra/plan` |
| `workflow activate\|deactivate NAME` | triggers on or off | `POST /workflows/{id}/activate` |
| `workflow versions NAME`, `workflow restore NAME VERSION` | published versions; put one back as the draft | `GET /versions`, `POST /versions/{v}/restore` |
| `workflow resources NAME` | the tables and infrastructure its steps name, the apps that call it and what its assistant created; MISSING when a step names something that does not exist (`-o json`) | `GET /workflows/{id}/resources` |
| `workflow delete NAME` | asks to type the name, or `--yes`; a workflow that owns infrastructure also asks keep or delete (`--resources keep\|delete`; volumes and secrets are always kept) | `DELETE /workflows/{id}?resources=` |
| `workflow execution`, `workflow execution stop ID` | list (`--workflow`, `--failed`, `--limit`); stop a running one | `GET /executions`, `POST /executions/{id}/stop` |
| `workflow execution show ID` | what each step did | `GET /executions/{id}` |
| `workflow execution logs ID` | each step; `--step NAME` for its full input and output, `-f` to follow | `GET /executions/{id}` |
| `workflow execution wait` | paused runs: approvals, waits for a call or a date (`--execution`) | `GET /waits` |
| `workflow execution wait approve\|reject ID`, `workflow execution wait resume ID` | answer an approval (`-m` written answer); resume a wait (`--data KEY=VALUE`) or end a timed one now | `POST /waits/{id}` |
| `workflow assistant WORKFLOW` | the conversation (`--last`); every `assistant` command takes `-` instead of a workflow for your workspace assistant conversation (the one the panel opens from any other screen; `/assistant/conversation…`) | `GET /workflows/{id}/conversation` |
| `workflow assistant ask WORKFLOW TEXT` | send and print the answer as it comes, with any request it waits on; `--mode plan\|ask\|auto`, `--provider`, `--model`, `--effort off\|low\|medium\|high\|max`, `--no-wait`, `--timeout`, `--replace-last` (in the place of your last message); "at 8" is 8 o'clock on this machine's clock | `POST /conversation/messages` |
| `workflow assistant check FILE...` | measure the assistant: for each scenario file (a request and what must work afterwards) the assistant builds in a project of its own, what it built is used (requests, forms, approvals, runs, rows, pages) and the project deleted with all in it; ends with an error when one fails; `--provider`, `--model`, `--keep`, `-o json` (see [agent.md](agent.md#measuring-the-assistant-scenarios)) | the calls of `ask`, and those that make a project, run a workflow, answer a wait, read tables and apps |
| `workflow assistant stop\|clear WORKFLOW` | stop the answer; forget the conversation | `POST /conversation/stop\|clear` |
| `workflow assistant compact WORKFLOW` | summarise the older messages for the model now; `--focus` what to keep in detail, `--provider`, `--model` | `POST /conversation/compact` |
| `workflow assistant interactions WORKFLOW` | what the assistant waits for (approval, risky run, questions, a connection), each with the workflow and the steps it is about, and the decisions the assistant answers itself in a test | `GET /workflows/{id}/conversation` (`pending`) |
| `room` | list (`--workflow` for a workflow's own room) with agents and whether one is answering | `GET /rooms` |
| `room show ROOM` | agents, decisions, tasks and the providers that receive the content | `GET /rooms/{id}` |
| `room create NAME` | a room; `--agent Name=PROVIDER[:model]` (repeat), `--without-at everyone\|nobody`; `--workflow NAME` opens that workflow's room, whose agents work on it when asked | `POST /rooms` |
| `room say ROOM TEXT` | post and print the answers as they come; `--reply-to ID`, `--accept-providers` (agree to send the room's content to its providers), `--no-wait`, `--timeout` | `POST /rooms/{id}/messages` |
| `room log ROOM` | the messages (`--last N`) | `GET /rooms/{id}/messages` |
| `workflow assistant interactions approve\|reject\|answer ID` | answer it; `-m`, `--answer ID=VALUE` (repeat for several choices), `--connection NAME` | `POST /interactions/{id}` |

### Data and apps

| Command | Does | REST |
|---|---|---|
| `table`, `table show NAME` | list with each table's project and folder (`--project NAME`, `--project none` for those in no project); columns of one | `GET /tables[?project=]`, `GET /tables/{t}` |
| `table create NAME` | `--column NAME[:TYPE]` (repeat), `--project`, `--folder` (name or path); no project by default | `POST /tables` |
| `table move NAME` | `--project`, `--folder`, `--root`, `--no-project`; the name, columns and rows stay, so steps and apps keep finding it | `PATCH /tables/{t}` (`projectId`, `folderId`) |
| `table edit NAME` | `--add NAME[:TYPE]`, `--rename OLD=NEW`, `--drop COL` | `PATCH /tables/{t}` |
| `table delete NAME` | drop the table and its rows | `DELETE /tables/{t}` |
| `table row list TABLE` | `--search WORDS` (in any column, whatever the accents), `--where JSON`, `--sort col,-col`, `--limit`, `--offset` | `GET /tables/{t}/rows` |
| `table row create TABLE` | `--set COL=VALUE` (JSON values), or an object or list with `--data`/`-f FILE` (`-` stdin) | `POST /tables/{t}/rows` |
| `table row edit TABLE ID`, `table row delete TABLE ID...` | change columns of a row; delete rows | `PATCH`/`DELETE /tables/{t}/rows/{id}` |
| `table import TABLE FILE.csv` | add CSV rows, read as the country that wrote them does ([spreadsheets](#spreadsheets-csv)); `--create` (`--project`, `--folder`), `--column NAME:TYPE`; `-` stdin | `POST /tables/{t}/import` |
| `table export TABLE` | every row as CSV; `-o FILE`; for a spreadsheet program `--separator semicolon\|comma\|tab`, `--bom`, `--tz ZONE` | `GET /tables/{t}/export.csv` |
| `table uses TABLE` | the workflows, with their steps, and the apps that name the table; `--column NAME` only those that mention the column | `GET /tables/{t}/uses` |
| `app`, `app show APP`, `app access APP internal\|restricted\|public`, `app delete APP` | low-code apps, by name, slug or id: list with each app's project (`--project NAME`, `--project none`); the `app:` file; who can open it; delete | `GET /apps[?project=]`, `GET`/`PUT`/`DELETE /apps/{id}` |
| `app move APP` | `--project NAME` or `--no-project`; the slug, address and links stay | `POST /apps/{id}/move` (`projectId`) |
| `app link APP`, `app link create APP --for NAME`, `app link delete APP ID` | personal links to a restricted app: list; make one (printed once; at the app's own domain when it has one); take one back | `GET`/`POST /apps/{id}/links`, `DELETE /apps/{id}/links/{link}` |
| `app versions APP`, `app restore APP VERSION` | the versions kept of an app: who changed it, when, from where and what; make it again what it was in one (as a new version: its address, short name and who can open it stay) | `GET /apps/{id}/versions[/{n}]`, `POST /apps/{id}/versions/{n}/restore` |
| `app media`, `app media upload FILE`, `app media delete ID [--yes]` | the pictures the workspace's apps use; deleting asks first | `GET`/`POST /media`, `DELETE /media/{id}` |

### Integrations

| Command | Does | REST |
|---|---|---|
| `workspace connection`, `workspace connection types [TYPE]` | list; connection types and their fields (`*` secret, `!` required) | `GET /credentials`, `GET /credential-types` |
| `workspace connection show NAME` | type and non-secret fields; secrets show only as set | `GET /credentials/{id}` |
| `workspace connection create TYPE`, `workspace connection edit NAME` | `--name`, `--set F=V`, `--from-file FILE` (`-` stdin), `--stdin-field F`, `--ask F`; required fields left out take their default (it says which), or are asked on a terminal (secrets without echo) | `POST`/`PATCH /credentials` |
| `workspace connection test NAME` | the server signs in with it and leaves: e-mail, mailboxes, SSH, PostgreSQL, MySQL, MongoDB, Redis | `POST /credentials/{id}/test` |
| `workspace connection delete NAME` | says which steps use it, asks and deletes (`--yes` does not ask) | `DELETE /credentials/{id}` |
| `workspace connection connect NAME`, `workspace connection disconnect NAME` | for connections that sign in to an account: prints the callback address and the address to open in a browser, then waits (`--wait 10m`, `0` only prints); `disconnect` forgets the account | `POST /credentials/{id}/oauth/start`, `DELETE /credentials/{id}/oauth` |
| `workspace provider`, `workspace provider kinds` | AI providers; the kinds and what each needs | `GET /providers`, `GET /provider-kinds` |
| `workspace provider create KIND`, `workspace provider edit NAME` | `--name`, `--base-url`, `--model`, `--api-key-file FILE` (`-` stdin) or `--ask-key`; a required key is asked for | `POST`/`PATCH /providers` |
| `workspace provider models NAME`, `workspace provider delete NAME` | the models it offers; remove | `GET /providers/{id}/models`, `DELETE` |
| `admin module` | node modules: the official ones and those of the community | `GET /modules` |

### Account and workspace

| Command | Does | REST |
|---|---|---|
| `workspace`, `workspace use NAME`, `workspace create NAME` | yours (`*` in use); switch, as `capi use NAME`; create one | `GET`/`POST /workspaces` |
| `workspace show [NAME]` | your role in it, how many members, and what it holds (`-o json`: also what is running in it) | `GET /workspaces/{ws}` |
| `workspace edit NAME --name NEW` | rename it (its owner); the saved logins follow | `PATCH /workspaces/{ws}` |
| `workspace leave NAME` | leave it (not its owner) | `POST /workspaces/{ws}/leave` |
| `workspace delete NAME [--yes]` | delete it with everything in it (its owner): says what it holds and asks for its name; with infrastructure, executions that have not ended, the assistant answering or files of the manifests folder applied to it, says what to do first and deletes nothing | `DELETE /workspaces/{ws}?name=` |
| `workspace quota [--cpus N] [--memory MB] [--copies N] [--clear]` | the workspace's quota and what is in use; administrators of the server set it, in any workspace, with a key that is not read-only (0 removes a cap) | `GET`/`PUT /workspaces/{ws}/quota` |
| `workspace member`, `workspace member add EMAIL --role R`, `workspace member edit MEMBER --role R`, `workspace member delete MEMBER` | members and roles (admin, editor, viewer); `edit MEMBER --role owner` passes the workspace on to an admin and asks first (`--yes`) | `/members`, `POST /workspaces/{ws}/owner` |
| `key` | your API keys (start, scopes, last use) | `GET /api-keys` |
| `workspace project`, `workspace project show NAME` | list with how many workflows, tables, apps and infrastructure resources each holds; a project's folders and workflows | `GET /projects`, `GET /projects/{id}` (`counts`) |
| `workspace project create NAME`, `workspace project edit NAME`, `workspace project delete NAME` | `--description`; a workspace keeps at least one project; one that holds workflows, tables, apps or infrastructure is not deleted (move them first) | `POST`/`PATCH`/`DELETE /projects` |
| `workspace folder` (`--project`) | folders by path, with workflow counts | `GET /projects/{id}` |
| `workspace folder create NAME`, `workspace folder edit FOLDER --name NEW`, `workspace folder move FOLDER`, `workspace folder delete FOLDER` | `--parent`, `--root`; only empty folders (no subfolders, workflows or tables) are deleted | `POST`/`PATCH`/`DELETE /projects/{id}/folders` |
| `workspace audit` | activity log; `--project`, `--workflow`, `--action PREFIX` (several with commas), `--actor`, `--limit`, `-o csv` | `GET /workspaces/{ws}/audit` |
| `admin audit` | what happened to the server itself: sign-ins, accounts, invites, modules, backups, updates (administrators of the server); `--action PREFIX`, `--actor`, `--limit`, `-o csv` | `GET /audit` |
| `admin user` | the server's accounts, with who is an administrator, who is disabled and the last sign-in (administrators of the server) | `GET /users` |
| `admin user show EMAIL`, `admin user edit EMAIL [--name N] [--email E]` | an account and its workspaces; change its name or e-mail | `GET`/`PATCH /users/{id}` |
| `admin user disable\|enable EMAIL`, `admin user signout EMAIL` | switch an account off (no sign-in; its sessions and API keys stop; nothing is deleted) and back on; end every session and revoke its API keys | `PATCH /users/{id}`, `POST /users/{id}/signout` |
| `admin invite`, `admin invite delete ID` | invites to create an account: list, cancel | `GET`/`DELETE /invites` |
| `admin backup`, `admin backup create\|download NAME\|delete NAME`, `admin backup settings [--schedule CRON\|--off] [--keep N] [--keep-days D]` | the server's backups (administrators), when they are made, how long they are kept and how much room the disk has left; `create` waits until it is done (`--no-wait`). Restoring runs on the server with capivaraflow stopped: `capi local restore FILE` | `/backups` |
| `admin https`, `admin https set --provider duckdns\|desec --domain NAME [--ip A] [--token-file F]`, `admin https renew`, `admin https off` | HTTPS on a private network (administrators): a name at a DNS service pointed at the server, with a certificate proved through DNS. The token is asked without echo or read from a file, never passed as an argument | `/https` |
| `admin manifest` | the server's manifests folder and what each file did (administrators); files there are applied like `apply --publish` when they change | `GET /manifests` |

### Files

| Command | Does |
|---|---|
| `apply -f FILE` | create or update workflows, apps (`app:`), tables (`table:`) and infrastructure (documents with `kind:`) from YAML; `--dry-run`, `--publish`, `--strict` (warnings are errors); several `-f`, or `-f -`; every file is read before the first one is applied |
| `diff -f FILE` | what `apply` would change, field by field, changing nothing: workflows (their draft), apps, tables and infrastructure; it also checks the files (`--strict`: warnings are errors), `-o json` |
| `export WORKFLOW`, `export --app APP`, `export --kind table\|KIND [NAME]`, `export --kind infra` | the workflow, app, table or infrastructure resources as a YAML file (`-o file`); secrets without values, connections and called workflows by name |
| `explain [workflow\|app\|table\|infrastructure\|KIND\|types\|TYPE]` | alone, what it can explain; the file format, one infrastructure kind's fields (`explain firewall`), the step types, one type's settings with an example |
| `api [SECTION \| WORD \| PATH]` | the REST API: alone, its sections; a section's routes, or those about a word, a line each; up to 5 in full, with who may call them; the addresses outside `/api/v1` (webhooks, MCP) are a section too (`-o json`, `-o markdown` for the whole reference) |

Secrets: the client never prints a secret value back (connections, provider keys). Give
them in a file, on standard input or at the prompt; `--set` with a secret field works
but warns that flags can stay in the shell history and the process list.

### What only a person signed in to the panel can do

Some actions are refused to every API key on purpose (`signedIn` in
`internal/api/api.go`), so a leaked key cannot widen its own access. The client, which only
uses API keys, therefore has no command for them:

| Action | Where instead |
|---|---|
| create or revoke an API key (`POST /api-keys`, `DELETE /api-keys/{id}`) | panel: Settings > My account > API keys |
| install, update, take back or remove a module, look for updates, allow community ones (`PUT /modules/{m}`, `POST /modules/{m}/rollback`, `POST /modules/refresh`, `PUT /modules/options`, `POST /modules/preview`, `POST /modules`, `DELETE /modules/{m}`) | panel: Settings > Server > Modules |
| create an account (`POST /users`) or an invite (`POST /invites`) | panel, or `capi local user create` / `capi local user invite` on the server |
| change your own name or password, or see the tour again (`PATCH /auth/me`, `welcomed`) | panel, or `capi local user` on the server |
| install an update (`POST /update`) | panel, `capi admin update` from anywhere (an administrator's key that is not read-only), or `capi local recover` on the server |

Invites follow the same rule: making one needs a person (Settings in the panel, or
`capi local user invite --for NAME --days 7` on the server, which prints the link's path);
`capi admin invite` lists them and `capi admin invite delete ID` cancels one.

`GET /api/v1/domains` lists the domains of every workspace, capivaraflow's own (the
system workspace, which holds the panel's domain) included; administrators of the server only.

## Parity: panel action, REST endpoint, command

Every action of the panel, by the endpoint it calls (`internal/ui/web/src`), and the
command that does the same. Infrastructure is in the table under
[Infrastructure from the terminal](#infrastructure-from-the-terminal): every kind has the
same verbs over `/infra/{kind}`.

| Panel action | REST | Command |
|---|---|---|
| sign in, sign out, first setup | `POST /auth/login`, `/auth/logout`, `/setup` | `capi login`/`logout` (API key); `capi local user` |
| profile, password | `GET`/`PATCH /auth/me` | `capi status`; change: panel only (see above) |
| API keys | `GET`/`POST /api-keys`, `DELETE /api-keys/{id}` | `capi key`; create/revoke: panel only |
| users | `GET`/`POST /users`, `GET`/`PATCH /users/{id}`, `POST /users/{id}/password`, `/signout` | `capi admin user` (list, show, edit, disable, enable, signout); create, new password and the administrator role: panel, or `capi local user` on the server |
| restart now (a restart waiting for running work) | `POST /restart/now`, `GET /health` | `capi admin update --now`, `sudo capi local restart --now` on the server |
| updates | `GET`/`POST /update`, `GET /update/releases` | `capi admin update [VERSION]`, `capi admin update list`, `capi admin update --auto HH:MM [--days mon-fri]|"CRON"|off|show` (the current context's server; `GET`/`PUT /update/auto`), `capi local update` (this machine's capi), `capi local recover` (recovery on the server's machine) |
| modules | `GET`/`POST /modules`, `POST /modules/preview`, `POST /modules/refresh`, `POST /modules/{m}/rollback`, `GET`/`PUT /modules/options`, `PUT`/`DELETE /modules/{m}` | `capi admin module`; the rest: panel only |
| workspaces | `GET`/`POST /workspaces`, `GET`/`PATCH`/`DELETE /workspaces/{ws}`, `POST /workspaces/{ws}/leave` | `capi workspace [create\|show\|edit\|leave\|delete]` |
| members | `GET`/`POST /members`, `PATCH`/`DELETE /members/{u}`, `POST /owner` | `capi workspace member [add\|edit\|delete]` |
| AI providers | `GET`/`POST /providers`, `PATCH`/`DELETE /providers/{id}`, `GET /provider-kinds`, `/providers/{id}/models` | `capi workspace provider [kinds\|create\|edit\|models\|delete]` |
| connections | `GET`/`POST /credentials`, `GET`/`PATCH`/`DELETE /credentials/{id}`, `POST /credentials/{id}/test`, `GET /credential-types` | `capi workspace connection [types\|show\|create\|edit\|test\|delete]` |
| projects | `GET`/`POST /projects`, `GET`/`PATCH`/`DELETE /projects/{id}` | `capi workspace project [show\|create\|edit\|delete]` |
| folders | `POST /projects/{id}/folders`, `PATCH`/`DELETE /folders/{f}` | `capi workspace folder [create\|edit\|move\|delete]` |
| workflows: list, create, duplicate | `GET`/`POST /workflows` | `capi workflow [create]`; duplicate: `capi export` + edit + `capi apply` |
| workflow: rename, move | `PATCH /workflows/{id}` | `capi workflow edit\|move` |
| workflow settings: description, error workflow | `PATCH /workflows/{id}` (`errorWorkflowId`) | `capi workflow edit --error-workflow`, `capi apply` (`settings:`) |
| approval page, resume address (public) | `GET`/`POST /approvals/{execution}/{token}`, `/webhook-resume/{execution}/{token}` | `capi workflow execution wait [approve\|reject\|resume]` |
| workflow: delete | `DELETE /workflows/{id}` | `capi workflow delete` |
| editor: save the canvas, patch | `PUT /graph`, `POST /patch` | `capi apply -f` (the YAML file) |
| editor: publish, activate | `POST /publish`, `/activate` | `capi workflow publish\|activate\|deactivate` |
| editor: versions, restore | `GET /versions`, `POST /versions/{v}/restore` | `capi workflow versions\|restore` |
| editor: Resources | `GET /resources` | `capi workflow resources` |
| editor: run | `POST /workflows/{id}/run` | `capi workflow run` |
| editor: executions, stop | `GET /executions[/{id}]`, `POST /executions/{id}/stop` | `capi workflow execution [show\|logs\|stop]` |
| editor: assistant | `GET /conversation`, `POST /conversation/messages\|stop\|clear\|compact` | `capi workflow assistant [ask\|stop\|clear\|compact]` |
| editor: approve, answer the assistant | `POST /interactions/{id}` | `capi workflow assistant interactions [approve\|reject\|answer]` |
| rooms: list, create, open, post | `GET`/`POST /rooms`, `GET /rooms/{id}`, `GET`/`POST /rooms/{id}/messages` | `capi room [show\|create\|say\|log]` |
| rooms: agents, settings, delete, comment, stop, retry, decisions, tasks | `PATCH`/`DELETE /rooms/{id}`, `POST`/`PATCH`/`DELETE /rooms/{id}/participants[/{p}]`, `POST /rooms/{id}/comment\|stop`, `POST /messages/{m}/retry\|decision`, `GET`/`POST /rooms/{id}/tasks`, `POST /tasks/{t}/approve` | REST (`capi api`); panel |
| data tables | `GET`/`POST /tables`, `GET`/`PATCH`/`DELETE /tables/{t}` | `capi table [show\|create\|move\|edit\|delete]`, `capi apply` (`table:`), `capi export --kind table` |
| table row | `GET`/`POST /tables/{t}/rows`, `PATCH`/`DELETE /rows/{id}` | `capi table row [list\|create\|edit\|delete]` |
| CSV import, export | `POST /tables/{t}/import`, `GET /export.csv` | `capi table import\|export` |
| apps: list, open the editor, save | `GET`/`POST /apps`, `GET`/`PUT /apps/{id}` | `capi app [show]`, `capi apply` (`app:`) |
| apps: delete | `DELETE /apps/{id}` | `capi app delete` |
| apps and infrastructure: "Move to…" (another project) | `POST /apps/{id}/move`, `PATCH /infra/{kind}/{name}` (`project`) | `capi app move`, `capi <kind> edit NAME --project NAME`, `project:` in a file |
| the project selector (what the panel shows) | `?projectId=ID` on `GET /workflows`; `?project=ID\|NAME\|none` on `GET /tables`, `/apps`, `/infra/{kind}` | `--project` on the matching list command |
| apps: personal links (restricted access) | `GET`/`POST /apps/{id}/links`, `DELETE /apps/{id}/links/{link}` | `capi app link [create\|delete]` |
| apps: versions, look at one, go back to it | `GET /apps/{id}/versions[/{n}]`, `POST /apps/{id}/versions/{n}/restore` | `capi app versions`, `capi app restore` |
| apps: pictures (media library) | `GET`/`POST /media`, `DELETE /media/{id}` | `capi app media [upload\|delete]` |
| apps: change rows in an editable table | `POST /apps/{id}/blocks/{b}/rows`, `PATCH`/`DELETE …/rows/{row}` | `capi table row create\|edit\|delete` (the table itself) |
| activity log, CSV | `GET /workspaces/{ws}/audit[?format=csv]` | `capi workspace audit [-o csv]` |
| activity of the server | `GET /audit[?format=csv]` | `capi admin audit [-o csv]` |
| live editor events | `GET /workflows/{id}/events` (SSE) | `capi workflow execution logs -f`, `capi workflow assistant ask` (polling) |
| the list of runs, live | `GET /executions/events` (SSE) | `capi workflow execution`, asked again |

## App and table files

A file that starts with `app:` describes an app; applying it replaces the app with
the same slug, or leaves it alone when it is already as the file says. One that starts
with `table:` creates the table or adds the columns it lacks, never removing anything;
its optional `project:` (by name) and `folder:` (a path in that project) place a new
table and move an existing one there, while a file without them leaves the table where
it is. An `app:` file's `project:` works the same way for the app. `icon:` is the address of a picture (`capi app media` lists the workspace's) that
stands for the app on a phone's home screen. The `workflow:` of a
form or a button is the workflow's name, like everywhere in these files (its id works
too); the server keeps the id, so renaming the workflow breaks nothing. `capi export --kind table NAME` writes one back. `capi explain app` and `explain table` print
the formats and every block (`internal/manifest/resources.go`).

## Spreadsheets (CSV)

`capi table import`, the panel's import and the CSV steps read a file the way the program
that saved it writes in its country (`internal/sheet`):

- **Separator**: comma, semicolon or tab, told from the first line.
- **Columns**: the first line names them, and a name no column can have is adapted
  ("Valor total" is `valor_total`). A column the table lacks is added with the type **all**
  its values have:

  | Type | Read from |
  |---|---|
  | number | `1234.50`, `1,234.50`, `1.234,50`, `R$ 10,00`; the column is read together, since `1.234` alone could be either |
  | date | `2026-03-01`, `01/03/2026`, `2026-03-01 14:30`. Whether the day or the month comes first is told by the other dates of the column, or by a file that writes decimals with a comma; when nothing tells, it stays text (`--column when:date` reads the day first) |
  | boolean | `yes` and `no`, `sim` and `não`, `sí` and `no`, `true` and `false`. A letter or a digit alone (`S`, `1`) stays what it is |
  | text | everything else, and codes: `007`, a phone number |

- `--column code:text` says the type of a new column when its values would tell another.
  Columns the table already has keep their type.
- **A date with no time is that day**, the same in every time zone; a time with no time
  zone is on the clock of the machine that runs `capi` (in the panel, the browser's).
- Nothing is written when a line does not fit: the message names the line. Up to 20 MB.

## Infrastructure files

Infrastructure is described in documents that start with `kind:` (container, domain,
job, volume, secret; service, config, network, addresses, firewall, image, build): flat
objects with
`kind`, `name`, optional `project` and `labels`, then the kind's fields. The full model,
a complete example and the merge rules are in [infrastructure.md](infrastructure.md);
`capi explain infrastructure` prints every kind's fields and actions. `capi apply -f`
sends them to `POST /infra/apply` (through `internal/infra.Manager`, the same path the
page, MCP and the assistant take): each resource is created or has the file's fields
merged in, fields the file leaves out keep their value, and applying the same file again
changes nothing. `capi diff -f` shows what would change. `project:` (a project's name)
puts a new resource in that project and moves an existing one there; a file without it
leaves an existing one where it is. A domain takes `tls: auto | manual | off`
(default `auto`); `capi domain show NAME` shows how its certificate is.

### Health checks, stopping and logs

Containers take health checks; containers and jobs take stop and log settings (all
optional; empty means the defaults). `health: /ready` is short for a readiness check on
the container's port:

```yaml
kind: container
name: api
image: ghcr.io/me/api:2
port: 8080
health:
  startup:                        # the other checks wait until it passes once;
    command: [cat, /tmp/started]  # after failureThreshold failures the copy restarts
    periodSec: 2
    failureThreshold: 30
  readiness:      # failing copies get no traffic
    path: /ready  # http (path, port) | tcp (port) | exec (command)
    port: 8080
  liveness:                   # a failing copy is restarted
    type: tcp
    port: 8080
    initialDelaySec: 10  # defaults: 0, period 5, timeout 3, failures 3
stopSignal: SIGQUIT      # default: the image's STOPSIGNAL, else SIGTERM
stopTimeoutSec: 30       # grace period before the kill (default 10)
logMaxSizeMb: 20         # log rotation (default 10 MB x 3 files)
logMaxFiles: 5
progressDeadlineSec: 600  # an update fails when no new copy gets ready for this long
autoRollback: false       # default true: a failed update goes back to the last
                              # version that worked
sleepAfterMin: 30         # no copies after 30 minutes without a connection; the next
                              # one wakes it (0, the default: never sleeps)
```

Without a readiness check the first port must accept connections. For a job, the stop
signal and grace period apply when a run hits `timeoutSec` or is stopped.

### Job retries, overlapping runs and history

```yaml
kind: job
name: nightly-report
image: ghcr.io/me/report:1
schedule: "0 3 * * *"
timeoutSec: 900
retries: 3          # a failed run is tried again up to 3 times (default 0)
concurrency: queue  # a scheduled run while one runs: skip (default) | queue | replace
historyLimit: 100   # runs kept (default 50)
```

- `retries`: a run that fails (non-zero exit, time limit, image or start error) is
  tried again after 10s, 20s, 40s… (doubling, at most 5 minutes). A run stopped by hand
  is not. Each attempt is its own run (`capi job runs NAME`, the Runs window). Stopping a
  run that waits for its next attempt cancels the retry.
- `concurrency` applies to scheduled runs only: `skip` drops the new run, `queue`
  starts it when the current one ends (at most one waits), `replace` stops the runs in
  progress and starts the new one. Runs by hand or from a workflow always start.

### Secrets and configs

Secrets and configs are resources of their own (`kind: secret`, `kind: config`, each
with `data: {KEY: value}`), given to containers and jobs as variables or files:

```yaml
kind: container
name: api
image: ghcr.io/me/api:1
env:
  MODE: production                          # a plain value
  DB_PASSWORD: {secret: db, key: password}  # a key of the secret "db"
  LOG_LEVEL: {config: api, key: level}      # a key of the config "api"
files:
  - path: /etc/api/config.yaml                # text kept in the definition
    content: |
      level: info
    mode: "0644"       # optional, octal; default 0644
  - path: db-password  # a bare name: /run/secrets/db-password
    secret: db
    key: password                             # default mode 0400
```

- The values are read when a container starts; the definition, `export`, the API and
  the audit log hold only names. A secret's values are write-only: `show` and `export`
  list its keys, never its values.
- Changing a secret or config, or the env and files, replaces a container's copies one by
  one (jobs use the new value on their next run).
- Only owners and admins (who manage secrets) can make a workload read a secret it did
  not read; editors can change one that keeps its references. A secret, config, volume or
  network in use cannot be deleted. The secret or config must exist first.
- At most 64 files and 1 MB of text together; use a volume for more.

### Private images

An image from a private registry needs only a *Container registry* connection
(`dockerRegistry`: server, username, password or token) in the workspace. Containers,
jobs and builds then pull from that registry with its login by themselves.
The connection's server is matched to the image's registry host: an empty server,
`docker.io`, `index.docker.io` and `registry-1.docker.io` all mean the default public
registry, a port is part of the host (`localhost:5000`), and a scheme or path is ignored.
`registry: NAME` picks the connection when two are for the same registry; it must be a
connection for the image's registry, since a login is never sent to another one.

## Infrastructure from the terminal

Every kind has the same verbs, made from the catalog (`internal/ctl/resources.go`). The
everyday kinds are one word away (`capi container`, `domain`, `job`, `volume`, `secret`);
the others are under `capi infra <kind>` (`service`, `config`, `network`, `addresses`,
`firewall`, `image`, `build`). `--help` lists a kind's fields and actions.
See [infrastructure.md](infrastructure.md) for the full picture.

| Command | Does |
|---|---|
| `capi container run NAME` | make a container and wait until it works, or say why it does not (`--detach` leaves at once); `--image`, `--port`, `--copies`, `--env`, `--volumes`…, or `--template postgres` |
| `capi container templates` | the ready structures a container can start from |
| `capi container show NAME`, `capi domain show NAME` | the path a visitor takes to it and, where it breaks, the reason, the cause and the command that solves it; then its fields |
| `capi <kind> list` | the kind's resources with their state and summary; `--project NAME\|none`, `-o yaml\|json` |
| `capi <kind> show NAME` | its state, reason and details, then its file; `-o yaml` is the file alone |
| `capi <kind> create NAME` | from flags (one per field), `--set PATH=VALUE`, `--label K=V`, `--project`, or `-f FILE`; `--dry-run` |
| `capi <kind> edit NAME` | change only the fields given (the others keep their value); with none, opens `$EDITOR`; `--dry-run` shows the changes |
| `capi <kind> delete NAME` | delete it (refused while in use; a container says which domains lead to it); `-y`, `--dry-run` |
| `capi container logs NAME` | every copy's output, marked with its name; `-f`, `--tail`, `--copy` |
| `capi container exec NAME -- CMD...` | run a command in a copy and exit with its code; what is piped in goes to it and what it writes comes out byte by byte, whatever the size (`… exec db -- pg_dump -U postgres -Fc shop > shop.dump`); `-it`, `-e`, `-u`, `-w`, `--copy` |
| `capi container shell NAME` | a terminal in a copy (audited, closed after 30 minutes idle) |
| `capi container cp SRC DST` | copy files in or out of a copy (`NAME:PATH`); its image needs `tar` |
| `capi container port-forward NAME [LOCAL:]PORT` | a local port that reaches it through the server (`capi infra service` too) |
| `capi container request NAME` | an HTTP request from inside (`--path`, `--method`, `--body`, `--port`; `capi infra service` too) |
| `capi container stop\|start NAME...` | turn it off (no memory or processor, its volumes stay) and on again. With several names (`capi container stop web worker`), one that fails does not keep the others from being done: what failed is said at the end, and the exit code is 1 |
| `capi container restart NAME...` | replace its copies; several names as above |
| `capi container pause\|resume NAME` | freeze its copies where they are, and let them go on (`--copy`) |
| `capi container signal NAME --signal HUP` | send a signal to its program (`--copy`) |
| `capi container revisions\|rollback NAME` | its versions; go back to one (`--revision N`, default the one before) |
| `capi container visits NAME` | who came in through its published ports |
| `capi domain create NAME --to TARGET` | an address that leads to a container or app; a path for each with `--to /=site --to /api=api`; with no `--to` it is kept for later; `--allow`, `--deny`, `--tls` |
| `capi domain create www.example.com --redirect example.com` | an address that sends its visitors to another one, with the path they asked for |
| `capi domain check NAME` | a request through it as a visitor would (`--path`) |
| `capi domain logs NAME` | the requests that came in through it, newest first (`--since 1h`, `--status 5xx`, `--path /api`, `--limit`) |
| `capi domain usage` | requests, errors, bytes and time of each domain (`--since`, default 24h) |
| `capi <kind> attach NAME --workflow WF`, `capi <kind> detach NAME` | hand a resource to a workflow (a step in its draft) or take it back; container, domain, job, volume, secret, config, network, service |
| `capi infra orphans` | what workflows let go (kept with no owner) |
| `capi infra firewall create staff --domains admin.example.com --allow office --mode observe` | who may come in, for many domains (`--domains`) or published ports (`--containers`) at once (neither: all of them): `--allow`, `--deny`, `--through` (the proxy the connection must come from); `observe` refuses nothing and records what it would refuse, `enforce` refuses |
| `capi infra addresses create office --cidrs 203.0.113.7 --hostnames home.example.org` | a named list of addresses for domains and firewalls: typed in (`--cidrs`), from host names (`--hostnames`) or from an address that publishes a list (`--urls`), read again every `--refresh-min` minutes (60); `capi infra addresses refresh NAME` reads it now |
| `capi job run\|runs NAME` | start a run; its runs |
| `capi job stop NAME...` | stop the runs in progress, or one of them (`--run`, with one name) |
| `capi job logs NAME` | what its last run wrote, or the one of `--run`; `-f` follows one that goes on, `--tail`, `-o yaml\|json` for the run with its status |
| `capi volume file list VOLUME [FOLDER]`, `capi volume file show\|write\|delete VOLUME PATH` | list a folder; show, write (`--content`) or delete a file (a folder with `--recursive`; asks first unless `--yes`) |
| `capi volume cp SRC DST` | copy files into a volume, which is made when it is missing, or out of it (`VOLUME:PATH`); up to `containers.volume_upload_max_mb` |
| `capi infra image tag NAME --as NEW`, `capi infra image prune` | another name for an image; remove the images nothing uses, only when the disk is fuller than the server allows (`--all`: now) |
| `capi infra image build -t NAME [FOLDER]` | build `local/NAME` from a folder of this machine (`Dockerfile`, `-f`, `--recipe`, `--build-arg`, `--no-cache`); up to `containers.build_context_max_mb` |
| `capi infra build run\|stop\|logs NAME` | build a `build` resource now (`--no-cache`), stop it (several names too), its last output; `run --wait` ends when the build does, with the end of its log and an error when it failed, and waits for at most `--timeout` (30m) |
| `capi <kind> events NAME`, `capi infra events` | what happened to one resource; the workspace's events (`-w` keeps watching) |
| `capi infra`, `capi infra status` | the overview: each kind counted by state, and what does not work and why (`GET /infra/summary`; `--project NAME`; `-o json`) |
| `capi infra top` | CPU and memory of each running container (`GET /infra/usage`) |
| `capi infra running` | what runs now: the copies of containers, job runs and steps of workflows; `logs`, `exec`, `stop`, `start`, `delete` |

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
    type: email.send
    connection: Team mailbox
    with: { to: team@example.com, subject: Dollar today, text: "Dollar: {{ $json.bid }}" }
```

Rules:
- Steps run in the order written: a step without `next:` passes its result to the step
  below. `next:` is only for branches (one entry per output), jumps, fan-out (a list)
  and `next: end`. A step with several inputs takes `{ step: Merge, input: input2 }`.
- A step has no output for failures: `continue_on_error: true` on it and a condition on
  `{{ $json.error }}` right after it say what to do then
  ([nodes.md](nodes.md#when-a-step-fails)).
- An older workflow may have a connection no run follows (its step has no such output or
  input). Export leaves it out and says so in a comment at the top of the file.
- Positions are laid out automatically; on update, steps keep their position (unless
  nobody placed anything by hand: then a step put between two others makes room for
  itself), id and test data by name, and unchanged links keep their ids, so applying the
  same file again changes nothing (no new revision).
- Connections, and the workflows a step calls (`flow.call`, the tools of `ai.agent`), are
  referred to by name; an id works too. The server keeps the id, and export writes the
  name back when only one workflow has it. A name nobody has is a warning, since the next
  file may bring it: the step fails until there is one.
- `project:` and `folder:` (the path of a folder in that project, such as
  `Reports/Daily`) are where the workflow is; both have to exist. A new workflow
  without them goes to the first project, outside of folders; one that exists is looked
  up by name in the project, moves to the `folder:` the file gives and stays in its own
  when the file gives none. Export writes both.
- A setting makes the choice it is for: `cron:` alone is a schedule by cron (no `mode:`
  needed), `json:` alone a JSON body. Export leaves out a setting that does nothing under
  the choices made.
- **Warnings** (errors with `--strict`) tell what the file asks for and no run would do:
  unknown settings, a setting that does nothing under the choice written beside it, a
  choice that does not exist, a step that needs a connection and names none, an expression
  that reads a step that is not there or does not run before it, a pause nobody is asked to
  end, an answer to a webhook held back by one, and a table that is not there. A table of
  another file of the same command counts as there, and so does one that a step or a form
  in those files makes.
- An app file has warnings too, from `diff` and `apply`: a setting its block does not have,
  a link that leads nowhere, a page with nothing on it, a table that is not there.
- A secret setting (a webhook's `secret`, for
  example) is exported as `••••••••` when it is set, never as its value. On apply, that
  mark (or the setting left out) keeps the saved value, a new value replaces it and `""`
  clears it; the mark on a step that has no saved secret is an error. Settings left at
  their default are not exported.
- Pairs settings (`keyvalue` in `capi explain <type>`: a table step's `values`, `core.set`'s
  `fields`, headers, environment variables) take a map, `values: { day: "{{ $json.day }}" }`,
  or the list of `{name, value}` they are stored as. A map is stored as that list, ordered
  by name, so export writes the list.
- Any other setting is in the file as it was typed. `capi export` names the steps whose
  headers, query or address have what looks like a key, on standard error, so the file
  itself stays clean: keep keys in connections.
- `notes:` adds canvas notes; `around:` frames steps.
- `settings:` holds the workflow's options. `error_workflow` names the workflow (in any
  project of the workspace; a name must be unique, else use the id) that runs when a
  published run fails, starting at its `trigger.error` step. Leaving it out clears it.
- A loop's body hangs from its `batch` output:
  `next: { batch: Enrich, done: Report }`; the body's last step ends with `next: end`
  (never back to the loop: graphs have no cycles).
- Errors and warnings carry the line; unknown fields, unknown types and missing steps get
  a suggestion ("did you mean http.request?"). `--strict` makes warnings errors (for CI,
  where a typo should stop the deploy).
- Settings a step cannot use are errors, since the step would otherwise report success
  without doing what was asked: pairs (`fields`, `values`, headers) in a shape other than
  a map or a list of `{name, value}` (`key` is read as `name`), and JavaScript in a Code
  step that does not parse. Publishing checks the same, however the draft was saved.

Export orders the steps so the file reads top to bottom: after a step comes its only
successor when possible, otherwise the canvas order (left to right, then top to bottom).

API: `GET /api/v1/workspaces/{ws}/workflows/{id}/export` returns the YAML;
`POST /api/v1/workspaces/{ws}/workflows/apply` takes it as the body
(`?dry_run=1`, `?publish=1`, `?strict=1`, `?tables=a,b` for tables that come with the
same change) and answers `{workflow, created, changed, changes, publishes, published,
problems}` (`changes`: what differs, field by field, with `dry_run`; `publishes`: with
`publish`, what runs is not what the file says, also when the draft is), with status 422
when the file has errors. The workflow is matched by name
inside its project (`project:`, default the first project). Applying is recorded in
the audit log as `workflow.apply`.
