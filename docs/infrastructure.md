# Infrastructure

Pillar 3: what a workspace runs on the server besides workflows. Everything is a
**resource** of a **kind**, written as a small flat YAML (or JSON) object, and every way
in (the Infrastructure page, `capi`, YAML files, the REST API, MCP and the assistant)
offers the same kinds, fields, verbs and actions, because they are all built from one
catalog: `internal/infra/resource/kinds.go`. `capi explain infrastructure` prints the
reference made from it (`resource.Reference()`).

The model follows the ideas of Kubernetes (pods, deployments, services), written our own
way with only what capivaraflow needs.

## The picture

```
 visitor ──> route ──> service ──> deployment ──> pod, pod, pod
             (host,     (stable     (replicas,      (one container each,
              path,      name and    rolling         with its env, files,
              HTTPS)     ports)      updates)        volumes, health checks)
```

- A **route** is the only way in from outside: a domain, subdomain or path that leads to
  a service (or to an app of the workspace).
- Every **deployment**, and every **pod** with ports, gets a **service** of the same name.
  Inside the workspace it is reached by that name (`http://api:8080`); a route points at it.
- A deployment keeps copies of a pod running and replaces them a few at a time when it
  changes; its pods and its service belong to it (`meta.owner: deployment/api`) and go
  away with it.

## The kinds

| Kind | What it is | Example |
|---|---|---|
| `pod` | one container kept running (or run until it ends); a deployment's pods are listed here too | `kind: pod`, `name: worker`, `image: ghcr.io/me/worker:1`, `restart: on-failure` |
| `deployment` | copies of a pod kept running and replaced a few at a time on every change; comes with a service of the same name | `kind: deployment`, `name: api`, `image: ghcr.io/me/api:1.2`, `replicas: 2`, `ports: [8080]` |
| `service` | the stable name pods are reached by: every deployment and pod with ports comes with one (`selector: deployment/api`); one of your own reaches every deployment and pod with some labels | `match: {app: web}`, `ports: [80]` |
| `route` | an address from outside (domain, subdomain, wildcard or path) that reaches a service, shares its traffic among services, or reaches an app | `host: api.example.com`, `to: {service: api, port: 8080}` |
| `domain` | a domain this workspace owns: its routes may use it and every name under it, and no other workspace can | `kind: domain`, `name: example.com` |
| `job` | a container run to the end: when asked, on a schedule or from a workflow | `image: ghcr.io/me/report:1`, `schedule: "0 3 * * *"`, `retries: 2` |
| `volume` | a folder that outlives the pods that use it | `kind: volume`, `name: data`, `sizeMb: 2048` |
| `secret` | values kept encrypted, given to pods as variables or files; shown by key, never by value | `data: {password: ...}` |
| `config` | values and files that are not secret, shared by pods as variables or files | `data: {LOG_LEVEL: info}` |
| `addresses` | a named list of addresses for firewalls, kept current | `kind: addresses`, `name: office`, `cidrs: [203.0.113.7]` |
| `firewall` | who may reach the workspace's routes | `kind: firewall`, `name: staff`, `routes: [admin]`, `allow: [office]` |
| `network` | a private network: pods on it reach each other by name and the internet; `default` always exists | `kind: network`, `name: backend` |
| `image` | an image kept on the server; creating one pulls it (the name is the reference) | `kind: image`, `name: nginx:1.27-alpine` |
| `build` | a recipe (a Dockerfile or capivaraflow's YAML recipe) that makes the image `local/NAME:latest` | `dockerfile: ...`, `context: {volume: src}` |

Pods, deployments and jobs share the container fields: `image`, `registry`, `command`,
`env`, `files`, `volumes`, `network`, `memoryMb`, `cpus`, `stopSignal`, `stopTimeoutSec`,
`logMaxSizeMb`, `logMaxFiles`. Pods and deployments add `ports` and `health`
(`readiness`, `liveness`, `startup`, each `{path, port}` or `{command}`). Each kind adds
its own:

- a pod: `restart` (`always`, the default, `on-failure` or `never`) and `stopped`;
- a deployment: `replicas`, `stopped`, `strategy` (`rolling`, new copies first, or
  `recreate`, old ones go first), `progressDeadlineSec` (600), `autoRollback` (true) and
  `sleepAfterMin` (below);
- a job: `schedule`, `paused` (the schedule starts no runs), `timeoutSec` (3600),
  `retries`, `concurrency` (`skip`, `queue` or `replace`) and `historyLimit` (50);
- a build: `dockerfile` or `recipe`, `context` and `args`; an image: `registry`.

Every field, its type and help is in `capi explain infrastructure` and `GET /infra/kinds`.

Secrets and configs are resources of their own. Connections (Settings > Connections)
stay what workflow integrations sign in with, and the registry logins images are pulled
with (`registry:`).

## The file format

Every resource is a flat object: `kind`, `name`, an optional `project` and `labels`,
then the kind's fields. `status` (`state`: ready, progressing, failed, stopped, idle or
unknown, with a `reason`, a `message` and a one-line `summary`) and `meta` (created and
updated, `owner`, `managedBy`, a secret's or config's `version`) come back from the
server and are ignored when a file is applied. Several resources go in one file,
separated by `---`. A Kubernetes-style document (`metadata.name`, fields under `spec:`)
is read too.

