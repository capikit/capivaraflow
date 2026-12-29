# Run a program

Keep a program running on your server: one of your own, or a ready one such as a database. This page goes from a first example to updates without a stop, and to finding out what is wrong when something is.

## An app and its database

A program comes packed as an image: a file with the program and all it needs. A container is an image running on your server. capivaraflow starts it again when it ends, and when the server restarts.

Save this as `shop.yaml`, with your own image and domain:

```yaml
kind: container
name: shop-db
template: postgres
image: postgres:17
diskMb: 2048
---
kind: container
name: shop
image: ghcr.io/harbor-coffee/shop:1.4
port: 8080
copies: 2
health: /health
memoryMb: 256
env:
  DB_HOST: shop-db
  DB_NAME: shop_db
  DB_USER: postgres
  DB_PASSWORD: {secret: shop-db, key: password}
---
kind: domain
name: shop.example.com
to: shop
```

1. Run `capi diff -f shop.yaml`. It lists what would be made and changes nothing.
2. Run `capi apply -f shop.yaml`.
3. Run `capi container show shop`. When all is well, the first line says `works` and `2/2 ready`.

On the screen, open **Infrastructure** → **Containers** and choose **New container**. Pick an image or a ready program in **Start from**, fill in the tabs you need, then choose **Review changes** and **Create**.

The page of a container follows the way to it, from the address to each copy, and marks where it breaks:

![The page of the container shop: the address that leads to it and its two copies, all of them well](../../internal/ui/web/static/guide/en/container.webp)

For one container, a command is enough. This one waits until the program works, or says why it does not:

```bash
capi container run shop --image ghcr.io/harbor-coffee/shop:1.4 --port 8080
```

## Who reaches it

Containers of a workspace find each other by name, at `NAME:PORT`. That is why the app uses `shop-db` as the address of its database, on port 5432. Nobody else reaches a container until a [domain](domains.md) or a published port leads to it.

## The fields you use most

| Field | What it says | When left out |
|---|---|---|
| `image` | The program, from a registry or [built here](images.md) | A template gives it |
| `port` | Where the program listens | Read from the image, when it says exactly one port |
| `env` | Variables, typed or read from a secret | None |
| `volumes` | Folders kept when the container is replaced | Nothing is kept |
| `copies` | How many run at once | 1 |
| `health` | How to tell that a copy works | Its port answers |
| `memoryMb`, `cpus` | The most each copy may use (`cpus: 0.5` is half a core) | Almost all the server has |
| `command` | What to run instead of the image's command | The image's |

`capi explain container` lists all of them. [Files and secrets](volumes-and-secrets.md) shows how to keep data and give passwords.

## Ready programs

A template fills in what you leave out: the image, the port, the folders to keep, and a password in a secret with the container's name. From then on these are the container's own fields, and you change them like any other.

| Template | What it is |
|---|---|
| `postgres`, `mariadb`, `mysql` | Databases |
| `redis` | Values in memory and on disk, for caches and queues |
| `wordpress` | A site. It asks which MariaDB or MySQL container is its database |

```bash
capi container run blog-db --template mariadb
capi container run blog --template wordpress --with database=blog-db
```

## Say when a copy works

With `health: /health`, capivaraflow asks that path every 5 seconds. A copy receives visits once it answers well, and stops receiving them after three failures in a row. For more control, write the checks one by one:

```yaml part
health:
  startup: {path: /health, failureThreshold: 30}
  readiness: {path: /health}
  liveness: {path: /alive}
```

`startup` holds the other two until it passes once. `readiness` decides who receives visits. `liveness` starts a copy again when it fails.

## Change it without a stop

Change the file and apply it again, choose **Edit** on the container's page, or use a command. What you do not mention stays as it is.

```bash
capi container edit shop --image ghcr.io/harbor-coffee/shop:1.5
capi container edit shop --copies 3
```

New copies start first, and the old ones leave when the new ones are ready. A program that cannot run twice at once needs `strategy: recreate`, which stops the old copy before. The templates already have it.

If the new version keeps ending, or no copy is ready within 10 minutes, the last version that worked comes back by itself, with the image it ran. To go back by hand, open **Versions** on the container's page and choose **Go back to this one**, or use the commands. The last 10 versions are kept.

```bash
capi container revisions shop
capi container rollback shop --revision 3
```

## Everyday tasks

| To | Command | On its page |
|---|---|---|
| Follow what it writes | `capi container logs shop -f` | **Logs** |
| See what happened to it | `capi container events shop` | **Events** |
| Open a terminal in it | `capi container shell shop` | **Terminal** |
| Start it again | `capi container restart shop` | **Actions** → **Restart** |
| Turn it off | `capi container stop shop` | **Actions** → **Turn off** |
| Turn it on | `capi container start shop` | **Actions** → **Turn on** |
| Delete it | `capi container delete shop` | **Actions** → **Delete** |
| Use its port on your computer | `capi container port-forward shop-db 5432` | Only with `capi` |

Restart, stop and start take several names at once: `capi container stop shop shop-db`. If one of them fails, the others are done all the same.

Deleting a container keeps its volumes and secrets.

## Less common needs

- **Published port**, `publish: "30432:5432"`: a port of the server that leads to the container, for programs that are not a browser. The server accepts ports 30000 to 30999, unless its settings say otherwise. Anyone may try it, so limit it with a [firewall](firewall.md).
- **Sleep when idle (min)**, `sleepAfterMin: 30`: after 30 minutes without a visit it stops and frees its memory. The next visit wakes it and waits. Containers that talk to each other do not count as visits, so do not use it on a database.
- **Helpers**, `helpers`: up to four small containers beside the main one, which share its `localhost`. With `once: true`, a helper runs before the program and has to end well, for example to prepare data.
- **Registry login**, `registry`: a private image needs a connection of the type `Container registry`, made in **Connections**. It is used by itself. Fill in this field only to choose between two.

## When it does not work

`capi container show shop` follows the path of a visitor and stops where it breaks. The container's page shows the same in **The path to it**, with a button for what solves it.

```text
shop    NOT WORKING    0/2 ready

  Domain     shop.example.com        ok
  HTTPS      valid until 2027-03-12  ok
  Firewall   open to everyone        ok
  Copies     shop: 0 of 2            FAILED

Reason:    the program ended (exit code 1): connection refused shop-db:5432
Cause:     the container shop-db, which it uses, is turned off
To solve:  capi container start shop-db
```

It names a cause only when the server can see one: a container it needs is off, a volume is full, the memory ran out, the image does not exist, a secret is missing, or the program listens on another port. Otherwise it shows the last lines the program wrote.

During an update the path is that of the version that answers. If the new one has a problem, it is told below, under **The new version does not work yet. The one before goes on answering.**

A container marked **Went back to an earlier version** works, with the version before the update. The same page says why the new one was refused.
