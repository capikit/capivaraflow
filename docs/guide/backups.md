# Backups

A backup is one file with what your server keeps, made every day by itself. After this page you know what is in it, you have a copy away from the server and you can put one back.

## Make one now and save it on your computer

1. In the menu under your initials, at the top on the right, open **Settings** → **Server** → **Backups**. Only administrators of the server see it.
2. Press **Back up now**. The new backup appears at the top of the list, with its size.
3. Press **Download** beside it.

The file has a name such as `capivaraflow-20261228-030000.tar.gz`: the date and the time it was made. Everything goes on working while a backup is made.

The same in a terminal:

```bash
capi admin backup create
capi admin backup
mkdir -p ~/backups
capi admin backup download capivaraflow-20261228-030000.tar.gz -o ~/backups/
```

## What is in it

| In the backup | Not in the backup |
|---|---|
| Workflows, runs, apps, people and settings made on the screen | The master key |
| Tables and pictures | `config.yaml` and `capivaraflow.env` |
| Connections, with their passwords still encrypted | Files that a program keeps outside a volume |
| Files in volumes | Images that come from a registry: they are downloaded again |
| Certificates and installed integrations | What is in a PostgreSQL or MySQL server you use for capivaraflow |
| Images you built on this server and use | Volumes, when your programs run on Docker |

A backup is only useful together with the [master key](install.md#keep-a-copy-of-the-master-key). Without the key, the passwords inside it cannot be read again.

> [!WARNING]
> The passwords are encrypted, and the rest is not. Whoever has the file can read your tables, workflows and files. Keep the copies in a place that only you can open.

## When they are made and how many are kept

A new server makes one every day at 03:00, by its own clock, and keeps the newest 7. A computer that was asleep at that time makes it when it wakes up. It also makes one before each update. They are in `/opt/capivaraflow/data/backups`.

To change this, open **Settings** → **Server** → **Backups**, choose **How often** and **Time (server clock)**, and fill in how long to keep them:

| Field | What it does |
|---|---|
| **Keep at most how many** | The oldest go when there are more than this |
| **Keep for how many days** | The ones older than this go |

A 0 removes that limit. The newest backup is never deleted. The limits also count the backups you make by hand, so download the ones you want to keep for good.

```bash
capi admin backup settings --schedule "30 2 * * *" --keep 14 --keep-days 30
```

Backups with many files or images fill a disk. The same page shows how much room is left. To keep them on another disk, give its folder in `backup.dir`, in the [settings of the server](configure.md#backups-updates-and-integrations). The user `capivaraflow` must be able to write there.

## Keep a copy somewhere else

A backup that is only on the server is lost with the server. Another machine that is always on can fetch the newest one every day.

1. In capivaraflow, open **Settings** → **My account** → **API keys** and make a key. Choose the access **Terminal and REST API** and tick **Read-only: can look, cannot change or run**. The key has to belong to an administrator.
2. On the other machine, install `jq` and [the capi command](cli.md#install-it-on-your-computer).
3. Run `capi login https://capivaraflow.example.com --name harbor --with-token` and paste the key.
4. Save this as `copy-backup.sh`:

```bash
#!/bin/sh
set -e
PATH="$HOME/.local/bin:$PATH"
name=$(capi admin backup --context harbor -o json | jq -r '.backups[0].name')
capi admin backup download "$name" --context harbor -o "$HOME/capivaraflow-copies/"
```

5. Create the folder with `mkdir -p ~/capivaraflow-copies` and run `sh copy-backup.sh`. It ends with `Wrote` and the name of the file.
6. Run `crontab -e` and add the line `0 5 * * * sh $HOME/copy-backup.sh`. It now runs every day at 05:00.

The script does not delete old copies, so look at the folder from time to time.

## Databases and other programs

The files of a volume are copied while its program works, all as they were at one instant. A database opens such a copy as it would after a power cut, and most of them recover well. For a database that matters, also make a dump, the file that the database itself writes for this purpose. [Jobs](jobs.md#copy-a-database-every-night) shows how to do it every night.

## Put a backup back

A restore replaces what the server has now with what it had then. What it replaces is moved aside, and not deleted.

1. On the server, stop capivaraflow with `sudo capi local stop`.
2. Run `sudo -u capivaraflow capi local restore /opt/capivaraflow/data/backups/FILE`, with the name of the file.
3. Read what it is about to replace, and type `yes`.
4. Start it again with `sudo capi local start`, and open the panel.

Programs in containers go on running while capivaraflow is stopped. The restore stops the ones that use a volume of the backup, and they start again with capivaraflow, on the files that came back.

Before the question it shows what is in the backup, and after it where the old files went:

```text
Backup made 2026-12-28 03:00 by capivaraflow v0.1.77 (schedule).
It replaces, in /opt/capivaraflow/data:
  - the database
  - the tables of 1 workspace(s), certificates and installed modules
  - volumes: ws-7a378ac2c2b0b200a19d_orders (the containers that use them stop, and start again with capivaraflow)
What it replaces is moved aside, not deleted. Restore? Type yes: yes
Restored. What was there before is in /opt/capivaraflow/data/before-restore-20261228-101500.
Stopped meanwhile, and started again by capivaraflow: shop-3e753.
Start capivaraflow with the same master key as when the backup was made.
```

Delete that folder by hand when you no longer need it. Volumes that are not in the backup stay as they are.

### On another server

1. On the new server, write your copy of the master key in a file with `sudo nano /root/key`.
2. Run `sudo mkdir -p -m 700 /etc/credstore.encrypted`.
3. Run `sudo systemd-creds encrypt --name=master_key /root/key /etc/credstore.encrypted/capivaraflow.master_key`, and then `sudo rm /root/key`.
4. [Install capivaraflow](install.md#install-it-on-a-server). It uses the key it finds.
5. On your computer, send the backup with `scp FILE root@203.0.113.20:/root/`.
6. On the new server, run `sudo install -o capivaraflow -m 600 /root/FILE /opt/capivaraflow/data/`, and restore that file as above.
7. Repeat your changes to `config.yaml`, which is not in the backup, and point your domain at the new server.

If the second server has an older Linux without `systemd-creds`, put the key in `/etc/credstore/capivaraflow.master_key` instead, in a file that only `root` can read.

## See whether a backup works

Try one before you need it, on a computer with Linux and [capi](cli.md#install-it-on-your-computer). You need the file and your copy of the master key.

```bash
CAPIVARAFLOW_DATA_DIR=~/restore-test capi local restore capivaraflow-20261228-030000.tar.gz
CAPIVARAFLOW_DATA_DIR=~/restore-test capi local run --paused --master-key-file ~/capivaraflow.key --port 7732
```

Open `http://127.0.0.1:7732`, sign in and look for your tables and workflows. Press Ctrl+C to stop it and delete the folder `restore-test`.

> [!WARNING]
> Do not leave out `--paused`. With it, nothing starts by itself: no schedules, no containers. Without it, this copy does the work of the real server a second time, and may write to your clients again.

## When it does not work

| Message | What to do |
|---|---|
| `capivaraflow is running` … `stop it first` | Run `sudo capi local stop` |
| `the backup is damaged, nothing was changed` | The file is incomplete. Download it again or use another |
| `CAPIVARAFLOW_MASTER_KEY does not match` | The server has another key. Put back the one it had when the backup was made |
| `not allowed: this API key is read-only` | That key can only list and download |
