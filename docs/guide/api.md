# The REST API

Your own programs can ask capivaraflow for almost anything the screen does. After this page you can make a key, start a workflow and read its result, use the tables, receive calls from other systems and find the address of everything else.

A REST API is a set of web addresses that answer programs instead of people. You send a request, and the answer comes as JSON, a text format every language can read. The examples use `curl`, which makes requests from a terminal, and `jq`, which picks parts of the answer.

## Make a key and try it

A key is a long password for programs. It acts as you: it reaches your workspaces, and does there what your role allows.

1. In the menu under your initials, at the top on the right, open **Settings** → **My account** and find **API keys**.
2. Write a name that says which program will use it, and choose **Terminal and REST API**.
3. If the program only reads, tick **Read-only: can look, cannot change or run**.
4. Press **New key** and copy the key. It is shown only once.
5. Put it in a variable and ask for your workspaces:

```bash
export CAPIVARAFLOW_TOKEN="the key you copied"
API=https://capivaraflow.example.com/api/v1
AUTH="Authorization: Bearer $CAPIVARAFLOW_TOKEN"

curl -s $API/workspaces -H "$AUTH"
```

The answer lists each workspace with your role in it:

```json
[{"id": "01a2ba52-5792-7971-a4fc-2625ab08b549", "name": "Main", "createdAt": "2026-12-01T12:00:00Z", "role": "owner"}]
```

Almost every address begins with the workspace, by its `id` and not by its name. Keep it for the next examples:

```bash
WS=01a2ba52-5792-7971-a4fc-2625ab08b549
```

## Start a workflow and read its result

```bash
# find the id of the workflow, and keep it
curl -s $API/workspaces/$WS/workflows -H "$AUTH" | jq -r '.[] | "\(.id)  \(.name)"'
WORKFLOW=01a2bc64-d72d-7019-af07-d03fc17aaf71

# start it, with the data its first step expects
RUN=$(curl -s -X POST $API/workspaces/$WS/workflows/$WORKFLOW/run -H "$AUTH" \
  -H "Content-Type: application/json" \
  -d '{"triggerData": {"name": "Ana Lima", "phone": "555-0100", "people": 12}}' | jq -r .executionId)

# how it is going, and what each step gave
curl -s $API/workspaces/$WS/executions/$RUN -H "$AUTH" | jq '{status, error, nodeRuns}'
```

The answer to the start comes at once, while the workflow is still running. Ask for the run again until `status` is one of the last three:

| `status` | Meaning |
|---|---|
| `queued`, `running` | It has not finished yet |
| `waiting` | It waits for a person, a call or a date |
| `success` | Every step worked |
| `error` | A step failed. `error` says why |
| `canceled` | Somebody stopped it |

Each item of `nodeRuns` is a step, with its name, its `status` and what it gave in `output`. This way of starting uses the draft of the workflow. To start the published version, use a webhook, as below.

## Read and change a table

```bash
# add one row, or several in a list
curl -s -X POST $API/workspaces/$WS/tables/quotes/rows -H "$AUTH" \
  -H "Content-Type: application/json" \
  -d '[{"name": "Ana Lima", "people": 12}, {"name": "Bruno Reis", "people": 30}]'

# the newest 50 with 20 people or more
curl -s -G $API/workspaces/$WS/tables/quotes/rows -H "$AUTH" \
  --data-urlencode 'where=[{"column": "people", "op": "gte", "value": 20}]' \
  --data-urlencode 'sort=-created_at' --data-urlencode 'limit=50'

# change row 13, then delete it
curl -s -X PATCH $API/workspaces/$WS/tables/quotes/rows/13 -H "$AUTH" \
  -H "Content-Type: application/json" -d '{"answered": true}'
curl -s -X DELETE $API/workspaces/$WS/tables/quotes/rows/13 -H "$AUTH"
```

Reading answers `{"rows": […], "total": 3}`. `total` counts every row that matches, so you know whether to ask for more with `offset`. The comparisons for `op` are `eq`, `ne`, `gt`, `gte`, `lt`, `lte`, `contains`, `startsWith`, `in`, `empty` and `notEmpty`.

## See your programs

