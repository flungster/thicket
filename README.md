# Thicket

> Self-hosted, Markdown-first notes and docs for homelabs. No AI features. MIT licensed.

Thicket is a Notion-style workspace that stores everything as **plain Markdown**. It makes linking pages as easy as searching, offers simple databases built on page properties, and deploys with one `docker compose up` on homelab hardware. Every feature is in the free edition: no open-core, no paid tiers, no AI.

**BookStack-simple to deploy, Outline-pleasant to use, Obsidian-portable data.**

## Features

- Markdown-first: pages are Markdown files in the database with YAML front-matter; export is a folder of `.md` files
- Easy linking: `[[` autocomplete, backlinks, rename-safe links
- Full-text search, quick switcher, tags, favorites
- Tables, callouts, toggles, properties
- Lightweight databases (Collections) with table and board views
- Revisions, trash, and admin-configurable retention
- Spaces, user roles, and public share links
- Import from Obsidian/Markdown and Notion; export to Markdown, HTML and PDF

## Status

**Pre-alpha.** Thicket is under active development and not usable yet. See the [roadmap](docs/roadmap.md) for milestones.

## Quick start

Not available yet. Eventually:

```sh
git clone https://github.com/flungster/thicket && cd thicket
POSTGRES_PASSWORD=change-me docker compose up -d
```

Then open `http://localhost:8080`.

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md). Agents working in this repository start at [AGENTS.md](AGENTS.md).

## An AI-driven project

Thicket is built by AI models working from a set of written specs and decisions, with a second model reviewing each milestone. Every commit records which model wrote it, so the project's history says exactly who (or what) built it. Details in [docs/ai-workflow.md](docs/ai-workflow.md).

## License

[MIT](LICENSE)
