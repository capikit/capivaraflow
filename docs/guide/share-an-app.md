# Share an app

An app opens in any browser, on a computer or a phone, at an address you can send. This page shows how to choose who may open it, how to give a link to one person, and how to have an address of your own.

## Who can open it

1. Open **Apps** and choose **Edit** beside the app.
2. Choose **App settings**, the button with the sliders at the top.
3. In **Who can open it**, pick one of the three choices. It is saved at once, and the mark beside the name of the app changes.

| Choice | Who opens it | Good for |
|---|---|---|
| **Members only** | People of your workspace, signed in | The work of your team |
| **Personal links** | Those people, and each person you make a link for, without an account | A client, a supplier, your accountant |
| **Anyone with the link** | Whoever has the address, without signing in | A price list, a form for customers |

A new app is for members only, unless you choose something else when you create it.

![The settings of an app, with the three choices of who can open it](../../internal/ui/web/static/guide/en/share.webp)

> [!WARNING]
> With **Anyone with the link**, strangers can read everything on the app's pages. People pass addresses on, and search engines can find them. Look at every page first, and take out names, phone numbers and whatever is not for everybody.

## Send the address

The address is in the same settings, under **Address**. You can also choose **Open app** and copy it from the browser. It never changes, even when you give the app another name.

People of your team need an account and a place in your workspace. The **Viewer** role is enough to use an app. See [Invite people](invite-people.md).

## Give a link to one person

1. In **Who can open it**, choose **Personal links**.
2. Write the name of the person. It is a note for you, and nobody else sees it.
3. Choose **Create link**.
4. Choose **Copy link** and send it to that person. This is the only time the link is shown.

The list below now has the name of the person, with **Not opened yet** until they use the link. After that it says when they last opened the app.

The person's device remembers the access for a year. On another device, or after that time, they open the same link again.

> [!NOTE]
> A link opens the app for whoever has it. Make one for each person, so that you can take back one without touching the others.

### Take a link back

Press the bin beside the name and confirm with **Delete**. From then on, that link only shows a message that says to ask for a new one.

If you change the app to **Members only**, all the links stop. They work again if you go back to **Personal links**.

## What each person can do

| In the app | Members | Everybody else |
|---|---|---|
| See the pages and use the filters | Yes | Yes |
| Fill in a form or press a button | Yes | Yes |
| Change the rows of a table | If the block allows it | No |
| Change the app itself | **Owner**, **Admin** and **Editor** | No |

People who are not members reach only what the app shows. They do not see your other tables, your workflows or the rest of the workspace.

A form saves what they write, and a button really runs its workflow. In an app that is open to anyone, put only the ones you would let a stranger use. Each visitor can send forms and press buttons up to 20 times a minute.

## An address of its own

The address of an app is the one of your server, followed by a long code. For one that people remember, such as `quotes.example.com`, you need a domain: a name on the internet, which you rent from a company that sells them.

1. Open **Infrastructure**, then **Domains**.
2. Choose **New domain**, and write the address in **Domain**.
3. In **Goes to**, pick the app.
4. Choose **Review changes**, then **Create**. The domain shows in the list, with the name of the app.

The domain also has to point to your server. [Addresses and HTTPS](domains.md) explains that part, which is done once in the place where you rented it.

To put the app beside a site you already have, such as `example.com/quotes`, choose **Add a path** in the domain of that site instead.

The new address does not change who can open the app. Members sign in on the page of the app itself. **App settings** now shows both addresses, and each personal link you make from then on leads to the new one. The links you sent before keep working.

When the app is open to anyone, programs that show a preview of a link, such as a chat, use its name and its **Description**. You write both in **App settings**.

## Put it on a phone

An app can stay on the home screen of a phone, beside the others. Open its address in the browser of the phone, or the personal link, then open the browser's menu and choose to add the page to the home screen. The icon opens this app, with its name, in a window of its own.

The icon is a capybara until you choose another: in **App settings**, press the button beside **Icon** and pick or upload a picture. A square one looks best. Choose it before people put the app on their phones, because one that is already there may stay as it was. The same picture shows in the browser's tab and, in a site to read, beside its name.

## When somebody cannot open it

| What they see | What to do |
|---|---|
| A page to sign in | The app is for members. Invite the person, or choose **Personal links** |
| **This app opens with a personal link** | They opened the address without the link, or you took the link back. Send a new one |
| **App not found** | They have an account, but are not in your workspace. Invite them to it |

## For technical people

The same choices, from a terminal:

```bash
capi app access quotes restricted
capi app link create quotes --for "Bruno Reis"
capi app link list quotes
```

An app cannot be shown inside a page of another site. To use the data in your own site or program, read the table through [the REST API](api.md).
