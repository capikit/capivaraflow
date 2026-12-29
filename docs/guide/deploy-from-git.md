# Deploy from git

Keep the code of a program on GitHub, GitLab, Gitea or Forgejo, and let each push put the new version to work on your server. You set it up once. After that, sending code is all there is to do.

## How it works

A push is what sends your changes to the place where the code is kept, the git host. The host then calls your server, and a workflow does the rest:

| Step | What it does |
|---|---|
| **When the code changes** | Receives the call and makes sure it came from your git host |
| **Get the code** | Downloads the files of that push to a volume |
| **Apply files** | Reads, in the repository, how the image is made |
| **Build image** | Makes the image of the new version |
| **Apply files**, again | Puts in force what the repository says of the container, its domain and the rest |
| **Infrastructure action** | Changes the container to the new version, one copy at a time |

If a step fails, the ones after it do not run, and the version that was working goes on working.

## Before you begin

- The repository has a Dockerfile, the text file that says how to pack the program. [Make an image](images.md) shows one.
- Your server has an address that the internet reaches, such as `https://example.com`. See [Install it](install.md#give-it-an-address-with-https).
- The `capi` command is on your computer and signed in. See [The capi command](cli.md).

## 1. Say what runs

Put two files in the repository, in a folder called `deploy`. The first is `deploy/build.yaml`, and says that the image is made from the code in a volume:

```yaml
kind: build
name: shop
context: {volume: shop-code, path: src, dockerfile: Dockerfile}
```

The second is `deploy/shop.yaml`. It says that a container runs that image, and that a domain leads to it:

```yaml
kind: container
name: shop
image: local/shop
port: 8080
---
kind: domain
name: shop.example.com
to: shop
```

From now on these files are where you change the program's settings. To give it more memory or another address, edit the file and push. The same folder can hold the files of jobs, tables, workflows and apps.

## 2. Make the workflow

Save this as `delivery.yaml` on your computer, with the address of your repository in mind, and run `capi apply -f delivery.yaml`:

```yaml
workflow: Update the shop
steps:
  - name: When the code changes
    type: trigger.git
    with: {provider: github, path: shop-code, branches: main}
  - name: Get the code
    type: git.fetch
    with: {volume: shop-code}
  - name: How the image is made
    type: infra.apply
    with: {volume: shop-code, folder: src/deploy/build.yaml}
  - name: Build image
    type: image.build
    with: {image: shop}
  - name: What the repository says
    type: infra.apply
    with: {volume: shop-code, folder: src/deploy}
  - name: Put it to work
    type: infra.action
    with: {kind: container, name: shop, action: restart}
```

Keep this file out of the folder `deploy`: a workflow does not change itself.

The workflow is created as a draft. Open it on the screen and finish it there:

1. Open the first step. Choose your **Git host**, and write a long password in **Secret**. Copy the password: the git host needs the same one, and calls without it are refused.
2. If the repository is private, open **Get the code** and choose the + beside **Connection**. The type is `Bearer token`, and the token is an access token of your git host that may read this repository.
3. If you run the git host yourself, choose it in **Git host** of **Get the code** too.
4. Choose **Publish**.

> [!NOTE]
> The files are applied in the name of whoever published the workflow, with what that person may do. If they leave the workspace, somebody else publishes it again.

## 3. Tell the git host

Open the first step again and copy **Address for the webhook at the git host**. It is the address of your server with `/webhook/` and the path of the step, here `https://example.com/webhook/shop-code`. Then, in the page of the repository:

| Git host | Where | What to fill in |
|---|---|---|
| GitHub | `Settings`, `Webhooks`, `Add webhook` | The address in `Payload URL`, `application/json` in `Content type`, and the password in `Secret` |
| GitLab | `Settings`, `Webhooks`, `Add new webhook` | The address in `URL`, the password in `Secret token`, and `Push events` |
| Gitea, Forgejo | `Settings`, `Webhooks`, `Add webhook` | The address in `Target URL`, `application/json`, and the password in `Secret` |

## 4. Send something

Change a line of the program and push it to the branch `main`. In **History**, a run of the workflow appears in a few seconds. When it ends well, the new version is on the air.

The first time takes longer, because the image is built from nothing. The next ones reuse what did not change.

Open the run to see what each **Apply files** did. It lists every thing the files describe, and whether it was created, changed or left as it was.

## What a push can change

Whoever can push to the repository decides what runs in your workspace. Two limits protect you:

- A file gives a program only the passwords you name. Write them in the step, in **Secrets the files may use**, and an owner or an admin publishes the workflow. The passwords themselves never go in the repository: see [Files and secrets](volumes-and-secrets.md).
- Taking a file out of the repository deletes nothing. To delete a container or a domain, do it on the screen or with `capi`.

Each **Apply files** checks all its files before it changes anything. If one has a mistake, the step touches nothing, and says which file and why. The version that was working goes on working.

To find such a mistake before the image is made, put one more **Apply files** right after **Get the code**. Give it the folder `src/deploy` and switch on **Only say what would change**.

## When something goes wrong

| What you see | What to do |
|---|---|
| The git host shows an answer 404 | The workflow is not published, or the path in the address is another one |
| The git host shows an answer 401 | The password there is not the one in **Secret** |
| Nothing happens, and the answer says `ignored` | The push was to a branch that is not in **Only these branches** |
| `a private repository answers this way without a token` | Choose a connection in **Get the code** |
| **Apply files** fails and names a file | Correct what it says in that file, and push again |
| `the step does not let its files use the secret` | Write the name of that secret in **Secrets the files may use** and publish again |
| **Build image** fails | Its output has the last lines of the build. See [Make an image](images.md#when-a-build-fails) |
| `execution timed out` | One run may take 30 minutes, and building took longer. Give runs more time with `exec.timeout`, in the [settings of the server](configure.md) |
| The last step fails | The new version did not start, and the step says why. The one before goes on working |

To go back at once, open **Versions** on the container's page and choose **Go back to this one**. It brings back the image of that version. Then undo the change in the code and push again, or the next push brings it back.
