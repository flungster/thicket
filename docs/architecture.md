# Thicket — Architecture

_Status: Draft v0.4 · 2026-12-20_

> **Detailed, binding specs now live in `docs/specs/`** (database, api, markdown, collections, frontend, configuration), and decisions are recorded in `docs/adr/`. This document is the overview. Where it differs from a spec, the spec wins.
- _v0.2 added Collections (§7a), an editor adapter boundary, and large-page/table performance measures._
- _v0.3 applies `engineering-standards.md`: standard timestamp/soft-delete columns, reference tables instead of enums, non-destructive migrations, *arr-style deployment (migrations embedded in the API, no migrate container), and local-only auth for v1.0._

## 1. Principles

1. **Markdown is canonical.** The database stores Markdown text; everything else (HTML, search index, links, editor state) is derived.
2. **Few moving parts.** Required runtime = web + api + postgres. Everything else is an optional compose profile.
3. **Separated components, one repo.** Independent build/version boundaries per app; released together under one version tag.
4. **Boring, durable tech.** Postgres, Go, plain SQL, React, and proven libraries only (standards §4).
5. **Every feature works for self-hosters with zero external services.**
6. **Dead-simple operations.** Stand up, upgrade, back up and move like the *arr apps (standards §6).
7. **The schema only grows.** Migrations are additive and backward compatible (standards §3).

## 2. Language and framework choices

| Component | Choice | Why |
|---|---|---|
| API | **Go** (net/http + chi, pgx, sqlc, goldmark) | ~15–40 MB idle, static multi-arch binary, strong homelab contributor base (Gitea, Memos, Traefik), sqlc generates typed Go directly from dbmate's `schema.sql` |
| Web app | **TypeScript + React + Vite** (static SPA) | Largest editor and contributor ecosystem; no Node runtime in production |
| Editor | **Milkdown/Crepe** (ProseMirror + remark) + **CodeMirror 6** source mode, behind a `packages/editor` adapter | Remark-native Markdown with `preserveSource`; TipTap is the fallback. The adapter (load Markdown, emit Markdown, insert link, register node views) limits the impact of Milkdown's single-maintainer risk |
| Web serving | **Caddy** container serving the SPA and reverse-proxying `/api` | Tiny, single config, handles compression/caching |
| Database | **PostgreSQL 18** with `citext`, `pg_trgm`, `unaccent` | User preference; built-in `uuidv7()`; FTS + trigram removes need for a search engine |
| Migrations | **dbmate** (CLI for dev/CI; Go library with `embed.FS` inside the API at runtime) | User preference; plain SQL; API self-migrates on startup like the *arr apps |
| Export sidecar (optional) | **Pandoc + Typst** container with a tiny HTTP wrapper (Go) | PDF export without a 1 GB LaTeX image |
| Collab (post-1.0, optional) | **Node + Hocuspocus (Yjs)** | Only mature Yjs server; isolated so the core stays Go |

Alternatives considered: Rust API (lighter but slower contributor onboarding and builds); TypeScript API (shared editor code, but 3–5x RAM, no single binary); SvelteKit (leaner, smaller editor ecosystem); BlockNote (self-described lossy Markdown); Meilisearch (extra service, unnecessary at homelab scale).

## 3. Runtime topology

```
               ┌──────────────── reverse proxy (user's Traefik/Caddy/NPM) ───────────────┐
               │                                                                         │
         ┌─────▼──────┐   /api/*    ┌──────────────────┐   SQL    ┌──────────────────┐
Browser ─►  web       ├────────────►    api (Go)       ├─────────►  postgres         │
         │  (Caddy +  │             │ • migrates DB on │          │ ./data/postgres  │
         │   SPA)     │             │   startup        │          └──────────────────┘
         └────────────┘             │ • jobs, backups  │
                                    └──┬────────┬──────┘
                                       │        │ ./data/thicket  (attachments, backups, exports)
                              optional │        ▼
                              HTTP     ▼
                              ┌───────────┐
                              │ export    │  (profile: export)
                              │ pandoc+   │
                              │ typst     │
                              └───────────┘
                  [post-1.0 profile: collab (Hocuspocus) ◄─ WebSocket via web]
```

### compose.yaml

The full reference compose file is in `engineering-standards.md` §6. It has three services (`thicket-db`, `thicket-api`, `thicket-web`), two bind-mounted folders (`./data/postgres`, `./data/thicket`) and one required variable (`POSTGRES_PASSWORD`). The optional `thicket-export` service is enabled with `--profile export`.

### Startup and upgrade sequence (api)

