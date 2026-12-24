# Containers: the design

Not built yet. This is the shape agreed for the next version of the infrastructure; what
exists today is in [infrastructure.md](infrastructure.md).

**The aim:** as simple to use as docker or podman, as looked after as Kubernetes. A person
who knows nothing of infrastructure fills in one form; when something breaks, an analyst
sees the whole path and where it stops.

## What people work with

| Kind | What it is |
|---|---|
| `container` | a program kept running, in one or more copies |
| `job` | a program that runs to the end: when asked, on a schedule, from a workflow |
| `volume` | files that outlive the containers |
| `secret` | passwords and keys |
| `domain` | an address on the internet: where it leads and who may come in |

Everything else is *advanced*: `network`, `firewall`, `addresses`, `config`, `image`,
`build`, and a `service` of one's own. The kinds `pod` and `deployment` go: both are a
container. The kind `route` goes: what it said is said by the domain.

**Each thing knows only its own part.** A request goes this way:

```
domain  ->  firewall: may they come in?  ->  service  ->  app or container
```

A container runs a program and knows nothing of the internet: a database has no field for
a domain to be left empty. A domain says where it leads. The service is what it leads to:
the server makes one for every container, and it hands the request to a copy that works.

A container carries what it usually needs:

- `copies` (1): how many run at once.
- `port`: where the program listens. Others reach it at `NAME:PORT`; empty: what the image
  declares, when it declares one.
- `publish`: a port of the server that leads to it, for programs outside that are not a
  browser. Empty: none.
- `volumes`: files to keep, `NAME:/path`, or `{path, sizeMb}` for one of its own.
- `template`: a ready structure that fills in the fields (below).

The service this makes belongs to the container: shown inside it, changed and deleted
with it. With no domain leading to it and nothing published, a container is
private.

A domain has:

- `to`: a container or an app by name, or a path for each (`{/: site, /api: api}`). When
  a container and an app have the same name: `container/site`, `app/site`.
- `allow`, `deny`: lists of addresses; empty: everyone. Longer rules, or one rule for many
  domains, are a `firewall`.
- `tls`: `auto` by default.

A domain with no `to` is one kept for later: it belongs to the workspace and shows as
"leads nowhere yet". Every name with a place of its own to lead to is a domain of its own,
`*.example.com` included, which answers for the names that have none; the exact name wins.

Deleting a container a domain leads to is allowed after a warning that names the domain;
the domain stays and says that what it leads to is gone.

## Five cases, today and then

**1. A site.** Today a deployment and a route.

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

**2. A PostgreSQL.** Today a volume, a secret and a deployment.

```yaml
kind: container
name: db
template: postgres
diskMb: 2048
```

**3. WordPress and its database.** Today two deployments, two volumes, a secret and a
route.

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

`with` answers what a template asks for: here, which container is its database. The
template says which host, name and secret go in which variable. Without a template the
variables are written out: `DB_PASSWORD: {secret: db, key: password}`.

**4. An API in three copies.**

```yaml
kind: container
name: api
image: example.com/api:1.4
port: 8080
copies: 3
health: /health
---
kind: domain
name: api.example.com
to: api
```

`health: /health` is short for a readiness check on the container's port; the long form
stays.

**5. One domain, two containers.** The same kind, with a path for each.

```yaml
kind: domain
name: shop.example.com
to:
  /: site
  /api: api
```

## Templates

Files outside the binary, in a signed list, as the modules are. A template only fills in:
the container keeps its own fields and does not change when the template does. What it
fills in is shown before anything is made, the image first. Each says: the image and its
versions, the port, the folders to keep, the secrets to make, what it asks for (`with`),
and which secret and user open it, so that a query step can use a database by its name.

## Workflows

- One step, *Container*, with the same fields. `run.api`, `run.site` and `run.database`
  become this step with a template; `run.task` becomes the job step.
- Taking the step out **never deletes** the container: it keeps running with no owner. The
  publish says so and offers to turn it off.
- A container turned off takes no memory or processor; its volumes stay. Deleting it is
  always asked for, and deleting its volume is a request of its own.
- One workflow owns a container; any other uses it by name.

## When something breaks

`show` follows the path a visitor takes and stops where it breaks:

```
site    NOT WORKING    0 of 2 copies

  Domain     shop.example.com        ok
  HTTPS      valid until 12 March    ok
  Firewall   open to everyone        ok
  Copies     0 of 2                  FAILED

Reason:    the program ended with "connection refused db:5432"
Cause:     the container "db" is turned off
To solve:  capi container start db
```

A cause is named only when the server can see it: a container it needs turned off, a full
volume, no memory left, an image that does not exist, a port nobody listens on. Otherwise
the last lines the program wrote are shown, and no cause is guessed. The panel shows the
same with a button for what solves it.

## Commands

`capi domain create shop.example.com --to site`, and list, show, edit and delete.
`capi container run|list|show|edit|delete|logs|shell|exec|cp|start|stop|restart|rollback`,
and the same for `capi job`, `capi volume` and `capi secret`. The advanced kinds stay
under `capi infra KIND`.

## What is stored

What runs today is converted when the server is updated: a pod or a deployment becomes a
container of the same name, with its volumes, secrets, versions and routes. The
routes of a host become one domain with their paths, their firewalls kept. A domain that
was only kept, with no route, becomes one with no `to`.
Files that say `kind: deployment`, `pod` or `route` are refused with the new way to write
them.

## What the route did that a domain must not lose

- A path taken off before the request goes on, and traffic shared between versions: the
  long form of a path, `{to: api, stripPath: true}` and `{to: {api: 90, api-next: 10}}`.
- capivaraflow's own pages at a domain: `to: panel`.
- A port of the server passed to a container, for a program that is not a site: a field of
  the container, as docker's `-p`: `publish: 5432` (or `"15432:5432"`). Empty, the usual
  case: nothing outside reaches it. The firewall covers it too.
- The log of requests, the usage and the check: actions of the domain.
- Who owns a domain: as today, the first workspace to use it owns it and every name under
  it, and no other can use them.
- A step of a workflow may declare a domain, as it may a route today.
- A domain never says what receives the request underneath, so that can change without
  changing what people wrote.

## Building it

The engine, the loop that keeps copies running and the router stay as they are: what
changes is what people write and see. In this order, on one branch, released whole:

0. Done: the four parts apart (architecture.md, "The four parts"), with nothing changed for
   who uses them.
1. The kinds `container` (with `publish`) and `domain` (with `to` and `allow`) over what is
   stored today; `pod`, `deployment` and `route` go from the API.
2. The conversion of what is stored, tested with a copy of a server of the version before.
3. The commands, the MCP tools and the assistant.
4. The step of workflows, and leaving a container running when its step goes.
5. Templates: the folder, the signed list, `with`, and query steps that use a database by
   its name.
6. `show` with the path, the cause and what solves it.
7. The panel, on desktop and phone.
8. The documentation, the pictures and the examples.
