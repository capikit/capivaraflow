# Settings of the server

capivaraflow works without touching any setting. This page shows where the settings are, how to change one safely and which ones people change most.

## Change a setting

The settings are in one file, `/opt/capivaraflow/config.yaml`. Every setting is already there, with a line that explains it. This example keeps the history of runs for 90 days, instead of 30:

```yaml config
exec:
  retention_days: 90
```

1. On the server, open the file with `sudo nano /opt/capivaraflow/config.yaml`.
2. Find the setting and change its value. Do not write the same setting twice: the server does not start with a repeated one.
3. Save the file and run `sudo capi local config validate`. It ends with `ok`, or names the line that is wrong.
4. Run `sudo capi local restart`. It waits up to 10 minutes for running workflows to finish.
5. Run `capi local status`. The last line says `answering at` and the address.

> [!NOTE]
> After you change an address, a port or `acme`, run `sudo capi local install` instead of the restart. It opens the new ports and closes the old ones. Add `--public-ports` the first time you use ports 80 and 443.

## Where a setting can come from

There are four ways to give a setting. When two of them disagree, the one higher in this table wins:

| Way | Example |
|---|---|
| Option of the command | `capi local run --port 8000` |
| Variable of the environment | `CAPIVARAFLOW_PORT=8000` |
| The file | `port: "8000"` |
| The default | `7731` |

To get the name of the variable, write the setting in capital letters, with `CAPIVARAFLOW_` before it and `_` in place of each dot. `exec.timeout` becomes `CAPIVARAFLOW_EXEC_TIMEOUT`. Separate the values of a list with commas.

On an installed server the variables go in `/opt/capivaraflow/capivaraflow.env`, one on each line. Keep there what is secret, such as the password of a database:

```text
CAPIVARAFLOW_DB_DSN=postgres://capivaraflow:PASSWORD@db.example.com:5432/capivaraflow
```

## See the settings

| To | Type |
|---|---|
| See every setting, with its explanation and default | `capi local config example` |
| See the ones in effect | `sudo capi local config show` |
| Check the file | `sudo capi local config validate` |

`show` hides the secrets. It does not know about `capivaraflow.env`, which only the service reads.

## Addresses and HTTPS

[Install it](install.md#give-it-an-address-with-https) shows how to use these, step by step.

| Setting | Default | What it changes |
|---|---|---|
| `address` | `127.0.0.1` | Who reaches the panel's own port: only this machine. `0.0.0.0` is every network the server is on |
| `port` | `7731` | The panel's own port |
| `public_host` | empty | The domain of the panel, read the first time only. It is also used in links that capivaraflow sends |
| `acme.enabled` | `false` | Certificates for all your domains, on ports 80 and 443 |
| `acme.email` | empty | Where Let's Encrypt can write to you |
| `tls.cert_file`, `tls.key_file` | empty | A certificate of your own for the panel's port. A renewed file is read within a minute |
| `trusted_proxies` | none | Web servers in front of capivaraflow whose word counts about a visitor's address |
| `secure_cookies` | `false` | `true` when a web server in front does the HTTPS |
| `routes.tcp_ports` | `30000-30999` | Ports that programs may publish |

> [!WARNING]
> With `address: 0.0.0.0` on a server open to the internet, anyone reaches the page where you sign in, and passwords travel without encryption. Use a domain with HTTPS instead.

The service cannot read files under `/home` or `/root`. Keep a certificate of your own somewhere else, such as `/etc/ssl/capivaraflow`, and let the user `capivaraflow` read it.

After the first start, the panel keeps its domain in the workspace **System**, and `public_host` no longer counts. See [how to change it](domains.md#change-the-address-of-the-panel).

## Database

capivaraflow keeps its data in a file of its own, with SQLite, and you do not have to look after it. You can use a PostgreSQL or MySQL server of yours instead. Choose before you create the first account, because nothing moves the data from one to the other.

| Setting | Default | What to write |
|---|---|---|
| `db.driver` | `sqlite` | `sqlite`, `postgres` or `mysql` |
| `db.dsn` | empty | `postgres://USER:PASSWORD@HOST:5432/NAME` or `USER:PASSWORD@tcp(HOST:3306)/NAME?parseTime=true` |

The rows of your [tables](tables.md) stay in files on the server in any case.

## Limits

| Setting | Default | What it limits |
|---|---|---|
| `workers` | `8` | How many runs go on at the same time. The others wait their turn |
| `exec.timeout` | `30m` | How long one run may take |
| `exec.retention_days` | `30` | Days the history of runs is kept |
| `exec.drain_timeout` | `10m` | How long a restart waits for what is running |
| `roles.worker_memory_mb` | `1024` | Memory, in MB, of the steps that transform data and run JavaScript |
| `containers.default_memory_mb` | `auto` | Memory of a program with no limit of its own. `auto` is all the machine has, less a reserve |
| `containers.volume_upload_max_mb` | `512` | Largest file sent to a volume, in MB |
| `containers.image_gc_high` | `85` | How full the disk gets, in percent, before unused images are deleted |

In `workers`, `exec.timeout` and `exec.retention_days`, 0 means the default. It does not remove the limit.

## What may connect to your network

Steps, programs and the assistant reach the internet. They do not reach the server itself nor the private network around it, so a mistake in a workflow does not touch your other machines. To let them use a database or a model on your network, name it:

```yaml config
outbound:
  allow: [192.168.1.20]
```

| Setting | Default | What it opens |
|---|---|---|
| `outbound.allow` | none | The addresses, ranges such as `192.168.1.0/24` or names you list |
| `outbound.allow_private` | `false` | With `true`, the whole private network |

When something is refused, the message of the step says `is blocked` and names the address to list.

## Backups, updates and integrations

| Setting | Default | What it changes |
|---|---|---|
| `backup.schedule` | `0 3 * * *` | When [backups](backups.md) are made: every day at 03:00 |
| `backup.keep` | `7` | How many are kept |
| `backup.dir` | in the data folder | Where they are kept. Another disk is safer |
| `update.check` | `true` | Whether the server looks for [new versions](update.md) |
| `update.auto` | `notify` | `auto` installs them at the time in `update.auto_at` |
| `modules.source` | the official list | Where the official [integrations](integrations.md) come from |

What an administrator chooses in **Settings** → **Server** wins over the file for the time and number of backups and for automatic updates. The file only says how a new server starts.

## Legal texts and the rest

| Setting | Default | What it changes |
|---|---|---|
| `legal.operator` | empty | Who runs this server, shown in its terms of use and privacy notice |
| `legal.contact` | empty | Where people write about their data: an e-mail address or a page |
| `routes.access_log_days` | `14` | Days the visits to your domains are recorded |
| `mcp.enabled` | `true` | Whether outside [AI agents](mcp.md) may connect |
| `allowed_env` | none | Variables of the server that workflows may read |
| `log.level` | `info` | `debug` writes more in the log |

Fill in the two legal ones when other people have accounts. The texts are at `/legal/terms` and `/legal/privacy` on your server.

## What is not in the file

There is no setting for sending mail, because the server sends none by itself. An invitation is a link that you send, and a workflow sends e-mail through a [connection](connections.md). [AI models](models.md) and people are added on the screen.

## When the file has a mistake

```text
/opt/capivaraflow/config.yaml: warning: line 2: pubic_host: unknown key; did you mean "public_host"?
/opt/capivaraflow/config.yaml: error: line 4: exec.timeout: expected a duration such as 30m or 2h, got "ten"
```

A warning is a name that does not exist, and the server ignores it. An error keeps the server from starting. If it does not start after a change, `sudo capi local logs` says why.
