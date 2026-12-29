# When something goes wrong

Find here what you see on the screen, what it means and what to do. The messages written `like this` come from another service or from inside the server, so they are in English whatever your language is.

## Ask the assistant first

Open the page with the problem, choose the round button at the bottom right and write what you see, such as "why did this run fail?". The [assistant](assistant.md) knows which page is open, reads the error and can correct the workflow. The rest of this page is for finding out by yourself.

## I cannot sign in, or the page does not load

| What you see | What to do |
|---|---|
| **Wrong e-mail or password** | Check the e-mail too. If you forgot the password, ask an administrator of the server for a new one |
| **Too many sign-in attempts; wait a minute and try again** | Wait a minute. Your account is not blocked |
| **This account was disabled; ask an administrator of this server** | Somebody switched the account off. An administrator can switch it on again |
| **This invite is no longer valid** | It was used, or its time ended. Ask for another link |
| **The server did not answer. Check your connection and try again.** | If other sites open, the server is off or restarting. Wait a minute, and then tell its administrator |
| **This page could not load** | capivaraflow was probably updated a moment ago. Load the page again |
| You are in, but your things are not there | You may be in another workspace, or looking at one project only. Check both names at the top right |

## The assistant does not answer, or stopped

First see whether it is waiting for you. A question mark on the round button means that a question or a request in the conversation needs your answer.

