# Words

Every term of this guide, in one or two sentences and in alphabetical order. Look here when a page uses a word you do not know.

## A to C

| Word | What it means |
|---|---|
| Activity | The list of who created, changed, ran or published something in a [workspace](workspaces.md#see-who-did-what). |
| Administrator | A person who looks after the whole server: accounts, updates, backups. The **Admin** role is something else: it counts in one workspace only. |
| Agent | An AI model that does a task with a name and an instruction of its own. Agents talk in [rooms](rooms.md), and agents from outside connect [over MCP](mcp.md). |
| API | A way for programs to ask things of each other, as a screen is for people. A [REST API](api.md) does it through web addresses. |
| App | A [screen you make](apps.md) for your team or your customers, with lists, numbers, charts, forms and buttons. |
| App password | A separate password that a mail service creates for one program, such as capivaraflow. |
| Approval | A [step that stops the work](people.md) until somebody says yes or no. |
| Assistant | The artificial intelligence [you write to](assistant.md). It builds, tests, changes and explains. |
| Backup | A [copy of what the server keeps](backups.md), made to put back if something is lost. |
| Block | One part of an app: a list, a number, a chart, a form, a button. |
| Branch | In a workflow, one of the ways the work can follow after a condition. In git, a line of work kept apart from the others. |
| Build | To turn the code of a program into an [image](images.md). The server does this work. |
| Canvas | The area where the steps of a workflow are drawn, joined by lines. |
| Certificate | The proof that an address belongs to you. With it, browsers show the address as safe. |
| Condition | A question with the answer yes or no that decides what happens next, such as "is the total above 500?". |
| Config | Settings of a program, kept on the server, that everybody in the workspace may read. What is private goes in a secret. |
| Connection | An account, a password or a key that you [save once](connections.md), so that steps can use it. |
| Container | A [program running on the server](containers.md), kept apart from the others. |
| Context | For the command `capi`, a server where you signed in. |
| Copy | One of several equal containers of the same program, which share the visits. |
| Cron expression | Five short parts that say at which minutes, hours and days something repeats. [Ready ones](triggers.md#at-set-times) are there to copy. |
| CSV | A text file with rows and columns, which spreadsheet programs open and save. |

## D to H

| Word | What it means |
|---|---|
| Database | A program that keeps information in an organized way and answers questions about it, such as PostgreSQL. |
| Deploy | To put a new version of a program to work on the server. It can happen [each time the code changes](deploy-from-git.md). |
| DNS | The list that tells the whole internet which server each name leads to. You change your part of it where you bought the domain. |
| Dockerfile | A text file with the recipe to make an image. |
| Domain | A [name on the internet](domains.md), such as `example.com`, that leads to a server. |
| Draft | The version of a workflow that you are changing. It does not run by itself until you publish it. |
| Encrypted | Scrambled, so that only whoever has the key can read it. |
| Environment variable | A value given to a program when it starts, such as the address of a database. |
| Expression | What is written between `{{` and `}}`. In each run, a value from the [steps before](data.md) takes its place. |
| Feed | An address where a program can read the latest texts of a site. It is also called RSS. |
| Field | One piece of information with a name: a box in a form, or a setting of a step. |
| Firewall | The rules that say [who may reach an address](firewall.md). |
| Folder | A place inside a project where you keep some of its workflows and tables. |
| Form | A page with your questions. Each answer can start a workflow. |
| git | A program that keeps every version of a set of files. Programmers use it to work together on code. |
| Header | A line of extra information that goes with a call to an address, such as a password. |
| Health check | A question that the server asks a program from time to time, to know [whether it still works](containers.md#say-when-a-copy-works). |
| Helper | A small container that works beside a program, or prepares something before it starts. |
| History | The page with every run, and whether it worked. |
| HTML | The language that web pages are written in. |
| HTTP and HTTPS | The way browsers and servers talk to each other. With the S, nobody on the way can read what passes. |

## I to O

| Word | What it means |
|---|---|
| Image | A file with a program and all it needs to work. Every container starts from [an image](images.md). |
| IMAP | The way a program reads a mailbox. |
| Infrastructure | The programs that run on your server, their addresses, files and passwords. |
| Integration | A set of [steps made for one service](integrations.md), such as a calendar or a shop. On some screens it is called a module. |
| Invitation | A link that lets one person [create an account](invite-people.md) on the server. |
| Item | One of the things that pass from step to step, such as one customer, one order or one row. |
| Job | A program that does a task and [ends](jobs.md), when you ask or at a set time. |
| JSON | A way to write information as text, with names and values, that programs understand. |
| Key | A long password made for a program. An [API key](account.md#keys-for-programs) of capivaraflow lets a program act as you. |
| Kind | In files and commands, what a thing is: a container, a domain, a job, a volume. |
| Log | The lines that a program writes while it works. They tell what it did and what went wrong. |
| Loop | A part of a workflow that repeats, once for each item or group of items. |
| Markdown | Plain text with a few marks for titles, bold and lists. |
| Master key | The key that opens all the passwords kept on the server. Without it nobody reads them again, not even from a backup. |
| MCP | The way an AI agent from outside [uses capivaraflow](mcp.md) to build and run things. |
| Member | A person who takes part in a workspace. |
| Model | The artificial intelligence that reads and writes text. The assistant needs [one to think with](models.md). |
| Module | Another name for an integration. |
| Node | The word that the REST API uses for a step. |
| Owner | The person a workspace belongs to: who created it, or somebody [it was passed on to](workspaces.md#leave-a-workspace-or-pass-it-on). There is one in each. |

## P to S

| Word | What it means |
|---|---|
| Panel | The screens of capivaraflow itself, where you sign in and work. |
| Path | What comes after the name in an address. In `example.com/menu`, it is `/menu`. |
| Personal link | An address that opens an app for [one person without an account](share-an-app.md). You can cancel it. |
| Port | A number that says which program of a server a visit is for, as the number of a room does in a hotel. |
| Project | The workflows, tables, apps and programs of one subject, [put together](workspaces.md) inside a workspace. |
| Provider | The company, or the program on your own machine, that runs an AI model. |
| Proxy | A server that receives the visits first and passes them on to another. |
| Publish | To make the version you are working on the one that [runs by itself](runs.md). |
| Push | In git, to send your latest changes to the place where the code is kept. |
| Recipe | A short text that says what an [image](images.md#what-a-recipe-may-have) needs, instead of a Dockerfile. |
| Record | One line of the DNS, which says where one name leads. |
| Registry | A place on the internet that keeps images ready to download. |
| Repository | The files of a program kept with git, with all their versions. |
| Request | One call from a program or a browser to an address. The answer comes back to whoever called. |
| Restore | To put a [backup](backups.md#put-a-backup-back) in the place of what is on the server. |
| Role | What a person [may do in a workspace](invite-people.md#what-each-role-may-do): **Viewer**, **Editor**, **Admin** or **Owner**. |
| Room | A [conversation](rooms.md) where people and several agents take part. |
| root | The user of a Linux computer who may do everything on it. |
| Row and column | A table has a row for each thing, such as a customer, and a column for each detail, such as the phone. |
| Run | One time that a workflow worked, from its first step to its last. |
| Schedule | The times at which something starts by itself, such as every Monday at 8. |
| Script | A text file with commands that run one after the other. |
| Secret | A password or key that the server [keeps for a program](volumes-and-secrets.md) and does not show again. |
| Server | The computer where capivaraflow is installed. It stays on, so that the work goes on without you. |
| Service | What another company or program does for you at a distance, such as e-mail or payments. In infrastructure files, one name for all the copies of a program. |
| Session | The time between signing in and signing out, on one browser. |
| Signature | A mark on a file or a message that proves who sent it, and that nobody changed it. |
| Simulate | To try a workflow [without sending or changing anything](runs.md#see-what-it-would-do-without-doing-it). |
| SMTP | The way a program sends e-mail. |
| SQL | The language for asking a database for information, or for changing it. |
| SSH | A safe way to give commands to another computer. |
| Step | One action of a workflow, such as sending an e-mail or saving a row. [All the steps](steps.md) lists them. |
| sudo | Written before a command, it runs the command as the administrator of that computer. |
| System | The workspace of capivaraflow itself, which only administrators see. |

## T to Y

| Word | What it means |
|---|---|
| Table | Rows and columns where [information is kept](tables.md), like a sheet of a spreadsheet. |
| Template | A ready starting point for a program, such as a database or a site. |
| Terminal | A window where you type commands instead of choosing buttons. |
| Test run | A run that you start to see whether the draft works. It acts for real: an e-mail in it is sent. |
| Token | For an AI model, a piece of a word: providers count and charge text in tokens. For a program, another name for a key. |
| Trigger | The first step of a workflow, which says [when it starts](triggers.md). |
| Update | A [new version](update.md) of capivaraflow, which an administrator installs. |
| Version | How a workflow or a program was at one moment, kept so that you can go back to it. |
| Volume | A folder that the server [keeps for a program](volumes-and-secrets.md). It stays when the program is replaced. |
| VPN | A private way into a network from outside, as if you were there. |
| Webhook | An address that another system calls to say that something happened, such as a sale. The call starts a workflow. |
| Workflow | [Steps that run in order](workflows.md), by themselves. It is also called an automation. |
| Workspace | The space of [one client, company or team](workspaces.md), apart from all the others. |
| XML | An older way to write information as text, with a name around each part. |
| YAML | A way to write settings as [text that people can read](yaml.md), used to keep workflows and programs as files. |
