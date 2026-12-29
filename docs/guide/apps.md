# Build a screen

A screen shows your tables as numbers, charts and lists, and lets people fill in a form or press a button. In capivaraflow it is called an app. This page explains the editor and every block you can put on a page.

If you have never made one, start with [Your first screen](first-screen.md): the assistant builds it, and you come back here for the details.

## Ask the assistant for it

Say what people need to see and what they need to do. These are complete requests:

- "Make a screen for my team with the quotes: how many arrived this week, the list, and a switch to mark the ones already answered."
- "Add a page with a chart of the quotes of each month."
- "Use dark green for the buttons and a cream background."

To change an app, open it with **Edit** and press the round button at the bottom right. The assistant knows which app is on the screen.

## Make a page by hand

1. Open **Apps** and choose **New app**.
2. Write a **Name** and choose **Create app**. The editor opens with an empty page.
3. Choose **Add** and pick a block, such as **Number**.
4. At the side, write a **Label**. In **Table**, write the name of the table, or pick it from the list.
5. Drag the block to its place. Drag its bottom right corner to change its size.
6. Choose **Open app**. The page opens as people will see it.

![The editor of an app: the layers at the left, the page in the middle and the settings of a block at the right](../../internal/ui/web/static/guide/en/app-editor.webp)

An app has no draft: each change is saved at once, and whoever opens the page sees it. To prepare several changes before showing them, open **Saving options**, the small arrow beside **Saved**, and choose **Only when I click Save**.

## Move, copy and undo

A page is made of sections, bands one under the other. Each section holds blocks, side by side.

