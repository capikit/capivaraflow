# Make an image

Turn the code of your program into an image, the packed form that a container or a job runs. Your server builds it, so your computer needs only the code and the `capi` command.

## From the folder of your code

A Dockerfile is a text file that says how to pack a program: what to start from, what to install and what to run. This one, in the folder `shop`, packs a small program in Python:

```text
FROM python:3.13-slim
WORKDIR /app
COPY requirements.txt .
RUN pip install -r requirements.txt
COPY . .
CMD ["python", "shop.py"]
```

And this file, `shop.yaml`, runs the image that comes out of it:

```yaml
kind: container
name: shop
image: local/shop
port: 8080
```

1. Run `capi infra image build -t shop ./shop`. The folder goes to the server and you see each step. The last line says `built local/shop:latest`.
2. Run `capi apply -f shop.yaml`. The program starts.
3. When the code changes, build again and then run `capi container restart shop`, which puts the new image in use.

Images built on the server have names that begin with `local/`. The folder may have up to 1,024 MB. What `.dockerignore` lists stays out, and so does `.git`.

Use `-f` for a Dockerfile in another place, `--build-arg VERSION=1.5` for its arguments, and `--no-cache` to run every step again.

## From a definition kept on the server

A build is a definition that stays on the server, where the whole workspace can see it, change it and build it again. It suits a small tool that has no folder of code, such as this one, which makes a PDF:

```yaml
kind: build
name: report
recipe: |
  from: python:3.13-slim
  pip: [reportlab]
  files:
    /app/report.py: |
      from reportlab.pdfgen import canvas
      page = canvas.Canvas("/out/report.pdf")
      page.drawString(72, 750, "Harbor Coffee")
      page.save()
  cmd: [python, /app/report.py]
```

1. Save it as `report.yaml` and run `capi apply -f report.yaml`. The image starts to be built, as it will each time you change the definition.
2. Run `capi infra build logs report` to see how it goes. When it is done, the last line says `built local/report:latest`.

A [job](jobs.md) with `image: local/report` and a volume at `/out` can now make the report every night.

On the screen, open **Infrastructure** → **Builds** and choose **New build**. Write in **Recipe** or in **Dockerfile**, then choose **Review changes** and **Create**.

### What a recipe may have

A recipe says what the image needs, and capivaraflow works out how to install it. Only `from` is required. `capi explain build` lists every key.

| Key | What it does |
|---|---|
| `from` | The image to start from |
| `packages` | Installs packages of the system |
| `pip`, `npm` | Installs packages with these two tools |
| `copy` | Brings files of the build folder: `[{from: src, to: /app}]` |
| `files` | Writes files whose text is in the recipe |
| `run` | Runs commands, after all of the above |
| `workdir`, `env`, `user`, `expose` | The folder, variables, user and port of the program |
| `entrypoint`, `cmd` | What the image runs |

A recipe works with a folder too: `capi infra image build -t shop --recipe shop-recipe.yaml ./shop`.

## From a volume or a git repository

With `context`, a build reads its files from a [volume](volumes-and-secrets.md):

```yaml part
context: {volume: shop-code, path: shop, dockerfile: Dockerfile}
```

This uses the Dockerfile in the folder `shop` of that volume. It is not built when you save it, because the files may still be on their way. Start it with `capi infra build run shop`, or with the step **Build image** of a workflow.

In a script, add `--wait`. The command then ends when the build does, and what comes after `&&` runs only if the image was built:

```bash
capi infra build run shop --wait && capi container restart shop
```

It waits for up to 30 minutes, or for the time you give in `--timeout`.

A build does not read a git repository by itself. A workflow brings the code to the volume, builds the image and restarts the program at each push. [Deploy from git](deploy-from-git.md) shows how.

## Keep earlier versions

`local/shop` is always the newest build. A container keeps the image it began with until you restart or change it. Going back to an earlier version of the container brings back the image of that version too.

capivaraflow keeps the image of the last version that worked, and may remove older ones to make room. To be able to return to any build, give each good one a name of its own:

```bash
capi infra image tag local/shop:latest --as local/shop:1.5
capi container edit shop --image local/shop:1.5
```

To return to the one before, use the second command with `local/shop:1.4`.

## Images from a registry

A name that does not begin with `local/` comes from a registry, a service that keeps images. It is downloaded the first time it is needed.

For private images, open **Connections** and make one of the type `Container registry`, with the address (such as `ghcr.io`), the user and a token. Containers, jobs and builds of the workspace then use it by themselves.

When the registry has new content under the same name, download it again and restart the program:

```bash
capi infra image create ghcr.io/harbor-coffee/shop:latest
capi container restart shop
```

## See and remove images

```bash
capi infra image list
capi infra image delete local/shop:1.3
capi infra image prune --all
```

The last one removes every image that no container, job or build needs. Without `--all` it only makes room when the disk is too full, and otherwise says why it removed nothing. Only an administrator of the server may delete or prune. On the screen, these are in **Images**.

You rarely need it. When you delete a build, its image goes too, unless a container, a job or another build uses it. When the disk is 85% full, capivaraflow removes unused images by itself, starting with the ones unused for longest, until it is below 80%. An earlier version that you named counts as unused too, so keep its code as well.

## When a build fails

The output stops at the step that failed, with what it wrote. For a build kept on the server, the list shows **The build failed** and `capi infra build logs` has the output. One that cannot be read, such as a recipe with a key that does not exist, is refused when you save it.

| What you see | What to do |
|---|---|
| `waiting for another build to finish` | Wait. Definitions are built one at a time, for up to 2 hours each |
| `if the image is private, add a Container registry connection` | The image it starts from could not be downloaded. Check its name, or make that connection |
| `ONBUILD is not supported` | Write its commands as `RUN` in your Dockerfile |
| A file from a web address is refused | `ADD` and `COPY` take files of the folder. Download it in a `RUN` |
| `HEALTHCHECK` or `VOLUME` has no effect | Use `health` and `volumes` in the [container](containers.md) |
| A container says that the image `was never built on this server` | Build it again. It was removed, or its name is misspelt |
