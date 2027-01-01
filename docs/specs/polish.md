# Spec — Polish: interactions (v1.1) and look (v1.2)

_Status: v1.0 · 2026-12-29 · Agreed with the owner in a grilling session. Starts after `v1.0.0` is tagged._

## Problem

Thicket 1.0 has the features but does not feel finished. Changing a heading into a list means knowing Markdown or retyping. There is no right-click menu and no selection toolbar. The rich editor offers no way to edit a labelled web link and does not highlight code. The app uses text characters as icons, every browser tab has the same name, and there is no favicon.

## Solution

Two releases:

- **v1.1, interactions:** context menus, a block menu, a selection toolbar, link and code-block editing, table handles, duplicate and undo.
- **v1.2, look:** a visual pass, a layout cleanup, search filters and tag management.

One clickable prototype covered both and was deleted after v1.2; it remains in git history up to `v1.2.0`. The owner approved it in two passes: the interactions before v1.1 work started, the look before v1.2.

The models are Notion (block menu, "Turn into", selection toolbar) and Linear (density, consistency, shortcuts shown in menus).

## User stories

### Writing (v1.1)
1. As a writer, I want to right-click a block and turn it into a heading, list, quote, callout, toggle or code block, so that I need not know Markdown.
2. As a writer, I want Turn into to apply to every selected block, so that I can convert a list in one step.
3. As a writer, I want to duplicate, move up, move down and delete a block from its menu, so that I can rearrange a page quickly.
4. As a writer, I want the block's handle to open the same menu, so that I can reach it without right-clicking.
5. As a writer, I want Shift+right-click to open the browser's menu, so that I keep spellcheck and paste.
6. As a writer, I want a toolbar over selected text with bold, italic, strikethrough, inline code, link and Turn into.
7. As a writer, I want every menu item to show its shortcut, so that I learn the keyboard over time.
8. As a writer, I want Ctrl/Cmd+K on selected text to add or edit a link.
9. As a writer, I want pasting a URL over selected text to link that text.
10. As a writer, I want a menu on a link with open, edit, copy and remove.
11. As a writer, I want a menu on an image with open, download, copy link and remove.
12. As a writer, I want code highlighted as I type, with a language picker.
13. As a writer, I want row and column handles on tables to insert, delete, move and align.

### Organizing (v1.1)
14. As a user, I want to right-click a sidebar page to open in a new tab, copy its link, add a subpage, rename, duplicate, move, favorite, convert, export, import or delete it.
15. As a user, I want to right-click a space to add a page or collection, export, import or open its settings.
16. As a user, I want context menus on favorites, recent pages, collection rows and view tabs.
17. As a user, I want Ctrl/Cmd+K to offer actions on the current page: move, duplicate, export, history and publish.
18. As a user, I want to duplicate a page with its subpages, so that I can reuse a structure.
19. As a user, I want an Undo message after deleting or moving a page or row, so that a slip costs nothing.
20. As a read-only user, I want menus to show only what I can do.
21. As a phone or tablet user, I want every action reachable through a ⋯ button or a long press.
22. As a keyboard user, I want Shift+F10 to open the menu of whatever has focus.

### Small fixes (v1.1)
23. As a user, I want a favicon and a tab title naming the page, so that I can tell tabs apart.
24. As a non-admin, I do not want a Settings link that only says "Admins only".

### Look and finding (v1.2)
25. As a user, I want consistent spacing, type sizes, colors, and hover and focus states in light and dark.
26. As a user, I want tooltips on icon buttons, on hover and keyboard focus.
27. As a user, I want clear empty and loading states.
28. As a user, I want a drawn default icon for pages and a different one for collections.
29. As a user, I want the theme switch in the user menu and History in the page's ⋯ menu.
30. As a user, I want a Search button at the top of the sidebar showing Ctrl/Cmd+K.
31. As a user, I want a space home page that is more than two plain lists.
32. As a user, I want the properties panel hidden when a page has none, with "Add property" in the page menu.
33. As a user, I want to filter search results by space, tag and updated date.
34. As an admin, I want to rename, merge and delete tags, so that the tag list stays usable.

## Implementation decisions

### Actions and menus
- One registry of actions feeds right-click menus, ⋯ buttons, the block handle, the slash menu, the selection toolbar and Ctrl/Cmd+K. An action has a label, icon, shortcut, availability rule and handler. No surface keeps its own list.
- Unavailable actions are hidden, not greyed out.
- Menus use Radix (already approved). Editor menus stay behind the editor adapter: `apps/web` still imports nothing from Milkdown.
- Raw source mode and published pages keep the browser's menu.
- On touch, a long press on editor text stays native; the block menu opens from a ⋯ handle.

