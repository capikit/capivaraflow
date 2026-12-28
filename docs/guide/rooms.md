# Agent rooms

A room is a conversation where people of your team and several AI agents take part together. This page shows how to make one, decide who answers, and give an agent a task that waits for your approval.

## When a room helps

Use a room to hear different opinions before you decide. Each agent has a name, a model and an instruction that says how it should look at the subject. Harbor Coffee wants to open on Sundays, for example, and asks three agents: one answers as a customer, one looks at the numbers, one looks for what can go wrong.

To build a workflow or to ask one question, the [assistant](assistant.md) is quicker.

Agents know only what is written in the room and what their model already knows. They do not see your tables, your files or the internet, so give them the facts in the message.

## Make a room

Before the first one, the workspace needs at least one AI model. [AI models](models.md) shows how to add it, and which ones are free.

1. Open **Rooms** and choose **New room**.
2. Write a name and choose **Create**. The room opens with its settings.
3. Choose **Add agent** and write its **Name**. It is one word, because people will call the agent by it.
4. Choose a **Model** and write the **Instruction**.
5. Choose **Add**, and do the same for each agent. A room holds up to 8.
6. Close the settings and write your question.

Short instructions with one point of view work best:

| Name | Instruction |
|---|---|
| Customer | Look at each idea as somebody who buys coffee here every morning. Say what you would like and what would annoy you. |
| Numbers | Look at cost and income only. Ask for the figures that are missing. |
| Doubt | Look for what can go wrong. Give the two worst risks, in three sentences. |

Agents can use different models. To change them later, choose **Agents** at the top of the room.

## Who takes part

Every member of the workspace can read all its rooms. Those with the role **Editor** or higher can also write. There is no invitation to a room, and nobody is told that there is a new message. Writing `@Ana` marks the name of a person, and that is all.

## Who answers

| You write | Who answers |
|---|---|
| A message with no name | Every agent, once |
| `@Numbers how much would it cost?` | Only that agent |
| `@Numbers @Doubt is it worth it?` | These two, in that order |
| `@all what did we forget?` | Every agent |
| `@Ana can you check this?` | Nobody, when Ana is a person |

Names at the start of the message call agents. A second name later in the text only points at somebody. To answer one agent, use **Reply to** on its message: only that agent replies.

When several people talk in the room, open the settings and change **A message without @ is answered by** to **Nobody**. Agents then speak only when they are called.

Agents that answer the same message do not see each other's answers. To make them react, choose **Comment on proposals**: each one comments once on what the others said. What an agent writes never makes another agent speak, so a conversation does not go on without you.

**Stop** ends a round and keeps the answers already given. **Retry** asks again for an answer that failed.

## Keep what was decided

Choose **Mark as decision** on a message. It shows in **Decisions**, and every agent receives it from then on, however long the conversation gets. **Unmark decision** takes it out.

## Give an agent a task

In a conversation, agents only write. To have one change a workflow, give it a task:

1. On the message with the idea, choose **Assign task**. On a computer, the button shows when the mouse is over the message.
2. Choose the agent in **Assignee**.
3. In **Scope**, write exactly what has to be done. This text is all the agent receives, not the conversation.
4. Choose the **Workflow** it should work on.
5. Choose **Confirm task**. The agent starts, and each change it wants to make shows in the room.
6. Read each change and choose **Approve** or **Reject**. Nothing changes before that.

At the end, a **Task result** says what was done. Only the person who made the room and the admins of the workspace can start and approve tasks. Others see **Propose task**, and what they propose waits in **Tasks** for one of them.

Writing "approved" in the conversation approves nothing. Only the buttons do. A task without a workflow is only a note of who does what: nothing runs.

## The room of a workflow

Each workflow can have a room of its own. Open the workflow, choose **Room** at the top of the conversation with the assistant, then **Open the room**. There the agents can work on that workflow when you ask them, and every change still waits for approval. The room also shows in **Rooms**.

## What it costs and where the words go

Each answer is one use of an AI model. A message to four agents is four answers, and each one carries the recent conversation, so long rooms cost more. Above each answer of an agent, the room shows how many tokens it used: pieces of words, which AI companies charge by. The amount in money is in your account at the company of the model.

To spend less, call one agent by name, start a new room for a new subject, or choose a free model or one that runs on a machine of yours.

Before the first answer, the room lists the AI services that will receive its messages, instructions and decisions. They get nothing until somebody chooses **I agree, continue**. If you add an agent of another service, the room asks again.

## Delete a room

In the "…" menu of the room, choose **Delete room**. Its messages, decisions and tasks go with it, and they cannot be brought back. The person who made the room and the admins can do it.

## For technical people

```bash
capi room create Sundays --agent Customer=Groq --agent Numbers=Claude
capi room say Sundays "@Numbers how much would it cost to open on Sundays?" --accept-providers
capi room log Sundays --last 10
```

`--agent` takes the name of an AI provider of the workspace and, after a colon, the model. A message holds up to 20,000 characters, an instruction 2,000 and the scope of a task 8,000. A round of answers ends after 30 minutes at most. See [The capi command](cli.md).
