# Workspaces and projects

A workspace keeps the work of one client, company or team apart from everything else. Inside it, projects and folders put related things together. This page helps you choose between them, and shows how to create, change and move things.

## What each one is for

| | Workspace | Project | Folder |
|---|---|---|---|
| What it does | Separates | Groups | Tidies up a project |
| What it holds | Everything, people and passwords included | Workflows, tables, apps, rooms and programs | Workflows and tables |
| Who sees it | Only its members | Every member of the workspace | Every member of the workspace |

Nothing passes from one workspace to another. A workflow cannot read a table or use a connection of another workspace, and people see only the workspaces they belong to.

A project does not hide anything. It is a way to find things, and to look at one subject at a time.

## Which one to use

- You automate for three clients: make one workspace for each. Their data, passwords and people stay apart, and you can invite a client to theirs only.
- An office has sales, finance and reception, and everybody may see everything: one workspace is enough, with a project for each department.
- One department has data the others must not see, such as salaries: give it a workspace of its own.
- You want a place to try things: make a project called Tests in the workspace you already have.

When in doubt, start with a project. Moving things between projects takes seconds, and no button moves them to another workspace.

## Go from one workspace to another

The name of the workspace is at the top right. When you belong to more than one, it is also a menu: choose another name there. Everything on the screen changes with it: workflows, tables, apps, connections and people.

Your browser remembers the choice, so you come back to the same workspace next time.

## Create another workspace

Every new account starts with a workspace of its own, which has one project, `General`.

There is no button to create a second one. It takes one command in a terminal, shown [at the end of this page](#for-technical-people). Whoever runs it becomes the owner of the new workspace, and can then [invite people](invite-people.md) to it.

> [!NOTE]
> A workspace cannot be renamed or deleted. Choose a name that will still be right later, such as the name of the client.

## Create a project

1. Open **Automations** and go to **Projects**, at the end of the page.
2. Choose **New project**.
3. Write a name and, if it helps, a description. Then choose **Create**.

The project opens, empty. Use **New workflow** to start something in it.

To look at one project only, open **All projects** at the top right and choose the project. A phone shows only its icon, beside the name of the workspace. The pages **Automations**, **Data**, **Apps**, **Infrastructure** and **Rooms** then show only what is in it, and what you create goes into it. **No project** shows what belongs to none.

## Move something to another project

1. Find the workflow, the table or the app, and open its "…" menu.
2. Choose **Move to…**.
3. Choose the project. For a workflow or a table, you can also choose a folder.
4. Choose **Move**.

Names stay the same, so whatever uses the thing you moved keeps working. For a program on the **Infrastructure** page, choose **Edit** and change **Project**.

## Keep a project tidy with folders

Open the project and choose **New folder**. Open the folder to create a workflow inside it, or use **Move to…** to bring one in. A folder can have other folders inside.

To change the name of a folder or remove it, open it and use the "…" menu: **Rename folder** or **Delete folder**. Only an empty folder can be deleted, so nothing is lost by accident.

## Rename or delete a project

Open the project and use the "…" menu: **Edit project** changes the name and the description, and **Delete project** removes it.

capivaraflow deletes a project only when nothing is left in it. Otherwise a message says what to move or delete first, such as "move or delete its workflows first". The last project of a workspace always stays.

## See who did what

Open **History**, then **Activity**. The list says who created, changed, ran or published each thing, newest first. Only the owner and the admins of the workspace see it. **Export CSV** saves the last 1,000 lines for a spreadsheet.

Each project also has an **Activity** tab about that project, which every member can read.

## The System workspace

Administrators of the server see one more name in the list, **System**. It belongs to capivaraflow itself. Its domains decide the address where the panel opens, and what is created there serves the whole server.

It has no members to invite, and nobody else sees it. Do your everyday work in another workspace.

## For technical people

Create a workspace and work in it, without signing in again:

```bash
capi workspace create "Harbor Coffee"
capi use "Harbor Coffee"
capi status
```

`capi status` lists every server and workspace you can act on, with `*` on the current one. To act on another workspace in one command only, add `--workspace "Harbor Coffee"`. In a script, set the variable `CAPIVARAFLOW_WORKSPACE`. Both take a name or an id.

To take a workflow to another workspace, save it as a file and apply it there:

```bash
capi use "My workspace"
capi export "Quote requests" -o quotes.yaml
capi use "Harbor Coffee"
capi apply -f quotes.yaml
```

The file names the connections and never holds their passwords, so create them in the other workspace with the same names. See [The capi command](cli.md) and [Files instead of clicks](yaml.md).
