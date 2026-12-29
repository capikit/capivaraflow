# Node modules

capivaraflow keeps a small core of steps compiled into the binary (triggers, logic, code,
HTTP, tables, AI, SSH, containers, jobs) and gets everything else from **modules**:
folders with a `module.yaml`, installed while capivaraflow runs, without rebuilding it.
Most integrations only call a web API with a secret, so most modules are a YAML file
and nothing else.

## Built in or a module?

For each new integration, in this order:

1. **capivaraflow needs it to work** (triggers, logic, tables, infrastructure): built in.
2. **It is an open protocol or a system that keeps its way of talking for years** (SSH,
   e-mail, PostgreSQL, Redis): built in.
3. **It is a company's or a product's own API, which changes when they decide**: a module,
   so a fix does not wait for a release of capivaraflow.

A module only makes web requests, so what needs another protocol is built in whatever the
answer to 3. Telegram, Jenkins, AWX and the Slack and Discord webhooks were built in once
and are modules by this rule; what was saved with them keeps working.

## Official and community modules

**Official modules** live in [`modules/`](../modules) of this repository and are not part of
the program: a server downloads the ones it uses into the `modules` folder of its
`data_dir` and loads them from there, without a restart. An administrator installs them
from the step picker ("More tools to install") or in **Settings → Server → Modules**
(`PUT /api/v1/modules/{module}`). Removing one puts it back in the list, and is refused
while a workflow (as drawn or as published) or a connection uses it.

What is official is said by a **signed list** (`catalog.signed`): every module, each
version with the digest of its files, and what the interface shows of one before it is
installed (its `module.yaml`, logo and translations). It is signed with the key that
signs the releases; the public half comes in the binary. A server

- looks the list up when it starts and every 12 hours, or when an administrator clicks
  **Reload modules** (`POST /api/v1/modules/refresh`), and never goes back to an older one;
- installs a module only when the digest of what it downloaded is in the list, and checks
  the folder against the list again every time it starts;
- keeps the list and the modules on its disk, so it works without internet once it has them.

**Versions.** A module has its own version and is updated without updating capivaraflow:
the list shows **Update to 1.1.0** when there is a newer one (`update`). The version before
stays on the disk (`previous`), and **Go back** returns to it
(`POST /api/v1/modules/{module}/rollback`). A module that needs a newer capivaraflow says
which in `needs:`; an older server is offered the newest version it can run.

**What a server installs by itself.** It decides about a module once, the first time it
sees it in the list: installed when something saved there already uses its steps or
connections, waiting in the list otherwise. A server updated from a version that had
these steps built in downloads them on its first start, before its schedules and triggers
begin; it waits up to 45 seconds, then starts all the same and keeps trying. Until they
arrive, only the workflows that use them fail, and the list says why. The choices are the
`modules.official` setting (`internal/modules/choice.go`); it and the `modules` folder are
in the backup.

