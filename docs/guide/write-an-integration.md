# Write an integration

An integration turns the API of a service, the address it offers to programs, into steps that anybody on your server can use. After this page you can write one, check it, try it on a server and share it.

## When it is worth writing one

For one call in one workflow, the step **HTTP call** is enough. Write an integration when several people or workflows use the same service, when they should fill in a form instead of a web address, or when the service starts workflows with calls that it signs.

On the screen and in the commands, an integration is called a module. It is a folder with a text file, `module.yaml`, and sometimes small files in JavaScript. A step that makes one request needs no JavaScript file.

## Start from one that works

```bash
capi module new loyalty --name "Loyalty cards"
capi module check ./loyalty
```

The first command makes the folder `loyalty`, with a step that already works and reads a repository from GitHub. Change it into what you need. The second one checks it, without a server.

## A complete module

This one reads the loyalty cards of a made-up service and gives points to a customer:

```yaml module
module: loyalty
version: 1.0.0
name: Loyalty cards
description: Reads the cards of your customers and gives them points.
icon: shopping-cart
license: MIT
hosts: [api.example.com]

credentials:
  - name: account
    displayName: Loyalty account
    fields:
      - {name: token, label: Token, type: string, secret: true, required: true}
      - {name: signingKey, label: Signing key, type: string, secret: true}

nodes:
  - type: findCard
    displayName: Find a customer's card
    description: Gives the name and the points of the customer with this e-mail.
    category: data
    risk: read
    credential: account
    params:
      - {name: email, label: E-mail, type: string, required: true, placeholder: ana@example.com}
    request:
      method: GET
      url: https://api.example.com/v1/cards
      headers: {Authorization: "Bearer {{ credential.token }}"}
      query: {email: "{{ params.email }}"}
      output: "{{ response.body.cards.map(c => ({ card: c.id, name: c.holder, points: c.points })) }}"

  - type: givePoints
    displayName: Give points
    description: Adds points to a card.
    risk: write
    credential: account
    params:
      - {name: card, label: Card, type: string, required: true}
      - {name: points, label: Points, type: number, required: true, default: 10}
      - {name: reason, label: Reason, type: string}
    request:
      method: POST
      url: https://api.example.com/v1/cards/{{ params.card }}/points
      headers: {Authorization: "Bearer {{ credential.token }}"}
      body: {points: "{{ params.points }}", reason: "{{ params.reason }}"}
```

| Part | What it is for |
|---|---|
| `module` | The name for programs, the same as the folder. Lowercase letters, digits and dashes |
| `hosts` | The only addresses its steps can reach |
| `credentials` | What a connection asks for. With `secret: true` the value is kept encrypted and never shown |
| `nodes` | The steps. In a workflow's file, the first one here is `loyalty.findCard` |
| `risk` | `read`, `write` or `destructive`. It tells the assistant when to ask before trying the step |
| `params` | The settings a person fills in |
| `request` | What is sent to the service, and in `output` what the step gives to the next one |

Text between `{{ }}` can use `params` (the settings), `credential` (the connection), `$json` (what came from the step before) and, in `output`, `response` with its `status`, `headers` and `body`. A list in `output` becomes one item for each element. An empty setting is left out of the request, and an answer of 400 or more makes the step fail.

A setting can be `string`, `number`, `boolean`, `options` for a choice, `json`, `code`, `keyvalue` for pairs, `collection` for a list, `table` or `workflow`.

## A step that needs several requests

Put `script` in the place of `request`, with the name of a JavaScript file in the same folder:

```yaml part
- type: monthSummary
  displayName: Sum up a month
  description: Counts the cards that got points in a month, and the points given.
  risk: read
  credential: account
  params:
    - {name: month, label: Month, type: string, required: true, placeholder: 2026-12}
  script: summary.js
```