| What you see | What to do |
|---|---|
| **Connect an AI to talk to the assistant** | The workspace has no AI model yet. Its owner adds one: see [AI models](models.md) |
| **The provider refused the API key. Check the key in Settings > Workspace > AI providers.** | The key is wrong or was canceled. Make another at the company of the model and put it there |
| **The provider's rate limit was reached and waiting did not help. Try again in a few minutes.** | Free plans accept few messages a minute or a day. Wait, or choose another model below the message box |
| It stopped before the end | [Write "go on"](assistant.md#when-it-does-not-finish). One message can take many actions, but not without end |

The other messages are in [AI models](models.md#when-it-does-not-answer). Your published workflows go on without the assistant, except the ones with a step that uses AI.

## My workflow did not run

Look for it in **History**. If it is there, even in red, it did start: go to the next section. If not, open the workflow and look for one of these:

- A line at the top says **This workflow only runs on its own once published. Until then, only test runs happen.** Choose **Publish** beside it.
- The line says **Published but switched off: nothing starts it.** Choose **Switch on**.
- The button at the top says **Publish changes**. What runs is still the version from before your last changes. Choose the button.
- The hour is not the one you think. A schedule follows the clock of the server, unless **Timezone** in its first step names a place, such as `America/New_York`.
- The server was off at that hour. [What was missed](triggers.md#what-happens-when-the-server-was-off) is not done later.
- It failed three times in a row. From then on a schedule waits longer between tries, one hour at most, until a run works.

When a form shows **Form not found**, its workflow was never published, or is switched off.

When the run is green but nothing happened, open it. A step works only when it receives something: if a search found no rows, the steps after it had nothing to do.

## A run failed

Open **History**, choose the run and open the step that shows **Failed**. The message is in **Output**, and what the step received is in **Input**. [Find out why it failed](runs.md#find-out-why-it-failed) shows this one step at a time.

| The message has | What it means | What to do |
|---|---|---|
| `connection refused` or `i/o timeout` | Nothing answers at that address | Check the address and the number after the colon. See whether the other program is on |
| `context deadline exceeded` | The service took more than a minute to answer | In the step, open **Advanced** and raise **Timeout (seconds)** |
| `no such host` | No computer has that name | Look for a typing mistake in the address |
| `private addresses are refused` | The step tried to reach a machine of the internal network | An administrator can [allow it](configure.md#what-may-connect-to-your-network) |
| `invalid URL ""` | The address was empty in this run | See which value should fill it, in **Input** |
| `HTTP 401` | The service did not accept the key or password | Make a new key there and [change it in the connection](connections.md#change-a-password) |
| `HTTP 403` | The service knows the account, but does not allow this | See what the account or its plan may do |
| `HTTP 404` | There is nothing at that address | Check the address, and any number or code that is part of it |
| `HTTP 429` | Too many requests in a short time | Wait, or ask the service less often |
| `HTTP 500`, or another that starts with 5 | The service has a problem of its own | Try again later |
| `Cannot read property 'total' of undefined` | A value the step counted on did not come | See in **Input** what came, and use a name that is there |
| `phone is not defined` | A name was written without saying where it comes from | Write `{{ $json.phone }}`, or [pick the value with the mouse](data.md#pick-a-value-with-the-mouse) |
| `execution timed out` | The run took more than 30 minutes | Divide the work, or handle less at a time |
| `interrupted: the server stopped` | The server was updated or restarted in the middle of the work | Run it again |
| `the server stopped while this step was running` | The server stopped in the middle of a step that changes something, and nobody knows whether it did | Look in the other service. If it was not done, run the workflow again |

After you correct it, choose **Test run**, then **Publish changes**. For a service that fails now and then, a step can [try again by itself](runs.md#decide-what-happens-after-an-error). You can also [be told](runs.md#be-told-when-something-fails) each time something fails.

## An e-mail or a message did not arrive

If the run is green, the service accepted the message. Look in the spam folder, and check the address in the step.

If the run is red, the message in **Output** tells why:

| The message has | What to do |
|---|---|
| `535`, or a text about user name and password | The mail service refused the password. Many ask for an app password, a separate one for programs: see [Connect your e-mail](connections.md#connect-your-e-mail) |
| `select an e-mail connection for this step` | The step has no connection. Open it and choose one in **Connection** |
| `no recipients` | **To** was empty in this run. See which value should fill it |
| `connection refused` or `i/o timeout` | The address or the port of the connection is wrong, or the company of your server blocks e-mail. Ask them |

## My screen shows nothing

| What you see | What to do |
|---|---|
| **No rows yet** | The table is empty, or the period and the filters at the top hide the rows. Choose **All time** |
| **Choose a table in the block settings** | That part of the page has no table. Open the app with **Edit**, choose the part and its table |
| **Saved. This list only shows rows that meet its conditions, so the row is not listed here.** | Nothing was lost. The list shows only some rows |

When the app asks to sign in, or says **App not found**, the person has no permission to open it. [Share an app](share-an-app.md#when-somebody-cannot-open-it) says what to do in each case.

## My address does not open

Open **Infrastructure**, then **Domains**, and choose the address. **The path to it** follows a visitor from the address to the program, marks where the path breaks and offers what solves it.

| What the browser shows | What to do |
|---|---|
| The address does not exist | It does not lead to your server yet. Correct it at the company where you bought the name. The change can take from minutes to a day |
| The connection is not safe | The certificate, which proves that the address is yours, is not ready. It takes a minute or two. If it stays so, see what **HTTPS** says in **The path to it** |
| `The program behind this address is not answering`, or the number 502 | The address is right and the program behind it stopped. See the next section |
| `Forbidden` | A [firewall](firewall.md) does not let you in |
| Nothing, until the browser gives up | The server is off, or the company of the server closes the ports 80 and 443 |

[Addresses and HTTPS](domains.md) has the details.

## A program keeps restarting

Open **Infrastructure**, then **Containers**, and choose the program. The page names the cause when the server can see one, with a button for what solves it. Below are **The last lines it wrote**.

| What you see | What to do |
|---|---|
| **The program keeps ending** | Read the last lines. Often a setting or a password is missing |
| **It needs more memory than its limit** | Give it more memory |
| **A volume is full** | Give it more room, or delete files from it |
| **The image could not be used** | The name of the image is wrong, or it is private and needs a login |
| **A secret or config is missing** | Create it with the name the program asks for |
| **Updating**, for a long time | The new version does not start. The one from before goes on working, and the page says what is wrong with the new one |
| **Went back to an earlier version** | The new version did not start. The one from before is working |

[Run a program](containers.md#when-it-does-not-work) goes further.

## The server is slow or full

- Many workflows start at the same hour. The server does 8 runs at a time, and the others wait as **Queued**. Spread them over different minutes.
- One program takes everything. **Infrastructure** → **Running now** shows the processor and the memory each one uses.
- The disk is full. Administrators see how much room is left in **Settings** → **Server** → **Backups**. Backups, images and the files of programs take most of it, so keep fewer backups there.

Runs older than 30 days are deleted by themselves. So are the images that nothing uses, when the disk is almost full.

## Tell somebody about it

Say what you did, what you expected and what happened, with the exact message and the time. Add the version, which administrators see in **Settings** → **Server** → **Updates**. Leave out passwords, keys and private links.

## For technical people

```bash
capi workflow execution --failed
capi container show shop
capi container logs shop --tail 50
capi infra events --warnings
capi infra top
```

On the server itself, `sudo capi local status` says whether it runs and answers, and `sudo capi local logs` shows what it wrote.
