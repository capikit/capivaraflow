# Tables

A table keeps information in rows and columns, like a sheet of a spreadsheet. After this page you can make one, fill it in, bring a spreadsheet into it, and use it in your workflows and screens.

## Create a table

The assistant can do it: "Create a table called Orders with the customer, the total and the delivery date." A workflow can also make its own table, the first time it saves something. To make one by hand:

1. Open **Data** and choose **Table**.
2. Write a **Name**. capivaraflow adapts it to small letters, without spaces or accents: "Orders 2026" becomes `orders_2026`.
3. In **Project**, choose where the table shows in the list. **No project** works too.
4. In **Columns**, write the name of each column and choose what it keeps. **Add column** gives you one more.
5. Choose **Create table**. It opens, empty, with the columns you asked for.

If you already have a spreadsheet, choose **Take them from a CSV file** instead of writing the columns: see [Import a spreadsheet](#import-a-spreadsheet).

| Type | Use it for |
|---|---|
| **Text** | Words, phone numbers, codes |
| **Number** | Amounts and quantities, which can be added up |
| **Yes/no** | Something that is done or not, paid or not |
| **Date** | A day, with or without the time |
| **JSON** | A list or a group of values that came from a step |

Every table also has three columns that capivaraflow fills in: `id`, a number for each row, and `created_at` and `updated_at`, the moments the row was added and last changed.

> [!NOTE]
> The name of a table and the type of a column cannot be changed later. Names of columns can.

![The table Quotes, with a row for each answer](../../internal/ui/web/static/guide/en/table.webp)

## Add and change rows

1. Open the table and choose **Add row**.
2. Fill in the fields. The ones you leave empty stay empty.
3. Choose **Add row** at the end of the form. The row shows in the table.

To change a row, click it twice, or choose **Edit row** in the menu at its end. The same menu has **Duplicate** and **Delete row**. To delete several rows at once, tick the box at the start of each one, then choose **Delete rows**.

On a phone, each row is a card: tap it to change it, and use its menu for the rest. You choose the table in the list at the top.

## Find rows and put them in order

Write in **Find in the rows** to see only the rows that have those words, in any column. Accents and capital letters make no difference: "joao" finds "João".

For something more exact, choose **Filter**: pick the column, the condition and the value, then **Add filter**. You can add several, and each one shows under the search. Click it to take it away.

Click the name of a column to sort by it, from the smallest to the largest. Click again for the opposite, and once more to go back to the usual order. On a phone, use the button **Sort**.

For a question in your own words, such as "Which quotes from this week have no answer yet?", ask the assistant. If other people need to search too, make a screen for them, as in [Build a screen](apps.md).

## Import a spreadsheet

The file has to be a CSV, a text file that spreadsheet programs can save: look for CSV among the kinds of file yours offers when you save or download. A file like `orders.xlsx` is not accepted.

First make sure that the first line of the spreadsheet has the names of the columns, and save it as CSV. To make a new table from it:

1. Open **Data** and choose **Table**.
2. Choose **Take them from a CSV file** and pick the file. Its name becomes the name of the table: change it if you like.
3. Choose **Create table**. The table opens with its columns and rows.

To add the rows to a table that already exists, open it, open the menu **More** and choose **Import CSV**. A message says how many rows came in. Columns with the same name are filled in, and the ones the table does not have are added.

Each new column gets the type that suits its values: `1.250,50` and `1,250.50` are both read as numbers, `24/12/2026` as a date, and "yes" and "no" as **Yes/no**. Phone numbers and codes that start with zero stay as they are.

When a value does not fit its column, nothing is imported and the message tells you the line, the column and the value. Correct the file and import it again.

> [!WARNING]
> Importing always adds rows. The same file imported twice leaves every row repeated.

A file can have up to 20 MB. To bring in a sheet that changes often, without repeating rows, use a workflow with the step **Add or update rows**.

## Take the data out

Open the menu **More** and choose **Export CSV**, then **Download**. You receive a file with all the columns and up to 100,000 rows, even when a search or a filter shows only some of them.

**For a spreadsheet program** makes a file that opens in columns, with the accents right. If everything shows in a single column, export again and change **Between the values**: programs in Portuguese and Spanish usually expect the semicolon, and the ones in English the comma. **For another program** makes the plain file that other systems read.

## Use a table in a workflow

When you add a step, the group **Tables** has five of them:

| Step | What it does |
|---|---|
| **Add rows** | Adds a row for each item it receives |
| **Add or update rows** | Changes the row that has the same key, such as the same phone, or adds it when there is none |
| **Read rows** | Brings rows that match your conditions, or their count, sum or average |
| **Change rows** | Writes new values in the rows that match your conditions |
| **Remove rows** | Deletes the rows that match your conditions |

In **Add or update rows**, the field **Key columns** says which columns tell one row from another. In the others, conditions read as a sentence: the column, what to compare, and the value.

**Read rows** brings 100 rows unless you change **At most**, and never more than 1,000 at a time. When it finds no row, the steps after it do not run. [Build a workflow](workflows.md) shows how to add and connect steps.

## Show a table on a screen

People who only need to see the data do not have to open **Data**. Make a screen with a list, totals and a form, and choose what each person can change. Start with [Your first screen](first-screen.md), or go to [Build a screen](apps.md).

## Change or delete a table

- To rename or delete a column, open the menu **More** and choose **Rename or delete columns**.
- To add one, open the menu **More** and choose **Add column**.
- To put the table in another project, choose **Move to…** in the same menu. Workflows and screens keep finding it.
- To delete everything, choose **Delete table**.

Workflows and screens are not adjusted when you do this. Before you confirm, capivaraflow lists the ones that use the table or the column, so that you can correct them.

> [!WARNING]
> Deleting rows, a column or a table cannot be undone here. Export the table first, so that you have a copy.

Tables belong to one workspace, and all its members can see and export them. People with the **Viewer** role cannot change them here, only on a screen that allows it. See [Invite people](invite-people.md).

## For technical people

The same things work from a terminal:

```bash
capi table import quotes quotes.csv --create
capi table row list quotes --search "ana lima" --sort -id
capi table uses quotes --column price
capi table export quotes -o quotes.csv
```

A table can be kept as a file too, with its columns. See [The capi command](cli.md), [Files instead of clicks](yaml.md) and [The REST API](api.md). Tables are part of the [backups](backups.md).