1. Wait for Postgres (retry with backoff).
2. Take dbmate's Postgres advisory lock and apply pending embedded migrations (`THICKET_AUTO_MIGRATE=true`, the default). If the database's schema is newer than this binary knows, start anyway as long as it is within the same major version (migrations are additive), and log a warning.
3. Generate first-run secrets if absent (stored in `settings`).
4. Serve. `/readyz` reports ready only after step 2 completes.

Upgrade = `docker compose pull && docker compose up -d`. Rollback within a major = pin the previous tag.

## 4. Repository layout

```
thicket/
├── apps/
│   ├── api/                 Go module: cmd/thicket-api, internal/{http,auth,pages,links,search,files,export,share}
│   │   └── internal/db/     sqlc-generated code (from db/schema.sql + queries/*.sql)
│   ├── web/                 React + Vite SPA (src/editor, src/routes, src/api client)
│   └── export/              Go HTTP wrapper around pandoc + typst (Dockerfile FROM pandoc/core)
├── packages/
│   ├── markdown/            Shared TS: remark plugins for [[wikilinks]], callouts; golden corpus
│   ├── editor/              Editor adapter interface + Milkdown implementation (swappable)
│   └── api-schema/          OpenAPI 3.1 spec (source of truth) → generated TS client
├── db/
│   ├── migrations/          dbmate: YYYYMMDDHHMMSS_<verb>_<object>.sql (up + down); embedded into the api binary
│   ├── schema.sql           committed dbmate dump (CI verifies)
│   ├── embed.go             tiny Go package: //go:embed migrations/*.sql (imported by the api via go.work)
│   └── fixtures/            seeded previous-release snapshots for upgrade-with-data tests
├── tools/
│   ├── refgen/              generates Go consts + TS unions from ref_* tables
│   └── migration-lint/      rejects destructive statements (standards §3.5)
├── deploy/
│   ├── compose.yaml         production example
│   ├── compose.dev.yaml     dev overrides (hot reload, mailpit, exposed pg)
│   └── .env.example
├── docs/                    research, PRD, architecture, ADRs, user docs
│   └── adr/
├── testdata/markdown/       round-trip corpus shared by Go and TS tests
├── .github/workflows/       ci.yaml, release.yaml (buildx multi-arch)
├── Makefile / Taskfile.yml  dev, test, gen, migrate targets
└── README.md, LICENSE, CONTRIBUTING.md, SECURITY.md
```

Versioning: single semver tag (`v0.3.0`) builds all images with the same tag. Components keep independent Dockerfiles and test suites.

## 5. API design

- REST + JSON under `/api/v1`, defined in **OpenAPI 3.1** (`packages/api-schema`). Go handlers implement it (oapi-codegen strict server or hand-written + contract tests); TS client generated for the web app.
- Auth: session cookie (HttpOnly, SameSite=Lax) for the SPA. `Authorization: Bearer` personal tokens for scripts are post-1.0.
- Concurrency: `PUT /pages/{id}` requires `If-Match: <version>`; returns `409` with the current version on conflict. Client shows a merge/diff dialog.
- Key resources: `spaces`, `pages`, `pages/{id}/revisions`, `pages/{id}/backlinks`, `search`, `files`, `shares`, `users`, `invites`, `settings`, `backups`, `system`, `exports`, `imports`.
- Public routes: `/share/{token}` (published page and subpages, server-rendered HTML from goldmark — fast, SEO-friendly, no SPA required).
- Background jobs (exports, imports, trash purge, revision pruning): a Postgres-backed queue (`jobs` table with `FOR UPDATE SKIP LOCKED`) inside the api process. No Redis.

## 6. Data model (initial)

Conventions (full rules in `engineering-standards.md` §1–2):
- **Standard columns.** Every table marked `[std]` has `id uuid pk (UUIDv7)`, `created_at`, `updated_at` (trigger-maintained) and `deleted_at` (soft delete).
- **Reference tables.** `ref_*` tables have only `key text pk (UPPERCASE)` and `description`. Other tables point at them through `*_key` columns.
- **Uniqueness.** Unique rules apply to live rows only (partial indexes `WHERE deleted_at IS NULL`).

Overview only. **The exact DDL and migration order are in `specs/database.md`.**