```js
function execute(input) {
  var points = 0, cards = {}, page = 1, answer;
  do {
    answer = http.request({
      method: 'GET',
      url: 'https://api.example.com/v1/points',
      headers: { Authorization: 'Bearer ' + input.credential.token },
      query: { month: input.params.month, page: page }
    });
    if (answer.status >= 400) throw new Error('The service gave the error ' + answer.status);
    answer.body.items.forEach(function (i) { points += i.points; cards[i.card] = true; });
    page++;
  } while (answer.body.more);
  return { month: input.params.month, cards: Object.keys(cards).length, points: points };
}
```

`execute` runs once for each item that arrives, which is in `input.json`. It returns one object, or a list for several items. `sleep(seconds)` waits, and `console.log` writes in the record of the run.

## Start a workflow when something happens

A trigger is an address the service calls. It goes in the same `module.yaml`, with a script that turns each call into a list of events:

```yaml part
triggers:
  - type: cardCreated
    displayName: Card created
    description: Starts the workflow when a customer gets a card.
    credential: account
    signature:
      scheme: hmac-sha256
      header: X-Example-Signature
      keyFrom: signingKey
    events: events.js
    idField: card
    output:
      - {name: card, sample: card_123}
      - {name: name, sample: Ana Lima}
      - {name: email, sample: ana@example.com}
```

```js
function execute(input) {
  if (input.body.type !== 'card.created') return [];
  var c = input.body.data;
  return [{ card: c.id, name: c.holder, email: c.email }];
}
```

`input.body` is what the service sent, and each event starts the workflow once. `signature` says how the service proves that a call is its own, and a call without that proof is refused. For a service that only sends a fixed text, `scheme` is `token`. `idField` keeps the same event from starting the workflow twice.

`output` lists what the next steps receive, and a test run uses its samples.

The step shows the address to register at the service, which works once the workflow is published. When a service cannot call you, start the workflow at set times instead, with a step that reads what is new.

## The logo and the languages

`icon` is one of the interface's own icons, such as `shopping-cart`, `users` or `puzzle`. For the logo of the service, put a plain drawing of up to 64 KB in the folder and write its name, such as `icon.svg`. `iconDark` is an optional version for the dark mode.

Write the texts in English. The translations go in `locales/pt-BR.json` and `locales/es.json`, and a text without one shows in English:

```json
{
  "Give points": "Dar pontos",
  "Reason": "Motivo"
}
```

## Check it

`capi module check ./loyalty` finds mistakes without sending anything, and names the line and the step:

```text output
Error: module.yaml: line 33, step "givePoints": unknown field "displayNmae"; did you mean "displayName"?
```

When all is well it lists what the module reaches, its steps and the texts not translated yet. With a mistake it ends with an error code, so an automated job can use it.

## Try it on a server

On the server, copy the folder into the one where the modules are:

```bash
sudo cp -r ./loyalty /opt/capivaraflow/data/modules/
```

1. Wait a few seconds and open a workflow. The new steps are in the list, marked **Community**.
2. Add one of them and create its connection.
3. Choose **Test run** and look at what the step gave.

Each time you save a file there, the module is loaded again. If the new version has a mistake, the one before goes on working, and `capi admin module` says what is wrong.

## Share it

Put the folder in a GitHub or GitLab repository, or make a .zip file of it. People then install it by its address: `your-name/loyalty`, `your-name/repository/loyalty@v1.0.0` for a folder at one version, or the `https://` address of the .zip. For GitLab, begin with `gitlab.com/`.

It is a community module: an administrator has to allow these first, and sees what it reaches before installing. See [Use one made by other people](integrations.md#use-one-made-by-other-people). Nobody gets a new version without installing it again, so raise `version` and tell them what changed.

## What a module cannot do

| About | Limit |
|---|---|
| Addresses | Only those in `hosts`, over HTTPS |
| Each request | 60 seconds, and 8 MB of answer |
| A script | 5 minutes. A step that waits for long work can ask for more with `maxMinutes` |
| A call to a trigger | 1 MB, with at most 500 events |
| The server | It cannot read files, start programs or see other workflows |
| Files in the folder | Text and `.svg` only, 2 MB each |
