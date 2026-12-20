# ADR-0014: *arr-style deployment

- Status: Accepted
- Date: 2026-12-20
- Deciders: Owner, anthropic/claude-opus-5.5 (planning)

## Decision

The stack is three containers (`thicket-db` Postgres 18, `thicket-api`, `thicket-web`), two bind-mounted folders (`./data/postgres`, `./data/thicket`) and one required variable (`POSTGRES_PASSWORD`). Images support PUID/PGID/TZ, migrate the database on start, keep settings in the UI, generate secrets on first run, run built-in scheduled backups with UI restore, and include System pages.

## Why

- The owner wants Thicket to be as simple to stand up, upgrade and move as Sonarr/Radarr.
- Heavy multi-service stacks are a top complaint about competitors.

## Consequences

- The API image includes a `postgresql-client` matching the pinned Postgres major, for `pg_dump`/`pg_restore`.
- A Postgres major-version upgrade is the one documented manual step (backup → new stack → restore).
