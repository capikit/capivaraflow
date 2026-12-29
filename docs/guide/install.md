# Install it

After this page, capivaraflow runs on a Linux server of yours, and you are signed in from your browser at an address with HTTPS. You need no experience with servers: each step says what to type and what appears.

## What you need

| What | How much |
|---|---|
| A computer or server with Linux | 64-bit, PC or ARM, with systemd, the part of Linux that starts services. It is tested on Ubuntu 24.04 |
| A way in | A user who may use `sudo`, which runs a command as administrator |
| Memory | About 200 MB for capivaraflow itself. Add what your programs and AI models need |
| Disk | About 200 MB to start. Your files, images and backups fill it later |
| A domain | Optional. With one, people open the panel from anywhere |

There is no database, web server or container program to install first.

## Try it on your own computer first

Your computer has to run Linux. Type these four lines in a terminal:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capivaraflow/main/deploy/install.sh | sh
capi local keygen > ~/capivaraflow.key
chmod 600 ~/capivaraflow.key
capi local run --master-key-file ~/capivaraflow.key
```

The first line installs the command `capi` for you only. The second makes the master key, the code that encrypts the passwords you save, and the third lets only you read it. The last one starts capivaraflow and keeps the terminal busy.

When it says `capivaraflow is running`, open `http://127.0.0.1:7731` in your browser and [create your account](#create-your-account). Press Ctrl+C in the terminal to stop it. To go on another day, run the last line again: what you made is in `~/.capivaraflow/data`.

Recent versions of Ubuntu let only the programs on a list run containers. The installer then prints one more line, which puts capi on that list. Type it before the last one:

```bash
sudo ~/.capivaraflow/bin/capi local allow-containers
```

Without it the trial works, but **Infrastructure** says **Containers are unavailable on this server**. An installation on a server, below, does this by itself.

## Install it on a server

Open a terminal on your computer and connect to the server, with the user and the address your hosting company gave you:

```bash
ssh root@203.0.113.10
```

Then paste this line there and press Enter:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capivaraflow/main/deploy/install.sh | sudo sh -s -- --server
```

It downloads the latest version, checks its signature, and starts capivaraflow as a service, which also starts again with the machine. It worked when you see:

```text
==> capivaraflow is running: http://127.0.0.1:7731
    On a fresh install, open it to create the first administrator.
```

### Keep a copy of the master key

The installer made a master key and tied it to this machine. It encrypts every password and key you save in capivaraflow. This shows it:

```bash
sudo systemd-creds decrypt --name=master_key /etc/credstore.encrypted/capivaraflow.master_key -
```

Copy the line it prints to your password manager, away from the server. If the installer warned that the key is stored unencrypted, which happens on older systems, show it with `sudo cat /etc/credstore/capivaraflow.master_key`.

> [!WARNING]
> Without the master key, nobody can read the saved passwords again, not even from a backup. No backup holds it.

### Create your account

The panel is the site where you use capivaraflow. For now it answers only inside the server, so you reach it through SSH.

1. Open another terminal on your computer, run `ssh -L 7731:127.0.0.1:7731 root@203.0.113.10` and leave it open.
2. Open `http://127.0.0.1:7731` in your browser.
3. Fill in **Name**, **E-mail**, **Password** and **Repeat the password**. The password has at least 8 characters.
4. In **Workspace name**, write the name of your company or team. A workspace is where its work is kept.
5. Press **Create account**. The panel opens and offers a short tour.

This first account is the administrator of the server. After it, people come in only [by invitation](invite-people.md). Create it before you give the server an address, so that nobody does it for you.

## Give it an address with HTTPS

HTTPS protects what goes between the browser and the server. The certificate it needs is free, and capivaraflow renews it by itself.

### On a server open to the internet

