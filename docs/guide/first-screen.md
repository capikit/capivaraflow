# Your first screen

You will make a screen where your team sees the quotes that customers asked for, and marks the ones already answered. In capivaraflow, a screen like this is called an app.

It uses the form and the table made in [Your first automation](first-automation.md). If you do not have them yet, start there: it is the form that fills the list.

## Ask for it

This is the request. Copy it, or write it in your own words.

```text
Make a screen for my team with the quotes: how many arrived this week, the list, and a switch to mark the ones already answered.
```

1. Open **Apps** in the menu.
2. Press the round button at the bottom right. The conversation with the assistant opens.
3. Put the request in the box, and press the arrow to send it.
4. Read the last message. It has the address of the app, and the app is now in the list of the page.

The assistant finds the table by itself, puts the page together and checks that each part shows something. To have the switch, the table needs a column that says yes or no. The assistant can add it by changing the workflow of the form. When its message says that the workflow changed, open the workflow and press **Publish changes**.

## Use it

On the page **Apps**, press **Open app**, the square with an arrow. The app opens in a page of its own, without the menu around it.

![The screen of the quotes as the team sees it: a number, the list and a switch in each row](../../internal/ui/web/static/guide/en/app.webp)

- The number counts the quotes of the period.
- Each row of the list is one answer of the form.
- The switch marks a quote as answered. It is saved as soon as you press it, for the whole team. On a phone it stays at the right, and the other columns slide beside it.

A box at the top may say which period you see. It rules the number and the list together: choose **This week**, which begins on Monday, or **All time** to see the old ones too.

The page looks for new quotes by itself, normally every minute. To look now, press **Refresh**, the two arrows at the top.

## Change it

Open the app with **Edit**, press the round button and say what you want different. The assistant knows which app is on the screen, so you can write "take out the phone", "put the newest first" or "add a chart of the quotes of each day".

You can also change it with your own hands:

1. On the page **Apps**, press **Edit** beside the name of the app.
2. Press the part you want to change. Its settings open at the side, or below on a phone.
3. Change the title, the columns or the order. The page changes in front of you.
4. To put something new in, press **Add** and choose: a number, a chart, a text, a form, a button.
5. Press **Open app** to see it as your team does.

![The editor of the app: the page in the middle and the settings of the chosen part at the side](../../internal/ui/web/static/guide/en/app-editor.webp)

> [!NOTE]
> An app has no draft. What you change is saved as you go, and people see it the next time they open the page. **Undo**, at the top, takes back the last change, and [**Versions**](apps.md#go-back-to-a-version) has the ones of other days.

## Choose who can open it

A new app is only for the people of your workspace. To see or change this, open the app with **Edit**, press **App settings**, the sliders at the top, and go down to **Who can open it**.

| Choice | Who gets in |
|---|---|
| **Members only** | People of the workspace, signed in with their account |
| **Personal links** | Those people, and each person you make a link for. That person needs no account, and you can take the link back |
| **Anyone with the link** | Everybody who has the address, without signing in |

![The settings of the app, with the choice of who can open it](../../internal/ui/web/static/guide/en/share.webp)

> [!WARNING]
> This list has names and phone numbers of customers. Keep it in **Members only**: with **Anyone with the link**, strangers can read it.

For your team to use it, [invite them](invite-people.md) to the workspace. Then send them the address of the app, which is in the same settings, under **Address**. [Share an app](share-an-app.md) explains the other choices, and how to have an address of your own.

## When something is not right

- The list is empty: the period you chose has no quotes, or the workflow of the form is not published yet.
- The switch shows only as a mark and does not move: ask the assistant to let your team change that column.
- Somebody cannot open it: they need an account, and a place in the same workspace.

## What to do now

Try one of the [ideas](ideas.md). [Build a screen](apps.md) shows all that an app can have, and [Tables](tables.md) how to bring in a spreadsheet you already use.
