# Nodes and connections

A node is anything that can appear on the canvas. Every node implements one interface
([`internal/nodes/nodes.go`](../internal/nodes/nodes.go)):

```go
type Node interface {
    Descriptor() Descriptor            // what the UI renders and the agent reads
    Execute(c Context) (Result, error) // items in, items per output port out
}
```

## Descriptor

| Field | Meaning |
|---|---|
| `Type` | stable id, `<family>.<action>` (`http.request`, `ssh.command`). Never rename a published type; add a new version instead |
| `DisplayName`, `Description` | our own wording, never copied from other products |
| `Category` | `trigger`, `logic`, `data`, `ai`, `infra`, `communication`, `http`. Drives grouping |
| `Layer` | `flow`, `data`, `apps` or `infra`: the part of capivaraflow the step belongs to, shown by its wire colour. Empty: `infra` for the infra category, `flow` otherwise |
| `Product` | Only for integrations with an outside product (`Docker`, `Telegram`, `Slack`): the step picker shows one entry per product, with its logo, holding every step that names it, built in or from a module. Always set it for those. The rest of the interface never names other products |
| `Kind` | `trigger`, `action` or `logic` |
| `Risk` | `read`, `write` or `destructive`. Drives approvals (see [agent.md](agent.md)). Be honest: anything that changes external state is at least `write` |
| `RiskBy` | refines `Risk` by a parameter value (`operation`: list is read, remove destructive). `Risk` stays the highest level; `nodes.RiskFor` gives one node's level |
| `Params` | `ParamSpec` list. Code parameters set `Language`, or `LanguageFrom` (a sibling parameter that chooses the language) plus `LanguageDefaults` (starter code per language). Types: `string`, `number`, `boolean`, `options`, `json`, `code`, `collection`, `keyvalue`, `workflow` (a picker of the workspace's workflows; whoever writes it, a file or a model, may give the name, and the id is what is stored: `nodes.Workflows`). `ShowIf` says under which choice of another setting this one counts: the panel hides it otherwise, and written on its own it **makes** that choice (`cron` alone sets `mode: cron`; `nodes.Implied`), or is told to do nothing when it is written beside another choice. `Advanced` keeps a field under the closed **Advanced** section of the panel (mark what most people never touch: limits, output names, parallelism; `nodes.CheckAdvanced` refuses one a person must see), and `Secret` marks a parameter that holds a secret (see below) |
| `Inputs`, `Outputs`, `DynamicOutputs` | port names; `main` is the default. A connection joins ports the two steps have (`domain/ports.go`): one that names another is refused with the names there are, and one that names none gets the only output and the first input nothing arrives at |
| `BranchOutputs` | outputs whose steps run *inside* the step, through `nodes.Flow.RunBranch` (a loop's body), instead of after it |
| `Credentials`, `CredentialOptional` | accepted connection types; `CredentialOptional` when the step also works without one (an HTTP call to an open address). A step that needs one and has none is told to whoever builds the workflow |
| `AgentHints` | usage notes and examples **for the model only**; write them carefully, since small models depend on them |

### Secret parameters

A parameter that holds a secret typed in the step itself (a webhook's shared secret, a
signing key) sets `Secret: true` in its `ParamSpec` (or `secret: true` in a module's
`module.yaml`). The rule is generic, so nothing else is needed:

- the editor shows it as a password field, and once saved as *Set* with *Change* and a
  clear button, never with its value;
- every read path (API, YAML export, MCP, the assistant, live events, execution history)
  shows `nodes.SecretPlaceholder` (`••••••••`) when it is set;
- a write that sends the mark back keeps the stored value, a new value replaces it and an
  empty one clears it; the mark on a new or copied step is refused.

Only top-level parameters are hidden (a test refuses `Secret` inside a collection's
`Fields`). Credentials for an outside service belong in a connection type instead; keep
an inline secret parameter for values the workflow itself defines, and say in its
description that a connection is safer when one exists.

## Check runs

A step that changes something outside capivaraflow and can tell beforehand what it would
change sets `Check: true` in its descriptor. In a check run (`c.Check()` is true) it
must change nothing and return the items it would return, each with `changed` (bool)
and `action` (what it would do: `created`, `removed`...); the plan shows them with the
item's `name`, `image`, `table`, `job` or `url` as the target and `detail` as a note.
A step with side effects that does not set `Check` is simply not called in a check run.
Steps that only read need nothing: they run as usual. A step that sends something (an
e-mail) returns the message as it would go, and asks for no connection to do so, so what
it says can be checked before anybody gives one.

## Native node or module?

Compile a node into capivaraflow only when it needs what a module cannot reach: the engine,
containers, the user's tables, SSH, or several outputs. An integration that calls a web
API with a secret is a **module** ([modules.md](modules.md)): a `module.yaml` in
`modules/`, installed at run time, which keeps the binary small.

The core holds only what is useful to everyone: a step made for one product belongs in a
module or in the product's own workflows, not here.

### Retired step types

A step type taken out of the core is listed in `internal/nodes/retired.go` (today the
former `media.speech`, `media.image`, `media.align`, `media.video` and `media.animate`).
Workflows saved with one still open, export, change and delete; the step fails when it
runs, and publishing or `capi apply` refuse it, all with "step type … is no longer part of
capivaraflow". Any other unknown type (a typo, an uninstalled module) stays "unknown".

## Writing a native node

Native nodes live in `internal/nodes/native` (integrations) or `internal/nodes/core`
(logic, data and triggers). Pattern:

```go
func dockerRun() nodes.Node {
    return define(nodes.Descriptor{
        Type: "docker.run", DisplayName: "Docker: run container", Category: "infra", Product: "Docker",
        Icon: "container", Brand: "docker", Risk: nodes.RiskWrite,
        Description: "Starts a container from an image.",
        Credentials: []string{"dockerHost"},
        Params: []nodes.ParamSpec{{Name: "image", Label: "Image", Type: nodes.TString, Required: true}},
        AgentHints: "…",
    }, func(c nodes.Context) (nodes.Result, error) {
        out, err := perItem(c, 1, func(i int, it domain.Item) ([]domain.Item, error) {
            image, _ := c.String("image", i)
            // … do the work with c.Ctx() for cancellation
            return []domain.Item{{"id": "…"}}, nil
        })
        return nodes.Main(out), err
    })
}
```

To finish a node:
1. Register it in `All()` and any connection types in `Credentials()`.
2. Use `c.Ctx()` for every network call, so timeouts and stop work. Read a name/value
   setting (`keyvalue`: headers, fields…) with `nodes.Pairs`, which works out the
   expressions and returns an error when one fails, and add to an address with
   `nodes.QueryOf`: what the person wrote in it stays letter by letter, and only what an
   address cannot hold is escaped (a space becomes `%20`).
3. Say what each result was made from, so `$("Another step").item` finds the item it
   comes from: `perItem` does it. A step that builds its list itself calls
   `nodes.From(c, out, i)` with the positions of the input items it used, or with none
   when the result comes from all of them together. Without it, the engine recognizes the
   items passed on as they were, and pairs the rest by order only when there is one
   result per item.
4. Return clear errors that tell the user what to fix; the agent reads them too.
5. Add the icon to `internal/ui/web/src/lib/node-meta.ts` if it is new. An integration
   also sets `Brand`, the product's logo as a [simple-icons](https://simpleicons.org) slug,
   and imports it in `internal/ui/web/src/lib/brands.ts` (`TestBuiltinBrandsDrawn` fails
   while it is missing there). `BrandBy` picks the logo from a setting instead: the git
   trigger shows GitHub, GitLab or Gitea from `provider`, and Git otherwise. Steps that are
   capivaraflow's own or a protocol (container.*, ssh.*, email.*, http.request) keep
   their icon. `Brand` only describes the type (REST node types, `capi explain` shows it
   as "Logo"); stored workflows do not hold it.
6. Add a test for the logic that does not need the external system.
7. Add pt-BR and es entries for its texts (name, description, labels, help, options, prose placeholders) to `internal/ui/web/src/lib/i18n/nodes.json`; `TestNodeTextsTranslated` in `internal/nodes/i18n_test.go` fails while one is missing.

## AI steps

The AI steps live in `internal/nodes/native/ai_*.go` and reach models through
`Context.LLM()` (the `llm.Manager`). Each takes `provider`, `model` (empty: workspace and
provider defaults, as in `ai.llm`) and `temperature`. They are written to work with small
local models (llama.cpp with a 2B–4B model and an 8k context) as well as large hosted ones:

| Type | What it does |
|---|---|
| `ai.llm` | free prompt, text or JSON answer |
| `ai.classify` | one output per category (`DynamicOutputs` on `categories`) plus `fallback` for "none fits", empty text or an unusable answer; optional several categories and a confidence score |
| `ai.sentiment` | the same logic with positive/neutral/negative by default (custom list allowed) and an optional strength score |
| `ai.extract` | fields (string, number, boolean, date, list, object, objects with a JSON Schema of one object; description; required) become an object on the item |
| `ai.summarize` | per item or all items together; map-reduce in parts of `chunkChars` for long input; length, style (paragraphs or bullets), language |
| `ai.translate` | target and optional source language, keeps formatting, translates long texts in parts and joins them with the original whitespace |
| `ai.agent` | tool-calling loop with tools that are other workflows (`CallWorkflow`) or web requests, at most `maxSteps` rounds, then asks for the final answer |

How they stay reliable with small models (`ai_kit.go`):
- prompts are short, and long text is cut (`maxChars`) or split (`splitChunks`) to fit;
- answers that must be JSON send `CompleteRequest.Schema`: OpenAI-compatible servers get
  `response_format: json_schema` (llama.cpp turns it into a grammar), Anthropic gets
  structured outputs, other providers ignore it. Schemas list every key in `required`
  and make optional values nullable, as strict mode needs;
- the answer is parsed leniently (reasoning tags, code fences, text around the JSON,
  trailing commas, numbers written as text such as `R$ 1.234,50`, `yes`/`no`), checked,
  and retried once with the reason when it is wrong;
- when the server rejects a schema or temperature (HTTP 400/422), the manager sends the
  request once more without them.

`ai.agent` needs `nodes.ToolLLM` (`Manager.Chat`); API providers support it, while Codex CLI,
Claude Code CLI, Antigravity CLI and OpenCode providers return `nodes.ErrNoToolCalls`. Tool results are cut to 3000
characters each. `TestAILocalModel` runs the steps against a real server when
`CAPIVARAFLOW_TEST_LLM_URL` and `CAPIVARAFLOW_TEST_LLM_MODEL` are set; unit tests use a fake LLM.

## Built-in data nodes

The data nodes in [`internal/nodes/core/transform*.go`](../internal/nodes/core/) are the
building blocks the assistant combines instead of writing Code. Each runs per item unless
noted, keeps the item's other fields, and writes its result to a field it names by default
(changeable with "Result field").

| Type | Name | What it does |
|---|---|---|
| `core.splitOut` | Expand list | One item per element of a list field: the element alone, the original fields plus the element, or the element under a name; optional position field; keep items with empty lists |
| `core.summarize` | Group and summarize | Groups by one or more fields; per group: count, count distinct, sum, average, min, max, first, last, join as text, list, distinct list |
| `core.dedupe` | Remove duplicates | Compares all fields, chosen fields or all but some; keeps first or last; optional case-insensitive; removed items go to the `duplicates` output |
| `core.rename` | Rename fields | From → to with dot paths (moves fields in and out of objects), plus an optional regular-expression rename, top level or nested |
| `core.text` | Change text | Removes a prefix or a suffix (left as it is when absent), replaces every occurrence, trims or changes case, with or without case sensitivity; the result goes to `field` (default `text`). `core.if` has a matching compare mode (equals, contains, starts/ends with, empty, greater/less than) so text decisions need no code |
| `core.compare` | Compare lists | Inputs `a` and `b` matched by key fields; outputs `onlyA`, `onlyB`, `same`, `different` (with the changed dot paths) |
| `core.datetime` | Date and time | Now, read, format (presets or `DD/MM/YYYY`-style patterns), add/subtract, difference in a unit, start/end of minute…year, change time zone, extract a part. A date with no time is that day whatever the time zone; asked for its hour, it is a moment. Time zones are embedded (`time/tzdata`) |
| `core.crypto` | Encode and hash | MD5/SHA-1/SHA-256/384/512 hashes and HMAC (hex or Base64), random strings, UUIDs, Base64, URL and hex encode/decode |
| `core.jwt` | Signed token (JWT) | Create, check or read HS256/384/512 tokens; failed checks go to the `invalid` output |
| `core.html` | Read HTML | CSS selectors (text, attribute, inner or outer HTML, first or all matches) to fields, or a page to plain text |
| `core.xml` | XML | XML text ↔ object (`@attr` attributes, `#text` text, repeated elements as lists) |
| `core.markdown` | Markdown | Markdown → HTML (GitHub-style tables, task lists; raw HTML dropped unless allowed) and HTML → Markdown |
| `core.csv` | CSV | CSV text → one item per row (header row, loose quotes; the separator is found by itself unless set, and numbers are read as the file writes them, `1.234,50` too) and items → CSV text |
| `core.json` | JSON text | JSON text → object (into a field, onto the item, or one item per list element) and back |
| `core.fileMake` | Make a file | Text, JSON, CSV, HTML, XML or Markdown into a file object, per item or one for all items |
| `core.fileRead` | Read a file | A file object as text, JSON, or CSV rows (read as `core.csv` does) |

HMAC and JWT read their secret from a **Secret key** connection (`secretKey`, field
`secret`) or, less safely, from the Secret parameter. Selectors use
`github.com/andybalholm/cascadia` (BSD-2) and Markdown uses `github.com/yuin/goldmark` (MIT).

### Files in items

Items carry JSON only, so a file is a field holding a **file object**:

```json
{"fileName": "orders.csv", "mimeType": "text/csv; charset=utf-8", "size": 1234, "data": "<Base64>"}
```

`data` is standard Base64 (a `data:` URL is accepted when reading). Use `core.NewFile` and
`core.ReadFile` in Go so every node agrees on the shape. A node that sends files (e-mail
attachments, HTTP uploads) should accept the path of such a field, and a node that receives
files (downloads, incoming attachments) should output one. Files are kept in memory and in
execution records, so these nodes cap them at 25 MB (`core.FileMaxBytes`). The HTTP call
node already produces one with "Save the response as a file" (`asFile`: the name comes from
`Content-Disposition` or the URL); Send e-mail attaches the ones its `attachments` setting names; uploads do not read file objects yet.

## Steps that steer the run

Some core steps need the engine itself. They type-assert the context to `nodes.Flow`
(see [architecture.md](architecture.md#steering-a-run-engineflowgo-nodesflow)):
`RunBranch` (loop bodies), `Respond` (the webhook's answer), `Suspend` (pauses answered
later) and `Links` (the run's resume and approval addresses).

| Type | What it does |
|---|---|
| `core.loop` | Loop in batches: runs the steps after `batch` once per N items, then continues from `done` with what they returned (or the input). Pause between batches, stop or go on after a failing batch |
| `core.stop` | Stop with error: fails the run with a message and an optional code (expressions allowed); the error workflow receives both |
| `core.respond` | Answer the request: status, headers and a JSON, text or HTML body, the incoming items, a redirect or no body. A webhook left on its own (`respond: auto`, the default) waits for it whenever a run can get to one, and answers 202 at once when there is none (`core.RespondOf`) |
| `core.wait` | Wait for an amount of time (seconds to days), until a date and time (timezone), or until `$execution.resumeUrl` is called (timeout, then continue or fail) |
| `core.approval` | Ask for approval: title, message, button labels, written answer (none, optional, required), show the item's data, timeout; outputs `approved`, `rejected`, `timeout` |
| `trigger.error` | When a workflow fails: starts error workflows (the setting `errorWorkflowId` of the failing workflow) |
| `trigger.form` | On form sent: a public form at `/form/<path>` with text, e-mail, number, long text, choice, checkbox and date fields, required marks, title, description and a message or redirect after sending |
| `core.feed` | Read a news feed: RSS 2.0, RSS 1.0 and Atom (`encoding/xml`), limit, only entries after a date |
| `trigger.feed` | On new feed entries: checks a feed every N minutes and starts a run with the entries not seen before (kept in `trigger_states`) |
| `trigger.email` | When an e-mail arrives: checks a folder of a mailbox (an `imap` connection) every N minutes and starts a run with the messages that arrived since the last one it saw (the folder's UID, kept in `trigger_states`); mail from before the workflow was active starts nothing |
| `email.read` | Read e-mails: the latest (or unread) messages of a folder, optionally marked as read; attachments by name only (`internal/mailbox`) |
| `redis.run` | Redis: read or write, one operation per item on the user's Redis (a `redis` connection, `redigo`; answers of any command take the form of RESP3, `redisshape.go`): read, save (with an end and only-if-new), delete, exists, counter, expiry, find keys (SCAN), hashes, lists, publish, or any command as a list; risk by operation |
| `mongodb.run` | MongoDB: read or write on the user's MongoDB (a `mongodb` connection, the official Go driver): find (filter, order, limit), count, add, change (plain fields become `$set`; many, upsert), delete (never with an empty filter), pipeline; settings in extended JSON, ids and dates come out as text. `MONGODB_TEST_URI` runs its test against a real server |
| module triggers | A module's `triggers:` (e.g. `whatsapp.messageReceived`) implement `nodes.HookTrigger`: the scheduler registers active workflows at `/hooks/m/<workflow id>`, and `internal/api/hook_handlers.go` checks size and rate, the handshake, the signature, runs the events script and filters, deduplicates (`trigger_events`) and queues one run per event ([modules.md](modules.md#triggers-triggers)) |
| module triggers that ask | A trigger with `poll` (`trigger.telegram`, of the `telegram` module) implements `nodes.PollTrigger`: the scheduler asks it for news while the workflow is active (`scheduler.pollModule`) and starts one run per event; what it remembers is kept in `trigger_states`, and what happened before the workflow was active starts nothing ([modules.md](modules.md#triggers-that-ask-for-news-poll)) |

A run that waits goes on after the server restarts, with the same links and the same
deadline ([how](architecture.md#steering-a-run-engineflowgo-nodesflow)). One pause lasts
at most 30 days. A step that only steers the run sets `Resumes` in its descriptor: it is
entered again after a restart, so it does everything through the engine (`RunBranch`,
`CallWorkflow`, `Suspend`), always in the same order, and nothing of its own that would
happen twice.

## Connections (credential types)

A `CredentialType` describes a secret form (fields, and which fields are secret). Values
are encrypted by the vault ([security.md](security.md)) and given to nodes only through
`c.Credential()`. Secret fields are never returned by the API.

## Node sources

`Descriptor.Source` says where a step comes from. The engine treats all sources the
same way.

- `core`: the steps in `internal/nodes/core`;
- `native`: the steps in `internal/nodes/native`;
- `module`: the steps and triggers of a module (`internal/modules`), declarative HTTP
  calls or JavaScript ([modules.md](modules.md)).

Planned: **mcp**, tools from external MCP servers as steps. See [roadmap.md](roadmap.md).

## Steps a worker process can run

With the setting `roles.worker: process` (the default) the steps that only compute run in a process
of their own. Which ones is the `portable` list in `internal/engine/remote.go`
(`engine.Portable`): the data-shaping steps, `core.code` in JavaScript, and
`http.request` to a host outside the workspace. Every other step runs in the server,
module steps included. A new step that needs nothing of the server (no database, no
containers, no model) can be added to that list. See
[architecture.md](architecture.md#the-worker-role-engineremotego-approlesgo).

## SSH modules

`internal/nodes/native/sshmodules.go` holds the steps that bring a host to a described
state (`ssh.file`, `ssh.line`, `ssh.package`, `ssh.service`, `ssh.user`, `ssh.cron`,
`ssh.firewall`). Each is an `sshModule`: its parameters, a `vars` function that validates
them into shell variables, and a POSIX shell `body`. The program travels on the
connection's standard input (`sh -s`, or `sudo -n sh -s`), never on a command line. The
body uses three helpers: `change <action>` (something differs), `note <text>` (detail)
and `run <command>` (skipped in a check run); its last line is the result. Every module
returns `{host, name, changed, action, detail, output}` and sets `Check: true`, so a
check run shows the plan. To add one, write the `sshModule`, list it in `sshModules()`,
add its texts to `nodes.json` and a test that runs the body in a local shell with
stand-in tools (`sshmodules_internal_test.go`). `ssh.firewall` and `ssh.user` are only
tested by reading: they need root and the real tools.

## When a step fails

Every step that is not a trigger has two settings (the step's settings tab, `retryOnFail`
and `continueOnFail` in a patch, `retry` and `continue_on_error` in the YAML file): try
again up to four more times, waiting a second longer before each try, and go on when it
still fails, in which case each of its input items goes on with the error in `error`
instead of stopping the run.

Steps that work item by item (HTTP, AI, media, databases, SSH, containers, services and
the other native steps built on `perItem` in `internal/nodes/native/base.go`) keep a
failure on its own item when `continue_on_error` is set: the items that worked keep their
results, and only the failing one goes on as its input plus `error` (the plain message,
no `item N:` prefix). The retries are then made for that item alone, inside the step;
a stopped run still stops the step. Without `continue_on_error` the first failing item
fails the whole step (`item N: …`), and the engine retries the whole step. A failure
before the items start (a missing connection, a bad setting) is still the whole step's,
so every item carries it.

No step has an output of its own for failures. To do something else when one fails (another
source, a warning), let it go on and put a condition on the error right after it:

```yaml
- name: Get the rate
  type: http.request
  continue_on_error: true
  with: { url: https://api.example.com/usd }
- name: Failed?
  type: core.if
  with: { condition: "{{ $json.error }}" }
  next:
    true: Get it elsewhere
    false: Save it
```

The infrastructure steps are different. `infra.<kind>` (one per kind a workflow can own:
container, domain, job, volume, secret, config, network, service) does nothing when
the workflow runs except read the resource's state and pass on how to reach it: what it declares is applied when the
workflow is **published** (`internal/infra/managed.go`). `infra.action` does an action of
a resource during a run (restart, rollback, run a job…), once per item, and after one that
makes new copies of a container waits for its outcome (`nodes.Infra.Settle`); attach and
detach are refused there (they change the workflow itself). The setting `resource` of an
`infra.<kind>` step is YAML in the file and a form in the editor, the same one the
Infrastructure page has (`lib/infra/StepResourceDialog.svelte`).

`infra.apply` changes resources during a run, as the YAML files of a folder say
([Files of a repository](infrastructure.md#files-of-a-repository)). The files come from
whoever may push to the repository, so the step has no rights of its own: `c.Files()`
applies them through the REST API as the person who published the workflow (or who is
testing the draft), who is looked up at that moment. A step that lets outside content
change the workspace does the same instead of calling a service directly.

A step that takes a connection of a kind of database also takes a container of the
workspace that says how it is opened (its `login`, which templates write):
`connection: container/shop-db`. `nodeContext.containerLogin` builds the connection from it
when the step runs, the password read from its secret; nothing is stored.
