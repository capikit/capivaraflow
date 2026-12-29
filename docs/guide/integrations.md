# Add integrations

An integration is a set of steps made for one service, such as a messaging app, an online spreadsheet or a shop. This page shows how to find one, install it, keep it current and remove it.

## What is already there

capivaraflow comes with the steps most work needs: starting at a time of day, forms, conditions, tables, e-mail, calls to web services, databases and code. [All the steps](steps.md) lists them.

What belongs to one company's service comes apart, as an integration. On the screen it is called a module. Your server downloads only the ones you install, so the list of steps stays short.

## Find and install one

The quickest way is from inside a workflow:

1. Open the workflow and choose **Step**.
2. Type the name of the service. If its integration is not installed yet, it appears under **More tools to install**.
3. Choose it. You see what it is for and, under **What it adds**, every step it brings.
4. Choose the line that says to install it. After a moment its steps appear in the same place, ready to use.

Only an administrator of the server can install. Everybody else sees the same description and is told to ask one. An integration serves every workspace of the server, so it is installed once.

An administrator can also see the whole list: in the menu under the initials, **Settings** → **Server** → **Modules**. Search for the service and choose **Install** beside it.

The assistant knows the list too, and can tell you which one your request needs.

> [!NOTE]
> Most integrations need an account at the service, and a connection that holds its key or your permission. See [Connect your accounts](connections.md).

## The official ones

These are made by the team of capivaraflow. Each one is signed: your server checks, before using it, that what it downloaded is exactly what the team published.

| For | Services |
|---|---|
| Messages | WhatsApp, Telegram, Slack, Discord, Microsoft Teams |
| E-mail and mailing lists | Gmail, Outlook, Brevo, Mailchimp |
| Calendars and contacts | Google Calendar, Google Contacts, Calendly |
| Spreadsheets and documents | Google Sheets, Microsoft Excel, Airtable, Google Docs, Notion |
| Files | Google Drive, OneDrive, Dropbox, Amazon S3 |
| Tasks and projects | Trello, Asana, ClickUp, monday.com, Todoist, Google Tasks, Microsoft To Do, Jira, Linear |
| Sales and payments | Shopify, Stripe, Mercado Pago, HubSpot, Pipedrive |
| Customers | Zendesk for support requests, Typeform for the answers to its forms |
| Social networks | Instagram, Facebook Pages, LinkedIn, X, YouTube |
| Code and servers | GitHub, GitLab, Sentry, PagerDuty, Jenkins, AWX |
| Language and pictures | DeepL for translations, OpenAI for pictures, ElevenLabs for the list of its voices |
| Weather and money | OpenWeather, and Frankfurter for exchange rates |

WhatsApp and Telegram can also start a workflow when a message arrives. The others only act when a workflow reaches their step. WhatsApp works with a business number of its official service, not with the app of your phone.

## When your service is not in the list

Many services can still be reached. If the service has an API, which is an address made for programs to talk to, the step **HTTP call** can use it. Give the assistant the address of the service's documentation and say what you want done.

For something you will use often, somebody technical can make an integration of your own: see [Write an integration](write-an-integration.md).

## Use one made by other people

Integrations made outside the capivaraflow team are called community modules. They are turned off until an administrator allows them.

1. Open **Settings** → **Server** → **Modules** and turn on **Community modules**.
2. Read the warning and choose **Allow**.
3. Paste the address of the module, which can be on GitHub, on GitLab or a .zip file, and choose **See module**. Nothing is installed yet.
4. Read what it shows: who it comes from, which addresses it can reach under **Reaches**, how many steps it adds and whether it asks for a password.
5. Tick the box that says you trust who made it, and choose **Install**.

Its steps then appear among the others, with the word **Community** beside them.

> [!WARNING]
> Nobody from capivaraflow checks a community module. It receives the data and the passwords you give it, and can send them to the addresses it reaches. Install only what comes from somebody you trust.

Turning **Community modules** off again only stops new ones. Those already installed keep working.

## Update one

Integrations never update by themselves. When a newer version of an official one exists, a button to update it appears beside it in **Settings** → **Server** → **Modules**. The server looks for news twice a day, and **Reload modules** looks at once.

If the new version causes trouble, the arrow beside it goes back to the version from before. For a community module, paste its address again and install it: the newer version takes the place of the old one.

## Remove one

Choose the bin beside it in the same list and confirm with **Remove**. You can install it again at any time.

An official integration is not removed while a workflow or a connection uses it: take it out of them first. A community one is removed even when workflows use its steps, which then fail until it is installed again. The exception is when it starts an active workflow: switch that workflow off before.

## For technical people

`capi admin module` lists the modules of a server and their versions. Installing and removing need a person signed in to the panel: a key for programs cannot do it. A server without internet can read the official modules from a folder: see [Settings of the server](configure.md).
