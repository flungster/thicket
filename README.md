# Thicket

> A place to write and keep your notes and documents, on a server you own.

Thicket is an open-source system for taking notes and writing documents in
plain Markdown. You keep your own copy: it runs on hardware you buy, and
everything you write is stored as Markdown text with a small block of
metadata at the top of each page.

Pages link to each other with wiki-style links: typing `[[` while you write
suggests a page to link to, and each page lists the pages that link to it.
Links are anchored on page ids rather than titles, so renaming a page does
not break the links to it. Over time your notes grow into a web of linked
documents instead of a flat pile of files.

## Where things stand

**Release candidate.** Thicket 1.0 is feature-complete: accounts, spaces,
a Markdown editor with links, backlinks and search, collections, publishing,
import and export, and backups you can restore yourself. It has been through
seven review milestones and a fresh-machine documentation walkthrough. The
[roadmap](docs/roadmap.md) lists what comes next: signing in through another
account provider, offline editing, real-time collaboration. The user guide
lives in [docs/user/](docs/user/), and [CONTRIBUTING.md](CONTRIBUTING.md)
explains how work gets done here.

## No AI, for now

The current version has no AI features at all: nothing reads your notes,
summarises them, or answers questions about them. That is a starting point,
not a promise. Once the core feature set is finished it may be worth
plugging in an AI component for people who want one.

## The stack, in plain English

If you are thinking of reading or changing the code, here is what it is
built from and why:

- **API:** one Go program. It uses the standard library's HTTP server with
  the small `chi` router, and talks to Postgres through the `pgx` driver.
  The SQL is hand-written in one `query.sql` file per domain; `sqlc`
  generates typed Go from it. One small static binary is all you need to
  run the backend.
- **Database:** PostgreSQL 18. Full-text search and fuzzy matching use
  Postgres' own text-search and `pg_trgm` / `unaccent` extensions, so
  there is no separate search engine to run.
- **Front end:** a static React + TypeScript single-page app built with
  Vite. There is no Node.js server in production; Caddy serves the built
  files and forwards `/api` calls to the Go program.
- **Editor:** Milkdown (built on ProseMirror and Remark), wrapped in our
  own `packages/editor` adapter so the app does not depend on Milkdown's
  internals directly. Markdown is loaded and saved as text; the editor only
  shows it to you.
- **Migrations:** plain SQL files run by dbmate. The API applies them
  itself on startup, so a fresh install needs no manual step. Migrations
  only add things; changing existing data goes through a staged
  expand → backfill → contract process
  ([docs/engineering-standards.md §3](docs/engineering-standards.md)).
- **Nothing external:** no SaaS, no queue, no cache server. A full install
  is the Go API, the static web files, and Postgres.

## What Thicket 1.0 includes

Version 1.0 covers:

- a setup wizard, login, user invites, and per-space roles for a small
  family or team;
- pages organised in a drag-and-drop tree inside "spaces";
- an editor with tables, callouts, toggles and page properties, plus a raw
  Markdown source mode;
- autosave that tells you when someone else changed the same page;
- attachments, revision history with restore, and a trash bin;
- `[[` links, backlinks, tags and favourites;
- full-text search across every page you can read, plus a quick switcher;
- "collections": small databases built out of page properties, shown as
  tables or boards;
- pages you can publish with their subpages as a read-only link, with an
  optional password and expiry;
- import from other Markdown notes apps and export back to plain files,
  plus HTML export, and PDF export through a Pandoc/Typst sidecar;
- built-in backups you can restore through the UI or CLI.

Everything else on the [roadmap](docs/roadmap.md) — signing in through
another account provider, editing offline, editing together in real time —
is planned for after 1.0.

Thicket is built for a home or local network. Exposing it to the public
internet is not supported yet.

## Quick start

Needs Docker with the Compose plugin.

```sh
git clone https://github.com/flungster/thicket && cd thicket
git checkout v1.0.0-rc.2
# THICKET_VERSION pins the exact release images; :1 does not exist until v1.0.0.
POSTGRES_PASSWORD=change-me THICKET_VERSION=1.0.0-rc.2 docker compose -f deploy/compose.yaml up -d
```

Then open <http://localhost:8080> and follow the setup wizard. The user
guide in [docs/user/](docs/user/) covers installing behind a reverse proxy,
backups and restore, moving to a new host and upgrading.

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md). Agents working in this repository
start at [AGENTS.md](AGENTS.md).

## An AI-built project

Thicket is written by AI models working from the specs and decisions in
`docs/`, with a second model reviewing each milestone. Commits record the
task and the tool that produced them ([AGENTS.md §5](AGENTS.md)); the
repository deliberately does not try to record which model wrote a change,
because a harness cannot know that reliably
([docs/ai-workflow.md §3](docs/ai-workflow.md)).
Details in [docs/ai-workflow.md](docs/ai-workflow.md).

## License

[MIT](LICENSE)
