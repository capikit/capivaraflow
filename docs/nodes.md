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
| `Layer` | `flow`, `data`, `apps` or `infra`: the part of capivaraflow the step belongs to, shown by its wire colour and palette tab. Empty: `infra` for the infra category, `flow` otherwise |
| `Product` | Only for integrations with an outside product (`Docker`, `Telegram`, `Jenkins`, `AWX`): the palette lists them under Integrations by product. The rest of the interface never names other products |
| `Kind` | `trigger`, `action` or `logic` |
| `Risk` | `read`, `write` or `destructive`. Drives approvals (see [agent.md](agent.md)). Be honest: anything that changes external state is at least `write` |
| `RiskBy` | refines `Risk` by a parameter value (`operation`: list is read, remove destructive). `Risk` stays the highest level; `nodes.RiskFor` gives one node's level |
| `Params` | `ParamSpec` list. Code parameters set `Language`, or `LanguageFrom` (a sibling parameter that chooses the language) plus `LanguageDefaults` (starter code per language). Types: `string`, `number`, `boolean`, `options`, `json`, `code`, `collection`, `keyvalue`, `workflow` (a picker of the workspace's workflows). `ShowIf` hides fields conditionally, and `Secret` marks a parameter that holds a secret (see below) |
| `Inputs`, `Outputs`, `DynamicOutputs` | port names; `main` is the default |
| `BranchOutputs` | outputs whose steps run *inside* the step, through `nodes.Flow.RunBranch` (a loop's body), instead of after it |
| `Credentials` | accepted connection types |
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
Steps that only read need nothing: they run as usual.

## Native node or module?

Compile a node into capivaraflow only when it needs what a module cannot reach: the engine,
containers, the user's tables, SSH, or several outputs. An integration that calls a web
API with a secret is a **module** ([modules.md](modules.md)): a `module.yaml` in
`modules/`, installed at run time, which keeps the binary small.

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
2. Use `c.Ctx()` for every network call, so timeouts and stop work.
3. Return clear errors that tell the user what to fix; the agent reads them too.
4. Add the icon to `internal/ui/web/src/lib/node-meta.ts` if it is new. An integration
   also sets `Brand`, the product's logo as a [simple-icons](https://simpleicons.org) slug,
   and imports it in `internal/ui/web/src/lib/brands.ts` (`TestBuiltinBrandsDrawn` fails
   while it is missing there). `BrandBy` picks the logo from a setting instead: the git
   trigger shows GitHub, GitLab or Gitea from `provider`, and Git otherwise. Steps that are
   capivaraflow's own or a protocol (container.*, ssh.*, email.*, http.request) keep
   their icon. `Brand` only describes the type (REST node types, `capi explain` shows it
   as "Logo"); stored workflows do not hold it.
5. Add a test for the logic that does not need the external system.
6. Add pt-BR and es entries for its texts (name, description, labels, help, options, prose placeholders) to `internal/ui/web/src/lib/i18n/nodes.json`; `TestNodeTextsTranslated` in `internal/nodes/i18n_test.go` fails while one is missing.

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
| `core.datetime` | Date and time | Now, read, format (presets or `DD/MM/YYYY`-style patterns), add/subtract, difference in a unit, start/end of minute…year, change time zone, extract a part. Time zones are embedded (`time/tzdata`) |
| `core.crypto` | Encode and hash | MD5/SHA-1/SHA-256/384/512 hashes and HMAC (hex or Base64), random strings, UUIDs, Base64, URL and hex encode/decode |
| `core.jwt` | Signed token (JWT) | Create, check or read HS256/384/512 tokens; failed checks go to the `invalid` output |
| `core.html` | Read HTML | CSS selectors (text, attribute, inner or outer HTML, first or all matches) to fields, or a page to plain text |
| `core.xml` | XML | XML text ↔ object (`@attr` attributes, `#text` text, repeated elements as lists) |
| `core.markdown` | Markdown | Markdown → HTML (GitHub-style tables, task lists; raw HTML dropped unless allowed) and HTML → Markdown |
| `core.csv` | CSV | CSV text → one item per row (separator, header row, numbers, loose quotes) and items → CSV text |
| `core.json` | JSON text | JSON text → object (into a field, onto the item, or one item per list element) and back |
| `core.fileMake` | Make a file | Text, JSON, CSV, HTML, XML or Markdown into a file object, per item or one for all items |
| `core.fileRead` | Read a file | A file object as text, JSON, or CSV rows |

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
`Content-Disposition` or the URL); uploads and e-mail attachments do not read file objects yet.

### Media steps and files in volumes

Audio, pictures and videos are too big for items, so the media steps keep them in a
**volume** of the workspace and pass on a reference instead of the bytes:

```json
{"volume": "media", "path": "speech/run-0.wav", "fileName": "run-0.wav", "mimeType": "audio/wav", "size": 182044, "duration": 1.9}
```

The helpers are in `internal/nodes/native/media_files.go`. A step names a volume by its name,
resolved to the workspace's volume resource (created when missing, then listed with the
others; `Context.Volumes`, `Store.EnsureVolumes`); `writeVolumeFile` writes inside it with
`os.Root`, so a path cannot leave it.
`readMediaFile` accepts a reference, a file object or a path in the step's volume.

