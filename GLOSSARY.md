# Thicket — Glossary

_Status: v1.0 · 2026-12-21. The project's domain vocabulary. New terms are added as they crystallise; the decisions behind them are recorded in `docs/questions.md` (Q-014). Where one word has two accepted senses, both are listed._

## Editor

- **Undo / redo**: reversing and reapplying edits *within the current editing session* (⌘Z / ⌘⇧Z). Local and ephemeral: the history lives in the browser tab and is lost on reload. Contrast with **restore**, which is server-side and permanent.
- **Raw source mode**: editing a page's full Markdown file — front-matter included — in a CodeMirror view instead of the WYSIWYG editor (⌘/). Undo inside it is CodeMirror's own.
- **Slash menu**: the `/` menu that inserts blocks (headings, lists, callouts, toggles, tables, …). It is Thicket's block-discovery mechanism; right-click context menus and a selection formatting bubble menu are planned post-1.0.
- **Presence**: knowing who else has a page open right now. A heartbeat every 20 s feeds an in-memory map (page → user → last seen, editing flag); others see initials in the TopBar and an "also editing" banner. Presence is advisory: it never blocks editing or saving, is never stored in the database, and its only side effect is delaying the rename-propagation job for pages with an active editor.

## Users and access

- **Admin**: an account-level role — everything, in every space. Distinct from a space `OWNER`, whose authority stops at one space. The last active admin cannot be disabled or demoted.
- **Invite**: an admin-issued link (token stored hashed) that lets its recipient sign up with an invited role. It expires (1–30 days), is used once, and may be restricted to one email. An unknown, expired, used, revoked or email-mismatched invite all produce the same 403 with the same message, so nothing leaks which condition applied.
- **Signup mode**: the `auth.signup_mode` setting — `DISABLED` (no new accounts), `INVITE_ONLY` (default; a valid invite is required) or `OPEN` (anyone may sign up, with or without an invite).
- **Disabled user**: an account that can no longer sign in; disabling revokes its sessions. A disabled user cannot be added as a space member and does not count toward the last-owner rule.

## Spaces

- **Personal space**: the private space each new account gets. Admins can access it, like any space.
- **Member**: a user holding a space role in a space. Only the owner adds, changes or removes members; the last active owner cannot be removed or demoted.
- **Space role**: the per-space permission level — `OWNER` (full control including membership), `EDITOR` (create and edit pages; publish), `VIEWER` (read only). The space creator becomes `OWNER`.
- **Space visibility**: who may read a space. `PRIVATE` — members only. `MEMBERS` — every signed-in user can read, despite the name; membership is not required to read. The UI offers only these two; legacy `PUBLIC` behaves as `MEMBERS` and grants anonymous visitors nothing.

## Linking

- **Page link**: a link from one page to another, written `[[…]]` in Markdown. Not called a "wiki link" in docs or the UI.

## Publishing

- **Publish**: making a page and its subpages readable, read-only, by anyone who has the link, without an account. **Unpublish** ends it. Distinct from adding someone as a member of a space.
- **Published page**: a page that was published itself or sits under one that was. No other page is visible through the link.
- **Share**: the noun — the record of a published page: an unguessable token URL covering the page and its subpages, with an optional password and expiry. One live share per page; unpublishing soft-deletes it, and an expired share stays listed until then. The UI calls a share "published" and copies its URL verbatim. A token grants read access to the public HTML routes only, never to the app or API.

## History and retention

- **Revision**: a saved snapshot of a page — title, front-matter and content — recorded inside the save transaction (database spec §5).
- **Coalescing**: consecutive saves by the same author within 10 minutes update the newest live revision instead of inserting a new one; after 10 minutes, or by a different author, a new revision is created.
- **Restore** (one word, two operations): "restore" covers anything that brings something back; the UI disambiguates by location (Trash view vs History drawer), never by renaming one sense.
  - **Restore from trash**: undeleting a soft-deleted page and the descendants deleted with it. If the old parent is gone, the page returns to the space root. A page must be out of the trash before its revisions can be restored (409 otherwise).
  - **Restore a revision**: reverting a page's content to an earlier revision. It is a normal save: it creates a new version and a new revision; nothing is overwritten in place.
- **Trash**: pages that are soft-deleted (`deleted_at` set), whole subtree included. Restorable by an editor until purged.
- **Purge**: the *only* code path that hard-deletes rows — the daily retention job (database spec §12) or an explicit "delete forever" from the trash. A purge removes a page's revisions, links, tags and other derived rows with it.