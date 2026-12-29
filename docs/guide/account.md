# Your account

Your account is what you sign in with, the same for every workspace of the server. This page shows how to change your password, choose the language, sign out everywhere and make keys for programs.

Choose the button with your initials, at the top right, and then **My account**. What you change on that page is only yours, and changes nothing for the people you work with.

## Change your name or your password

1. In **My account**, go to **Profile**.
2. Change the **Name**, if that is what you want.
3. For another password, write the one you use today in **Current password** and the new one in **New password**. It needs at least 8 characters.
4. Choose **Save**.

A new password signs you out of every other browser and phone. The device you are using stays signed in.

Your e-mail is what you sign in with, and you cannot change it yourself. Ask an administrator of the server to do it.

## Choose the language and the colors

The menu under your initials has **Language**, with English, Portuguese and Spanish, and a switch between **Light mode** and **Dark mode**. The change shows at once.

In **Profile**, **Color mode** has one option more. **System** follows your computer or phone, so the screen goes dark when they do.

What people wrote stays as it is: names of workflows, columns of tables, texts of apps. The [assistant](assistant.md) answers in the language you write to it.

## If you forget your password

Nobody can read your password, and capivaraflow does not send e-mails to recover it. Ask an administrator of the server for a new one, sign in with it, and change it in **Profile**.

If you are the only administrator, a new password can be set [on the server itself](#for-technical-people).

## Sign out, here and elsewhere

**Sign out**, in the menu under your initials, ends the session in this browser only. A session ends by itself 30 days after you signed in, and you sign in again.

There is no list of the places where you are signed in. If you lost a phone, or used a computer that is not yours, change your password: it ends every other session.

There is also no second step when signing in, such as a code on your phone. Use a long password that you do not use anywhere else.

## Notices

capivaraflow does not send you e-mails or messages by itself. It shows notices on the screen:

- On **Automations**, when a published workflow failed three times in a row. The notice has the message of the error and opens the run.
- At the top of every page, for administrators, when there is a new version to install.

To get a message when something fails, make a small workflow that sends it: see [Be told when something fails](runs.md#be-told-when-something-fails).

## Keys for programs

A key lets a program act as you, without your password: a script, the command line, or an AI agent. If you use capivaraflow only on the screen, you do not need any.

1. In **My account**, go to **API keys** and write a name that says what will use the key.
2. Choose what it opens: **Terminal and REST API**, **AI agents (MCP)**, or both.
3. Turn on **Read-only: can look, cannot change or run** when the program only needs to read.
4. Choose **New key** and copy it. It is shown only once.

> [!WARNING]
> A key can do almost everything you can, in every workspace you belong to. Give each program its own key and never put one in a page, a message or a public file.

The list says when each key was last used. The bin cancels a key at once, and the program that uses it stops working. Changing your password does not cancel keys. An agent that signed in through the browser also shows here, as **Agent sign-in**.

## Leave a workspace or the server

To leave a workspace, choose **Workspace** in the menu under your initials, and then **Leave** next to your name. If you are its owner, pass it on to somebody first, or delete it. See [Leave a workspace, or pass it on](workspaces.md#leave-a-workspace-or-pass-it-on).

To stop using the server, ask an administrator to disable your account. Nobody can sign in with it any more and its keys stop working. What you made stays, and your workflows keep running, so switch off first the ones that must stop.

## For technical people

`capi login` signs the command line in through the browser and makes its own key, called "Terminal:" and the name of the computer. The key called "This server's ctl.yaml" belongs to `capi` on the server itself. `capi logout` forgets the login but leaves the key, so cancel the key on this page too.

To set a new password on the server, when nobody can sign in:

```bash
sudo capi local user password --email ana@example.com
```

See [The capi command](cli.md), [The REST API](api.md) and [Connect an AI agent](mcp.md).
