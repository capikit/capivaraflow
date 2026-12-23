# Conventions

## Commits

Use Conventional Commits in English, in the form `type(scope): summary`:
- keep the summary in the imperative and under ~72 characters;
- use the body to explain the why;
- types: `feat`, `fix`, `docs`, `refactor`, `perf`, `test`, `build`, `ci`, `chore`;
- no `!` or `BREAKING CHANGE:` before v1 (the 0.x releases promise nothing); from v1
  on, a breaking change takes them.

Commit small working steps on a branch and push; nothing is committed straight to
`main` (see [AGENTS.md](../AGENTS.md)). Update the docs in the same pull request when
behaviour, commands, screens or architecture change.

## Go

- Standard `gofmt`/`go vet`. The package doc comment says what the package is for.
- Packages under `internal/`, split by responsibility, not by layer type. `domain` has no
  I/O. Persistence interfaces are declared by the consumer (`engine.Store`,
  `agent.Store`, `crypto.KeyStore`) and implemented by `store`.
- Errors:
  - wrap with context (`fmt.Errorf("decrypt provider key: %w", err)`);
  - user-facing validation uses `domain.Invalid(field, msg)`;
  - not-found uses `domain.ErrNotFound`.
- Pass `context.Context` through every I/O call; nodes use `c.Ctx()`.
- Concurrency: goroutines plus channels or mutexes. Run `-race` on packages that
  spawn goroutines.
- The CLI uses cobra; configuration uses viper (flags, env `CAPIVARAFLOW_*`, yaml, defaults).
  Secrets are never part of the configuration file.
- Dependencies need a permissive license and a good reason. Prefer the standard
  library and mature, maintained libraries.
- Comments explain why, not what. Names in English.

## Frontend

The project ships the shadcn-svelte skill (`.claude/skills/shadcn-svelte`). Its main
rules:
- Use existing components before custom markup, and keep `src/lib/components/ui` as
  generated.
- Use semantic tokens (`bg-background`, `text-muted-foreground`, `bg-agent`…). Never
  raw colours, and no manual `dark:` colour overrides.
- Write `gap-*` instead of `space-x/y-*`, `size-*` for squares, `truncate`, and `cn()`
  for conditional classes.
- Follow the component-specific rules:

  | For | Use |
  |---|---|
  | Forms | `Field.Group` and `Field.Field` |
  | Option sets of 2–7 choices | `ToggleGroup` |
  | Callouts | `Alert` |
  | Empty states | `Empty` |
  | Loading placeholders | `Skeleton` |
  | Toasts | `svelte-sonner` |
  | Text, long text | `Input`, `Textarea` (no raw `<input>`) |
  | One choice from a list | `OptionSelect` (`lib/components/OptionSelect.svelte`, built on shadcn `Select`); never `NativeSelect` or `<select>` |
  | Time of day | `TimePicker` (`lib/components/TimePicker.svelte`: hours and minutes as two `OptionSelect`s); never `<input type="time">` |
  | How often something runs | `SchedulePicker` (`lib/components/SchedulePicker.svelte`, logic in `lib/schedule.ts`): frequency in words, days as a `ToggleGroup`, a custom cron line with its next runs; each page passes the choices it allows |
  | Hint on hover or focus | `Tip` (`lib/components/Tip.svelte`, built on shadcn `Tooltip`); never the `title` attribute. Inside menus, show the hint as text in the menu |
  | Grids of records | `Table` on desktop, `Item` cards on phones |
  | Right-click actions | `ContextMenu`, always mirrored by a visible control |
  | Confirmations and short questions | `confirmAction` / `askText` from `lib/ask` (AlertDialog and Dialog); never the browser's `confirm()` or `prompt()` |
  | Creating or editing a thing with many fields | a large centered `Dialog` (full screen on phones), its sections as `Tabs`, fields side by side, a YAML tab for the same object and a review of what will change before saving (`lib/infra/ResourceDialog.svelte`); never a side sheet |
  | Watching something run (logs, a terminal, files) or a short side task (a list of participants, settings) | a large centered `Dialog` too (full screen on phones, `p-0` with its own header and a body that scrolls inside); never a side sheet sliding in from the right |

  Write a custom component only when shadcn-svelte has none for the job (the canvas,
  the code editor), and keep it built from the same tokens and primitives.

- Put items inside their group (`DropdownMenu.Item` inside `DropdownMenu.Group`, and so
  on). Dialogs need a `Title`.
- Icons inside `Button` or menu items use `data-icon="inline-start|inline-end"` and no
  size classes.
- Svelte 5 runes (`$state`, `$derived`, `$props`, `$effect`); shared state in
  `*.svelte.ts` modules.

### Text and i18n

- Every visible string goes through `t()`, with en, pt-BR and es in
  `src/lib/i18n/dict.ts`. Keys are either the English text or `area.name` for longer
  copy.
- Write UI copy from the user's point of view, in plain words, with active verbs and
  sentence case. Example terms: "Connections", not "credentials"; "Test run",
  "Publish", "Add step".
- Errors say what happened and how to fix it.

### Visual identity

capivaraflow has its own look:
- the flow runs left to right (inputs on the left edge, outputs on the right);
- the assistant opens from a round button at the bottom right of every screen, in a
  panel at the right that leaves the screen in view (it covers the screen on a phone),
  and a step opens in a centred window with its settings beside its data;
- navigation is a bar across the top and a rail on the left (layers first, each with its
  wire colour), and a bottom bar on phones;
- one identity in light and dark (see [frontend.md](frontend.md#visual-identity-and-tokens)).

Do not reproduce the layout, node shapes, names or wording of n8n, Appsmith, Node-RED
or any other product. Take ideas only.

## Documentation

- `AGENTS.md`: rules and the map for agents. `CLAUDE.md` imports it.
- `docs/`: one topic per page, written for an engineer or LLM new to the project. Link
  to code with relative paths. Keep each page true to the code; a wrong doc is worse
  than none.
- `docs/DESIGN.md` is the original design document (pt-BR), kept as history: its
  screens and colours are not the current ones. When it disagrees with the English
  pages, the English pages and the code win.
