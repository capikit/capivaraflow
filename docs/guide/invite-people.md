# Invite people

Work with other people on the same workflows, tables and screens. This page shows how to give somebody an account, bring them into your workspace, and decide what they may do there.

There are two steps. First the person gets an account on the server. Then you add that account to your workspace. Somebody who already has an account needs only the second step.

> [!TIP]
> To let people use one screen or answer one form, you do not need to invite them. See [Share an app](share-an-app.md) and [Forms and approvals](people.md).

## Give somebody an account

Only an administrator of the server can do this. Whoever made the first account, when capivaraflow was installed, is one. Give each person an account of their own, so that you can always tell who did what.

1. Press the square with your initials, at the top on the right. Under **Settings**, choose **Server**, and go to **Invites**.
2. Write who the invite is for. It is a note for you.
3. Choose for how long the link works: 1, 7 or 30 days.
4. Choose **Create invite link** and copy the link. It is shown only once.
5. Send the link to the person yourself, by message or by e-mail. capivaraflow does not send it.

The list shows each invite as **Waiting**, **Used** or **Expired**. The bin next to a waiting invite cancels it, and its link stops working.

> [!WARNING]
> Whoever opens the link first can create the account. Send it to one person only, and never post it where others can read it.

## What the person does with the link

The link opens the page **Create your account**. The person writes a name, an e-mail and a password of at least 8 characters, and chooses **Create account**. They are signed in at once.

Every new account comes with a workspace of its own, which nobody else sees. The person does not see yours until you add them to it.

The link works once. After that, or when its time ends, the page says **This invite is no longer valid**. Make another one.

## Add somebody to your workspace

The owner and the admins of a workspace can do this.

1. At the top right, check that you are in the right workspace.
2. Press the square with your initials, beside it. Under **Settings**, choose **Workspace**, and go to **Members**.
3. Write the e-mail of the person's account and choose a role.
4. Choose **Add member**. The name appears in the list.

![The people of a workspace, each with a role, and the box to add one more](../../internal/ui/web/static/guide/en/members.webp)

Nobody is told about it, so tell the person yourself. They load the page again and choose your workspace at the top right.

The message **No user with this e-mail; ask an administrator to create the account first** means that the account does not exist yet, or uses another e-mail.

## What each role may do

| What | **Viewer** | **Editor** | **Admin** |
|---|---|---|---|
| See workflows, runs, tables, programs and rooms | Yes | Yes | Yes |
| Open the apps and use them | Yes | Yes | Yes |
| Create, change, run and delete workflows, tables, apps, projects and programs | No | Yes | Yes |
| Answer approvals and write in rooms | No | Yes | Yes |
| Create connections and use them in steps | No | Yes | Yes |
| Change or delete connections | No | No | Yes |
| Make and change the [secrets](volumes-and-secrets.md) of programs | No | No | Yes |
| Add people, change their roles, remove them | No | No | Yes |
| See [who did what](workspaces.md#see-who-did-what) | No | No | Yes |

There is also the **Owner**, the person who created the workspace or received it from the owner before. The owner may do all of this, and is the only one who can choose the [AI models](models.md), rename the workspace or delete it.

An app has rules of its own. A viewer who opens one can fill in its forms, press its buttons and change the rows that the app lets people change.

Give the smallest role that lets the person work. An editor can change and delete every workflow, table and program of the workspace.

## Change a role or remove somebody

In **Members**, choose another role next to the name. It is valid from that moment.

To remove a person, choose the bin next to the name. They stop seeing the workspace at once. Their account stays, and so does everything they made there: workflows keep running, and tables and apps stay where they are.

The owner cannot be removed, and their role changes only when they [pass the workspace on](workspaces.md#leave-a-workspace-or-pass-it-on) to an admin.

If the person knew the password of a connection, such as the e-mail of the shop, change that password too.

## Look after the accounts of the server

Administrators see every account under **Users**, in the page **Server** of the **Settings**. The "…" menu of each one has these options:

| Option | What it does |
|---|---|
| **Edit name and e-mail** | Corrects the name or the address used to sign in |
| **Set a new password** | For somebody who forgot theirs. Tell them the new one yourself |
| **Sign out everywhere** | Ends every session and cancels the person's keys for programs |
| **Make administrator** | Lets the person look after accounts, updates, backups and the server |
| **Disable account** | The person cannot sign in. Nothing is deleted, and their workflows keep running |

**New user** creates an account without a link, with a password you choose. An account cannot be deleted, only disabled. **Enable account** brings it back.

An administrator does not see the workspaces of other people, and has to be added to one like anybody else. Even so, choose somebody you trust: they make the backups, which hold everything, and can set a new password for any account.

## For technical people

On the server itself, these commands work even when nobody can sign in:

```bash
sudo capi local user invite --for "Bruno Reis" --days 7
sudo capi local user password --email ana@example.com
```

From any computer, you can manage the members of the current workspace:

```bash
capi workspace member add bruno@example.com --role editor
capi workspace member edit bruno@example.com --role viewer
capi workspace member edit ana@example.com --role owner
capi workspace member delete bruno@example.com
```

The role `owner` passes the workspace on to an admin, and only its owner can give it. See [The capi command](cli.md) and [Keep it safe](safety.md).