1. Where you bought your domain, create a record of type `A` with the name `capivaraflow` and the address of the server.
2. Let ports 80 and 443 in, as in [Ports to open](#ports-to-open).
3. On the server, open the settings with `sudo nano /opt/capivaraflow/config.yaml`. Find these lines and change what comes after the colon:

```yaml config
public_host: capivaraflow.example.com
acme:
  enabled: true
  email: ana@example.com
```

4. Save the file and run `sudo capi local install --public-ports`. It lets the service answer on ports 80 and 443 and starts it again.

In a minute or two, `https://capivaraflow.example.com` opens the panel. The certificate comes from Let's Encrypt, and turning this on accepts its terms.

`public_host` counts only the first time. Later, [change the address of the panel](domains.md#change-the-address-of-the-panel) like that of any program.

### On a network at home or at the office

A server that the internet does not reach can have HTTPS too, with a free name from DuckDNS or a domain of yours kept at deSEC.

1. On the server, run `sudo capi local install --public-ports`.
2. Create an account at `duckdns.org` and choose a name there, such as `harbor-coffee`.
3. In the panel, press the square with your initials, at the top on the right, and open **Settings** → **Server** → **Domain and HTTPS**.
4. In **DNS service**, keep **DuckDNS (free name)**. Fill in **Name** and paste the **Token** from your DuckDNS account.
5. Press **Turn on HTTPS**. In a minute or two the screen shows the address, such as `https://harbor-coffee.duckdns.org`.

The name works only on your network. If it does not open there, allow it in the router: some routers refuse names that lead to private addresses.

### Behind another web server

When another program already answers ports 80 and 443 on the machine, let it pass your domain on to `http://127.0.0.1:7731`. It has to keep the original host name, send `X-Forwarded-For` and `X-Forwarded-Proto`, and let WebSocket connections through. Leave `acme` off, set these lines and run `sudo capi local restart`:

```yaml config
public_host: capivaraflow.example.com
secure_cookies: true
trusted_proxies: [127.0.0.1, "::1"]
```

### Ports to open

| Port | What answers there | Open it |
|---|---|---|
| 22 | SSH, your way into the server | Yes |
| 80 and 443 | The panel, your apps and your programs, by their domains | Yes, when you use a domain |
| 7731 | The panel, inside the server | No |
| 30000 to 30999 | Programs that publish a port of their own | Only the ones you use |

Many hosting companies have a firewall on their site: open the ports there. Ubuntu also has one of its own. If your SSH uses another port, write it in place of 22, or you lock yourself out:

```bash
sudo ufw allow 22,80,443/tcp
sudo ufw enable
```

## Where things are

| Place | What it holds |
|---|---|
| `/opt/capivaraflow/config.yaml` | The [settings](configure.md) |
| `/opt/capivaraflow/capivaraflow.env` | Settings that are secret, such as a database password |
| `/opt/capivaraflow/data` | Everything you create, and the [backups](backups.md) |
| `/etc/credstore.encrypted/capivaraflow.master_key` | The master key, readable only on this machine |

capivaraflow runs as a user of its own, `capivaraflow`, without the powers of an administrator.

## Start, stop and read the log

| To | Type |
|---|---|
| See whether it runs and answers | `capi local status` |
| Stop it, and start it | `sudo capi local stop`, `sudo capi local start` |
| Start it again | `sudo capi local restart` |
| Follow the log | `sudo capi local logs -f` |

A restart waits up to 10 minutes for running workflows to finish. Add `--now` to cut them instead. Programs you run in containers go on while capivaraflow is stopped.

## Remove it

`sudo capi local uninstall` stops capivaraflow and its containers and removes the service. Your data, the settings and the master key stay, so installing again brings everything back.

```bash
sudo capi local uninstall --purge
```

> [!WARNING]
> With `--purge` the data, the backups kept with it and the master key are deleted for good. Download what you want to keep first. It asks you to type `delete`.

## When it does not work

| What you see | What to do |
|---|---|
| `sudo: command not found` | You are the administrator already. Leave `sudo` out |
| `cannot check the release's signature` | Install `openssl` version 3 and run the line again |
| `is not on your PATH` | Close the session and open it again, or type the full path the message gives |
| `address already in use` | Another program uses port 7731. On a server, change `port` in `/opt/capivaraflow/config.yaml` and run `sudo capi local restart`. While you try it on your own computer, add `--port 8000` to `capi local run` |
| `listen on :443` … `permission denied` | Run `sudo capi local install --public-ports` |
| The domain does not open | See [what to check](domains.md#when-it-does-not-open). The certificate is tried again by itself, first after 5 minutes |
| You lost the password | `sudo capi local user password --email ana@example.com` asks for a new one |
