# Spec — Clickable prototype (v1.1 interactions, v1.2 look)

_Status: v1.0 · 2026-12-29. Throwaway. Product behaviour is in [polish.md](polish.md); this file says what to build in `prototype/`. You do not need to read `polish.md` to build it._

## 1. Rules

- Plain HTML, CSS and JavaScript in `prototype/`. No build step, no packages, no CDN, no network requests.
- It must work when `prototype/index.html` is opened from disk. So: classic `<script src>` tags only. No `type="module"`, no `fetch`.
- One file per concern, each under about 250 lines:

  ```
  prototype/
    index.html        check.mjs (given; never edit it)
    css/  tokens.css  app.css
    js/   data.js  icons.js  router.js  actions.js  menu.js  sidebar.js
          page.js  blocks.js  inline.js  table.js  collection.js  palette.js  toast.js
          (pass 2) space.js  search.js  tags.js
  ```
- Share code through one global, `window.proto`. No framework.
- Nothing is saved. Reloading resets the fake data.
- UI text: short, plain, sentence case, no exclamation marks.
- Colors come only from the variables in `css/tokens.css` (§8).
- Icons are inline SVG returned by `proto.icon(name)`: 16px, `stroke="currentColor"`, stroke width 1.75, no fill. Simple shapes are enough.

## 2. One action registry

`js/actions.js` holds every action once: `{ id, label, icon, shortcut?, danger?, edits, available(target), run(target) }`. Every menu, toolbar and the palette is a **list of action ids** built from it. No menu defines its own label or handler.

- An action that is not available is **left out**, never greyed out.
- In read-only mode (§3), every action with `edits: true` is left out.
- An action with nothing to do in a prototype shows the toast `<label>: not in the prototype`.
- `⌘` in this file means `Ctrl` on Linux and Windows. Show `⌘` on a Mac and `Ctrl` elsewhere.

## 3. Frame

Present on every screen.

- **Sidebar** (260px, left): workspace name "Home lab wiki"; Search; Favorites (one page: `Backup plan`); Recent (`VLAN plan`, `Services`); Spaces; Trash (trash-can icon); Settings (gear icon).
- **Spaces** (`data-target="space"`): `Homelab`, holding the pages `Network` (child `VLAN plan`), `Backup plan` and the collection `Services`; and `Family`, holding `Recipes`. The tree is always expanded. A page row is `data-target="sidebar-page"`, a favorite row `data-target="favorite"`, a recent row `data-target="recent"`.
- **Top bar** (48px): breadcrumbs; then two prototype controls, `data-control="theme"` (toggles class `dark` on `<html>`) and `data-control="readonly"` (toggles read-only mode); then `⋯` for the current page (`data-more="page-top"`).
- **Screens.** The address hash picks one; each is an element with `data-screen`:

  | Hash | `data-screen` | Pass |
  |---|---|---|
  | `#page` (default) | `page` | 1 |
  | `#collection` | `collection` | 1 |
  | `#space` | `space` | 2 |
  | `#search` | `search` | 2 |
  | `#tags` | `tags` | 2 |

- A `☰` button (`data-control="sidebar"`) at the left of the top bar is visible at every width. At 768px and wider the sidebar starts shown, and `☰` hides and shows it; the content takes the freed space. Below 768px the sidebar is not displayed (`display: none`) until `☰` opens it over the page, and `☰` closes it again. The state is not saved, and resets when the width crosses 768px.
- Below 768px every `⋯` button is always visible. At 768px and wider, a row's `⋯` shows on hover and on keyboard focus.

## 4. Menus

One menu component (`js/menu.js`) draws every menu.

- The menu is `<div role="menu" data-menu="<name>">`. Items are `<button role="menuitem" data-action="<id>">` with icon, label and, if the action has one, `<span data-shortcut>`.
- It opens on right-click of its target and from that target's `⋯` button (`data-more="<target>"`). **Shift+right-click opens the browser's own menu** (do not call `preventDefault`).
- Only one menu is open. Escape and a click outside close it. Arrow up and down move; Enter runs.
- It stays inside the window. A menu taller than the window scrolls.
- Running an action closes the menu.

### 4.1 Menu contents, in this order

`—` is a separator. These tables are the owner's to edit; build what they say.