```
-- Reference tables (key, description) — seeded by migrations
ref_user_role, ref_signup_mode, ref_space_visibility, ref_space_role, ref_job_kind, ref_job_status,
ref_link_kind, ref_property_type, ref_view_type, ref_filter_operator,
ref_sort_direction, ref_option_color, ref_export_scope, ref_export_format, ref_import_source
(v1.1: ref_auth_provider)

-- Identity & settings
users [std]          email citext, username citext, display_name, password_hash,
                     role_key → ref_user_role, disabled_at null
                     live-unique(email), live-unique(username)
user_identities [std] (v1.1) user_id, provider_key → ref_auth_provider, issuer, subject
sessions [std]       user_id, token_hash bytea, expires_at, user_agent, ip    -- logout = soft delete; purged after retention
invites [std]        token_hash, role_key → ref_user_role, expires_at, used_by null, created_by
settings [std]       key text, value jsonb, updated_by                       -- UI-managed settings + generated secrets
                     live-unique(key)

-- Content
spaces [std]         slug, name, icon, visibility_key → ref_space_visibility, created_by
                     live-unique(slug)
space_members [std]  space_id, user_id, role_key → ref_space_role
                     live-unique(space_id, user_id)
pages [std]          space_id, parent_id null → pages, position text /*fractional key*/,
                     title, icon, content_md text /*body*/,
                     frontmatter_raw text /*exact YAML; canonical*/,
                     properties jsonb /*parsed copy for querying*/,
                     is_collection bool, version int,
                     search tsvector GENERATED (title 'A' || content_md 'B'),
                     created_by, updated_by
                     idx: GIN(search), GIN(title gin_trgm_ops), (space_id, parent_id, position), GIN(properties jsonb_path_ops)
collection_schemas [std]  page_id → pages, schema jsonb /*[{key,name,type_key,options}]*/, version
                          live-unique(page_id)
collection_views [std]    collection_page_id → pages, name, view_type_key → ref_view_type,
                          position, definition jsonb /*filters, sort, group_by, columns, widths*/

-- Derived & supporting
page_links [std]     source_page_id, target_page_id null, target_title, link_kind_key → ref_link_kind
                     live-unique(source_page_id, link_kind_key, target_title)   -- reconciled by diff on save
tags [std]           name citext, live-unique(name)
page_tags [std]      page_id, tag_id, live-unique(page_id, tag_id)
page_revisions [std] page_id, title, frontmatter_raw, content_md, author_id   -- immutable; coalesced (>10 min or new author)
attachments [std]    page_id null, sha256, mime, size, filename, storage_key, created_by
shares [std]         token, page_id, password_hash null, expires_at null, created_by   -- unpublish = soft delete
jobs [std]           job_kind_key → ref_job_kind, job_status_key → ref_job_status,
                     payload jsonb, run_at, attempts, last_error
favorites [std]      user_id, page_id, live-unique(user_id, page_id)
page_views [std]     user_id, page_id, viewed_at                              -- recents; purged after retention
```

Notes:
- Tree: adjacency list + recursive CTEs for breadcrumbs/subtrees (fast enough at this scale; moves touch one row). Revisit `ltree` only if profiling demands it. Soft-deleting a page soft-deletes its subtree in the same transaction; restore reverses it.
- `user_identities` and `ref_auth_provider` are added in v1.1 (new table plus new reference rows). `users.password_hash` is already nullable for future SSO-only users, so no change to `users` is needed.
- Retention purges are the only hard deletes. Every window is admin-configurable (`retention.*` settings; `specs/database.md` §12).

## 7. Markdown pipeline

