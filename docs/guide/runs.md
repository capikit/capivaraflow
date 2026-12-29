# Test, publish and follow

Try a workflow before it counts, put it to work, and see afterwards what each run did and why one of them failed.

## Test it

A test runs the whole workflow now, as it is on the screen, even if you never published it.

1. Choose **Test run**. Each step shows when it is working and, at the end, how many items it gave.
2. Double-click a step. On a phone, tap it.
3. Look at **Input**, for what arrived, and at **Output**, for what the step gave.

![The result of a test: a step open, with what it received and what it gave](../../internal/ui/web/static/guide/en/test-run.webp)

> [!WARNING]
> A test is real. E-mails go out, rows are saved, and other services do what they are asked. While you try, write your own address in **To**, or use **Simulate**, explained below.

### Test a form or a webhook

**Test run** cannot guess what a person would write. When the workflow starts with a form, it offers **Open the form**: fill it in as a visitor would. What you send runs the workflow as it is on the screen now, also before you publish. **Repeat the last answers** starts again with what was sent last.

When another program starts the workflow, **Test run** shows an example of what arrives. Change it to what you want to test.

The first step also shows the address for tests, under **To test this draft**. The one of a form opens only for people of the workspace who can edit.

### Test up to one step

**Test**, inside a step, runs the workflow up to that step and stops there. What comes after it does not run.

To run only from one step on, click it with the right button and choose **Run from here**. The steps before it do not run again: it receives what they gave the last time they ran, up to 200 items of each.

### Use the same example every time

You do not have to fill in the form for each test. Answer its test page once, open the first step of the workflow, choose **Output** and then **Pin output**. From then on, **Test run** starts from that answer. **Unpin** takes it out.

It works on any step: a pinned step does not run in tests and gives the kept example, which is useful for one that is slow or costs money. Runs of the published workflow ignore it.

### See what it would do, without doing it

Open **More**, at the top, and choose **Simulate**. Steps that only read work as usual. Steps that send or change something do not: they say what they would do, or that they were skipped. Approvals count as approved, and waits as over.

At the end, a line says that nothing was changed or sent. **Run for real**, beside it, does the same with all the effects.

## Put it to work

Choose **Publish**. The workflow becomes a numbered version and starts to work at once: the switch beside the button says **Active**. From now on its form opens, and its set times and new messages start it.

A workflow that could not work is not published, and the message says why: a step without something it needs, a step without its connection, or a form with the address of another workflow.

| Word | What it means |
|---|---|
| Draft | What you see and change on the canvas. Only tests run it |
| Published | The version that works by itself. It stays the same while you change the draft |
| **Active** or **Inactive** | Whether the published version is switched on |

After a change, the button says **Publish changes**. Until you choose it, the version from before goes on working.

To pause a workflow, turn its switch off. Nothing starts it any more, and its form says that it was not found. Turning it on again brings back the published version. **Publish changes** also turns it on, and says so.

## See what ran

**History**, in the menu, lists the runs of all your workflows, the latest first. At the top you can choose **Succeeded**, **Failed**, **Waiting** or **Running**. For one workflow only, pick it in **All workflows**, or open it and choose **Runs**, which has the last 30.

![The history: each run with its workflow, how it ended, what started it and how long it took](../../internal/ui/web/static/guide/en/history.webp)

| Status | What it means |
|---|---|
| **Succeeded** | It went to the end |
| **Failed** | A step gave an error, and the run stopped there |
| **Running** | It is working now |
| **Queued** | It waits for its turn, because the server is busy |
| **Waiting** | It waits for the answer of a person, or for a date |
| **Canceled** | Somebody stopped it |

Choose a run to see it on the canvas. Each step shows how it went, and opening one shows what it received and what it gave that time.

## Find out why it failed

1. In **History**, choose **Failed** and then the run.
2. Find the step with a red border and open it.
3. Choose **Output**. The message of the error is there.
4. Choose **Input** and see if what arrived is what you expected. An empty field is a common reason.
5. Correct the step, test it, and choose **Publish changes**.

You can also press the round button and ask [the assistant](assistant.md): "why did the last run fail?". It reads the run and says what to do.

A run cannot be repeated with a button. After you correct the workflow, start it again: send the form once more, choose **Test run**, or wait for the next time it starts by itself.

## Decide what happens after an error

An error stops the run. For a step that depends on another service, you can be more patient. Open the step and choose **Settings**:

- **If it fails, try again** repeats the step, up to four more times, with a few seconds between them. Use it for services that are sometimes slow.
- **Go on if it still fails** lets the run continue. The next step receives the reason in a field called `error`.

## Be told when something fails

capivaraflow sends no message by itself. When a workflow keeps failing, a notice appears in **Automations**, but you have to look. To receive a message:

1. Make a new workflow that starts with **When a workflow fails**.
2. Add **Send e-mail**. In the text, write `{{ $json.workflow.name }}` for the name of the workflow and `{{ $json.message }}` for the error.
3. Choose **Publish**.
4. Open the workflow you want to watch. In **More**, choose **Workflow settings**.
5. In **Error workflow**, choose the one you made, and save.

One workflow like this can serve all the others. It receives the errors of published workflows, not those of tests, so you will not get a message while you try things.

When a workflow with set times fails three times in a row, capivaraflow leaves more time between one try and the next, up to one hour. The first run that works puts it back to normal.

## Stop a run

While it works, **Stop** takes the place of **Test run** at the top of the workflow. What was already done stays done: an e-mail that went out does not come back.

A run that waits for a person is stopped at the step that waits: open it and choose **Stop the run**.

## How long things last

| What | Limit |
|---|---|
| Runs in **History** | 30 days, and then they are erased |
| Time of one run | 30 minutes, without counting the time it waits for a person or a date |
| Waiting for a person | 30 days |
| Items kept in the record of each step | The first 200 |
| Runs at the same time | 8 on the whole server. The others wait for their turn |

What your workflows save in tables stays until you delete it. The person who looks after the server can change the first two limits: see [Settings of the server](configure.md).

## For technical people

```bash
capi workflow run "Quote requests" --check
capi workflow execution list --workflow "Quote requests" --failed
capi workflow execution logs RUN --step "Save the quote"
capi workflow execution stop RUN
```

`--check` simulates. `run` ends with an error when the run fails, so a script notices. See [The capi command](cli.md).
