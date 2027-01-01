# Spec — Web app

_Status: v1.0 · 2026-12-20. Stack and libraries: `engineering-standards.md` §4.2. No other UI libraries._

## 1. Structure

```
apps/web/
├── index.html
├── vite.config.ts            # dev proxy: /api, /share, /healthz → http://localhost:8080
├── tailwind.config.ts        # tokens in §4 only
├── src/
│   ├── main.tsx              # QueryClient, Router, ThemeProvider
│   ├── routes.tsx            # route table (§2)
│   ├── api/
│   │   ├── schema.d.ts       # generated (openapi-typescript) — do not edit
│   │   ├── client.ts         # openapi-fetch instance, error → ApiError mapping
│   │   └── query-key.ts      # shared query keys
│   ├── components/
│   │   ├── ui/               # shadcn-style primitives (Button, Input, Dialog, DropdownMenu, Tooltip, …)
│   │   └── layout/           # AppShell, Sidebar, TopBar
│   ├── features/
│   │   ├── auth/  setup/  spaces/  pages/  tree/  editor/  search/  history/  trash/
│   │   ├── collections/  sharing/  settings/  users/  system/  importexport/
│   │   └── <feature>/{components,hooks,api.ts}
│   ├── lib/                  # tiny pure helpers (formatDate, cn, keyboard)
│   └── styles/globals.css
└── e2e/                      # Playwright specs
```
Rules:
- Server data **only** through TanStack Query hooks in `features/<x>/api.ts`. No server data in React context or global stores. UI-only state uses `useState`/`useReducer`; cross-component UI state (sidebar open, theme) uses one small React context in `layout/`.
- The editor is used **only** through `packages/editor` (`<ThicketEditor value onChange onLinkSearch … />`). No direct Milkdown imports in `apps/web`.
- Components are function components with named exports; files in `kebab-case.tsx`; one component per file unless trivially small.

## 2. Routes

| Path | Screen | Auth |
|---|---|---|
| `/setup` | Setup wizard (only while setup is required) | public |
| `/login` | Login | public |
| `/signup` (`?invite=`) | Signup | public |
| `/` | Redirect to last visited page, else first space home | auth |
| `/s/:spaceSlug` | Space home: space root page list + recent in space | auth |
| `/p/:pageId` | Page (document or collection) | auth |
| `/search?q=` | Full search results | auth |
| `/tags/:name` | Pages with tag | auth |
| `/trash` | Trash | auth |
| `/settings/profile` | Name, password | auth |
| `/settings/access-tokens` (v1.3) | Access tokens for connected tools (`mcp.md` §6) | auth |
| `/settings/general` · `/settings/users` · `/settings/retention` · `/settings/backups` · `/settings/tags` (v1.2) | Admin settings | admin |
| `/system/status` · `/system/tasks` · `/system/logs` | System | admin |

Unknown routes show a simple "Page not found" with a link home. Any 503 `SETUP_REQUIRED` from the API redirects to `/setup`; 401 redirects to `/login?next=`.

### Import and export placement
- **Export:** in the page menu ("This page" or "With subpages"; with subpages is Markdown ZIP only) and in the space menu (the whole space). Workspace export is in `/settings/general` (admin).
- **Import:** in the page and space menus (the target is that page or space). Recreating spaces from a Thicket ZIP is in `/settings/general` (admin).

### Backups, maintenance and system pages (M7)

- `/settings/backups`: the backup settings, "Back up now", the list (date, kind, size, version) with download, delete and "Restore backup", upload, and the outcome of the last restore. The page keeps the scheduled Markdown export settings it already has.
- "Restore backup" opens a dialog that needs `RESTORE` typed. It says that everything since the backup is lost, everyone is signed out, and published links, users and space members return as they were, so check them afterwards. Delete also asks for confirmation.
- Maintenance screen: any 503 `MAINTENANCE` shows a full-page "Restoring a backup" message that polls `GET /api/v1/maintenance` and reloads when `active` is false.
- `/system/status`, `/system/tasks`, `/system/logs`: read only. Admins see a dismissible "Update available" notice; dismissal is remembered in the browser per version.

## 3. Layout

```
┌──────────────┬───────────────────────────────────────────────────────┐
│ Workspace ▾  │ Space / Parent / Page          [Share] [History] [⋯] │  ← TopBar (48px)
│ 🔍 Search ⌘K │                                                       │
│              │        📄  Page title                                 │
│ ★ Favorites  │        tags · status · …   (properties panel, folded) │
│  …           │                                                       │
│ Spaces       │        Body (editor), max-width 760px, centered       │
│ ▸ Homelab  + │                                                       │
│   ▸ Network  │                                                       │
│   ▸ Docs     │                                                       │
│ ▸ Family   + │                                                       │
│              │        Backlinks (2)  ▸                               │
│ 🗑 Trash     │                                                       │
│ ⚙ Settings   │                                                       │
└──────────────┴───────────────────────────────────────────────────────┘
  Sidebar 260px (resizable 200–420, collapsible with ⌘\)
```

