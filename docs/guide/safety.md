# Keep it safe

capivaraflow keeps passwords, runs programs and answers the internet. This page says what it protects by itself and gives you a list of what is up to you.

## What it does by itself

| What | How it is protected |
|---|---|
| Passwords and keys you save in connections | Encrypted with the [master key](install.md#keep-a-copy-of-the-master-key). No screen shows them again |
| The password of each account | It is not kept. Only a code made from it is, which cannot be turned back into the password |
| Signing in | After 10 attempts in a minute on the same account, the next ones have to wait |
| New accounts | Nobody can create one alone. An invitation works once and has an end date |
| capivaraflow and your programs | They run without administrator powers on the server, and each program is closed in a space of its own |
| Your network | Workflows and programs do not reach the server itself nor the machines around it, until an administrator [allows it](configure.md#what-may-connect-to-your-network) |
| The panel | It answers only inside the server, until you give it an address |
| New versions and official integrations | Each one is signed, and the server refuses what lacks the signature |
| What people do | It is written down, with name and time |

## What is up to you

| Do this | Where |
|---|---|
| Keep the master key away from the server | [Install it](install.md#keep-a-copy-of-the-master-key) |
| Use HTTPS before other people sign in | [Install it](install.md#give-it-an-address-with-https) |
| Open only the ports you need | [Install it](install.md#ports-to-open) |
| Protect the way into the server | [Below](#protect-the-way-into-the-server) |
| Install new versions soon, or let the server do it | [Update it](update.md#let-it-update-by-itself) |
| Keep a copy of the backups on another machine, and try one | [Backups](backups.md#keep-a-copy-somewhere-else) |
| Have few administrators, and give the smallest role that works | [Below](#choose-who-may-do-what) |
| Look at what strangers can open | [Below](#know-what-strangers-can-open) |

## Protect the way into the server

Whoever enters the server by SSH and may use `sudo` can do everything in capivaraflow too, without an account. So enter with a key, a file that only your computer has, instead of a password. If the server never asks for its password, you already do: begin at step 3. The steps are for a server with Ubuntu and a computer with Linux or macOS.

1. On your computer, run `ssh-keygen -t ed25519`, unless you already have a key. Give the key a password when it asks for one.
2. Run `ssh-copy-id root@203.0.113.10`, with your user and the address of your server. It asks for the password of the server for the last time.
3. Open another terminal and connect. The server no longer asks for its own password.
4. In that terminal, turn passwords off:

```bash
echo "PasswordAuthentication no" | sudo tee /etc/ssh/sshd_config.d/00-only-keys.conf
sudo systemctl restart ssh
```

5. Before you close anything, open one more terminal and see that you can still enter.

Keep Linux itself up to date too, with `sudo apt update` and `sudo apt upgrade`.

## Choose who may do what

- An administrator of the server can set a new password for any account and download the backups, with the data of every workspace. Have two, so that one can help the other, and no more than you need.
- An editor of a workspace can run programs on your server and use every connection of that workspace. Give this role to people you trust.
- A viewer sees everything in the workspace, and changes only what its apps let people change. To let somebody use one screen, [share the app](share-an-app.md) and leave them out of the workspace.
- When somebody leaves, use **Disable account** the same day. Then change the passwords of the connections that the person knew.

Ask everyone for a long password that they use nowhere else. [Invite people](invite-people.md#what-each-role-may-do) has the whole table of roles.

## Know what strangers can open

These addresses work without an account. Read the list from time to time.

| What | Who can use it | How to close it |
|---|---|---|
| A [webhook](triggers.md#when-another-program-sends-something), the address where another program starts a workflow | Anyone who has the address | In the step **On webhook**, fill in **Secret header value** |
| A [form](people.md#who-can-open-the-form) | Anyone who has the address | Ask only for what a stranger may send. For your team, use an app |
| An [app](share-an-app.md) that is open to anyone | Anyone who has the address | Change who can open it |
| A picture you sent to an app | Anyone who has its address | Do not send pictures that are secret |
| A [program with a domain](domains.md) | Everyone | Use a [firewall](firewall.md), or the sign-in of the program itself |
| A program with a published port | Everyone | Do not publish a database. The programs of the workspace reach it by name |

## Be careful with what others made

A [community integration](integrations.md#use-one-made-by-other-people) is made by people outside capivaraflow. It receives the data and the passwords you give it. These integrations are off until an administrator allows them. Do so only when you need one, and install only from people you trust.

The same goes for the images that programs start from: use the ones published by whoever makes the program. And what you send to an AI model goes to the company that runs it, so keep your clients' data out of [free plans](models.md#what-a-free-plan-means-in-practice).

## See who did what

Open **History** → **Activity**. It lists who created, changed, ran or published each thing in the workspace, newest first. Only the owner and the admins see it. The same list in a terminal:

```bash
capi workspace audit --limit 20
```

What happened to the server itself is in **Settings** → **Server** → **Activity**, for its administrators: who signed in and from which address, new and disabled accounts, invites, integrations, backups and updates. In a terminal, it is `capi admin audit`.

A domain also keeps a [list of its visitors](domains.md#see-who-came) for 14 days.

## If something leaks

| What leaked | What to do |
|---|---|
| The password of a person | In **Settings** → **Server** → **Users**, use **Sign out everywhere** and then **Set a new password** |
| A key for programs | Delete it in **Settings** → **My account** → **API keys**. It stops working at once |
| The password of a connection | Change it in the service first, and then in the connection |
| The address of a webhook | Give the step another secret |
| A backup | Treat its tables and files as seen by others. The saved passwords stay closed while the master key is safe |
| The master key | [Change it](#change-the-master-key), and then the passwords it protected |

### Change the master key

1. On the server, run `sudo -i`.
2. If your database is set in `capivaraflow.env`, type those lines here with `export` before each one and the value in single quotes. The next commands do not read that file.
3. Paste these lines. They stop capivaraflow, make a new key, put it in place of the old one and start again:

```bash
umask 077
capi local stop
systemd-creds decrypt --name=master_key /etc/credstore.encrypted/capivaraflow.master_key old.key
capi local keygen > new.key
CAPIVARAFLOW_MASTER_KEY_FILE=old.key CAPIVARAFLOW_NEW_MASTER_KEY_FILE=new.key capi local rotate-master-key &&
  systemd-creds encrypt --name=master_key new.key new.cred &&
  mv new.cred /etc/credstore.encrypted/capivaraflow.master_key
capi local start
```

4. Run `capi local status`. It ends with `answering at` and the address.
5. Run `cat new.key` and copy that line to your password manager.
6. Delete both files with `rm old.key new.key`.

When the line with `rotate-master-key` fails, nothing is replaced and the old key goes on working. The backups made before the change still need the old key, so keep it in your password manager too.

If the installer warned that the key is stored unencrypted, the key is the file `/etc/credstore/capivaraflow.master_key`. Copy it to `old.key` instead of the line with `decrypt`, and copy `new.key` over it instead of the lines with `encrypt` and `mv`.
