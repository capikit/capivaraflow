# Infrastructure

Pillar 3: what a workspace runs on the server besides workflows. Everything is a
**resource** of a **kind**, written as a small flat YAML (or JSON) object, and every way
in (the Infrastructure page, `capi`, YAML files, the REST API, MCP and the assistant)
offers the same kinds, fields, verbs and actions, because they are all built from one
catalog: `internal/infra/resource/kinds.go`. `capi explain infrastructure` prints the
reference made from it (`resource.Reference()`).

**The aim:** as simple to use as docker or podman, as looked after as Kubernetes. A person
who knows nothing of infrastructure fills in one form; when something breaks, an analyst
sees the whole path and where it stops.

## The picture

```
 visitor ──> domain ──> firewall ──> service ──> container (its copies)
             (where it   (may they    (made for   or an app
              leads,      come in?)    you)
              HTTPS)
```

**Each thing knows only its own part.** A container runs a program and knows nothing of
the internet: a database has no field for a domain to be left empty. A domain says where
it leads and who may come in. The service between them is made by the server for every
container with a port, belongs to it, and hands each request to a copy that works.

With no domain leading to it and no port published, a container is private: only what
runs in the same workspace reaches it, at `NAME:PORT`.

## The kinds

What most people work with:

| Kind | What it is | Example |
|---|---|---|
| `container` | a program kept running, in one or more copies, replaced a few at a time on every change | `name: api`, `image: ghcr.io/me/api:1.2`, `port: 8080`, `copies: 2` |
| `domain` | an address on the internet: where it leads and who may come in | `name: api.example.com`, `to: api` |
| `job` | a container run to the end: when asked, on a schedule or from a workflow | `image: ghcr.io/me/report:1`, `schedule: "0 3 * * *"`, `retries: 2` |
| `volume` | a folder that outlives the containers that use it | `name: data`, `sizeMb: 2048` |
| `secret` | values kept encrypted, given to containers as variables or files; shown by key, never by value | `data: {password: ...}` |

For finer control:

| Kind | What it is | Example |
|---|---|---|
| `service` | one name for several containers, chosen by their labels; a container with a port has one of its own | `match: {app: web}`, `ports: [80]` |
| `config` | values and files that are not secret, shared by containers as variables or files | `data: {LOG_LEVEL: info}` |
| `network` | a private network: containers on it reach each other by name and the internet; `default` always exists | `name: backend` |
| `addresses` | a named list of addresses for firewalls, kept current | `name: office`, `cidrs: [203.0.113.7]` |
| `firewall` | who may come in, for many domains and published ports at once | `name: staff`, `domains: [admin.example.com]`, `allow: [office]` |
| `image` | an image kept on the server; creating one pulls it (the name is the reference) | `name: nginx:1.27-alpine` |
| `build` | a recipe (a Dockerfile or capivaraflow's YAML recipe) that makes the image `local/NAME:latest` | `dockerfile: ...`, `context: {volume: src}` |

Files of before that say `kind: pod`, `deployment` or `route` are refused with the new
way to write them.

## Five cases

**1. A site.**

```yaml
kind: container
name: site
image: example.com/shop:1.0
port: 80
---
kind: domain
name: shop.example.com
to: site
```

**2. A PostgreSQL.** The template writes the image, the port, the folder to keep and a
password made for it (below).

```yaml
kind: container
name: db
template: postgres
diskMb: 2048
```

**3. WordPress and its database.**

```yaml
kind: container
name: db
template: mariadb
---
kind: container
name: blog
template: wordpress
with: {database: db}
---
kind: domain
name: blog.example.com
to: blog
```

**4. An API in three copies**, with a password from a secret.

```yaml
kind: container
name: api
image: example.com/api:1.4
port: 8080
copies: 3
health: /health
env:
  LOG_LEVEL: info
  DB_PASSWORD: {secret: db, key: password}
---
kind: domain
name: api.example.com
to: api
```

**5. One domain, two containers**: a path for each.

```yaml
kind: domain
name: shop.example.com
to:
  /: site
  /api: api
```

## The file format

Every resource is a flat object: `kind`, `name`, an optional `project` and `labels`,
then the kind's fields. `status` (`state`: ready, progressing, failed, stopped, idle or
unknown, with a `reason`, a `message` and a one-line `summary`) and `meta` (created and
updated, `owner`, `managedBy`, a secret's or config's `version`) come back from the
server and are ignored when a file is applied. Several resources go in one file,
separated by `---`. A Kubernetes-style document (`metadata.name`, fields under `spec:`)
is read too. An unknown field is an error that names it.

Apply it with `capi apply -f api.yaml`. The server orders the documents itself
(networks, volumes, secrets and configs before what uses them, firewalls before what they
cover, domains last), so the
order in the file does not matter.

Secrets, configs, networks and volumes given by name must exist before a container uses
them: naming one that does not exist is an error, and nothing is created by mistake.
(There are two exceptions. A workflow step that names a volume makes the workspace's
volume when it is missing, as steps always did, and `capi volume cp` to a volume that is
not there makes it and says so. Both then show with the others.)

Secrets and configs are resources of their own. Connections (Settings > Connections)
stay what workflow integrations sign in with, and the registry logins images are pulled
with (`registry:`).

## A container

