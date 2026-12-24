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

Everything else is *advanced*: `route`, `network`, `firewall`, `addresses`, `domain`,
`config`, `image`, `build`, and a `service` of one's own. The kinds `pod` and `deployment`
go: both are a container.

A container carries what it usually needs:

- `copies` (1): how many run at once.
- `port`: where the program listens. Others reach it at `NAME:PORT`; empty: what the image
  declares, when it declares one.
- `domain`: its address on the internet, with HTTPS. Empty: private.
- `volumes`: files to keep, `NAME:/path`, or `{path, sizeMb}` for one of its own.
- `template`: a ready structure that fills in the fields (below).

The route and the service this makes belong to the container: shown inside it, changed
and deleted with it.

## Five cases, today and then

**1. A site.** Today a deployment and a route.

```yaml
kind: container
name: site
image: example.com/shop:1.0
port: 80
domain: shop.example.com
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
domain: blog.example.com
with: {database: db}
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
domain: api.example.com
```

`health: /health` is short for a readiness check on the container's port; the long form
stays.

**5. One domain, two containers.** The domain belongs to no container alone, so it is a
route (advanced), as today. Neither container has a `domain`.

```yaml
kind: route
name: shop
host: shop.example.com
paths:
  /: site
  /api: api
```

A `domain` in a container that a route already uses is refused, and names the route.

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

`capi container run|list|show|edit|delete|logs|shell|exec|cp|start|stop|restart|rollback`,
and the same for `capi job`, `capi volume` and `capi secret`. The advanced kinds stay
under `capi infra KIND`.

## What is stored

What runs today is converted when the server is updated: a pod or a deployment becomes a
container of the same name, with its volumes, secrets, versions and routes. A route to a
whole domain that leads to one container becomes its `domain`; any other stays a route.
Files that say `kind: deployment` or `kind: pod` are refused with the new way to write
them.
