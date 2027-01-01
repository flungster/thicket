# Changelog

All notable changes to Thicket are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [1.2.0] - 2027-01-01

A new look, search filters and tag management. One additive database
migration, applied at startup.

### Added

- Tag settings for admins: rename, merge and delete tags. A background job
  rewrites the pages that carry the tag, in every space.
- Search filters for space, tag and updated date, kept in the address.
- A space home with a find field, recently updated pages and the top-level
  pages with their page counts.
- Tooltips on icon-only buttons, on hover and keyboard focus.
- Add property in the page's menu.

### Changed

- New colors, spacing and type in both themes, and a new favicon. Dark is now
  the default theme; a theme you already chose is kept.
- The sidebar has New page and Search buttons at the top. The theme choice,
  profile and log out are in the user menu at its bottom.
- Pages and collections have their own drawn icons in every list.
- The properties panel is hidden when a page has no properties.
- Empty spaces and collections say what to do next, and loading screens show
  placeholders instead of text.

### Fixed

- **Turn into.** Heading 3 no longer joins the lines of text with line breaks,
  and Heading no longer garbles a block of HTML: both do nothing there. Toggle
  no longer nests a toggle inside another. A numbered list keeps its start
  number, and code block source is valid Markdown for code with backticks and
  link addresses with spaces or parentheses.
- **Slash menu.** Kinds that cannot be used at the caret are left out.
- **Lists.** A list item that starts with a heading or a list is saved
  correctly.
- **Block handle.** It can be reached with a mouse.
- **Accessibility.** The column resize handle of a collection reports its width.

### Known issues

- An editor that was open before a tag change can save the old tag back. The
  tag then shows in the list again and the change can be repeated.
- If the first run of a tag delete fails and waits for its retry, pages merged
  into that tag in the meantime lose it.

## [1.1.0] - 2026-12-31

Menus, a selection toolbar and table handles. No database migrations.

### Added

- Menus everywhere: a block menu for editor blocks, context menus for pages,
  spaces, favorites, recents, collection rows, view tabs and the top bar.
  Each opens by right-click, its `⋯` button, Shift+F10 or a long press;
  actions that cannot run are left out, and users without edit rights see no
  edit actions.
- A selection toolbar above selected editor text: bold, italic, strikethrough,
  inline code, link and turn into; `⌘K` edits a link or opens the quick
  switcher.
- Link editing through a dialog with an address rule that rejects unsafe
  addresses; pasting one URL over a selection links it.
- Row and column handles on tables with insert, delete, move and alignment
  menus, replacing the floating table toolbar.

### Fixed

- **Context menus.** A dialog opened from a menu no longer freezes the app
  after it closes. The Link menu is offered inside tables, and viewers get Open
  link and Copy link (plus Image actions) without edit rights. Long press on
  editor text keeps the system menu on touch devices.
- **Tables.** The row and column handles act only on the table they belong to,
  never on a different one.
- **Editor actions.** Turning a block into another kind keeps its text, links,
  images and wiki links, apart from the known issues below. Lists keep their
  nesting when they become another kind of list or are wrapped; Text and
  headings flatten it. Tables are never converted. Text turned into a code
  block keeps
  its formatting as Markdown source. Code block is not offered on lists,
  quotes, callouts and toggles, and it works on an empty line.
- **Undo.** Undoing a move back to the old parent works again, and restores the
  original position even when that sibling list was never loaded.
- **TopBar.** Rename focuses the page title instead of returning focus to the
  menu button. On phones the page actions are in the `⋯` menu, which stays on
  screen because long space and page names are cut short.
- **Links.** Copy link works over plain HTTP, and editing an existing link with
  `⌘K` or the toolbar prefills its address.
- **Menu details.** Keyboard shortcuts are shown where they apply, Link, Image
  and Table items carry their icons, and image Download checks the response
  before saving.
- **Collections.** Empty checkbox cells render an unticked box, right-clicking a
  cell being edited opens the paste menu instead of the Row menu, every row has
  its `⋯` button, and duplicating a view near the name limit succeeds with a
  truncated copy.
- **Selection toolbar.** It hides when the page scrolls, instead of staying
  behind away from the selected text.
- **Accessibility.** The collection view tabs keep only tab buttons inside their
  ARIA tab list, so the structure is valid for screen readers.

### Known issues

- Turning text with line breaks, including a multi-line code block, into
  Heading 3 joins the lines. Undo restores them.
