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

**Pre-alpha.** Thicket is under active development and not usable yet. The
[roadmap](docs/roadmap.md) lists the milestones; [CONTRIBUTING.md](CONTRIBUTING.md)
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
  the small `chi` router, talks to Postgres through the `pgx` driver, and
  runs SQL that `sqlc` writes from hand-checked query files. One small
  static binary is all you need to run the backend.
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
  itself on startup, so a fresh install needs no manual step and an
  upgrade never rewrites old data.
- **Nothing external:** no SaaS, no queue, no cache server. A full install
  is the Go API, the static web files, and Postgres.

## What version 1.0 will include

The first release is planned to cover:

- a setup wizard, login, and per-space roles for a small family or team;
- pages organised in a drag-and-drop tree inside "spaces";
- an editor with tables, callouts, toggles and page properties;
- autosave that tells you when someone else changed the same page;
- attachments, revision history with restore, and a trash bin;
- `[[` links, backlinks, tags and favourites;
- full-text search across every page you can read, plus a quick switcher;
- "collections": small databases built out of page properties, shown as
  tables or boards;
- import from other Markdown notes apps and export back to plain files;
- built-in backups you can restore through the UI or CLI.

Everything else on the [roadmap](docs/roadmap.md) — signing in through
another account provider, editing offline, editing together in real time —
is planned for after 1.0.

## Quick start

Not available yet. Eventually:

```sh
git clone https://github.com/flungster/thicket && cd thicket
POSTGRES_PASSWORD=change-me docker compose up -d
```

Then open `http://localhost:8080`.

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md). Agents working in this repository
start at [AGENTS.md](AGENTS.md).

## An AI-built project

Thicket is written by AI models working from the specs and decisions in
`docs/`, with a second model reviewing each milestone. Every commit records
which model wrote it, so the history says exactly who (or what) built it.
Details in [docs/ai-workflow.md](docs/ai-workflow.md).

## License

[MIT](LICENSE)
