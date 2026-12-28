# Build a workflow

A workflow is a list of steps that run in order, such as "form sent, save the answers, send a message". This page shows how to build one by hand, give it more than one path and keep your workflows in order.

## Start a new one

The quickest way is to describe it in the box at the top of **Automations**: [Your first automation](first-automation.md) shows that from beginning to end. What the assistant makes is an ordinary workflow, so everything on this page also works on it.

To build it yourself:

1. In **Automations**, choose **New workflow**. An empty canvas opens, the space where the steps are drawn.
2. Choose **or add the first step yourself**. A list opens, with the steps in groups.
3. Choose **Start the workflow**, then what starts it, such as **On form sent**. [When a workflow starts](triggers.md) helps you decide.
4. If a window opens, fill in the settings and close it. The step is on the canvas, with **Starts the workflow** above it.
5. Click **Untitled workflow**, at the top, and write a name of your own.

## Add the next steps

1. Put the mouse over the last step. A small + appears at its right side.
2. Press the + and choose the next step. To find it by name, write in **Search steps and tools…**.
3. Fill in its settings and close the window. A line now joins the two steps.

The line is the path of the work: what one step gives goes to the next. [Use data from other steps](data.md) shows how to use what arrives.

![A workflow on the canvas: the steps in order, joined by lines](../../internal/ui/web/static/guide/en/canvas.webp)

| To do this | Do this on a computer |
|---|---|
| Join two steps | Drag from the circle at the right of one to the circle at the left of the other |
| Take a line out | Right-click it and choose **Remove connection** |
| Put a step between two | Right-click the line and choose **Insert a step here** |
| Copy a step or take it out | Right-click it and choose **Duplicate** or **Delete** |
| Move a step | Drag it. **Arrange** lines all of them up |
| Move around | Drag an empty part of the canvas |
| See more or less | Turn the wheel of the mouse. **Fit to screen** shows everything |

## Open a step and set it up

Double-click a step to open it. Its settings are on the left. On the right, **Input** has what arrived in its last run and **Output** has what it gave.

![A step open, with its settings and its connection](../../internal/ui/web/static/guide/en/step-settings.webp)

- **Parameters** says what the step does: which table, which address, which text. A star marks what cannot be empty.
- **Connection** appears when the step needs an account, such as your e-mail: see [Connect your accounts](connections.md).
- **Advanced** has what most people never need to change.
- **Settings** is the same for every step. There you turn the step off for a while, make it try again after an error, and write notes about it.

You can change the name at the top of the window. Names that say what happens, such as "Save the quote", make the workflow easy to read months later. Values in other steps that use the old name are corrected by themselves.

Each change is saved as you make it, in a draft. What is already published goes on as it was until you choose **Publish changes**: see [Test, publish and follow](runs.md).

## Build on a phone

At the bottom, **Steps** shows a list in the order the steps run, and **Canvas** shows the drawing. Tap a step to open it. **Add step**, at the end of the list, joins the new step to the last one.

To copy a step or take it out, open it and choose **Duplicate** or **Delete** in the menu with three dots.

A computer is easier for drawing. On a phone, ask [the assistant](assistant.md) for the larger changes.

## Choose between paths

Not every run has to do the same thing. These steps are in the group **Conditions and loops**.

| Step | What it is for |
|---|---|
| **Condition** | A question with two answers. What fits leaves by **true**, the rest by **false** |
| **Route by rules** | Three or more paths, each with a name. What fits no rule leaves by **none of them** |
| **Filter** | Lets through only what matters. The rest stops there |
| **Join branches** | Waits for two paths and makes them one again |

Harbor Coffee wants to look at the large orders and answer the small ones at once:

1. Add **Condition** after the step that brings the total.
2. In **Check**, choose **Compare a value**.
3. Put the total in **Value**. In **Operator**, choose **Is greater than**, and in **Compare to** write `500`.
4. Close the step. It has two circles at the right side, **true** and **false**.
5. Add the next step of each path with the + of its circle.

When two lines leave the same circle, both paths run. A path where nothing arrives does not run. After a test you can see which way the work went: the lines it followed are green, and a step that did not run keeps an empty dot.

## Do something for each item

Most steps already work item by item. When ten rows of a table arrive at **Send e-mail**, ten e-mails go out, with nothing else to set.

- One message with everything, and not one for each row: put **Group into one** before it.
- A list inside a single item, such as the products of an order: **Expand list** makes each product an item.
- A few at a time, with a pause between: **Loop in batches**. The path **batch** runs for each group, and **done** runs once at the end. Do not join the end of **batch** back to the loop: it goes back by itself.

> [!TIP]
> While you try a step that sends messages, put **Limit** before it and let only the first item through.

## Use a workflow inside another

When several workflows need the same steps, make them once.

1. Make a workflow that starts with **When called by another workflow**, and publish it.
2. In each of the others, add **Call workflow** and choose it.

The called workflow receives the items, and what its last steps give comes back to the one that called.

## Write notes on the canvas

**Note** puts a coloured note on the canvas. Double-click it to write. Notes are for people and never run: say why a step is there, or whom to ask about it.

To show that some steps belong together, right-click one and choose **Frame with a note**. Pull the edge of the note to make it larger, and drag the other steps onto it. When you move the note, the steps on it move too.

## Take back a change

**Undo** takes back the last change, yours or the assistant's, and **Redo** puts it in place again. They remember the latest changes made in this tab of the browser, even if you leave the page and come back.

Each time you publish, capivaraflow also keeps that version. To go back to one:

1. Open the workflow, choose the three dots at the top and then **Versions**.
2. Choose a version. The list shows its steps, and which of them are different now.
3. Choose **Go back to this version**.

The version goes to the draft. What is published goes on working until you choose **Publish changes**. If you change your mind, **Undo** brings back the draft from before.

## Keep your workflows in order

In the list of **Automations**, **More** at the end of each row has these choices:

| Choice | What happens |
|---|---|
| **Duplicate** | Makes a copy, not published, that you can change without touching the first |
| **Move to…** | Puts the workflow in another project or folder |
| **Delete** | Takes it out, with its runs and its conversation. The tables it filled stay |

A project holds the workflows, tables and apps of one subject. Open a project and choose **New folder** to divide it further. [Workspaces and projects](workspaces.md) explains when to use each one.

> [!WARNING]
> A deleted workflow cannot be brought back. To stop one that you may need again, switch it off with **Active**.

## For technical people

A workflow can be written to a file, kept in git and put on another server. Its published versions can be listed and brought back.

```bash
capi workflow export "Quote requests" -o quotes.yaml
capi workflow versions "Quote requests"
capi workflow restore "Quote requests" 3
capi workflow publish "Quote requests" -m "back to version 3"
```

`restore` puts that version in the draft, and `publish` makes it the one that runs. See [Files instead of clicks](yaml.md) and [All the steps](steps.md).
