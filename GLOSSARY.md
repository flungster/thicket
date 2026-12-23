# Thicket — Glossary

_Status: v1.0 · 2026-12-21. The project's domain vocabulary. New terms are added as they crystallise; the decisions behind them are recorded in `docs/questions.md` (Q-014). Where one word has two accepted senses, both are listed._

## Editor

- **Undo / redo**: reversing and reapplying edits *within the current editing session* (⌘Z / ⌘⇧Z). Local and ephemeral: the history lives in the browser tab and is lost on reload. Contrast with **restore**, which is server-side and permanent.
- **Raw source mode**: editing a page's full Markdown file — front-matter included — in a CodeMirror view instead of the WYSIWYG editor (⌘/). Undo inside it is CodeMirror's own.
- **Slash menu**: the `/` menu that inserts blocks (headings, lists, callouts, toggles, tables, …). It is Thicket's block-discovery mechanism; right-click context menus and a selection formatting bubble menu are planned post-1.0.
- **Presence**: knowing who else has a page open right now. A heartbeat every 20 s feeds an in-memory map (page → user → last seen, editing flag); others see initials in the TopBar and an "also editing" banner. Presence is advisory: it never blocks editing or saving, is never stored in the database, and its only side effect is delaying the rename-propagation job for pages with an active editor.

## Spaces

- **Personal space**: the private space each new account gets. Admins can access it, like any space.

## Linking

- **Page link**: a link from one page to another, written `[[…]]` in Markdown. Not called a "wiki link" in docs or the UI.

## Publishing

- **Publish**: making a page and its subpages readable, read-only, by anyone who has the link, without an account. **Unpublish** ends it. Distinct from adding someone as a member of a space.
- **Published page**: a page that was published itself or sits under one that was. No other page is visible through the link.

## History and retention

- **Revision**: a saved snapshot of a page — title, front-matter and content — recorded inside the save transaction (database spec §5).
- **Coalescing**: consecutive saves by the same author within 10 minutes update the newest live revision instead of inserting a new one; after 10 minutes, or by a different author, a new revision is created.
- **Restore** (one word, two operations): "restore" covers anything that brings something back; the UI disambiguates by location (Trash view vs History drawer), never by renaming one sense.
  - **Restore from trash**: undeleting a soft-deleted page and the descendants deleted with it. If the old parent is gone, the page returns to the space root. A page must be out of the trash before its revisions can be restored (409 otherwise).
  - **Restore a revision**: reverting a page's content to an earlier revision. It is a normal save: it creates a new version and a new revision; nothing is overwritten in place.
- **Trash**: pages that are soft-deleted (`deleted_at` set), whole subtree included. Restorable by an editor until purged.
- **Purge**: the *only* code path that hard-deletes rows — the daily retention job (database spec §12) or an explicit "delete forever" from the trash. A purge removes a page's revisions, links, tags and other derived rows with it.