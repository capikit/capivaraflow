@AGENTS.md

## Claude Code specifics

- Project skills live in `.claude/skills/`. Use `shadcn-svelte` for any UI work; it
  holds the component rules summarised in [docs/conventions.md](docs/conventions.md).
- `.claude/*` is git-ignored except `.claude/skills/`. Local-only files such as preview
  launch configs or a development master key file stay there and are never committed.
- Verify UI changes in the built-in browser before committing: every screen touched,
  on desktop (1280 px or wider) and on a phone (`resize_window` 390 px, also 360 px for
  dense screens), in light and dark mode. Use the screen, not just look at it (see the
  phone rule in AGENTS.md).
- Every fix and feature ships with tests (unit, API end to end, browser e2e for screens);
  run `make cover` and, when the UI changed, `make e2e` before the pull request.
- End commit messages with the co-author trailer the harness provides.
