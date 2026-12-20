# ADR-0002: Go for the API

- Status: Accepted
- Date: 2026-12-20
- Deciders: Owner, anthropic/claude-opus-5.5 (planning)

## Decision

The API is written in Go, using net/http with chi, pgx, sqlc and goldmark.

## Why

- Go has low idle memory (15–40 MB) and builds a static multi-arch binary, which suits Raspberry Pi and small VMs.
- Homelab projects use it widely (Gitea, Memos, Traefik), so contributors are easy to find.
- sqlc generates typed Go code from plain SQL and dbmate's `schema.sql`.

## Consequences

- Markdown is parsed in two languages: remark in the browser and goldmark on the server. A shared corpus (`testdata/markdown`) tests both. The server never re-serializes the body; it only extracts from and renders it.
- Real-time collaboration (Yjs) would need a separate Node service. It is deferred (ADR-0006).
