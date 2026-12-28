# Ask the assistant

The assistant builds, changes, tests and explains, in a conversation in your own language. This page shows how to ask for what you want, choose what it may do on its own and correct it when it is wrong.

## Where to find it

| Where | What it is good for |
|---|---|
| The box at the top of **Automations** | A new workflow. It opens, with the conversation beside it |
| The round button at the bottom right of every page | Anything about what is on the screen: this app, this table, this run |
| The same button inside a workflow | The conversation of that workflow, which stays with it |

On a computer, the conversation opens over the right side of the page. Its X closes it, and so does a click anywhere else: the work goes on without it.

The conversations are yours. Other people of the workspace have their own and do not read yours. For a conversation that a whole team shares with several assistants, see [Agent rooms](rooms.md).

If you see **Connect an AI provider**, the assistant has no model to think with yet: see [AI models](models.md).

## Ask well

Say what starts the work, what should happen and who should know. Everyday words are enough.

| Instead of | Write |
|---|---|
| "Make a report." | "Every Monday at 8, send me an e-mail with how many quotes arrived last week and the names of the ones nobody answered." |
| "Connect my site." | "When an order arrives from our site, save it in the table Orders and tell the team by e-mail." |
| "It is wrong." | "The e-mail arrived without the phone. The person wrote it in the form." |
| "Make the screen better." | "Put the newest quotes first and take out the column of the phone." |

- Name what already exists: "in the table Quotes", "in the workflow Quote requests".
- Give an example of the result, such as the text of the message as you would write it.
- Say what must not happen: "do not write to customers yet".
- Write hours as they are on your clock. It knows your time zone.
- Ask for one thing, look at it, and then ask for the next.

![The assistant building a workflow: the steps on one side, the conversation on the other](../../internal/ui/web/static/guide/en/assistant-asks.webp)

## What it can do

- Workflows: it makes them, changes them, tests them and corrects what the test showed.
- Tables: it makes them and reads what is in them.
- Screens: it makes and changes apps.
- Programs on your server, their addresses and their tasks: it sets them up and changes them.
- Questions: why a run failed, what a step does, how capivaraflow works.

It never publishes a workflow or switches it on. That is yours to do, with **Publish**. It also cannot delete a workflow, a table or an app.

## When it asks you something

When it cannot decide by itself, a card appears in the conversation and the work waits. The round button shows a question mark, so you can close the conversation and come back. [Your first automation](first-automation.md#what-the-assistant-may-ask) explains each card.

You can skip a question. The assistant then chooses by itself and tells you what it chose.

## Choose how much it does on its own

The mode is below the box where you write. It stays as you left it, in this browser.

| Mode | What it does | Use it |
|---|---|---|
| **Plan** | Looks and proposes. Changes nothing | To think before you start, or to understand a workflow |
| **Ask first** | Asks before it changes the steps of a workflow or a program of your server, and before a test that sends or saves something | For what is already in use, or reaches customers |
| **Autonomous** | Builds and tests without asking. Asks before it deletes something, or runs a command on a server | To make something new |

It begins in **Autonomous**.

> [!WARNING]
> In **Autonomous**, a test that sends an e-mail or saves a row does it for real, without asking. It can also change the programs of your server. When the messages go to other people, or the programs are in use, choose **Ask first**.

When it asks, the card says what would change: the steps that are new, changed or taken out, or what would be deleted. **Approve** lets it go on. With **Reject** nothing changes, and what you write in **Feedback (optional)** tells it what to do instead.

In every mode but **Plan**, it makes tables and workflows, adds columns, and makes or changes screens, without asking. In none of them does it delete a column of a table without your yes.

## Stop it, correct it or go back

| You want | Do this |
|---|---|
| To stop it now | Press **Stop**, in the place of the arrow. What it already did stays |
| To correct it | Write what is wrong, as you would to a person |
| To ask in another way | Press the pencil under your message, **Edit message**. The answers after it leave the conversation |
| Another answer | Press **Try again**, under the answer |
| The workflow as it was before | Press **Undo**, at the top of the workflow. For a version from days ago, see [Build a workflow](workflows.md#take-back-a-change) |
| A screen as it was before | Press **Undo**, at the top of its editor. For a version from days ago, see [Build a screen](apps.md#go-back-to-a-version) |

**Undo** takes back at once all that the assistant did about one message. Rows that a test saved and messages that it sent stay, whatever you undo.

## Choose the model

The model is the artificial intelligence that answers. Its name is below the box: press it to see the others that your workspace has. A larger model builds better, and costs more. A small one answers simple questions sooner.

Beside it, **Reasoning** says how long it thinks before it answers. **Default** is right most of the time. **High** helps with a workflow of many steps, but it is slower and costs more. [AI models](models.md) explains prices, and which are free.

## What it sees, and what it never sees

To do its work, it reads the steps of your workflows, the results of the tests, some rows of your tables and the names of your connections. These go to the company of the model you chose. With a model that runs on a machine of your own, they go nowhere else.

It never sees the passwords and keys of your connections. When it needs an account, the card **The assistant needs a connection** has a form, and what you write there goes to your server, encrypted, and not to the model.

> [!WARNING]
> Do not write a password or a key in the conversation. Everything you write there goes to the company of the model.

## Keep a long conversation useful

A model can only pay attention to a certain amount of text. The small ring below the box shows how full it is. When it is almost full, the assistant makes a summary of the older messages for itself. You still see them all.

To do it before, press the ring and choose **Summarize conversation**, where you can say what it must not forget. For a new subject, choose **Clear conversation** in the menu at the top. The messages go away, and what was built stays.

## When it does not finish

One message can take many actions, but not without end. When it reaches the limit, it says what is left: write "go on". If it repeats the same mistake, stop it, say what you see on the screen and what you expected, or choose a larger model.

It can be wrong, also when it sounds sure. Look at the result of the test before you publish: see [Test, publish and follow](runs.md).

## For technical people

The assistant can also be called from a terminal. The name `-` is the conversation of the workspace, without a workflow:

```bash
capi workflow assistant ask "Quote requests" "Make the phone required" --mode ask
capi workflow assistant ask - "Which workflows failed this week?" --mode plan
```

To let an AI agent of your own build here, see [Connect an AI agent](mcp.md).
