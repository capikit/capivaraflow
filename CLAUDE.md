@AGENTS.md

## Claude Code specifics

- Project skills live in `.claude/skills/`. Use `shadcn-svelte` for any UI work; it
  holds the component rules summarised in [docs/conventions.md](docs/conventions.md).
- `.claude/*` is git-ignored except `.claude/skills/`. Local-only files such as preview
  launch configs or a development master key file stay there and are never committed.
- Verify UI changes in the built-in browser before committing. Check light and dark
  mode, and at least the default theme.
- End commit messages with the co-author trailer the harness provides.
