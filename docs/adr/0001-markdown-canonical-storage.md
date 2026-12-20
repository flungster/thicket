# ADR-0001: Markdown is the canonical storage format

- Status: Accepted
- Date: 2026-12-20
- Deciders: Owner, anthropic/claude-opus-5.5 (planning)

## Decision

Thicket stores each page's body as Markdown text (`pages.content_md`) and its front-matter as the exact YAML text the user wrote (`pages.frontmatter_raw`). Everything else is derived and can be rebuilt: `properties` jsonb, the search vector, `page_links`, `page_tags`, rendered HTML, and editor state.

## Why

- Users' most-cited reason for leaving Notion is lock-in and lossy export. Markdown is the format this audience already uses: Stack Overflow 2025 had 34.8% using Markdown files, and Obsidian led the selfh.st survey.
- Competitors (Outline, Docmost, AFFiNE, AppFlowy, La Suite Docs) store editor JSON or CRDT binaries and treat Markdown as a lossy export.

## Consequences

- The editor must round-trip Markdown faithfully, so an editor spike (M0) and a golden corpus are required.
- Storing raw front-matter keeps files byte-identical on export. `properties` is a parsed copy kept in sync in the same transaction.
- Features that need structure Markdown lacks are expressed as Markdown extensions that degrade gracefully (wiki links, GitHub alerts, fenced `thicket-view` blocks).
