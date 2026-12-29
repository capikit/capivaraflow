# All the steps

Every step that comes with capivaraflow, what it does and the name it has in files. Use this page to find out whether something can be done without writing code, or to look up a name while you write a workflow as a file.

The groups are the ones you see when you choose **Add step** in a workflow. What belongs to one company's service, such as a messaging app or an online spreadsheet, comes in [integrations](integrations.md), which you install when you need them.

## Start the workflow

Every workflow begins with one of these. [When a workflow starts](triggers.md) helps you choose.

| Step | In files | What starts it |
|---|---|---|
| **On a schedule** | `trigger.schedule` | A time of day, or every so many minutes |
| **On form sent** | `trigger.form` | Somebody fills in a form that capivaraflow shows |
| **When an e-mail arrives** | `trigger.email` | A new message in a mailbox |
| **On new feed entries** | `trigger.feed` | A site publishes something new |
| **On webhook** | `trigger.webhook` | Another program calls an address |
| **When the code changes** | `trigger.git` | A push, a tag or a request to join code |
| **When called by another workflow** | `trigger.called` | Another workflow, or a button of an app |
| **When a workflow fails** | `trigger.error` | A run of another workflow ends with an error |
| **Run manually** | `trigger.manual` | You, with a button |

## Conditions and loops

| Step | In files | What it does |
|---|---|---|
| **Condition** | `core.if` | Sends each item down one of two paths |
| **Route by rules** | `core.switch` | Sends each item down the first path whose rule it meets |
| **Filter** | `core.filter` | Lets through only the items that meet a condition |
| **Loop in batches** | `core.loop` | Repeats some steps for a few items at a time |
| **Join branches** | `core.merge` | Puts two paths together again |
| **Wait** | `core.wait` | Stops for a while, until a date, or until an address is called |
| **Ask for approval** | `core.approval` | Stops until a person says yes or no |
| **Call workflow** | `flow.call` | Runs another workflow and goes on with what it gives back |
| **Stop with error** | `core.stop` | Ends the run as failed, with a message of yours |
| **Pass through** | `core.noop` | Does nothing. It keeps a place, or marks an end |

## Change data

| Step | In files | What it does |
|---|---|---|
| **Set fields** | `core.set` | Adds fields to each item, or changes them |
| **Rename fields** | `core.rename` | Gives fields other names |
| **Change text** | `core.text` | Cuts, replaces or trims a text, or changes its case |
| **Date and time** | `core.datetime` | Reads and writes dates, adds days, says how long between two |
| **Expand list** | `core.splitOut` | Makes one item of each element of a list |
| **Group into one** | `core.aggregate` | Makes one item with the list of all of them |
| **Group and summarize** | `core.summarize` | Counts, adds and averages by group |
| **Sort** | `core.sort` | Puts the items in order |
| **Limit** | `core.limit` | Keeps the first or the last ones |
| **Remove duplicates** | `core.dedupe` | Keeps one of each |
| **Compare lists** | `core.compare` | Says what is only in one list, only in the other, equal or different |
| **CSV** | `core.csv` | Reads or writes the text of a spreadsheet saved as CSV |
| **JSON text** | `core.json` | Reads or writes JSON |
| **XML** | `core.xml` | Reads or writes XML |
| **Read HTML** | `core.html` | Takes values out of a web page, or only its text |
| **Markdown** | `core.markdown` | Turns Markdown into HTML, or the other way round |
| **Make a file** | `core.fileMake` | Makes a file of a text, of JSON or of rows |
| **Read a file** | `core.fileRead` | Reads a file that came with an item |
| **Encode and hash** | `core.crypto` | Signs, encodes and decodes a text, and makes random ones |
| **Signed token (JWT)** | `core.jwt` | Makes and checks signed tokens for APIs |

## Tables

These work with the [tables](tables.md) of your workspace.

| Step | In files | What it does |
|---|---|---|
| **Add rows** | `table.insert` | Adds a row for each item |
| **Read rows** | `table.query` | Brings rows, or counts and adds them |
| **Change rows** | `table.update` | Changes the rows that meet the conditions |
| **Add or update rows** | `table.upsert` | Changes the row with the same key, or adds it |
| **Remove rows** | `table.delete` | Removes the rows that meet the conditions |

## AI

These send a text to a model and use what it answers. They need a provider: see [AI models](models.md).

