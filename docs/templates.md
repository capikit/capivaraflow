# Writing a template

A template is one YAML file that fills in what a new container leaves out, so that nobody
has to look up which folder a database keeps its files in or how its first password is
given. How to use one is in [infrastructure.md](infrastructure.md#templates).

Templates live in the folder `templates/` of the repository, outside the binary: servers
get them in the signed list of the official modules. A template only writes fields a
container has; it runs nothing and can do nothing a person could not write by hand.

```yaml
template: postgres                 # the name people write: template: postgres
title: PostgreSQL                  # shown on its card
help: a PostgreSQL database, with its files kept and a password made for it
brand: postgresql                  # the logo beside it
versions: ["17", "18", "16"]       # tags known to work, the usual one first
secret: [password]                 # keys made for it, in a secret named after the container
container:                         # the fields it fills in
  image: postgres:17
  port: 5432
  strategy: recreate               # one copy at a time writes its files
  memoryMb: 512
  volumes: [/var/lib/postgresql]
  env:
    POSTGRES_DB: ${name_}
    POSTGRES_PASSWORD: {secret: "${name}", key: password}
  health:
    readiness: {command: [pg_isready, -U, postgres]}
  login: {type: postgres, user: postgres, database: "${name_}", secret: "${name}", key: password}
```

| Part | What it is |
|---|---|
| `${name}`, `${name_}` | the container's name, and the same with `_` for `-` |
| `secret` | keys with a random value nobody has to see; one that exists already is used as it is, so a database made again opens its old files |
| `login` | how to open what it runs (`type`: postgres, mysql, redis or mongodb): with it, a workflow's step opens the container by its name, and another template can ask for it |
| `with` | what the template asks for, each with its `help` and the `login` types that answer it |

A site that needs a database asks for the container that is one, and reads from it what
goes in each variable (`host`, `port`, `user`, `database`, `secret`, `key`):

```yaml
with:
  database: {help: the container that is its MariaDB or MySQL database, login: [mysql]}
container:
  env:
    WORDPRESS_DB_HOST: "${database.host}:${database.port}"
    WORDPRESS_DB_PASSWORD: {secret: "${database.secret}", key: "${database.key}"}
```

Rules:

- `template`, `with`, `diskMb` and `publish` are for the person who uses it to say, never
  in a template. Say with a comment why a field is there when it is not obvious.
- Images are official ones, with a version (never `latest`), from a registry anyone can
  read, under a licence that lets people use them.
- Passwords are always made (`secret:`), never written.
- `help` and the `help` of `with` have their pt-BR and es texts in
  `internal/ui/web/src/lib/i18n/infra.json` (a test asks for them).
- Try it for real: the program starts, its files are still there after
  `capi container restart`, and a step or another container opens it.

After changing the folder run `make modules`, which notes the change in
`modules/versions.json`; servers have it once the owner signs the list
(`make sign-modules`, see [modules.md](modules.md)). To try one before that, a local list:
`go run ./scripts/modules dev DIR` writes the list and the settings that make a
development server read it.
