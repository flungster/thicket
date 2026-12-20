# ADR-0005: PostgreSQL 18 is the only datastore; search runs in Postgres behind an interface

- Status: Accepted
- Date: 2026-12-20
- Deciders: Owner, anthropic/claude-opus-5.5 (planning)

## Decision

Postgres 18 stores all data, runs full-text search (a tsvector with the `thicket_search` configuration) and fuzzy title matching (pg_trgm), and hosts the job queue. No NoSQL database, Redis or search engine is used. Search goes through a Go `Searcher` interface so an engine can be added later as an option.

## Why

- The data is relational: tree, memberships, links, revisions and shares.
- Saves need multi-table transactions.
- dbmate supports only SQL databases.
- MongoDB needs AVX or ARMv8.2 and is SSPL-licensed.
- Postgres full-text search is fast at homelab scale (≤100k pages).
- Postgres 18 provides `uuidv7()`.

## Consequences

- Three containers in total.
- A future Meilisearch or Bleve backend plugs into `Searcher` through a `SEARCH_INDEX` outbox job.
- SQLite remains a possible later option and is not planned.
