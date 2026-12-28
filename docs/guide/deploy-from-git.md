# Deploy from git

Keep the code of a program on GitHub, GitLab, Gitea or Forgejo, and let each push put the new version to work on your server. You set it up once. After that, sending code is all there is to do.

## How it works

A push is what sends your changes to the place where the code is kept, the git host. The host then calls your server, and a workflow of five steps does the rest:

| Step | What it does |
|---|---|
| **When the code changes** | Receives the call and makes sure it came from your git host |
| **Get the code** | Downloads the files of that push to a volume |
| **Apply files** | Puts in force what the files of the repository say about containers, domains and the rest |
| **Build image** | Makes the image of the new version |
| **Infrastructure action** | Changes the container to the new version, one copy at a time |

If a step fails, the ones after it do not run, and the version that was working goes on working.

## Before you begin

- The repository has a Dockerfile, the text file that says how to pack the program. [Make an image](images.md) shows one.
- Your server has an address that the internet reaches, such as `https://example.com`. See [Install it](install.md#give-it-an-address-with-https).
- The `capi` command is on your computer and signed in. See [The capi command](cli.md).

## 1. Say what runs

Put this file in the repository, as `deploy/shop.yaml`. It says that the image comes from the code in a volume, and that a container runs it:

```yaml
kind: volume
name: shop-code
---
kind: build
name: shop
context: {volume: shop-code, path: src, dockerfile: Dockerfile}
---
kind: container
name: shop
image: local/shop
port: 8080
```

From now on this file is where you change the program's settings. To give it more memory or another address, edit the file and push.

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
  - name: Apply files
    type: infra.apply
    with: {volume: shop-code, folder: src/deploy}
  - name: Build image
    type: image.build
    with: {image: shop}
  - name: Put it to work
    type: infra.action
    with: {kind: container, name: shop, action: restart}
```

The workflow is created as a draft. Open it on the screen and finish it there:

1. Open the first step and write a long password in **Secret**. Copy it: the git host needs the same one.
2. If the repository is private, open **Get the code** and choose the + beside **Connection**. The type is `Bearer token`, and the token is an access token of your git host that may read this repository.
3. Choose **Publish**.

## 3. Tell the git host

The address to call is the one of your server with `/webhook/` and the path of the first step, here `https://example.com/webhook/shop-code`. In the page of the repository:

| Git host | Where | What to fill in |
|---|---|---|
| GitHub | `Settings`, `Webhooks`, `Add webhook` | The address in `Payload URL`, `application/json` in `Content type`, and the password in `Secret` |
| GitLab | `Settings`, `Webhooks`, `Add new webhook` | The address in `URL`, the password in `Secret token`, and `Push events` |
| Gitea, Forgejo | `Settings`, `Webhooks`, `Add webhook` | The address in `Target URL`, `application/json`, and the password in `Secret` |

In **Git host**, in the first step, choose the same one.

## 4. Send something

Change a line of the program and push it to the branch `main`. In **History**, a run of the workflow appears in a few seconds. When it ends well, the new version is on the air.

The first time takes longer, because the image is built from nothing. The next ones reuse what did not change.

## When something goes wrong

| What you see | What to do |
|---|---|
| The git host shows an answer 404 | The workflow is not published, or the path in the address is another one |
| The git host shows an answer 401 | The password there is not the one in **Secret** |
| Nothing happens, and the answer says `ignored` | The push was to a branch that is not in **Only these branches** |
| `a private repository answers this way without a token` | Choose a connection in **Get the code** |
| **Build image** fails | Its output has the last lines of the build. See [Make an image](images.md#when-a-build-fails) |
| The last step fails | The new version did not start, and the step says why. The one before goes on working |

To go back to an earlier version, undo the change in the code and push again. The workflow treats it as any other push.
