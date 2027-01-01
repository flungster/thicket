# Thicket v1.2 look: agreed design

Agreed with the owner, 2026-12-31. `specs/frontend.md` §3–4 and the v1.2 tasks are written from it; where they differ, they win.
Review page: https://claude.ai/artifact/U726WQt4JzbiHyg9cZzSkN
`mockup/index.html` shows it (a restyle of `prototype/`, values in `mockup/css/restyle.css`). Screenshots are in `screens/`: `after-*.png` (dark), `v2-light.png`, `v2-mobile*.png`.
The space home is prototype variant B (cards). Controls in the mockup such as "Empty state" and "Switch layout" are prototype aids: do not build them.
The earlier color blocks in `restyle.css` are overridden later in the file: take values from `specs/frontend.md` §4.
Where this differs from `specs/prototype.md` §8, this wins.

## Decisions
1. Dark is the default theme and the design target. System and Light stay in the user menu. Published pages follow the reader's system setting.
2. Accent is the Thicket green. Neutrals are warm and green-tinted.
3. New mark (`mark.svg`): leaf fan cut out of a solid page. Used as favicon, in the sidebar and on the space home.
4. Frame: tinted sidebar; content on an inset rounded sheet; no top bar rule.
5. Sidebar: mark and workspace name, New page button, Search, Favorites, Recent, Spaces; Trash, Settings and user at the bottom. Active row uses accent-soft; nested rows have a guide line.
6. Space home: mark, space name, description, a "Find or start a page in <space>" field with a + button, up to three recent page cards, then Pages in two columns. No AI.
7. Quick switcher: 560px, scrim, visible selected row, key hints.
8. Properties without a box; pill tags with `#`; pill view tabs, filters and status chips; code in a darker well with the language picker in its header.
9. Timestamps, counts and shortcuts in monospace.
10. Unchanged: system font, no gradients, shadows only on floating surfaces, animations 150 ms at most, no new dependencies.

## Tokens
| Token | Dark | Light |
|---|---|---|
| bg-subtle (frame) | #10110f | #f2f0ea |
| bg (sheet) | #181916 | #fdfcfa |
| raised (new) | #20221e | #fdfcfa |
| well (new) | #121310 | #f2f0ea |
| bg-hover | #2a2d26 | #e8e5dd |
| border | #2c2f28 | #e3dfd5 |
| border-strong (new) | #3f4338 | #e3dfd5 |
| text | #e8e8e0 | #22211d |
| text-muted | #a2a498 | #625f57 |
| accent | #8fd19a | #2f6d38 |
| accent-soft (new) | #1e2c1f | #e6eee3 |
| on-accent (new) | #0b150d | #ffffff |
| warn (new) | #e3bd72 | #6d4c00 |
| warn-soft (new) | #322a17 | #f7e8c6 |
| danger | #f08a7e | #b23a2e |

Dark checkbox outline: #6e7265. Radius: 8 controls, 12 menus, 14 surfaces, pill for tags, filters and sidebar actions.

## Spec changes needed with the v1.2 tasks
- `specs/frontend.md`: §3 (frame, sidebar, visual tone), §4 (tokens, radius, default theme), space home.
- `specs/api.md`: the space home cards need a per-space recent list with a short plain-text excerpt (`PageSummary` has none, and `/me/recent` is not filtered by space). The "1 page" counts need a child count (`PageSummary` has only `hasChildren`). Excerpts must respect page access and never be logged.
- ADR or `questions.md` entry recording the change of default theme.

## Proposed, not discussed
- The find field opens the quick switcher limited to the space; + and the sidebar's New page create a page in the current space.
- "Recent" cards mean recently edited in the space, not recently viewed by the reader.

## Not designed yet
Share and publish, save status, presence, favourite star, backlinks, history, conflict dialog, sign-in and setup, published pages, trash, settings and system pages, many spaces and long titles.