| Menu (`data-menu`) | Opens on | Actions (ids) |
|---|---|---|
| `block` | a block that is not a table or image; its handle | `to-text`, `to-h1`, `to-h2`, `to-h3`, `to-bulleted`, `to-numbered`, `to-todo`, `to-quote`, `to-callout`, `to-toggle`, `to-code`, — `duplicate`, `move-up`, `move-down`, — `delete` |
| `turn-into` | the selection toolbar's `turn-into` button | `to-text`, `to-h1`, `to-h2`, `to-h3`, `to-bulleted`, `to-numbered`, `to-todo`, `to-quote`, `to-callout`, `to-toggle`, `to-code` |
| `link` | a link in the text | `open-link`, `edit-link`, `copy-link`, `remove-link` |
| `image` | an image | `open-image`, `download-image`, `copy-link`, — `remove-image` |
| `table-row` | a row handle | `insert-row-above`, `insert-row-below`, `move-row-up`, `move-row-down`, — `delete-row` |
| `table-col` | a column handle | `insert-col-left`, `insert-col-right`, `move-col-left`, `move-col-right`, — `align-left`, `align-center`, `align-right`, — `delete-col` |
| `sidebar-page` | a page in the sidebar; also `⋯` in the top bar (`page-top`) | `open-new-tab`, `copy-link`, — `add-subpage`, `rename`, `duplicate`, `move`, `favorite`, `convert`, — `export`, `import`, — `delete` |
| `space` | a space in the sidebar | `new-page`, `new-collection`, — `export`, `import`, — `settings` |
| `favorite` | a favorite | `open-new-tab`, `copy-link`, — `favorite` |
| `recent` | a recent page | `open-new-tab`, `copy-link`, — `favorite` |
| `row` | a collection row | `open`, `open-new-tab`, `copy-link`, — `duplicate`, `delete` |
| `view-tab` | a view tab | `rename`, `duplicate`, — `delete` |

The block menu lists the `to-*` actions directly: it has no "Turn into" item and no submenu.

The top bar menu also has `history` after `move`.

### 4.2 Labels and shortcuts

Label = the id in words ("Move up", "Copy link"), except:

| Id | Label |
|---|---|
| `to-h1` … `to-h3` | Heading 1 … Heading 3 |
| `to-bulleted`, `to-numbered`, `to-todo` | Bulleted list, Numbered list, To-do list |
| `to-text`, `to-quote`, `to-callout`, `to-toggle`, `to-code` | Text, Quote, Callout, Toggle, Code block |
| `favorite` | Add to favorites / Remove from favorites |
| `convert` | Turn into collection / Turn back into page (on `Services`) |
| `move` | Move to |
| `add-subpage` | Add subpage |