Every field, its type and help is in `capi explain container` and `GET /infra/kinds`. The
ones most used:

- `image`; `command` and `entrypoint` replace the image's; `env` (values, or a key of a
  secret or config); `files` written before it starts.
- `port`: where the program listens, or a list. Left out, the port the image declares.
- `copies` (1): how many run at once.
- `volumes`: folders to keep. `/var/lib/app` alone is a volume of its own, made with it
  and named after both (`api-app`); `name:/path` or
  `name:/path:ro` is one that exists. `diskMb` is how much each volume of its own may hold.
- `health`: how to tell that it works. `/health` is short for a readiness check on the
  container's port; the long form is `{readiness, liveness, startup}`, each `{path, port}`
  or `{command}`.
- `publish`: a port of the server that leads to it, for programs outside that are not a
  browser (below).
- `memoryMb`, `cpus`; `stopped` keeps it turned off; `restart` (`always`, the default,
  `on-failure` or `never`); `sleepAfterMin` (below).
- How an update goes: `strategy` (`rolling`, new copies first, or `recreate`, old ones go
  first), `progressDeadlineSec` (600) and `autoRollback` (true: go back to the last version
  that worked). With `rolling`, visitors do not notice: the new copies answer before the old
  ones are told to stop, and a request under way gets to end.
- A version keeps the image its first copy started from. Copies that come later (more of
  them, one in the place of another) and a version brought back run that image, though its
  name, such as `local/shop:latest`, may stand for a newer build by then. A new version
  takes what the name stands for at that time, and `restart` makes one. When the image is
  no longer on the server, its name is used, and the container's events say so.

A job has the fields of what it runs and its own: `schedule`, `paused` (the schedule
starts no runs), `timeoutSec` (3600), `retries`, `concurrency` (`skip`, `queue` or
`replace`) and `historyLimit` (50). `capi job logs NAME` prints what its last run wrote, or
the run given with `--run`, while it goes on too: `-f` follows it until it ends. *Logs* on
its page shows the same, with the runs to choose from.

A build says what its image is made of: `dockerfile`, or `recipe`, whose keys `capi explain
build` lists, and where its files are (`context`, a folder of a volume; `--folder` on the
command line). It is read when it is saved, and in a dry run: an unknown key, or an
instruction that builds do not have, is an error there. One changed while it is being built
is built again afterwards. `run` answers at once, and the build goes on while its `state` is
`progressing` (`startedAt`, in the details of its status, tells one build from the next);
`capi infra build run NAME --wait` ends when it does, with an error when it failed.
Deleting a build deletes its image too, unless a container, a job or another build uses
it, and any workspace can then build an image of that name.

**How it runs.** Containers and jobs take these optional fields too; empty keeps what the
image says:

```yaml
entrypoint: [/bin/sh, -c]        # replaces the image's; command then gives its arguments
command: ["exec nginx -g 'daemon off;'"]
user: "101"                      # an id, id:group, or a user name of the image
workDir: /srv
readOnly: true                  # its own files cannot be written: only volumes and tmpfs can
tmpfs:                          # folders in memory, empty at every start (counted in memoryMb)
  - {target: /tmp, sizeMb: 32}  # 64 MB when sizeMb is left out
dns: [1.1.1.1]                  # other name servers: the workspace's names are then not answered
hosts: {db.local: 10.0.0.5}     # more lines of /etc/hosts
```

Every copy has an init of its own as its first process: it passes signals to the program,
collects the processes that end, and ends the copy when the program ends, so no option
is needed for it.

