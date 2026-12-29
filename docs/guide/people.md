# Forms and approvals

A workflow can ask people things. This page shows how to make a form that starts the work, and how to stop in the middle and wait for somebody to say yes or no.

## Ask the assistant for it

The quickest way is to say what you need. Requests like these are enough:

- "I want a form where customers ask for a quote: name, phone and what they need. Save each answer in a table called Quotes."
- "When a quote is above 500, send me an e-mail and wait for my approval before answering the customer."

The assistant adds the steps and asks for what is missing, such as the e-mail account to send from. The rest of this page is for building it yourself, or for changing what the assistant built.

## Make a form that starts a workflow

A form is a page with your questions. Each answer somebody sends starts the workflow once.

1. In **Automations**, choose **New workflow**, then **or add the first step yourself**.
2. Choose **Start the workflow**, then **On form sent**.
3. In **Path**, write a short name for the address, such as `quotes`. No other form of your server can have the same one.
4. Write a **Title** and, if it helps, a **Description**. Both show at the top of the page.
5. In **Fields**, choose **Add item** for each question. Write the question in **Label** and pick its **Type**.
6. Turn on **Required** for the questions nobody may skip.
7. Close the step and add the ones that use the answers, such as **Add rows** to save them in a table.
8. Choose **Publish**.
9. Open the first step. **Address of the form** has the whole address, such as `https://example.com/form/quotes`. Copy it with the button beside it and send it to people.

To try the form before you publish it, see [Test, publish and follow](runs.md).

| Type | What people see |
|---|---|
| **Short text** | One line to write in |
| **Long text** | A box for several lines |
| **E-mail** | One line that only accepts an e-mail address |
| **Number** | One line that only accepts a number |
| **Date** | A calendar |
| **Choice from a list** | A list of the options you wrote, one per line |
| **Checkbox** | A box to tick. When it is required, it must be ticked |

People cannot attach files to a form.

### What people see after they answer

Open **Advanced** in the step to change the end of the form. **After sending** has two options: **Show a message**, with the text you write in **Message**, or **Go to an address**, which takes the person to a page of your choice. The same place has **Button text**, for the button that sends the answers.

### Use the answers in the next steps

Every question becomes a value the next steps can use. Its name comes from the question: "What do you need?" becomes `what_do_you_need`. To choose the name yourself, fill in **Field name**. [Use data from other steps](data.md) shows how to put these values where you need them.

## Who can open the form

Anyone who has the address can open the form and answer, without an account. There is no password for a form, so ask only for what a stranger may send you.

- To stop receiving answers, switch the workflow to **Inactive**. The address then says that the form was not found.
- One visitor can send up to 20 answers a minute to the same form.
- A form cannot be shown inside a page of another site. On your site, use a link or a button that opens its address.
- For a form that only your team can open, put a **Form** block in an app and choose who opens it. See [Build a screen](apps.md) and [Share an app](share-an-app.md).

## Ask for a yes in the middle of the work

The step **Ask for approval** stops the run and waits until somebody answers. Use it before anything you want a person to look at first: a payment, a message to a customer, a discount.

This step makes a page with a private link, but it does not tell anybody. A step before it has to send the link, by e-mail or by a message. While none does, the step says **Nobody is asked for this answer**.

1. Add **Send e-mail** at the point where the work should stop. Choose the connection, the person and the subject.
2. In the text of the e-mail, write what is being asked and put `{{ $execution.approvalUrl }}` on a line of its own. It becomes the link of that run.
3. Right after it, add **Ask for approval**. Write the question in **Message**, with the details the person needs to decide.
4. Connect what comes next. The step has three ways out: **approved**, **rejected** and **timed out**.
5. Choose **Test run**. The e-mail arrives with a link, and the run waits for the answer.

> [!NOTE]
> After **Send e-mail**, the next steps no longer receive the answers of the form directly. They can still read them by the name of the step: see [Use data from other steps](data.md).

### What the person sees

The link opens a page with the title, your message and two buttons, **Approve** and **Reject**. It works on a phone and needs no account. The person may also write a comment, which the next steps can use.

The link begins with the domain of your server. On a server without a domain, it begins with the address the administrator uses to open capivaraflow, and it opens only for people who can reach that address, such as those in the same office. [Install it](install.md) shows how to have a domain.

![The page where somebody approves or rejects a request, with a box for a comment](../../internal/ui/web/static/guide/en/approval.webp)

Whoever has the link can answer, once. After that the page says that there is nothing to answer. Send the link only to the person who decides.

In **Advanced** you can change the text of the two buttons, make the comment required with **Written answer**, or turn on **Show the item's data** to list everything the step received.

### When nobody answers

In **Advanced**, **Give up after** says how long to wait. When the time ends, the run follows **timed out**, so you can remind the person or answer the customer yourself. With 0, the step waits up to 30 days.

If nothing is connected to that way out, the run ends there and nothing else happens.

A restart or an update of the server does not end the wait. The link keeps working, and the run goes on with the answer.

## See what is waiting

Open **History** and choose **Waiting** at the top: it leaves only the runs that wait for somebody, or for a date. Open one and choose **Answer** on the step to see the question and approve or reject it there, without the link.

Your name is recorded with the answer when you do it this way. People with the **Viewer** role see the run but cannot answer.

## Try it before you publish

**Test run** works like the real thing: the e-mail goes out and the run waits for the answer. To check the rest of the workflow without asking anybody, choose **Simulate**. Every approval then counts as approved.

## For technical people

Waiting runs can be listed and answered from a terminal:

```bash
capi workflow execution wait
capi workflow execution wait approve RUN -m "ok"
capi workflow execution wait reject RUN -m "over the limit"
```

A form also accepts answers from a program, with a `POST` to its address in the API. See [The capi command](cli.md) and [The REST API](api.md).