Show a shortcut only for these (they are the editor's real ones):

| Id | Shortcut | Id | Shortcut |
|---|---|---|---|
| `to-text` | ⌘⌥0 | `to-numbered` | ⌘⌥7 |
| `to-h1` `to-h2` `to-h3` | ⌘⌥1 2 3 | `to-quote` | ⌘⇧B |
| `to-bulleted` | ⌘⌥8 | `to-code` | ⌘⌥C |
| `bold` `italic` `code` | ⌘B ⌘I ⌘E | `strike` | ⌘⌥X |
| `link` | ⌘K | `history` | ⌘⇧H |

## 5. Page screen

Title "Homelab backup plan" with tags `backup`, `ops`. Below it, blocks. Each block is an element with `data-block` and `data-type`, in this order:

| `data-type` | Content |
|---|---|
| `h2` | "What we back up" |
| `text` | A sentence containing one link (`<a data-target="link">`) "restic documentation" and one unlinked word "nightly" |
| `bulleted` | "Photos" |
| `bulleted` | "Documents" |
| `numbered` | "Stop the containers" |
| `todo` | "Test a restore" |
| `quote` | "A backup you have not restored is a hope." |
| `callout` | "The NAS is not a backup." |
| `toggle` | "Old setup", folded, with one line inside |
| `code` | 3 lines of shell, `data-language="bash"` |
| `divider` | — |
| `table` | 3 columns (Service, Where, How often), 3 body rows |
| `image` | an inline SVG placeholder as a `data:` URL |

- Each block has a handle button `data-more="block"`.
- **Turn into** changes `data-type` and the look, keeping the text. **Duplicate**, **move**, **delete** change the page. Delete shows an Undo toast.
- **Several blocks:** Shift+click selects a range (class `selected`); Turn into, duplicate and delete then apply to all of them.
- **Selection toolbar** (`data-toolbar="selection"`): appears above selected text inside a block, with `data-action` buttons `bold`, `italic`, `strike`, `code`, `link`, `turn-into`. The first four wrap the selection. It disappears when nothing is selected.
- **Link dialog** (`role="dialog" data-dialog="link"`): opens from `link`, `edit-link`, and ⌘K with text selected. One field for the address, buttons Save and Cancel. Save makes or changes the link.
- **Paste** a URL over selected text to link that text.
- **Code block:** a language picker `<select data-control="language">` with bash, go, json, yaml, typescript, plain. Color comments, strings and keywords with a very small highlighter.
- **Table:** a `<table>` with `thead` and `tbody`. A row handle (`data-target="table-row"`, `data-more="table-row"`) on each body row and a column handle (`table-col`) on each column, both buttons **inside** the cells (add no extra column), shown on hover and focus. Every action in §4.1 really changes the table. No drag.

## 6. Collection screen

Collection `Services`: columns Name, Status (select: Todo, Doing, Done), Host, Updated; three rows (`data-target="row"`): `Jellyfin`, `Pi-hole`, `Vaultwarden`. Above the table two view tabs (`data-target="view-tab"`): "All" and "Open". Cells need not be editable.

- `duplicate` and `delete` on a row or view tab change the screen; delete shows an Undo toast.
- `rename` turns the label into a text field; Enter saves, Escape cancels. The same for `rename` on a sidebar page.

## 7. Across screens

- **Palette** (`data-palette`): ⌘K (when no text is selected) and ⌘P. A search field, then `new-page`, `search`, and for the current page `move`, `duplicate`, `export`, `history`, `publish`, each a `data-action` button. Typing filters; Enter runs; Escape closes.
- **Toast** (`data-toast`): bottom right, 10 seconds. After `delete`, `move-up`/`move-down` of a page, or `remove-image`, it has a button `data-action="undo"` that puts things back.
- **Sidebar actions** that must really work: `rename`, `duplicate` (adds "<title> (copy)"), `favorite`, `delete` with undo, `add-subpage`, `new-page`. Everything else shows the "not in the prototype" toast.
- **Read-only mode** leaves only: `open`, `open-new-tab`, `copy-link`, `open-link`, `open-image`, `download-image`, `favorite`, `export`, `history`, `search`. A `data-more` button with no remaining action is hidden.

The tag line and the collection tables are plain HTML: rows are `data-target="row"` elements and view tabs `data-target="view-tab"` elements, each with its own `data-more` button.

**End of pass 1.** Sections 8–10 are pass 2.

## 8. Design values

`css/tokens.css` defines these. Pass 1 uses them too, so pass 2 changes values in one place.

| Variable | Light | Dark |
|---|---|---|
| `--bg` | `#ffffff` | `#1a1917` |
| `--bg-subtle` | `#f7f6f4` | `#211f1d` |
| `--bg-hover` | `#eeece9` | `#2c2a27` |
| `--border` | `#e4e1dc` | `#383530` |
| `--text` | `#23211f` | `#e9e6e1` |
| `--text-muted` | `#66625d` | `#a39e97` |
| `--accent` | `#2f62d8` | `#7aa2f7` |
| `--on-accent` | `#ffffff` | `#10131a` |
| `--danger` | `#b93329` | `#ef7a70` |

- Font: system UI stack. Code: `ui-monospace, Menlo, monospace`.
- Type (size/line, px): caption 12/16, UI 14/20, body 16/26, h3 18/26 semibold, h2 22/30 semibold, page title 32/40 bold.
- Space: multiples of 4px. Sidebar rows and menu items are 28px high (40px below 768px). Body column 720px, 24px side padding, 48px above the title.
- Radius: 6px controls, 8px menus and dialogs. Shadow only on menus, dialogs and toasts: `0 4px 16px rgb(0 0 0 / 0.14)`.
- Focus: 2px `--accent` ring on every focusable element. Hover: `--bg-hover`. Animations 150ms at most, none when the system asks for reduced motion.

## 9. Look (pass 2)

- Replace every text character used as an icon (`⋯ ☰ ▸ ▾ + ★ ▦`) with `proto.icon`. Pages without an emoji get a drawn page icon; collections a different one.
- Every icon-only button has a tooltip (`role="tooltip"`), on hover and keyboard focus, and an `aria-label`.
- **Sidebar:** a Search button at the top showing `⌘K`, opening the palette. Theme and read-only move into a user menu at the bottom (button `data-more="user"`, menu `data-menu="user"`: Profile, theme, read-only, Sign out). The theme and read-only items keep their `data-control` attributes.
- **Page:** `history` lives in the `⋯` menu. Properties are a panel `data-region="properties"`. A page without properties shows no panel; `⋯` has `add-property`. Add a control `data-control="has-properties"`, in the top bar, to switch between both states (start with properties). Collection rows always show theirs.
- **States:** an empty collection, an empty search and a loading skeleton, each reachable from a control.
- Both themes must look finished.

## 10. New screens (pass 2)

**Space home** has two variants, switched by `data-control="variant"` (`data-variant="a|b"` on the screen):

- **A, quiet list:** space icon and name, one line of description, then "Recently edited" (title, who, when) and "Pages" (the tree's top level).
- **B, cards:** the same header, then a row of up to four recent pages as cards (title, first line, when), then "Pages" as a two-column list with child counts.

**Search** (`#search`): a field; `<select>` filters `data-control="filter-space"`, `filter-tag` and `filter-updated` (any time, today, this week, this month); and 4 fake results with snippets, each `data-result`. Option text is the space or tag name. The filters narrow the list: space `Family` shows exactly one result.

**Tags** (`#tags`): a table of tag and page count (`backup`, `ops`, `network`), with `rename`, `merge` and `delete` per row (`data-target="tag"`, `data-more="tag"`, menu `tag`). Rename turns the name into a text field. Merge opens `role="dialog" data-dialog="merge"` with a `<select>` of the other tags and a button Merge. All three change the table.

## 11. Checking your work

From the repository root:

```sh
node prototype/check.mjs P03    # everything up to task P03
node prototype/check.mjs        # everything
```

It opens `index.html` in a headless browser and fails on a console error, a network request, or a missing or wrong element. It cannot judge looks; open the page in a browser for that. If the script and this spec disagree, do not change either: record it in `docs/questions.md`.