**Helpers.** A container (or a job's run) can have up to four more beside it, each with
its own image, in the same network (they reach each other on `localhost`), with the
volumes each one names:

```yaml
kind: container
name: shop
image: ghcr.io/me/shop:2
volumes: ["shop-data:/data"]
helpers:
  - name: migrate                # runs to the end before shop starts, in the order written
    image: ghcr.io/me/shop-migrate:2
    volumes: ["shop-data:/data"]
    once: true
  - name: metrics                # runs beside shop the whole time
    image: ghcr.io/me/exporter:1
    command: [exporter, --target, "127.0.0.1:8080"]
    env: {INTERVAL: 15s}
```

A helper with `once: true` must end well (exit code 0), or the main program does not
start and the copy ends with the helper's code. A helper beside it that ends ends the
copy too, which is then replaced like any that ends. Their output is in the container's
logs, each line marked with the helper's name (`[metrics] ...`). Helpers need the built-in
container engine.

**Turned off.** `capi container stop db` keeps the container and takes it out of the way:
no memory, no processor, nobody reaches it, and its volumes stay. `start` turns it on as
it was.

**Deleting** a container a domain leads to is allowed after a warning that names the
domain; the domain stays and says that what it leads to is gone. Volumes and secrets
stay: deleting them is a request of its own.

## Templates

A template is a ready structure that fills in what a new container leaves out: the image,
the port, the folders to keep, the variables, and a password made for it in a secret of
the same name. What it writes is shown before anything is made, and is the container's
own from then on: read and changed there, and a template that changes later changes no
container.

```
capi container templates                               # postgres, mariadb, mysql, redis, wordpress
capi container run blog-db --template mariadb
capi container run blog --template wordpress --with database=blog-db
```

- Any field given wins over the template's: `image: postgres:16`, `memoryMb: 1024`.
- `with` answers what a template asks for: here, which container is its database. The
  template says which host, name and secret go in which variable.
- A template also writes the container's `login` (`{type, user, database, secret, key}`):
  how to open what it runs. A query step of a workflow then uses the container by its
  name, with no connection to make (`connection: container/shop-db`), and another
  container's `with` finds the user and the password by itself. A container made by hand
  may have a `login` too.
- Templates are files outside the binary, in the signed list the official modules come in
  (`modules.source`, see [modules.md](modules.md)); a server that turned the list off, or
  has not downloaded it yet, has none, and says so. [templates.md](templates.md) is how to
  write one.

## When something breaks

`capi container show` and `capi domain show` follow the path a visitor takes and stop
where it breaks:

```
site    NOT WORKING    0 of 2 copies

  Domain     shop.example.com        ok
  HTTPS      valid until 2027-03-12  ok
  Firewall   open to everyone        ok
  Copies     0 of 2                  FAILED

Reason:    the program ended (exit code 1): connection refused db:5432
Cause:     the container db, which it uses, is turned off
To solve:  capi container start db
```

A cause is named only when the server can see it: a container it needs turned off, a full
volume, no memory left, an image that does not exist or was never built on this server, a
port nobody listens on, a firewall that lets nobody in. Otherwise the last lines the program wrote are shown, and
no cause is guessed. The container's page shows the same with a button for what solves
it, and the action `why` answers it to the API, MCP and the assistant (`internal/infra/why.go`).

While a new version is tried, the one before goes on answering, and the path is that one's.
What is wrong with the new one comes after it, and stays there when `autoRollback: false`
leaves a version that was given up on.

An update that was refused and undone is not something broken: the version before works,
and that is what the path shows. What went wrong with the other one comes after it, with
the last lines it wrote for as long as the server has not been started again:

```
site    works    2/2 ready

  Domain     shop.example.com        ok
  Copies     site: 2 of 2            ok

Version 5 was refused: the program ended (exit code 1): no such table: orders
Version 4 is back in its place, as version 6, and works.

The last lines version 5 wrote:
  starting
  no such table: orders
```

In lists such a container is `ready (RolledBack)`.

## The command line

One grammar for every kind; the everyday ones are one word away, the others under `infra`:

```
capi container|domain|job|volume|secret <verb> [NAME] [--field value]
capi infra <kind> <verb> [NAME] [--field value]
```

Verbs: `list`, `show`, `create`, `edit`, `delete` (a kind takes the ones that make sense:
networks and images are created and deleted, not edited; the service that comes with a
container is only listed and shown). A container is created with `run`, which waits until
it works or says why it does not (`--detach` leaves at once). Every verb takes `-o yaml|json`,
and those that change something take `--dry-run`. Fields are flags in dashes (`memoryMb`
is `--memory-mb`); `--set PATH=VALUE` reaches any nested field, `--label KEY=value`
(`KEY-` removes it), `--project NAME`, and `-f FILE` reads the fields from a file.
`capi container edit NAME` with no change opens it in `$EDITOR`.

```
capi container list
capi container run api --image ghcr.io/me/api:1.2 --port 8080 --copies 2
capi container show api
capi container edit api --copies 5           # scaling is changing a field
capi container edit api --image ghcr.io/me/api:1.3
capi secret create db --data password=change-me
capi domain create api.example.com --to api
capi container delete api
```

There are no separate scale or set-image commands, and no other names for the same thing:
a change is always a change of a field, so it is stored in the definition and a later
`apply` never undoes it.

Files:

| Command | What it does |
|---|---|
| `capi apply -f FILE` | create or update resources by name (with workflows, apps and tables in the same run); `--dry-run` |
| `capi diff -f FILE` | what `apply` would change, field by field, changing nothing |
| `capi export --kind KIND [NAME]` | a resource, or every resource of the kind, as a file; `--kind infra` exports everything (secrets without values) |
| `capi explain infrastructure` | the reference of every kind, its fields and actions; `capi explain container` for one |

Actions are only for what is not a field (`capi <kind> --help` lists a kind's):

| Kinds | Actions |
|---|---|
| container | `logs` (`-f`, `--tail`), `exec`, `shell`, `cp`, `port-forward`, `request`, `restart`, `stop`, `start`, `pause`, `resume`, `signal` (`--signal HUP`), `revisions`, `rollback`, `why`, `events`, `visits` (who came in through its published ports), `templates` (for the whole kind) |
| domain | `check`, `why`, `logs` (`--since`, `--status`, `--path`, `--limit`), `usage` (for the whole kind), `events` |
| service | `port-forward`, `request`, `events` |
| job | `run`, `runs`, `stop`, `logs` (`-f`, `--tail`, `--run`), `events` |
| volume | `file` (list, show, write, delete), `cp` |
| image | `tag`, `prune` (for the whole kind; `--all`), `build` (from a folder of this machine) |
| build | `run` (`--no-cache`, `--wait`), `stop`, `logs` |
| addresses | `refresh` |

Actions say no instead of doing nothing: `stop` of one that is off, `start` of one that
is on, `restart` of one that is off ("start it instead") or has 0 copies ("edit copies")
are conflicts. A container that is not started again (`restart: never` or `on-failure`)
shows how it ended: stopped, `Completed`, after exit 0, or failed, `Ended`, with its exit
code; `restart` runs it again. `signal` skips paused copies. Pausing during an update
holds the update's deadline (no rollback while paused, old copies are kept), and a
version replaced by a newer one before it finished is marked `replaced`. Stopping a job
by hand also drops the scheduled run waiting behind it.

`pause` freezes every process of the copies where it is (their checks wait meanwhile)
until `resume`; `signal` sends a signal to the program, such as `SIGHUP` for a reload.
Neither changes a field: a paused copy stays paused until it is resumed or replaced.
Changing `memoryMb` or `cpus` gives the running copies their new limits without replacing
them. Pausing and changing limits on a running copy need the server's own cgroups
(capivaraflow installed as a service); without them the action says so.

**Sleeping when idle.** `sleepAfterMin: 30` lets a container sleep: after that many
minutes with no connection it goes to no copies (state *idle*, "asleep"), and the next
connection that comes for it makes the copies again and waits for one to be ready (up
to 90 seconds). It frees memory and CPU for what is in use; the price is the first
answer after a quiet time, which takes as long as the program takes to start.

- What counts as use: connections that pass through capivaraflow (a domain, a step, an
  app, a forwarded or published port, the assistant's `request`). Containers that talk
  to each other directly are not seen, so **a database other containers use should not
  sleep**; a site, an API behind a domain or a tool opened now and then are the cases.
- An open connection keeps it awake. A copy still starting or an update under way does
  not count as quiet time. `stopped: true` is off, not asleep: nothing wakes it.
- The events *Asleep* and *Woken* are in its history; a domain that leads to a sleeping
  container stays *ready*, and its services read *idle* ("asleep: a connection wakes it"),
  not as if nothing answered.
- Connections wait only while it is being woken. One that is simply not running (a
  wrong image, a crash loop) answers with an error at once, like any other.
- **An update wakes it**: a new image or setting starts the copies so the new
  definition is proven (and rolled back if it fails), then it sleeps again once quiet.
  A rollback keeps the `sleepAfterMin` it has now, as it keeps `copies`.
- After a restart of the server a container that was asleep stays asleep; nothing is
  started until somebody reaches it.

**Memory without a limit.** A container that sets no `memoryMb` may still not take the
whole machine: the server gives it a default limit (`containers.default_memory_mb`:
`auto`, the machine's memory less a reserve for the server of 15% and at least 512 MB;
`off`; or megabytes), so a program that leaks is stopped and restarted alone instead of
taking the server down with it. It may use as much swap again. Its own `memoryMb` always
wins, and then it uses no swap.

`capi infra` alone is the overview; under it is what concerns all of them: `status` (every
kind counted by state, and what does not work), `events`, `top` (CPU and memory),
`running` (every copy, job run and workflow step's container) and `orphans` (what
workflows let go).

## Edit and apply never fight

An edit and an apply merge the same way (a JSON merge patch, `resource.Merge`):

- fields not mentioned keep their value, so a file without `copies` leaves the
  number someone set with `edit` alone, and applying the same file twice changes
  nothing;
- `null` removes a field (back to its default);
- a label with an empty value is removed;
- a secret's `data` is merged key by key: a key set to `null` is removed, the others stay.

Secret values are write-only: `show`, `get`, `export`, MCP and the assistant show the
keys, never the values, and a diff shows a changed value as `(hidden)`.

## Reaching a container from your machine, and testing from inside

- `capi container port-forward api 8080` (or `9000:8080`) opens a local port that
  reaches the container's port through an authenticated tunnel (the same rights as
  editing it). Each connection goes to a ready copy; it works for services too.
- `capi container request api --path /health` sends an HTTP request to it from inside
  the workspace's network and shows the answer: the way to test one that no domain leads
  to yet, and what the assistant uses to check its own work.
- `capi domain check api.example.com --path /` sends a request through the domain as a
  visitor would. For one that leads to an app it answers what someone who is not signed in
  gets: 200 for a public app, 401 (with what to change) for one that asks visitors to sign in.

## REST API

All under `/api/v1/workspaces/{ws}/infra` (the full list with rights is `capi api infra`
or `GET /api/v1/reference`):

| Route | What it does |
|---|---|
| `GET /infra/kinds` | the catalog: kinds, fields, verbs, actions |
| `POST /infra/apply`, `POST /infra/diff` | apply a file (`{yaml}` or `{objects}`, `dryRun`), or only say what it would change |
| `GET /infra/export` | resources as a file (`?kind=&name=`) |
| `GET`, `POST /infra/{kind}` | list (`?project=`), create |
| `GET`, `PATCH`, `DELETE /infra/{kind}/{name}` | read (`?format=yaml`), change fields (merge patch), delete (refused while in use) |
| `POST /infra/{kind}/{name}/actions/{action}` | an action `{args, dryRun}` |
| `POST /infra/{kind}/actions/{action}` | an action of the whole kind (image `prune`, container `templates`) |
| `GET .../logs` | what the copies of a container (`?copy=`) or a run of a job (`?run=`, or its last) write; `?tail=`, `?follow=1`, `?format=json` for one JSON object on each line |
| `POST .../exec`, `GET .../exec`, `GET .../shell`, `GET .../port-forward` | streams and tunnels (the last three are WebSockets) |
| `GET /infra/events`, `GET /infra/usage` | event history; CPU and memory |
| `GET /infra/orphans` | what workflows let go that nobody has taken |
| `GET /infra/summary` | the overview: every kind counted by state (`ok`, `busy`, `bad`, `off`), the containers, and what failed with its reason; `?project=` counts one project's |

Writes take `?dryRun=1`. Creating or changing a secret needs the right to manage the
workspace's connections and secrets.

## MCP and the assistant

Both offer the same tools: `infra_kinds`, `list_infra`, `get_infra`, `create_infra`,
`edit_infra`, `delete_infra`, `apply_infra`, `diff_infra` and `infra_action` (logs, exec,
restart, request, run, check, files…; `dry_run` checks a change without making it; not
shell or port-forward, which need a terminal or a local port), plus `infra_overview` (the
same overview as `capi infra status` and the web's first screen), `infra_events`,
`list_containers`, `container_logs`, `container_action` (stop, start, remove; approved
like any change) and `get_quota`. MCP also has `plan_workflow` (what publishing a
workflow would change, like `capi workflow plan`). A volume's `read` and `write` take
`encoding: base64` for files that are not text. The assistant checks every change with a dry run, shows the field
changes and asks before making it (unless the conversation is in auto mode); a change
that gives containers a secret or writes one is always asked about and only an owner or
admin can approve it. See [mcp.md](mcp.md) and [agent.md](agent.md).

## The Infrastructure page

One list per kind (from `/infra/kinds`) plus what is running now, each at its own address
(`/infra/container`, `/infra/domain`…) and with its *New* button. `/infra` itself is the
overview: a card per kind, grouped as in the menu, with how many there are and how they
are doing (for what runs, ready, starting, failed and stopped; for volumes, secrets,
configs and the like, only what is wrong), each opening its list; anything that failed is
listed first, with what is wrong in words, each opening its own page. A menu groups them:
*Day to day* (containers, domains, jobs, volumes, secrets), *Networking* (firewalls,
addresses lists, networks, services), *Images and settings* and *On the server*; it is a column beside the list on a wide screen, with *Overview* at the top, and
one list to pick from on a phone. Each row has a menu: *Edit*, the kind's actions, *Copy
name*, *Delete*.

Creating and editing open a large centered window (the whole screen on a phone). A new
container starts from an image or from a template, shown as cards; a domain picks where
it goes from the containers and apps there are. The form's tabs are the kind's sections,
which the catalog gives each field (`section`: general, run, storage, network, helpers,
health, limits, rollout, runs), with an editor fit for each type. The *YAML* tab is the
same resource as a file; switching tabs carries the changes across. *Review changes* runs
a dry run and shows each field with its value now and after, and what a template fills
in, before anything is saved.

A resource's name opens its own page (`/infra/<kind>/<name>`):

- its state, with *Edit*, *Logs*, *Terminal*, *Test from inside* and the same menu as its
  row;
- for a container or a domain, **the path to it** and, when it does not work, the cause
  and a button for what solves it (above); a container's copies;
- *Details* (the fields by section), *Access* (a domain's requests), *Events*, *Versions*
  (a container's, who made each and from where, what changed, its fields, and *Go back to
  this one*) and *YAML*.

The `revisions` action returns the versions in this form, so `capi container revisions`
shows the same thing: `number`, `current`, `createdAt`, `source`, `by` (the person's
name), `changes`, `restoredFrom`, `state`, `reason` and `spec` (the fields as in the
file).

## The way in: domains, published ports and the access log

A request from outside comes in through a domain, or through a port a container
publishes; nothing else a container runs opens a port of the server.

**Where a domain leads.** `to` is a container or an app by its name (`to: site`). When a
container and an app have the same name: `container/site`, `app/site`. It may be a path for
each, and each path may take the long form:

```yaml
kind: domain
name: shop.example.com
to:
  /: site
  /api: {to: api, stripPath: true}       # /api/orders reaches api as /orders
  /new: {api: 90, api-next: 10}          # one request in ten goes to api-next
```

A share goes from 0 to 1000 (0 sends nothing, to turn a version off without removing it),
among 2 to 10 targets. `to: panel` (only in the system workspace) gives capivaraflow's own
pages an address. An app opens on a path as on a whole domain (`/menu: app/menu`): all of it,
pages, pictures and data, is then under `/menu`, and the rest of the domain is for others.

A domain with no `to` is kept for later: it belongs to the workspace, shows as "leads
nowhere yet", and whoever opens it gets a 404 (on the server's own port too, unless it is
a name of the server itself: an IP address, `localhost` or `public_host`).

**A domain that sends its visitors on.** `redirect` takes the place of `to`:

```yaml
kind: domain
name: www.example.com
redirect: example.com       # www.example.com/prices?x=1 goes to example.com/prices?x=1
```

It answers 308, for good, with the path and the query as they were asked and the same
HTTP or HTTPS; browsers keep that answer for a day. The name has its certificate, its
`allow` and `deny` and its access log as any domain. Writing one of the two fields empties
the other (`capi domain edit www.example.com --redirect example.com`, and `--to site` to go
back). A redirect that would send visitors round in circles is refused, through other
domains and wildcards too; one that others closed into a circle later shows as failed.
`redirect` is one name: no `https://`, path or wildcard.

**Names.** A name (`api.example.com`), a wildcard that covers one level (`*.example.com`
takes `shop.example.com`, not `a.shop.example.com`, nor `example.com` itself), or a name
under `localhost` (`api.localhost`), which browsers send to the machine they run on
without any setup: handy on your own computer. The exact name wins over a wildcard.

A wildcard needs a certificate that covers it: the server's own (`tls.cert_file`), or the
one that Settings > Server > Domain and HTTPS (`capi admin https`) gets for a name at a DNS
provider. With automatic certificates alone it answers only over HTTP, and its status says
why. `.localhost` names are served over HTTP.

**Whose a domain is.** The first workspace that uses a domain owns it and every name under
it: `shop.example.com` makes `example.com` that workspace's, and no other can use any of
its names. Under capivaraflow's own domain (the panel's), and under `localhost`, only the
exact name is taken, so several workspaces share them name by name; nobody can take the
panel's address itself, a public suffix (`com`, `github.io`) or an address of the
server.

**Services of your own.** A service with `match` (labels) reaches every container with
those labels; its `ports` say which ports it answers on (`{port: 80, targetPort: 8080}`
reaches another port of the containers). Connections go to the copies that are ready, more
often to the container with more of them, and to another one when a connection fails. A
domain leads to it by its name, as to a container. Containers reach a service of your own
by its name once they are started after it exists (one started before is replaced on
its next change). The service a container comes with cannot be changed by hand.

```yaml
kind: service
name: web
match: {app: web}       # web-v1 and web-v2 both carry app=web
ports: [80]
```

**Published ports.** A database or another program that is not a site is reached from
outside through a port of the server, as with docker's `-p`:

```yaml
kind: container
name: db
template: postgres
publish: 30432:5432        # server:container; 5432 alone uses the same number
```

The port must be in `routes.tcp_ports` (`30000-30999` by default; empty turns publishing
off) and no other container's; the system's own firewall, if there is one, may still need
to let it in. `routes.tcp_host` chooses the address the ports listen on (every address by
default). Each connection is kept as method `TCP`, with the bytes both ways and how long
it lasted (`capi container visits db`, or the **Access** tab of the container's page), and
that page says when its port could not be opened. Firewalls cover it too.

**The access log.** Every request that comes in through a domain is recorded: when, the
method, host and path (without the query), the answer's status, how long it took, how many
bytes went out, the visitor's address (from `X-Forwarded-For` only when the connection
comes from one of `trusted_proxies`), whether it came over HTTPS, the browser, and what
answered. Requests are written in batches every few seconds; under a flood the
log drops requests rather than slowing visitors down. They are kept for
`routes.access_log_days` (14 by default) and deleted with their domain.

```
capi domain logs shop.example.com --since 1h --status 5xx --path /api
capi domain usage --since 7d     # requests, errors, bytes and time of each domain
```

The same are the actions `logs` and `usage` in the REST API
(`POST /infra/domain/shop.example.com/actions/logs`, `POST /infra/domain/actions/usage`), in
MCP (`infra_action`), and the **Access** tab of the domain's page.

## Who may come in: allow, deny and firewalls

For one domain, `allow` and `deny` on the domain itself are enough: addresses, ranges or
names of addresses lists. A **firewall** is for one rule over many domains or published
ports, and for what they do not say (through a proxy, trying a rule first).

```yaml
kind: addresses
name: office
cidrs: [203.0.113.7, 10.0.0.0/8]        # typed in
hostnames: [home.example.org]           # an address that changes, at a dynamic DNS name
---
kind: domain
name: admin.example.com
to: admin
allow: [office]
---
kind: addresses
name: edge
urls: [https://proxy.example.net/ranges.txt]   # a provider's own list, one range per line
refreshMin: 1440
---
kind: firewall
name: staff
domains: [admin.example.com, shop.example.com/admin]   # one path of a domain, too
containers: [db]         # the ports it publishes; with neither, everything is covered
through: [edge]          # the connection itself must come from the proxy in front
allow: [office]          # visitors let in (empty: everyone not denied)
deny: [198.51.100.0/24]  # visitors refused, whatever is allowed
mode: observe            # try it first; enforce is the default
```

- **Two questions, kept apart.** `through` is about the connection itself (the other
  end of the socket): "only by way of my proxy". `allow` and `deny` are about the
  **visitor**: behind a proxy listed in `trusted_proxies`, the address the proxy
  reports; otherwise the connection's. Entries are an address, a range, or the name
  of an addresses list of the same workspace.
- **How a request is judged.** The domain's own rule and every firewall that covers it
  must let it pass: it came `through` (when set), the visitor is not in `deny`, and is
  in `allow` (when set). A refused request gets a plain `403` and never reaches the
  application; a refused connection to a published port is closed. Both are in the access
  log (status 403).
- **One path of a domain.** `shop.example.com/admin` is the `/admin` that the domain has
  in its `to`, with all that is under it, however a request writes the path. A longer path
  with its own line in the `to` (`/admin/files`) is another way in, named apart;
  `shop.example.com/` is only what no other path answers. A path that the domain does not
  have, as it is stored or as the same file writes it, is refused when the firewall is
  saved, and the domain keeps the paths that firewalls name: take one out of the firewall
  first, or change both in one file. `capi domain show`, `capi container show` and *the
  path to it* say who may come in, path by path when they are not all alike.
- **Observe first.** `mode: observe` refuses nothing and counts what it would refuse.
  The firewall's status (`capi infra firewall show NAME`, and its page) shows the counts
  since the server started and the newest refusals (address, where, why), so a rule can be
  watched on real traffic before it is switched to `enforce`.
- **Lists that keep themselves current.** `hostnames` are resolved and `urls` fetched
  every `refreshMin` minutes (60 by default) and when the list changes; `capi infra
  addresses refresh NAME` does it now, for that list alone. A refresh that fails (the
  address is down, the page is not a list) **keeps what the list had** and shows the
  problem; what was fetched is kept on disk, so a restart does not start with empty
  lists. A list whose `hostnames` or `urls` are changed starts again from what is typed
  in: what a source taken out had given is not kept. Fetching goes through the outbound
  rules like any address a user chooses.
- **What it never covers.** capivaraflow's own pages and the management port: a wrong
  rule closes a site, never the way back in to fix it. It works where capivaraflow
  answers for the domains, not in the system's packet filter: it needs no root and
  leaves rules kept there (ufw, nftables) alone.
- A list in use cannot be deleted; a firewall naming a list, a domain or a container that
  does not exist is refused when it is saved. One deleted later leaves the firewall
  *failed* ("MissingDoors") until it is back or taken out. Workspaces never see each
  other's lists or rules.
- **When the rules cannot be read.** If the server cannot read its firewalls, when it
  starts or after a change, every domain and published port is refused (and the log says so) until they are read, tried again every
  few seconds: nothing is served without its firewalls. The panel is not covered.
- A domain's own *check* action is not a visit: no firewall is asked and nothing is counted.

## Infrastructure a workflow owns

A resource is **unmanaged** when it is created directly (the page, `capi`, a YAML file,
MCP): you change it however you like. It is **managed** when a workflow owns it: a step
of the workflow declares it, and from then on it changes only through that workflow.

```yaml
workflow: Shop
steps:
  - name: Orders database
    type: infra.container
    with:
      resource: |
        name: orders
        template: postgres
  - name: Shop
    type: infra.container
    with:
      resource: |
        name: shop
        image: local/shop
        port: 8080
        env:
          DB_HOST: orders
          DB_PASSWORD: {secret: orders, key: password}
  - name: Shop address
    type: infra.domain
    with:
      resource: |
        name: shop.example.com
        to: shop
```

- **Steps.** `infra.<kind>` (container, domain, job, volume, secret, config, network,
  service) holds the resource's YAML without its `kind`; in the editor, *Fill in with a
  form* opens the same form as the Infrastructure page. Publishing the workflow
  checks every declaration first, then creates or updates them; the publish dialog shows
  the plan before (`POST /workflows/{id}/infra/plan`). Applying a workflow's file reads
  them too, and points to the line of a field that is wrong.
- **Taking a step out never deletes what it made.** A container goes on running, with no
  owner, until somebody deletes it. Publishing says so and offers to turn it off instead.
  A disabled step declares nothing.
- **In a run** the step passes on how to reach what it declares: `host` (the name other
  containers use), `port`, `url` when a domain leads to it, and the state.
- **Refused by hand.** Editing or deleting a managed resource anywhere else is refused,
  naming the workflow; operating it is not (logs, terminal, restart, port-forward). A
  managed secret's values can still be set by hand: they are never in a workflow.
- **attach / detach.** `capi container attach shop --workflow Shop` hands an existing
  resource to a workflow: its draft gets a step with the current configuration (publish to
  make it the workflow's). `capi container detach shop` takes it back: it keeps running,
  unmanaged, and its step leaves the draft. Both are actions of every kind above, in the
  page's menu, REST, MCP (`infra_action`) and the assistant.
- **Deleting the workflow** asks what to do with what it manages: keep it (no owner) or
  delete it (volumes and secrets are kept all the same). `DELETE /workflows/{id}` answers
  409 with the list until `?resources=keep|delete` is given; `capi workflow delete NAME
  --resources keep|delete`; MCP `delete_workflow` with `resources`.
- **No owner.** `capi infra orphans`, `GET /infra/orphans` and the Infrastructure page
  list what workflows let go; changing one by hand or attaching it ends that.
- `infra.action` does an action during a run: after `image.build`, restart the container
  that runs the tag. After `restart`, `start` and `rollback` of a container the step waits
  until every new copy is ready, and what it passes on says so (`state`, `summary`). When
  the new version is refused (it keeps ending, or is not ready within the container's
  `progressDeadlineSec`) the step fails, with the reason, the last lines the program wrote
  and the version that is back in its place, so a run that ends well means that the new
  version works. The wait counts in the time the run has. `wait: false` goes on at once.

  Workflows saved before 0.1.77 wait too: a run that restarts a container takes as long as
  its copies do to get ready, and one whose new version does not work now fails (and starts
  its error workflow) where it used to end well. Set `wait: false` in the step
  to have it as before.

- `infra.apply` applies YAML files during a run: see
  [Files of a repository](#files-of-a-repository) below. What they make belongs to no
  workflow, as if it had been applied by hand.

One workflow owns a container; any other uses it by its name. A resource made by hand
must be attached first, another workflow's is refused, and a container's own service
comes with it. Images, builds, firewalls and addresses lists are not declared by workflows.

**Generated keys.** A secret may name keys that get a random value (32 letters and
digits) while they have none:

```yaml
kind: secret
name: orders
generate: [password]
```

A value somebody sets is kept; removing it (`data: {password: null}`) makes a new one;
`generate: null` stops that.


### Files of a repository

The step *Apply files* (`infra.apply`) makes the workspace as the YAML files of a folder
say. After `git.fetch` in a workflow that starts with `trigger.git`, a push updates not
only a program's image but the program itself: its port, its variables, its domain.

| Setting | Default | What it is |
|---|---|---|
| `volume` | (required) | the volume the files are in, the one `git.fetch` writes to |
| `folder` | `src/deploy` | a folder of the volume, or one file. Of a folder, the `.yaml` and `.yml` files directly in it: hidden files and folders inside it are left out |
| `secrets` | (none) | the secrets the files may use, by name, separated by commas |
| `wait` | `true` | the step ends when every container that changed is ready, and fails when a new version is refused |
| `dryRun` | `false` | only say what would change |

```yaml
- name: Apply files
  type: infra.apply
  with: { volume: shop-code, folder: src/deploy, secrets: shop-db }
```

- **The files** are those of `capi apply`, several documents in one separated by `---`:
  infrastructure (`kind:`), tables, workflows and apps. Each is described once.
- **All of them are checked first.** When one is refused nothing changes, and the step
  fails with every mistake: the file, the document in it, what it describes and why. Then
  they are applied in order: tables, infrastructure in one go, workflows (published, as
  with `--publish`), apps, and the domains that lead to one of those apps. A workflow
  that declares infrastructure of its own is checked for it only when it is published.
- **What is as its file says is left alone**, and the step says so when that is
  everything. A file that goes away deletes nothing.
- **It acts as a person**: who published the workflow, or who is testing its draft, with
  what that person may do in the workspace at that moment. When they left or may only
  look, the step fails until someone else publishes the workflow. What a workflow manages
  is refused, as by hand.
- **Secrets.** Whoever changes the repository, or the files in the volume, decides what
  they say, so a file changes or gives a program only the secrets named in `secrets`, and
  only when the person is an owner or admin. A program keeps those it reads already. A run that the
  assistant started uses none.
- **Workflows.** Files do not change a workflow that is running the step, one that called
  it, nor any workflow that has a step like this one: a person applies those
  (`capi apply -f FILE --publish`). Keep the file of the deploying workflow out of the
  folder.
- **It passes on one item for each thing** the files describe: `kind`, `name`, `action`
  (`created`, `updated` or `unchanged`), `changed`, `file`, `detail` (what changed), `note`,
  `version` (of a workflow) and, for a container, `state`, `reason`, `message` and
  `summary`. `image.build`, and `infra.action` with restart, start, stop or rollback of a
  container, run once however many items ask for the same; other steps run once per item.
- **A container whose image was never built** is not waited for: it starts once *Build
  image* makes it. A push that changes a program and its definition together needs the
  new image first. Apply the build's own file, build, then apply the folder:

  ```yaml
  - name: Apply the build
    type: infra.apply
    with: { volume: shop-code, folder: src/deploy/build.yaml }
  - name: Build image
    type: image.build
    with: { image: shop }
  - name: Apply files
    type: infra.apply
    with: { volume: shop-code }
  ```

  The rest of the folder is then checked once the image is built: a mistake in it leaves
  the container running as it was. A step with `dryRun: true` over the folder, put before
  these, finds it before anything is built.
- **Limits**: 200 files, 1 MB each and 4 MB together, 500 documents. Links are not
  followed, and nothing outside the folder is read. It needs the built-in container
  engine, which keeps volumes as folders.
- **A check of the workflow** ("what would change") reads the files the volume has at that
  moment, of the run before: a check gets no code.

## Coming from a version with pods, deployments and routes

What a server runs is converted when it is updated
(`internal/store/migrations/20261224000001_containers_and_domains.go`), and goes on
running: a pod or a deployment becomes a container of the same name, with its volumes,
secrets and versions; the routes of a host become one domain with their paths, their
firewalls kept; a tcp route becomes a published port of its container (one that led to a
service of one's own closes: publish the port in the container); a domain that was only
kept becomes one with no `to`. The steps of workflows (`infra.deployment`, `run.api`,
`run.database`…) become the container, domain and job steps they stood for. Files kept
elsewhere are refused with the new way to write them.

## Autodeploy

In the manifests folder, files whose documents start with `kind:` are applied in one go,
after tables and before workflows and apps (`internal/autodeploy`).

## Docker on other machines

The `docker.*` workflow steps (Docker host: container, command, image, network, volume)
talk to the Docker of another machine through a Docker host connection. They are apart
from this model: what they make is not a container, a volume or a network of the workspace,
and it is not shown on the Infrastructure page.

## What is next

See [roadmap.md](roadmap.md) for the rest of the plan.