`Share` (M4) opens a menu with a **Publish** tab: publish, unpublish, copy link, optional password and expiry. It warns that all subpages are included.

- **Sidebar tree:** lazy-loads children on expand; drag-and-drop (dnd-kit) to reorder or re-parent (drop on the middle third of a row = make child; upper/lower third = before/after); hover shows `+` (new child) and `⋯` (the Page menu, §8.3).
- **Collections** use the full content width (no 760px cap). The body sits between the title and the view tabs, and shrinks to one placeholder line when empty.
- **Creating a collection:** "New collection" next to "New page" in the sidebar, or "Turn into collection" in a page's `⋯` menu. A collection has "Turn back into page" there instead, with a confirmation dialog.
- **Collections in the sidebar** are leaves with their own icon and no expand arrow; dropping a page on one makes it a row. If rows are ever shown there, they must load a page at a time. Row pages and pages below them list their subpages under the body, since the sidebar does not show them.
- **Mobile (< 768px):** the sidebar becomes an off-canvas drawer; TopBar actions collapse into `⋯`.
- **Visual tone:** quiet, content first, dark first. See §4 for shadows, gradients and motion.

### 3.1 Frame and sidebar (v1.2)

Where this and the diagram above differ, this wins.

- The sidebar sits on `bg-subtle`. The content is an inset sheet on `bg` with a border and rounded corners; the top bar has no rule. Below 768px the sheet has no inset.
- Sidebar, top to bottom: the mark and workspace name (the workspace menu), **New page**, **Search** with its shortcut, Favorites, Recent, Spaces; at the bottom Trash, Settings (admins) and the user menu.
- **New page** creates a page in the current space, or in the first space you can edit; without one it is hidden. **Search** opens the quick switcher.
- The user menu holds Profile, the theme choice and Log out. The top bar no longer shows the theme or the user.
- The active row uses `accent-soft`; nested rows have a guide line.

### 3.2 Space home (v1.2)