```bash
curl -s $API/workspaces/$WS/infra/container -H "$AUTH" \
  | jq -r '.[] | "\(.name)  \(.status.state)  \(.status.summary)"'

curl -s -X POST $API/workspaces/$WS/infra/container/shop/actions/restart -H "$AUTH"
```

The state is `ready`, `progressing`, `failed`, `stopped`, `idle` or `unknown`. When something is wrong, `status.reason` and `status.message` say what. The same addresses work with `domain`, `job`, `volume` and `secret` in the place of `container`.

## Let another system start a workflow

A webhook is an address that another system calls when something happens there. The caller needs no key of capivaraflow. This workflow receives an order, saves it in the table `orders` and answers with its number. The table needs the columns `customer` and `total`:

```yaml
workflow: New order
steps:
  - name: Order received
    type: trigger.webhook
    with:
      path: new-order
      secret: a-long-text-only-the-two-sides-know
  - name: Save the order
    type: table.insert
    with:
      table: orders
      values:
        customer: "{{ $json.body.customer }}"
        total: "{{ $json.body.total }}"
  - name: Answer with the number
    type: core.respond
    with:
      status: 201
      json:
        order: "{{ $json.id }}"
```

Build it on the screen, or save it as a file and [apply it](yaml.md). Once it is published, the other system calls it like this and receives `{"order": 1}`:

```bash
curl -s -X POST https://capivaraflow.example.com/webhook/new-order \
  -H "X-Webhook-Secret: $ORDER_SECRET" \
  -H "Content-Type: application/json" \
  -d '{"customer": "Bruno Reis", "total": 84.5}'
```

> [!WARNING]
> Without a value in **Secret header value**, anyone who knows the address can start the workflow.

`ORDER_SECRET` holds the same text as `secret`. Send the data as JSON. Without the step **Answer the request**, the caller gets code 202 and the `executionId` at once. With it, the caller waits up to 2 minutes for the answer, and gets 202 after that. While you test the draft, call `/webhook-test/new-order`.

## Follow a workflow as it runs

This address stays open and sends a line for each thing that happens in the runs of a workflow, starting from when you connect:

```bash
curl -sN $API/workspaces/$WS/workflows/$WORKFLOW/events -H "$AUTH"
```

```text
data: {"type":"execution.started","data":{"executionId":"01a2bc6f…","mode":"webhook"},"at":"2026-12-28T11:35:21Z"}
data: {"type":"execution.finished","data":{"executionId":"01a2bc6f…","status":"success","durationMs":6,"error":""},"at":"2026-12-28T11:35:21Z"}
```

The format is Server-Sent Events, which browsers and most languages can read. What happened before you connected is not sent again.

## When a request is refused

An error has a code for programs and a message for people:

```json
{"error": {"code": "invalid", "message": "table quotes has no column \"nam\" (columns: name, phone, request, people, answered)"}}
```

| HTTP code | What to look at |
|---|---|
| 400 | Something in the request is wrong. The message says what |
| 401 | The key is missing, mistyped or was deleted |
| 403 | Your role, or the kind of key, does not allow it |
| 404 | The address, or an `id` that is not there. A workspace that is not yours answers this too |
| 409 | It clashes with what exists, such as a secret or a volume with a name already in use |
| 503 | The server is restarting. Try again in 30 seconds |

## Limits

| What | Limit |
|---|---|
| Body of a request | 10 MB, also to start a workflow. To import a CSV file, 20 MB |
| Rows in one answer | 100 when you do not say, 1,000 at most |
| Runs in one answer | 50 when you do not say, 200 at most. For older ones, send `before` with the `createdAt` of the last |
| Results of a run | Kept for 30 days, unless the [server's settings](configure.md) say otherwise |

## Find the address of anything else

The server describes its own API. With [capi](cli.md), look for a word, or save everything in a file:

```bash
capi api rows
capi api "POST /workspaces/{ws}/tables/{table}/rows"
capi api -o markdown > api.md
```

Without `capi`, ask for `/api/v1/reference?format=markdown` with your key. A few actions, such as making keys and creating accounts, are only for a person signed in to the panel, and the reference marks them as `person`.