| Step | In files | What it does |
|---|---|---|
| **AI: prompt a model** | `ai.llm` | Sends your instructions and gives back the answer |
| **AI: pull out information** | `ai.extract` | Reads a text and fills in the fields you list |
| **AI: sort into categories** | `ai.classify` | Puts each item in one of your categories, each with a path of its own |
| **AI: detect sentiment** | `ai.sentiment` | Says whether a text is positive, neutral or negative |
| **AI: summarize** | `ai.summarize` | Makes a short text of a long one |
| **AI: translate** | `ai.translate` | Writes a text in another language |
| **AI: agent with tools** | `ai.agent` | Gives a model a task and lets it use workflows and web addresses to do it |

## Web, e-mail and code

| Step | In files | What it does |
|---|---|---|
| **HTTP call** | `http.request` | Calls an API or a web page |
| **Read a news feed** | `core.feed` | Brings the entries of a feed |
| **Answer the request** | `core.respond` | Chooses what the program that called the webhook receives |
| **Send e-mail** | `email.send` | Sends a message from your mail account |
| **Read e-mails** | `email.read` | Brings the latest messages of a mailbox |
| **Code** | `core.code` | Runs code of yours, in JavaScript, Python, Go and other languages |

## Databases of your own

| Step | In files | What it does |
|---|---|---|
| **PostgreSQL: run SQL** | `postgres.query` | Runs SQL and brings the rows |
| **MySQL: run SQL** | `mysql.query` | Runs SQL and brings the rows |
| **MongoDB: read or write** | `mongodb.run` | Finds, adds, changes and deletes documents |
| **Redis: read or write** | `redis.run` | Reads and changes values, lists and counters |

## Infrastructure

These act on the programs of your server.

| Step | In files | What it does |
|---|---|---|
| **Get the code** | `git.fetch` | Brings the files of a repository to a volume |
| **Apply files** | `infra.apply` | Makes the workspace as the files of a folder say. See [Deploy from git](deploy-from-git.md) |
| **Build image** | `image.build` | Builds an image and waits for the end |
| **Infrastructure action** | `infra.action` | Restarts a container, takes it back to an earlier version, runs a job |
| **Run job** | `job.run` | Runs a job and goes on with its result |
| **Container** | `container.manage` | Starts, stops and removes containers during a run |
| **Container image** | `container.image` | Downloads, lists and removes images |

The next ones declare a resource. It is made or changed when you publish the workflow, and from then on it is changed only there. Taking the step out deletes nothing.

| Step | In files | What it declares |
|---|---|---|
| **Container** | `infra.container` | [A program kept running](containers.md) |
| **Domain** | `infra.domain` | [An address](domains.md) |
| **Job** | `infra.job` | [A task that runs until it ends](jobs.md) |
| **Volume** | `infra.volume` | [Files that stay](volumes-and-secrets.md) |
| **Secret** | `infra.secret` | The names of a secret's keys, never their values |
| **Config** | `infra.config` | Settings anyone in the workspace may read |
| **Service** | `infra.service` | One name for the copies of a program |
| **Network** | `infra.network` | A network of its own for some containers |

## Other servers (SSH)

These act on a machine of yours through SSH, the way administrators enter a server from afar. Most of them describe how something should be, and change it only when it is not so: running one of those twice is safe. **SSH: run command** is different, and runs its command every time.

| Step | In files | What it does |
|---|---|---|
| **SSH: run command** | `ssh.command` | Runs a command |
| **SSH: file** | `ssh.file` | Keeps a file or a folder as described |
| **SSH: line in a file** | `ssh.line` | Keeps one line in a file, or out of it |
| **SSH: packages** | `ssh.package` | Installs or removes programs of the system |
| **SSH: system service** | `ssh.service` | Keeps a service running or stopped |
| **SSH: scheduled command** | `ssh.cron` | Keeps a command in the machine's own schedule |
| **SSH: firewall rule** | `ssh.firewall` | Opens or closes a port |
| **SSH: user account** | `ssh.user` | Keeps a user, its groups and its keys |

## Docker on another machine

capivaraflow runs containers by itself. These are for a machine of yours that already runs Docker, reached with a connection of the type Docker host.

| Step | In files | What it does |
|---|---|---|
| **Docker host: container** | `docker.container` | Runs, stops, updates and removes a container |
| **Docker host: command** | `docker.exec` | Runs a command inside one |
| **Docker host: image** | `docker.image` | Downloads, lists and removes images |
| **Docker host: network** | `docker.network` | Makes and removes networks |
| **Docker host: volume** | `docker.volume` | Makes and removes volumes |

## See every setting of a step

From a terminal, `capi explain` lists the steps your server has, with the ones that integrations brought, and shows the settings of one with an example:

```bash
capi explain types
capi explain table.insert
```

In a file, the name goes in `type:` and the settings go in `with:`. [Files instead of clicks](yaml.md) shows whole examples.
