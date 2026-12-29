# Files and secrets

Keep the files of a program when it is updated, and give it passwords that are never shown again. This page also covers settings that anyone may read, copying files in and out, and what the backup of the server takes.

## A program with files, a password and settings

At each update a container is replaced by a new one, and what it wrote inside is lost. What has to stay goes to a volume, which is a folder the server keeps. A password goes to a secret, and a settings file to a config.

Make the secret with a command, so that the password never sits in a file you keep with your code. Here it is read from `password.txt`, and `--generate` makes a second value that nobody has to choose:

```bash
capi secret create shop-mail --data password="$(cat password.txt)" --generate session
```

The rest fits in a file:

```yaml
kind: volume
name: shop-files
sizeMb: 2048
---
kind: config
name: shop-settings
data:
  shop.ini: |
    currency = BRL
    closed = sunday
---
kind: container
name: shop
image: ghcr.io/harbor-coffee/shop:1.4
port: 8080
volumes:
  - shop-files:/app/uploads
env:
  MAIL_PASSWORD: {secret: shop-mail, key: password}
  SESSION_KEY: {secret: shop-mail, key: session}
files:
  - {path: /app/shop.ini, config: shop-settings, key: shop.ini}
```

Save it as `shop.yaml` and run `capi apply -f shop.yaml`. When `capi container show shop` says `works`, the program has its folder, two variables and a file.

On the screen, **Infrastructure** has a page for **Volumes**, one for **Secrets** and one for **Configs**. In the window of a container, the volumes are in **Storage**, and the variables and files in **Run**.

## Volumes: folders that stay

In the `volumes` of a container or a job, each line says which volume appears where:

| Line | What it does |
|---|---|
| `shop-files:/app/uploads` | Puts the volume `shop-files` there. It has to exist |
| `shop-files:/app/uploads:ro` | The same, and the program can only read it |
| `/app/uploads` | Makes a volume for this container, called `shop-uploads`. Not for jobs |

All the copies of a container see the same files, and two containers may use the same volume. A database needs one that nothing else writes to.

`sizeMb` is the most a volume may hold. For one made with its container, write `diskMb` in the container. When a volume goes over, the programs that write to it stop, and start again when it fits. Without a size, the limit is the server's disk.

### When the program does not run as root

A new volume is empty and belongs to `root`, so a program that runs as another user cannot write in it. Give it the folder with a helper, a small container that runs before the program:

```yaml part
user: "1000"
volumes: ["shop-files:/app/uploads"]
helpers:
  - name: owner
    image: alpine:3.20
    command: [chown, "1000", /files]
    volumes: ["shop-files:/files"]
    once: true
```

### Copy files in and out

```bash
capi volume cp ./menu.pdf shop-files:
capi volume cp ./photos shop-files:
capi volume cp shop-files:photos ./photos-copy
capi volume file list shop-files photos
```

The first two put a file and a folder in the volume, and make the volume when there is none with that name. The third brings the folder to your computer, and the last lists what is in it. As with `cp -r`, a folder goes inside the destination when that already exists. Each file may have up to 512 MB, unless the [settings of the server](configure.md#limits) say otherwise.

On a server set to run programs on Docker, `capi volume cp` does not work and sizes are not enforced.

On the screen, open the volume and choose **Actions** → **Files**. There you can **Upload**, **Download** and **Delete**.

### Delete one

Deleting a container keeps its volumes, so you can make it again and find the files. To remove a volume, use `capi volume delete shop-files`. It is refused while a container or a job uses it.

> [!WARNING]
> Deleting a volume erases its files, and nothing brings them back except a backup.

## Secrets: passwords that never show

A secret holds names, called keys, each with a value. The values are encrypted, and after you save them neither the screen nor `capi` shows them again. The programs that use them receive them, so an editor of the workspace who opens a terminal in the program can read them there.

A key can also arrive as a file. With `{path: mail-password, secret: shop-mail, key: password}` in `files`, the program reads `/run/secrets/mail-password`.

| To | Command |
|---|---|
| Change a value | `capi secret edit shop-mail --data password="$(cat password.txt)"` |
| Give a generated key a new value | `capi secret edit shop-mail --set data.session=null` |
| See its keys and who uses it | `capi secret show shop-mail` |
| Delete it, when nothing uses it | `capi secret delete shop-mail` |

On the screen, the secret's page lists its keys, and **Edit** changes their values. A key you leave out keeps its value. When a value changes, the containers that read it are replaced, as in an update, and a job reads it in its next run.

Only the owner and the admins of the workspace make and change secrets, or give one to a program that did not read it before. See [what each role may do](invite-people.md#what-each-role-may-do).

> [!NOTE]
> A database takes its password from the secret only when it is made. To change it later, change it in the database first and then in the secret. Otherwise the programs that use the database can no longer enter.

## Configs: settings anyone may read

A config works like a secret, and everybody in the workspace can read its values. It suits a settings file, or values that several programs share.

```bash
capi infra config create shop-settings --data shop.ini="$(cat shop.ini)"
```

A small file that only one container needs can be written in the container itself, with `{path: /app/shop.ini, content: "currency = BRL"}` in `files`. A secret or a config holds up to 100 keys and 1 MB.

## What the backup takes

The [backup of the server](backups.md) has the files of volumes, the configs, and the secrets, still encrypted. It does not have what a program writes outside a volume. For a database, also [make a copy every night](jobs.md#copy-a-database-every-night).

## When it is refused

| What you see | What to do |
|---|---|
| `there is no volume "shop-files"` | Create it, or put it in the same file |
| `there is no secret named "shop-mail" in this workspace` | Check the name and the [workspace you are in](workspaces.md) |
| `secret "shop-mail" has no key "pasword"` | `capi secret show shop-mail` lists its keys |
| `needs the permission to manage secrets` | Ask the owner or an admin of the workspace to save that change |
| `is used by container/shop` | Take it out of that container first, then delete it |
| **A volume is full** | Delete files, or `capi volume edit shop-files --size-mb 4096` |
