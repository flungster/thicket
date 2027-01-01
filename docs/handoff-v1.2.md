# v1.2 implementation handoff

_Written 2026-12-31 by claude-code for the local implementer. No v1.2 app code has been written._

## Start a task

One task per session, in order (`ai-workflow.md` §2). Paste:

```
Read AGENTS.md, then do task V1.2-T02 from docs/implementation-plan.md.
Read only the files listed under that task's "Reads". Start with a short plan.
```

Use high reasoning effort for T13. T05 and T13 are **[review]**: have the reviewer check them when they land.

## What wins

`specs/*`, then `design/v1.2/`, then `prototype/`. The mockup and prototype are pictures of the result: do not copy their code. Take values from `specs/frontend.md` §4.

To see the mockup, open `docs/design/v1.2/mockup/index.html` in a browser. Screenshots are in `docs/design/v1.2/screens/`.

## Order

| Tasks | Notes |
|---|---|
| T02 → T04 | Colors first; everything else builds on them. |
| T05 → T06 | The space home needs the API first. |
| T07 → T12 | Independent of each other after T02. |
| T13 → T14 | Tag management. The one part with backend work beyond T05. |
| T15 | Only after the owner has approved the running app. |

## Traps

- The default theme becomes dark, so the axe tests must set the `system` theme or they audit dark twice (T02).
- Several e2e helpers find the signed-in state by `data-testid="user-menu"` (T04).
- `apps/web` imports nothing from Milkdown; editor styling is CSS (T07).
- Recent pages and excerpts are page content: never log them (T05).
- UI tasks need `make e2e` as well as `make check`.

## Not decided

- **Not designed:** share and publish, save status, presence, favorite star, backlinks, history, conflict dialog, sign-in and setup, published pages, trash, settings and system pages, long titles and many spaces. They take the new tokens and otherwise keep their layout.
- **Assumed, not confirmed by the owner:** the find field and New page behaviour and "recent" meaning recently edited (Q-048); the tag endpoints and job (Q-049).

Anything else unclear: `docs/questions.md`, then stop (`AGENTS.md` §7).

## State at handoff

- `main` holds v1.1.0 plus unreleased review fixes. They ship with v1.2; there is no v1.1.1.
- The design also exists on the local branch `docs/v1.2-look` and in `/workspace/thicket-design-v1.2/`. Both are now copies.