**A server without internet.** Copy the files of the
[`modules` release](https://github.com/capikit/capivaraflow/releases/tag/modules)
to a folder of the server and name it in the configuration; the signature is checked the
same way:

```yaml
modules:
  source: /srv/capivaraflow-modules
```

An https address of your own with the same files works too. `modules.public_key` is only
for a list you sign yourself; an empty `modules.source` leaves the server without
official modules.

**The modules folder is watched.** What is put, changed or deleted by hand in
`<data_dir>/modules/<id>/` is in use a few seconds later, without a restart or a click, and
open editors get the new steps (**Reload modules** does it at once):

- A change is taken when the files stayed the same between two looks (3 seconds apart), so
  a folder half copied waits. The whole module is checked first; when something is wrong,
  the version from before keeps running and the list of modules says why.
- A step that is running ends with the version it started with; the steps after it use the
  new one.
- Deleting the folder removes the module. While a workflow or a connection uses it, or an
  active workflow starts with one of its triggers, it keeps running until the server
  restarts and the list says so. An edit cannot drop a trigger in use either.
- A module put there is shown as **Community**, whether or not **Community modules** is on:
  that switch is about installing from the panel, and whoever writes in the server's own
  folders already controls it. Files that are not what the signed list says are never
  shown nor used as official: an official module that was edited is downloaded again (the
  edited files stay in `.replaced-<id>`), and to change one you give it a name of its own.

A step of a module that is not installed says so: publishing, applying a YAML file and the
assistant answer which module it needs. A workflow brought from another server can hold
one; it is drawn, and publishes after the module is installed.

**Community modules** are made by other people and kept in their own repositories.
capivaraflow does not check or guarantee them. An administrator installs them for the
whole server in **Settings → Server → Modules**:

1. Turn on **Community modules**. It is off on every server until an administrator turns
   it on; turning it off later stops new installs and keeps the installed ones.
2. Give the source and see what it is: name, version, licence, the addresses it reaches,
   how many steps it adds and whether it asks for a password or key.
3. Take responsibility for it and install. What is installed is exactly what was shown
   (the server compares its digest); if the source changed meanwhile, it is refused and
   the person looks again.

| Source | Installs |
|---|---|
| `owner/repo` or `github.com/owner/repo` | the module at the root of a GitHub repository (default branch) |
| `owner/repo/folder@v1.2.0` | the module in a folder, at a tag, branch or commit |
| `gitlab.com/group/project@v1.2.0` | the module at the root of a GitLab project (subgroups work) |
| `gitlab.com/group/project/-/folder@v1.2.0` | the module in a folder of a GitLab project |
| the address of a folder in the browser (`.../tree/main/folder`) | that folder |
| `https://example.com/my-module.zip` | the module at the root of a .zip (or its single top folder) |

It lives in `<data_dir>/modules/<module>/`. Its steps show in the step picker inside their
product with a **Community** mark. It never updates by itself: installing a newer version
replaces it, and workflows keep working because step types do not change. It cannot use an
official module's name, nor a prefix of the built-in steps, so nothing made for those
reaches it. Removing it leaves workflows that use its steps failing with an unknown step until it is
installed again; it is refused while active workflows start with one of its triggers.
Installs, removals and the switch go to the audit trail. All of it needs a person signed in
to the panel: an API key cannot do it (`POST /api/v1/modules/preview`, then
`POST /api/v1/modules {source, digest}`).

Included today (one folder each in `modules/`):

| Area | Modules |
|---|---|
| Google | `gmail`, `google-calendar`, `google-contacts`, `google-docs`, `google-drive`, `google-sheets`, `google-tasks`, `youtube` |
| Microsoft | `outlook`, `onedrive`, `excel-online`, `microsoft-teams`, `microsoft-todo` |
| Messaging | `whatsapp`, `slack-app`, `discord-bot` |
| Work and projects | `notion`, `airtable`, `trello`, `todoist`, `asana`, `clickup`, `monday`, `linear`, `jira`, `zendesk`, `calendly`, `typeform` |
| Development and operations | `github`, `gitlab`, `sentry`, `pagerduty` |
| Sales, payments and marketing | `stripe`, `mercado-pago`, `shopify`, `hubspot`, `pipedrive`, `mailchimp`, `brevo` |
| Files, social and media | `dropbox`, `s3-storage`, `instagram`, `facebook-pages`, `linkedin`, `x-twitter`, `elevenlabs` |
| Data, language and AI | `exchange-rates`, `openweather`, `deepl`, `openai-media` (pictures, moderation, embeddings) |

Their steps are actions (read, create, change). A module may also declare **triggers**
that start a workflow from the service's own webhook calls, with the service's handshake
and signature checked by capivaraflow ([Triggers](#triggers-triggers)); `whatsapp` has one.
Events of other services still start a workflow through `trigger.webhook` where the
service can call an address. Binary content (attachments, file uploads and downloads,
audio) is not handled by module steps yet.

Only `module.yaml`, `.js`, `.json`, `.md`, `.svg`, `.txt` and `LICENSE` files are
copied from the archive: a module never brings programs.

## `module.yaml`

```yaml
module: exchange-rates        # id: lowercase letters, digits, dashes; prefixes its step types
version: 1.0.0
name: Exchange rates
description: Reference exchange rates published by central banks.
product: Frankfurter          # the outside product (its entry in the step picker)
icon: icon.svg                # its own logo, a file of the module, or a line icon's name (see Logo)
iconDark: icon-dark.svg       # optional: the logo for the dark theme
license: MIT
hosts: [api.frankfurter.app]  # the only hosts its steps may call (*.example.com for subdomains)
credentials:                  # optional: kinds of secret, filled in under Connections
  - name: token
    displayName: Exchange token
    fields:
      - {name: token, label: Token, type: string, secret: true}
nodes:                        # steps (and/or triggers:, see Triggers)
  - type: latest              # the step type is exchange-rates.latest
    displayName: Get exchange rates
    description: Today's rate of one currency against others.
    category: data            # trigger | logic | data | http | ai | communication | infra
    risk: read                # read | write | destructive (default write)
    credential: token         # optional, one of credentials
    params:                   # the same fields as built-in steps (docs/nodes.md)
      - {name: from, label: From, type: string, default: USD}
    request: ...              # either request
    script: latest.js         # or script
    agentHints: Output items are {base, currency, rate, date}.
```

Settings use the same names and types as built-in steps (`ParamSpec` in
[nodes.md](nodes.md)): `showIf`, `options`, `multiline`, `secret`... A setting with
`showIf` counts under one choice of another setting only, and written on its own in a
file it makes that choice. Mark with
`advanced: true` what most people never touch: the step's panel keeps it under
**Advanced**, closed. Unknown keys are
refused, so typos fail at install time instead of at run time.

### A server of the person's own: `hostFrom`

Some products run on the person's own server, whose address the module cannot know. The
connection asks for it, and `hostFrom` names that field:

```yaml
hosts: []                     # may be empty when every step uses such a connection
credentials:
  - name: server
    displayName: Jenkins
    hostFrom: url             # steps with this connection may also call the server written here
    skipTLSFrom: insecure     # optional: a yes/no field that turns off the certificate check
    fields:
      - {name: url, label: Jenkins URL, type: string, required: true}
      - {name: insecure, label: Skip TLS verification, type: boolean, default: false}
```

Only that exact server is added: the same scheme (plain `http` is accepted here), name and
port. `skipTLSFrom` counts for that server and never for the module's `hosts`. The outbound
guard still applies, so a server on a private network must be opened in `outbound.allow`.
The list of modules says that the module reaches the server in its connection.

### Connections that sign in to an account: `oauth`

A credential with `oauth` is authorized in the browser instead of holding a pasted token
(OAuth 2, authorization code with PKCE):

```yaml
credentials:
  - name: account
    displayName: Example account
    oauth:
      authUrl: "https://accounts.example.com/oauth/authorize"
      tokenUrl: "https://accounts.example.com/oauth/token"
      scopes: [files.read, files.write]
      params: {access_type: offline}   # optional: extra values for the authorization address
      clientAuth: body                 # optional: where the token request carries the secret (body | header)
      help: Create the client under Settings > Developers.
    fields:                            # optional: other values ({name} in the addresses reads them)
      - {name: tenant, label: Tenant, type: string, default: common}
```

capivaraflow adds the `clientId` and `clientSecret` fields itself: the person creates a
client at the service (registering the callback address the form shows,
`<server>/api/v1/oauth/callback`), saves the connection and presses **Connect account**.
Steps then read `credential.accessToken`, which is renewed before it ends when the service
gave a refresh token. Tokens are sealed with the connection and never returned by the API.
The addresses must use HTTPS (plain HTTP only for this machine, while developing).

### Declarative steps: `request`

```yaml
request:
  method: GET
  url: "https://api.github.com/repos/{{ params.repo }}/issues"
  headers: {Authorization: "Bearer {{ credential.token }}"}
  query: {state: "{{ params.state }}"}
  body: {title: "{{ params.title }}"}     # sent as JSON; omit for none
  output: "{{ response.body.map(i => ({ number: i.number, title: i.title })) }}"
```

Every string may hold `{{ }}` expressions that see:

- `params`: the step's settings, already resolved for the current item;
- `credential`: the fields of the chosen connection;
- `$json`: the incoming item;
- `response` (in `output` only): `{status, headers, body}`, with `body` parsed when it is JSON.

A string that is one expression keeps its type (numbers stay numbers in the body).
A body field whose expression comes out empty is left out, so optional settings need no
special care. A body that is one string is sent as it is: set its `Content-Type` in
`headers` (`$h.form({...})` builds a form body).
Without `output` the step passes the response body on. An array becomes one item per
element. An answer of 400 or more fails the step with the status and the start of the body.

### Script steps: `script`

For logic that needs more than one request, a step names a `.js` file of the module
that defines `execute(input)`:

```js
function execute(input) {
  // input: { json, params, credential, step }  (step: the type of the step, when several share a script)
  var r = http.request({ method: 'GET', url: 'https://api.github.com/repos/' + input.params.repo,
                         headers: { Authorization: 'Bearer ' + input.credential.token } });
  return { stars: r.body.stargazers_count }; // object -> one item, array -> many
}
```

The script runs once per item in capivaraflow's JavaScript engine. It sees only `input`,
`http.request({method, url, headers, query, body})` and `console.log` (written to the
execution log). Expressions and scripts also have the `$h` helpers (`base64`, `base64url`, `sha256`,
`hmacSha256`, `form`, `uuid`...). It has no file, process, network or workflow access beyond that.

- `sleep(seconds)` pauses, to ask again later whether a job has finished.
- The script stops after 5 minutes. A step that waits for long work says how long it may
  take with `maxMinutes` (up to 1440), beside `script`.
- A request can also take `maxBytes` (keep only the start of a long answer) and
  `text: true` (give the answer as text even when it is JSON).
- When the step continues on errors, an item that fails goes on with its `error` and the
  others are not affected, as in built-in steps.

## Triggers: `triggers`

A trigger starts a workflow when the service calls capivaraflow. Each active workflow
whose first step is a module trigger gets its own address, **`/hooks/m/<workflow id>`**
(and `/hooks/m/<workflow id>/<step id>` for each further one, when a workflow has several).
The editor shows it with a copy button, to paste in the service's webhook settings. It
answers only while the workflow is published and active, keeps its address when the
module is updated, and runs the trigger code of the module installed at that moment.

```yaml
credentials:
  - name: app
    displayName: Example app
    fields:
      - {name: token, label: Token, type: string, secret: true}
      - {name: verifyToken, label: Verify token, type: string, secret: true}
      - {name: secret, label: Signing secret, type: string, secret: true}
triggers:
  - type: orderPaid              # the step type is example.orderPaid
    displayName: Order paid
    description: Starts the workflow when an order is paid.
    credential: app              # the connection holding the secrets below
    params:                      # settings, as for steps; filters read them
      - name: currency
        label: Only in these currencies
        type: string
        noExpr: true
        placeholder: "USD, EUR"
    verify:                      # optional: the subscription handshake (a GET)
      query: {mode: hub.mode, token: hub.verify_token, challenge: hub.challenge}
      expectMode: subscribe      # optional
      tokenFrom: verifyToken     # the connection field the token must equal
    signature:                   # required; {scheme: none} for a service that signs nothing
      scheme: hmac-sha256        # hmac-sha256 | hmac-sha1 | token | none
      header: X-Example-Signature
      prefix: "sha256="          # optional, before the hash
      keyFrom: secret            # the connection field holding the key
      encoding: hex              # hex (default) | base64
    events: events.js            # turns one delivery into events
    filters:                     # keep events whose field is one of the setting's values
      - {param: currency, field: currency}
    idField: orderId             # or a list ([orderId, status]): an event seen before starts nothing
    output:                      # the fields of an event, with samples
      - {name: orderId, description: the order, sample: ord_123}
      - {name: currency, sample: USD}
      - {name: total, sample: 10.5}
```

```js
// events.js: input is {body, query, params}; body is the parsed JSON body.
function execute(input) {
  return (input.body.orders || []).map(function (o) {
    return { orderId: o.id, currency: o.currency, total: o.amount / 100 };
  });
}
```

What capivaraflow does with a call, in order:

1. **Limits**: the body may hold 1 MB; each workflow takes 600 calls a minute.
2. **Handshake**: a `GET` answers `verify`: the mode must be `expectMode`, the token must
   equal the connection field `tokenFrom` (compared in constant time), and the challenge
   is sent back as plain text. A trigger without `verify` refuses `GET`.
3. **Signature**, before anything reads the body: `hmac-sha256` and `hmac-sha1` compute
   the keyed hash of the raw body with the connection field `keyFrom` and compare it, in
   constant time, with the header (after `prefix`, in `encoding`); `token` compares the
   header with the field. A missing or wrong header, another scheme, or a connection
   without the key is refused with 403.
4. **Events**: the `events` script runs in the same sandbox as script steps, without
   `http.request`, for at most 2 seconds; it returns a list of flat objects (at most 500,
   64 KB each). An error or a timeout answers 500 and is logged without the body.
5. **Filters**: a filter keeps the events whose `field` is one of the values of the
   setting `param` (comma-separated, case ignored; empty, `all` or `*` keep everything).
6. **Deduplication**: an event whose `idField` value (joined, when a list) was seen in the
   last 8 days for this workflow starts nothing, so the service's retries are safe. Only a
   hash of the id is kept (`trigger_events`).
7. **Runs**: one queued run per event, whose input is the event itself. The call is
   answered at once with `{"received", "started", "duplicates", "filtered"}`.

Neither the body, the signature nor the connection's values are logged, and an execution
keeps only its event. A test run of the draft gets the sample event made from `output`,
so the steps after the trigger can be built before the service calls. Triggers are checked
when the module is installed (the connection fields they name, the filters, `idField`,
the script's syntax). A module whose triggers start active workflows cannot be removed,
and an update cannot drop such a trigger: deactivate those workflows first.

### Triggers that ask for news: `poll`

Some services are asked for news instead of calling. Such a trigger names a script in
`poll`, and takes no `signature`, `verify`, `events`, `filters` or `idField`:

```yaml
triggers:
  - type: message
    displayName: When a message arrives
    description: Starts the workflow for each message.
    credential: bot
    poll: messages.js
    output:
      - {name: text, sample: Hello}
```

```js
function execute(input) {
  // input: { params, credential, state, wait, test }
  // returns a list of { event, state }
}
```

- While the workflow is active the script runs again about two seconds after the last check
  ended, and ten seconds after one that failed. It may hold a request open for `wait`
  seconds, so news arrive at once.
- Each `event` starts one run. `state` is what to remember after it; the next check
  receives the last one. It is saved before the run starts, so an event is never handled
  twice (a crash at that moment may lose it).
- At the first check, or after the connection changes, `state` is `null`: return only where
  the news are now. Events returned then start nothing.
- In a test run of the draft `test` is true: return the newest event that is waiting,
  without marking it as read, or throw an error that says what to do.

The `telegram` module is an example.

## WhatsApp: receiving messages

The `whatsapp` module's trigger **Message received** (`whatsapp.messageReceived`) takes
the webhook calls of the WhatsApp Business Platform (Cloud API). Set it up once:

1. In the Meta developers site, create an app of the Business type and add the WhatsApp
   product to it. Note the **phone number ID** shown next to the business number (not the
   number itself).
2. In the business settings, create a system user, give it the app and the
   `whatsapp_business_messaging` permission, and create a **permanent token** for it.
3. In the app settings (Basic), show and copy the **app secret**.
4. Choose a **verify token**: any long random value.
5. In capivaraflow, create a **WhatsApp business number** connection with the token, the
   phone number ID, the verify token and the app secret.
6. Build the workflow with the trigger **Message received** and that connection
   ([an example](examples/whatsapp-cloud-ai-reply.yaml)), then publish it.
   The trigger shows its webhook address: copy it.
7. In the app's WhatsApp configuration, edit the webhook: paste the address as the
   callback URL and the verify token, and verify it (capivaraflow answers the check).
   Then subscribe the `messages` field.

Each message starts one run with `{kind, messageId, from, name, timestamp, type, text,
phoneNumberId, replyTo}` and, for pictures, audio, video, documents and stickers,
`mediaId`, `mimeType`, `caption`, `filename`. Delivery and read statuses are a separate
kind (`status`, with `status` and `recipientId`), off by default. **Reply to a message**
(`whatsapp.reply`) answers the person who wrote, from the number that received it, quoting
their message: map the trigger's event as the message (by default the current item), so
the number never comes from anything else. Outside the 24 hours after the person last
wrote, only templates are delivered (`whatsapp.sendTemplate`).

## Limits

These apply to declarative steps and scripts alike:

- Requests go only to the module's `hosts` and to the server in its connection
  ([`hostFrom`](#a-server-of-the-persons-own-hostfrom)). Redirects elsewhere are refused.
- Requests must use HTTPS. Plain HTTP is allowed only for `localhost` and `127.0.0.1`, while developing
  (and those addresses must be opened in `outbound.allow`), and for the server in the connection.
- The error of a request that fails names the server and never the whole address, which may
  hold a secret.
- Requests go through the outbound guard: loopback, link-local and private addresses are
  refused unless the server's configuration opens them ([security.md](security.md#outbound-connections-ssrf-guard)).
- Each request has 60 seconds and at most 8 MB of answer.
- A module's id cannot be a prefix of capivaraflow's own steps (`http`, `table`, `docker`...).
- Its step types are always `<module>.<type>`, so two modules never collide. Only an official
  module that took the place of something built in keeps the old name, with `as`
  (`trigger.telegram`, the connection type `telegramApi`).

## Logo

A module brings its own logo, so it shows it on any server without capivaraflow
knowing the product: put an `icon.svg` in the folder and name it in `icon`. Add
`iconDark` when the drawing does not read on a dark background. The step picker, the
canvas, the connections and the list of modules draw it in its own colours.

The file is at most 64 KB and holds a plain drawing. Scripts, event attributes,
animations, other documents inside it, and anything loaded from an address are refused
when the module is installed. The interface draws it only as a picture (`<img>`), where
nothing in it can run, and the server sends it with a policy that allows nothing.

Without a file, `icon` names a line icon: `banknote`, `bell`, `calendar`, `chart-line`,
`cloud`, `database`, `file-text`, `git-pull-request`, `puzzle`, `shopping-cart` and
`users`, plus the ones the built-in steps use (`globe`, `mail`, `send`, `server`,
`message-square`...). Unknown names show a box. A step may name its own line icon, used when
the module has no logo.

The official modules follow the same rule. Their drawings come from simple-icons (CC0),
Ionicons (MIT) and lobe-icons (MIT), see [NOTICE](../NOTICE); exchange-rates, monday,
openweather and pipedrive have none we may use and show a line icon.

## Languages

Write the module's texts in English in `module.yaml`. For the interface's other
languages, add `locales/pt-BR.json` and `locales/es.json`, each a list of
`"English text": "translation"`:

```json
{
 "List orders": "Listar pedidos",
 "The latest orders.": "Os pedidos mais recentes."
}
```

Names, descriptions, labels, help, options and placeholders can be translated. A text
without a translation shows in English. The window that shows a community module before it is
installed has its description in the person's language too (`descriptions` in what
`POST /api/v1/modules/preview` answers). A module translates only its own texts, never
capivaraflow's or another official module's. Official modules must have both languages
(`TestOfficialModulesTranslated`).

## Writing one

1. `capi module new tickets` creates the folder `tickets` with a module that already works
   (`--script` adds a step in JavaScript; `--name "Tickets"` gives the name people read).
   Change it into what you need. For larger examples, see
   [`modules/exchange-rates`](../modules/exchange-rates) (declarative) and
   [`modules/github`](../modules/github) (declarative plus a script).
   `capi module check ./tickets` checks it as installing would, and also the folder's name
   and the names already taken. It needs no server, and runs and sends nothing. It says what
   the module reaches, its connections and steps, and the texts not translated yet. An error
   names the line and the step (`line 21, step "repository": unknown field "displayNmae"; did
   you mean "displayName"?`), and the command exits with 1, so it can be a step of a CI job;
   `-o json` is for programs.
2. Put the folder in `<data_dir>/modules/` of your server: it is loaded within seconds,
   again each time you save a file. To share it, push it to a GitHub or GitLab repository,
   or zip it, and install it from the panel.
3. Official modules go in `modules/<id>/` of this repository. A published version never
   changes: after editing one, raise `version` in its `module.yaml` (and set `needs` when it
   uses something only a newer capivaraflow has) and run `make modules`, which records the
   digest in `modules/versions.json`; a test fails while that was not done. To try them on
   a server of your own before they are published, `go run ./scripts/modules dev DIR` signs
   them with a key made then and prints the two settings to start the server with. They
   reach the servers when the owner of the releases runs `make sign-modules`
   ([development.md](development.md)). These tests keep them honest:
   - `go test ./internal/modules` runs **every step** against canned answers: it must build
     its requests and read an answer without an error, call only the module's hosts, and
     send the connection's secret. `modules/<id>/testdata/samples.json` gives a step its
     settings, the answers of the service and what must be sent or come out:
     `{"<type>": {"params": {...}, "credential": {...}, "answers": [...], "sent": ["text in a request"], "expect": [items]}}`.
     Give at least the steps with logic (scripts, shaped output) a sample. Every
     **trigger** must refuse an unsigned call and answer its handshake; its sample gives a
     delivery and the events it makes: `{"<trigger>": {"params": {...}, "body": {...}, "expect": [events]}}`.
   - `go test ./internal/app` loads them next to the built-in steps (a module cannot take
     a name those use: `slack` and `discord` are taken, hence `slack-app`, `discord-bot`)
     and fails while one of their texts has no pt-BR and es version in
     its `locales/` files (product names need none).

Write names and descriptions in your own words; the rules in
[conventions.md](conventions.md) apply to modules too.
