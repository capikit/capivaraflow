# When a workflow starts

Every workflow begins with a step that starts it: a time of day, a form, a message, another program. This page helps you choose one and shows what to fill in.

## Choose how it starts

| You want it to start | Use |
|---|---|
| Every day, every Monday, every ten minutes | **On a schedule** |
| When somebody fills in a form | **On form sent** |
| When an e-mail arrives | **When an e-mail arrives** |
| When a site publishes something new | **On new feed entries** |
| When somebody presses a button in an app | **When called by another workflow** |
| When another program sends something | **On webhook** |
| When the code of a program changes | **When the code changes** |
| When another workflow fails | **When a workflow fails** |
| Only when you press the button yourself | **Run manually** |

They are all in **Start the workflow**, the first group of the list of steps. With [the assistant](assistant.md), say it in your own words, such as "every weekday at 8". It picks the step and fills it in.

> [!NOTE]
> A workflow starts by itself only after you publish it, and only while its switch says **Active**. Until then, tests are the only way to run it: see [Test, publish and follow](runs.md).

## At set times

Use **On a schedule** for what repeats: the report of every Monday, a check every ten minutes. In **Mode**, choose one of two ways.

**Every X minutes** repeats after the time you write in **Every (minutes)**. The first run comes when that time has passed, counted from the moment you publish.

**At set times** repeats on the days you choose, always at the same hour. In **How often**, choose every day, Monday to Friday, some days of the week, once a week, once a month (on a day from 1 to 28, on the last day or on the last weekday) or every few hours, and then the time. Below, the step says when the next runs are.

For anything else, choose **Custom (cron)** in **How often**. It is a line with five parts: minute, hour, day of the month, month and day of the week. An `*` means "any". Copy one of these and change the numbers:

| When | What to write |
|---|---|
| Every day at 8 in the morning | `0 8 * * *` |
| Monday to Friday at 8 | `0 8 * * 1-5` |
| Every Monday at 9:30 | `30 9 * * 1` |
| The first day of each month at 7 | `0 7 1 * *` |
| The last day of each month at 18 | `0 18 L * *` |
| The last weekday of each month (Monday to Friday) at 18 | `0 18 LW * *` |
| Every hour from 9 to 18 | `0 9-18 * * *` |

The hours go from 0 to 23. In the last part, 1 is Monday and 0 is Sunday. A schedule does not know the holidays: the last weekday of a month may be one.

In **Timezone**, write where you are, as continent and city: `America/Sao_Paulo`, `Europe/Lisbon`. Then 8 is always 8 on your clock, also when the clocks change. If you leave it empty, the clock of the server counts, and it may be in another country.

## When somebody sends a form

**On form sent** makes a page with your questions, and each answer starts the workflow once. [Forms and approvals](people.md) shows how to make one and who can open it.

## When an e-mail arrives

1. Add **When an e-mail arrives** as the first step.
2. In **Connection**, choose your mailbox, or create it: its type is **Mailbox (IMAP)**. See [Connect your accounts](connections.md).
3. In **Folder**, leave `INBOX`, which is where new messages arrive, or write the name of another folder.
4. In **Check every (minutes)**, say how often to look.
5. Publish the workflow. From then on, each new message goes through your steps.

Messages that were already in the folder do not count. The workflow leaves your mailbox as it is: it does not mark messages as read, move or delete them. Of the files that come attached it sees only the names. **Test run** takes the newest message of the folder, so you can try the steps with a real one.

If only some messages matter, put **Filter** after it, to let through the ones from one address or with one word in the subject.

## When a site publishes something

Many news sites and blogs have a feed: an address where a program can read their latest texts. Look for "RSS" or "feed" on the site, and put that address in **Feed address**.

**On new feed entries** looks there every 15 minutes, or as often as you say in **Check every (minutes)**. Each new text brings its title, its link and usually a summary. What was there before you published is not sent, unless you change **On the first check**, in **Advanced**.

## When somebody presses a button

**When called by another workflow** makes a workflow that waits to be called. A button or a form in an app can call it: see [Build a screen](apps.md). So can another workflow, with the step **Call workflow**: see [Build a workflow](workflows.md#use-a-workflow-inside-another).

Both use its published version, so publish it first.

## When another program sends something

A webhook is a message that one program sends to an address when something happens, such as an order made on your site. **On webhook** gives your workflow that address.

1. In **Path**, write a short name that no other workflow of your server uses, such as `orders`.
2. In **HTTP method**, leave POST, unless the other program asks for something else.
3. In **Secret header value**, write a long password.
4. Publish the workflow.
5. Open the step again. **Address to call** has the whole address, such as `https://example.com/webhook/orders`. Copy it with the button beside it.
6. In the other program, look for "webhook" in its settings and put the address there. Add the password as a header called `X-Webhook-Secret`.

> [!WARNING]
> With **Secret header value** empty, anybody who finds the address can start the workflow. If the other program cannot send a header, use a long path that nobody can guess.

What arrives is in `body`. A field called `total`, for example, is `{{ $json.body.total }}` in the next steps.

## When something happens in a service you use

Some integrations bring a way to start of their own, such as a message that arrives on Telegram or on WhatsApp. After the integration is installed, its way to start is also in **Start the workflow**. See [Add integrations](integrations.md).

**When the code changes** is for people who keep programs on GitHub, GitLab, Gitea or Forgejo: [Deploy from git](deploy-from-git.md) shows it from beginning to end.

## When another workflow fails

**When a workflow fails** starts a workflow that tells you about the errors of the others. [Test, publish and follow](runs.md#be-told-when-something-fails) shows how to set it up.

## Only when you ask

**Run manually** never starts by itself. Use it for work you do from time to time, such as cleaning a list, and choose **Test run** each time you want it done.

## More than one way to start

A workflow can have several of these steps, such as a schedule and **Run manually**, all joined to the same next step. **Test run** begins at **Run manually** when there is one. To begin at another, put the mouse over that step and press **Run from here**, the small play button above it.

## What happens when the server was off

| How it starts | What was missed |
|---|---|
| At a set time | Is not done later. The next run comes at its usual time |
| An e-mail | Is read when the server comes back |
| A feed | Is read when the server comes back, if the site still shows it |
| A form, a webhook or a change in the code | Is lost. The address did not answer, but some programs try again by themselves |

For work that cannot miss a day, make it look at more than one day: "the orders of the last three days that are not in the table", and not only "the orders of today".

## For technical people

The address in **To test this draft**, with `/webhook-test/` in place of `/webhook/`, starts the draft, so you can try a call before you publish:

```bash
curl -X POST https://example.com/webhook-test/orders \
  -H "Content-Type: application/json" -H "X-Webhook-Secret: YOUR-SECRET" \
  -d '{"customer": "Ana Lima", "total": 620}'
```

In **Advanced**, **Respond** says what the caller gets: an answer at once, what the last step gives, or what the step **Answer the request** writes. Any workflow can also be started from a terminal or by the API:

```bash
capi workflow run "Quote requests" --data '{"name": "Ana Lima"}'
```

See [The capi command](cli.md) and [The REST API](api.md).
