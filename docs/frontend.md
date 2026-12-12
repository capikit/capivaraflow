# Frontend

SvelteKit SPA in [`internal/ui/web`](../internal/ui/web), built with adapter-static and
embedded into the binary by `internal/ui`. Stack:
- Svelte 5 (runes);
- Tailwind CSS v4;
- shadcn-svelte (`src/lib/components/ui`, generated, keep them as upstream);
- @xyflow/svelte for the canvas;
- mode-watcher for light/dark and theme;
- svelte-sonner for toasts;
- @lucide/svelte for icons.

## Layout

```
src/
  app.html                 sets nothing theme-related; mode-watcher does it before paint
  routes/
    +layout.svelte         ModeWatcher (defaultTheme porcelain, themeStorageKey llmflow.theme)
    layout.css             fonts, theme tokens, canvas styles
    Logo.svelte            the brand mark (theme-aware)
    AuthShell.svelte       login/setup frame with the illustration
    login/, setup/
    (app)/+layout.svelte   top navigation bar; the editor route renders full screen
    (app)/+page.svelte     home: "describe an automation" composer + workflow cards
    (app)/workflow/[id]/   the editor
    (app)/executions/, credentials/ (shown as "Connections"), settings/
  lib/
    api.ts                 fetch wrapper (adds X-Requested-With, handles errors)
    session.svelte.ts      current user, workspaces, node types, permissions (can())
    theme.svelte.ts        theme list and setTheme (wraps mode-watcher)
    i18n/                  dict.ts (en, pt-BR, es) and t(), relTime(), duration()
    node-meta.ts           icon and category colour per node
    editor/                editor state and components
```

## Editor

`editor/editor.svelte.ts` holds the editor state (`ed`): workflow, graph, selection,
open node, running execution, agent conversation, SSE handling. Changes go through
patches to the API; moves are batched.

| Region | Component |
|---|---|
| Header | name, status badge, executions menu, add step, test run, active switch, publish |
| Left pane | `AgentPanel.svelte`: chat with the assistant, mode toggle, model menu, subagent blocks, interaction cards |
| Centre | `Canvas.svelte` + `FlowNode.svelte`: vertical flow (inputs on top, outputs at the bottom), smoothstep edges, "Arrange" re-lays the graph top to bottom (`ed.tidy()`) |
| Right pane | `NodeInspector.svelte`: opens on node click; tabs Parameters / Node settings; Input / Output data below (`DataView.svelte`) |
| Dialog | `NodePalette.svelte`: command palette to add steps |

Panes use `Resizable` with `autoSaveId`. Keyboard shortcuts:
- `Tab` opens the palette;
- `Enter` opens the selected node;
- `Escape` closes the inspector;
- `Ctrl+Enter` runs the workflow.

## Themes

Three palette themes, each with light and dark variants:
- `porcelain` (default, cobalt accent);
- `indigo` (cyan accent);
- `paper` (moss accent).

The mechanism:
- mode-watcher sets `data-theme` and the `.dark` class on `<html>`.
- `layout.css` defines the tokens per `[data-theme='…']` and `[data-theme='…'].dark`.
- Besides the shadcn tokens, each theme defines:
  - `--font-ui`, `--font-code`;
  - `--canvas`, `--canvas-line`;
  - `--node-shadow`;
  - `--agent` and `--agent-soft` (the assistant's colour);
  - `--cat-<category>` (node category colours);
  - `--success`, `--warning`.

Users pick the theme in **Settings → Appearance**. To add a theme:
1. Add its token blocks to `layout.css`.
2. Add an entry to `themes` in `theme.svelte.ts`.
3. Add the label `theme.<id>` in i18n.

## Rules

See [conventions.md](conventions.md#frontend). The short version:
- use shadcn-svelte components and semantic tokens, never raw colours;
- put every string through `t()` with en, pt-BR and es entries;
- check light and dark mode;
- the look must stay our own; do not imitate other products.
