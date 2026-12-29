# Frontend

SvelteKit SPA in [`internal/ui/web`](../internal/ui/web), built with adapter-static and
embedded into the binary by `internal/ui`. Stack:
- Svelte 5 (runes);
- Tailwind CSS v4;
- shadcn-svelte (`src/lib/components/ui`, generated, keep them as upstream);
- @xyflow/svelte for the canvas;
- mode-watcher for light/dark;
- svelte-sonner for toasts;
- @lucide/svelte for icons;
- simple-icons (CC0) for the logos of the products integration steps talk to, imported
  one by one in `lib/brands.ts` for the built-in steps only (Slack's is from Ionicons,
  MIT); a module brings its own logo ([modules.md](modules.md#logo));
- the logos of AI providers and coding tools (Claude, OpenAI, Codex, Antigravity,
  NVIDIA, Groq, Gemini, Cerebras, OpenRouter, Ollama, OpenCode) from lobe-icons (MIT, LobeHub), copied into `lib/ai-brands.ts`
  by provider kind and drawn by `ProviderIcon`: agents in rooms, the model picker, the
  assistant's model button and the providers list. A kind without a logo (an
  OpenAI-compatible server) shows a generic icon.

## Layout

```
src/
  app.html                 the page background before CSS; mode-watcher sets .dark before paint
  routes/
    +layout.svelte         ModeWatcher (dark unless the person chose light), page cross-fade
    layout.css             fonts, identity tokens (light/dark, layer colours), canvas styles,
                           page-frame / page-title: the one frame and title every main page uses
    Logo.svelte            the brand mark: the mascot's head (brand/)
    AuthShell.svelte       login/setup frame; the mascot waves from a night-blue panel
    login/, setup/
    (app)/+layout.svelte   the top bar (mark, project, workspace, account) and, below it, the
                           rail: narrow (icons) or wide (names), chosen with its Collapse
                           button and kept per browser; only the width animates, icons keep a
                           fixed inset. Tooltips say what each section is for (nav.*.d). The
                           avatar in the top bar opens the account menu: the Settings tabs
                           (my account, workspace, and for administrators the server; each says
                           on top who it concerns, the same split as capi workspace and capi admin),
                           the theme (the only switch for it outside Settings), language, the
                           tour, sign out. Phones: top bar and bottom bar. The editors render full screen
    (app)/+page.svelte     home: "describe an automation" box (several lines; Enter sends on a keyboard, makes a new line on a touch screen), the list with "New workflow", projects with "New project"
    (app)/project/[id]/    project explorer: folder tree, breadcrumb, subfolders, workflow cards (?folder=), Activity tab (?tab=activity)
    (app)/workflow/[id]/   the editor (header breadcrumb: project / folders / workflow)
    (app)/data/            Data: tables grouped by project, then folder ("No project" last), of the project chosen in the sidebar, rows of the chosen table (?table=)
    (app)/infra/           Infrastructure overview: a card per kind (counts and states), what failed first (an old ?tab= goes to /infra/<kind>)
    (app)/infra/[kind]/    Infrastructure: one list per kind from GET /infra/kinds, plus what runs now
    (app)/infra/[kind]/[name]/  one resource: its state, the path to it with the cause and a button for what solves it (a container or a domain), its copies, its fields by section, a domain's requests, events, versions (with going back) and its YAML; the same actions as its row
    (app)/apps/            Apps: the list; apps/[slug]/edit is the app editor
    (app)/rooms/           Rooms: the list; rooms/[id] is one room
    (app)/executions/ (shown as "History"), credentials/ (shown as "Connections"),
    (app)/settings/[[tab]]/
    apps/[slug]/[[page]]/  an app as visitors see it, outside the panel
    form/, form-test/      hosted forms (trigger.form) and their test address
    approval/[exec]/[token]/ the page that answers an approval step
    invite/[token]/        the page an invited person opens
    oauth-consent/, cli-login/   allowing an agent (MCP sign-in) and a `capi login` from the browser
    legal/                 terms and privacy
  lib/
    api.ts                 fetch wrapper (adds X-Requested-With, handles errors)
    session.svelte.ts      current user, workspaces, node types, permissions (can())
    i18n/                  dict.ts (en, pt-BR, es) and t(), relTime(), duration()
    node-meta.ts           icon and category colour per node
    brands.ts              the product logos steps may show (NodeType.brand / brandBy), one simple-icons import each
    ai-brands.ts           the AI providers' logos by provider kind (ProviderIcon)
    components/StepIcon.svelte  a step's mark: its module's logo (always an `<img>`), else a brand logo we carry, else its Lucide icon
    editor/                editor state and components
    assistant/             the assistant dock and one conversation's state (see Assistant dock)
    rooms/, chat/          rooms; what the assistant and rooms share (following the newest message)
    apps/, infra/, data/   the Apps, Infrastructure and Data pages' components
    components/            shared components (OptionSelect, Tip, PageHeader, SchedulePicker…); ui/ is shadcn-svelte
    ask/                   confirmAction and askText dialogs
    workspace/             WorkflowCard, NameDialog, MoveDialog (workflows and tables; projectOnly for apps and infrastructure), PlacePicker (project and folder selects), WorkflowPicker, folder helpers,
                           scope.svelte.ts + ProjectScope (the project the panel shows) and ProjectHeading
                           MembersPanel, WorkspaceName and DeleteWorkspace (Settings > Workspace); workspaces.ts: making one, and what the panel shows once one is gone (the frame says so when a person is in none)
    audit/                 ActivityLog: audit timeline of a project or the workspace (the Activity tab of the History page, routes/(app)/executions), filters, CSV export
```

## The project selector

In the top bar, on every screen size (on a narrow phone only its icon shows),
`ProjectScope` chooses what the panel shows: every project, one project, or the
items in no project. `lib/workspace/scope.svelte.ts` keeps the choice per workspace in
the browser (`capivaraflow.project.<workspace>`) and the workspace's projects with their
counts. Data, Apps, Rooms and Infrastructure carry it in the address as `?project=ID|none`: a
link with it chooses it, and changing the choice rewrites the address. Automations shows
the chosen project's card and workflows (workflows always have a project, so "No
project" shows none); Data, Apps, Rooms and every Infrastructure tab show only the chosen
project's items ("Running now" shows what runs in the whole workspace), and "All projects"
groups them by project (`byProject`, "No project" last; Infrastructure has a column for it). What is created goes into the chosen project. Opening a project's page chooses
it. Apps move with "Move to…" (`MoveDialog` with `projectOnly`: a `POST …/move`);
an infrastructure resource moves by changing its `project:` in its YAML dialog.

## Assistant dock

`lib/assistant/AssistantDock.svelte` wraps every signed-in screen, the editors included
(`(app)/+layout.svelte`): a round button at the bottom right (above the bottom bar on a
phone; pages keep `pb-24` so their end scrolls clear of it) opens the assistant; the
rooms are the switch at the top of the panel. On a computer the panel slides in from the
right over the screen, like a sheet, but without a dimmed backdrop: the screen under it
shows what the assistant changes. Its left edge resizes it (drag,
or the arrow keys on the focused separator; `capivaraflow.dock.width`), and whether it is
open is kept (`capivaraflow.dock.open`). On a phone it covers the screen and slides up. It
closes with its X, Esc or a click outside it (on the app's own page: menus and dialogs the
panel opens are portals outside the app's root, so clicks there keep it open); the slide is skipped when the system asks for less motion. While
the assistant works with the panel closed, the button shows a dot; when it waits for an
answer (a question, an approval), a question mark instead (`dock.waiting`).

`lib/assistant/dock.svelte.ts` holds the state. The conversation shown is the open
workflow's (the editor lends `Editor.chat` with `dock.useEditor`) or the person's
workspace assistant conversation (`/assistant`, kept live from `/assistant/events`;
`pageContext()` sends the screen with each message). `lib/assistant/chat.svelte.ts` is one
conversation (messages, streaming, Stop, the model chosen); the editor and the dock share
it. Messages stay in the order they were written, whichever arrives first (`order.ts`),
and each call of the assistant says what it did and to what, by the name the person knows
(`toolline.ts`). While it looks over its work before ending, the panel says so
(`agent.checking`). The Rooms view is the workflow's room in an editor (`WorkflowRoom`) and the
workspace's rooms elsewhere (`DockRooms`: pick one, back to the list, open it in Rooms).
`onAssistantChange(fn)` lets a screen load again when the workspace assistant saves a
workflow, an app, a table or infrastructure (automations, a project, history, apps, app
editor, data, infrastructure use it; the app editor keeps changes not yet saved and says
so). An approval asked there names the workflow it is about, and every approval of a
change lists the steps it adds, changes and takes out (`InteractionCard.svelte`). The canvas' zoom buttons sit at the
bottom left, clear of the button. The tour (`Welcome.svelte`) has a step for the dock and
lights the real button up (`dock.spotlight`) while it shows.

## Rooms

`routes/(app)/rooms` lists the workspace's rooms (by project) and opens one.
`lib/rooms/room.svelte.ts` keeps a room live from its event stream (messages,
streamed text by message, tasks, approvals). `RoomMessageItem` shows the author (a
person, or `@Agent` with model and state), the quoted message and the actions (Reply
to, Mark as decision, Assign task, Retry, also on right-click); `RoomComposer` suggests
agents, people and `@all` after `@` (Popover + Command driven from the textarea's
keys); `ParticipantsDialog` edits the agents with the shared `ModelPicker` (also used by
the assistant panel); `TaskDialog` assigns a task. On phones the decisions and tasks
strips start closed.

## Phones and small screens

The app works on phones (checked at 390 px, iPhone 13, and 412 px, Android):

- below `md` (768 px) the main sections move from the rail to a bottom tab bar that
  respects the safe area (`viewport-fit=cover` + `env(safe-area-inset-bottom)`);
- the editor shows one pane at a time: the steps or the canvas, switched from a bottom
  bar (`IsMobile` hook; the assistant is the dock's button, as on every screen, and
  covers the screen when open); an empty workflow shows its starter (describe it,
  or add the first step) in the Steps view too; a step's settings cover the whole screen,
  with Parameters, Settings, Input and Output as tabs in one row, each with the whole
  height (`NodeInspector`; the split between settings and data is for wider screens);
- nothing slides in from the right as a `Sheet`: logs, terminals, files, the editor's
  resources, a room's participants and an app's settings open in a centered `Dialog`
  (full screen on phones: `max-sm:h-dvh max-sm:max-h-dvh max-sm:max-w-none
  max-sm:rounded-none`). A `Sheet` from the left is kept only for menus (the phone's
  sidebar, an app editor's layers);
- the editor's top bar says what each control does in words (Saved, Step, Test,
  Active/Inactive, Publish) and never overflows: the name shrinks, labels drop to icons
  on narrow screens, and what is used less (undo/redo below `xl`, check run, settings)
  lives in its "More" menu;
- tables become card lists below `sm` (or hide secondary columns with
  `hidden sm:table-cell`); nothing may scroll the page sideways (`overflow-x: clip` on
  `html`/`body`), wide content scrolls inside its own box;
- grid/flex children that hold code or long text need `min-w-0` (or
  `grid-cols-[minmax(0,1fr)]`), or they grow to their longest line;
- it behaves like an app: no page zoom (viewport `maximum-scale=1`, `touch-action:
  pan-x pan-y`, Safari `gesturestart` cancelled in `hooks.client.ts`) while the canvas
  keeps its own pinch zoom; fields use 16 px text on touch screens so iOS does not zoom
  in on focus; `manifest.webmanifest` and `apple-touch-icon.png` let people add it to
  the home screen.

Check new screens at 390 px wide as well as on desktop.

### Assistant text

The agent batches streamed text into one `agent.delta` event every 40 ms (the event bus
drops events for slow listeners). `StreamingText.svelte` reveals text gradually at a
pace that follows the backlog, so providers that send whole answers (Codex CLI) also
read like a live chat; a message that arrives while the page is open keeps revealing
from where the stream was. Message styles live in `layout.css` (`.prose-agent`).

### Dialogs and touch

While a dialog or sheet is open the page behind it must not move. The dialog library
hides the body's overflow, which is not enough on an iPhone: Safari hands a finger's
drag to the page (or to the canvas behind) when it starts on a part of the dialog that
does not scroll, or when a list inside is already at its end. `lib/touch-lock.ts`,
installed once in `hooks.client.ts`, cancels such a drag: while the page is locked, a
drag goes through only when an element under the finger can still scroll that way
(inputs, editable text and sliders keep their own drags). Command lists also stop
their scroll at their ends (`overscroll-contain`). `e2e/phone-touch.spec.ts` drags a
finger with real touch events.

A finger needs 40 px. The shared controls see to it on a touch screen, so a screen gets
it by using them: fields, selects, tabs, toggles and the items of menus and lists are at
least that high (`pointer-coarse:min-h-10`), and buttons and menu triggers, which keep
their size in a toolbar, also answer in the space around them (`touch-area`, a utility in
`layout.css`), as do checkboxes, switches and the links of a breadcrumb. A raw `<button>`
or a link in a list takes `touch-area relative`; a link inside a sentence needs nothing.
`e2e/phone-targets.spec.ts` goes through the main screens on a phone and measures every
control: add a new screen to it.

### Following the newest message

The assistant's panel and the rooms share `lib/chat/stick-to-bottom.svelte.ts`: a
conversation opens at its newest message and follows it while text arrives and blocks
grow (a `ResizeObserver` and a `MutationObserver` on the list, so late rendering is
followed too). Any move up, however small, stops the following at once (a finger on the list holds it
still, since placing the list would win over the finger) and shows `ScrollToBottom.svelte`,
a round button over the list that goes back down; sending a message goes back down as
well. Browser tests: `e2e/chat.spec.ts`, and `e2e/chat-scroll.spec.ts` with an answer
being written.

## While the assistant works

The canvas stays in view: steps appear as the assistant adds them. Editing waits
(`Canvas.svelte` takes `editable` as "may edit and the assistant is idle") and a pill at
the top of the canvas says so. Nothing covers the flow.

## Motion

Nothing snaps: what opens, closes or takes the place of something else moves there in
220 to 380 ms, and only as an answer to what the person did. The timings are CSS
variables in `layout.css` (`--motion-fast`, `--motion`, `--motion-ease`) and the same
numbers in `lib/motion.ts`. What is already covered, so new screens get it for free:

- pages cross-fade on navigation (`pageFade` in the root layout, View Transitions);
- shadcn dialogs, sheets, menus and popovers animate on their own; tab contents and
  collapsibles do through `layout.css`; colours of anything pressable ease in;
- a strip or form that opens pushing the page uses `transition:reveal`; something that
  shows in place uses `in:show`; content swapped by an `{#if}` takes the `appear` class;
- a resizable pane opened by a button glides: put `pane-glide` (`layout.css`) on its
  group while it moves, never while it is dragged.

`prefers-reduced-motion` switches all of it off. Do not add entrance animations to
whole lists or decorative loops.

## Editor

`editor/editor.svelte.ts` holds the editor state (`ed`): workflow, graph, selection,
open node, running execution, agent conversation, SSE handling. Changes go through
patches to the API; moves are batched.

| Region | Component |
|---|---|
| Header | name, status badge, saving (`SaveControl.svelte`: auto-save switch and save button), undo/redo, add step, test run, active switch, publish, Resources (`ResourcesDialog.svelte`, in the More menu on a phone: the tables and infrastructure the steps use, the apps that call the workflow and what its assistant created, each a link to where it lives, missing ones marked; from `GET /workflows/{id}/resources`), executions menu, Versions in the More menu (`VersionsDialog.svelte`: what each published version did beside the draft, and going back to one) |
| Assistant | `AgentPanel.svelte`, shown by the assistant dock (below) at the right of the editor with this workflow's conversation (`Editor.chat`); the Room view is the workflow's room. Chat with the assistant, subagent blocks, interaction cards. Under the box: the model (one `Command.Dialog` with every provider's models and a search across them; names wrap, so it fits a phone), the reasoning level (a menu that says what each level does) and the mode. A question the assistant asked stays in the history with what the person answered, and a requested connection with its name. Every message has actions under it (copy; edit for the person's; try again for an answer) and the same in a context menu (right click, or touch and hold). Editing or trying again sends `replaceFrom`: the conversation goes back to that message, the canvas keeps what was built. Text is Markdown (`markdown.ts`: marked, then DOMPurify; raw HTML is shown as typed; code blocks have a copy button through the `mdActions` action). Submenus (`dropdown-menu-sub-content.svelte`) open under their item on a phone, inside the screen |
| Centre | `Canvas.svelte` + `FlowNode.svelte`: left-to-right flow; a step card shows its type with its layer's wire colour (its mark is `StepIcon`: the product's logo in its own colours, kept readable in light and dark mode, else the step's icon in the wire's colour), a status lamp, its name and `summary()` from `node-meta.ts` ("Every 60 min", "GET host/path"…) (inputs on the left, outputs on the right with their labels on the line), smoothstep edges, "Arrange" sends the `arrange` patch op, so the server lays the graph out with the same layered layout it uses for steps added without a position (`ed.tidy()`; see `domain/layout.go` in [architecture.md](architecture.md): layers by longest path, fewer crossings, branches stacked, long flows wrapped into rows, notes fitted around their steps; grid `LAYOUT` shared with the server for "add a step after"). One fit button, the animated one in the toolbar (the canvas controls keep only zoom in and out). `NoteNode.svelte` draws notes behind the steps (`zIndex -1`, `elevateNodesOnSelect` off): Markdown, resizable, six tints, double-click to write; the "Note" button frames the selected steps or drops one in the middle of the view; dragging a note carries the steps it frames and those lying wholly on it (Alt moves it alone) |
| Step window | `NodeInspector.svelte` in a centred `Dialog` (double click or `Enter`; one tap on touch screens): Parameters / Settings on the left, Input / Output / Logs (`DataView.svelte`) on the right, so input fields drag into parameters. A step a run is paused at says on top what it waits for and is answered there: approve or reject, copy the address to call, go on without waiting, or stop the run (`StepWait.svelte`). A form, a webhook and a git trigger say their whole addresses, with a copy button (`AddressField.svelte`); a schedule is chosen in plain words (`StepSchedule.svelte`). "Test" runs up to the step. Phones show it full screen, stacked |
| Starting a test | `TestStart.svelte`, through `editorUI().test()`: a workflow that starts with a form offers to open the form, one that starts when something arrives asks what it starts with (the data of the last run, or the trigger's sample); the others run at once |
| Dialog | `NodePalette.svelte`: picks a step in two moves (`tools.ts`, tested): a grid with capivaraflow's own groups (start, conditions, data, code, AI, tables…) and every outside tool with its logo in its own colour, then what that tool can do, starts first, whether its steps are built in or come from modules. Typing finds tools and steps; Backspace on an empty search goes back. The Code step is listed once per language (JavaScript, Python, Go…), each adding `core.code` with that language and its starter code |
| Phones | `StepList.svelte`: the workflow as a list of steps in running order (the default view on phones, beside Canvas; the assistant is the dock's button); each step shows its summary and where its outputs go, and opens full screen |

Saving: `lib/autosave.svelte.ts` holds the person's choice (per browser, on by
default) and `guardUnsaved()`, which asks before leaving with unsaved changes (save and
leave, leave without saving, stay) and binds `Ctrl+S`. With auto-save on, every edit is
a `POST …/patch` the server saves. With it off the same call carries `dryRun` and the
graph on the canvas, the server answers the result without saving, and `ed.save()`
sends the whole graph (`PUT …/graph`); testing, publishing and writing to the assistant
save first, because they work on the saved draft. The app editor uses the same
control: `SaveControl` shows the state in words (Saved, Saving…, Save) and keeps the
choice between saving automatically and only on Save as two named options in the menu
beside it. Publishing records the draft's revision
(`publishedRevision`); `ed.dirty` compares it with the current one, so the Publish
button reads "Published" until something changes. An editor that saves must use `SaveControl` and `guardUnsaved`, not its own.

The step window and the code window use `Resizable` panes with `autoSaveId`. Keyboard shortcuts:
- `Tab` opens the palette;
- `Enter` opens the selected node;
- `Escape` closes the step window;
- `Ctrl+S` saves (with auto-save off);
- `Ctrl+Enter` runs the workflow;
- `Ctrl+Z` undoes, `Ctrl+Shift+Z` / `Ctrl+Y` redoes.

**Undo/redo**:
- The history lives in the editor state: a snapshot of the graph is kept before each
  change, including changes made by the assistant. A drag counts as one step.
- Undo and redo save the chosen snapshot with `PUT /graph`. Echoes of the editor's own
  in-flight requests are not recorded twice.
- The history covers the open session only.

**Code editor**: one editor for every place that holds code or a file's text. It is
three layers, each usable alone:

- `CodeEditor.svelte`, the engine, wraps CodeMirror 6 (MIT): line numbers, folding,
  bracket matching, history, several cursors (Ctrl+click, Alt+drag for a column, Ctrl+D
  for the next occurrence), the find and replace bar, go to line, indentation guides
  (`code/guides.ts`), optional spaces-and-tabs marks and a minimap
  (`@replit/codemirror-minimap`, MIT). `run(command)` carries out a named command
  (`EditorCommand`: comment, format, move or copy a line, change case, sort lines, next
  problem…); `onproblems` reports what the checks as you type found; `insert`, `mark`,
  `goto`, `text`, `replace` and `commit` are for whoever embeds it. Its own texts
  follow the panel's language (`code/phrases.ts`), its colours the theme
  (`.code-editor` in `layout.css`, lezer `tok-*` classes).
- `code/languages.ts` is the list of languages: highlighting, suggestions (the Code
  step's globals come before the language's own), the indentation each is written with,
  and `detect(filename)`. JSON and YAML are parsed as you type (`yaml`, ISC) and their
  errors land on the line. A runtime says which language it edits with `Editor` in
  `script/runtimes.go`.
- `CodeField.svelte` is the editor inside a form: a strip with the language, the first
  error, and find, format and "open in full editor". `ParamField` renders every `code`
  and `json` parameter with it (steps, connections, infrastructure forms), and the row
  editor of the Data page its JSON columns. A field that holds a file names the sibling
  field with its path (`filenameFrom`), which picks the language.
- `CodeStudio.svelte` is the full window: a menu bar (File, Edit, Selection, View, Go),
  a command palette (F1 or Ctrl+Shift+P) and the shortcuts list, all drawn from the
  one table in `code/commands.ts`; the data that reaches the step on the left
  (`DataTree`: click a field to write its access expression in the step's language);
  a panel below (Output and Logs of the last run, and Problems, which is there for any
  code); and a status bar whose parts act: the position opens go to line, the counts
  open Problems, the indentation and (for plain text) the language can be chosen.
  File has open from disk, download, copy and discard changes.
  On a phone (below 640px) the window fills the screen, the menus open from one
  Menu button, Run and Close are icons, and long lines wrap unless the person turned
  wrapping off.

Run (Ctrl+Enter) is the step's own test run: `NodeInspector` passes a `StudioContext`
(`input`, `run`, `running`, `onrun`) through `ParamField`, so the window has no
execution logic of its own; without it (a code field elsewhere) it is just the
editor. A failed run's message is searched for a line number, which is then marked
in the gutter and reachable from Problems. The data column and the result panel are
shadcn Resizable panes (drag the dividers; sizes kept by `autoSaveId`). Panel choices
and text size are kept in the browser. A code parameter can take its language from a sibling parameter
(`languageFrom`), and switching language swaps in that language's starter code
(`languageDefaults`) unless the user already wrote their own.

A run that has not ended is followed step by step (`node.status` events), also after the
page is loaded again: the canvas and the phone's list show the steps done and the one that
waits for somebody. A paused run may wait for days, so it leaves the test button free.

*Check run*, in the editor's More menu, starts a check run (`ed.run(undefined, true)`). The interface calls it a
simulation: the plan panel says nothing was changed or sent, who ran it (the assistant's check runs
show there too), how many changes a real run would make, and which steps only act in a real run.
When the execution shown is one, `lib/editor/PlanPanel.svelte` sits under the top bar:
how many changes a real run would make, each step with what it would do (actions are
translated through `plan.action.*`), the steps that could not be checked, and *Run for
real*. Clicking a step's name selects it on the canvas.

## Restricted apps

*Who can open it* in an app's settings has three choices; with *Personal links*
`lib/apps/AppLinks.svelte` lists, makes and takes back the links (the link is shown once,
with a copy button). The app page (`routes/apps/[slug]/[[page]]`) trades the `#key=` of
a link for a cookie before it asks for the app, removes it from the address, tries again
on `hashchange` (a link pasted into a tab already at the app's address), and shows
"opens with a personal link" on `403 app_link`. A link leads to the app's own
domain when it has one (`url` in the answer), and to `/apps/<id>` of the panel otherwise.

## Connections

The Connections page lists, creates, changes and deletes connections. `CredentialForm`
serves both: with `edit` it loads `GET /credentials/{id}` (what is not secret filled in,
secrets as a mask), keeps the type, and saves with `PATCH`; a mask sent back keeps the
saved secret, so only what the person retypes is replaced.

## Updates and errors

- `internal/ui` serves `index.html` and `_app/version.json` with `no-cache` and build chunks
  as immutable. A missing `_app/` file is a 404, never `index.html`.
- `version.pollInterval` (60 s) makes an open page notice a new build; the next link
  click then loads the page fully.
- `hooks.client.ts` reloads once when a chunk fails to load (server restarted or
  updated); the root layout clears that guard after a successful start.
- `routes/+error.svelte` shows a translated "page not found" or "could not load" page
  with Reload and Go to projects.

## Visual identity and tokens

One identity, a quiet graphite workbench, with a dark (default) and a light mode. No
green (a design choice): green only ever means "it worked" (`--success`).
- neutral graphite greys with no blue cast (`--background`, `--card`, `--accent`) and one
  accent, the capybara's caramel (`--primary`, `--ring`): primary buttons, links and
  switches that are on, nothing decorative;
- the frame: a bar across the top (mark on the left; project, workspace, theme and account
  on the right), the sections in a rail below it on the left, and list pages that start
  with a small breadcrumb, the title with a count, a line on what the page is for, a row
  of tools (search, filters, create) and the list edge to edge with its column names on a
  shaded header row. `lib/components/PageHeader.svelte` draws the top of every main page
  (breadcrumb, title, count, lead, tools), and the `list-head` utility shades the header
  row of the lists the product draws (runs, containers, images);
- dark is the default: `ModeWatcher defaultMode="dark"`, and `lib/starting-mode.ts` (run
  by `hooks.client.ts` before the theme library) records it for anyone who never chose,
  since the library would start them at "system". Who comes for an app and never opened the
  panel is started at "system": an app follows its visitor's device unless its owner fixed a
  theme, and that does not count as a choice for the panel;
- **wire colours tell the layers apart** (palette, steps, the open section's icon):
  `--layer-flow` (automations, orange), `--layer-data` (rose), `--layer-apps` (violet),
  `--layer-infra` (steel); Tailwind exposes them as `text-layer-flow`, `bg-layer-infra`…;
- `--agent` is the sky-blue indicator lamp: only what the AI is doing uses it;
- **one capybara everywhere**: the mascot of [`brand/`](../brand/README.md), a caramel
  sticker with a dark outline. Its head in profile is the mark: `routes/Logo.svelte`
  (`lib/assets/logo.png`, the same on both themes), `static/favicon.svg`,
  `lib/assets/favicon.svg`, the app icons (`icon-192`, `icon-512`, `apple-touch-icon`, the
  mark on graphite) and `docs/images/logo.png`. `lib/components/Mascot.svelte` shows a pose
  on a transparent background (`neutral`, `thinking` in the empty assistant chat, `oops`
  on the error page, `sleeping` when there are no rooms, `waving` on the sign-in panel
  and above the form on narrow screens);
- every one of those files is made by `brand/tools/build.py` from the masters in
  `brand/mascot`, never edited by hand, and the art is never redrawn as SVG;
- type: IBM Plex Sans for the interface (`font-sans`, `font-display` for headings) and
  JetBrains Mono for code only;
- radii follow hierarchy: `--radius` for modules (steps, inputs, buttons) and
  `--radius-panel` for panels and lists;
- `--cat-<category>` maps step categories to their layer colour (charts reuse them).

The mechanism:
- mode-watcher sets the `.dark` class on `<html>`; `layout.css` holds the tokens for
  `:root` and `.dark`;
- `app.html` paints the page background before the stylesheet loads, so a page never
  flashes white in dark mode.

### Checking a screen on desktop and phone

Every screen a change touches is checked at two widths before its pull request: a
desktop (1280 px or wider) and a phone (390 px; also 360 px when the screen is dense:
tables, forms, the editor, dialogs), each in the dark and the light theme. Use it, do
not only look at it:

- every action can be reached and tapped: targets at least 40 px, none under the bottom
  tab bar, the safe area or the on-screen keyboard (open a field and type);
- dialogs, sheets and menus fit the screen, scroll inside when they are long, and can
  be closed;
- nothing scrolls the page sideways; wide content (tables, code, charts) scrolls in its
  own box or becomes a card list;
- no text or button overlaps another or is cut off; long names wrap or shrink;
- the main task of the screen can be done end to end on the phone (create, edit, save,
  delete), not only read.

A screen that cannot be used on a phone is a bug and is fixed in the same pull request.
The pull request lists the screens checked and the widths.

### Reviewing pictures

No picture enters the project unchecked: the logo, the favicon and app icons, the
mascot poses, the illustrations and the README screenshots. Generated art often gets a
face or a hand wrong, and it is easy to miss at thumbnail size. Before committing one:

1. **Look at it**, at full size and at the smallest size it is shown (16 and 32 px for
   the favicon, 28 px for the top-bar mark, about 120 px for a mascot pose), next to the
   pictures it sits with. A contact sheet (all of them side by side) makes this quick.
2. **The capybara's anatomy**, on every capybara:
   - the **mouth** sits inside the lower part of the dark snout, under the nostril; never
     on the cheek or outside the snout;
   - one nostril (in profile) or two (from the front) on the snout, near its front;
   - eyes on the head above the snout, both the same size when both show; two small
     round ears;
   - the right number of paws and toes, no extra or merged limbs, nothing cut off at
     the edge;
   - it reads as a capybara, not a bear or a dog: a long, blunt, boxy snout.
3. **The picture itself**: no text, letters or watermarks; the background is clean
   (transparent where the panel needs it, no halo); colours match the set (caramel fur,
   the graphite or night background).
4. **Show the owner** the picture, and the old one when it replaces one, and wait for an
   approval before the pull request merges.

A picture that fails any point is regenerated as a picture or left out, never patched
by redrawing it as SVG.

## Rules

See [conventions.md](conventions.md#frontend). The short version:
- use shadcn-svelte components and semantic tokens, never raw colours;
- put every string through `t()` with en, pt-BR and es entries;
- check light and dark mode;
- the look must stay our own; do not imitate other products.

## Loading

- The embedded server sends text assets gzipped (kept compressed in the binary: `scripts/pack`, `internal/ui/ui.go`); `_app/immutable` files are cached for a year.
- Nothing of the panel is drawn for someone who is not signed in: the app frame (rail, bars) waits for `/auth/me` to answer with a user, and the session kept in memory is cleared when the frame starts and on sign-out. Pages render once the catalogs are in too (node types, connection types and providers, asked together). This is tidiness, not the protection: every route of the API checks the session and the role on the server, whatever the page shows.
- The editor warns when a workflow that starts on its own (a schedule, a form, a web call, a message…) is not published or is switched off, with the button that fixes it.

## Right-click menus

Lists and the canvas use the shadcn-svelte context menu (`lib/components/ui/context-menu`)
for the actions of what is under the pointer; a long press opens it on touch screens.
Every action stays reachable without it (buttons, the "⋯" menu, the inspector).

- Canvas (`Canvas.svelte`): a step (edit, run from here, rename, duplicate, enable or
  disable, frame with a note, delete; delete and frame act on the selection when the
  step is part of it), a line (insert a step here, remove), a note (delete) and the
  empty canvas (add a step or a note there, arrange, select all, fit view).
- Workflows that keep failing are said on top of the Automations page
  (`workspace/Failing.svelte`), in their row and under the header of the editor
  (`editor/FailingNotice.svelte`: the error, the next try, a button to the run).
- Workflow rows (`WorkflowCard.svelte`): open, open in a new tab, activate, rename,
  duplicate, move, delete.
- Data page: rows (copy, edit, duplicate, delete) and column headers (sort, rename, delete).
  The table's "⋯" menu has "Move to…" (project and folder); a new table goes into the
  project the panel is showing, and its dialog has the same project and folder picker.
  The grid also has a tick per row and one for the page, a bar for what is ticked (copy
  as JSON, delete), a "⋯" menu on each row and a footer with the rows per page (kept in
  the browser) and the pages.
- Apps list: open, edit, move to another project, who can open it (members, personal
  links, anyone), delete; the same in the row's "⋯" menu.
- Infrastructure: every kind's rows have one "⋯" menu (`lib/infra/ResourceMenu.svelte`,
  also on the resource's own page). Its actions come in groups (`lib/infra/menu.ts`):
  See, Operate, Change (edit, go back to a version), Workflow (attach, detach), and an
  Advanced submenu (run a command, send a signal, test from inside); then copy name and
  delete. Only what fits the resource's state is offered (Start only when stopped,
  Resume only when paused, no terminal on a failed one). A row also shows its kind's
  most used actions as icon buttons (logs and terminal, run, check the address, files),
  and the menu starts with "Open its page"; on the resource's page the menu leaves out
  what is already a button or a tab (events, versions). Logs and terminal open a large
  centered window, the others a dialog. A row's name opens the resource's page. Containers have logs, terminal, copy name, stop or start, delete.
  Creating and editing open `ResourceDialog`: a large centered window (full screen on a
  phone) with the kind's sections as tabs (General, Run, Storage, Network, Health, Limits,
  Updates, Runs: the catalog's `section` of each field), a YAML tab kept in step with the
  form, and the changes the server reports for a dry run before saving.
- Connections (edit, delete), executions (open the run, open the workflow, copy the
  error) and accounts in Settings (see below).

A row with a "⋯" menu writes its items once, in a snippet that takes the menu module
(`DropdownMenu` or `ContextMenu`), and renders it in both: the two menus cannot drift.

The Settings page is three tabs, each with its own path (`/settings`, `/settings/workspace`,
`/settings/server`; an old `?tab=` address is replaced): my account (profile, API keys), workspace
(its name, connections, AI providers, members, deleting it) and, for administrators of the server, server
(updates, users in `lib/users/UsersPanel.svelte`, invites, domain and HTTPS, backups, modules, manifests
folder). What only the owner of the workspace may do (`can('workspace')`) is not drawn for the others.
Older links with a `#` (`#updates`, `#profile`…) open the tab that holds the section.

## Apps

- an app's address is `/apps/<id>` (the `[slug]` route parameter carries the id; in
  the workspace API either the id or the short name finds it). The short name is only
  how files and routes refer to it;
- an app opened through a domain keeps the address there: `lib/apps/mount.ts` reads the
  `capivaraflow-app` meta the server adds, `src/hooks.ts` (`reroute`) renders the app page for
  addresses under it, and links to an app's pages are built with `appHref()`, never by hand.
  On a path of a domain that others share, the app reaches the server under that path: an
  address of the API that does not go through `lib/api.ts` (a picture, a video, a download)
  passes through `ownHref()`;
- on a phone's home screen an app is itself: `standFor()` (`lib/apps/homescreen.ts`) puts its
  name, icon and manifest in the head while a page shows it, and gives the panel's back
  afterwards. Where the app has the window to itself (`alone` in `mount.ts`: at an address
  of its own, or opened from the home screen) the page signs people in and out and has no
  *Edit*;
- the page an editor opens has the blocks as they were saved; everybody else's have only
  what they are drawn from, and `ready` says whether a block has all it needs (`needs.ts`);
- in a text, `[Title](/path)` is a page of the app and `[Title](#the-heading)` a heading of the
  page, resolved for visitors by `lib/apps/links.ts` (they open in place; every other link
  opens in a new tab). The server checks them by the same rule (`domain.SlugOf`);
- an app with more than six pages shows its menu at the side (from 1024 px) and, on
  smaller screens, behind a button with the page's name;
- `routes/invite/[token]` is the page an invited person opens; `lib/invites/InvitesPanel.svelte`
  (Settings, administrators) makes and cancels invites;
- the system workspace shows as "System" in the workspace switcher (administrators) and
  its Infrastructure page explains what it is; only there a domain may lead
  to capivaraflow's panel;
- rail links are sized to the rail (`grid-cols-[minmax(0,1fr)]`): a tooltip is placed against its trigger's box, so a trigger wider than what is visible throws the tooltip far away;
- one action, one button: a list's "New …" button is hidden while its empty state
  already offers the same action;
- `routes/(app)/apps` lists apps; `routes/(app)/apps/[slug]/edit` is the full-screen
  editor; `routes/apps/[slug]/[[page]]` is what visitors see, outside the panel.
- `lib/apps/blocks.ts` is the block catalog: icon, default size and props, and the
  settings as `ParamSpec`s, so `BlockSettings` draws them with `ParamField` like a
  step's parameters.
- `lib/apps/AppPageView.svelte` draws one page (filters, then sections) for visitors
  and for the editor alike; it measures its own width to decide between phone,
  tablet and desktop, which is how the editor's screen preview works (the canvas is
  just made narrower).
- `lib/apps/AppGrid.svelte` lays a section's blocks on the grid (drag to move, corner
  to resize, arrows to nudge; `settle` pushes overlapping blocks down). On phones it
  renders one column in reading order instead, with the same blocks (turning a phone keeps
  what somebody was typing in a form). A finger scrolls the page: it drags only the
  block chosen before;
- what the mouse does with a block has buttons too, for a finger and for the keyboard:
  *Move up* and *Move down* in its settings (`shift` in `layout.ts`: it changes places with
  its neighbour of the same row, and at the end of the row the whole rows change places),
  width, height and side at the top of its style (`BlockSize.svelte`: `resize`, `toSide`);
- rows of the app grid are at least 40 px and stretch with their content: a text, a heading or a card without a picture is as tall as what it says (`grows` in `AppGrid.svelte`), so a long text is never cut or scrolled inside its box; charts, tables, lists and pictures keep the box that was drawn (`contain: size`);
- `lib/apps/BlockView.svelte` draws a block with Card, Table, Item, Chart (LayerChart)
  and Field; the gauge and the small line under a number are plain SVG. A chart by a yes/no
  column says *Yes* and *No*.
- `lib/apps/style.ts` turns the theme and a style into CSS (`themeStyle`,
  `sectionStyle`, `blockStyle`); `apps.css` holds what a style attribute cannot
  (frames, text sizes, the series colours). An app's page is wrapped in `.app-root`;
  the `.light` class forces the light theme inside a dark panel (see `layout.css`).
- The editor (`routes/(app)/apps/[slug]/edit`) has the layers outline on the left
  (`Layers`), the canvas in the middle and the inspector on the right: Content
  (`BlockSettings`) and Style (`StylePanel`) for a block, name and style for a
  section, title, refresh and filters (`PageSettings`) for the page. The theme
  (`ThemePanel`, with presets) is in the app settings window. `history.svelte.ts`
  keeps undo and redo as snapshots, `clipboard.svelte.ts` the copied block and
  style, `templates.ts` the ready-made sections. Keys: Ctrl+Z, Ctrl+Shift+Z, Ctrl+C,
  Ctrl+V, Ctrl+D, Delete.
- What the assistant saves while the editor is open enters its history as one step for each
  message of the person (`dock.turns`), however many times it saved. *Versions*
  (`AppVersions.svelte`) lists what the app was, draws the version chosen with
  `AppPageView`, for looking only (`AppVersionView`), and goes back to it: one more step of
  Undo.
- On a phone the editor's header has the name, *Save*, *Undo*, *Add* and *More* (the rest),
  and the settings are docked below the page. While they are open the assistant's button
  goes above them (`dock.lift`).
- A setting that names a column has the type `column` (`ColumnPicker`): a list of the
  columns of the block's table or, for the page's filters, of every table on the page
  (`provideColumns` in `lib/data/columns.ts`); a name that is not there yet can be typed.
  A filter is saved once it has its column.
- The editor saves half a second after each change (or by hand, see autosave). Its
  canvas never waits for that: with `provideSource(preview(…))` (`source.ts`,
  `preview.ts`) blocks and filters read for the page on the screen instead of the saved
  app; only a video waits for the save, since a file is played from the saved app.
- When a visitor sends a form, presses a button or changes a table, the whole page is read
  again (`provideChanged` in `source.ts`): a number beside the form counts the new row at once.
- The heading of a column is the title the block gives it or its name in plain words
  (`columnTitle` in `lib/data/format.ts`), never `created_at`.
- A block is asked for only when it has what it needs (`needs.ts`); until then it says
  what is still to be chosen. Each block sits in a `<svelte:boundary>`: one that cannot
  be drawn shows `BlockFailed` in its place and the rest of the page stays.

### Sites to read

An app whose theme has `layout: docs` is a site to read (documentation, a handbook), drawn by
`lib/apps/ReadingView.svelte` instead of the usual frame:

- at the top, the app's name, with its icon when it has one;
- at the side, the pages under their `group`, in the order of the app; on a screen under
  1024 px the menu opens from a button and covers the page;
- a search over everything the pages say (`SiteSearch.svelte`, Ctrl+K or `/`). It runs in the
  browser with `minisearch`, which `search.ts` loads when somebody searches: accents aside, the
  beginning of a word is enough, and each result opens at its heading;
- the headings of the page that is open, and at its end the page before and the one after. A
  link to a heading keeps it in its place while what is above it still changes its height (a
  phone's list of the headings folds, a picture arrives), until the person does something
  (`reach.ts`; it holds for every app);
- the block `pages` (`SiteIndex.svelte`) is the index: every page, or the groups it names, with
  the `summary` of each.

The rules without a screen are in `reading.ts` (groups, headings, pieces for the search,
excerpts) with their tests beside them. In a text, a quote that begins with `[!TIP]`,
`[!NOTE]` or `[!WARNING]` is a note, code is coloured by `highlight.ts` in the languages it
lists, and has a button to copy it; a `text` block of sentences wraps, one with columns
scrolls; a table of three columns or more, or with code, is read row by row on a phone; a
picture opens larger when it is chosen (`enrich.ts`). Every button that copies
uses `copyText` (`lib/copy.ts`), never `navigator.clipboard`: browsers do not have that on a
panel opened without HTTPS.
`e2e/app-reading.spec.ts` walks through such a site at both widths. The server writes the
title and the summary of the page into the HTML (`SPA.About`), for link previews and search
engines.

## Infrastructure page

`routes/(app)/infra/[kind]/+page.svelte` shows `lib/infra/InfraPage.svelte` for the kind
in the address; `/infra` shows it as the overview (`InfraOverview`: every kind's list
fetched, refreshed every 12 seconds, summed up per kind), an old `?tab=` link goes to
`/infra/<kind>`, and an unknown kind goes to `/infra`. The page loads the catalog (`GET /infra/kinds`) and shows
one list per kind plus what runs now; the catalog says what each shows, and only containers
and domains have pieces of their own (below; see
[infrastructure.md](infrastructure.md)). `InfraNav` is its menu: the kinds grouped by
what they are for, each with an icon (`lib/infra/sections.ts`; a kind it does not know
goes under *Other*), a column of links from `md` up and a grouped `Select` below it. `lib/infra/kinds.ts` holds the types of kinds,
actions and objects and the small conversions the panels need (tested with `bun test`).
`KindPanel` lists a kind's resources with state, summary and project; each row has a
menu with *Edit*, the kind's actions, *Copy name* and *Delete*, and actions of the whole
kind (image prune) are buttons above the list. `ResourceDialog` creates and edits: a
centered dialog where *Review changes* sends a dry run and shows a table of field, now and
after before *Save* (or *Create*). What it edits is `ResourceForm` (the fields in tabs by
section, or YAML), which `StepResourceDialog` puts in the step of a workflow too; in it,
`TemplatePicker` (`templates.ts`) offers an image or a template for a new container, and
`TargetField` (`target.ts`) picks where a domain goes. `WhyPanel` (`why.ts`) draws the answer
of the action `why`: the path stop by stop, then the reason, the cause and a button for what
solves it (do an action, change a field, open the form, or go to the other resource). The
server's sentences come as a code with its words (`why.<code>` in `dict.ts`; a Go test keeps
both the same), and a state's reason as `infra.reason.<Reason>` (`said.ts`; `summary.ts` reads the
server's one-line summaries that have words of their own, `infra.said.*`). `ActionDialog` asks for an
action's arguments and shows its answer, named by `actionKey` (`menu.ts`: the `stop` of a job
is *Stop the run*); `LogsDialog` follows what a container's copies or a job's run write
(`logs.ts`: a line is a JSON object, with its copy, time and stream); `AccessLog` is who came
in through a domain or a container's published ports, and `FirewallCounts` what a firewall
let in and refused;
`VolumeFilesDialog` browses a volume's folders, downloads files and, for editors, uploads
(button or drop) and deletes them. `TerminalDialog` is a terminal in a copy of a container
(`GET /infra/{kind}/{name}/shell`) or a container (`GET /containers/{id}/shell`): an
xterm.js screen joined by a WebSocket that lives only while the window is open, for people
who may edit. `ContainersPanel` lists every container, workflow steps' included. Shared
toasts and confirmations are in `lib/infra/actions.ts`.

## The tour for new people

`lib/welcome/Welcome.svelte` is a dialog of seven steps (what capivaraflow is, automations, data
and apps, infrastructure, the assistant, the assistant's button, where to begin), each drawn with the product's
own pieces and its layer's wire colour. The app layout opens it on a person's first visit
(`user.welcomed` is false; never over an editor) and the account menu opens it again
("Tour of capivaraflow"). Closing it any way sets `welcomed` through `PATCH /auth/me`, so it
is per account, not per browser. The last step offers what the person can actually do:
connect an AI provider (the owner of the workspace, when there is none), create a first automation
(editors) or just look around. Texts are `welcome.*` in `dict.ts`.