| Type | Name | What it does |
|---|---|---|
| `media.speech` | Text to speech | A text to a WAV file through a `/audio/speech` service (hosted, or a speech server run as a deployment of the workspace and reached by its service's name), or ElevenLabs; adds the length in seconds |
| `media.image` | Create a picture | A description (plus a fixed style) to a picture with the workspace's NVIDIA or OpenAI-compatible provider (`nodes.Pictures`, implemented in `internal/llm/pictures.go`) |
| `media.align` | Time the speech | A WAV and the text spoken in it to `{"words":[{"text","start","end"}],"duration"}`, for karaoke captions and lip sync |
| `media.video` | Make a video | Scenes (picture, audio, captions, texts on screen) to an MP4 |
| `media.animate` | Animate characters | Drawing files (characters, props, backgrounds) moved on a timeline timed by the speech, with lip sync, camera shots, captions and sound cues, to an MP4; `mode: describe` lists each character's poses, expressions and channels. The drawing format and the timeline are in [animation.md](animation.md) |

How `media.video` works:
- `internal/media/compose` plans the video without I/O: an ASS subtitle file and the ffmpeg arguments. The ASS file holds the karaoke captions, the texts on screen (box or plain, optionally revealed line by line) and a fixed header. The ffmpeg arguments cover the slow zoom, scene concatenation, background music and a sound between scenes.
- The plan runs in a container of the built-in engine: the pinned `FFmpegImage` (a static ffmpeg with libass and x264), with the volume mounted at `/work/vol`.
- Pictures and audio files from another volume, and file objects, are copied in through `Spec.Files`.
- The typeface is Montserrat ExtraBold (SIL Open Font License, `internal/media/compose/fonts/OFL.txt`), embedded and handed to libass through `fontsdir`.

- Captions are timed by a scene's word timings when it has them (`timing` for `items` scenes, read from `{{ $json.timing }}` by default; `words` in a `list` scene): one to one when the caption has the same words, otherwise by each word's position in the text. Without them the time is shared out by the words' lengths.

An app's video block on the same volume plays the result.

How `media.align` works (`internal/media/align`, pure Go, no models or downloads):
- `ReadWAV` reads 16-bit PCM (mono, stereo, streamed files of unknown size) into mono samples.
- Loudness in 20 ms windows every 10 ms, with a threshold between the recording's quiet floor and its loud peaks, finds the voiced stretches and the silences inside the speech.
- Each written word weighs its syllables (vowel groups, with rough Portuguese, Spanish and English diphthong and hiatus rules) plus a little per letter; numbers count as the words they are read as (`SpellNumber`: "240" is "duzentos e quarenta", "doscientos cuarenta", "two hundred forty").
- A dynamic programme decides which silences hold which word boundaries: a stretch whose speaking rate is far from the overall rate costs more, a silence left inside words costs its length, and a sentence end or comma earns a bonus for a silence. Inside a stretch words follow the voiced time. Every time stays inside the audio.
- On a 12-second Portuguese speech the word starts are within about 0.08 s of a speech recogniser's on average.
- `Visemes(words, lang, fps, frames, loudness)` gives one mouth shape per frame (X rest, A closed m/b/p, B teeth, C open e, D wide a, E round o, F pucker u/w, G lip on teeth f/v), each held at least two frames; quiet frames rest. `Loudness` measures each video frame from 0 to 1. Both are for steps that animate characters.

## Steps that steer the run

Some core steps need the engine itself. They type-assert the context to `nodes.Flow`
(see [architecture.md](architecture.md#steering-a-run-engineflowgo-nodesflow)):
`RunBranch` (loop bodies), `Respond` (the webhook's answer), `Suspend` (pauses answered
later) and `Links` (the run's resume and approval addresses).

| Type | What it does |
|---|---|
| `core.loop` | Loop in batches: runs the steps after `batch` once per N items, then continues from `done` with what they returned (or the input). Pause between batches, stop or go on after a failing batch |
| `core.stop` | Stop with error: fails the run with a message and an optional code (expressions allowed); the error workflow receives both |
| `core.respond` | Answer the request: status, headers and a JSON, text or HTML body, the incoming items, a redirect or no body, for webhooks with `respond: respondNode` |
| `core.wait` | Wait for an amount of time (seconds to days), until a date and time (timezone), or until `$execution.resumeUrl` is called (timeout, then continue or fail) |
| `core.approval` | Ask for approval: title, message, button labels, written answer (none, optional, required), show the item's data, timeout; outputs `approved`, `rejected`, `timeout` |
| `trigger.error` | When a workflow fails: starts error workflows (the setting `errorWorkflowId` of the failing workflow) |
| `trigger.form` | On form sent: a public form at `/form/<path>` with text, e-mail, number, long text, choice, checkbox and date fields, required marks, title, description and a message or redirect after sending |
| `core.feed` | Read a news feed: RSS 2.0, RSS 1.0 and Atom (`encoding/xml`), limit, only entries after a date |
| `trigger.feed` | On new feed entries: checks a feed every N minutes and starts a run with the entries not seen before (kept in `trigger_states`) |
| `trigger.email` | When an e-mail arrives: checks a folder of a mailbox (an `imap` connection) every N minutes and starts a run with the messages that arrived since the last one it saw (the folder's UID, kept in `trigger_states`); mail from before the workflow was active starts nothing |
| `email.read` | Read e-mails: the latest (or unread) messages of a folder, optionally marked as read; attachments by name only (`internal/mailbox`) |
| `redis.run` | Redis: read or write, one operation per item on the user's Redis (a `redis` connection, `go-redis`): read, save (with an end and only-if-new), delete, exists, counter, expiry, find keys (SCAN), hashes, lists, publish, or any command as a list; risk by operation |
| `mongodb.run` | MongoDB: read or write on the user's MongoDB (a `mongodb` connection, the official Go driver): find (filter, order, limit), count, add, change (plain fields become `$set`; many, upsert), delete (never with an empty filter), pipeline; settings in extended JSON, ids and dates come out as text. `MONGODB_TEST_URI` runs its test against a real server |
| module triggers | A module's `triggers:` (e.g. `whatsapp.messageReceived`) implement `nodes.HookTrigger`: the scheduler registers active workflows at `/hooks/m/<workflow id>`, and `internal/api/hook_handlers.go` checks size and rate, the handshake, the signature, runs the events script and filters, deduplicates (`trigger_events`) and queues one run per event ([modules.md](modules.md#triggers-triggers)) |
| `trigger.telegram` | When a Telegram message arrives: reads the bot's new messages (long polling, `scheduler.pollTelegram`) and starts one run per message with `{chatId, text, fromName, …, message}`; the last update read is kept in `trigger_states`, and messages written before the workflow was active start nothing. One active workflow per bot |

Waits live in memory: a restart ends them (the run fails as interrupted; the server waits for running steps before it stops, not for pauses), and one pause
lasts at most 30 days.

## Connections (credential types)

A `CredentialType` describes a secret form (fields, and which fields are secret). Values
are encrypted by the vault ([security.md](security.md)) and given to nodes only through
`c.Credential()`. Secret fields are never returned by the API.

## Planned node sources

The `Descriptor.Source` field anticipates more node origins:
- **manifest**: declarative YAML or JSON integrations (HTTP calls described as data);
- **script**: JavaScript nodes;
- **mcp**: tools from external MCP servers.

The engine treats all sources the same way. See [roadmap.md](roadmap.md).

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

The infrastructure steps are different. `infra.<kind>` (one per kind a workflow can own:
pod, deployment, service, route, job, volume, secret, config, network) does nothing when
the workflow runs except read the resource's state: what it declares is applied when the
workflow is **published** (`internal/infra/managed.go`). `infra.action` does an action of
a resource during a run (restart, rollback, run a job…), once per item; attach and detach
are refused there (they change the workflow itself).
