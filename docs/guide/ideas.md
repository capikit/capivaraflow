# Ideas to start with

Requests ready to copy to the assistant, for sales, the office, money and technology. Change the names, the hours and the values to yours, and write them in your own language if you like.

## How to use them

1. Copy a request and put it in the box of **Automations**, the first page. Press **Build it**.
2. For a screen, a program or a question, press the round button at the bottom right instead, and write there.
3. Answer what the assistant asks, such as which account to use.
4. Look at the result. When it is a workflow, press **Publish** to put it to work.

Under each request is what it needs. An account, such as your e-mail, is connected once: see [Connect your accounts](connections.md). An integration is a group of steps made for one service, such as Telegram, and an administrator of the server installs it: see [Add integrations](integrations.md).

> [!TIP]
> When a request sends messages to other people, write it in the conversation of the round button. Before you send it, press **Autonomous**, under the box, and choose **Ask first**. The assistant then asks you before each change, and before a test that really sends something.

## Sales and customers

Bookings, without paper:

```text
I want a form where customers book a table: name, phone, day, time and number of people. Save each booking in a table and send me an e-mail when one arrives.
```

It needs an e-mail account that sends the message.

Prices asked by e-mail, answered with your approval:

```text
When an e-mail arrives asking for a price, write an answer with what is in my table Products and send it to me to approve. After I say yes, send it to the customer.
```

It needs your e-mail account, to read and to send, and the table with the products.

Messages that arrive when the shop is closed:

```text
When somebody writes to our WhatsApp before 8 in the morning or after 6 in the evening, answer that we open at 8. Save the message in a table, so that we can call back.
```

It needs the WhatsApp integration and a business number on the WhatsApp Business Platform. The app on your phone is not enough.

The numbers of the week:

```text
Every Monday at 8, send me an e-mail with how many quotes arrived last week, and the name and phone of the ones nobody answered yet.
```

It needs an e-mail account and the table from [Your first screen](first-screen.md).

A page about your business, open to everybody:

```text
Make a page that anybody can open, with our menu, our address, our opening hours and a form to write to us. Save the messages in a table that only my team sees.
```

It needs no account. Ask for it with the round button.

## Office

Days off, asked and answered in one place:

```text
I want a form where my team asks for days off: name, e-mail, first day, last day and reason. Send it to me to approve or refuse, tell the person by e-mail and keep them all in a table.
```

It needs an e-mail account.

The day ahead:

```text
Every weekday at 7 in the morning, send me an e-mail with what is in my Google Calendar for the day, in order, with the time and the place.
```

It needs the Google Calendar integration, your Google account and an e-mail account. The first time, somebody technical prepares the access at Google.

What is broken, on the board where the team works:

```text
I want a form where the team says what is broken in the shop: what it is, where and how urgent. Make a card in our Trello for each one, with the urgent ones at the top of the list.
```

It needs the Trello integration and your account there.

News, without the ones you have already read:

```text
Every morning at 7, get the news from these two sites, keep only what is about coffee, never the same one twice, and write two lines about each. Make a page where I read the news of the day on my phone.
```

It needs two sites that offer a feed, which is a list of their news made for programs. Write their addresses in the request.

Stock that warns you before it runs out:

```text
Make a screen where my team keeps the stock: product, how many there are and the least we should have. Every Friday at 5 in the afternoon, send me by e-mail the products that are below that.
```

It needs an e-mail account.

> [!NOTE]
> The steps that read e-mail work with the text of the messages. They do not open a file that comes attached. **Send e-mail** can send one that a step before it made, with **Make a file**.

## Money

The expenses of the shop, written down as they happen:

```text
Make a screen to write down the expenses of the shop: day, value, what it was and the kind, such as supplies, rent or salaries. Show the total of the last 30 days and a chart with the total of each kind.
```

It needs no account. Ask for it with the round button.

Purchases that wait for your yes:

```text
I want a form to ask for purchases: what it is, how much it costs and who is asking. Up to 500 is approved right away, above that I get an e-mail to approve or refuse, and all of them stay in a table as approved, refused or automatic.
```

It needs an e-mail account.

Bills before they are late:

```text
I have a table called Bills, with the supplier, the value, the day it is due and whether it was paid. Every morning at 8, send me by e-mail the ones due in the next three days that nobody paid, and nothing when there are none.
```

It needs an e-mail account and the table. You can [bring it from a spreadsheet](tables.md).

The dollar and the euro:

```text
Every weekday at 9, save how much the dollar and the euro are worth in my currency, and tell me on Telegram when one of them moves more than 2% in a day. Make a screen with the values of the day and a chart of how they changed.
```

It needs two integrations. Exchange rates asks for no account. Telegram asks for a bot, the kind of account it gives to programs.

What came in today:

```text
Every night at 11, get the payments approved today in Mercado Pago, save them in a table without repeating any and send me the total by e-mail.
```

It needs the Mercado Pago integration, your account there and an e-mail account. With Stripe it is the same: change the name in the request.

## Technology and servers

A site that stops answering:

```text
Every 5 minutes, see if https://example.com answers. When it stops, tell me on Telegram, only once, and tell me again when it is back.
```

It needs the Telegram integration and a bot there.

A disk that is filling up:

```text
Every hour, connect to my server and see how much disk space is free. When less than 10% is left, send me an e-mail with the folders that take the most space.
```

It needs an SSH connection, the way to run commands on another computer, and an e-mail account. The assistant asks you before it tests, because the step runs on your server.

The open work of a project:

```text
Every weekday at 9, send to our Slack channel the open issues of our GitHub project, the oldest first, with who opened each one.
```

It needs the GitHub and Slack integrations, with an account in each.

A database for your programs:

```text
Run a PostgreSQL database on this server, with its password kept as a secret, and tell me how my programs connect to it.
```

It needs no account. Ask for it with the round button. The assistant shows what it will create, and an owner or administrator of the workspace approves it. [Run a program](containers.md) explains the rest.

What went wrong lately:

```text
Which of my workflows failed this week, and why? Tell me what to do about each one.
```

It needs no account. Ask it with the round button.

## When your idea is not here

Say what you want to happen, when, and who should know about it. When there is no step for a service, the assistant can call it over the internet, if the service offers that. If something cannot be done, it says so and offers the closest thing that works. [Ask the assistant](assistant.md) has more about asking well.
