# Architecture Decision Records

New ADRs: copy the format of an existing one. Number sequentially and never renumber. To reverse a decision, add a new ADR that supersedes the old one, and set the old one's status to `Superseded by ADR-XXXX`.

| ADR | Title |
|---|---|
| [0001](0001-markdown-canonical-storage.md) | Markdown is the canonical storage format |
| [0002](0002-go-api.md) | Go for the API |
| [0003](0003-react-spa.md) | React + Vite static SPA served by Caddy |
| [0004](0004-editor-milkdown-behind-adapter.md) | Milkdown editor behind an adapter (confirmed by the M0 spike) |
| [0005](0005-postgres-only.md) | PostgreSQL 18 is the only datastore; search runs in Postgres behind an interface |
| [0006](0006-no-realtime-collab-v1.md) | No real-time collaboration in v1; optimistic locking |
| [0007](0007-dbmate-embedded-additive-migrations.md) | dbmate migrations embedded in the API; additive-only schema changes |
| [0008](0008-collections.md) | Collections: rows are pages, properties live in front-matter |
| [0009](0009-reference-tables.md) | Reference tables instead of enum types |
| [0010](0010-standard-columns-soft-delete-retention.md) | Standard columns, soft delete, and user-configurable retention |
| [0011](0011-auth-local-v1-sso-v11.md) | Local accounts in v1.0; Google/OIDC in v1.1 |
| [0012](0012-license-mit.md) | MIT license |
| [0013](0013-ai-provenance-and-review.md) | AI-driven development with recorded provenance |
| [0014](0014-arr-style-deployment.md) | *arr-style deployment |
| [0015](0015-backup-and-restore.md) | Backup archive and restore by database swap |
| [0016](0016-mcp-access-tokens.md) | Connected tools sign in with personal access tokens, not OAuth |
