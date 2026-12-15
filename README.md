<p align="center">
  <img src="internal/ui/web/static/icon-192.png" width="96" alt="llmflow">
</p>

<h1 align="center">llmflow</h1>

<p align="center">Automations, small apps and infrastructure in one self-hosted binary, built with an AI assistant on a visual canvas.</p>

<p align="center">[English](README.md) | [Português (Brasil)](README.pt-BR.md) | [Español](README.es.md)</p>

![A workflow on the canvas: each card says what the step does.](docs/images/editor.png)

> llmflow is in beta (v0.x): it works, it is tested, and things may still change before v1.

## Why it exists

A small team usually ends up with three tools for three kinds of work. One moves data
between services when something happens. Another shows that data to people: a dashboard,
a form, a list. A third keeps the servers and containers behind all of it running. Each
has its own login, its own way of storing secrets and its own bill, and the person who
set them up is the only one who knows how the pieces connect.

llmflow started as an attempt to put those three in one place that a single person can
run on a cheap server. It is one file: you copy it to a machine, start it, and get the
editor, the scheduler, the database for your own data and a container engine, with no
Docker and nothing else to install.

The second idea came from watching AI assistants write automations. Asked to "show the
sales on a page", a model will happily generate a page of HTML inside a code step, and
nobody can maintain that. So the assistant in llmflow does not write programs. It
assembles workflows and screens from blocks that are already tested, on a canvas where
you see every step, and it runs what it built before telling you it is done. You can
always open a step and change it yourself.

## What you can do with it

- **Automations:** workflows that start on a schedule, a webhook, a form, a git push or a feed, with conditions, loops, approvals, AI steps and integrations (HTTP, e-mail, Slack, Telegram, SSH and more as installable modules).
- **Data:** tables for your own data, kept in a file apart from llmflow's database. Workflows write them, apps show them, CSV goes in and out.
- **Apps:** pages built from blocks (numbers, charts, tables, forms, buttons) bound to your tables and workflows, for your team or for anyone.
- **Infrastructure:** applications kept running with health checks and rolling updates, routes with automatic HTTPS, scheduled jobs and volumes, on a built-in container engine.

![An app made of blocks, reading a table. No HTML was written.](docs/images/app.png)

*An app made of blocks, reading a table. No HTML was written.*

![The table behind it, filled by a workflow.](docs/images/data.png)

*The table behind it, filled by a workflow.*

## Install

You need a Linux server (amd64 or arm64). On a server with systemd:

```bash
# on a server: the binary plus a systemd service
curl -fsSL https://raw.githubusercontent.com/iagobragadasilva/llmflow/main/deploy/install.sh | sudo sh -s -- --server

# on your own machine: only the binary, to manage servers with llmflow ctl
curl -fsSL https://raw.githubusercontent.com/iagobragadasilva/llmflow/main/deploy/install.sh | sh
```

Everything lives in `/opt/llmflow`: the binary, `config.yaml`, the secrets file and the
data. The service runs as its own unprivileged user, and the master key that encrypts
your saved credentials is created once and kept encrypted by systemd. Open
`http://127.0.0.1:7731` (through an SSH tunnel, or after giving the server a domain in
Settings) to create the first administrator.

### Managing the service

```bash
sudo llmflow service install            # what --server does; run it again to upgrade
sudo llmflow service start|stop|restart
llmflow service status                  # the service, and whether the API answers
llmflow service logs -f
sudo llmflow service uninstall          # --purge also deletes data, settings and the key
```

New versions show up in Settings for the administrator, who approves the update. A backup is taken first, and if the new version does not start the previous one comes back.

### From source

Go and [bun](https://bun.sh) are needed.

```bash
make build                                  # web interface, then dist/llmflow
export LLMFLOW_MASTER_KEY=$(./dist/llmflow keygen)   # throwaway key: fine for a first look only
./dist/llmflow serve                        # http://127.0.0.1:7731
```

## An example

Ask the assistant for it in plain words, draw it on the canvas, or keep it as a file in git:

```yaml
workflow: New order from the website
description: Saves each order and warns the team about large ones

steps:
  - name: Order received
    type: trigger.webhook
    with: { path: orders, method: POST }

  - name: Save in Orders
    type: table.insert
    with: { table: orders }

  - name: Large order?
    type: core.if
    with: { condition: "{{ $json.total > 80 }}" }
    next:
      true: Tell the team
      false: end

  - name: Tell the team
    type: slack.webhook
    connection: Team Slack
    with: { text: "Large order: {{ $json.customer }} spent ${{ $json.total }}" }
```

## From the terminal

Everything the interface does goes through the REST API, so it is also a command:

```bash
llmflow ctl login https://llmflow.example.com   # opens the browser; not needed on the server itself
llmflow ctl list workflows
llmflow ctl apply -f order.yaml --publish
llmflow ctl run "New order from the website"
llmflow ctl logs <execution>
llmflow ctl export "New order from the website" > order.yaml
llmflow ctl explain workflow                    # the file format; "explain types" lists every step
```

## From AI agents

Agents such as Claude Code, Codex and OpenCode can drive llmflow through its MCP endpoint, `https://<server>/mcp`, with an API key that may be read-only. See [docs/mcp.md](docs/mcp.md).

## How it is built

- **Backend:** Go, one static binary: REST API, interface, scheduler and workers.
- **Interface:** SvelteKit, Tailwind CSS and shadcn-svelte, embedded in the binary. English, Portuguese and Spanish.
- **Database:** SQLite by default; Postgres or MySQL/MariaDB if you prefer.
- **AI:** Claude, OpenAI-compatible endpoints, Ollama and others. You bring the provider; without one, everything except the assistant still works.
- **Secrets:** encrypted in the database with a master key that llmflow never writes to disk.

## Documentation

Start at [docs/README.md](docs/README.md). The rules for contributors and AI coding agents are in [AGENTS.md](AGENTS.md), and what comes next is in [docs/roadmap.md](docs/roadmap.md).

## License

[Apache License 2.0](LICENSE).