```yaml
kind: secret
name: db
data:
  password: change-me            # write-only: never shown or exported again
---
kind: volume
name: api-data
sizeMb: 1024
---
kind: deployment
name: api
project: Web shop
labels: {tier: backend}
image: ghcr.io/me/api:1.2
replicas: 2
ports: [8080]
env:
  LOG_LEVEL: info
  DB_PASSWORD: {secret: db, key: password}
files:
  - path: /etc/api/db-password
    secret: db
    key: password
volumes: ["api-data:/var/lib/api"]   # volume:path[:ro]
health:
  readiness: {path: /ready, port: 8080}
memoryMb: 256
---
kind: route
name: api
host: api.example.com
to: {service: api, port: 8080}
tls: auto
```

Apply it with `capi apply -f api.yaml`. The server orders the documents itself
(networks, volumes, secrets and configs before what uses them, routes last), so the
order in the file does not matter.

**How the container runs.** Pods, deployments and jobs take these optional fields too;
empty keeps what the image says:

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

Every pod has an init of its own as its first process: it passes signals to the program,
collects the processes that end, and ends the pod when the program ends, so no option
is needed for it.

**Helpers.** A pod (or a job's run) can have up to four more containers, each with its
own image, in the same network (they reach each other on `localhost`), with the
volumes each one names:

```yaml
kind: deployment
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

A helper with `once: true` must end well (exit code 0), or the main container does not
start and the pod ends with the helper's code. A helper beside the main container that
ends ends the pod too, and the pod is then replaced like any pod that ends. Their
output is in the pod's logs, each line marked with the helper's name (`[metrics] ...`).
Helpers need the built-in container engine.

Volumes, secrets, configs and networks must exist before a pod uses them: naming one
that does not exist is an error, and nothing is created by mistake. (Workflow steps that
name a volume are the exception: the step makes the workspace's volume when it is
missing, as steps always did, and it then shows with the others.)

## The command line

One grammar for every kind:

```
capi infra <kind> <verb> [NAME] [--field value]
```

Verbs: `list`, `show`, `create`, `edit`, `delete` (a kind takes the ones that make sense:
networks, images and domains are created and deleted, not edited; a service that comes
with a deployment or pod is only listed and shown). Every verb takes `-o yaml|json`, and those that change something take
`--dry-run`. Fields are flags in dashes (`memoryMb` is `--memory-mb`); `--set PATH=VALUE`
reaches any nested field, `--label KEY=value` (`KEY-` removes it), `--project NAME`, and
`-f FILE` reads the fields from a file. `capi infra <kind> edit NAME` with no change opens the
resource in `$EDITOR`.

```
capi infra deployment list
capi infra deployment show api -o yaml
capi infra deployment create api --image ghcr.io/me/api:1.2 --ports 8080 --replicas 2
capi infra deployment edit api --replicas 5           # scaling is changing a field
capi infra deployment edit api --image ghcr.io/me/api:1.3
capi infra secret create db --data password=change-me
capi infra route create api --host api.example.com --set to.service=api --set to.port=8080
capi infra deployment delete api
```

There are no separate scale or set-image commands, and no aliases: a change is always a
change of a field, so it is stored in the definition and a later `apply` never undoes it.

Files:

| Command | What it does |
|---|---|
| `capi apply -f FILE` | create or update resources by name (with workflows, apps and tables in the same run); `--dry-run` |
| `capi diff -f FILE` | what `apply` would change, field by field, changing nothing |
| `capi export --kind KIND [NAME]` | a resource, or every resource of the kind, as a file; `--kind infra` exports everything (secrets without values) |
| `capi explain infrastructure` | the reference of every kind, its fields and actions |

Actions are only for what is not a field (`capi infra <kind> --help` lists a kind's):

| Kinds | Actions |
|---|---|
| pod, deployment | `logs` (`-f`, `--tail`, `--pod`), `exec`, `shell`, `cp`, `port-forward`, `request`, `restart`, `stop`, `start`, `pause`, `resume`, `signal` (`--signal HUP`), `events`; deployments also `revisions`, `rollback` |
| service | `port-forward`, `request`, `events` |
| route | `check`, `events`, `logs` (`--since`, `--status`, `--path`, `--limit`), `usage` (for the whole kind) |
| job | `run`, `runs`, `stop`, `logs`, `events` |
| volume | `files`, `read`, `write`, `remove`, `cp` |
| image | `tag`, `prune` (for the whole kind), `build` (from a folder of this machine) |
| build | `run` (`--no-cache`), `stop`, `logs` |
| addresses | `refresh` |

Actions say no instead of doing nothing: `stop` of a stopped pod or deployment,
`start` of a running one, `restart` of a stopped one ("start it instead") or of a
deployment with 0 replicas ("edit replicas") are conflicts. A pod that is not restarted
(`restart: never` or `on-failure`) shows how it ended: stopped, `Completed`, after exit
0, or failed, `Ended`, with its exit code; `restart` runs it again. `signal` skips paused
pods. A deployment's pods are started, stopped and rolled back through the deployment;
deleting one makes the deployment start another. Pausing a deployment during an update
holds the update's deadline (no rollback while paused, old pods are kept), and a revision
replaced by a newer one before it finished is marked `replaced`. Stopping a job by hand
also drops the scheduled run waiting behind it.

`pause` freezes every process of the pods where it is (their checks wait meanwhile) until
`resume`; `signal` sends a signal to the program, such as `SIGHUP` for a reload. Neither
changes a field: a paused pod stays paused until it is resumed or replaced. Changing
`memoryMb` or `cpus` gives the running pods their new limits without replacing them.
Pausing and changing limits on a running pod need the server's own cgroups (capivaraflow
installed as a service); without them the action says so.

**Sleeping when idle.** `sleepAfterMin: 30` on a deployment lets it sleep: after that many
minutes with no connection it goes to no copies (state *idle*, "asleep"), and the next
connection that comes for it makes the copies again and waits for one to be ready (up
to 90 seconds). It frees memory and CPU for what is in use; the price is the first
answer after a quiet time, which takes as long as the program takes to start.

- What counts as use: connections that pass through capivaraflow (a route, a step, an
  app, a forwarded or published port, the assistant's `request`). Containers that talk
  to each other directly are not seen, so **a database other containers use should not
  sleep**; a site, an API behind a route or a tool opened now and then are the cases.
- An open connection keeps it awake. A copy still starting or an update under way does
  not count as quiet time. `stopped: true` is a stop, not sleep: nothing wakes it.
- The events *Asleep* and *Woken* are in its history; a route to a sleeping deployment
  stays *ready*, and its services read *idle* ("asleep: a connection wakes it"), not as
  if nothing answered.
- Connections wait only while it is being woken. One that is simply not running (a
  wrong image, a crash loop) answers with an error at once, like any deployment.
- **An update wakes it**: a new image or setting starts the copies so the new
  definition is proven (and rolled back if it fails), then it sleeps again once quiet.
  A rollback keeps the `sleepAfterMin` the deployment has now, as it keeps `replicas`.
- After a restart of the server a deployment that was asleep stays asleep; nothing is
  started until somebody reaches it.

**Memory without a limit.** A container that sets no `memoryMb` may still not take the
whole machine: the server gives it a default limit (`containers.default_memory_mb`:
`auto`, the machine's memory less a reserve for the server of 15% and at least 512 MB;
`off`; or megabytes), so a program that leaks is stopped and restarted alone instead of
taking the server down with it. It may use as much swap again. Its own `memoryMb` always
wins, and then it uses no swap.

`capi infra` keeps what concerns all of them: `status` (every kind counted by state, and
what does not work), `events`, `top` (CPU and memory), `containers` (every container,
workflow steps' included) and `orphans` (what workflows let go).

## Edit and apply never fight

An edit and an apply merge the same way (a JSON merge patch, `resource.Merge`):

- fields not mentioned keep their value, so a file without `replicas` leaves the
  replicas someone set with `edit` alone, and applying the same file twice changes
  nothing;
- `null` removes a field (back to its default);
- a label with an empty value is removed;
- a secret's `data` is merged key by key: a key set to `null` is removed, the others stay.

Secret values are write-only: `show`, `get`, `export`, MCP and the assistant show the
keys, never the values, and a diff shows a changed value as `(hidden)`.

## Reaching a pod from your machine, and testing from inside

- `capi infra deployment port-forward api 8080` (or `9000:8080`) opens a local port that
  reaches the deployment's port through an authenticated tunnel (the same rights as
  editing it). Each connection goes to a ready pod; it works for pods and services too.
- `capi infra deployment request api --path /health` sends an HTTP request to it from inside
  the workspace's network and shows the answer: the way to test a service that has no
  route yet, and what the assistant uses to check its own work.
- `capi infra route check api --path /` sends a request through the route as a visitor would.
  For a route to an app it answers what someone who is not signed in gets: 200 for a public
  app, 401 (with what to change) for one that asks visitors to sign in.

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
| `POST /infra/{kind}/actions/{action}` | an action of the whole kind (image `prune`) |
| `GET .../logs`, `POST .../exec`, `GET .../shell`, `GET .../port-forward` | streams and tunnels (WebSockets for shell and port-forward) |
| `GET /infra/events`, `GET /infra/usage` | event history; CPU and memory |
| `GET /infra/orphans` | what workflows let go that nobody has taken |
| `GET /infra/summary` | the overview: every kind counted by state (`ok`, `busy`, `bad`, `off`), the containers, and what failed with its reason (a deployment's pods left out) |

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

One list per kind (from `/infra/kinds`) plus *Containers*, each at its own address
(`/infra/deployment`, `/infra/route`…) and with its *New* button. `/infra` itself is the
overview: a card per kind, grouped as in the menu, with how many there are and how they
are doing (for what runs, ready, starting, failed and stopped; for volumes, secrets,
configs and the like, only what is wrong), each opening its list; anything that failed is
listed first, each opening its own page. A menu groups them by what they are for: *Workloads* (deployments, pods, jobs,
containers), *Networking* (services, routes, domains, firewalls, addresses lists, networks), *Storage and settings*
(volumes, secrets, configs) and *Images* (images, builds), each with its icon; it is a
column beside the list on a wide screen, with *Overview* at the top, and one list to pick from on a phone.
Each row has a menu: *Edit*, the kind's actions, *Copy name*, *Delete*.

Creating and editing open a large centered window (the whole screen on a phone). Its
tabs are the kind's sections, which the catalog gives each field (`section`: general,
run, storage, network, helpers, health, limits, rollout, runs), with the fields side by side and
an editor fit for each type (switches, choices, lists, key and value rows, YAML for
nested fields). The *YAML* tab is the same resource as a file; switching tabs carries
the changes across. *Review changes* runs a dry run and shows each field with its value
now and after, before anything is saved.

A resource's name opens its own page (`/infra/<kind>/<name>`):

- its state and the reason, with *Edit*, *Logs*, *Terminal*, *Test from inside* and the
  same menu as its row;
- the way in from outside: the routes to its service, the service, the deployment (or
  lone pod) and its pods, each a link, the current one marked;
- *Details* (the fields by section), *Events*, *Versions* (a deployment's versions, who
  made each and from where, what changed, its fields, and *Go back to this one*) and
  *YAML*.

The `revisions` action returns the versions in this form, so `capi infra deployment revisions`
shows the same thing: `number`, `current`, `createdAt`, `source`, `by` (the person's
name), `changes`, `restoredFrom`, `state`, `reason` and `spec` (the fields as in the
file).

## The way in: routes, domains and the access log

Every request from outside comes in through a route; nothing a pod runs opens a port of
the server.

**Addresses.** A route's `host` is a name (`api.example.com`), a wildcard that covers one
level (`*.example.com` takes `shop.example.com`, not `a.shop.example.com`, nor
`example.com` itself), or a name under `localhost` (`api.localhost`), which browsers send
to the machine they run on without any setup: handy on your own computer. An exact name
wins over a wildcard. `path` narrows a route to a part of the address (`/api`), and
`stripPath` removes it before the request goes on.

A wildcard needs a certificate that covers it (`tls.cert_file`, or the DNS name of
`https_dns`); with automatic certificates alone it answers only over HTTP, and its
status says why. `.localhost` routes are served over HTTP.

**Domains.** A domain belongs to one workspace. The first route saved under a domain
claims it for its workspace: the registrable part of the name (`shop.example.com`
claims `example.com`). From then on no other workspace can use that domain or any name
under it. Under capivaraflow's own domain (the panel's), and under `localhost`, only the
exact name is claimed, so several workspaces share them name by name; nobody can claim
the panel's address itself, a public suffix (`com`, `github.io`) or an address of the
server. `capi infra domain create example.com` claims a domain before any route uses it;
`capi infra domain list` shows each domain with the number of routes under it; a domain its
routes still use cannot be deleted. The system workspace may use any name.

**Services of your own.** A service with `match` (labels) reaches every deployment and
pod with those labels; its `ports` say which ports it answers on (`{port: 80,
targetPort: 8080}` reaches another port of the pods). Connections go to the pods that
are ready, more often to the workload with more ready pods, and to another one when a
connection fails. A deployment's own service keeps its name and `selector`; it cannot
be created, edited or deleted by hand. Pods reach a service of your own by its name
once they are started after the service exists (a pod started before it is replaced on
its next change).

```yaml
kind: service
name: web
match: {app: web}       # web-v1 and web-v2 both carry app=web
ports: [80]
```

**Sharing traffic.** A route sends a share of its requests to each service of a `split`:
`to: {split: [{service: web-v1, port: 80, weight: 9}, {service: web-v2, port: 80, weight: 1}]}`
sends about one request in ten to `web-v2`. From 2 to 10 services, weights from 0 to 1000
(a weight of 0 sends nothing, to turn a version off without removing it).

**The access log.** Every request that comes in through a route is recorded: when, the
method, host and path (without the query), the answer's status, how long it took, how many
bytes went out, the visitor's address (from `X-Forwarded-For` only when the connection
comes from one of `trusted_proxies`), whether it came over HTTPS, the browser, and which
service answered. Requests are written in batches every few seconds; under a flood the
log drops requests rather than slowing visitors down. They are kept for
`routes.access_log_days` (14 by default) and deleted with their route.

```
capi infra route logs shop --since 1h --status 5xx --path /api
capi infra route usage --since 7d     # requests, errors, bytes and time of each route
```

The same are the route actions `logs` and `usage` in the REST API
(`POST /infra/route/shop/actions/logs`, `POST /infra/route/actions/usage`), in MCP (`infra_action`), and
the **Access** tab of the route's page.

**TCP routes.** A database or another program that does not speak HTTP is reached
through a route with `protocol: tcp`: a port of the server whose connections go whole to
a service's port.

```yaml
kind: route
name: db
protocol: tcp
listenPort: 30432               # the port of the server people connect to
to: {service: postgres, port: 5432}
```

The port must be in `routes.tcp_ports` (`30000-30999` by default; empty turns tcp routes
off) and no other route's; the system's own firewall, if there is one, may still need to let it in. `routes.tcp_host`
chooses the address the ports listen on (every address by default). Each connection is
in the access log as method `TCP`, with the bytes both ways and how long it lasted
(status 502 when the service could not be reached). `check` connects to the service the
way the route does, and the route's status says when its port could not be opened.

## Who may come in: firewalls and addresses lists

Routes decide *what* is reachable; a **firewall** decides *who* may reach it. Nothing
about it is fixed in the server: it is a resource of the workspace, like the route it
guards, and the addresses it names are lists that keep themselves current.

```yaml
kind: addresses
name: office
cidrs: [203.0.113.7, 10.0.0.0/8]        # typed in
hostnames: [home.example.org]           # an address that changes, at a dynamic DNS name
---
kind: addresses
name: edge
urls: [https://proxy.example.net/ranges.txt]   # a provider's own list, one range per line
refreshMin: 1440
---
kind: firewall
name: staff
routes: [admin]          # empty: every route of the workspace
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
- **How a request is judged.** Every firewall of the workspace that covers the route
  must let it pass: it came `through` (when set), the visitor is not in `deny`, and is
  in `allow` (when set). A refused request gets a plain `403` and never reaches the
  application; a refused tcp connection is closed. Both are in the route's access log
  (status 403).
- **Observe first.** `mode: observe` refuses nothing and counts what it would refuse.
  The firewall's status shows the counts and the newest refusals (address, route,
  why), so a rule can be watched on real traffic before it is switched to `enforce`.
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
  answers for the routes, not in the system's packet filter: it needs no root and
  leaves rules kept there (ufw, nftables) alone. Ports already follow the resources: a
  port is open only while a tcp route holds it.
- A list in use cannot be deleted; a firewall naming a list or a route that does not
  exist is refused when it is saved. A route deleted later leaves the firewall *failed*
  ("MissingRoutes") until the route is back or taken out of `routes`. Workspaces never
  see each other's lists or rules.
- **When the rules cannot be read.** If the server starts and cannot read its firewalls,
  every route is refused (and the log says so) until they are read, tried again every
  few seconds: routes are never served without their firewalls. The panel is not a route.
- A route's own *check* action is not a visit: no firewall is asked and nothing is counted.

## Infrastructure a workflow owns

A resource is **unmanaged** when it is created directly (the page, `capi`, a YAML file,
MCP): you change it however you like. It is **managed** when a workflow owns it: a step
of the workflow declares it, and from then on it changes only through that workflow.

- **Steps.** `infra.<kind>` (pod, deployment, service, route, job, volume, secret,
  config, network) holds the resource's YAML without its `kind`. Publishing the workflow
  checks every declaration first, then creates or updates them; the publish dialog shows
  the plan before (`POST /workflows/{id}/infra/plan`). Removing the step and publishing
  deletes the resource, except volumes and secrets: their data is never deleted with a
  workflow, so they are kept with **no owner**. A disabled step declares nothing.
- **Refused by hand.** Editing or deleting a managed resource anywhere else is refused,
  naming the workflow; operating it is not (logs, terminal, restart, port-forward). A
  managed secret's values can still be set by hand: they are never in a workflow.
- **attach / detach.** `capi infra config attach cfg --workflow Shop` hands an existing resource
  to a workflow: its draft gets a step with the current configuration (publish to make it
  the workflow's). `capi infra config detach cfg` takes it back: it keeps running, unmanaged, and
  its step leaves the draft. Both are actions of every kind above, in the page's menu,
  REST, MCP (`infra_action`) and the assistant.
- **Deleting the workflow** asks what to do with what it manages: keep it (no owner) or
  delete it (volumes and secrets are kept all the same). `DELETE /workflows/{id}` answers
  409 with the list until `?resources=keep|delete` is given; `capi workflow delete NAME
  --resources keep|delete`; MCP `delete_workflow` with `resources`.
- **No owner.** `capi infra orphans`, `GET /infra/orphans` and the Infrastructure page
  list what workflows let go; changing one by hand or attaching it ends that.
- `infra.action` does an action during a run: after `image.build`, restart the deployment
  that runs the tag.

A workflow can declare only what it may own: a resource made by hand must be attached
first, another workflow's is refused, and a deployment's own service comes with it.
Images, builds, domains, firewalls and addresses lists are not declared by workflows.

## Asking for what you want: intent steps

The kinds say *how* something runs. Most of the time a person (or the assistant) wants
to say *what*: an API, a database, a site, a task every night. The **intent steps** are
that layer: a few plain settings, and the step declares the resources that do it, named
after it, with the defaults one would otherwise have to know (`resource/intent.go`).

| Step | Settings | It declares |
|---|---|---|
| `run.api` *Run an API* | `name`, `image`, `port` (8080), `domain`, `copies` (1), `env`, `health`, `memoryMb` (256) | a deployment `name` (with its service) and, with a domain, a route `name` to it |
| `run.site` *Run a site* | `name`, `image`, `domain`, `port` (80), `copies` (1), `env`, `health` (`/`), `memoryMb` (128) | a deployment `name` and a route `name` at the domain |
| `run.database` *Run a database* | `name`, `engine` (postgres, mysql, mariadb, redis), `version`, `sizeMb` (2048), `memoryMb` (512) | a volume `name-data`, a secret `name` with a generated `password` (not for redis), and a deployment `name` (one copy, replaced rather than doubled on an update); the volume sits where the engine keeps its files (for postgres, `/var/lib/postgresql/data` up to 17 and `/var/lib/postgresql` from 18 on) |
| `run.task` *Run a scheduled task* | `name`, `image`, `command` (a shell line), `schedule` (cron), `env`, `timeoutMin` (30) | a job `name` |

```yaml
workflow: Shop
steps:
  - name: Orders database
    type: run.database
    with: {name: orders, engine: postgres}
  - name: Shop API
    type: run.api
    with:
      name: shop
      image: local/shop
      domain: shop.example.com
      env:
        DB_HOST: orders
        DB_PASSWORD: {secret: orders, key: password}
```

- They are steps like `infra.<kind>`: publishing the workflow shows the plan, then makes
  the resources, which are managed by the workflow and show on the Infrastructure page
  as any other. Removing the step and publishing removes what runs; the volume and the
  secret stay, with no owner.
- A database's password is never written anywhere: the secret has `generate: [password]`
  (below), and whatever needs it reads `{secret: NAME, key: password}`.
- In a run the step passes on how to reach what it runs: `host` (the name other
  containers use), `port`, `url` when it has a domain, `secret` (`{name, key}`: where the
  password is), `volume`, and the state.
- What the settings do not cover (helpers, several ports, files) is done with the
  `infra.<kind>` steps instead; two steps never declare the same resource. One piece of
  an intent cannot be detached while its step stays.

**Generated keys.** A secret may name keys that get a random value (32 letters and
digits) while they have none:

```yaml
kind: secret
name: orders
generate: [password]
```

A value somebody sets is kept; removing it (`data: {password: null}`) makes a new one;
`generate: null` stops that.

## Autodeploy

In the manifests folder, files whose documents start with `kind:` are applied in one go,
after tables and before workflows and apps (`internal/autodeploy`).

## Docker on other machines

The `docker.*` workflow steps (Docker host: container, command, image, network, volume)
talk to the Docker of another machine through a Docker host connection. They are apart
from this model: what they make is not a pod, a volume or a network of the workspace,
and it is not shown on the Infrastructure page.

## What is next

See [roadmap.md](roadmap.md) for the rest of the plan.
