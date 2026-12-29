# AI models

A model is the program that reads and writes text for the assistant and for the AI steps of a workflow. This page shows how to connect one, paid, free or on your own machine, and how to choose which one does what.

## What needs a model

The [assistant](assistant.md), the steps whose name begins with "AI:" and the [agent rooms](rooms.md) need one. Everything else works without: workflows, forms, tables, apps, programs and domains.

## Connect a provider

A provider is the service that runs the model. Most of them ask only for a key, which is a long password made for programs.

1. Make a key on the site of the provider. The table below says where.
2. In capivaraflow, press the square with your initials, at the top on the right. Open **Settings** → **Workspace** → **AI providers** and choose **Add provider**.
3. In **Type**, choose the provider. In **Name**, write a short name. Workflows use it to say which provider they want.
4. Paste the key in **API key**.
5. In **Default model**, write the name of a model, or leave it empty and capivaraflow picks one from the provider's list.
6. Press **Save**. capivaraflow saves the provider and asks it for its list of models, which tests the address and the key. When something is wrong, the form stays open with what the provider answered.
7. Press **Open the assistant**, the round button in the corner, and greet it. An answer means that everything works.

| Provider | Where to make the key | What it costs |
|---|---|---|
| Claude (Anthropic) | `console.anthropic.com` | Paid by use |
| OpenAI | `platform.openai.com` | Paid by use |
| Gemini (Google AI Studio) | `aistudio.google.com` | Has free keys |
| Groq | `console.groq.com` | Has free keys |
| NVIDIA | `build.nvidia.com` | Has free keys |
| Cerebras | `cloud.cerebras.ai` | See its site |
| OpenRouter | `openrouter.ai` | Many models, some free |

OpenRouter and NVIDIA show their list of models to anybody, so with these two, saving does not test the key. The screen says so. Write to the assistant to test it.

To change a provider, press the pencil beside it. The key can stay empty: the provider keeps the one it has.

Each workspace has its own providers, and only its owner adds, changes or removes them. The monthly plan of a chat site does not include a key. To use such a plan, see [Use a plan you already pay](#use-a-plan-you-already-pay).

### Another service that works like OpenAI

Many services accept the same requests as OpenAI. Choose the type "OpenAI-compatible" and write in **Base URL** the address that the service gives, which often ends in `/v1`. Fill in the key if it asks for one.

### A model on your own machine

With a program such as Ollama, the model runs on a computer of yours. Nothing is paid by use and nothing you write leaves your network. The computer needs a lot of memory, and without a graphics card the answers take longer.

capivaraflow does not connect to its own machine unless you say so. Add this to the [settings of the server](configure.md#what-may-connect-to-your-network) and run `sudo capi local restart`:

```yaml config
outbound:
  allow: [127.0.0.1]
```

Then add a provider of the type "Ollama" and leave **Base URL** empty. When Ollama is on another computer, such as `192.168.1.20`, write that number in `allow`, and `http://192.168.1.20:11434` in **Base URL**.

Small models do well in AI steps. The assistant asks more of them, because it has to use tools. With a model that takes fewer than 24,576 tokens at a time (a token is a piece of a word), it works with fewer tools.

### Use a plan you already pay

capivaraflow can also use the monthly plan of ChatGPT, Claude or Google AI, and what you have in OpenCode. It does so through the program that each one offers for the terminal. Install the program on the server, in a folder that all its users reach, such as `/usr/local/bin`. Then sign in once, as the user capivaraflow runs as. When you choose the type in **Add provider**, the screen shows the command of your server. On one installed as a service, it is:

| Type | How to sign in |
|---|---|
| ChatGPT (Codex CLI) | `sudo -u capivaraflow -H codex login` |
| Claude Code (CLI) | `sudo -u capivaraflow -H claude` |
| OpenCode | `sudo -u capivaraflow -H opencode auth login` |
| Antigravity (CLI) | `sudo -u capivaraflow -H sh -c 'agy --gemini_dir ~/.cache/capivaraflow/antigravity login'` |

After that, add a provider of that type. There is no key to fill in. If the list shows **Not installed** beside it, the server did not find the program.

These serve the assistant and the AI steps, except the step **AI: agent with tools**.

## What a free plan means in practice

A free plan is good for trying things and for light work. It refuses requests when they come too fast, and there is often a limit for each day too. The assistant reaches these limits quickly, because each thing it does is a request of its own.

When a provider refuses for this reason, capivaraflow waits and tries again: up to five times in the assistant and four in a step. The screen shows that it is waiting. After that, the run fails or the assistant stops and says why.

> [!WARNING]
> Some free plans let the provider read what you send, or use it to improve its models. Read the terms of the plan. Do not send your clients' data to a free plan.

## Choose which model answers

### In the assistant

Under the box where you write there is a button with the name of the model. It opens every model of the workspace's providers, with **Search models** at the top. Your choice stays for the next conversations in that browser.

The button beside it, with a brain, sets how much the model thinks before it answers, from **Off** to **Maximum**. More is slower and costs more. A low level is enough for simple requests, and a high one helps with workflows of many steps. Models that do not reason ignore it, and the steps of a workflow have no such choice.

### In a step

In the AI steps, **Provider** takes the name you gave the provider, and **Model** takes the name of a model. Left empty, the step uses the first provider that was added to the workspace, with its default model.

### Several models, in order

One busy model does not have to stop the work. In **Default model**, or in **Model** of a step, write several names of the same provider, separated by commas:

```text
large-model, small-model
```

The second one answers when the first is busy, out of reach or no longer offered. A model that was busy goes to the end of the line for three minutes.

## See and change providers in a terminal

```bash
capi workspace provider
capi workspace provider create groq --name Groq --ask-key
capi workspace provider models Groq
capi workspace provider edit Groq --ask-key
```

The second and the last command also test the provider, as the screen does. The third lists the models that your key can use, and the last one changes the key.

## What is sent to the provider

- The assistant sends what you write, the conversation, your name, the time, the screen or workflow you have open and what its tools bring, such as rows of a table.
- An AI step sends the text you wrote in it, with the data you put in that text.
- Passwords and keys of your [connections](connections.md) are never sent. The assistant sees only their names.

## When it does not answer

| Message | What to do |
|---|---|
| The provider refused the API key | Check the key, or make a new one |
| The account has no credit or quota left | Add credit on the provider's site, or use another provider |
| The rate limit was reached | Wait a few minutes, or write a second model |
| The provider does not have the chosen model | Choose another from the list |
| The plan takes only small requests for this model | Choose another model, or start a new conversation |
| Could not reach the provider | For a model on your machine, see whether its program runs and is in `outbound.allow` |
| The model may not support what the assistant needs | Choose a model that can use tools |
