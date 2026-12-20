# ADR-0008: Collections: rows are pages, properties live in front-matter

- Status: Accepted
- Date: 2026-12-20
- Deciders: Owner, anthropic/claude-opus-5.5 (planning)

## Decision

A collection is a page whose child pages are its rows. Property values live in each row's front-matter. The typed schema and the saved views are stored in `collection_schemas` and `collection_views`, and are serialized into the collection page's `thicket:` front-matter key on export. v1.0 has table and board views with filter, sort and group, but no relations, rollups or formulas.

## Why

- Databases were the most-cited gap in self-hosted tools (9 of ~28 threads).
- Docmost put databases behind its paid tier.
- Notion's own data shows 39% of users edit databases.
- Obsidian Bases proves front-matter-backed databases work while keeping Markdown canonical.

## Consequences

- Queries run over `pages.properties` jsonb with a GIN index, compiled by a whitelisted builder (the only dynamic SQL in the codebase).
- Exports remain plain Markdown that Obsidian can read.
