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
| `/settings/general` · `/settings/users` · `/settings/retention` · `/settings/backups` | Admin settings | admin |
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

- **Sidebar tree:** lazy-loads children on expand; drag-and-drop (dnd-kit) to reorder or re-parent (drop on the middle third of a row = make child; upper/lower third = before/after); hover shows `+` (new child) and `⋯` (rename, duplicate (post-1.0), move to, delete).
- **Collections** use the full content width (no 760px cap). The body sits between the title and the view tabs, and shrinks to one placeholder line when empty.
- **Creating a collection:** "New collection" next to "New page" in the sidebar, or "Turn into collection" in a page's `⋯` menu. A collection has "Turn back into page" there instead, with a confirmation dialog.
- **Collections in the sidebar** are leaves with their own icon and no expand arrow; dropping a page on one makes it a row. If rows are ever shown there, they must load a page at a time. Row pages and pages below them list their subpages under the body, since the sidebar does not show them.
- **Mobile (< 768px):** the sidebar becomes an off-canvas drawer; TopBar actions collapse into `⋯`.
- **Visual tone:** quiet, content first. No gradients, no illustrations, no shadows except menus and dialogs, no animations over 150 ms.

## 4. Design tokens (Tailwind theme; the only allowed values)

| Token | Light | Dark |
|---|---|---|
| `bg` | `#ffffff` | `#191919` |
| `bg-subtle` (sidebar) | `#f7f7f5` | `#202020` |
| `bg-hover` | `#efefed` | `#2a2a2a` |
| `border` | `#e5e5e3` | `#333333` |
| `text` | `#1f1f1f` | `#e8e8e6` |
| `text-muted` | `#6b6b6b` | `#9b9b9b` |
| `accent` (links, focus, primary button) | `#2f6feb` | `#5b8ff0` |
| `danger` | `#d1453b` | `#e5675e` |
| Option colors (`ref_option_color`) | Tailwind `gray/stone/orange/amber/green/blue/purple/pink/red` at `100` bg / `800` text | `900` bg / `200` text |

- Font: system UI stack; code: `ui-monospace, SFMono-Regular, Menlo, monospace`. Body 16px/1.6, UI 14px.
- Spacing: Tailwind default 4px scale. Radius: `6px` (controls), `8px` (dialogs).
- Theme: `system` (default), `light`, `dark`; stored in `localStorage`; `class="dark"` on `<html>`.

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
