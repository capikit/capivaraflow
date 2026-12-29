# Connect your accounts

Steps often need a password or a key to reach a service, such as your e-mail or a database. This page shows how to save it once, use it in any step and change it later without touching your workflows.

## What a connection is

A connection keeps what is needed to enter a service: its address, the user name, and the password or key. You fill it in once and give it a name, such as `Shop mailbox`. Steps then use it by that name, and nobody has to type or see the password again.

A connection belongs to one workspace. The other workspaces of the server neither see it nor use it.

## Create a connection

When a workflow needs one, the assistant asks for it: a form opens in the conversation. What you write there goes to your server and is not shown to the assistant.

You can also create it yourself:

1. Open **Connections** and choose **New connection**.
2. In **Type**, choose the kind of service. Type part of its name, or what it is for, such as `mail`. The table below helps.
3. In **Name**, write something you will recognise in a list, such as `Shop mailbox`.
4. Fill in the other fields. A red mark shows the ones that cannot be empty.
5. Choose **Test**, where there is one: capivaraflow signs in and leaves, without sending or changing anything. If it fails, the form says whether to look at the password or at the address.
6. Choose **Save**. The connection appears in the list.

![The form of a new connection: its type, its name and what the service asks for](../../internal/ui/web/static/guide/en/connections.webp)

| What you want | Type | Have at hand |
|---|---|---|
| Send e-mail | `SMTP` | The sending server of your mail service, your user name and password. [Connect your e-mail](#connect-your-e-mail) says what to write |
| Read a mailbox | **Mailbox (IMAP)** | The receiving server, your user name and password |
| Use a database | **PostgreSQL database**, **MySQL / MariaDB database**, `MongoDB` or `Redis` | Its address, user name and password. `Redis` often has no user name |
| Call a service on the web with a key | **Bearer token**, **Header auth**, **Query auth** or **Basic auth** | The key, and what the service says about how to send it |
| Run commands on another computer | `SSH` | Its address, user name, and a password or key |

A service with steps of its own, such as a calendar or an online spreadsheet, has its own type. It appears in the list after its integration is installed: see [Add integrations](integrations.md).

## Connect your e-mail

What to do depends on who keeps your mail. Look at what comes after the @ in your address.

| Your address | What to choose |
|---|---|
| Gmail | The type `SMTP`, with the **Host** `smtp.gmail.com` and an app password |
| Outlook, Hotmail, or the mail of a company at Microsoft 365 | The integration of Outlook, because this mail takes no password from other programs. [Add it](integrations.md), and then [connect the account with your browser](#connect-an-account-with-your-browser) |
| Your own name, such as `sales@example.com` | The type `SMTP`, with the **Host** that your mail company gives. Search its help for "SMTP" |

For the type `SMTP`, fill in the form like this:

1. In **Host**, write the sending server. Leave **Port** empty and **Security** as it is, unless the help of your mail says something else.
2. In **Username** and in **From address**, write your whole address, such as `sales@example.com`.
3. In **Password**, write the password of that mailbox, or an app password.
4. Choose **Test**. When it works, choose **Save**.

An app password is a separate password that you create for one program, on the page of your account at the mail service. Gmail always asks for one, and so does most mail that has sign-in in two steps. In a Google account, turn on the sign-in in two steps first, and then search the settings of the account for "app passwords".

To read messages from Gmail, choose **Mailbox (IMAP)**, with the **Host** `imap.gmail.com` and the same app password.

## Connect an account with your browser

Many services with an integration, such as a calendar or an online spreadsheet, do not take a password here. You sign in on their page and allow the access. The first time takes a little longer, because the service has to know your server before it lets you sign in.

1. Choose **New connection** and, in **Type**, the account you want.
2. In the box **Account**, copy the address shown. The text under it says where to go in the service and what to turn on there.
3. On that page of the service, register your server and paste the address where it asks for the redirect address. This is the address people return to after they sign in.
4. The service gives you two codes, usually called client ID and client secret. Copy them to the form.
5. Choose **Save and connect account**. The page of the service opens.
6. Allow the access. You come back to **Connections** and see **Account connected**.

Somebody with the role **Editor** fills in the form and chooses **Save**. The connection waits in the list as **Not connected**, until an admin or the owner opens it and chooses **Connect account**.

capivaraflow renews the access by itself when the service lets it. When it cannot, the step that uses the connection fails and says to connect the account again, and the list shows **Not connected**. Open the connection and choose **Connect again**.

## Use it in a step

1. Open the step. **Connection** is its first field.
2. Choose the connection. The list shows only those the step can use.
3. To create one without leaving the step, choose the + beside the field, fill in the form and choose **Save**.
4. Choose **Test**. If the password or the address is wrong, the result says so.

**Test** runs the workflow for real up to this step: a step that sends an e-mail sends it. While you try, write your own address in **To**.

![A step open, with its connection chosen and the + to create another](../../internal/ui/web/static/guide/en/step-settings.webp)

To try only the connection, use **Test** beside it in **Connections**. E-mail, mailboxes, databases and `SSH` have this button. For the other types, running a workflow that uses the connection is how you find out whether it works.

## Who can use and change it

What each person may do depends on their role in the workspace. [Invite people](invite-people.md) explains the roles.

| Role | What they can do with connections |
|---|---|
| **Viewer** | See their names |
| **Editor** | Create them, test them and use them in steps |
| **Admin** and **Owner** | Also change them, sign in to the account and delete them |

> [!NOTE]
> Whoever can edit workflows can make a step use any connection of the workspace, even without seeing its password. To keep an account away from part of the team, put it in another workspace.

## Change a password

When you change a password in the service, change it here too.

1. In **Connections**, choose the pencil beside the connection.
2. In the password field, choose **Change** and type the new one.
3. Choose **Test**, to see whether the service takes it, and then **Save**. Every step that uses the connection uses the new password from its next run.

The saved password is never shown again, not even to whoever typed it. If you lost it, create a new one in the service and save it here.

## How it is kept

Everything you write in a connection is kept encrypted, which means scrambled with a key that only your server has. Backups hold the connections in the same scrambled form, so putting one back on another computer also needs that key: see [Backups](backups.md).

The assistant knows the names and the types of your connections, so that it can choose the right one. It never receives a password or a key.

## Delete a connection

Choose the bin beside the connection and then **Delete**. This cannot be undone.

If a program or a job of your server reads that connection, capivaraflow refuses and says which one. If steps of your workflows use it, capivaraflow names them before it deletes. With **Delete anyway**, those steps stop working until you open them and choose another connection.

Deleting a connection does not change anything in the service. To end the access there too, remove it on the page of the service.

## For technical people

Connections can be listed, created and changed from a terminal. Secret values are asked for on the screen, or read from a file, and are never printed.

```bash
capi workspace connection
capi workspace connection create smtp --name "Shop mailbox"
capi workspace connection edit "Shop mailbox" --ask password
capi workspace connection test "Shop mailbox"
```

A database that you started on this server from a template needs no connection. Its name is already in the list of the step, followed by "container here": see [Run a program](containers.md).
