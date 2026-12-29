# Update it

New versions bring corrections and new things. This page shows how to see that there is one, how to install it, what happens to your work meanwhile and how to go back.

## Update from the screen

The server looks for new versions twice a day. When there is one, administrators see a notice at the top of the panel, with the link **Review**.

1. In the menu under your initials, at the top on the right, open **Settings** → **Server** → **Updates**. It shows the version you have and the latest one.
2. Read **Release notes**, which say what changed.
3. Press the button that names the new version, and then **Update**.
4. Wait. The page loads again by itself and shows the new version.

capivaraflow makes a [backup](backups.md) before anything else, and installs nothing if the backup fails. If the new version does not start, the one you had comes back by itself and the screen says so.

Every version is signed by the people who make capivaraflow, and the server refuses one without that signature.

## Update from a terminal

```bash
capi admin update
```

It says which server and which versions, and asks before it goes on. Then it waits until the new version answers:

```text
Server: v0.1.77 → v0.1.78. Back up, install and restart? [y/N] y
Backing up and asking for v0.1.78...
backup: capivaraflow-20261228-140312.tar.gz
Installing and restarting; waiting for v0.1.78 to answer...
The server runs v0.1.78.
```

| To | Type |
|---|---|
| See the versions there are | `capi admin update list` |
| Install a certain one | `capi admin update v0.1.78` |
| Update without the question, in a script | `capi admin update --yes` |
| Update on the server itself | `sudo capi local update` |

You need to be an administrator of the server. A read-only key cannot update it.

## What happens meanwhile

| What | During the update |
|---|---|
| Workflows that are running, and answers of the assistant | The server waits for them to finish, for up to 10 minutes |
| Runs that wait for a person or for a date | They go on waiting, and the links you sent still work |
| Forms, schedules and calls that come while it waits | They are kept, and run when the server is back |
| Calls that wait for the result of the workflow | They get the answer `503`, and whoever calls has to try again |
| New tests, and new messages to the assistant | They are refused until the server is back |
| Programs in containers | They go on running |
| People who open a page | They wait for it during the few seconds of the restart |

A schedule whose time falls in the few seconds of the restart itself is skipped, and runs at its next time.

While the server waits for running work, the screen shows what it waits for. **Restart now** cuts that work instead of waiting. In a terminal, `capi admin update --now` does the same.

## Let it update by itself

1. In **Settings** → **Server** → **Updates**, go to **Automatic updates**.
2. In **When a new version comes out**, choose **Install automatically**.
3. In **How often** and **Time (server clock)**, choose a time when nobody works.
4. Press **Save**. The screen shows when the next check is.

It makes the same backup, and the version you had comes back in the same way. A version that failed is not tried again by itself.

The same in a terminal:

```bash
capi admin update --auto 04:00 --days mon-fri
capi admin update --auto show
capi admin update --auto off
```

## Go back to the version before

The screen only goes forward. To go back, use the terminal of the server:

1. Run `sudo capi local stop`.
2. Run `sudo capi local recover --install v0.1.77`, with the version you had.
3. Run `sudo capi local start`, open the panel and look at your workflows and tables.

Your data stays where it is, because a version can work with the data of the next one. If something is missing or wrong, [put back the backup](backups.md#put-a-backup-back) that was made before the update.

> [!WARNING]
> Putting that backup back takes away what was created or changed after it: rows, runs and edits.

## Update the capi of your computer

The `capi` on your computer is a program of its own. When it is older than the server, it says so in a line that begins with `Warning`. This brings the latest version:

```bash
capi local update
```

If you try capivaraflow on your own computer with `capi local run`, this updates it too. Stop it first with Ctrl+C, and start it again afterwards.

## When it does not work

| What you see | What to do |
|---|---|
| Could not check for updates | See whether the server reaches the internet. It looks for versions on GitHub |
| The update did not start, so capivaraflow went back | Nothing is lost. `sudo capi local logs -n 200` says why it did not start. Wait for the next version |
| The server cannot update itself | It was not installed as a service. Update it with `capi local update` and start it again |
| The server does not answer at all | On it, run `sudo capi local recover --install latest`, and then `sudo capi local restart` |
