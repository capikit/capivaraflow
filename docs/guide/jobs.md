# Jobs

A job runs a program until it ends: a copy of a database every night, a report on Mondays, a video to convert. You start it by hand, at set times or from a workflow, and see how each run went.

A program that should never stop, such as a site, is a [container](containers.md) instead.

## Copy a database every night

This file copies the database `shop-db`, made in [Run a program](containers.md), at 3:00 every day. The copies go to a volume, a folder that stays when the job ends, and are deleted after 14 days.

```yaml
kind: volume
name: shop-copies
sizeMb: 5120
---
kind: job
name: shop-db-copy
image: postgres:17
schedule: "0 3 * * *"
command:
  - sh
  - -c
  - |
    set -e
    pg_dump -h shop-db -U postgres -Fc -f /copies/shop-$(date +%F).dump shop_db
    find /copies -name '*.dump' -mtime +14 -delete
    ls -l /copies
env:
  PGPASSWORD: {secret: shop-db, key: password}
volumes:
  - shop-copies:/copies
retries: 2
timeoutSec: 1800
```

1. Save it as `copy.yaml` and run `capi apply -f copy.yaml`.
2. Do not wait for the night: run `capi job run shop-db-copy`. The first run also downloads the image.
3. Run `capi job logs shop-db-copy -f`. It shows what the run writes until it ends, which here is the list of copies.
4. Run `capi job runs shop-db-copy`. The run says `status: success`.

On the screen, open **Infrastructure** → **Jobs** and choose **New job**. The image and the schedule are in **General**, the command and the variables in **Run**, the volume in **Storage**.

### Bring a copy to your computer, or put one back

```bash
capi volume file list shop-copies
capi volume cp shop-copies:shop-2026-12-28.dump .
capi container exec shop-db -- pg_restore -U postgres -d shop_db --clean --if-exists < shop-2026-12-28.dump
```

The first command lists the copies, the second brings one to your computer and the third puts it back.

> [!WARNING]
> The third command replaces what is in the database with what was in the copy.

These copies are on the same server as the database. Take them elsewhere from time to time, or keep the [backups of the server](backups.md) on another machine: they include the files of volumes.

## When it runs

`schedule` has five parts: minute, hour, day of the month, month and day of the week. `*` means every one.

| `schedule` | When |
|---|---|
| `0 3 * * *` | Every day at 3:00 |
| `*/15 * * * *` | Every 15 minutes |
| `0 8 * * 1-5` | Monday to Friday at 8:00 |
| `0 18 L * *` | The last day of each month at 18:00 |
| `0 18 LW * *` | The last weekday of each month (Monday to Friday) at 18:00 |
| `0 6 1 * *` | The first day of each month at 6:00 |
| `CRON_TZ=America/Sao_Paulo 0 3 * * *` | Every day at 3:00 in São Paulo |

Without `CRON_TZ`, the hour is the one of the server's clock. `capi job show shop-db-copy` says when the next run is. A time that passes while the server is off is not made up for.

A job without `schedule` runs only when somebody or a workflow starts it:

```bash
capi job create resize-photos --image local/resize --volumes shop-files:/photos
capi job run resize-photos
```

## The fields of a job

| Field | What it says | When left out |
|---|---|---|
| `timeoutSec` | How many seconds a run may take, up to 7 days | One hour |
| `retries` | How many more times a failed run is tried, up to 20 | None |
| `concurrency` | What to do when it is time and a run is still going | `skip` |
| `historyLimit` | How many runs are kept | 50 |
| `paused` | `true` holds the schedule | `false` |

Between tries it waits 10 seconds, then 20, then 40, up to 5 minutes. With `concurrency`, `skip` lets that time pass, `queue` starts when the other run ends, and `replace` stops the other run. A run started by hand or by a workflow does not wait.

`image`, `command`, `env`, `volumes`, `files`, `memoryMb`, `cpus` and `helpers` are the same as in a [container](containers.md#the-fields-you-use-most). A volume has to exist before the job uses it, or be in the same file.

## Start it from a workflow

The step **Run job** starts a job and waits for it to end. The next steps receive how it ended and the last lines it wrote. In **Extra environment variables** you pass what changes at each run, such as the number of an order.

A job that fails tells nobody by itself. To receive a message, leave `schedule` out and let a workflow start the job at the right time. The workflow fails when the job fails, and then you can [be told](runs.md#be-told-when-something-fails).

## Everyday tasks

| To | Command | On its page |
|---|---|---|
| Run it now | `capi job run shop-db-copy` | **Actions** → **Run now** |
| Read what the last run wrote | `capi job logs shop-db-copy` | **Logs** |
| Watch a run that is still going | `capi job logs shop-db-copy -f` | **Logs** |
| List its runs | `capi job runs shop-db-copy` | **Actions** → **Runs** |
| Read an older run | `capi job logs shop-db-copy --run 01a2bc64` | **Logs**, and choose the run at the top |
| Stop what is running | `capi job stop shop-db-copy` | **Actions** → **Stop the run** |
| Hold the schedule | `capi job edit shop-db-copy --paused` | **Edit** → **Paused** |
| Delete it, with its history | `capi job delete shop-db-copy` | **Actions** → **Delete** |

`--run` takes the `id` that `capi job runs` shows, or its first characters.

What a run writes is kept when it ends: the last 2,000 lines, up to 64 KB.

## When a run fails

The list marks the job with **The last run failed**. `capi job runs` gives the reason in `error`, and `capi job logs` the last lines.

| The reason | What to do |
|---|---|
| `exited with code 1`, or another number | The program itself failed. Read the last lines it wrote |
| `stopped after the 30m0s time limit` | Raise `timeoutSec`, or find out why it takes so long |
| `stopped: the volume is full` | Give the volume more room: `capi volume edit shop-copies --size-mb 10240` |

When a run did not start at its time, see whether the job is paused, whether the run before was still going, and which time zone the server uses. If the server restarts in the middle of a run, that run counts as failed.
