# Thicket — Glossary

_Status: v1.0 · 2026-12-21. The project's domain vocabulary. New terms are added as they crystallise; the decisions behind them are recorded in `docs/questions.md` (Q-014). Where one word has two accepted senses, both are listed._

## Editor

- **Undo / redo**: reversing and reapplying edits *within the current editing session* (⌘Z / ⌘⇧Z). Local and ephemeral: the history lives in the browser tab and is lost on reload. Contrast with **restore**, which is server-side and permanent.
- **Raw source mode**: editing a page's full Markdown file — front-matter included — in a CodeMirror view instead of the WYSIWYG editor (⌘/). Undo inside it is CodeMirror's own.
- **Slash menu**: the `/` menu that inserts blocks (headings, lists, callouts, toggles, tables, …). It is Thicket's block-discovery mechanism; it inserts blocks, while the **block menu** acts on existing ones.
- **Action**: one thing a user can do to a target, such as "Duplicate" or "Turn into heading". The same action appears in every menu that offers it.
- **Context menu**: the menu of actions for what was right-clicked. The same menu opens from a ⋯ button.
- **Block menu**: the context menu of a block in the editor, also opened from the block's handle. **Turn into** changes a block's kind and keeps its text.
- **Selection toolbar**: the small bar over selected text, for formatting and links.
- **Duplicate**: make a copy of a page and its subpages beside the original. Links inside the copied set point to the copies. Not an export, and it carries no history, publishing or favorites.
- **Presence**: knowing who else has a page open right now. A heartbeat every 20 s feeds an in-memory map (page → user → last seen, editing flag); others see initials in the TopBar and an "also editing" banner. Presence is advisory: it never blocks editing or saving, is never stored in the database, and its only side effect is delaying the rename-propagation job for pages with an active editor.

## Users and access

- **Admin**: an account-level role — everything, in every space. Distinct from a space `OWNER`, whose authority stops at one space. The last active admin cannot be disabled or demoted.
- **Invite**: an admin-issued link (token stored hashed) that lets its recipient sign up with an invited role. It expires (1–30 days), is used once, and may be restricted to one email. An unknown, expired, used, revoked or email-mismatched invite all produce the same 403 with the same message, so nothing leaks which condition applied.
- **Signup mode**: the `auth.signup_mode` setting — `DISABLED` (no new accounts), `INVITE_ONLY` (default; a valid invite is required) or `OPEN` (anyone may sign up, with or without an invite).
- **Disabled user**: an account that can no longer sign in; disabling revokes its sessions. A disabled user cannot be added as a space member and does not count toward the last-owner rule.

## Connected tools

- **Connected tool**: an outside program, such as Claude Code or OpenCode, that uses Thicket through MCP on a user's behalf. It need not be an AI tool. Not called a "harness" or "agent" in docs or the UI.
- **Access token**: a named secret with an expiry that a user creates so a connected tool can act for them. It is personal, never more powerful than its user, and unrelated to the token in a share's address.

## Spaces

- **Workspace**: everything in one Thicket installation. It contains the spaces, users and tags.
- **Personal space**: the private space each new account gets. Admins can access it, like any space.
- **Member**: a user holding a space role in a space. Only the owner adds, changes or removes members; the last active owner cannot be removed or demoted.
- **Space role**: the per-space permission level — `OWNER` (full control including membership), `EDITOR` (create and edit pages; publish), `VIEWER` (read only). The space creator becomes `OWNER`.
- **Space visibility**: who may read a space. `PRIVATE` — members only. `MEMBERS` — every signed-in user can read, despite the name; membership is not required to read. The UI offers only these two; legacy `PUBLIC` behaves as `MEMBERS` and grants anonymous visitors nothing.

## Collections

- **Collection**: a page whose direct subpages are shown as rows with typed properties. Any page can be turned into one and back. Not called a "database" in the UI.
- **Row**: a page directly inside a collection. It is an ordinary page and may have subpages (which are not rows) or be a collection itself.
- **Property**: a named, typed value on a page. In a collection, the schema's properties are its **columns**. Removing a column hides its values; it does not erase them.
- **Option**: one of the allowed, colored values of a select, multi-select or status property. Renaming an option updates the rows that use it; deleting it leaves their values in place.
- **Status**: a select property that starts with Todo, Doing and Done. Nothing else sets it apart.
- **View**: a saved, shared way of looking at a collection: type (table or board), columns, filter, sort and grouping. Not to be confused with a page view (a visit).
- **Group**: the rows of a view that share one value of the property it is grouped by. "No value" is the group for rows without one.
- **Board**: a view that shows rows as cards, with one board column per group. Moving a card to another column changes its property. A board column is a group, not a property. Boards are planned for v1.6.
- **Manual order**: the hand-made order of a collection's rows, used by views without a sort. One per collection, not per view.
- **Embedded view**: a collection's view shown inside another page. The collection decides who can see and edit it, not the page around it.

## Linking

- **Page link**: a link from one page to another, written `[[…]]` in Markdown. Not called a "wiki link" in docs or the UI.
- **Tag**: a label on a page, shared by the whole workspace: the same name in two spaces is the same tag. People only see tags and counts from pages they can read. A collection's `tags` column shows and edits these same tags.

## Publishing

- **Publish**: making a page and its subpages readable, read-only, by anyone who has the link, without an account. **Unpublish** ends it. Distinct from adding someone as a member of a space.
- **Published page**: a page that was published itself or sits under one that was. No other page is visible through the link.
- **Share**: the noun — the record of a published page: an unguessable token URL covering the page and its subpages, with an optional password and expiry. One live share per page; unpublishing soft-deletes it, and an expired share stays listed until then. The UI calls a share "published" and copies its URL verbatim. A token grants read access to the public HTML routes only, never to the app or API.

## History and retention

- **Revision**: a saved snapshot of a page — title, front-matter and content — recorded inside the save transaction (database spec §5).
- **Coalescing**: consecutive saves by the same author within 10 minutes update the newest live revision instead of inserting a new one; after 10 minutes, or by a different author, a new revision is created.
- **Restore** (one word, three operations): "restore" covers anything that brings something back; the UI disambiguates by location (Trash view, History drawer, Backups page), never by renaming one sense. A backup restore is always labelled "Restore backup".
  - **Restore from trash**: undeleting a soft-deleted page and the descendants deleted with it. If the old parent is gone, the page returns to the space root. A page must be out of the trash before its revisions can be restored (409 otherwise).
  - **Restore a revision**: reverting a page's content to an earlier revision. It is a normal save: it creates a new version and a new revision; nothing is overwritten in place.
  - **Restore a backup**: replacing the whole installation with the contents of a backup. Everything created or changed since is gone; a single page or space cannot be restored this way.
- **Trash**: pages that are soft-deleted (`deleted_at` set), whole subtree included. Restorable by an editor until purged.
- **Purge**: the *only* code path that hard-deletes rows — the daily retention job (database spec §12) or an explicit "delete forever" from the trash. A purge removes a page's revisions, links, tags and other derived rows with it.
## Import and export

- **Export**: a copy of content made to be read or used elsewhere: a page, a page and its subpages, a space or the whole workspace. It carries content and its arrangement, not history, members, published links, favorites or trash. Contrast with **backup**.
- **Backup**: a copy of the whole installation, made to be restored into Thicket. An export is not a backup.
- **Import**: adding content from a Thicket export or another tool. It always creates new pages; it never updates or merges existing ones. CSV import into a collection is the one exception: it can update matching rows.
- **Round trip**: exporting, importing and exporting again gives the same content and arrangement. Only IDs and timestamps may differ.
