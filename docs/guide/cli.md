# The capi command

With `capi` you do from a terminal, or from a script, what you do on the screen. After this page you can install it on your computer, sign in, find the command for each task and use it in an automated job.

## Install it on your computer

`capi` is one program for Linux, on 64-bit PC and ARM computers. Your server already has it. To control the server from your own computer, install it there too:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capivaraflow/main/deploy/install.sh | sh
```

It is installed for you only, without `sudo`, and the installer checks the signature of what it downloads. Later, `capi local update` brings your copy to the latest version.

## Sign in

1. Run `capi login https://capivaraflow.example.com --name harbor` with the address of your server. The name is what you will call it in other commands.
2. Your browser opens a page of the server. Check that it shows the same code as the terminal.
3. If you have several workspaces, choose the one to start in. Then press **Authorize**.
4. The terminal says who you are signed in as. From now on, every command acts on that server.

On a computer without a browser, open the address it prints on any other device. You have 10 minutes to answer.

The terminal gets a key of its own, listed in **Settings** → **My account** → **API keys**. Delete the key there to end the access of that terminal. `capi logout` only makes your computer forget it.

On the server itself you do not sign in: `sudo capi` followed by a command already acts on it.

## Choose the server and the workspace

One sign-in covers all your workspaces on that server. `capi status` lists every server and workspace you can act on, with `*` on the current one:

```text
   SERVER  ADDRESS                           ACCOUNT          VERSION  UPDATE
*  harbor  https://capivaraflow.example.com  ana@example.com  v0.1.80
   test    https://test.example.com          ana@example.com  v0.1.80

   WORKSPACE  SERVER  ROLE
   Main       harbor  owner
*  Marketing  harbor  editor
   Main       test    owner
```

| To | Type |
|---|---|
| Switch workspace | `capi use Main` |
| Switch server | `capi use test` |
| Switch both | `capi use test/Main` |
| Run one command somewhere else, without switching | add `--workspace Main` or `--context test` |

An empty list says in which workspace it looked, and which others have something.

## How a command is built

Say the thing, then what to do with it, then its name: `capi container restart shop`. Wherever they make sense, the verbs are the same:

| Verb | What it does |
|---|---|
| `list` | Shows all of them |
| `show` | Shows one, with its state |
| `create` | Makes a new one |
| `edit` | Changes the fields you give and keeps the others |
| `delete` | Removes one, after asking |

Each thing also has actions of its own, such as `run`, `publish` and `restart`. Put `--help` after any command to see its options, with examples. Apps are made on the screen or [from a file](yaml.md#an-app).

## Workflows and runs

| To | Type |
|---|---|
| Run a workflow and see each step | `capi workflow run "Quote requests"` |
| Give it data to start with | `capi workflow run "Quote requests" --data '{"name": "Ana Lima"}'` |
| Run it only up to one step | `capi workflow run "Quote requests" --up-to "Save the request"` |
| Run it from one step on, with the data of the last run | `capi workflow run "Quote requests" --from "Save the request"` |
| See what it would do, changing nothing | `capi workflow run "Quote requests" --check` |
| Publish it and switch it on | `capi workflow publish "Quote requests"` |
| Switch it off, or on again | `capi workflow deactivate "Quote requests"`, or `activate` |
| Bring version 3 back to the draft | `capi workflow restore "Quote requests" 3` |
| List the runs that failed | `capi workflow execution list --failed` |
| See what each step of a run did | `capi workflow execution logs RUN` |

`capi workflow run` uses the draft, not the published version. `RUN` is the long code that the list of runs shows.

## Tables and apps

| To | Type |
|---|---|
| Read the newest rows | `capi table row list quotes --sort -id --limit 20` |
| Add a row | `capi table row create quotes --set name="Ana Lima" --set people=12` |
| Import a spreadsheet saved as CSV | `capi table import quotes quotes.csv --create` |
| Save a table as CSV | `capi table export quotes -o quotes.csv` |
| Choose who opens an app | `capi app access quotes internal` |
| See how an app was before, and go back | `capi app versions quotes`, then `capi app restore quotes 3` |
| Make a personal link to an app | `capi app link create quotes --for "Bruno Reis"` |

## Programs, addresses and jobs

| To | Type |
|---|---|
| See what is not working | `capi infra status` |
| Start a program | `capi container run shop --image registry.example.com/shop:1.4 --port 8080` |
| Follow what a program prints | `capi container logs shop -f` |
| Find out why it does not answer | `capi container why shop` |
| Change its image | `capi container edit shop --image registry.example.com/shop:1.5` |
| Go back to the version before | `capi container rollback shop` |
| Open a terminal inside it | `capi container shell shop` |
| Reach its port from your computer | `capi container port-forward shop 8080` |
| Give it an address | `capi domain create shop.example.com --to shop` |
| Start a job now | `capi job run report` |

## People and the server

| To | Type |
|---|---|
| Add to the workspace somebody who already has an account | `capi workspace member add bruno@example.com --role editor` |
| See who did what | `capi workspace audit` |
| Make a backup now | `capi admin backup create` |
| Update the server | `capi admin update` |
| Update the computer where you type it | `capi local update` |

The commands under `capi admin` are for administrators of the server. Those under `capi local` act on the computer where you type them, and [Install it](install.md) uses them. Making a key, creating an account and installing an integration need a person signed in on the screen, so that a stolen key cannot do them.

## Before something changes

A command that changes something first says where it is about to act:

```text
→ harbor (https://capivaraflow.example.com), workspace Marketing
```

`delete` also asks if you are sure. With `--yes` it does not ask, which is what a script needs. For programs, addresses and jobs, `--dry-run` shows what would change and changes nothing.

## Use it in a script

With `-o json` or `-o yaml`, a command that shows something prints only the data:

```bash
capi workflow execution list --failed -o json | jq -r '.[].workflowName'
```

When a command fails it ends with an error code, so the script can stop there. `capi workflow run` also ends that way when the run fails.

Nobody can sign in from an automated job. Make a key in **Settings** → **My account** → **API keys** with the access **Terminal and REST API**, keep it among the secrets of the service that runs the job, and set these variables:

| Variable | Value |
|---|---|
| `CAPIVARAFLOW_SERVER` | The address, such as `https://capivaraflow.example.com` |
| `CAPIVARAFLOW_TOKEN` | The key |
| `CAPIVARAFLOW_WORKSPACE` | The workspace, by name or id. Needed when the key reaches more than one |

The job then runs commands without `capi login`. This one checks the files of a folder, and applies them only when none has a mistake:

```bash
capi diff --strict -f workflows/*.yaml && capi apply --publish -f workflows/*.yaml
```

[Files instead of clicks](yaml.md) explains these files.

## Let the Tab key complete what you type

There are two lines, one for bash and one for zsh. Run the one for the shell you use, only once, and open a new terminal:

```bash
echo 'source <(capi completion bash)' >> ~/.bashrc
echo 'source <(capi completion zsh)' >> ~/.zshrc
```

The Tab key then completes commands, options and the names of your servers and workspaces. `capi completion --help` shows the other shells.

## When a command is refused

| Message | What to do |
|---|---|
| `not logged in` | Run `capi login` with the address of your server |
| `the server refused the token` | The key was deleted. Sign in again |
| `not allowed` | Your role in the workspace, or the key, does not allow it |
| `no workspace chosen` | Choose one with `capi use`, or set `CAPIVARAFLOW_WORKSPACE` in a script |
| `no workflow named` | Look at the current workspace with `capi status`, then at the name |
| `cannot reach` | Check the address and whether the server is on |
| `Warning: your capi is` … | Your copy is older than the server. Run `capi local update` |
