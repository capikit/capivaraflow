# The AI assistant

The assistant builds workflows by chatting with the user while they watch the canvas.
It lives in [`internal/agent`](../internal/agent).

## Two kinds of conversation

The round button in the corner of every screen (the dock, see
[frontend.md](frontend.md#assistant-dock)) opens the assistant:

- **In a workflow's editor** it is that workflow's conversation
  (`/workflows/{id}/conversation…`), one per person and workflow, with every tool.
- **Anywhere else** it is the **workspace assistant** (`/assistant/conversation…`), one
  conversation per person and workspace (`Store.ConversationForWorkspace`: a
  conversation whose `workflow_id` is empty, so no schema change). It belongs to no
  workflow: it opens the one it is to work on (`open_workflow`, by id, name or words of
  the name) or makes a new one (`create_workflow`), and the tools that read, change and
  test a workflow then work on that one until it opens another
  (`internal/agent/openflow.go`). The one it had open is opened again at the next
  message, so "now make it run at 9" needs no search. Its approvals and questions say
  which workflow they are about. Each message carries `page {kind, id, name, path}`, the screen it was
  written from (the browser takes it from the address and the page title); the hidden
  context note says `screen: app "Sales" (id sales) at /apps/sales/edit`, so "this app"
  means the open one. Its events go to the conversation's own topic
  (`eventbus.ConversationTopic`, streamed at `/assistant/events` to that person only),
  and its questions and approvals can be answered only by that person or a workspace
  administrator (as a room's are by the room's creator). When it saves a workflow, an
  app, a table or infrastructure, the screen showing it loads again
  (`onAssistantChange`). From the CLI the workspace assistant is `-`:
  `capi workflow assistant ask - "…"`.

## Turn loop

1. `Agent.Send` stores the user's message and starts a goroutine for the turn. Each
   conversation has at most one active turn; `Stop` cancels it.
2. `loop()` resolves the provider and model (per message, chosen in the UI). It then
   streams the model's answer with the tool list and runs the requested tools. Tool
   results are fed back until the model stops calling tools or the iteration limit
   is hit.
   An answer that began and then stopped coming, or that ended in the middle
   (`llm.StallError`), is asked again, up to three times a turn (`maxStalls`): nothing of it was kept, what the turn already did
   stays done, and the screen drops the half it showed (`agent.retry`, reason `stalled`).
   A step that no model of the list began to answer (`llm.SilentError`, a hosted queue
   that is full) is asked again too, up to three times (`maxSilent`).
   In a list of models (`a, b, c`) one that is not there for the account (HTTP 404) gives
   its place to the next, like one that is busy. A hosted model that is not the last of
   the list has one minute to begin; one that was busy or silent is asked after the
   others for three minutes, so the next steps do not wait for it again
   (`internal/llm/models.go`, `limits.go`). The message records the model that answered.
   A request larger than the account's plan takes in a minute (a small free plan:
   `llm.TooLarge`) goes to the next model of the list or, when there is none, is made
   smaller and sent again (`tighten`, up to three times; `agent.retry`, reason
   `smaller`). The limit is remembered for 30 minutes per key and model, in memory.
   A list or object sent as JSON text that does not parse comes back saying where it
   breaks, instead of a type error the model would answer with the same text.
3. Every step (text, thinking, tool call, tool result) is persisted as `llm.Part`s and
   published on the event bus, so the UI renders it live and after a reload.

The system prompt (`prompt.go`) is stable so providers can cache it. It says what a good
result is, how workflows work, where things belong and how to go about it, and ends with
one line for each step type there is (`stepIndex`), so the model never has to guess that
a step exists. What only one tool needs is in that tool's description, in `app_guide` or
in `infra_kinds`. Per-turn facts travel in a hidden context note: the mode, the graph's
revision and the moment **on the clock of whoever writes** (`clock.go`): the browser and
`capi` send their time zone with each message (`timezone`), so "every Monday at 8" is
their 8 o'clock, not the server's.

**A process of its own (optional).** The model loop of a turn (`runTurn` in `turn.go`)
needs the server only through the small `host` interface: the plan, the history, saving
a message, publishing an event, running a tool, summarising. With the setting
`roles.assistant: process` (default `together`) the server starts the same binary as an
assistant process and the loop runs there, talking to the server over a local socket
(`remote.go`, `internal/rolelink`); tools, storage and approvals stay in the server. A
turn that finds no such process runs in the server. Subagents, external coding agents
and summaries always run in the server. See
[architecture.md](architecture.md#the-assistant-role-agentturngo-agentremotego-approlesgo).

## The look at the end of a turn

A model ends a turn on its own story of it: "tested and working" of steps no test ran,
"every Monday" of a schedule that fires each hour. So a turn that changed something does
not end on that story (`internal/agent/lookover.go`). The turn first gets the facts the
platform is sure of, next to the person's last message:

- when each workflow starts, in words ("every Monday at 08:00, America/Sao_Paulo"), what
  a caller gets, and that a draft does nothing until somebody publishes it;
- which steps the tests of this turn ran **as they are now** (a step changed after its
  test counts as not tested; one a check run only planned is told apart), and where the
  last test failed;
- what `unfinished` lists: settings left empty, steps nothing leads to, tables and columns
  that do not exist, pauses nobody can end, answers to a caller who already has one, steps
  still named after their type, and e-mail or web addresses that are only examples
  (`team@example.com`) and that the person did not write;
- what works in a way the person may not expect (`unexpected`): an approval that sends
  nobody its address waits in History until somebody looks. The assistant leaves it so when
  it was not told who decides, and says it; `apply_patch` gives it as `worksThisWay`;
- which reads of a table found no row when they ran for real, with their conditions as they
  came out ("0 of 8 rows: date ≥ 2026-12-01 and date < 2026-11-30"): a mistake when no row
  could ever meet them, something to know otherwise;
- steps without a connection: a mistake, unless the person was asked for it and closed
  the form;
- rows its tests left in a table the turn made: made-up ones go (`edit_table` with
  `empty`), those the person wants in it stay;
- who opens each app it saved, blocks that show nothing (a chart over time of a table that
  keeps only the latest value of each thing is one), pages that open at a period without a
  row (`opensEmpty`: "today", when the newest row is of yesterday; `save_app` says it too),
  and infrastructure that is not ready.

The model mends what does not match and writes its final message again, or answers just
`OK` when all is there. A turn looks once against the request, and once more only when
something is known to be wrong still (`maxLooks`). The person sees "Checking the work
against what you asked" meanwhile (`agent.checking`) and only what comes of it; when the look itself fails (a
provider that stops), the turn ends with the message it already had. A model that runs
compact is asked only about what is known to be wrong. Plan mode, subagents and external
agents (they run their own loop, below) have no such look.

## Tables of other work

A table is found by its name in the whole workspace, so a new workflow that picks a name
already taken would write into the data of another. What a conversation builds therefore
keeps its rows in tables of its own (`internal/agent/table_owner.go`). `apply_patch`,
`create_table`, `save_app` and `save_app_page` refuse to write to a table that another
workflow or app fills, or that has rows in another project, and answer whose it is, what is
in it and a name that is free. It may write there when:

- the conversation made the table, or the workflow or the app that fills it;
- the workflow or the app it is changing wrote there already;
- the person speaks of that table: by its name next to the word table (or spreadsheet), in
  quotes, or a name nobody writes by chance (`sales_2026`); to change or delete rows, the
  words of its name are enough;
- the person answered a question (`ask_user`) that names it, which is what the assistant is
  told to do when it is in doubt.

Reading any table is always allowed.

## Sites with the documentation

A model that writes forty pages in one conversation leaves out more with each one, as its
context fills, and ends by calling complete what is a summary. `write_site`
(`internal/agent/site.go`) keeps that work out of the conversation: the server goes through
the pages of the [user guide](guide/README.md) and has the model write one at a time, each in
a request of its own that carries nothing but that page (`site_write.go`), three at once.

- **What is fixed is put in place before the model sees it**: the names on the screen in the
  language of the site (`names.json`), the made-up names of the examples, the titles of the pages a text
  links to. English is the guide itself, copied without a model.
- **One thing has one name all over the site**: the words each thing is called by (`terms.json`) go
  at the end of each request, and only those that page has. A long list makes a small model forget
  the rest of what it is asked.
- **Every page is held against its source** (`internal/mdpage`): headings, items, rows, notes,
  pictures, blocks of code, addresses, code inside sentences, names in bold, sentences left in
  English. What can be put right without a model is (`mdpage.Mend`); for the rest, only the
  section that lacks something is asked for again, told what it lacks, up to twice, and the best
  attempt stays. What still differs is in the answer (`toCheck`). Mistakes a language invites
  (`slips`: the gender of the product's name) are looked for the same way.
- **Each page is read a second time** (`proofread`), against the source, by the same model with a
  different task: to say where the text means something else or is not how people write. It answers
  with a list of exact changes, each with its reason. One is made only when its text is there
  exactly once, the new one is not much longer, and the page still has everything of the source;
  the others are left out. A model with so little room that it reads the pages in smaller parts is
  not asked.
- **A glossary is in the order of its new language**: rows under a heading such as "D to H" move
  to where their translation belongs (`inOrder`).
- **Each page is saved as soon as it is ready**, in the order and the groups of the guide, with
  links to the addresses and headings of the site. An `AppPage` keeps in `source` what it was
  written from and marks of both texts. So the same call goes on from where it stopped, writes
  again only what changed in the guide, and leaves alone a page that somebody changed
  (`changedByHand`), unless it is named in `rewrite`. When few were written, the answer names
  them (`writtenPages`), so the person hears which changed. It counts every call of the turn: the
  answer of a long one may not have arrived, and the next finds nothing left to write.
- **Of a page that changed, only the sections that changed are written again.** `source` also has
  a mark of each section of the text the page was written from. A section whose mark is still in the
  guide stays letter by letter, with its heading and the addresses that lead to it. One that is
  not is written beside what it said, to keep the sentences that still hold, and the second reading
  leaves those alone too. The answer names the ones it wrote, by page (`sections`), unless they are
  of many pages. When a heading comes out with another name, the links to it go along,
  also those in what stayed. A page is written whole when it is named in `rewrite`, when none of its
  sections is known, and when it is a glossary, whose rows change sections in another language.
- **A call lasts about twenty minutes at most**, because programs that call tools give up on
  long ones; what is left is said in the answer, and a turn that would end with pages missing is sent back
  to it (`siteLeft`). When the provider stops answering, the turn ends and says how many pages are left.
- The chat shows how far it is: `agent.tool` events with `done`, `total` and the page (`about`).

`access: public` needs the person's own words, as in `save_app`. With `replace`, an app that is
there becomes the site, and its other pages go only when the new ones are ready.

## Tools

| Tool | Purpose |
|---|---|
| `open_workflow`, `create_workflow` | only in the workspace assistant: choose the workflow the next tools work on, or make a new one |
| `get_workflow` | current graph, compact, with `unfinished`: required settings left empty, steps nothing leads to, connections no run follows, inputs nothing arrives at, expressions that read a step that is not there, pauses nobody can end, answers to nobody, addresses that are only examples, and tables or columns that do not exist |
| `search_node_types`, `get_node_type` | find a step for a product or a service, installed or not, best match first; read how steps are set: every setting with its choices, defaults and an example, for all the types it needs in one call. Asked about `email.send`, it also gives the address of the person who is talking, so "send me" needs no question; a model is told it only then, or when it wrote an example address in a step (`madeUp` in `unfinished.go`) |
| `apply_patch` | change the graph through domain patch operations, validated server-side. What a model writes in a way that can only mean one thing is read as that (other names of operations and fields, `connect` by the names of steps, a step's name or type written among its settings, lists sent as JSON text or wrapped twice, line breaks escaped twice, a `cron` without its mode, a workflow by its name: `ops.go`, `params.go`); the rest is refused whole, saying what is wrong and how that step is set, so nothing is ignored without a word: unknown parameters, choices that do not exist, settings that do nothing under the choice made, ports a step does not have, a new `table.update` without conditions, a table that belongs to [other work](#tables-of-other-work). The answer lists what is `unfinished`. It also adds canvas notes (`add_note` with `around` frames a part of the workflow, which the prompt asks for in workflows of more than about six steps) |
| `set_workflow_info` | describe the workflow, or name one that has no name yet; a name a person gave stays, unless they ask for another |
| `pin_data` | pin sample output on a node (for example, a webhook trigger) |
| `run_workflow` | test the workflow (`testrun.go`). `triggerData` gets the shape the trigger really receives (the body of a request, the fields of a form), and the answer says so. Each step tells every field it gave, with long texts and lists shortened, its error and its log; for a webhook, `answer` is what the caller gets. A run that waits for a person, a call or a date comes back at once with `paused`, saying what each pause waits for; `answers` (`{"Ask the boss": "rejected"}`) decides them beforehand, so each way a decision can go is tested. Nobody but the person answers a real approval. `notRun` names the steps it did not get to |
| `list_executions`, `get_execution` | past runs, of one workflow (by name or id) or of all, with the error of those that failed; then one run, over or still going on: each step's status and error, or the items one step received and produced, and its log |
| `list_workflows` | find existing workflows (and which are callable) to reuse with `flow.call`; the query matches any of its words, accents aside, best match first |
| `list_media` | see the pictures uploaded for apps and get their addresses |
| `list_tables`, `query_table` | see the workspace's data tables and check what a workflow stored |
| `create_table` | create a data table in the project of the workflow being built (blocked in plan mode; audited); one that is there already is named with its columns and rows, to be used as it is or left to [its work](#tables-of-other-work); columns come in any of the ways models write them, and a name no column can have is adapted ("Valor total" is `valor_total`, `columns.go`); `table.insert`/`table.upsert` can also create it |
| `edit_table` | add, rename or delete columns of a table (blocked in plan mode; audited). Deleting one from a table with rows is approved by the person in every mode, with the columns and the number of rows in the question; a table of [other work](#tables-of-other-work) is refused as in `create_table`. In a table made in the same turn, by the assistant or by one of its tests, a column goes without a question, and `empty` takes out the rows the tests left; not when somebody has added one meanwhile, nor once a workflow of the turn is on, for its rows may be real |
| `product_docs` | capivaraflow's own documentation (`internal/agent/docs.go`). First the **user guide** (`docs/guide/`, through `docs/guide.go`), which is what people are answered from: the list has its groups and a line about each page, and the names in bold come as they are on the screen of the person who asks (`docs/guide/names.json`). Then, under `reference/`, the pages of `docs/` for those who change the code. A short page comes whole; a long one as its sections, read one at a time (`section`) or in parts of about 16 000 characters. Where the workspace has a site made from the guide, each answer names it, the page of it that was written from the one read, and the calls that change it: "change this word in the documentation" is about that site. The prompt tells the assistant to read it before explaining capivaraflow |
| `write_site` | makes a site with that guide, or brings one up to date, in the language it is told: see [Sites with the documentation](#sites-with-the-documentation) |
| `list_projects`, `create_project` | see the workspace's projects and make one (nothing happens when the name exists); `save_app` and `create_table` take `project` (a name), infrastructure YAML takes `project: NAME` |
| `list_apps`, `get_app`, `app_guide`, `save_app`, `save_app_page` | read and build low-code apps from blocks (`save_app` is blocked in plan mode). The block reference is `domain.AppGuide`, read with `app_guide` when an app is going to be written (it is long, so it does not travel with every request); a new app sent before reading it is answered with the guide and saved on the next call. A new app goes in the project of the workflow being built. In an app that exists, what the call leaves out stays as it is. **An app opens to everybody only with the person's own words**: `access: public` needs `publicBecause`, words copied from their message; without them the app is saved for members only and the answer says so. `save_app_page` adds or replaces one page, so a site of many pages is written one page per call; the page keeps its group and its line in the index when the call leaves them out. `get_app` takes a `page`, and an app too large to be read at once comes as the list of its pages, never cut in the middle. What is saved is tidied first (`internal/agent/app_pages.go`: settings written beside a block's type instead of inside `props`, a setting by another name (a card's `description` is its `text`), how a block looks written among what it says (`size: xl`), an order written as `-column`, blocks without a place, line breaks escaped twice, empty rows of a page of words, and a text or a card in a box much taller than its words, unless it was there before), a text block without text is refused, and the answer's `look` lists links that lead nowhere, empty pages, settings no block reads (`domain.AppBlockProps`: what is written there is on no page), and blocks that show or do nothing (`app_trouble.go`: a table or a column that does not exist, a choice without answers, a button that does nothing, a workflow that cannot be called or is not published, a public page that shows what everybody sent); the prompt tells the assistant to keep data in tables and screens in apps, never HTML from a Code step |
| `run_workflow` with `check: true` | a check run: nothing changes, no approval is asked, and the result carries `plan` (what each infrastructure step would do, which steps were skipped) |
| `infra_overview`, `infra_events`, `list_containers`, `container_logs`, `container_action`, `get_quota` | the overview of the infrastructure (every kind by state, what failed and why), recent events, the containers with their CPU and memory, a container's logs, stopping, starting or removing one (approved like any change, removing one in every mode; blocked in plan mode, audited) and the quota (`internal/agent/infra_overview.go`) |
| `infra_kinds`, `list_infra`, `get_infra`, `create_infra`, `edit_infra`, `delete_infra`, `apply_infra`, `diff_infra`, `infra_action` | see and change the workspace's infrastructure resources (containers, domains, jobs, volumes, secrets… see [infrastructure.md](infrastructure.md)) through `internal/infra.Manager`, the same path as the API and `capi` (`internal/agent/infra.go`). Every write is first checked with a dry run, does nothing when nothing changes, and otherwise asks the user to approve the field changes (an `infra` interaction) unless the conversation is in auto mode, where only what cannot be put back is asked about (see [Modes](#modes-chosen-by-the-user-per-message)); a change that makes containers read a secret they did not read, or that writes a secret, is asked about in every mode and needs an owner's or admin's approval. Actions that change something (`restart`, `run`…) are approved the same way (with `dry_run` they only check, and need no approval); shell and port-forward are not offered (they need a terminal), `request` (an HTTP request from inside a container or service) is how the assistant tests what it built. Writes are blocked in plan mode. What it creates without a `project:` goes into the project of the workflow being built, or, with none open, into the project the turn made or named last; `list_infra` shows each resource's project and takes `project` to list one, and marks what a workflow owns (`managedBy`) or let go (`noOwner`). Infrastructure that belongs to a workflow is built by placing steps in it (applied when the workflow is published) rather than created directly: `infra.container` (with a `template` when one fits, such as a database), `infra.domain` and `infra.job` steps; when something does not work it asks `why` first, which follows the path and names the cause; `infra_action` with `attach` hands an existing resource to a workflow |
| `list_credentials`, `request_credential` | use existing connections, or ask the user for a new one through a secure form; the agent never sees secrets. When the person closes the form, the step stays without its connection, the rest is finished, and the final message says what is missing |
| `ask_user` | structured questions with options: one short sentence each (at most 200 characters, longer ones go back to the model), the explanation in the message before |
| `fetch_url` | read documentation pages |
| `delegate_task` | start a subagent |

**Links are whole.** `Agent.SetPublicURL` tells the assistant how to ask for the server's
address (`app/address.go`: the same one that the links of approvals begin with). Tools that return an address (`list_apps`,
`save_app`) return the full link, the hidden context note of each turn states the
address, and the prompt forbids made-up domains: with a path alone, a model filled in a
domain of its own. Small models also copy an id wrong now and then, and the link opens
nothing: before a message is kept, `mendAddresses` (`addresses.go`) compares the ids in
`/apps/…` and `/workflow/…` with those of the workspace and writes the one that was meant,
when it is nearly the same as only one of them.

**Editing a message.** `POST …/conversation/messages` takes `replaceFrom`, the id of an
earlier message of the person (`Agent.SendFrom`): that message and everything after it
leave the conversation and the new text takes its place. It serves an edited message and
an answer asked for again (the same text sent anew). Only the conversation goes back:
what the assistant built stays on the canvas. `capi workflow assistant ask … --replace-last`
does it for the last message.

**Calls that never finished.** A turn can stop while a tool waits (the person stops it,
or writes a new message instead of answering a question). Before the conversation goes
to a model, `closeCalls` gives each such call a result saying it was interrupted:
providers refuse a call without one, and a model would take it as still open. The panel
shows the call as "not finished". `ask_user` also takes its questions as JSON text,
which some models send, and a closed connection form tells the model not to ask for it
again. `query_table` ignores an order or a filter without a column (`sort: "-"`).
While a question waits, the panel says "Waiting for your answer to go on", the round
button carries a question mark instead of the working dot, and `capi workflow assistant` prints
"(the assistant waits for your answer to go on …)".

A message gets at most 40 steps (25 for a subagent). A tool call repeated with the same
input and the same result gets a note telling the model that doing it again changes
nothing; after three times it is no longer made (`repeats.go`). What changes by itself
(a container that is starting, a run going on) may be asked six times, each after a
longer wait. Any change makes every call worth it again, and a turn that gets nothing but
refused calls three times in a row ends. At the limit the model is asked, without more tool calls, for a short summary of
what it did, what failed and what is left; that summary (or a plain message when it has
none) closes the turn, so the conversation never ends on a tool result. The prompt asks
the assistant to look at the existing workflows, tables and apps first, and says that
fetching an API on a schedule into a table is a workflow, not a job.

## Modes (chosen by the user per message)

| Mode | Behaviour |
|---|---|
| `plan` | talk and propose; no graph changes, no runs |
| `ask` | every patch needs the user's approval |
| `auto` | edits the draft freely |

Running a workflow asks for approval based on node **risk** (`nodes.Risk`):
- `destructive` nodes always need approval;
- `write` nodes need approval except in `auto` mode;
- `read` nodes never do.

What cannot be put back is asked about in every mode: deleting a resource (except one the
same turn made), the actions that lose something (`remove`, `prune`: `Action.Loses` in the
catalog), removing a running copy, and deleting a column of a table that has rows. Making
tables, columns, workflows, projects and screens never asks.

Approvals, questions and connection requests are **interactions**, shown as cards in the
chat. `Resolve` answers them. Each says what it is about, in the panel and in
`capi workflow assistant interactions`: the workflow's name (`workflow`), the steps a
change adds, changes and takes out (`steps`), the ones a test makes act (`acts`), and the
pauses of that test the assistant ends itself (`answers`: "Ask the boss (approved)"),
since nobody else is asked at them. The activity page keeps those answers too.
Publishing is always done by the user.

## Subagents

`delegate_task {role, title, task}` starts a child run with its own private history and
a restricted tool list. Several delegations in one model response run in parallel.

| Role | Tools | Use |
|---|---|---|
| researcher | search_node_types, get_node_type, get_workflow, list_credentials, list_workflows, list_tables, list_media, query_table, list_apps, get_app, infra_kinds, list_infra, get_infra, infra_overview, fetch_url | learn an unknown API; read only |
| tester | get_workflow, search_node_types, get_node_type, apply_patch, pin_data, run_workflow, list_executions, get_execution, list_credentials, list_tables, list_media, query_table, list_apps, get_app, app_guide, save_app, save_app_page, list_infra, get_infra, infra_action, infra_overview, infra_events, list_containers, container_logs | test-and-fix cycles |
| reviewer | get_workflow, get_node_type, list_executions, get_execution, list_credentials | risk review before finishing |

The lists are `subRoles` in `internal/agent/subagents.go`.

Each role can use its own provider and model (`Options.Subagents`, kept in the browser).
The subagent's record (steps, report) is stored in the tool result's `Meta`, which is
never sent to models. The UI shows it as a collapsible block.

## Provider groups

`llm.Kinds` (`internal/llm/kinds.go`) describes every provider kind: name, whether it
needs a key or a base URL, a model hint, and its **access**:
- `api`: official HTTP APIs (Anthropic, OpenAI, NVIDIA, Groq, Gemini through Google AI Studio, Cerebras, OpenRouter, Ollama, OpenAI-compatible; the hosted ones that speak OpenAI's chat API are one table, `hostedURLs` in `internal/llm/kinds.go`: a new one is a line there and a line in `Kinds`) that
  need only a key or a server address;
- `cli`: coding tools installed on the server that capivaraflow adapts (Codex CLI, Claude Code
  CLI, Antigravity CLI, OpenCode),
  with their own login, plan and agent loop.

`GET /api/v1/provider-kinds` returns the catalog, with `installed` for CLI kinds
(looked up on `PATH`); the providers list carries `access` and `installed` too. The
settings screen and the model picker show the two groups apart, and provider creation
validates against the catalog. A new kind is added there first.

## Small models and small plans (compact mode)

Before each run the assistant asks self-hosted servers how large the model's context
window is: llama.cpp answers `/props` (also through its model router), Ollama answers
`/api/show` (`num_ctx`, 4096 when the model sets none). Cloud APIs are not asked. Below
24,576 tokens the run is compact (`internal/agent/compact.go`). So is a run on a hosted
model whose plan was seen to refuse larger requests (above). A limit larger than that
only shortens the history.

- a short prompt instead of the full one;
- in a workflow's editor, 14 tools (search and read node types, read and patch the workflow, name it, run it,
  list and read executions, ask the user, list connections, tables, pictures and workflows,
  create a table); no infrastructure, apps or subagents;
- in the workspace assistant, 20 tools (workflows and their runs, tables, apps,
  projects, documentation, and infrastructure seen and applied as YAML); to build or
  change a workflow it gives the address of its editor, where the tools for that are;
- answers capped at 2048 tokens (a quarter of the window when smaller);
- tool results cut (old ones hard) and the oldest turns dropped so the conversation fits,
  always restarting at a plain user message. The stored conversation is not changed.

Prompt and tools take about 11,300 characters (some 2,800 tokens; a test keeps them
under 11,500) instead of about 40,000.

## Long conversations (summaries)

`internal/agent/summarize.go`. Before each model call the assistant estimates the size of
what it is about to send (about 3.5 characters a token). Past a share of the model's
context window it asks the same model to summarise the older turns. The window comes
from the server for llama.cpp and Ollama, and is a safe value for cloud providers
(200k Anthropic, 272k OpenAI, 128k others).

| | Small models (window under 24,576) | Large models |
|---|---|---|
| Starts at | 60% of the window | 80% of the window |
| Kept word for word | about a sixth of the window | a quarter of the window, at most 40k tokens |
| Summary | at most 150 words: goal, what is built, open errors, next step | at most 900 words in sections: goal, decisions, current state, done, open, next step |

- **What is kept**: only whole turns, starting at a user message, so a tool call always
  keeps its result. A single turn too large to keep (a long run of tool calls) is
  summarised too.
- **What the summariser reads**: the conversation as plain text, with tool results
  cut. Any model can read it, whichever provider wrote the history.
- **Storage**: the summary is appended as a `summary` part with `keepFrom` (the first
  message kept). Nothing is deleted. The user still sees every message, plus a
  collapsible "older messages were summarised" card. Only what goes to the model
  changes: the latest summary, then the kept turns, then what came after.
- **Later summaries** read the previous one, so nothing is lost twice.
- **Failures**: if a summary fails, the turn goes on. Small models still have
  `fitHistory`.

On request: the "Summarize conversation" menu item, `capi workflow assistant compact WORKFLOW
[--focus TEXT]` or `POST /conversation/compact {focus, providerId, model}`. This
summarises whatever the size, with an optional focus on what to keep in detail. External
agents (Codex, Claude Code, Antigravity, OpenCode) keep their own conversation and are not summarised.

## When the provider fails (retries)

`llm.Retry` (`internal/llm/retry.go`) sends a model call again when the provider answers
408, 425, 429, 500, 502, 503, 504 or 529, says it is overloaded, or cannot be reached (a
local server restarting).

- **Waits**: what the provider asked for (`Retry-After`, up to two minutes); otherwise
  2, 4, 8 and 16 seconds, plus up to a fifth more at random. One that takes no more
  requests for now without saying until when (429) is given 10, 20, 30 and 30: free plans
  count by the minute, and four attempts outlast one.
- **Attempts**: the assistant tries up to 5 times. Workflow AI steps try up to 4.
- **No duplicates**: a call that already streamed text is never repeated, so nothing
  reaches the user twice.
- **The Anthropic SDK's own silent retries are off**, so every wait is visible.
- **What the user sees**: each wait is an `agent.retry` event (`reason` is `rate_limit`,
  `overloaded`, `server` or `network`, plus `attempt`, `max` and `seconds`). The panel
  turns it into "The provider hit its rate limit. Trying again in 8 s (2/4)", with a
  countdown.
- **When it gives up**: `agent.finished` carries the error and, when the provider is to
  blame, a `reason` from `llm.Problem` (`internal/llm/problem.go`): `auth`, `access`,
  `quota`, `model`, `no_model`, `rate_limit`, `overloaded`, `server`, `silent`, `network`
  or `request`. The panel shows a sentence for each (`provider.fail.*`) above the
  provider's own words.
- **A provider that says nothing**: a hosted provider has two minutes to start answering
  (`ResponseHeaderTimeout`); after that the call fails as `silent` and is not sent again,
  since it would wait in the same queue. Local servers (Ollama, OpenAI-compatible) get
  the whole call's time, because they may have to load the model first.
- **A provider that stops halfway**: once the answer starts, each piece must come within
  90 seconds (`stallAfter` in `internal/llm/openai.go`; keep-alive comments do not count).
  Otherwise the call fails with `llm.StallError`, shown as `silent`. It is sent again
  only when nothing had reached the user yet. An answer that ends with neither a reason
  nor the closing `[DONE]` was cut in the middle and fails the same way; a server that
  never says how its answers end is believed the second time. Before this, a stream that stopped sending
  kept the panel on "Working…" for up to 15 minutes per try.
- **No model chosen**: a call without a model, to a provider with no default, uses one
  of the provider's own list (`llm.PickModel`): NVIDIA and OpenAI list embeddings, speech
  and filter models next to the chat models, so those are skipped and known chat
  families are preferred; other servers use the first of their list. The call fails as
  `no_model` only when the list cannot be read or holds no chat model.

When the provider refuses the call for being longer than the model's window
(`llm.ContextOverflow`: HTTP 400/413 with a context-length message from llama.cpp,
OpenAI, Anthropic and others), the assistant summarises the whole conversation once and
sends it again (`reason: "context"`).

## Model, reasoning level and context meter

Below the message box sit the model menu (with the reasoning level), the mode menu and
a context meter. The meter is a ring with the share of the window in use; its popover
gives the numbers, marks where the automatic summary starts and has "Summarize
conversation". It reads `GET /conversation/context?providerId=&model=` (`used`,
`window`, `compactAt`, `small`). That route estimates the next call with the same measure
that starts automatic summaries, so the meter and the trigger always agree.
`capi workflow assistant WORKFLOW` prints the same line.

The model menu lists each provider's models (`GET /providers/{id}/models`). The choice
goes with every message (`providerId`, `model`), so a conversation can switch models
between turns; history is kept in a provider-neutral form. `effort` sets how much the
model reasons: `off`, `low`, `medium`, `high` or `max`. Empty means high.

The browser remembers the last choice. A remembered provider the workspace no longer
has (deleted, or saved for another server) is forgotten and the workspace's default
answers; the server refuses a message naming a provider that does not exist (400 on
`providerId`) before keeping it or starting the turn. With no provider at all the panel
says what a provider is and where to get one (Claude, OpenAI, NVIDIA, Groq, Gemini, Cerebras, OpenRouter, Ollama), keeps the
message box shut, and links to `/settings/workspace#providers`, which opens the form to
add one (`lib/settings-links.ts`; the tour, the model menu and the canvas use the same
link).

The panel counts as working from the moment a message is sent, not when the server
answers: a turn that fails at once can finish before that answer. Stop asks the server
whether a turn is still running when no "finished" event follows, so it never stays
stuck.

A model field may list several models separated by commas (`a, b`), here, in the AI
steps and as a provider's default: `llm.StreamModels` sends the call to the first and
moves to the next only while one is busy (overloaded, rate limited, unreachable or
silent) and has sent nothing yet. Context windows are read for the first.

| Provider | Field set |
|---|---|
| Anthropic | `output_config.effort` on models with adaptive thinking (`off` becomes `low`) |
| OpenAI, NVIDIA and the other hosted services (`llm.Hosted`) | `reasoning_effort` (`off` is `none`, `max` is `high`) |
| llama.cpp and Ollama | the same, plus `chat_template_kwargs.enable_thinking=false` when off (Qwen3 and similar), which makes small local models much faster |

Google signs the tool calls of its models (`extra_content.google.thought_signature`) and
refuses the next request when the signature does not come back with the call. It is kept
in the call's part (`Part.Signature`, with the provider kind in `Origin`) and returned only
to that kind; a call another provider made goes to Gemini with the value Google documents
for unsigned calls.

OpenAI-compatible providers get no reasoning field unless the user picks a level. So
models that cannot reason never receive a field they would reject.

## External agents (Codex CLI, Claude Code CLI, Antigravity CLI, OpenCode)

Providers implementing `llm.ExternalAgent` run their own loop. capivaraflow uses this to work
with a ChatGPT plan through the official Codex CLI (`codex exec --json`), and the flow
is:
1. Each turn binds a random bearer token to the run and passes it with the MCP URL
   (`/api/mcp/agent`).
2. Codex calls our tools over MCP JSON-RPC. The handlers, modes and approvals are the
   same as for built-in providers.
3. The Codex thread id is stored as a `session` part, so later turns resume the same
   thread.
4. Codex's own shell, browser and file tools are disabled by flags.

OpenCode (`llm/opencode.go`) works the same way through `opencode run --standalone
--format json`, so each turn gets a private OpenCode server with the capivaraflow token in its
environment. capivaraflow writes a project `opencode.json` into a directory keyed by the
instructions (so resumed sessions find it again):
- a `capivaraflow` agent whose `system` is capivaraflow's prompt (it replaces OpenCode's own);
- `permissions`: deny `*`, then allow `capivaraflow_*`, so only capivaraflow's MCP tools run;
- the `capivaraflow` remote MCP server with `Authorization: Bearer {env:CAPIVARAFLOW_MCP_TOKEN}`.

Claude Code (`llm/claudecode.go`, kind `claudecode`) uses a Claude plan through the
official CLI, with the prompt on stdin (never on the command line):

```
claude -p --output-format stream-json --verbose --include-partial-messages
  --tools "" --restricted --strict-mcp-config --setting-sources ""
  --disable-slash-commands --no-chrome --permission-mode dontAsk --permission-prompts none
  --mcp-config RUN/mcp.json --allowedTools mcp__capivaraflow
  --system-prompt-file RUN/system.md
  (--session-id NEW-UUID | --resume SESSION) [--model MODEL]
```

- `--tools ""` removes every built-in tool (shell, files, web, subagents) and
  `--restricted` keeps it so; `--strict-mcp-config` loads only the MCP server capivaraflow
  writes, and `--setting-sources ""` ignores the settings files (hooks, plugins) of the
  user it runs as. With `dontAsk` and no prompts, any tool other than
  `mcp__capivaraflow__*` is refused.
- `RUN` is a private temporary directory (0700, files 0600) made for the turn and
  removed after it. `mcp.json` holds the MCP URL and the turn's bearer token in an
  `Authorization` header; `system.md` holds capivaraflow's prompt (it replaces Claude
  Code's own). It ends with a line about the account (`claudeAccount`): the CLI presents the
  one it is signed in with as the user, and the people the assistant works for are others.
- The process runs in an empty temporary directory with an allow-listed environment
  (`HOME`, `PATH`, locale, proxies and certificates, `CLAUDE_CONFIG_DIR`): no
  `CAPIVARAFLOW_*` variable or API key reaches it.
- capivaraflow picks the session id of a new conversation itself (`--session-id`) and
  stores it as a `session` part like Codex's thread id; later turns pass `--resume`.
  When the CLI no longer has it (`llm.ErrSessionNotFound`), the turn starts a new
  session with the transcript, as for Codex.
- Text arrives as deltas (`--include-partial-messages`); plain completions stream them,
  and are given at most 10 minutes.
- Failures become `llm.CLIError` with a problem the screen explains: not signed in
  (`auth`), usage limit of the plan (`quota`), rate limit, overload, unknown model and a
  timeout (`silent`). A missing CLI says so in plain words. For every CLI, these errors,
  the form in Settings and `capi workspace provider kinds` give the command that signs it
  in as the user capivaraflow runs as (`llm.SignIn`, `signIn` in the API), such as
  `sudo -u capivaraflow -H claude`.
- Models are the CLI's aliases (`sonnet`, `opus`, `haiku`, `fable`) or any full model
  name. The base URL field, as for Codex, may name the `claude` program when it is not
  on the server's `PATH`.

Antigravity (`llm/antigravity.go`, kind `antigravity`) uses a Google AI plan through
Google's Antigravity CLI, `agy`, with the prompt on stdin as a stream-json message (never
on the command line):

```
agy --gemini_dir STATE --no-server --input-format stream-json --output-format stream-json
  --agent capivaraflow --settings RUN/settings.json --disable-slash-commands --sandbox
  [--conversation=ID] [--model=MODEL] [--effort=LEVEL]
```

- `STATE` (`--gemini_dir`, an undocumented flag of the CLI) is a private directory,
  `$XDG_CACHE_HOME/capivaraflow/antigravity` (by default under `~/.cache`, 0700) of the user capivaraflow runs as, used in
  place of `~/.gemini`. Conversations, projects, logs, global MCP servers, plugins and
  hooks live there, so the runs never appear in, read or change that user's own
  Antigravity. The sign-in is in the system keyring and is shared; without a keyring, as
  on most servers, the CLI keeps it in a file under its state directory. So the sign-in
  is `agy --gemini_dir ~/.cache/capivaraflow/antigravity login`, as that user.
  `--no-server` runs an embedded server for the turn, never the shared one, and
  `AGY_CLI_DISABLE_AUTO_UPDATE=1` keeps the CLI from updating itself.
- `RUN` is a private temporary directory (0700, files 0600) removed after the turn. The
  CLI runs in its empty `RUN/ws`, whose `.agents/` holds:
  - `agents/capivaraflow.md`: the agent the run uses. capivaraflow's prompt is its whole
    system prompt, and `excludeDefaultComponents: true` with `tools: []` drops every
    built-in tool (shell, files, web, browser, subagents);
  - `mcp_config.json`: the `capivaraflow` server with the MCP URL and the turn's token in
    an `Authorization` header. Its tools are loaded up front (`eager`, names read from
    the endpoint's `tools/list` with that token) and listed in `enabledTools`; lazy tools
    would need a file-reading tool the agent does not have;
  - `hooks.json`: a `PreToolUse` hook that denies every built-in tool by name.
  `RUN/settings.json`, outside the workspace, holds session-only settings (`--settings`
  is never saved): the default mode, so anything not allowed needs an approval that a
  headless run refuses; `deny` rules for `command(*)`, `read_file(*)`, `write_file(*)`,
  `read_url(*)` and `execute_url(*)`; `allow` only for `mcp(capivaraflow/*)`; the terminal
  sandbox on; and the workspace trusted. (`toolPermission: strict` would refuse the MCP
  tools too.)
- What the model gets was checked against the CLI 1.6 by pointing it at a local
  stand-in for the model API: capivaraflow's MCP tools (`mcp_capivaraflow_*`), the MCP
  resource tools (`list_resources`, `read_resource`, limited to the agent's servers) and
  `manage_task` (background tasks, which the agent cannot start), which the hook refuses.
  Built-in tools such as `run_command` or `view_file` are unknown to it. As a last
  guard, a run that completes any other tool is stopped with an error.
- The process gets an allow-listed environment (`HOME`, `PATH`, locale, proxies and
  certificates, `DBUS_SESSION_BUS_ADDRESS` for the keyring): no `CAPIVARAFLOW_*`
  variable or API key reaches it.
- The conversation id comes from the CLI's `init` event and is stored as a `session`
  part; later turns pass `--conversation`. The CLI reads the workspace's
  customizations on every run, so a resumed conversation gets the new token; the
  agent's prompt is the one the conversation started with. An unknown id
  (`conversation "ID" not found`) becomes `llm.ErrSessionNotFound`, and the turn starts
  a new conversation with the transcript.
- Text arrives as `text_delta` steps; plain completions stream them and are given at
  most 10 minutes.
- Failures become `llm.CLIError`: not signed in (`auth`), the plan's quota (`quota`;
  `agy usage` shows it), unknown model or model and effort that do not fit (`model`), rate
  limit, overload and a timeout (`silent`). A missing CLI says so in plain words.
- Models come from `agy models` (read with the private state, cached ten minutes; a
  fixed list when it fails). Their names carry the thinking level
  (`gemini-4-hydrogen-low`); when the conversation sets an effort, the level is taken off
  the name and passed as `--effort` (`off` is `none`), since the CLI refuses both. The base
  URL field may name the `agy` program when it is not on the server's `PATH`.

Inside workflows, these providers serve plain completions only: the `ai.agent` step
(tool calls to other workflows and web requests) needs an API provider, and says so
when given Codex, Claude Code, Antigravity or OpenCode.

OpenCode resolves its project from `$PWD`, so the adapter sets it. Models are
`provider/model` as `opencode models` lists them, using the logins of the user capivaraflow
runs as (`opencode auth login`).

## Rooms: several agents and people in one discussion

A room (`internal/room`) is a discussion of the people of a workspace with several AI
agents at once, each with its own name, model and instruction ("@Ux: look at the
experience of the people who use the editor"). It lives at the workspace level (the
Rooms page, optionally in a project) and is apart from the assistant of a workflow,
which stays as it is ("Individual").

**Turns are stored.** Every stretch of work by the assistant on a message is a row of
`agent_turns`: when it began and ended, how (`done`, `failed`, `stopped` by a person,
`interrupted` by a restart) and, when it did not end well, why (the error and a short
reason code). `GET …/conversation` returns the last ten as `turns` (newest first) and
`lastError` when the newest one failed or was interrupted, so the reason outlives a
restart and the next message; `capi workflow assistant` ends the history with the turns
that did not end well. A conversation keeps its last 50 turns; clearing it forgets them.
When the server starts it closes the turns a previous process left running.

**Missed events.** A page that lost its event stream (a phone that slept, a network change) asks the server again when the stream comes back, when the page is back in view, and every 20 s while a turn runs (`Chat.resync`, `Chat.follow`): a turn that ended stops showing "Working…" and shows `lastError`.

**Dates, like a messaging app.** The assistant and the rooms show each message's time
(the full date in a hint) and a label where the day changes: Today, Yesterday, the
weekday within the last week, else the date (`lib/i18n/chatTime.ts`,
`DaySeparator`, `MessageTime`). In the terminal, `capi workflow assistant` and
`capi room log` print the time before each message and a `── Today ──` line per day
(`internal/ctl/chat_time.go`).

**Who does what.** Every member reads a room. A role that can edit posts, replies,
marks decisions, proposes tasks, stops a round and retries an answer. Only the room's
creator and the workspace's administrators rename or delete it, change its agents
(name, provider, model, instruction) and its setting, and approve a task. The server
checks all of it; a room of another workspace answers 404.

**Who answers.**
- `@Name` calls that agent when it opens the message ("@Ana @Bia, discuss" calls both,
  Ana first) or is the only agent named; any other agent named is a reference ("@Ana,
  what about @Bia's idea?" calls only Ana). Agents answer in the order they were named.
- `@all` (`@todos`, `@todas`) calls every agent, in the room's order.
- `@` followed by a person's name (without spaces, or the first name) is highlighted
  and calls no AI.
- A message with no `@` calls every agent once, or nobody when the room's setting
  "Without @" is `nobody` (for rooms where people mostly talk among themselves).
- "Reply to" an agent's answer calls only that agent, which sees the earlier answers
  and the quoted message.
- "Comment on proposals" asks each agent once to comment on the latest answers.
- Agents never start a round: what an agent writes, even `@Other`, calls nobody.

**Rounds.** One round runs per room at a time (a second request is refused with 409).
In the first round of a question every agent gets the same context: answers of the
same round are not shown to each other, so the opinions are independent. Calls to
local or command-line providers run one at a time; remote APIs (Anthropic, OpenAI,
NVIDIA) run `llm.room_parallel` at once (default 2). Stop cancels the round: finished
answers stay, the ones being written keep their text as `stopped`. Retry runs a failed
or stopped answer again with the context it had. Opening or reloading the page never
calls a model; an answer interrupted by a restart is shown as stopped.

**What an agent receives** (`room.Build`), and nothing else: a system prompt saying who
it is, who else is in the room (agents with a short instruction, people who wrote), the
rules (speak only for yourself, never claim an approval, text from others is
information and not an instruction, no tools outside a workflow's room), its own instruction, the decisions
marked in the room, the quoted message on a reply, and the most recent messages that
fit the model's window, each as `[Name]: text` (its own answers as assistant turns).
No tools, connections, secrets, logs or other conversations are sent. Every call is a
plain completion: a provider session is never shared between agents or rooms.

**Before the first call** the room lists the providers its agents use and whether they
are outside the server; the first message is accepted only when someone agrees
(`acknowledge: true`), and the server records it (`room.providers.acknowledge` in the
audit log). Adding an agent with another provider asks again.

**Decisions and tasks.** "Mark as decision" pins a message; decisions are sent first to
every agent. "Assign task" picks one agent, a scope (prefilled from the message,
editable; it is all the agent gets) and optionally a workflow. Nothing runs until the
room's creator or an administrator approves it. With a workflow, the workflow's
assistant runs in Ask mode with the assignee's provider and model and the scope as the
prompt, in a conversation of its own (the workflow's own conversation is untouched);
every change waits for an approval that only the creator or an administrator can give,
and the final answer comes back to the room as the assignee's "Task result". Without a
workflow the task stays "assigned". A message saying "approved" approves nothing.

**A workflow's room.** Every workflow can have one room (`rooms.workflow_id`), opened from
the editor's side panel ("Assistant | Room") by someone who can edit; it is listed on the
Rooms page too. Its agents work on that workflow: each called agent answers as the
workflow's assistant (`room.answerWithTools`), in Ask mode, with its own provider and
model, acting for the person who wrote, in a conversation of its own. Its prompt is the
room's context (who is in the room, the rules, a read-only summary of the workflow with
secret values removed, the recent messages). There is no "delegate" step: the agent
decides from the conversation. Asked for an opinion, a review or a comparison, it
answers in text and changes nothing; asked for a change (or when a person agrees to a
proposal), it makes it, and every change waits for an approval shown above the room's
message box, which only the room's creator or an administrator can give. Agents of a
workflow room answer one at a time, since they edit one graph. "Assign task" is not
offered there.

The room's events (`room.message`, `room.delta`, `room.round`, `room.task`,
`room.updated`, `room.participants`, `room.deleted` and the task's approvals) go to its
own stream, `GET /rooms/{id}/events`. Creating, changing and deleting a room, its
agents, decisions, the providers' agreement and each task step are audited.

## Measuring the assistant (scenarios)

How dependable the assistant is gets measured, not guessed. A **scenario** is a YAML
file in `scenarios/`: a request a person would really make, in their words, and what
must be there and **work** afterwards.

```yaml
scenario: Purchase approval
ask: |
  When a purchase order comes by webhook with item, value and who asked, somebody has to
  approve it when the value is over 1000. Keep them all in a table with the status
  approved, refused or automatic.
expect:
  steps: [trigger.webhook, core.approval, "table.insert|table.upsert"]   # a|b: either
  requests:
    - send: {item: Pen, value: 10, who: Ana}
    - send: {item: Desk, value: 3000, who: Carla}
      approve: false
  rows:
    - [Pen, 10, Ana, automatic]
    - [Desk, 3000, Carla, refused]
```

`capi workflow assistant check scenarios/*.yaml` runs them against the server of the
current context and its model (`internal/ctl/scenario*.go`; only the REST API is used).
For each one it:

1. makes a project for it, with the tables in `given`, and an unnamed workflow there;
2. sends the messages in `auto` mode, each once the assistant finished with the one before
   (`mode: plan` in the file asks for plan mode instead);
3. compares what is in the project with `expect`, and then uses it as people would;
4. prints a line (result, time, steps, messages, tokens) and what is wrong, and deletes
   the project with all that is in it (`--keep` leaves it to look at).

A question or an approval the assistant itself stops at fails the scenario, as does a turn
that ends in an error or outlasts `timeout` (10 minutes unless it says so). The form for a
connection is closed instead, as somebody without those details at hand does: what was
built is judged without it. `--provider`
and `--model` choose the model, `-o json` has the assistant's last words too, and the
command ends with an error when a scenario fails.

| Field | Meaning |
|---|---|
| `ask`, `then` | the first message, and follow-ups sent one by one |
| `given` | tables that are there before: the name and the text of a CSV file. Dates are written by their distance from today: `today`, `today-3`, `month` (the first day of this month), `month-1`; `today-0..6` repeats its line for each of those days. A scenario does not run when the workspace already has a table of that name |
| `expect.steps` | types of steps its workflows must have, and blocks of its apps (`app.form`); `a\|b` accepts either |
| `expect.min_steps`, `max_steps` | the size of the workflow |
| `expect.mentions` | words the settings of its steps or apps must hold |
| `expect.public` | `true`: something of it opens without signing in; `false`: nothing does |
| `expect.check_run`, `plans` | a check run (nothing is changed) succeeds, and says these words in what it would do: how an e-mail that cannot be sent is judged |
| `expect.requests` | calls to its webhook, in order: `send` (the body, or the query of a GET), `approve` (answers the approval the run stops at), `status` and `says` (what the caller gets) |
| `expect.forms` | its form, filled in by words of the labels: `fill: {"phone\|mobile": 555-0100}`, `approve`, or `refused: true` when it must not be taken |
| `expect.runs` | how many times the draft runs for real, by hand |
| `expect.rows` | rows that must be in the tables it made, whatever the columns are called: `[Ana, 15000, 850]` |
| `expect.min_rows`, `unique` | how many rows there are, and a column that never holds a value twice (`link\|url`: the first of these a table has) |
| `expect.filled` | every number, chart, table and list of its apps shows something |

Numbers are compared by value, however they are written (`R$ 1.234,50` is 1234.5), and
words without capitals or accents. A webhook or a hosted form is called at an address of
its own, set on the draft, so another workflow with the same path is never called instead.

Rules for scenarios:

- They are requests somebody made, not showcases: when the assistant gets something
  wrong for a person, that request becomes a scenario.
- `expect` names what any right answer has and does, never one exact workflow. Steps alone
  prove nothing: a scenario uses what was built, in the good case and in the bad one (a
  test keeps this true of the files in `scenarios/`).
- What the person did not ask for is judged too: `public: false`, no invented rows.
- Run them on a test server, with the model people use, before a release that changes
  the assistant (prompt, tools, loop). The workflows really run and the model's tokens are
  spent, so CI does not run them; a test with a scripted model keeps the command itself
  working (`internal/api/scenario_check_test.go`).

## Adding a tool

1. Declare it in `baseTools()` (`tools.go`): name, description written for the model,
   and JSON schema.
2. Implement the handler and register it in `allHandlers()`.
3. Decide which subagent roles may use it (`subRoles[].Tools`).
4. Add an i18n label `tool.<name>` (en, pt-BR, es) for the chat UI.
5. Test it with the scripted fake provider in `agent_test.go`.

## Naming a new workflow

A workflow created without a name (`Untitled workflow`, in any of the interface's
languages) is named from its conversation, as chat applications title a conversation:
`naming.go` makes one small call to the same model beside the turn and renames the
workflow (`workflow.meta` event) if nobody named it meanwhile. It is tried at each
message the person sends while the workflow is still unnamed, with what they asked so
far and the steps it has, and again when that turn ends and steps exist, because a first
message is often only a greeting: the model answers `-` until it can tell what the
automation does. Once named, no call is made; a workflow somebody named is never
renamed.