| Concern | Where | How |
|---|---|---|
| Editing | Browser | Milkdown parses Markdown → ProseMirror; serializes back with `preserveSource` |
| Custom syntax | Shared | `[[Title|uuid]]`, `![[embed]]`, `> [!NOTE]` callouts, `<details>` toggles; YAML front-matter for properties |
| Link extraction | API (Go/goldmark + custom extension) | On save: parse, rebuild `page_links`, update tags |
| Rendering (share/export/HTML) | API (goldmark + bluemonday sanitizer + chroma highlighting) | Public pages and HTML export |
| Front-matter | API on save/export; editor shows it as the properties panel, not as text | `pages.frontmatter_raw` holds the exact YAML as written and is canonical; `pages.properties` is a parsed copy kept in sync in the same transaction. Raw-source edits parse raw → jsonb. Properties-panel and cell edits patch the YAML in place (`go.yaml.in/yaml/v4` node API: only the edited key's node is replaced, other lines are kept verbatim) → jsonb. Export emits `---\n{frontmatter_raw}---\n{content_md}`, so files round-trip byte-for-byte |
| Large pages | Browser | Measure with a 500 KB fixture in CI; if needed, lazy node views for images/code blocks and debounced serialization |
| Fidelity guarantee | CI | Shared `testdata/markdown` corpus: TS round-trip (parse→serialize = identity) and Go extraction tests |

Renames: since links carry the UUID, renaming only updates display text lazily (a background job rewrites `[[Old|id]]` → `[[New|id]]` in linking pages, creating no new revisions for that rewrite).

## 7a. Collections (lightweight databases)

Modelled on Obsidian Bases, adapted for a multi-user server with schemas.

- **Rows are pages.** A row is a child page of a collection page. Its property values are stored in `pages.properties` (jsonb) and serialized as YAML front-matter when exported or edited in source mode. The body stays ordinary Markdown.
- **Schema and views** are stored in `collection_schemas` and `collection_views` for fast querying. They are serialized into the collection page's front-matter under a `thicket:` key (`schema:` and `views:`), so a Markdown export round-trips the whole database. On import, that key re-creates the rows in these tables.
- **Querying:** the view definition compiles server-side into SQL over `pages` (`parent_id = $collection`, `properties->>'status' = ...`, typed casts per schema, `ORDER BY`, keyset pagination), using a whitelisted operator set rather than raw expressions. A GIN `jsonb_path_ops` index serves equality and containment filters; add expression indexes per hot property later if needed.
- **Editing a cell** is `PATCH /pages/{id}/properties` with `If-Match`. It updates jsonb, bumps the version, and writes a revision on the normal coalescing rules.
- **Type changes** run a background job that coerces or flags values, and never deletes data silently.
- **Board view** is a table view grouped by a select/status property; dragging a card is a property PATCH. Ordering within a column follows the view's sort, or else the row pages' `position`, shared by all views.
- **Relations (post-1.0):** a property of type `relation` holds a list of page ids, serialized as `[[Title|id]]` in front-matter and indexed through `page_links` with `link_kind_key = 'PROPERTY'`, so backlinks work for free.
- **Frontend:** virtualized grid (e.g. TanStack Table + TanStack Virtual) with server-side filter/sort/paging; never load every row into the browser.

## 8. Search

- `pages.search` generated tsvector (`simple` + `unaccent` config by default; configurable language).
- `GET /search?q=` → `websearch_to_tsquery`, `ts_rank_cd`, `ts_headline` snippets, permission filter join.
- `GET /pages/lookup?q=` (quick switcher / `[[`) → `pg_trgm` similarity on title + prefix match, boosted by recent views.
- Postgres is the only backend in v1.0. It is expected to meet the NFR targets at homelab scale (≤100k pages).

### 8.1 Search abstraction (pluggable engine later)

A thin seam is built now so an external engine can be added later without touching handlers, the editor or authorization. The second backend itself is **not** built for v1.0.

```go
type Searcher interface {
    Search(ctx, q Query) (Results, error)        // full text: query, filters, scope, paging → ids, snippets, highlights
    Suggest(ctx, q SuggestQuery) ([]Hit, error)  // titles: quick switcher and [[ autocomplete
    Index(ctx, docs ...Doc) error                 // upsert
    Delete(ctx, ids ...uuid.UUID) error
    Reindex(ctx, progress func(done, total int)) error
}
```

Rules that keep the seam honest:
1. **All search goes through `Searcher`.** No handler or other package may query `pages.search` or `pg_trgm` directly. Link autocomplete and the quick switcher use `Suggest`.
2. **Postgres stays authoritative for permissions.** Callers pass a `Scope` (allowed space ids, plus share-token scope). The Postgres backend joins on it; an engine backend filters on an indexed `space_id` attribute, and the API re-checks returned ids against Postgres before responding.
3. **Engine-neutral query model.** A plain query string plus structured filters (space, tags, author, updated range, collection, deleted=false). Nothing Postgres-specific (tsquery syntax) leaks into the API.
4. **Sync via a transactional outbox.** Saves already run in a transaction; they also insert a `SEARCH_INDEX` job in `jobs`. For Postgres the job is a no-op (the generated column updates itself). For an engine, a worker pushes `Index`/`Delete`. Results are eventually consistent (sub-second); a `thicket search reindex` command rebuilds from Postgres at any time, so the engine is always disposable.
5. **One contract test suite** runs against every backend (ranking-tolerant assertions: expected ids present, permissions enforced, deletes respected).
6. **Config:** `THICKET_SEARCH_BACKEND=postgres` (default). Engines are opt-in compose profiles; if the engine is unreachable, search fails loudly. It does not silently fall back to Postgres, which would mask a stale index.

Candidate future backends:

| Option | Type | Notes |
|---|---|---|
| Meilisearch | Separate service (Rust, MIT) | Best typo tolerance and "search-as-you-type" feel; ~100–300 MB RAM |
| Typesense | Separate service (C++, GPL-3) | Similar; RAM-resident index |
| Bleve | **Embedded Go library** | No extra container; index on a volume; only works with a single api instance |
| ParadeDB `pg_search` | Postgres extension (BM25) | Better ranking while staying in Postgres; requires a custom Postgres image |

Reasons that would justify adding an engine (decide from user feedback, not speculatively): typo tolerance, better relevance ranking, CJK/multilingual tokenization, faceting, or searching attachment text (PDF/DOCX).

## 9. Auth and permissions

**v1.0: local accounts only, kept simple.**
- First-run setup wizard creates the admin account.
- Email (or username) + password login; argon2id hashes; login rate limiting; HttpOnly session cookie backed by the `sessions` table.
- Signup mode in Settings (`ref_signup_mode`): `INVITE_ONLY` (default; admin creates invite links), `OPEN`, or `DISABLED`.
- No SMTP required. Password reset is done by an admin in the UI, or with `thicket-api user reset-password <email>` via `docker exec`. Email-based reset is post-1.0 and optional.
- Users can change their own password and display name; admins can disable users.

**Post-1.0 (planned, additive):**
- **Google login (v1.1, very soon after 1.0)**, implemented as generic OIDC (`coreos/go-oidc` + `x/oauth2`) with Google as the first preset. The same code then covers Authentik, Authelia, Keycloak and Pocket ID with no extra work, which matters to this audience (selfh.st: authentik 722, Authelia 390, Pocket ID 310).
- Trusted reverse-proxy header auth.
- Personal API tokens.

**Authorization:** single Go `authz` package; every query filters by space membership/visibility. A share token grants read-only access to a published page and its subpages.

## 10. Files

`BlobStore` interface (`Put/Get/Delete/Stat`). Drivers: `local` (default, content-addressed `sha256/ab/cd/...` on a volume) and `s3`. Markdown references files as `/api/v1/files/{id}/{filename}` so backends can change without rewriting content. Export rewrites these to relative `attachments/` paths.

## 11. Export / import

- Built into api: Markdown ZIP (tree → folders, `[[links]]` → relative `.md` links plus preserved `[[…]]` syntax option, front-matter with id/tags/properties), self-contained HTML.
- Optional `export` service: api posts Markdown + assets, receives PDF (Typst engine). UI hides PDF if the service isn't configured.
- Import pipelines run as jobs: Thicket ZIP, generic Markdown folder, Obsidian vault (Notion export ZIP after v1.0).

## 12. Security

Strict CSP from Caddy; sanitized HTML everywhere; CSRF token for cookie-authenticated mutations; SSRF-safe (no server-side URL fetching in v1); upload size limits & MIME sniffing; images run as non-root; `SECURITY.md` with disclosure process; dependency scanning (govulncheck, npm audit, Trivy) in CI.

## 13. Observability & ops

- `/healthz` (liveness) and `/readyz` (DB reachable, migrations applied); JSON logs via `slog`; optional `/metrics` (Prometheus).
- **System pages in the UI** (*arr-style): status, versions, schema version, DB size, health checks, background tasks, recent logs, "update available" notice (GitHub releases check, opt-out).
- **Built-in backups:** a scheduled `BACKUP` job writes `pg_dump` (custom format) + an attachments archive to `/data/backups` (default daily, keep 7). Backups are also taken before upgrades and restores, can be downloaded and restored from the UI or with `thicket-api restore <file>`, and restore loads into a new database that replaces the live one (ADR-0015). The api image ships a `postgresql-client` that matches the pinned Postgres major.
- **Optional scheduled Markdown export** to `/data/exports` for human-readable backups.

## 14. Testing strategy

- Go: unit + integration tests against real Postgres (testcontainers or CI service) loaded from `db/schema.sql` via `dbmate load`.
- Web: Vitest for units; Playwright E2E against the full compose stack.
- Markdown golden corpus shared across Go and TS.
- CI checks: `dbmate --strict up` then `git diff --exit-code db/schema.sql`; `sqlc diff`; `refgen` output unchanged; OpenAPI client regenerated with no diff; lint (golangci-lint, eslint, prettier).
- Migration safety (standards §3.5): migration lint, upgrade-with-data test from the previous release's seeded snapshot, and N-1 compatibility test (previous release's API tests against the new schema).
- Reference-table test: Go/TS constants equal `SELECT key FROM ref_*`.

## 15. Architecture Decision Records

All decisions are recorded in `docs/adr/` (ADR-0001 to ADR-0014; index in `docs/adr/README.md`). These include MIT licensing (ADR-0012), AI provenance (ADR-0013) and *arr-style deployment (ADR-0014).