Top to bottom: the mark (or the space's emoji), name and description; a "Find or start a page in <space>" field with a **+** button; up to three recently edited pages as cards (title, excerpt, when); then **Pages**, the top level of the tree in two columns with subpage counts. The field opens the quick switcher limited to the space. **+** creates a page in the space and is hidden from readers. Export, Import and Settings stay available from the page header.


## 4. Design tokens (Tailwind theme; the only allowed values)

The v1.2 look. The record of what was agreed, with a mockup, is `docs/design/v1.2/`.

| Token | Dark | Light | Used for |
|---|---|---|---|
| `bg-subtle` | `#10110f` | `#f2f0ea` | the frame and sidebar |
| `bg` | `#181916` | `#fdfcfa` | the content sheet |
| `raised` | `#20221e` | `#fdfcfa` | menus, dialogs, cards, fields, tags |
| `well` | `#121310` | `#f2f0ea` | code blocks |
| `bg-hover` | `#2a2d26` | `#e8e5dd` | hover |
| `border` | `#2c2f28` | `#e3dfd5` | borders |
| `border-strong` | `#3f4338` | `#e3dfd5` | borders of raised surfaces |
| `text` | `#e8e8e0` | `#22211d` | text |
| `text-muted` | `#a2a498` | `#625f57` | secondary text |
| `accent` | `#8fd19a` | `#2f6d38` | links, focus, primary button |
| `accent-soft` | `#1e2c1f` | `#e6eee3` | selected row, active pill, callout |
| `on-accent` | `#0b150d` | `#ffffff` | text on `accent` |
| `warn` | `#e3bd72` | `#6d4c00` | warnings, code strings |
| `warn-soft` | `#322a17` | `#f7e8c6` | warning background |
| `danger` | `#f08a7e` | `#b23a2e` | destructive actions |

- Option colors (`ref_option_color`): Tailwind `gray/stone/orange/amber/green/blue/purple/pink/red` at `100` bg / `800` text, dark `900` bg / `200` text.
- Dark checkbox outline: `#6e7265`.
- Font: system UI stack; code, timestamps, counts and shortcuts: `ui-monospace, SFMono-Regular, Menlo, monospace`. Body 16px/1.6, UI 14px.
- Spacing: Tailwind default 4px scale. Radius: `8px` (controls), `12px` (menus), `14px` (surfaces: sheet, cards, dialogs), full (tags, filters, view tabs, sidebar actions).
- Shadow (menus, dialogs, toasts only): dark `0 16px 48px rgb(0 0 0 / .55)`, light `0 8px 28px rgb(30 28 20 / .14)`. Scrim: dark `rgb(0 0 0 / .6)`, light `rgb(10 10 8 / .35)`.
- Page title 34px. Quick switcher 560px wide with a scrim, a selected row in `accent-soft` and a footer of key hints (`↑↓ move`, `↵ open`, `esc close`).
- Shadows only on floating surfaces. No gradients. Animations 150 ms at most, none when the system asks for reduced motion.
- Theme: `dark` (default), `light`, `system`; stored in `localStorage`; `class="dark"` on `<html>`. Published pages follow the reader's system setting and keep their own styles.
- The mark is `docs/design/v1.2/mark.svg`: favicon, sidebar and space home.

## 5. Keyboard shortcuts

| Keys | Action |
|---|---|
| `⌘/Ctrl K` | Quick switcher (cmdk): pages by title, plus actions "New page", "Search for …" |
| `⌘/Ctrl P` | Same as `⌘K` |
| `⌘/Ctrl N` | New page in current space (as sibling of current page) |
| `⌘/Ctrl \` | Toggle sidebar |
| `⌘/Ctrl /` | Toggle raw Markdown source mode (M3) |
| `⌘/Ctrl ⇧ H` | Page history (M3) |
| `⌘/Ctrl Z` | Undo in the editor (M3) |
| `⌘/Ctrl ⇧ Z` / `⌘/Ctrl Y` | Redo in the editor (M3) |
| `/` (in editor, at line start) | Slash menu |
| `[[` (in editor) | Link autocomplete |
| `?` (outside editor) | Shortcuts help dialog |

## 6. Editor behavior (via `packages/editor`)

- **Adapter interface** (`packages/editor/src/types.ts`):
  ```ts
  export interface ThicketEditorProps {
    markdown: string;                                   // contentMd only (no front-matter)
    onChange: (markdown: string) => void;               // debounced by caller
    readOnly?: boolean;
    onLinkSearch: (q: string) => Promise<LinkTarget[]>; // backs [[ autocomplete
    onUploadFile: (file: File) => Promise<{ url: string; filename: string; isImage: boolean }>;
    resolveLink: (id: string) => { title: string; exists: boolean } | undefined;
    onNavigate: (pageId: string) => void;
    renderCollectionView?: (collectionId: string, viewId: string) => React.ReactNode; // M5
  }
  export interface LinkTarget { id: string; title: string; icon?: string; spaceName: string }
  ```
- **Autosave:** the page screen debounces `onChange` by 1,000 ms and saves with `If-Match`. Status shown in the TopBar: "Saving…", "Saved", "Offline — retrying", "Conflict". Saves are serialized (never two in flight).
- **Conflict (409):** a dialog: "This page was changed elsewhere." Options: **Reload theirs** (discard local), **Keep mine** (re-save over the new version), **Compare** (side-by-side diff, M3). Local unsaved text is also kept in `localStorage` under `thicket:draft:<pageId>` until a save succeeds.
- **Slash menu items (M1):** Text, Heading 1–3, Bulleted list, Numbered list, To-do list, Quote, Code block, Divider, Table, Image/File (upload). **(M3):** Callout, Toggle, Link to page. **(M5):** Collection view (embeds an existing collection; it does not create one).
- **Paste:** Markdown text is parsed as Markdown; HTML clipboard content is converted by the editor's built-in HTML→ProseMirror parser; images upload via `onUploadFile`.

## 7. Accessibility

All interactive elements reachable by keyboard with visible focus (`accent` 2px ring). Dialogs trap focus (Radix). Tree uses `role="tree"`/`treeitem` with arrow-key navigation. Color is never the only signal (e.g. invalid cells also show an icon). Playwright runs `@axe-core/playwright` on the main screens in M7.

## 8. Actions and menus (v1.1)

Product behaviour: [polish.md](polish.md). Where this section and §3–6 differ, this section wins.

### 8.1 Where the code lives

- **App actions** (pages, spaces, rows, views): one registry in `apps/web/src/features/actions/`. An action is `{ id, label, icon, shortcut?, danger?, edits, available(target), run(target) }`. Menus are **lists of action ids**; no menu defines its own label or handler.
- **Block actions** (Turn into, duplicate, move, delete, marks, table operations): defined once in `packages/editor/src/milkdown/actions.ts` as `{ id, label, shortcut?, command }`, used by the slash menu too, and exported through the adapter. The app registry imports that list. `apps/web` still imports nothing from Milkdown.
- **Editor menus** are drawn by `apps/web`, not by the editor. The adapter reports what was right-clicked or selected, and runs an action by id:
  ```ts
  export interface EditorMenuRequest {
    kind: 'block' | 'link' | 'image' | 'table-row' | 'table-col'
    x: number
    y: number
    href?: string   // link
    src?: string    // image
  }
  // added to ThicketEditorProps
  onMenu?: (request: EditorMenuRequest) => void
  onSelectionToolbar?: (rect: DOMRect | null) => void
  // added to EditorHandle
  run: (actionId: string) => void   // on the target of the last menu, or the selection
  ```
- Right-click menus use `@radix-ui/react-context-menu`; `⋯` buttons use the existing dropdown. Both render from the same id list.
- Icons are `lucide-react`.

### 8.2 Rules for every menu

- An unavailable action is left out, never greyed out. A user without edit rights sees no action with `edits: true`. A menu with nothing in it does not open, and its `⋯` button is hidden.
- A menu item shows its label, icon and, if it has one, its shortcut (`⌘` on macOS, `Ctrl` elsewhere).
- Right-click, `⋯`, Shift+F10 and long press open the same menu.
- **Shift+right-click opens the browser's menu.** Only for a mouse event (`button === 2`): Shift+F10 also sets `shiftKey` and must open the app menu.
- Raw source mode and published pages keep the browser's menu. On editor text, a long press stays native.
- Each menu has a Playwright test that opens it by mouse, by keyboard and on a touch viewport.

### 8.3 Menus, in this order

`—` is a separator.

| Menu | Opens on | Items |
|---|---|---|
| Block | a block (not a table or image), its handle | Text, Heading 1, Heading 2, Heading 3, Bulleted list, Numbered list, To-do list, Quote, Callout, Toggle, Code block — Duplicate, Move up, Move down — Delete |
| Turn into | the selection toolbar's Turn into button | the eleven block kinds above |
| Link | a link in the editor | Open link, Edit link, Copy link, Remove link |
| Image | an image in the editor | Open image, Download image, Copy link — Remove image |
| Table row | a row handle | Insert row above, Insert row below, Move row up, Move row down — Delete row |
| Table column | a column handle | Insert column left, Insert column right, Move column left, Move column right — Align left, Align center, Align right — Delete column |
| Page | a sidebar page; the TopBar `⋯` | Open in new tab, Copy link — Add subpage, Rename, Duplicate, Move to, Add to / Remove from favorites, Turn into collection / Turn back into page — Export, Import — Delete |
| Space | a space in the sidebar | New page, New collection — Export, Import — Settings |
| Favorite, Recent | a sidebar favorite or recent page | Open in new tab, Copy link — Add to / Remove from favorites |
| Row | a collection row | Open, Open in new tab, Copy link — Duplicate, Delete |
| View tab | a view tab | Rename, Duplicate — Delete |

The TopBar `⋯` also has History after Move to.

- The block menu lists the block kinds directly, with no submenu (Q-040). It scrolls if taller than the window.
- With several blocks selected, Turn into, Duplicate and Delete apply to all of them.
- Delete is not offered on the last view of a collection.

### 8.4 Selection toolbar, links, code, tables

- **Selection toolbar:** above selected editor text: Bold, Italic, Strikethrough, Inline code, Link, Turn into. Hidden when nothing is selected and in read-only mode.
- **`⌘K`** with editor text selected opens the link dialog; otherwise the quick switcher. `⌘P` always opens the switcher.
- **Link dialog:** one address field, Save and Cancel. Allowed addresses: `http:`, `https:`, `mailto:` and relative paths starting with `/`. An address without a scheme gets `https://`. Anything else (including `javascript:` and `data:`) is rejected with "Enter a web or email address". The same rule applies to pasting a URL over selected text, which links the text only if the pasted text is one `http:`, `https:` or `mailto:` URL.
- **Open link** and **Open image** use a new tab with `rel="noopener noreferrer"`, and are left out for an address the dialog would reject.
- **Code blocks:** the code-block component from `@milkdown/kit`, styled with our tokens, with a language picker. About 20 common languages, each loaded only when used. An unlisted language keeps its name in the Markdown and shows without highlighting.
- **Tables:** our own row and column handles over the existing table commands (`table-tools.ts`), replacing the floating table toolbar. No drag reordering. The header row cannot be moved or deleted.
- None of this changes stored Markdown beyond what the user edits. The round-trip corpus stays at zero diffs.

### 8.5 Undo, duplicate, small items

- After deleting or moving a page or row, a toast with **Undo** stays for 10 seconds. Undo delete restores from trash; undo move moves the page back to its old parent and position.
- **Duplicate page** calls the endpoint in `specs/api.md` and opens nothing; the copy appears after the original in the tree.
- **Ctrl/Cmd+K** also offers, for the current page: Move to, Duplicate, Export, History, Publish.
- The tab title is `<page title> · Thicket`, or `Thicket`. There is a favicon.
- The Settings link is shown only to admins.