- Turning a list that holds a toggle into a toggle shows the inner toggle as
  raw HTML after a reload.
- A list item that starts with a heading and also holds other text is saved
  wrongly when edited.
- With a mouse, the block handle at the left of the editor hides before it can
  be reached.

## [1.0.0] - 2026-12-29

First stable release. The application is the same as `1.0.0-rc.2`; the Compose
file now follows the `:1` release line.

### Known issues

- A release candidate install is not told that 1.0.0 is out. Upgrade it by
  hand.

## [1.0.0-rc.2] - 2026-12-29

Second release candidate, with the fixes from the pre-release review. Do not
use restore on `1.0.0-rc.1`: several of its failure paths lose data.

### Fixed

- **Restore.** A failed or interrupted restore now returns to the old data:
  attachments are no longer lost, the database is no longer stranded or
  dropped, and restoring the oldest `pre-restore` backup no longer deletes it.
  The documented CLI restore command now runs.
- **Upgrade backups.** Every upgrade attempt takes a pre-upgrade backup, and a
  failing upgrade no longer prunes away the last clean one. `thicket-api
  migrate` no longer times out on a large instance.
- **Backups and status.** Listing backups no longer reads every archive, the
  backup health check no longer turns green after a restart, and released
  images report their commit.
- **Web.** The maintenance screen appears for whoever starts a restore, the
  update notice returns for later releases, and Refresh on the Tasks page
  works.
- **Documentation and templates.** Corrected rollback and install guides,
  including that the stack listens on every interface; the Portainer and
  Unraid templates point at the 1.x line.

## [1.0.0-rc.1] - 2026-12-29

First release candidate. Everything below shipped across milestones M1–M7
(see the [roadmap](docs/roadmap.md) for the order and the reasoning); the
version numbers of the earlier alphas and betas are not listed individually.

Thicket is built for a home or local network. Exposing it to the public
internet is not supported yet.

### Added

- **Accounts and spaces.** Setup wizard, login, user invitations and signup
  modes; spaces with membership and roles, covered by an endpoint-by-role
  authorization matrix test.
- **Pages.** A drag-and-drop page tree inside each space; an editor with
  tables, callouts, toggles, a properties panel and a raw Markdown source
  mode; autosave that tells you when someone else changed the same page.
- **Linking.** `[[` wiki-style links that are anchored on page ids, so
  renaming never breaks them; backlinks on every page; tags and favourites.
- **Search.** Full-text search across everything you can read, built on
  Postgres' own text search and trigram matching (no separate search
  engine), plus a quick switcher.
- **Collections.** Notion-style databases from page properties, shown as
  tables with filter, sort and group; embeddable views; CSV
  import (can update matching rows) and export.
- **Sharing.** Publish a page together with its subpages as a read-only
  link, with an optional password and expiry; published pages are
  server-rendered.
- **History and trash.** Revision history with diff and restore; a trash
  bin; configurable retention purges.
- **Attachments and presence.** File attachments on pages, and an indicator
  of who else is editing.
- **Import and export.** Importers for Thicket ZIP (lossless), Markdown and
  Obsidian vaults; export to Markdown ZIP and HTML; PDF export through an
  optional Pandoc/Typst sidecar; scheduled Markdown export.
- **Backups.** Scheduled and manual backups with download and upload,
  restored through the UI or the CLI; a backup is taken automatically
  before every upgrade and restore, and restoring an older backup applies
  the migrations added since it was taken.
- **Operations.** System status pages with health checks and a jobs view;
  an update notice when a new release exists; every setting configurable in
  the UI.
- **Documentation and templates.** A user guide in `docs/user/` (install,
  reverse proxy, backups and restore, moving host, upgrading, Obsidian
  migration, settings reference, FAQ), an Unraid template and a Portainer
  stack file.

### Notes

- No Docker Hub images; images are published to the GHCR only.
- No AI features of any kind (see the README).

[Unreleased]: https://github.com/flungster/thicket/compare/v1.2.0...HEAD
[1.2.0]: https://github.com/flungster/thicket/releases/tag/v1.2.0
[1.1.0]: https://github.com/flungster/thicket/releases/tag/v1.1.0
[1.0.0]: https://github.com/flungster/thicket/releases/tag/v1.0.0
[1.0.0-rc.2]: https://github.com/flungster/thicket/releases/tag/v1.0.0-rc.2
[1.0.0-rc.1]: https://github.com/flungster/thicket/releases/tag/v1.0.0-rc.1