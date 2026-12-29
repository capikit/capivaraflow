# Connect an AI agent

An AI agent that runs outside capivaraflow, such as a coding assistant on your computer, can read, build and run things here for you. After this page you can connect one, decide how much it may do and take its access away.

The connection uses MCP, an open way for agents to use the tools of other programs. Your agent has to accept MCP servers over HTTP, which most do. capivaraflow also has an assistant of its own that needs none of this: see [Ask the assistant](assistant.md).

## Connect it by signing in

The address for agents is the one of your server followed by `/mcp`, such as `https://capivaraflow.example.com/mcp`.

1. In your agent, add an MCP server of the HTTP kind with that address. Give it no key.
2. The agent opens your browser on the page **Connect an AI agent**. Sign in if the page asks you to.
3. Look at the name of the agent and at where the answer goes. Go on only if it was you who connected this agent, a moment ago.
4. In **Workspace**, choose the one it may use. Turn on **Read-only** if it only has to look.
5. Allow it with the button at the bottom. The page says **Agent connected** and the agent can start.

You have 10 minutes to answer the page. An agent connected this way reaches only the workspace you chose. It renews its own access while you use it, and loses it after 30 days without being used.

## Connect it with a key

An agent on a machine without a browser needs a key. Make one in **Settings** → **My account** → **API keys**, and choose **AI agents (MCP)**. Many agents keep their servers in a file like this one:

```json
{
  "mcpServers": {
    "capivaraflow": {
      "type": "http",
      "url": "https://capivaraflow.example.com/mcp",
      "headers": {
        "Authorization": "Bearer YOUR_KEY"
      }
    }
  }
}
```

The names of the fields change from agent to agent, so look at the help of yours. What matters is the address, and the key in the `Authorization` header after the word `Bearer`.

A key made by hand reaches all your workspaces. The agent uses your first one unless you name another in your request.

> [!WARNING]
> Whoever has the key can do what you can. Keep the file with the key out of git and out of messages.

## What the agent can do

Ask in your own words, such as "look at the runs that failed today and correct the workflow". The agent chooses among these tools:

| Subject | To look | To change |
|---|---|---|
| Workflows | `list_workflows`, `get_workflow`, `plan_workflow` | `apply_workflow`, `activate_workflow`, `delete_workflow` |
| Runs | `list_executions`, `get_execution` | `run_workflow`, `stop_execution` |
| Tables | `list_tables`, `query_table` | `create_table`, `add_rows` |
| Apps | `list_apps`, `get_app`, `list_media` | `save_app`, `delete_app` |
| Programs and addresses | `infra_overview`, `infra_kinds`, `list_infra`, `get_infra`, `diff_infra`, `infra_events` | `create_infra`, `edit_infra`, `apply_infra`, `infra_action`, `delete_infra` |
| What is running now | `list_containers`, `container_logs` | `container_action` |
| Agent rooms | `list_rooms`, `read_room` | `post_room_message` |
| The workspace | `list_projects`, `list_connections`, `get_quota` | `create_project` |
| How things are written | `explain`, `api_reference` | |

With read-only access, the agent does not even see the tools of the last column.

An agent writes a workflow as a file, the same as in [Files instead of clicks](yaml.md). The change goes to the draft, and is published only when the agent asks for it. `run_workflow` runs the draft for real, so its messages are sent. The agent waits up to 60 seconds for the result, and comes back later for a longer run.

## What it cannot do

- It has your role in the workspace, and nothing more. See [Invite people](invite-people.md#what-each-role-may-do).
- It is not given the passwords you saved. It sees the name and the type of a connection, and the names of what a secret holds. What your workflows and programs print, it can read.
- It cannot make keys or accounts, change your password, install integrations or update the server.

capivaraflow does not ask you before each action of an outside agent. It tells the agent which tools only look and which ones delete, and many agents use that to ask you first. See how yours is set before you let it change things.

## When a workflow waits for a person

A run that stops at **Ask for approval** goes on waiting for a person. No tool answers it. The agent learns that the run is waiting and the address of the page with the question, so it can pass it on to you.

That page answers for whoever opens it, as explained in [Forms and approvals](people.md#ask-for-a-yes-in-the-middle-of-the-work). An agent that can also open web pages could answer in your place, so do not count on this step to hold back the agent itself.

## Before you trust it with real work

- **Read-only** is a good start. Connect the agent again without it when you know what it does.
- Make a workspace for trying things, with made-up data, and connect the agent there first.
- Connect each agent on its own, so that you can end the access of one and keep the others.
- What the agent reads goes to whoever runs its model, often another company. Do not connect it to a workspace with data that may not leave your server.
- Text written by strangers, such as the answers of a form, can carry orders meant to mislead an agent. Ask to see what it is going to change.

## See what it did

In **History** → **Activity**, what an agent changed appears with your name and **via an AI agent (MCP)**. The runs it started are in **Runs**, with all the others. [Who sees this list](workspaces.md#see-who-did-what) depends on the role.

## Take its access away

1. In the menu under your initials, at the top on the right, open **Settings** → **My account** and find **API keys**.
2. Look for the agent. One that signed in through the browser has the mark **Agent sign-in**.
3. Press the button with a bin. The key goes at once, without a question, and the next thing the agent asks for is refused.

An administrator can turn off this way in for the whole server with the setting `mcp.enabled`. See [Settings of the server](configure.md).

## When it does not connect

| What the agent says | What to do |
|---|---|
| `this API key has no MCP access` | Make another key, and choose **AI agents (MCP)** |
| `unknown or expired API key` | The key was deleted, or the agent was not used for 30 days. Connect it again |
| `the MCP endpoint is turned off` | An administrator turned it off with `mcp.enabled` |
| `origin not allowed` | The agent runs inside a web page. Add the address of that page to `mcp.allowed_origins` |
| Something about an address that does not match | The server is behind a proxy and does not know its own address. Set `public_host` |
