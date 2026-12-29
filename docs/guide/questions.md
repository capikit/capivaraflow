# Questions

Short answers to what people ask most, before they start and in everyday use. Each one has a link to the page that says more.

## Before you start

### Do I need to know how to program?

No. You say what you need, and the [assistant](assistant.md) builds it. You can also build by hand, choosing steps and filling in fields. Code is there for those who want it.

### What does it cost?

capivaraflow is free, with an open license. What may cost money is around it: the server where it runs, when you rent one, the company of the [AI model](models.md) and the services you connect. Some models are free, or run on a machine of yours.

### What do I need to use it?

To use it, a browser and an account that somebody made for you. To [install it](install.md), a computer or a rented server with Linux.

### Does it work with my computer off?

Yes. Workflows run on the server, not on your computer. If you installed capivaraflow on your own computer, then that one has to stay on.

### Can I use it on my phone?

Yes, in the browser of the phone, with the same address and account. There is no app to download from a store. The browser can put an icon for it on the home screen.

### In which languages does it work?

The screen is in English, Portuguese and Spanish, and each person [chooses one](account.md#choose-the-language-and-the-colors). The assistant answers in the language you write to it.

## The assistant and your data

### Can I use it without artificial intelligence?

Yes. Without a model there is no assistant, and the steps that use AI do not work. Everything else does, built [by hand](workflows.md).

### Is my data sent anywhere?

It stays on your server, except when you use something that sends it. The assistant, the rooms and the steps with AI send what they need to the company of the model you chose. A workflow sends what you told it to send. The people who make capivaraflow receive nothing. [What capivaraflow is](what-it-is.md#where-your-information-stays) has the whole list.

### Can the assistant see my passwords?

No. When it needs an account, it opens a form, and what you write there is kept encrypted on the server. The assistant only knows the name of the [connection](connections.md). Do not write passwords in the conversation itself.

### Does the assistant do things without asking me?

At first, yes: it builds and tests on its own, and a test that sends an e-mail really sends it. It asks before it deletes something. To be asked before each change and each test too, choose **Ask first** below the message box. The page about the assistant says [what each choice allows](assistant.md#choose-how-much-it-does-on-its-own). In none of them does it publish a workflow. You do.

## Every day

### Can I undo?

In a workflow and in an app, **Undo** takes back your last changes and the assistant's. An app also keeps [its last 30 versions](apps.md#go-back-to-a-version). The versions of a workflow that you published are kept too, and you can [go back to one](workflows.md#take-back-a-change). What you delete does not come back, except from a [backup](backups.md) of the whole server.

### Can two people work at the same time?

Yes, and each one sees what the other changes. If both change the same workflow at the same moment, one of them gets a message, so nothing is lost without a warning.

### How many workflows can I have?

As many as you want. What has a limit is the work at the same moment: the server does 8 runs at a time, and the others wait a little. The [history](runs.md) keeps the runs of the last 30 days.

### Can I bring in my spreadsheet?

Yes. Save it as a CSV file and [import it into a table](tables.md#import-a-spreadsheet). To keep using an online spreadsheet, connect it with an [integration](integrations.md).

### Does it work with the programs I already use?

With many of them. There are [integrations](integrations.md) for e-mail, calendars, spreadsheets, messages, sales and more. Another program can be reached when it has an API, an address made for programs to talk to.

### How will I know that something failed?

The page **Automations** shows a notice when a workflow keeps failing. You can also be told [by e-mail or by message](runs.md#be-told-when-something-fails). [When something goes wrong](problems.md) explains the errors.

## People and the outside

### Can my customers use a screen without an account?

Yes. An app can be open to anyone who has its address, or only to people who received a personal link. See [Share an app](share-an-app.md).

### Can I use an address with my own name?

Yes, if you have a domain, such as example.com. An app or a program can answer at an address like `quotes.example.com`, with HTTPS. See [Addresses and HTTPS](domains.md).

### Can I take my things with me?

Yes. Tables leave as CSV files. Workflows, apps and tables also leave as [text files](yaml.md) that another capivaraflow reads, and a [backup](backups.md) holds the whole server.

### Is capivaraflow finished?

It is before version 1: it works and is tested, and things may still change from one version to the next. [Updates](update.md) keep your data. Even so, keep copies of what you cannot lose.