### Block menu
- Turn into: Text, Heading 1–3, Bulleted, Numbered, To-do, Quote, Callout, Toggle, Code block. The block menu lists these directly, with no submenu (Q-040); the selection toolbar keeps one Turn into button that opens them. Heading 4–6 remain available through Markdown and shortcuts.
- No link to a single block (pages have no block IDs). No text colors or underline (Markdown cannot store them).
- Existing editor shortcuts are kept and shown in menus.

### Links, code and tables
- Use the code-block component that `@milkdown/kit` ships, restyled with our tokens. Links use our own dialog and menu; tables use our own handles over the existing table commands (Q-041).
- Ctrl/Cmd+K edits a link when editor text is selected and opens the quick switcher otherwise. Ctrl/Cmd+P always opens the switcher.
- Code highlighting covers about 20 common languages, each loaded only when used. An unlisted language keeps its name in the Markdown and shows without highlighting.
- Tables have no drag reordering; rows and columns move from the menu. Turn off the component's drag if it has it on.
- None of this may change stored Markdown beyond what the user edits. The round-trip corpus stays at zero diffs.

### Duplicate
- A new endpoint duplicates a page and its subpages beside the original, in one transaction. It needs edit rights.
- The copy keeps content, properties, icons, tags and, for collections, schema and views.
- Links, embedded views and page link properties that point inside the copied set point to the copies. Those pointing outside are unchanged.
- Attachment files are not copied: the copy gets its own attachment records for the same stored files.
- History, publishing and favorites are not copied.
- More than 500 pages is refused with a clear message.

### Undo
- Delete undo restores from trash. Move undo moves the page back to its old parent and position. No new confirmation dialogs.

### Icons
- Add `lucide-react` to the approved dependencies. It replaces all text-character icons in v1.1, so that menus and app match.

### Visual pass
- Colors, spacing, type sizes and hover and focus states may change in light and dark. Keep the system font, the content-first tone and the 150 ms animation limit.
- The approved prototype fixes the token values and the space home design.
- Desktop first; no separate mobile design.

### Properties, search, tags
- Collection rows always show their properties, since those are the columns. Tag chips stay under the title.
- Search filters are space, tag and updated since. There is no author filter. The API already takes these three.
- Tag management is an admin settings page. Tags are shared by all spaces. Rename and merge run as a job that rewrites front-matter under the same rules as link rename propagation: it must not overwrite a page someone is editing. Delete removes the tag from front-matter the same way.

## Testing decisions

- Test behavior at the highest seam that exists: Playwright for menus and editor interactions, API integration tests against real Postgres for duplicate and tag jobs.
- Every menu has an end-to-end test, including opening it by keyboard and by touch.
- Editor commands that change Markdown get corpus round-trip cases.
- The 500 KB page typing target (under 50 ms) still holds with the toolbar, handles and highlighting on.
- Duplicate tests cover link retargeting, collections, permissions and the 500-page limit.
- Tag job tests cover merge into an existing tag, pages being edited, and untouched front-matter lines.
- Accessibility checks from M7 pass on new menus and both themes.
- The owner approves the look from the prototype. No screenshot tests.

## Done when

- **v1.1:** stories 1–24 work, each menu passes keyboard and touch tests, and `make check` passes.
- **v1.2:** stories 25–34 work, the app matches the approved prototype, and `make check` passes.

## Out of scope

Text colors and underline; block links; table drag reordering; custom uploaded icons and covers; templates; columns; board and calendar views (the board view is planned for v1.6); installable phone app; comments; SSO; a separate mobile design.

## Order of work

1. Throwaway clickable prototype: menus first, then the new look. Owner approves each pass.
2. v1.1: action registry and icons; block menu and selection toolbar; links, code, tables; app context menus and Ctrl/Cmd+K actions; duplicate and undo; small fixes.
3. v1.2: tokens and visual pass; layout cleanup and properties; search filters; tag management.

Prototype tasks are `V1.1-P01` to `P10` in `implementation-plan.md`. Product tasks are `V1.1-T01` to `T18`.

## Changes to existing documents

Applied: roadmap, implementation plan, PRD, ADR-0011, architecture, glossary, `questions.md` (Q-039).

Also applied for v1.1: `lucide-react` in `engineering-standards.md` §4.2, `specs/frontend.md` §8, the duplicate endpoint in `specs/api.md`. Applied for v1.2: the look in `specs/frontend.md` §3–4, the space home and tag endpoints in `specs/api.md`, the `TAG_CHANGE` job kind in `specs/database.md`.

## Further notes

- Later releases, outline only: v1.5 move in and capture, v1.6 finish collections, v1.7 households and small groups.
- Details filled in while writing, not discussed with the owner: the duplicate's title is "<title> (copy)"; the copy keeps tags; the Undo message stays for 10 seconds; image and link menu items as listed; the update filter is "updated since"; highlighting of unlisted languages; all icons switch in v1.1.
