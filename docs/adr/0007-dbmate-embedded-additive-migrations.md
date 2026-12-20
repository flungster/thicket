# ADR-0007: dbmate migrations embedded in the API; additive-only schema changes

- Status: Accepted
- Date: 2026-12-20
- Deciders: Owner, anthropic/claude-opus-5.5 (planning)

## Decision

Migrations are dbmate SQL files in `db/migrations`, embedded into the API binary (`db/embed.go`) and applied on startup under dbmate's advisory lock. The dbmate CLI is used in development and CI. Schema changes follow expand → migrate → contract; production never runs down-migrations.

## Why

- *arr-style "pull and restart" upgrades.
- The owner requires non-destructive, backward-compatible changes on databases that already hold data.
- Rolling back means running the previous image, which only works if migrations are additive.

## Consequences

- No separate migrate container.
- CI enforces the policy with migration lint, an upgrade-with-data test and an N-1 compatibility test.
- Contract steps (NOT NULL, drops) wait at least one minor release.
