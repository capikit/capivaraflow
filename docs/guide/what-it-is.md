# What capivaraflow is

capivaraflow does repeated work for you, on a server that is yours. This page says what it can do, who it is for, and what the words on its screens mean.

## What it does

You say what you need in plain words. An assistant builds it while you watch, tests it and tells you what it made. When you like the result, you publish it. From then on it works by itself, at any hour, with nobody looking.

Four everyday situations:

- A customer asks for a quote on a form. The request goes into a table, and you get a message.
- Every Monday at 8, an e-mail tells you how many orders came in last week and which ones nobody has answered.
- Somebody on the team asks to buy something. A small purchase goes ahead. A large one waits for your yes or no.
- Your site stops answering in the middle of the night. You get a message when it goes down, and another when it is back.

![A workflow on the screen: its steps in order, joined by lines](../../internal/ui/web/static/guide/en/canvas.webp)

## Who it is for

- People who run a shop, an office or a small team, and see the same tasks come back every day. You do not need to know how to program.
- People who look after computers. The same place runs programs, gives them addresses and does tasks at set times.
- People who work for several clients. Each client can have a separate space, with its own data and its own people.

## What you need

capivaraflow is free. To work, it needs three things:

- A server: a computer with Linux that stays on all the time. It can be a machine you have, or one rented by the month.
- Somebody to install it there, once. [Install it](install.md) says what to type, step by step. If you would rather not, ask a person who looks after computers.
- A model of artificial intelligence, for the assistant. There are free ones, and others are paid for as you use them: see [AI models](models.md).

If somebody invited you to a server, all of this is ready. Go to [First steps](first-steps.md).

## The words you will meet

| Word | What it means |
|---|---|
| Assistant | The artificial intelligence you write to, which builds, tests, changes and explains |
| Workflow | A list of steps that run in order, such as "form sent, save the answers, send a message", also called an automation |
| Run | One time that a workflow did its steps, from the first to the last |
| Table | Rows and columns where information is kept, like a sheet of a spreadsheet |
| App | A screen made for people, with numbers, lists, charts, forms and buttons |
| Workspace | The space of a person or a team, with its own workflows, tables and apps, which people outside it do not see |
| Infrastructure | Programs that run on the server, and the addresses that lead to them. You can do everyday work without ever opening it |

Every other term is in [Words](words.md).

## Where your information stays

Tables, workflows, apps, conversations with the assistant and the history of runs stay on the server where capivaraflow is installed. The passwords and keys of the accounts you connect stay there too, encrypted, which means scrambled so that nobody can read them in a copied file.

The person who looks after the server can open its files and its backups, the safety copies. Your tables and conversations are in them, so let it be somebody you trust.

Information leaves the server in these cases:

- You write to the assistant, or a workflow has a step that uses artificial intelligence. The conversation and the parts of your work it needs go to the company that runs the model: the steps, the results of a test, some rows of a table. The passwords and keys you connected do not go.
- A workflow sends something because you asked for that, such as an e-mail or a row in an online spreadsheet.
- The person who looks after the server keeps a copy of the backups somewhere else.

The model can also run on a machine of your own. Then the conversation goes to that machine and to nobody else. [AI models](models.md) shows how.

## What it does not do

- It is not a finished program for one trade, such as accounting or a cash register. You make the pieces you need, and they work beside the programs you already have.
- It brings no artificial intelligence of its own. Somebody connects a model: free, paid, or on their own machine. Without one there is no assistant, and you build by hand.
- It has no mailbox and no phone number. To send a message, it uses an account that you connect.
- The assistant publishes nothing. It can be wrong, so you look at the result and decide when it starts to work.

## Where to go next

[First steps](first-steps.md) shows the screen, part by part. Then make [your first automation](first-automation.md): at the end you have a form that saves what people answer. After that, copy one of the [ideas](ideas.md).

When something does not go as you expected, [When something goes wrong](problems.md) explains the messages, and [Questions](questions.md) has short answers.

## For technical people

capivaraflow is one program for a Linux server. Start with [Install it](install.md) and [The capi command](cli.md). [Run a program](containers.md) and [Addresses and HTTPS](domains.md) show how it runs software, and [The REST API](api.md) is there for your own programs.
