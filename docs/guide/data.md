# Use data from other steps

What one step gives, the next ones can use: the name somebody wrote in a form, the total of an order, today's date. This page shows how to pick a value with the mouse, and how to write it yourself when you need more.

## What goes from one step to the next

Each step gives a list of items. An item is one record with its fields, like a row of a spreadsheet. One answer of a form is one item, with fields such as `name` and `phone`. Ten rows read from a table are ten items.

Most steps work once for each item they receive. A step that sends an e-mail and receives ten items sends ten e-mails.

## Pick a value with the mouse

First run the workflow once, so that there is something to pick from: choose **Test run**. When a form starts it, [answer its test page](runs.md#test-a-form-or-a-webhook) instead.

1. Double-click the step where you want to use the value.
2. On the right, choose **Input**, and then **Table**. The columns are the fields that arrived.
3. Drag the title of a column into the setting you are filling in.
4. The setting turns blue and shows the place of the value, such as `{{ $json.name }}`.

![A step after a test, with what it received and what it gave](../../internal/ui/web/static/guide/en/test-run.webp)

That text is not the value. It says where to find it, and each run puts there what arrived that time.

You can write around it. `Hello {{ $json.name }}, we received your request.` becomes "Hello Ana Lima, we received your request."

On a phone you cannot drag. Write the value by hand, as below, or ask [the assistant](assistant.md): "put the name of the customer in the subject".

## Write it by hand

Between `{{` and `}}` goes something to be calculated. `$json` is the item that arrived, and after the dot comes the name of the field, with the same letters you see in **Input**.

| The field is | Write |
|---|---|
| `name` | `{{ $json.name }}` |
| `E-mail address`, with a space or a dash | `{{ $json["E-mail address"] }}` |
| `city`, inside `customer` | `{{ $json.customer.city }}` |

## Read a step further back

`$json` has only what came from the step right before. Some steps do not pass on what they received: after **Send e-mail**, the answers of the form are no longer there. To read them, say the name of the step that had them:

```js
{{ $('Quote form').item.json.name }}
```

If you change the name of that step, capivaraflow corrects this text by itself.

When several items pass, each one finds its own: the message about the second order gets the name that came with the second order, also when a **Filter** or a **Sort** came in between.

> [!NOTE]
> An item made from several, as after **Group into one**, has no single one to go back to. The step then fails and says so. Read the first with `$('Quote form').first().json.name`, or all of them with `$('Quote form').all()`.

## Show dates and numbers as people write them

Dates travel between steps as `2026-12-01T18:30:00Z`, on a clock that is the same for the whole world. To show one, say how it should look and in which time zone:

```js
{{ $h.formatDate($json.when, 'DD/MM/YYYY HH:mm', 'America/Sao_Paulo') }}
```

This gives `01/12/2026 15:30`. `DD` is the day, `MM` the month, `YYYY` the year, `HH` the hour and `mm` the minutes. Put them in the order you use.

For money, `.toFixed(2)` gives two decimals, and `.replace('.', ',')` after it changes the point into a comma.

## Ready to copy

Change the names of the fields to yours.

| You want | Write | You get |
|---|---|---|
| The first name | `{{ $json.name.split(' ')[0] }}` | Ana |
| Another text when it is empty | `{{ $if($json.phone, $json.phone, 'no phone') }}` | `no phone` |
| One text or another | `{{ $if($json.qty > 20, 'Large', 'Small') }}` | `Large` |
| Price times quantity | `{{ ($json.price * $json.qty).toFixed(2) }}` | 375.00 |
| The same, with a comma | `{{ ($json.price * $json.qty).toFixed(2).replace('.', ',') }}` | 375,00 |
| An amount of money | `{{ $json.total.toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' }) }}` | R$ 1.250,00 |
| A sum with a number that came as text | `{{ Number($json.people) + 5 }}` | 35 |
| Today's date | `{{ $h.formatDate($now, 'DD/MM/YYYY') }}` | 28/12/2026 |
| The date a week later | `{{ $h.formatDate($h.addDays($json.day, 7), 'DD/MM/YYYY') }}` | 08/12/2026 |
| A list in one line | `{{ $json.products.join(', ') }}` | Beans, Filters, Mugs |
| How many are in a list | `{{ $json.products.length }}` | 3 |
| An e-mail without spaces or capitals | `{{ $json.email.trim().toLowerCase() }}` | ana@example.com |
| How many items arrived | `{{ $input.all().length }}` | 10 |

## Change data without writing any of this

| Step | What it does |
|---|---|
| **Set fields** | Adds a field, or changes what is in one |
| **Change text** | Takes spaces out, replaces words, changes capitals |
| **Date and time** | Shows a date in another way, adds days, counts the time between two dates |
| **Group and summarize** | Totals, averages and counts, for all or for each group |
| **Expand list** | Makes one item of each thing in a list |
| **Remove duplicates** | Keeps one of the items that are the same |

They are in the group **Change data**, when you add a step.

## When the result is not what you expected

| What you see | Why | What to do |
|---|---|---|
| Nothing, where the value should be | The name is different, or nothing arrived in that field | Compare it with **Input**, letter by letter |
| 305, where 30 + 5 should be 35 | The number came as text | Use `Number()`, as in the table above |
| `["Beans","Filters"]` | There is a list inside a text | Use `.join(', ')` |
| `name is not defined` | `$json.` is missing | Write `$json.name` |
| `cannot parse date` | The date is written as `31/12/2026` | In **Date and time**, choose **Read a date from text** and say how it is written |
| `has not run yet or does not exist` | The name of the step is wrong, or it comes later | Look at the names on the canvas |
| `there is no single one` | The item was made from several of that step | Read the first with `.first()`, or all with `.all()` |

The four last ones are messages of a step that failed. You find them in its **Output**.

## For technical people

What goes between the braces is one JavaScript expression. Besides `$json`, it can read:

| Name | What it has |
|---|---|
| `$input` | All the items that arrived: `$input.all()`, `$input.first()`, `$input.last()` |
| `$itemIndex` | The position of the item, from 0 |
| `$now`, `$today` | This moment, and the beginning of today |
| `$execution` | The run: `$execution.id`, `$execution.mode` |
| `$h` | Helpers for dates (`formatDate`, `startOf`, `addDays`, `addHours`), text (`slug`, `isEmpty`), codes (`uuid`, `base64`, `sha256`, `md5`, `hmacSha256`) and web forms (`form`) |

For more than one line, use the step **Code**. When it makes new items, as many as arrived, keep them in the same order: that is how the steps after it know where each came from. [All the steps](steps.md) has the details of each step.
