# ADR-0006: No real-time collaboration in v1; optimistic locking

- Status: Accepted
- Date: 2026-12-20
- Deciders: Owner, anthropic/claude-opus-5.5 (planning)

## Decision

Pages carry a `version`. Writes require `If-Match` and fail with 409 on conflict. A lightweight presence heartbeat shows who else is editing. CRDT collaboration (Yjs/Hocuspocus) is post-1.0 and optional.

## Why

- Collaboration was barely mentioned in community threads.
- About 48% of homelab setups serve 1–2 users.
- A CRDT server adds a stateful Node service and a second storage format.

## Consequences

- Conflicts are rare and resolved with a dialog. Drafts are kept in localStorage.
- Presence state lives in memory, so only one API instance is supported.