| To | Do this |
|---|---|
| Choose a block or a section | Click it, or click its name in **Layers** |
| Copy it or take it out | **Duplicate** or **Delete**, in its settings |
| Add a ready-made section | **Add section**, then for example **Row of numbers** or **Contact form** |
| Move a block | Drag it, or use **Move up** and **Move down**, in its settings |
| Change its size | Drag its bottom right corner, or open **Style**: **Width** and **Height** are the first two |
| Change the order of sections | Choose one, then **Move up** or **Move down** |
| Add a page | **Page**, beside the names of the pages |
| Rename, move or delete a page | **Page options**, the three dots beside the names of the pages |
| Take back a change | **Undo**, at the top, one change at a time. What the assistant did about one message counts as one. **Redo** puts it back. Both forget when you close the editor |
| See how the app was before | **Versions**, the clock at the top. [Go back to a version](#go-back-to-a-version) says more |

At the top, the icons **Computer**, **Tablet** and **Phone** show the page at each size. On a phone, the blocks go one under the other, in the order you read them.

> [!NOTE]
> On a phone the top has room for the main icons only. **Redo**, **Versions**, **Layers**, **Theme** and **App settings** are in **More**, the three dots.

## Go back to a version

The app keeps how it was after each change: the last 30 versions, with the newest first.

1. Choose **Versions**, at the top.
2. Pick one from the list. Each says who changed the app, when, and which pages. The app shows as it was, with what your tables have now.
3. Press **Go back to this one**.

People see that version at once. The one you left stays in the list, so you can return to it. The rows of your tables, the address and who can open the app stay as they are.

What one person changes in a row is one version. It ends after ten minutes without a change, or after an hour.

## Every block

| Block | What it shows | Main settings |
|---|---|---|
| **Heading** | A title and a line under it | **Text**, **Subtitle** |
| **Text** | Paragraphs, with bold, lists and links | **Text** |
| **Card** | A box with a title, a text, a picture and a link | **Title**, **Picture address** |
| **Image** | A picture | **Image address**, **Fit** |
| **Number** | How many rows there are, a sum, an average or the latest value | **Table**, **Show** |
| **Gauge** | How far a number is between two limits, such as zero and a goal | **Start of the scale**, **End of the scale** |
| **Chart** | Lines, areas, bars or a pie | **Horizontal axis (or slices)**, **Combine rows**, **Group the dates by** |
| **Table** | Rows and columns | **Columns**, **People can change the values** |
| **List** | One or two lines for each row | **Main text column**, **Second line column** |
| **Form** | Questions for people to answer | **Fields**, **Table** |
| **Button** | A button that runs a workflow or opens an address | **Workflow to run**, **Opens the address** |
| **Index of pages** | The pages of the app as cards, by group | **Groups** |
| **Video** | A video made by a job on your server | **Volume**, **File** |
| **Divider**, **Space** | A line or an empty room between blocks | None |

When a setting asks for a column, pick it from the list, or write its name as it is in **Data**. A **Table** block shows the name in plain words above the column. To write something else there, choose the column in **Columns** and fill in its **Title**.

The blocks that read a table have **Only rows where**. With the column `answered`, the condition `=` and the value `false`, a **Number** counts the quotes nobody has answered yet. A yes/no column that was never filled in counts as no.

A **Chart** of the quotes of each month has `created_at` in **Horizontal axis (or slices)**, **Count rows** in **Combine rows** and **Month** in **Group the dates by**. With **Automatic** the chart follows how much time the rows cover: days up to two months, months up to five years, then years. A day or a month without a row shows as zero. The day begins at midnight for the person who looks, and a week on Monday.

## Let people change a table

In a **Table** block, turn on **People can change the values**, **People can add rows** or **People can delete rows**. A member of the workspace then clicks a value to change it, and a column of the type **Yes/no** becomes a switch.

This is for members, whatever their role. Everybody else sees the table without being able to change it.

## Add a form or a button

1. Choose **Add**, then **Form**.
2. In **Fields**, use **Add item** for each question. Write the question in **Label**, and in **Column** a short name for the answer, such as `phone`. Pick its **Kind**: a text, a number, a date, a choice.
3. In **Table**, write the name of the table. If it does not exist, the first answer creates it.
4. To do something with the answer at once, such as warning your team, choose a workflow in **Workflow to run**.
5. Write a **Message after sending**.
6. Choose **Open app** and send an answer. It shows as a new row in the table.

A **Button** has **Workflow to run** too. **Ask before running** shows a question first, so that nobody runs it by accident.

A workflow used here starts with the step **When called by another workflow** and is published. If its last step gives a value called `message`, the person reads it on the page.

The work goes on even when the person closes the page. The page waits two minutes for the answer. If the workflow takes longer, or waits for somebody's approval, the page says that the work goes on by itself.

## Filters at the top

When no block is chosen, the side shows the settings of the page. **Page settings**, above the page, takes you back to them. On a phone, that button opens them.

In **Filters of the page** you can add a **Period**, a **Choice** and a **Search**. Each one asks for a column, and acts on every block whose table has that column. With a **Period** on the column `created_at`, people choose between today, this week, this month and longer periods. A week begins on Monday.

**Read the data again** says how often an open page looks for news: every minute, unless you change it. **Refresh**, at the top of the app, looks at once. So does the page, for whoever sends a form, presses a button or changes a value on it.

## Colours, fonts and pictures

Choose **Theme**, the palette at the top. **Start from** has six ready-made looks. After that you can change the **Accent colour** of buttons and links, the **Page background**, the **Text font** and the rest. With **As the visitor**, the page is light or dark like the device of each person.

To change one block or section, choose it and open **Style**: background, text size, border, alignment. **Hide on** takes it off the phone, the tablet or the computer.

For a picture, press the button beside its address, then **Upload pictures**. It can be a PNG, JPEG, GIF or WebP file of up to 10 MB, and every app of the workspace can use it.

> [!WARNING]
> A picture opens for anyone who has its address, even when the app is for members only. **Hide on** fits the page to the size of the screen and protects nothing: a block hidden on the phone still shows to a visitor who opens the page on a computer. One hidden on all three stays with you, in the editor.

## A site to read

An app can also be a manual, a handbook or the documentation of a product: many pages of text that people look things up in.

1. Choose **Theme** and, in **Menu of the pages**, choose **Site to read**. The pages move to a menu at the side, with a search over all of them. Each page shows its own headings beside the text, and the previous and the next page at the end.
2. Put a **Text** block on each page. The first line of a page is its title, with one `#`. Each part begins with `##`.
3. With no block chosen, fill in **Group in the menu**, such as `Start here`. The pages of a group stay together under its name. In **What the page is about**, write one sentence for the search and for the index.
4. On the first page, add an **Index of pages**. It makes a card for each page, and new pages enter by themselves.

A **Text** block takes tables, code with its colours, lists and pictures. A paragraph that begins with `> [!TIP]`, `> [!NOTE]` or `> [!WARNING]` becomes a highlighted note. `/prices` as the address of a link opens the page `prices` of the same app, and `/prices#delivery` goes to one of its headings.

The assistant can write the whole site. Tell it what the site is about, who reads it and where it can learn the subject: "Make a site with the manual of our coffee machines for the team of the shop. The texts are at this address."

It can also turn this guide into a site, for the people who use your server: "Make a site with the documentation of capivaraflow, in Portuguese." That takes some minutes. After an update of capivaraflow, ask it to bring the site up to date. It writes only the parts that changed, and a page you changed yourself stays as you left it.

## Who sees it

A new app is only for the members of your workspace. [Share an app](share-an-app.md) shows how to open it to other people, give it an address of its own and put it on the home screen of a phone.

## For technical people

An app can be written as a file and kept with your code:

```bash
capi app show quotes > quotes.yaml
capi apply -f quotes.yaml
capi app versions quotes
capi app restore quotes 3
capi explain app
```

`versions` lists how the app was, and `restore` goes back to one of them. The last command describes every block and its settings. See [Files instead of clicks](yaml.md).
