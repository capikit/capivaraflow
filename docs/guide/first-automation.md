# Your first automation

You will ask for a form where customers request a quote, and each answer will be saved in a table. At the end it works by itself, and you know how to ask for the next one.

## Before you start

The assistant needs a model, the artificial intelligence it thinks with. When the workspace has none, the conversation shows **Connect an AI provider**. The owner of the workspace does this once. In a workspace of your own, that is you. There are free options: see [AI models](models.md).

## Ask for it

This is the request. You can change it, and you can write it in your own language.

```text
I want a form where customers ask for a quote: name, phone and what they need. Save each answer in a table called Quotes.
```

1. Open **Automations**, and put the request in the box at the top of the page.
2. Press **Build it**. A new workflow opens, with the conversation beside it.
3. Watch the steps appear, while the conversation says what the assistant is doing. On a phone, the conversation covers the screen, and the X shows the steps. You can leave the page and come back: the work goes on.
4. Read the last message. It says what was made, what the tests showed and the address of the form.

![The assistant building the workflow of the quotes: the steps on one side, the conversation on the other](../../internal/ui/web/static/guide/en/assistant-asks.webp)

You get two steps. **On form sent** shows the form to customers, and starts the workflow each time somebody sends it. **Add rows** saves the answers as a new row of the table.

## What the assistant may ask

It asks only for what it cannot decide by itself. The question appears as a card in the conversation, and the work waits for you.

| What the card says | What to do |
|---|---|
| **The assistant has questions** | Choose an option or write your answer, and press **Answer**. With **Skip**, it decides and tells you what it chose |
| **The assistant needs a connection** | Fill in the account or the key it needs. The assistant never sees what you write there |
| **The assistant wants to run a test with real side effects** | The test would really send or change something. Press **Allow run**, or **Reject** and say why |

The last card does not come before every test. In the mode it starts in, **Autonomous**, the assistant sends an e-mail or saves a row in a test without asking. To be asked each time, choose **Ask first** below the box where you write: see [how much it does on its own](assistant.md#choose-how-much-it-does-on-its-own).

## See what the test did

The assistant tests what it builds, with answers it makes up. After a test, each step that worked has a green dot. On a computer it also says how many items it passed on. Here an item is the answer of one customer.

1. Double-click the step that saves the row. On a phone, tap it once.
2. Look at **Output**. It has what the step gave: the row that was saved.
3. Press the X to close the step.

![The result of a test: the step that saves the row, open, with what it gave](../../internal/ui/web/static/guide/en/test-run.webp)

You can also fill in the form yourself before you publish it: choose **Test run**, then **Open the form**. A line at the top of the page says that it is a test form.

> [!NOTE]
> A test is real: it leaves its row in the table. To take the row out, open **Data** on a computer, press the three dots at the end of the row and choose **Delete row**.

## Put it to work

Until you publish, the form is a draft, and its address says that there is no form there.

1. Close the conversation with its X. It lies over the buttons at the top, and nothing in it is lost: the round button opens it again.
2. Press **Publish**, at the top. On a phone, it is the arrow that points up. The switch **Active** turns on: from now on, each form sent starts the workflow.
3. Open the address of the form, from the assistant's last message or from the first step, in **Address of the form**. Fill it in as a customer would, and send it. The page answers **Thank you! Your answer was sent.**
4. Open **Data** and choose the table `quotes`. Your answer is in the last row.
5. Open **History**. The run is at the top, with **Succeeded**. Press it to see what each step did.

![The table of quotes, with one row for each answer](../../internal/ui/web/static/guide/en/table.webp)

Now give the address to your customers: on your site, in a message, on a card at the counter. Whoever has it can send an answer, without an account.

## Get an e-mail for each request

Open the conversation again, and write:

```text
Send me an e-mail each time a customer asks for a quote, with what they wrote.
```

1. The card **The assistant needs a connection** appears. Fill in the account that sends the messages: [Connect your e-mail](connections.md#connect-your-e-mail) says what to write for Gmail, Outlook and other mail.
2. If the assistant asks which address receives them, write yours.
3. Wait for the test. An e-mail with made-up answers arrives in your mailbox.
4. Press **Publish changes**. From now on, every form sent saves a row and sends you a message.

## The buttons at the top

On a phone they show only their icons, and **Undo** is under **More**, the three dots.

| Button | What it does |
|---|---|
| **Test run** | Tries the workflow as it is on the screen, before you publish it. It offers **Open the form**, and what you send there starts the test |
| **Publish** | Makes this version the one that works, and switches the workflow on |
| **Publish changes** | Appears after a change. Until you press it, the version published before goes on working |
| **Active** | The switch that stops the workflow and starts it again. While it is off, the form does not open |
| **Undo** | Takes back the last change, yours or the assistant's |

## When it is not what you wanted

Say so in the conversation, as you would to a person: "nobody can leave the phone empty", "ask for the day they need it", "send me an e-mail too". The assistant changes the workflow and tests it again. Then press **Publish changes**.

- It understood something else: press **Edit message**, the pencil under your message, and write it in another way. On a computer, the pencil appears when you point at the message. What was built stays, and the assistant goes on from there.
- You want it to stop now: press **Stop**.
- You want the workflow as it was before: press **Undo**.
- You would rather change it by hand: open the step and change what is in it. [Build a workflow](workflows.md) shows how.
- A run failed: open it in **History** and ask the assistant "why did this run fail?". [When something goes wrong](problems.md) explains the messages.

## What to do now

Make [your first screen](first-screen.md), where your team sees the quotes and marks the ones already answered. [Forms and approvals](people.md) has more about forms, and [Ask the assistant](assistant.md) about how to ask.
