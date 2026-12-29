# capivaraflow guide

capivaraflow does repeated work for you: it watches, decides, writes, warns and keeps things running, on a server that is yours. You say what you need in plain words and an assistant builds it while you watch. This guide starts from zero, and goes as deep as running your own programs, using the API and writing integrations.

New here? Read [What capivaraflow is](what-it-is.md), then [First steps](first-steps.md). Came to install it or to use it from a terminal? Go to [Install it](install.md) and [The capi command](cli.md).

## Start here

For everyone. No technical knowledge needed.

- [What capivaraflow is](what-it-is.md): What it does, who it is for and the few words worth knowing.
- [First steps](first-steps.md): Sign in, find your way around and make it yours.
- [Your first automation](first-automation.md): Ask for one, test it and leave it working on its own.
- [Your first screen](first-screen.md): A form people fill in and a list that shows the answers.
- [Ideas to start with](ideas.md): Requests ready to copy, for sales, the office, money and technology.

## Automations

For everyone. How to build work that runs by itself, and how to look after it.

- [Ask the assistant](assistant.md): How to ask, what it may do on its own and how to correct it.
- [Build a workflow](workflows.md): Steps, connections between them and the canvas where you draw them.
- [When a workflow starts](triggers.md): At a time of day, when something arrives, or when somebody presses a button.
- [Use data from other steps](data.md): Take a name, a date or a total from one step to the next.
- [Test, publish and follow](runs.md): Try it safely, switch it on and see what each run did.
- [Forms and approvals](people.md): Ask people for information, or for a yes, in the middle of the work.
- [Connect your accounts](connections.md): Keep passwords and keys safe, and let steps use them.
- [Add integrations](integrations.md): Steps made for one service, installed when you need them.

## Data and screens

For everyone. Where information is kept, and how people see it.

- [Tables](tables.md): Keep information in rows and columns, fill it in and import a spreadsheet.
- [Build a screen](apps.md): Pages with numbers, charts, lists, forms and buttons.
- [Share an app](share-an-app.md): Decide who opens it and give it an address of its own.

## People and work

For everyone, and for whoever looks after a team.

- [Workspaces and projects](workspaces.md): Keep clients, teams and subjects apart, and put related things together.
- [Invite people](invite-people.md): Bring somebody in and choose what they may do.
- [Your account](account.md): Password, language, notices and keys for programs.
- [Agent rooms](rooms.md): Put several assistants and people to discuss a subject.

## Programs and addresses

For technical people. Run software on your own server and give it an address.

- [Run a program](containers.md): Containers: copies, health, updates, logs and limits.
- [Addresses and HTTPS](domains.md): Point a domain at a program or an app, with a certificate.
- [Jobs](jobs.md): Tasks that run until they end, by hand or at a set time.
- [Files and secrets](volumes-and-secrets.md): What outlives a program, and passwords that never show.
- [Make an image](images.md): Build your program's image from its code.
- [Deploy from git](deploy-from-git.md): Each push updates the program, by itself.
- [Firewall](firewall.md): Who may reach each address.

## Your server

For who installs capivaraflow and looks after it.

- [Install it](install.md): From an empty server to the first sign-in, with HTTPS.
- [Settings of the server](configure.md): The configuration file, the environment and what each part changes.
- [AI models](models.md): Which models the assistant and the steps use, paid, free or on your machine.
- [Backups](backups.md): What a backup holds, keeping a copy elsewhere and putting it back.
- [Update it](update.md): See what is new, update and what happens meanwhile.
- [Keep it safe](safety.md): What protects your data, and what is up to you.

## For developers

For technical people who automate capivaraflow itself or extend it.

- [The capi command](cli.md): Everything the screen does, from a terminal or a script.
- [Files instead of clicks](yaml.md): Workflows, tables, apps and programs as YAML files, kept in git.
- [The REST API](api.md): Call capivaraflow from your own programs.
- [Connect an AI agent](mcp.md): Let an outside agent build and run things, over MCP.
- [All the steps](steps.md): What each built-in step does.
- [Write an integration](write-an-integration.md): Turn an API into steps that anybody can use.

## Help

For everyone.

- [When something goes wrong](problems.md): What the message means, and what to do.
- [Questions](questions.md): Short answers to what people ask most.
- [Words](words.md): Every term of this guide, in one sentence.
