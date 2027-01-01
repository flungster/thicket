# Thicket — Implementation Plan (task list)

_Status: v1.0 · 2026-12-20. This is the execution backbone for the implementer model. The milestone overview and rationale are in `roadmap.md`; the process is in `ai-workflow.md`; the rules are in `AGENTS.md`._

## How to read a task

```
### M1-T05 Title  [complex] [review]
- [ ] done
- Reads: the only documents/sections to load
- Do: what to build (exact paths)
- Done when: verifiable acceptance criteria (all must hold, plus `make check`)
```
- **[complex]**: run the implementer with high reasoning effort; consider splitting.
- **[review]**: the reviewer model checks this task's commits right after it lands (`ai-workflow.md` §4).
- Tasks within a milestone are ordered; do them in order unless noted "parallel-safe".
- `S§n` = `engineering-standards.md` section n. `DB§n` = `specs/database.md` section n. `API§n` = `specs/api.md`. `MD§n` = `specs/markdown.md`. `COL§n` = `specs/collections.md`. `FE§n` = `specs/frontend.md`. `CFG§n` = `specs/configuration.md`.

## Toolchain (pinned decisions)

| Tool | Version/choice |
|---|---|
| Go | latest stable (≥ 1.25), modules; workspace `go.work` with `apps/api`, `apps/export`, `db`, `tools/*` |
| Node | current LTS; package manager **pnpm** with workspaces (`apps/web`, `packages/*`) |
| Postgres | 18 (`postgres:18-alpine`) |
| dbmate | v2 (CLI in dev/CI; library in api) |
| sqlc | latest v1, engine `postgresql`, schema `db/schema.sql`, queries `apps/api/internal/*/query.sql`, output into each domain package (`internal/<domain>/db/`) |
| oapi-codegen | strict-server + chi + models → `apps/api/internal/openapi/gen.go` |
| openapi-typescript / openapi-fetch | → `apps/web/src/api/schema.d.ts` |
| Lint | golangci-lint (default + `errorlint`, `gosec`, `revive`), ESLint (typescript-eslint, react-hooks), Prettier |
| CI | GitHub Actions |
| Images | `ghcr.io/flungster/thicket-api`, `thicket-web`, `thicket-export` |

---

# M0 — Foundations & editor spike

Goal: an empty but production-shaped skeleton (builds, migrates, runs, tested, CI), plus the editor decision.

### M0-T01 Repository bootstrap and provenance tooling
- [x] done
- Reads: AGENTS.md §5, ai-workflow.md §3
- Do:
  - `git init` (if needed), `.gitignore` (Go, Node, `data/`, `.env`), `.editorconfig`, `.gitattributes` (`* text=auto eol=lf`).
  - `README.md` (project pitch from `prd.md` §1, status "pre-alpha", quick start placeholder, license MIT, "AI-driven project" note linking `docs/ai-workflow.md`), `CONTRIBUTING.md` (commit format, trailers, `make hooks`), `SECURITY.md` (report via GitHub private advisories), `CODE_OF_CONDUCT.md` (Contributor Covenant 2.1).
  - `.githooks/prepare-commit-msg` (POSIX sh) filling `AI-Tool` from `git config thicket.ai.tool`. It does not fill or rewrite `AI-Model` / `AI-Model-Alias`: authorship is not tracked (ai-workflow.md §3.1, Q-013). Skip when the commit source is `merge` or `squash` and the trailers are present.
  - `.githooks/commit-msg` (POSIX sh) enforcing the AGENTS.md §5 trailer rules: only `Task` is required, and nothing rejects or fills a model trailer.
  - `make hooks` installs the hooks and, if `thicket.ai.tool` is unset, prints the `git config thicket.ai.tool …` command to run.
  - `scripts/ai-provenance-report.sh [range]` printing a Markdown table (task → commits, files changed, insertions, deletions) using `git log --format='%H%x09%(trailers:key=Task,valueonly,separator=%x2C)'` and `--numstat`.
  - `docs/questions.md` (header + template from ai-workflow.md §5), `docs/reviews/README.md` (template from ai-workflow.md §4.3).
- Done when: with `thicket.ai.tool` configured, a commit containing only `Task:` gets `AI-Tool` added; a commit missing `Task` is rejected; the report script prints a table for the repo.

### M0-T02 Monorepo toolchain and Makefile
- [x] done
- Reads: AGENTS.md §8, architecture.md §4
- Do: `go.work`; `apps/api/go.mod` (module `github.com/flungster/thicket/apps/api`); `pnpm-workspace.yaml`; root `package.json` (scripts delegate to workspaces); `Makefile` with every target in AGENTS.md §8 (targets that need later code may print "not yet implemented" and exit 0, except `check`, which runs whatever exists); `.tool-versions` or `mise.toml` pinning Go/Node/pnpm; `deploy/compose.dev.yaml` with Postgres 18 on `localhost:5432` (user/pass/db `thicket`).
- Done when: `make dev` starts Postgres; `make check` runs and passes on the empty skeleton.

### M0-T03 Baseline migrations
- [x] done
- Reads: DB§0, DB§1, S§1–3
- Do: migrations DB§1.1–1.3 (three files, in order); `db/embed.go` (`package db; //go:embed migrations/*.sql; var Migrations embed.FS`) with its own `go.mod`; `make migrate` runs `dbmate --url $DEV_DATABASE_URL --migrations-dir db/migrations --schema-file db/schema.sql up`; commit `db/schema.sql`.
- Done when: `make migrate` on an empty DB succeeds and is idempotent; `db/schema.sql` is committed; `dbmate rollback` works for each file in dev.

### M0-T04 refgen and reference consistency test  [complex]
- [x] done
- Reads: S§2, DB§0
- Do: `tools/refgen` (Go) parses `db/migrations/*.sql` for `CREATE TABLE ref_*` and `INSERT INTO ref_* … VALUES (…)` and emits:
  - `apps/api/internal/ref/ref_gen.go`: one `type X string` per table, constants `XKey…`, `func (x X) Valid() bool`, `func AllX() []X`. Type names: `ref_space_role` → `SpaceRole`; constant names: `SpaceRoleOwner`; `MULTI_SELECT` → `PropertyTypeMultiSelect`.
  - `packages/api-schema/ref.gen.ts`: `export const SpaceRole = ["OWNER", …] as const; export type SpaceRole = typeof SpaceRole[number];`
  - Wire into `make gen`. Add `apps/api/internal/ref/ref_integration_test.go` (build tag `integration`) asserting `AllX()` equals `SELECT key FROM ref_x ORDER BY key` for every ref table (table list discovered from `information_schema`).
- Done when: generated files exist and are committed; editing a seed without regenerating fails `make check` (drift check); the integration test passes.

### M0-T05 Migration lint and soft-delete query lint
- [x] done
- Reads: S§1.2, S§3.3–3.5, DB§11
- Do: `tools/migration-lint` (Go): scans migrations newer than the latest release tag (or all, if no tag) and fails on `DROP TABLE`, `DROP COLUMN`, `RENAME`, `ALTER COLUMN … TYPE`, `SET NOT NULL` not preceded in the same file by `VALIDATE CONSTRAINT`, `DELETE FROM ref_`, `CREATE TYPE … AS ENUM`, unless the file contains `-- contract: <reason>`. Also checks that every `CREATE TABLE` (except `ref_*`) declares `id`, `created_at`, `updated_at`, `deleted_at` and a `set_updated_at` trigger. `tools/query-lint`: for every sqlc query in `apps/api/internal/**/query.sql` that references a standard table, require `deleted_at IS NULL` or `-- allow-deleted:`. Both wired into `make lint`, with unit tests using fixture files.
- Done when: fixtures with violations fail and clean fixtures pass; the real repo passes.

### M0-T06 API skeleton
- [x] done
- Reads: CFG§1.1, API§1.2, API§2.1, S§5, ADR-0007
- Do: `apps/api/cmd/thicket-api/main.go` with subcommands `serve` (default), `migrate`, `version` (stdlib `flag`, no CLI framework). Packages:
  - `internal/config`: env parsing with `caarlos0/env`.
  - `internal/logx`: slog setup, JSON/text, plus a ring-buffer handler (1,000 lines) for later.
  - `internal/database`: pgx pool, wait-for-DB with backoff (max 60 s), embedded migrations via the dbmate library with `db.Migrations`, advisory lock, `Ready()` flag.
  - `internal/httpx`: router (chi), middleware (request ID, real IP from trusted proxies, slog access log, panic recovery, `CrossOriginProtection`, security headers), error envelope helpers and codes (API§1.2), JSON helpers.
  - `/healthz`, `/readyz`. Graceful shutdown on SIGTERM (10 s).
- Done when: `make dev` runs the api; `/readyz` is 200 after migrations; unknown `/api/v1/x` returns the 404 envelope; unit tests cover the error helpers and config parsing.

### M0-T07 sqlc, settings service and integration-test harness
- [x] done
- Reads: CFG§2, DB§1.3, DB§11, S§5
- Do: `sqlc.yaml`; `internal/testdb` helper (testcontainers Postgres 18; applies migrations once per package with the dbmate library; each test runs in a fresh database cloned from a template DB for speed); `internal/setting`: `query.sql` (get, upsert, list), typed getters with defaults from CFG§2 (`definition.go`), validation per key, secret generation on first start (`secret.session_pepper`, 32 random bytes, base64).
- Done when: integration tests for settings pass (defaults returned without rows; upsert; validation errors; secrets never listed by `List()`).

### M0-T08 OpenAPI skeleton and code generation
- [x] done
- Reads: API§1
- Do: `packages/api-schema/openapi.yaml` (OpenAPI 3.1; servers `/api/v1`; components: `Error` envelope, `User`, `Space`, `PageSummary`, `Page` from API§1.7; only `/healthz`-equivalent or a placeholder path for now); oapi-codegen config producing a strict server; mount the generated handler under `/api/v1` with an empty implementation struct; openapi-typescript generation into `apps/web/src/api/schema.d.ts`; `make gen` runs both; drift check in `make check`.
- Done when: generation is reproducible and the drift check fails on manual edits.

### M0-T09 Web skeleton
- [x] done
- Reads: FE§1, FE§3, FE§4
- Do: Vite + React + TS app; Tailwind with the FE§4 tokens only; shadcn-style primitives (Button, Input, Label, Dialog, DropdownMenu, Tooltip, Toast) in `components/ui`; React Router with the FE§2 route table (placeholder screens); TanStack Query provider; `api/client.ts` (openapi-fetch, ApiError class mapping the envelope); `AppShell` (sidebar + top bar + canvas, collapsible sidebar, theme toggle); ESLint, Prettier, Vitest with one component test.
- Done when: `make dev` serves the shell at `localhost:5173` with dark/light switching; lint and tests pass.

### M0-T10 Container images and compose  [review]
- [x] done
- Reads: S§6, CFG§1, ADR-0014
- Do:
  - `apps/api/Dockerfile`: multi-stage; build static binary (`CGO_ENABLED=0`); runtime `alpine` with `postgresql18-client`, `su-exec`, `tzdata`, `ca-certificates`; entrypoint script applies `PUID`/`PGID`, `chown`s `/data` only if the owner differs, then `su-exec` to run `thicket-api serve`; `HEALTHCHECK` on `/healthz`.
  - `apps/web/Dockerfile`: build with pnpm; runtime `caddy:2-alpine` with `Caddyfile` (serve SPA with `try_files {path} /index.html`; reverse proxy `/api/*`, `/share/*`, `/healthz`, `/readyz` to `{$THICKET_API_UPSTREAM}`; gzip/zstd; CSP header `default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'`); runs as non-root honoring `PUID`/`PGID`.
  - `deploy/compose.yaml` exactly as S§6; `deploy/README.md` quick start.
- Done when: `docker compose -f deploy/compose.yaml up` on a clean machine serves the shell at `:8080` with only `POSTGRES_PASSWORD` set; data lands in `./data`; restart is clean.

### M0-T11 CI pipeline
- [x] done
- Reads: S§3.5, S§4.1, ai-workflow.md §3.2
- Do: `.github/workflows/ci.yaml` on push/PR: `Task:` trailer check for the pushed range (no model trailers are checked or filled); Go lint/test/integration (Docker available on GitHub runners for testcontainers); web lint/test; `make gen` drift; `dbmate up` + `git diff --exit-code db/schema.sql` (dbmate has no `--strict` flag; Q-002); migration-lint and query-lint; license check against the ADR-0012 allow-list (`scripts/check-licenses-go.sh` over `go-licenses csv`; `scripts/check-licenses-web.sh` over `pnpm licenses list`; Q-002); `govulncheck`; Trivy image scan (non-blocking until M7). `.github/workflows/release.yaml` on tag `v*`: buildx multi-arch (amd64, arm64) push to GHCR with tags `X.Y.Z`, `X.Y`, `X`, `latest` (only for non-prerelease). Renovate config (`renovate.json`, weekly, grouped).
- Done when: CI is green on `main`. (The `v0.0.1-rc.1` release-workflow test is deferred to the first real release; Q-003.)

### M0-T12 Editor spike and adapter  [complex] [review]
- [x] done
- Reads: ADR-0004, FE§6, MD§1, MD§3
- Do:
  - `testdata/markdown/` corpus of ≥ 50 files: headings, nested lists, task lists, tables (alignment, inline code, escaped pipes), code fences, quotes, callouts, `<details>`, wiki links (both forms), embeds, `thicket-view` fences, images, hard breaks, HTML entities, long (500 KB) document, front-matter cases (`frontmatter/` subfolder for the Go tests in M1-T09).
  - `packages/editor`: the adapter interface (FE§6) and a Milkdown/Crepe implementation with wiki-link and callout support stubs.
  - Vitest round-trip harness: load → serialize without edits must be byte-identical; scripted edit of one block must change only that block.
  - Run the same harness against a throwaway TipTap implementation in `spikes/tiptap/` (deleted after the decision).
  - Measure typing latency on the 500 KB file in Playwright.
  - Write `docs/spikes/editor.md` with results; update ADR-0004 status/notes only if TipTap wins.
- Done when: the report exists with numbers; the chosen editor passes 100% of unchanged round-trips (any exceptions are listed and accepted by the reviewer); the adapter package builds and is imported by the web app on a test route.

**Gate R0** — milestone review, then tag `m0-done`.

---

# M1 — Core notes (v0.1 alpha)

Goal: one user can set up Thicket and take real notes daily.

### M1-T01 Identity migrations
- [x] done
- Reads: DB§2
- Do: migration DB§2.1; `make migrate && make gen`.
- Done when: schema committed; refgen output unchanged (no new ref tables); lints pass.

### M1-T02 Auth core: passwords, sessions, middleware  [complex] [review]
- [x] done
- Reads: API§1.5, API§1.6, DB§2, DB§11
- Do: `internal/auth`:
  - argon2id hash/verify (PHC encode/decode, constant-time compare, parameters from API§1.5);
  - session create (random 32 bytes, sha256 stored, expiry from `auth.session_days`), lookup with sliding `last_seen_at` (≤ 1 write per 5 min), revoke (soft delete), revoke-all-except;
  - cookie set/clear helpers;
  - middleware that loads the user into the context (`auth.UserFrom(ctx)`) and rejects disabled users;
  - rate limiter keyed by IP and identifier;
  - `RequireAuth` and `RequireAdmin` helpers.
- Done when: unit tests (hash/verify, PHC parsing, limiter) and integration tests (session lifecycle, expiry, disabled user rejected) pass.

### M1-T03 Setup and auth endpoints
- [x] done
- Reads: API§2.2, CFG§2
- Do: OpenAPI paths for API§2.2; handlers in `internal/auth` and `internal/setup`. Setup runs in one transaction under `pg_advisory_xact_lock` and creates the admin with role `ADMIN`, sets `workspace.name` and ensures secrets. Add middleware returning 503 `SETUP_REQUIRED` for authenticated routes until setup is done. Add CLI `thicket-api user reset-password <email|username>`, which prints a generated temporary password.
- Done when: integration tests cover setup once/twice (409), login by email and username, wrong password/unknown user both 401, logout, `/me`, password change revoking other sessions, and the CLI command.

### M1-T04 Web: setup, login, auth guard
- [x] done
- Reads: FE§2, FE§3
- Do: `features/setup` (single-page wizard: workspace name, then admin account), `features/auth` (login form, logout in user menu, profile page with name and password change), route guard (`/api/v1/me` query; 401 → `/login?next=`; 503 `SETUP_REQUIRED` → `/setup`).
- Done when: Playwright e2e "fresh install → setup → lands in app → logout → login" passes.

### M1-T05 Content migrations
- [x] done
- Reads: DB§3.1
- Do: migration DB§3.1.
- Done when: committed and lints pass.

### M1-T06 Fractional index package
- [x] done
- Reads: DB§3.1 (`position`), S§4.2 (last paragraph)
- Do: `internal/fracindex`: `KeyBetween(a, b string) (string, error)` and `NKeysBetween(a, b string, n int)` implementing the base-62 algorithm compatible with rocicorp/fractional-indexing (ASCII digits `0-9A-Za-z`, integer-part prefix scheme). Port its published test vectors as table tests.
- Done when: all vectors pass; fuzz test (`go test -fuzz`) confirms `a < KeyBetween(a, b) < b` under byte-wise ordering.

### M1-T07a Spaces service and authz foundation  [review] (split from M1-T07)
- [x] done
- Reads: API§1.6, API§2.3 (without members endpoints), DB§3.1
- Do: `internal/authz` Checker with `CanReadSpace`, `CanEditSpace`, `CanOwnSpace`, `CanReadPage`, `CanEditPage` (by page → space) and a per-request cache; `internal/space` service: list, create (creator becomes `OWNER` in `space_members`), get, patch, delete (soft, cascading pages with the same timestamp). Slug derivation and de-duplication.
- Done when: table-driven authz tests (admin / owner / editor / viewer / non-member × visibility) and service integration tests pass.

### M1-T07b Spaces API endpoints  [review] (split from M1-T07)
- [x] done
- Reads: API§2.3 (without members endpoints)
- Do: OpenAPI paths for `/spaces`, handlers wired to the space service; 404 for inaccessible spaces, 403 for visible-but-not-editable, 409 on slug conflict.
- Done when: endpoint integration tests pass (list/create/get/patch/delete incl. the authz statuses), plus `make check`.

### M1-T08a Pages service: create, get, delete  (split from M1-T08)
- [x] done
- Reads: API§1.4, API§2.4 (except `/properties` and `/raw`), DB§3.1, DB§11
- Do: page queries (sibling positions, breadcrumb recursive CTE, subtree collect) and `internal/page` service: create (position via fracindex `NKeysBetween`; retry once on the sibling-unique violation), get (breadcrumbs, `version` for `ETag`), soft delete of page + subtree with one timestamp.
- Done when: service integration tests for create-after/last ordering, unique-violation retry, breadcrumbs, subtree delete.

### M1-T08b Pages service: update, move, children  (split from M1-T08)
- [x] done
- Reads: API§1.4, API§2.4, DB§3.1
- Do: `internal/page` service: update with `If-Match` (version check → 409, missing → 428; front-matter validation via M1-T09 → 400 on `frontmatterRaw`), move (subtree check, cross-space move updates `space_id` for the subtree, position via fracindex), tree children with `hasChildren` ordered by position.
- Done when: service integration tests including 409/428, move-into-own-subtree rejection, cross-space subtree move, sibling ordering.

### M1-T08c Pages API endpoints  [complex] (split from M1-T08)
- [x] done
- Reads: API§1.4, API§2.4 (except `/properties` and `/raw`)
- Do: OpenAPI paths for `/pages`, `/pages/{pageId}` and `/spaces/{spaceId}/tree`; handlers wired to the page service and authz (create/get/update/move/delete/tree); `ETag`/`If-Match` handling.
- Done when: endpoint integration tests for each endpoint including 404/403/409/428 paths, plus `make check`.

### M1-T09 Front-matter package
- [x] done
- Reads: MD§2, MD§2.2
- Do: `internal/frontmatter`: `Split(file string) (fm, body string)`; `Join(fm, body string) string`; `Parse(fm string) (map[string]any, error)` (mapping only; ISO dates kept as strings; JSON-safe values only); `Patch(fm string, set map[string]any, unset []string) (string, error)` using `go.yaml.in/yaml/v4` nodes with the textual fallback. Tests driven by `testdata/markdown/frontmatter/*.md` + `*.expected.*` files.
- Done when: all corpus cases pass, including comment preservation, untouched-line byte equality, and invalid YAML errors.

### M1-T10a Web: spaces sidebar and page tree  [complex] (split from M1-T10)
- [x] done
- Reads: FE§3, FE§7, API§2.3, API§2.4
- Do: `features/spaces`: space list in the sidebar with a create-space dialog; `features/tree`: lazy children via `/spaces/{id}/tree`, expand state in `localStorage`, `+` new child, `⋯` rename/delete, keyboard navigation per FE§7 (`role="tree"`); breadcrumbs in TopBar; `/s/:spaceSlug` space home; `/` redirects to the first space.
- Done when: unit tests for the hooks and Playwright: create space → create nested pages → order survives reload.

### M1-T10b Web: tree drag and drop  [complex] (split from M1-T10)
- [x] done
- Reads: FE§3, API§2.4
- Do: dnd-kit (approved, standards §4.2) reorder/re-parent on the tree rows calling `/move`, optimistic update with rollback on error; extend the Playwright spec with drag to reorder and re-parent.
- Done when: Playwright: drag to reorder and re-parent → reload keeps the order.

### M1-T11a Editor: M1 slash menu  [complex] (split from M1-T11)
- [x] done
- Reads: FE§6
- Do: slash menu in `packages/editor` over `@milkdown/plugin-slash` with the M1 items (Text, Heading 1–3, Bulleted list, Numbered list, To-do list, Quote, Code block, Divider, Table, Image/File upload) and GFM tables; menu opens on `/`, filters by typing, keyboard navigation.
- Done when: editor package tests cover item filtering and insertion round-trips; manual check in the editor test route.

### M1-T11b Web: page screen with autosave and conflicts  [complex] (split from M1-T11)
- [x] done
- Reads: FE§6, API§1.4
- Do: `features/pages/page-screen.tsx`: title field (Enter moves focus to body), icon slot, `ThicketEditor`; autosave per FE§6 (1s debounce, serialized saves, status indicator, localStorage draft); conflict dialog with "Reload theirs" and "Keep mine" ("Compare" arrives in M3).
- Done when: Playwright: type → wait → reload shows content; two browser contexts editing produce the conflict dialog; the draft survives a forced offline save failure.

### M1-T12a Files API: blob store, upload and download  [review] (split from M1-T12)
- [x] done
- Reads: API§2.5, MD§4, ADR-0005
- Do: OpenAPI `/files` + `/files/{fileId}/{filename}`; `internal/file`: `BlobStore` interface (`Put(ctx, r) (sha256, size, key, err)`, `Open(ctx, key)`, `Delete(ctx, key)`) with the `local` implementation (write to temp file, hash while copying, atomic rename into the content-addressed path `<data>/files/sha256/<hh>/<hh>/<hex>`); upload handler (size limit → 413, MIME sniffing + deny-list → 415, filename sanitization, attachment row); download handler with authz via the owning page and the headers from API§2.5.
- Done when: integration tests (dedup of identical uploads, size limit 413, denied type 415, viewer can read and non-member gets 404, headers correct).

### M1-T12b Web: upload wiring in the editor  (split from M1-T12)
- [x] done
- Reads: API§2.5, MD§4
- Do: page screen wires `onUploadFile` to `POST /files` (multipart `file` + `pageId`); editor pastes/drops images as `![alt](/api/v1/files/<id>/<filename>)` links that render in the page.
- Done when: e2e: paste image → visible after reload.

### M1-T12 Attachments  [review]
- [x] done (split into M1-T12a/T12b)
- Reads: API§2.5, MD§4, ADR-0005
- Do: `internal/file`: `BlobStore` interface (`Put(ctx, r) (sha256, size, key, err)`, `Open(ctx, key)`, `Delete(ctx, key)`) with the `local` implementation (write to temp file, hash while copying, atomic rename into the content-addressed path); upload handler (size limit, MIME sniffing, filename sanitization, attachment row); download handler with authz via the owning page and the headers from API§2.5. Editor `onUploadFile` wiring with paste and drop.
- Done when: integration tests (dedup of identical uploads, size limit 413, denied type 415, viewer can read and non-member gets 404, headers correct); e2e: paste image → visible after reload.

### M1-T13a Page views and recent pages  [complex] (split from M1-T13)
- [x] done
- Reads: DB§3.2, API§2.4 (`/me/recent`)
- Do: migration DB§3.2; upsert on page GET; `/me/recent`; sidebar "Recent" section (5 items).
- Done when: tests pass; recent list updates on navigation.

### M1-T13b Emoji icon picker  (split from M1-T13)
- [x] done
- Reads: FE§3
- Do: emoji icon picker as an in-house component (curated ~200 common emoji in `features/pages/emoji.ts`, a search box filtering by name, and a "remove" option; no dependency).
- Done when: unit tests pass for filtering and selection.

### M1-T14 Markdown corpus tests in CI and alpha e2e smoke
- [x] done
- Reads: MD§1
- Do: wire the editor round-trip harness into `make test`; Playwright smoke suite running against the compose stack in CI (`make e2e`).
- Done when: CI runs both; tag `v0.1.0-alpha.1` builds images (owner tags).

**Gate R1** — milestone review, then tag `m1-done`.

---

# M2 — Linking & search (v0.2)

### M2-T00 Strict-server port (Q-007=A, R1-F18)
- [x] done
- Reads: API§1.1
- Do: switch the oapi-codegen config to `strict-server: true`, port every handler in `internal/api` to the generated strict-server interface (no hand-parsed JSON bodies; move-body and multipart routes per API§2.5), keep typed responses, and keep the error mapping centralised (Q-009). Run before M2-T01 so no new handlers are added on the old shape.
- Done when: `decodeJSON` and hand-written body structs are gone; `make check` and `make e2e` pass.

### M2-T01 Linking migrations
- [x] done
- Reads: DB§4
- Do: migrations DB§4.1, DB§4.2; `make gen`.
- Done when: committed; refgen emits `LinkKind`.

### M2-T02 Go Markdown package: links and tags extraction  [complex]
- [x] done
- Reads: MD§3.1, MD§3.2, MD§3.5, MD§2.1
- Do: `internal/markdown`: goldmark extension parsing `[[…]]`, `![[…]]` and `thicket-view` fences into AST nodes; `Extract(body string, properties map[string]any) Extracted{Links []Link{Kind, TargetID *uuid, Title}, Tags []string}` (tags from `properties["tags"]`, string or list, trimmed, deduplicated case-insensitively). Tests from `testdata/markdown/links/`.
- Done when: all corpus link cases pass (resolved, unresolved, Obsidian alias, escaped lookalikes, links in code spans/blocks ignored).

### M2-T03 Save pipeline: reconcile links and tags
- [x] done
- Reads: DB§11 (rules 6), MD§3.1 (resolution), API§2.4 (PUT)
- Do: in `page.Service.Update`/`Create`, inside the transaction: extract → resolve unresolved titles (same space first, then readable spaces) → reconcile `page_links` and `page_tags`/`tags` by diff. On page create or rename, resolve other pages' unresolved links whose `lower(target_title)` matches.
- Done when: integration tests cover add, remove and re-add (no duplicate rows; `deleted_at` cleared on re-add), resolution order, and late resolution on page creation.

### M2-T04 Job queue, worker and scheduler  [complex] [review]
Split into sub-tasks (size guard); M2-T04 itself is done when both land.
- [x] M2-T04a queue + worker
  - [x] done
  - Reads: DB§1.3, DB§11 (rule 5)
  - Do: `internal/job`:
    - `Enqueue(ctx, tx, kind, payload, runAt)`;
    - a worker pool (2 goroutines) claiming per DB§11.5;
    - handler registry by `ref.JobKind`;
    - retry with exponential backoff (30 s × 2^attempt, max 1 h) up to `max_attempts`, then `FAILED`;
    - shutdown that waits for running jobs (30 s) and returns unfinished ones to `QUEUED`.
  - Done when: integration tests cover claim exclusivity with 2 workers, retry/backoff, and failure after max attempts.
- [x] M2-T04b scheduler
  - [x] done
  - Reads: DB§11, CFG§2 (retention/backup/export times)
  - Do: a scheduler goroutine (1-minute tick) that enqueues daily jobs at configured `HH:MM` in `TZ`, deduplicated by checking for an existing job for that day (payload `{"scheduledFor":"YYYY-MM-DD"}`).
  - Done when: integration test covers scheduler dedup.

### M2-T05 Rename propagation job
- [x] done
- Reads: MD§3.1 (rename propagation)
- Do: on title change, enqueue `RENAME_LINKS {pageId, oldTitle, newTitle}`; the handler rewrites `[[Old|id]]` → `[[New|id]]` in live linking pages' `content_md` (regex anchored on the UUID), without bumping `version` or creating revisions, and skips pages with active presence (retry in 10 min, max 6) once presence exists (M3).
- Done when: integration test renames a page linked from 3 pages and all display texts update.

### M2-T06 Searcher interface and Postgres backend  [complex]
Split into sub-tasks (size guard); M2-T06 itself is done when both land.
- [x] M2-T06a Searcher seam: Search and Suggest
  - [x] done
  - Reads: architecture.md §8–8.1, API§2.6
  - Do: `internal/search`: `Searcher` interface exactly as architecture §8.1 (Search/Suggest wired; Index/Delete/Reindex land in T06b); `Scope` built by `authz` (space IDs readable by the caller). Postgres `Search` uses `websearch_to_tsquery('thicket_search', q)`, `ts_rank_cd`, and `ts_headline` with `StartSel=<mark>, StopSel=</mark>, MaxFragments=2, MaxWords=20, MinWords=8` (escape the text before marking: run `ts_headline` over HTML-escaped content via a new `html_escape` SQL function). `Suggest` uses a prefix match (`title ILIKE q || '%'`) unioned with trigram `similarity(title, q) > 0.2`, ordered by prefix-first, then similarity, then the caller's `viewed_at`. Contract test suite in `search/searchertest` (reusable for future engines).
  - Done when: contract tests pass; permission tests prove pages in unreadable spaces never appear.
- [x] M2-T06b Index, Delete, Reindex and the SEARCH_INDEX outbox
  - [x] done
  - Reads: architecture.md §8 (rule 4)
  - Do: implement `Index`/`Delete`/`Reindex` on the Postgres backend (no-ops where the generated column is authoritative, real work for trigram bookkeeping if any), and the transactional outbox: page saves also insert a `SEARCH_INDEX` job in `jobs` (no-op handler for Postgres).
  - Done when: integration test proves a save enqueues the SEARCH_INDEX job and Reindex completes.

### M2-T07 Search endpoints and web search UI
Split into sub-tasks (size guard); M2-T07 itself is done when both land.
- [x] M2-T07a Search and suggest endpoints
  - [x] done
  - Reads: API§2.6, architecture.md §8
  - Do: OpenAPI paths `GET /api/v1/search` and `GET /api/v1/pages/suggest` plus generated types; `internal/search` handlers implementing the generated strict-server methods (search via the Searcher, suggest via prefix/similarity with the recent-pages fallback for an empty `q`); wire into the composite server; integration tests.
  - Done when: integration tests cover search results with snippets and cursors, suggestions with the recent-pages fallback, and permission filtering.
- [x] M2-T07b Web search UI
  - [x] done
  - Reads: API§2.6, FE§2, FE§5
  - Do: web `features/search`: `/search` results page (snippets rendered from `<mark>`-only HTML), quick switcher with `cmdk` (⌘K / ⌘P, recent pages when empty, "Search for '…'" action, "New page" action).
  - Done when: Playwright: create pages → ⌘K finds by partial title → Enter opens; full search shows highlighted snippets.

### M2-T08 Editor: `[[` link autocomplete and link rendering
- [x] done (split into T08a + T08b below)
- Reads: FE§6, MD§3.1

### M2-T08a Editor: wiki-link node and rendering
- [x] done
- Reads: FE§6, MD§3.1
- Do: in `packages/editor`: `thicket_wikilink` inline node (attrs title/pageId; round-trips `[[Title]]`, `[[Title|uuid]]` and Obsidian `[[target|alias]]` byte-exact via a `$remark` text-scanner plugin + parseMarkdown/toMarkdown specs + a stringify handler); NodeView rendering: `resolveLink` supplies title/exists, unresolved links styled `wikilink-missing`, click navigates via `onNavigate`; wire the deps through `create.ts`/`Editor.tsx`.
- Done when: round-trip corpus still 100%; unit tests cover both syntaxes, the Obsidian form, and lookalike escaping; `make check` green.

### M2-T08b Editor: `[[` autocomplete popup and create-page option
- [x] done
- Reads: FE§6, MD§3.1
- Do: `[[` trigger opens a suggestion popup backed by `onLinkSearch` (arrow keys/Enter/Escape, popup near the caret like the slash menu); selecting inserts `[[Title|id]]`; "Create page '…'" option calls a new optional `onCreatePage` prop (creates a sibling page and inserts its link); wire real `onLinkSearch`/`resolveLink`/`onCreatePage` in the page screen.
- Done when: unit tests for trigger detection and insertion; e2e: type `[[`, pick a page, reload, click navigates; `make check` green.

### M2-T09 Backlinks, tags, favorites UI
- [x] done (split into T09a + T09b below)
- Reads: API§2.6, FE§3
- Do: split into T09a (API endpoints) and T09b (web UI) per the size guard; see the sub-entries below.
- Done when: integration and e2e tests pass (tracked by the sub-entries).

### M2-T09a API: backlinks, tags, favorites endpoints
- [x] done
- Reads: API§2.6, DB§4.2
- Do: `GET /pages/{pageId}/backlinks` (live sources the caller can see, with snippets), `GET /tags` (name + pageCount, visible pages only), `GET /tags/{name}/pages` (paginated), `GET /me/favorites`, `PUT`/`DELETE /me/favorites/{pageId}` (204). OpenAPI + sqlc queries + handlers + integration tests.
- Done when: integration tests cover visibility filtering, pagination and favorite ordering; `make check` green.

### M2-T09b Web: backlinks section, tag chips, /tags/:name, favorites
- [x] done
- Reads: FE§3, API§2.6
- Do: backlinks section below the body (collapsed count, expanded list with snippets), tag chips in the page header linking to `/tags/:name`, that tag page, sidebar Favorites section with a star toggle in the TopBar.
- Done when: e2e covers backlinks list, tag navigation and favorite toggle; `make check` and `make e2e` green.

### M2-T10 Seed data and search performance check
- [x] done
- Reads: prd.md §6 (performance row)
- Do: `apps/api/cmd/thicket-seed` (dev only, not in the image): generates N pages with realistic Markdown (lorem plus links and tags) across spaces; `make seed n=10000`; a Go benchmark or script measuring `/search` and `/pages/suggest` p95.
- Done when: p95 < 150 ms for search and < 50 ms for suggest on the dev machine at 10k pages, with results recorded in `docs/perf.md`.

**Gate R2** — then tag `m2-done`, release `v0.2.0`.

---

# M3 — Editor polish, properties, history, trash (v0.3)

### M3-T01 Editor blocks: callouts, toggles, dividers, drag handle, table tools  [complex]
- [x] done
- Reads: MD§3.3, MD§3.4, FE§6
- Do: editor nodes and slash items for Callout (type picker) and Toggle; block drag handle; table row/column insert/delete and alignment, plus Tab/Shift-Tab cell navigation; verify the list input rules (a leading `- ` / `1. ` converts to a list on typing and on paste) and add Tab/Shift-Tab sub-bullet nesting if missing (Q-014).
- Done when: corpus round-trip stays 100%, with new corpus files added for these blocks; list input rules verified, with a nesting test if added.

### M3-T01a Undo/redo in the editor
- [x] done
- Reads: FE§5, FE§6
- Do: add Milkdown's history plugin and the ⌘Z / ⌘⇧Z (and ⌘Y) keymap to `packages/editor`; raw source mode (T02) gets CodeMirror's native undo. Editor-only: no undo for destructive actions — trash keeps its confirmation dialog; undo-toasts are a post-1.0 candidate (Q-014).
- Done when: a unit test proves undo reverts an edit and redo reapplies it; `make check` green.

### M3-T02 Raw source mode
- [x] done (split into T02a/T02b; both must pass before this ticks)
- Reads: API§2.4 (`/raw`), FE§5
- Do: endpoints `GET/PUT /pages/{id}/raw`; a CodeMirror 6 (`@codemirror/lang-markdown`) source view of the **full file** toggled with ⌘/; switching back reloads the page. Shares autosave and conflict handling.
- Done when: e2e: edit front-matter and body in source mode → the properties panel and body reflect the changes.

#### M3-T02a Raw endpoints
- [x] done
- Reads: API§2.4 (`/raw`), MD§2 (file format, `frontmatter.Split/Join`), standards §1–3
- Do: OpenAPI paths `GET/PUT /pages/{pageId}/raw` (text/markdown, ETag/If-Match, 409/428 like PUT page), regenerate, handlers `GetPageRaw`/`PutPageRaw` using `frontmatter.Split` + the existing `Service.Update` path; integration tests (round-trip byte-exact with front-matter and without, 409 on stale If-Match, 400 on invalid front-matter).
- Done when: `make check` green; integration tests cover round-trip, conflicts, and invalid YAML.

#### M3-T02b Source-mode view
- [x] done
- Reads: FE§5, API§2.4 (`/raw`)
- Do: CodeMirror 6 (`@codemirror/lang-markdown`, approved in standards §4.2) source view of the full file, toggled with ⌘/; PUT on save with If-Match; switching back reloads the page; shares autosave and conflict handling.
- Done when: e2e: edit front-matter and body in source mode → the properties panel and body reflect the changes.

### M3-T03 Properties panel and properties PATCH
- [x] done (split into T03a/T03b; both must pass before this ticks)
- Reads: API§2.4 (`/properties`), MD§2.2
- Do: endpoint using `frontmatter.Patch`; web properties panel under the title (folded by default when empty; key/value rows; add property; remove; values edited as text with YAML-ish inference: `true/false` → bool, numbers → number, comma lists only for `tags`). Tags edits also update tag chips.
- Done when: integration tests prove untouched front-matter lines are byte-identical after a PATCH; e2e passes.

#### M3-T03a Properties PATCH endpoint
- [x] done
- Reads: API§2.4 (`/properties`), MD§2.2 (`frontmatter.Patch`), standards §1–3
- Do: OpenAPI path `PATCH /pages/{pageId}/properties` (`{ set, unset }`, If-Match), `Service.UpdateProperties` (patch in place, reparse, same tx shape as Update incl. tag reconciliation and search outbox), handler, regenerated types; integration tests: round-trip set/unset with untouched lines byte-identical, 409/428, invalid YAML 400, tags reflected.
- Done when: `make check` green; integration tests cover byte-identical untouched lines and conflicts.

#### M3-T03b Properties panel
- [x] done
- Reads: FE§5/§6, API§2.4 (`/properties`)
- Do: properties panel under the title (folded by default when empty; key/value rows; add; remove; text values with YAML-ish inference: `true/false` → bool, numbers → number, comma lists only for `tags`), PATCH via the generated client, tag chips update; e2e: add a property and edit tags → panel and chips reflect it.
- Done when: e2e passes; panel follows the frontend spec tokens.

### M3-T04 Revisions: migration and coalescing
- [x] done
- Reads: DB§5
- Do: migration DB§5.1; revision write inside the save transaction (create/update per the coalescing rule), also on raw saves and property PATCHes (properties only update the revision's front-matter).
- Done when: integration tests cover coalescing within 10 minutes for the same author, a new revision after 10 minutes, a new revision for another author, and restore creating a new version.

### M3-T05 History UI with diff and restore; conflict "Compare"
- [x] done (split into T05a/T05b; both must pass before this ticks)
- Reads: API§2.7
- Do: endpoints for revisions; web history drawer (⌘⇧H): list, preview, line diff (`diff` package, word-level within changed lines), restore with confirmation. Reuse the diff view for the conflict dialog's "Compare".
- Done when: e2e: edit, wait or fake time, edit, restore the older version.

#### M3-T05a Revisions endpoints
- [x] done
- Reads: API§2.7, API§1.3 (pagination), DB§5.1
- Do: OpenAPI paths `GET /pages/{pageId}/revisions` (cursor-paged summaries), `GET .../revisions/{revisionId}` (full), `POST .../revisions/{revisionId}/restore` (If-Match → Page); service `ListRevisions`/`GetRevision`/`RestoreRevision` (restore delegates to `Update`, a normal save); handler; regenerated types; integration tests (list newest-first with cursor, visibility 404, restore bumps version and records a revision, 428/409).
- Done when: `make check` green; integration tests cover listing, permissions and restore.

#### M3-T05b History drawer with diff and restore
- [x] done
- Reads: FE§5 (⌘⇧H), API§2.7
- Do: web history drawer: revision list, preview, line diff with `diff` (word-level within changed lines), restore with confirmation; conflict dialog "Compare" reuses the diff view; e2e: edit, edit again, restore the older version.
- Done when: e2e passes.

### M3-T06 Trash
- [x] done (split into T06a/T06b; both must pass before this ticks)
- Reads: API§2.7, DB§11 (rule 4)
- Do: endpoints `/trash`, restore, purge-now (enqueues a `PURGE` with payload `{pageId}`); web `/trash` (list per space, restore, delete forever with confirmation).
- Done when: integration tests cover subtree restore and parent-missing restore to root; e2e passes.

#### M3-T06a Trash endpoints
- [x] done
- Reads: API§2.7, DB§11 rules 1/4, MD§2.1 n/a
- Do: OpenAPI `GET /trash?spaceId=&cursor=` (top-level deleted pages, editor+ spaces, cursor-paged), `POST /trash/{pageId}/restore` (revive the page and descendants sharing its deleted_at; children of still-deleted parents go to the space root), `DELETE /trash/{pageId}` (owner/admin, enqueues PURGE `{pageId}`); service + handlers + regenerated types; integration tests: listing filters and permissions, subtree restore, parent-missing restore to root, purge-now enqueues, restore of a live page 404s.
- Done when: `make check` green; integration tests cover subtree and root restore.

#### M3-T06b Trash page
- [x] done
- Reads: API§2.7
- Do: web `/trash` route: list of deleted top-level pages grouped by space with restore and delete-forever (confirmation, typed or click confirm), empty state; e2e: delete a page, see it in trash, restore it.
- Done when: e2e passes.

### M3-T07 Retention purge job and settings UI  [review]
- [x] done (split into T07a/T07b/T07c; all must pass before this ticks)
- Reads: DB§12, CFG§2, API§2.7 (settings)
- Do: `PURGE` handler implementing every row of DB§12 in batches, with blob deletion respecting dedup; scheduled daily at `retention.purge_time`; settings endpoints; web `/settings/general` and `/settings/retention` (fields, validation, plain-language summaries, last-run stats from the latest `PURGE` job result). Also start the `job.Scheduler` in `cmd/thicket-api/main.go` (it is deliberately not started in R2-F01 because PURGE/BACKUP/EXPORT had no handlers).
- Done when: integration tests per retention setting (including 0 = never) pass, and blobs shared with live attachments are not deleted.

#### M3-T07a Retention PURGE handler and scheduler start
- [x] done
- Reads: DB§12, CFG§2
- Do: new `internal/retention` package: `Service` with the pool, the attachment `BlobStore` and the settings service; `PurgeHandler` registered for `ref.JobKindPurge` in `cmd/thicket-api/main.go`; per-table batched hard deletes (500 rows/transaction) with info-level per-table counts and a JSON result (counts + finishedAt) for the settings UI; every row of DB§12 (trash_days incl. subtree children-first and deduped blob deletion, revisions_days keeping each page's newest, sessions_days, jobs_days, page_views_days, deleted_records_days; 0 = never). Start `job.Scheduler` in main. Integration tests per setting incl. 0 = never and shared-blob survival.
- Done when: `make check` green; the purge integration tests cover every DB§12 row.

#### M3-T07b Settings endpoints
- [x] done
- Reads: API§2.7, CFG§2
- Do: OpenAPI `GET /settings` (`[admin]`, non-secret keys with defaults applied) and `PATCH /settings` (validated, admin only); handlers over `setting.Service`; regenerated types; integration tests (403 for members, PATCH validation, secrets never returned, defaults).
- Done when: `make check` green; integration tests cover permissions and validation.

#### M3-T07c Settings web pages
- [x] done
- Reads: FE§2, CFG§2 (plain-language summaries), API§2.7
- Do: web `/settings/general` and `/settings/retention`: editable fields with validation feedback, plain-language summary per field, last purge run timestamp and row counts on the retention page; e2e: change a retention value, reload keeps it.
- Done when: e2e passes.

### M3-T08 Presence
- [x] done (split into T08a/T08b; both must pass before this ticks)
- Reads: API§2.7 (presence)
- Do: in-memory presence map (page → user → lastSeen, editing flag), cleaned every minute; heartbeat endpoint; web: heartbeat every 20 s while the page is open, avatars/initials of other editors in the TopBar, a subtle banner "Ann is also editing"; wire into the M2-T05 skip rule.
- Done when: unit tests for expiry; e2e with two contexts shows the banner.

#### M3-T08a Presence store and heartbeat endpoint
- [x] done
- Reads: API§2.7 (presence), M2-T05 (rename skip rule)
- Do: `internal/presence` store (page → user → lastSeen/editing, 45 s TTL, cleanup every minute, unit tests for expiry); `POST /pages/{pageId}/presence` `[viewer]` heartbeat returning other active editors; RenameLinksHandler skips presence-active pages and defers with a follow-up job (+10 min, max 6, then rewrites anyway); integration tests.
- Done when: unit + integration tests pass.

#### M3-T08b Presence UI and e2e
- [x] done
- Reads: FE§3, FE§6, API§2.7 (presence)
- Do: web heartbeat every 20 s while a page is open (editing flag with idle decay); other editors' initials in the TopBar; subtle "X is also editing" banner on the page screen; e2e with two browser contexts shows the banner.
- Done when: e2e passes.

### M3-T09 Responsive layout and shortcuts help
- [x] done
- Reads: FE§3, FE§5, FE§7
- Do: mobile drawer sidebar, TopBar overflow menu, `?` shortcuts dialog, tree keyboard navigation polish.
- Done when: Playwright mobile viewport smoke test passes.

### M3-T10 Large-page performance check
- [x] done
- Reads: prd.md §6
- Do: Playwright perf test on the 500 KB corpus file (typing latency, save time); fix hotspots (debounced serialization, lazy node views) if over target.
- Done when: input latency < 50 ms at 500 KB, recorded in `docs/perf.md`.

**Gate R3** — then tag `m3-done`, release `v0.3.0`.

---

# M4 — Multi-user & sharing (v0.4 beta)

Scope and decisions: `docs/questions.md` Q-021. The deployment assumed is a home or local network. Anything needing page-level permissions is out.

### M4-T01 Users admin, invites and signup  [review]
- [x] done
- Reads: API§2.2, API§2.8 (users, invites, signup, personal space), CFG§1 (`THICKET_BASE_URL`), CFG§2 (`auth.*`)
- Do: endpoints; invite token generation (32 random bytes, hash stored); signup flow honoring the mode; personal space on setup and signup; last-admin protection; admin password reset; 14-character temporary passwords (admin and CLI); invite links built from `THICKET_BASE_URL`; web `/settings/users` (list, invite dialog with copyable link, role change, disable, reset password showing the temporary password once, signup mode and session length) and the `/signup` page.
- Done when: integration tests for every mode, invite expiry/reuse/email mismatch, personal space, last-admin protection; e2e: admin invites → new user signs up → sees their personal space and no one else's private space.

### M4-T02 Space membership and full authz coverage  [complex] [review]
- [x] done
- Reads: API§1.6, API§2.3 (members), MD§3.1 (rename propagation)
- Do: members and member-candidates endpoints and last-owner protection; space settings dialog (name, icon, visibility `PRIVATE`/`MEMBERS`, members); fix rename propagation so it cannot copy a title to someone who cannot read the page (MD§3.1); an **endpoint-authz matrix test** that iterates every registered route × role (anonymous, viewer, editor, owner, admin, non-member) and asserts the expected status (driven by a table in `internal/authz/matrix_test.go`).
- Done when: the matrix covers 100% of `/api/v1` routes (the test fails if a route is missing from the table); a test shows a removed member's linking page does not receive a new title.

### M4-T03 Publishing: migration and API  [review]
- [x] done
- Reads: DB§6, DB§12, API§2.8 (shares, publishing rules), FE§3
- Do: migration DB§6.1; share service and endpoints; unpublish on cross-space move; retention purge removes a purged page's shares first and old unpublished shares (R3-F08); redact share tokens from access and panic logs; Publish tab in the TopBar "Share" menu (publish, unpublish, copy link, password, expiry, subpage warning).
- Done when: integration tests cover publish, unpublish, expiry, password change, cross-space move, purge of a published page and log redaction.

### M4-T04 Published page rendering  [complex] [review]
- [x] done
- Reads: API§2.8 (publishing rules, public routes), MD§5
- Do: `internal/render` (goldmark + Thicket extensions + bluemonday + Chroma, exactly per MD§5); `internal/share/public.go` handlers using `html/template` with a minimal reading layout (title, body, subpage tree, light/dark via `prefers-color-scheme`, print styles); password unlock form with rate limit; attachment serving within the published subtree; `noindex`; caching `private, max-age=60`.
- Done when: XSS tests (script tags, `javascript:` links, event-handler attributes, SVG) render inert; scope-escape tests (pages, embeds, links and files outside the published subtree) leak nothing.

### M4-T05 Security hardening pass  [review]
- [x] done
- Reads: API§1.5, architecture.md §12
- Do: verify and test cookie flags and per-client rate limits through a TLS proxy → Caddy → API chain (configure Caddy `trusted_proxies` so forwarded headers survive); session revocation on login; rate limits including password change; CSP from Caddy plus API security headers (`Referrer-Policy: no-referrer`, `X-Frame-Options: DENY`, `Permissions-Policy`); upload limits; write `docs/security-checklist.md` recording each control and its test. No controls aimed at public internet exposure beyond these.
- Done when: the checklist is complete with a test reference for each item. Release `v0.4.0-beta.1` (owner).

**Gate R5** (security-focused) — then tag `m4-done`, beta announcement.

---

# M5 — Collections (v0.5)

Scope decisions: Q-029. T07 (board) is listed last on purpose: if M5 runs long, it slips to v1.1 and the release goes ahead without it.

Review fixes are in `docs/reviews/R6.md`. M5 passes on condition that CI is green; see the re-check at the end.

### M5-T01 Collections migrations
- [x] done
- Reads: DB§7, DB§12
- Do: migrations DB§7.1–7.3 (three files); `make gen`; the retention purge and "delete forever" remove collection schemas and views (R3-F08).
- Done when: refgen emits `PropertyType`, `ViewType`, `FilterOperator`, `SortDirection`, `OptionColor`; purge tests cover both tables.

### M5-T02a Convert, turn back and schema service  (split from M5-T02)
- [x] done
- Reads: COL§1, COL§2, API§2.9
- Do: `internal/collection`: convert page (sets `is_collection = true`, creates schema and default view in one transaction) and turn back; schema validation (COL§2 rules, including `tags`); GET/PUT schema with `If-Match`; `isCollection` in page responses comes from the column (hard-coded `false` today); set `created_by` / `updated_by` on schemas and views (Q-030, needs R6-F01).
- Done when: integration tests for validation errors, conversion with existing children, turning back, and converting again.

### M5-T02b Retype and option-rename jobs  (split from M5-T02)
- [x] done
- Reads: COL§2.2, COL§2.3, API§2.10
- Do: `COLLECTION_RETYPE` and `COLLECTION_OPTION_RENAME` handlers; saved views updated with the schema on a rename; `GET /jobs/{jobId}`.
- Done when: integration tests for each conversion, unconverted rows in the result, renames reaching rows, filters and board columns, no revisions written, and job access (creator or admin).

### M5-T03 View query compiler  [complex] [review]  (split from M5-T03)

#### M5-T03a Definition parsing, validation and the compiler
- [x] done
- Reads: COL§3, COL§4
- Do: `internal/collection/query.go`: view-definition parsing and validation (COL§3: filter tree depth and condition limits, sort keys, column widths, board rules) and the compiler producing bound WHERE / ORDER BY / keyset / group SQL per the COL§4 rules (keys and values as parameters, containment for equality, CASE-guarded casts, 5 s timeout left to the caller's transaction).
- Done when: unit tests cover the validation errors and parameter binding; `make check` green.

#### M5-T03b Compiler integration tests
- [x] done
- Reads: COL§3, COL§4
- Do: table-driven tests for every type × operator combination, injection tests, sort/keyset/group behaviour and the EXPLAIN check on a seeded 5k-row collection.
- Done when: all type × operator combinations are tested, including empty and invalid values; injection tests pass; `EXPLAIN` shows index use for equality filters.

### M5-T04 Collections API  (split from M5-T04)
- [x] done
- Reads: API§2.9, API§2.3, COL§5
- Do: the remaining endpoints (views CRUD, query, groups, rows create); row representation with `invalid` keys computed against the schema and `pageLinks` limited to readable pages; `username` in the member list for every reader of the space; views CRUD sets `created_by` / `updated_by` (Q-030).
- Done when: integration tests for each endpoint and authz matrix rows added; a test proves that email stays hidden in the member list.

#### M5-T04a Member list usernames  (split from M5-T04)
- [x] done
- Reads: API§2.3, Q-029 #6
- Do: `space.ListMembers` includes `username` for every reader of the space (was owners/admins only); the openapi description and handler comments follow; email and last login stay out.
- Done when: the member-list test proves a viewer sees usernames and no email or last login; `make check` green.

#### M5-T04b Views CRUD
- [x] done
- Reads: API§2.9, COL§3
- Do: openapi paths and schemas for `GET/POST /collections/{pageId}/views` and `PUT/DELETE /views/{viewId}`; service and handlers with If-Match on PUT, `created_by`/`updated_by` attribution (Q-030), last-view delete → 409; authz matrix rows.
- Done when: integration tests for each view endpoint; `make check` green.

#### M5-T04c Query, groups and the row shape
- [x] done
- Reads: API§2.9, COL§3.1, COL§4, COL§5
- Do: openapi paths and schemas for `POST /collections/{pageId}/query` and `POST /collections/{pageId}/groups`; query service running the compiled query inside a transaction with `SET LOCAL statement_timeout = '5s'`; Row rendering with `invalid` keys (COL§2.1) and `pageLinks` limited to readable pages; group display order (options, then other values, then "No value"); authz matrix rows.
- Done when: integration tests for query, groups and the row shape, including cursor paging and invalid values; `make check` green.

#### M5-T04d Rows create
- [x] done
- Reads: API§2.9, COL§1, COL§3.3
- Do: openapi path and schema for `POST /collections/{pageId}/rows` creating a child page; new-row values prefilled from unambiguous filter conditions per COL§3.3; authz matrix row.
- Done when: integration tests for row creation (editor 201, viewer 403) and filter prefill; `make check` green.

### M5-T05a Web: collection page and sidebar  (split from M5-T05)
- [x] done
- Reads: FE§3, COL§1
- Do: "New collection", "Turn into collection", "Turn back into page"; collection page layout with body and view tabs (create, rename, delete); collections as sidebar leaves; subpages list on row pages and below.
- Done when: e2e: create a collection both ways, turn it back, and see its rows as subpages.

### M5-T05b Web: table grid and basic cells  [complex]  (split from M5-T05)
- [x] done (split into M5-T05b-1 and M5-T05b-2)
- Reads: FE§3, COL§2, COL§5, COL§8
- Do: `features/collections`: virtualized grid (TanStack Table + Virtual, 200-row pages); cell renderers and editors for text, number, checkbox and URL; other types shown read-only; invalid values outlined in red; column add (name + type, all types); new row; open row as page.
- Done when: e2e: create collection → add properties of these four types → edit cells → reload persists.

#### M5-T05b-1 Grid skeleton and read-only cells
- [x] done
- Reads: FE§3, COL§2, COL§2.1, COL§5, COL§8
- Do: add the approved TanStack Table + Virtual dependencies; `features/collections`: schema fetch (keeping the ETag) and row-query hooks paging 200 rows at a time with append-on-scroll; a virtualized grid with a Title column plus one column per schema property; read-only renderers for all ten property types (URL as a link, MULTI_SELECT joined, PAGE_LINK resolved through `pageLinks` or the raw value); invalid values outlined in red; the grid renders inside a TABLE view's panel.
- Done when: `make check` green; a unit test renders rows and columns from a fixture schema.

#### M5-T05b-2 Cell editing, column add and new rows
- [x] done
- Reads: COL§2, COL§2.1, COL§3.3, FE§3
- Do: cell editors for TEXT, NUMBER, CHECKBOX and URL persisting through PATCH /pages/{id}/properties under the row's version; a column-add dialog (name + type, all ten types; client-derived key per COL§2, STATUS created with its default options) persisting through PUT schema under If-Match; a new-row button (POST rows); the title cell opens the row as a page.
- Done when: e2e: create collection → add properties of these four types → edit cells → reload persists.

### M5-T05c Web: select, date, person and page link cells  [complex]  (split from M5-T05)
- [x] done (split into M5-T05c-1, M5-T05c-2 and M5-T05c-3)
- Reads: COL§2, COL§2.3, COL§5
- Do: select/multi-select/status popover with option creation, colors, rename, and delete with usage count; date picker built with Radix Popover plus a simple calendar grid (in-house); person picker from space members; page link picker using suggest, showing the current title or "No access".
- Done when: e2e: add properties of each of these types → edit cells → reload persists; an option rename reaches the rows; a deleted option's values stay, greyed.

#### M5-T05c-1 Select, multi-select and status cells
- [x] done
- Reads: COL§2, COL§2.3
- Do: option popover for SELECT, MULTI_SELECT and STATUS: pick and toggle options (multi-select stores a list), create options with a color from ref_option_color, rename via the schema's `optionRenames` and delete with the usage count from the loaded rows; the cell shows a colored chip and unknown values greyed (COL§2.1).
- Done when: `make check` green; unit tests for pick, toggle, create and rename; e2e: add a STATUS property, pick a value, rename the option — the row shows the new name after the rename job; delete an option and its value stays greyed.

#### M5-T05c-2 Date cell with calendar picker
- [x] done
- Reads: COL§2, COL§2.1
- Do: date cell with a Radix Popover (new approved dependency: Radix UI) containing a simple in-house month calendar; the value stores `YYYY-MM-DD`; typing a valid date also saves; missing clears.
- Done when: `make check` green; unit tests for pick and clear; e2e: add a DATE property, pick a date, reload persists.

#### M5-T05c-3 Person and page link cells
- [x] done
- Reads: COL§2, COL§2.1, COL§5
- Do: person picker from the space members (`username` values, single); page link picker using GET /pages/suggest storing `[[Title|uuid]]` and rendering the target's current title from `pageLinks` or "No access" when gone.
- Done when: `make check` green; unit tests for both pickers; e2e: add PERSON and PAGE_LINK properties, pick values, reload persists.

### M5-T05d Web: column management and row order  (split from M5-T05)

#### M5-T05d-1 Column layout: order, hide, resize
- [x] done
- Reads: COL§3.2, COL§3 (`columns`)
- Do: view-definition-driven column order, visibility and width; drag to reorder headers; resize handles (60–800px); a Columns popover to re-show hidden columns; editors save the definition at once via PUT view, viewers keep it local.
- Done when: e2e: an editor's layout (order, hide, resize) persists across reload; a viewer can adjust columns and the saved view is unchanged.

#### M5-T05d-2 Column menu: rename, delete, type change
- [x] done
- Reads: COL§2, COL§2.2
- Do: header menu with rename (PUT schema `name`), delete with confirmation (schema property removed, data kept), type change; the type change reports the COLLECTION_RETYPE job outcome (converted/unconverted counts, links to up to 200 unconverted rows via GET /jobs/{jobId}).
- Done when: e2e: rename reaches the header, delete confirms and keeps data, a type change reports its outcome.

#### M5-T05d-3 Drag rows to reorder
- [x] done
- Reads: COL§6
- Do: dnd-kit row sorting when the view has no `sort`; a drop calls POST /pages/{id}/move with fractional position; reordering is off when the view is sorted.
- Done when: e2e: dragging a row persists its new order after reload; a sorted view shows no row drag.

### M5-T06 Web: filter, sort, group UI
- [x] done (split into M5-T06a, M5-T06b, M5-T06c and M5-T06d)
- Reads: COL§3
- Do: filter builder (and/or groups, depth ≤ 3, operator list per type), sort builder (≤ 3), group by with totals and per-group loading; unsaved changes indicator with "Save to view" / "Reset"; new rows prefilled per COL§3.3 and the "doesn't match" note.
- Done when: e2e for a filter + sort + group scenario, and for adding a row under a filter.

#### M5-T06a Sort builder and the unsaved-changes flow
- [x] done
- Reads: COL§3 (`sort`), COL§3.2
- Do: a view toolbar above the grid holding a local draft of the view definition (filter/sort/groupBy start from the saved definition); a Sort menu adding up to 3 keys (property from title + schema, direction ASC/DESC) with reordering-free simple add/remove; the rows query runs with the draft as a `definition` override on top of `viewId`; an unsaved-changes indicator with "Save to view" (PUT view under If-Match) and "Reset"; viewers can change but never save.
- Done when: e2e: add two sorts, the rows come back sorted, "Save to view" persists them across reload, "Reset" drops unsaved changes.

#### M5-T06b Filter builder
- [x] done
- Reads: COL§3 (`filter`, operator table)
- Do: Filter menu building the filter tree: and/or groups to depth 3, conditions {property, op, value} with the operator list per property type, a value editor per type (text, number, date incl. TODAY tokens, option pickers, person, checkbox, page link), max 20 conditions; feeds the same draft as the sort builder.
- Done when: e2e: a filter on one property plus one on another hides the right rows; the filter+sort+group scenario e2e passes.

#### M5-T06c Group by with totals and per-group loading
- [x] done
- Reads: COL§3 (`groupBy`), COL§3.1
- Do: Group menu (SELECT/STATUS/PERSON/CHECKBOX properties); the grid renders a section per group with its true total from the groups endpoint, each group's rows loaded separately 50 at a time with its own loading state; group order per COL§3.1.
- Done when: e2e: grouping shows per-group totals and rows; group counts match the filter + sort scenario.

#### M5-T06d New rows under a filter (COL§3.3)
- [x] done
- Reads: COL§3.3
- Do: a new row takes its values from the view's filter where that gives one clear value (EQ, MULTI_SELECT CONTAINS; conditions under `or` and relative dates ignored); a row added in a group takes the group's value; a new or edited row that does not match the filter stays until reload with the note "This row doesn't match the current filter".
- Done when: e2e: adding a row under a filter prefills the filtered values; a row edited out of the filter shows the note.

### M5-T08 Embedded view block  (split into M5-T08a, M5-T08b and M5-T08c)
- [x] done (split into M5-T08a, M5-T08b and M5-T08c)
- Reads: MD§3.5, FE§6 (`renderCollectionView`), COL§9, COL§10
- Do: editor node for `thicket-view` fences rendering the app-provided view component (table, compact; T07 adds the board), slash item "Collection view" (pick collection and view); published pages: placeholder for views, plain row list for collections, note in the Publish dialog.
- Done when: round-trip corpus still 100%; e2e embeds a view; tests for no access, trashed collection (same message) and missing view; a published collection shows no columns or values.

#### M5-T08a Editor: `thicket-view` node, wiring and slash item
- [x] done
- Reads: MD§3.5, FE§6
- Do: a `thicket_view` block node in `packages/editor` parsing ```` ```thicket-view ```` fences (`collection:`/`view:` keys), serializing byte-identically, and mounting the app's `renderCollectionView(collectionId, viewId)` in its node view; the prop wired through `Editor.tsx`/`CreateOptions`; a slash item "Collection view" (gated on an app-provided picker) inserting the node; round-trip corpus still 100%.
- Done when: node unit tests (parse, serialize, slash insert) pass and the corpus round-trips byte-exact.

#### M5-T08b Web: embedded view component and the collection/view picker
- [x] done
- Reads: COL§9, COL§10, FE§6
- Do: the app's `renderCollectionView` mounting a compact embedded view (up to 50 rows, link to the full collection; permissions from the collection); view gone falls back to the collection's first view with a note; collection gone, trashed or unreadable shows "This collection isn't available"; the slash item's picker picks a collection (page suggest, collections only) then a view.
- Done when: e2e embeds a view; tests for no access, trashed collection (same message) and missing view.

#### M5-T08c Published: view placeholder, collection row list, dialog note
- [x] done
- Reads: COL§10, MD§3.5
- Do: published `thicket-view` fences render "Embedded content is not available."; a published collection page shows title, body and a plain list of its rows (first 1,000) as links, no columns or values; the Publish dialog says so for collections.
- Done when: render tests cover the placeholder; e2e or integration shows a published collection with no columns or values.

### M5-T09 Collection serialization for export/import
- [x] done
- Reads: MD§2.1 (`thicket`), MD§6 (collections)
- Do: `internal/collection/serialize.go`: schema + views (with ids) ⇄ `thicket.collection` YAML node; round-trip tests.
- Done when: serialize → parse yields identical schema/view JSON for all fixtures.

### M5-T10a CSV export  (split from M5-T10)
- [x] done
- Reads: COL§7, API§2.9
- Do: CSV export endpoint and "Export CSV" in the view menu.
- Done when: integration tests for column order, `thicket_id`, multi-values and quoting.

### M5-T10b CSV import API  [complex] [review]  (split from M5-T10 into M5-T10b-1..3)
- [x] done (split into M5-T10b-1, M5-T10b-2 and M5-T10b-3)
- Reads: COL§7, API§2.9, DB§7.4
- Do: migration DB§7.4; type inference; row matching; preview endpoint; `IMPORT` job for `CSV` source with a report.
- Done when: integration tests with fixture CSVs (quoted commas, UTF-8 BOM, foreign files without `thicket_id`), duplicate titles, blank cells, missing columns, one revision per updated row; export → import with updating changes nothing.

#### M5-T10b-1 Import core: migration, CSV parse, type inference, matching
- [x] done
- Reads: COL§7, DB§7.4
- Do: migration `create_ref_import_source` (DB§7.4) + `make gen`; `csvimport.go` with the pure core — file parsing (BOM, 50,000-line cap), column planning (header → property matching, Title column, unknown columns), COL§7 type inference (incl. the `Status`/`tags` special cases), per-type value coercion with invalid cells listed, and row matching (thicket_id, then unique title).
- Done when: unit tests cover quoted commas, BOM, foreign files without `thicket_id`, the inference ladder and title ambiguity; no endpoints yet.

#### M5-T10b-2 Preview endpoint
- [x] done
- Reads: COL§7, API§2.9
- Do: `POST /collections/{pageId}/import-csv/preview` (multipart) → `{ lines, matched, created, unclear, valuesCleared, newProperties }`; service staging of the uploaded file under `DataDir/imports/`; authz matrix row; integration tests.
- Done when: preview counts are right for matched/new/unclear rows and cleared values; saves nothing.

#### M5-T10b-3 Import endpoint and IMPORT job
- [x] done
- Reads: COL§7, API§2.9, DB§8
- Do: `POST /collections/{pageId}/import-csv` → 202 `{ jobId }`; `IMPORT` job for the `CSV` source that re-runs matching, applies the plan (create rows, update via the properties path with one revision per row, add schema options/properties) and stores the report in `jobs.result`; staging cleanup.
- Done when: the M5-T10b "Done when" list above passes, including export → import without changes.

### M5-T10c Web: CSV import dialog  (split from M5-T10)
- [x] done
- Reads: COL§7
- Do: file picker, preview, "Update matching rows" / "Create all as new", progress and report.
- Done when: e2e: export, edit, import and update.

### M5-T11 Collections performance check
- [x] done
- Reads: COL§8
- Do: seed a 5k-row collection; measure query p95 with 2 filters + 1 sort, and group totals; add targeted expression indexes only via a new migration if needed, and record the result in `docs/perf.md`.
- Done when: p95 < 300 ms is recorded.

### M5-T07 Web: board view  (built last)
- [ ] done — slipped to v1.1 by owner decision (2026-12-25); M5 ships without it
- Reads: COL§3 (`board`), COL§3.1, COL§6
- Do: board columns per group value (with "No value" column), loaded separately; cards showing `cardProperties`; drag between columns (dnd-kit) updating the property; drop between cards updating `position` when unsorted; add card in column; boards in embedded views.
- Done when: e2e drag test passes, with and without a sort.

**Gate R6** — then tag `m5-done`, release `v0.5.0`.

---

# M6 — Import / export (v0.6)

### M6-T01 Transfer reference tables and export job (Markdown ZIP)  [complex]
Split into sub-tasks (size guard); M6-T01 itself is done when T01a–T01d all land.
- [x] done
- Reads: DB§8, MD§6, API§2.10, FE (import and export placement)
- Do: migration DB§8.1; `internal/transfer/export_markdown.go` streaming a ZIP (`archive/zip`) to `/data/exports/<jobId>/`; naming and clash rules; `thicket:` metadata merge (including `order` and `title`); `_space.yaml`; `linkStyle` option; attachment copying; endpoints `/exports`, `/exports/{id}/download`, `/exports/formats`; web export dialog (scope, format, progress, download), opened from the page menu, space menu and `/settings/general`.
- Done when: golden-file test of a fixture workspace export (stable ordering, identical bytes across runs except timestamps).

#### M6-T01a Transfer reference tables migration
- [x] done
- Reads: DB§8.1, S§1–3
- Do: migration DB§8.1 (`create_ref_tables_transfer`: `ref_export_scope`, `ref_export_format`); `make migrate && make gen`.
- Done when: `db/schema.sql` and the refgen output committed; the ref integration test covers both tables; lints pass.

#### M6-T01b Markdown ZIP exporter core
Split into sub-tasks (size guard); M6-T01b itself is done when both land.
- [x] M6-T01b1 Page-file rendering
  - [x] done
  - Reads: MD§6, MD§2.1, MD§4
  - Do: pure functions in `internal/transfer`: file/folder name sanitization and sibling clash rules (including the reserved `_space.yaml`/`_attachments` names), the `thicket:` front-matter merge appended after the user's text (`id`, `icon`, `createdAt`, `updatedAt`, `order`, `title` when the name differs, `collection` via `collection.MarshalCollection`), `linkStyle` `WIKI`/`RELATIVE` conversion of resolved page links, attachment URL rewriting to `_attachments/` paths and `_space.yaml` rendering; unit tests.
  - Done when: unit tests cover every MD§6 naming and metadata rule; `make check` green.
- [x] M6-T01b2 DB-backed export and golden-file test
  - [x] done
  - Reads: MD§6, MD§2.1, MD§4
  - Do: `internal/transfer` queries and the writer: scope collection (PAGE, PAGE_TREE, SPACE, WORKSPACE), tree building and 1-based `thicket.order`, streaming ZIP (`archive/zip`) into the output dir, attachment copying through the `file.BlobStore`, collection schema/views; golden-file test of a fixture workspace export.
  - Done when: the golden-file test passes (stable ordering, identical bytes across runs except timestamps); `make check` green.

#### M6-T01c EXPORT job, endpoints and permissions
- [x] done
- Reads: API§2.10, DB§8.1
- Do: `EXPORT` job handler registered in `cmd/thicket-api/main.go`; OpenAPI + handlers for `POST /exports`, `GET /exports/{jobId}/download`, `GET /exports/formats`; `/exports/formats` lists only `MARKDOWN_ZIP` until HTML and PDF exist (M6-T02/T03 widen it); service authz (`[viewer]` of scope; `WORKSPACE`: admin); authz matrix rows; the job `error` stays a short safe message.
- Done when: integration tests cover enqueue, permissions and the formats list; the matrix still covers 100% of routes; `make check` green.

#### M6-T01d Web export dialog
- [x] done
- Reads: FE (import and export placement), API§2.10
- Do: export dialog (scope, format, progress, download) opened from the page menu ("This page" / "With subpages"), the space menu (whole space) and `/settings/general` (workspace, admin).
- Done when: e2e: export a page with subpages, follow the job, download the ZIP.

### M6-T02 HTML export and print styles
- [x] done
- Reads: MD§5, MD§5.1, API§2.10
- Do: single-page self-contained HTML (inline CSS, every image as a data URI, collection pages with a plain row list) using `internal/render`; print stylesheet for the in-app page view.
- Done when: snapshot tests pass.

### M6-T04 Import framework and Thicket ZIP importer  [complex]
Split into sub-tasks (size guard); M6-T04 itself is done when T04a–T04d all land.
- [x] done
- Reads: MD§7, API§2.10, CFG§1.1, FE (import and export placement)
- Do: upload to `/data/imports/<jobId>/`; `IMPORT` job runner with progress and a report; zip-slip and zip-bomb protection (max entries 50k, max uncompressed 2 GB, path cleaning); Thicket importer (ID remapping, link rewrite, collections restore); the MD§7.1 rules; `THICKET_MAX_IMPORT_MB` in the api and web proxy limits; web import dialog and the recreate-spaces option.
- Done when: round-trip test (export → import → export equals modulo IDs and timestamps) passes.

#### M6-T04a Import endpoint, job dispatch and ZIP safety
- [x] done
- Reads: API§2.10, CFG§1.1, S§4
- Do: `POST /imports` (multipart `file`, `source`, `spaceId?`, `parentId?`; `[editor]` of the target, `THICKET` without `spaceId` recreates spaces and is `[admin]`); staging under `/data/imports/<jobId>/` (the job id is known after the enqueue); an IMPORT job dispatcher that routes the collection CSV payload to the existing CSV handler and the ZIP payload to the new runner; zip-slip and zip-bomb guards (path cleaning, max 50k entries, max 2 GB uncompressed) shared by later sub-tasks; `THICKET_MAX_IMPORT_MB` (default 500, Q-034) in the api config and the web proxy limits.
- Done when: integration tests cover the endpoints, the permission cells (authz matrix rows), the size and entry limits and the dispatch; `make check` green.

#### M6-T04b1 Thicket ZIP importer: the import create path
- [x] done
- Reads: MD§7
- Do: the page package's import create path: an inserted page carries the importer's id and the archive's `createdAt`/`updatedAt` (`CreatePageImported` query, `CreateImportedInTx` with the same authz and appended position as `CreateInTx`), plus a reconcile entry point the import runs once the whole archive exists so links resolve against later pages.
- Done when: `make check` green.

#### M6-T04b2 Thicket ZIP importer: archive parsing
- [x] done
- Reads: MD§6, MD§7, MD§7.1
- Do: the pure half of the importer: the archive walk (root directory, space folders with `_space.yaml`, page nesting by folder), the `thicket:` block split that keeps the user's front-matter byte-identical, `thicket.title`/`order`/icon/timestamp restore, invalid front-matter kept as text in the body, pre-assigned UUIDv7 ids and the `[[…|uuid]]`/embed rewrite over the whole-archive map, sibling order.
- Done when: unit tests of the parse and rewrite pass; `make check` green.

#### M6-T04b3 Thicket ZIP importer: placement, write and report
- [x] done
- Reads: MD§7, MD§7.1
- Do: MD§7.1 placement (chosen space or parent; a one-space ZIP lands directly under the target, several make one top-level page per space; admin space recreation is PRIVATE with the importer as owner and a ` (2)` clash suffix), the one-transaction write (inserts then the reconcile pass), the IMPORT job wiring, the zip guard handing its open file to the importer so entries can be read, and the partial-failure `ImportReport`. Attachments and collections land with T04b4.
- Done when: pages of a Thicket ZIP import into a chosen space and into recreated spaces with links pointing at the imported pages; `make check` green.

#### M6-T04b4 Thicket ZIP importer: attachments
- [x] done
- Reads: MD§4, MD§6, MD§7, MD§7.1
- Do: `_attachments/` import — pre-assigned file ids, the blob through the file service's import path in the import transaction, links rewritten back to `/api/v1/files/<id>/…`, unreferenced entries ignored; oversized and denied-type entries skipped and listed in the report; `THICKET_MAX_IMPORT_MB` respected inside the job.
- Done when: an imported page's attachment link points at a file the instance serves, an oversized entry is skipped and reported; `make check` green.

#### M6-T04b5 Thicket ZIP importer: collections and the round trip
- [x] done
- Reads: MD§6, MD§7, COL§1–§3
- Do: collection restore — `thicket.collection` schema and views through the collection service's import path with pre-assigned view ids, `thicket-view` blocks remapped to the new view ids, rows land as child pages with their property front-matter.
- Done when: the round-trip test (export → import → export equals modulo IDs and timestamps) passes; `make check` green.

#### M6-T04c Web import dialog
- [x] done
- Reads: FE (import and export placement), API§2.10
- Do: import dialog opened from the page and space menus (the target is that page or space) and the recreate-spaces option in `/settings/general` (admin); progress via the job poller; the report shown when the job finishes.
- Done when: e2e imports a Thicket ZIP and the pages appear; `make check` green.

#### M6-T04d Sidebar: keep only the open space's tree expanded
- [x] done
- Reads: FE §3 (sidebar tree), docs/questions.md Q-035
- Do: the sidebar collapses every space except the one the route is in (the `/s/` space, or the open page's space); manual toggles still override. Limits the sidebar's mount burst to one tree query regardless of space count (Q-035).
- Done when: e2e passes with the import fixture in the run; `make check` green.

### M6-T05 Markdown folder and Obsidian importer
- [x] done (split into T05a + T05b)
- Reads: MD§7, MD§7.1
- Do: per MD§7 rules, with fixtures of a small Obsidian vault.
- Done when: fixture import yields the expected tree, resolved links and attachments.

#### M6-T05a Markdown/Obsidian importer core
- [x] done
- Parse half and write wiring: folders to pages with same-named .md merge, embeds to attachments, [[…]] resolution, dispatcher routing. Unit-tested against vault fixtures.

#### M6-T05b Markdown/Obsidian importer end to end
- [x] done
- Integration test: a vault ZIP imports into a chosen space and yields the wrapper page, the merged folder page, resolved links and a serving attachment.

### M6-T07 Scheduled Markdown export
- [x] done
- Reads: CFG§2 (`export.scheduled_markdown_*`)
- Do: scheduled `EXPORT` (workspace, Markdown ZIP) into `/data/exports/scheduled/`, keeping N; settings UI in `/settings/backups`.
- Done when: integration test of the schedule and keep-N pruning.

### M6-T03 PDF export sidecar (Pandoc + Typst)  (built last)
- [x] done (split into T03a + T03b + T03c)
- Reads: MD§5.1, CFG§1.3, ADR-0012 (sidecar licensing)
- Do: `apps/export`: tiny Go HTTP server (`POST /convert?to=pdf`, multipart Markdown + assets → file) running `pandoc` (with `--pdf-engine=typst` for PDF) with a timeout and temp dirs; Dockerfile `FROM pandoc/core` + Typst binary; compose profile `export`; api client and availability check; conversion of the Thicket extensions before sending.
- Done when: integration test (in CI with the sidecar) converts a fixture with callouts, toggles, page links and images to PDF without losing their text.

#### M6-T03a Export sidecar server
- [x] done
- `apps/export`: `POST /convert?to=pdf` (multipart Markdown + assets) runs `pandoc --pdf-engine=typst` in a temp dir with the configured timeout; `GET /healthz`; `THICKET_EXPORT_LISTEN`, `THICKET_EXPORT_TIMEOUT_SECONDS`. Unit tests with a stub pandoc on PATH.

#### M6-T03b PDF export in the api
- [x] done
- Thicket-extension → Pandoc-Markdown conversion (callouts, toggles, view fences, wiki links, embeds, attachment images as assets), the sidecar client, `PDF` in POST /exports and GET /exports/formats only when `THICKET_EXPORT_URL` is set and healthy, PAGE-scope validation, and the EXPORT job's PDF branch. Unit + stub-sidecar integration tests.

#### M6-T03c Export sidecar image and compose profile
- [x] done
- Dockerfile `FROM pandoc/core` + Typst binary, compose profile `export`, and the CI integration test that converts a fixture with callouts, toggles, page links and images to PDF without losing their text.

### M6-T06 Notion importer  [complex]
- [ ] done — moved to after v1.0 by owner decision (2026-12-27); M6 ships without it (Q-034)
- Reads: MD§7, COL§7
- Do: per MD§7 rules, with fixtures of a real Notion "Markdown & CSV" export supplied by the owner (nested pages, a database with rows, callouts, images).
- Done when: fixture import yields pages without ID suffixes, working links, and a collection with inferred types.

**Gate R7** — then tag `m6-done`, release `v0.6.0`.

---

# M7 — Hardening & launch (v1.0)

Scope and behavior were settled in Q-037: nothing from the post-1.0 backlog joins v1.0.

**Before M7:** fix R7-F36 and R7-F35 (`docs/reviews/R7.md`, "Fix instructions"), then the owner tags `v0.6.0`. M7-T05 and T04 need that tag.

Do the tasks in the order written here (T05 and T04 come before T01).

### M7-T05 Upgrade fixtures and N-1 tests
- [x] done
- Reads: S§3.5
- Do: a script that, from a `git worktree` of a release tag, starts that release's api on an empty database, seeds it through its HTTP API (users, spaces, nested pages, tags, links, an attachment, a collection with views and rows, revisions, a share; invented data only) and dumps it to `db/fixtures/v0.X.0.sql.gz`; fixtures for `v0.5.0` and `v0.6.0`, the releases that exist. A CI job restores each fixture, migrates to HEAD and runs checks on the data (integration test). A second CI job runs the newest non-prerelease tag's integration tests with HEAD's `db/migrations` copied over that tag's (`fetch-depth: 0`). Both runnable locally with `make` targets. Document adding a fixture per release in `docs/ai-workflow.md`.
- Done when: both `make` targets pass locally and the CI jobs exist.

### M7-T04 Contract migration (is_collection NOT NULL)
- [x] done
- Reads: DB§9, S§3.2
- Do: migration DB§9.1 with the `-- contract:` annotation. Backfill `NULL` to `false` first in the same migration, so an upgrade cannot fail on the check. `make migrate && make gen`; fix the Go types that change.
- Done when: upgrade-with-data test from the `v0.6.0` fixture passes, and so does the N-1 job.

### M7-T01 Backups and restore  [complex] [review]
Split into sub-tasks (size guard); M7-T01 is done when T01a–T01f all are. Every sub-task reads API§2.11 (all of it), ADR-0015 and `specs/configuration.md` §2 (`backup.*`). Integration tests need `pg_dump`/`pg_restore` 18 on `PATH`.
- [ ] done

#### M7-T01a Backup archive and `thicket-api backup`  [review]
- [x] done
- Do: `apps/api/internal/backup`: manifest, file names, writer, reader and validation (including unsafe tar entries), list, per-kind pruning; CLI `thicket-api backup` (kind `manual`). Install `postgresql-client-18` in the CI jobs that need it and note the requirement in `CONTRIBUTING.md`.
- Done when: unit tests cover names, pruning and validation; an integration test produces an archive whose dump `pg_restore --list` accepts and whose files match by hash.

#### M7-T01b Restore procedure and `thicket-api restore`  [complex] [review]
- [x] done
- Do: API§2.11 "Restore" steps 1 and 3–8 with the journal and its recovery at startup; `application_name` on the server's pool; CLI `thicket-api restore <file>` including the running-server refusal.
- Done when: an integration test backs up a seeded instance, changes and wipes data, restores, and compares row counts and blob hashes (allowing for the sessions and jobs of step 5); tests also cover an older-schema backup, a newer one (refused), a failure after each swap (old data intact) and recovery from an uncommitted journal.

#### M7-T01c Backup before upgrade
- [x] done
- Do: the `PRE_UPGRADE` backup in `serve` and `migrate` (API§2.11 "Before an upgrade").
- Done when: integration tests cover pending migrations (backup taken), an empty database and nothing pending (no backup), and a failing backup (not migrated).

#### M7-T01d BACKUP job and backup endpoints  [review]
- [x] done
- Do: `BACKUP` job handler (an empty payload is `SCHEDULED`) registered before the scheduler starts, so it runs daily; list, create, download, delete and upload endpoints; authz matrix rows; the upload route exempt from the api and Caddy body limits and streamed to disk.
- Done when: integration tests cover each endpoint, the permissions, a bad name and an invalid upload; the matrix covers 100% of routes.

#### M7-T01e Restore endpoint and maintenance mode  [complex] [review]
- [x] done
- Do: the restore endpoint, `GET /api/v1/maintenance`, the `MAINTENANCE` middleware ahead of authentication, step 2 (stop scheduler and worker), exit after a committed restore, `lastRestore` in the list.
- Done when: integration tests cover the 503s, the permissions, a second restore (409) and a failed restore leaving maintenance.

#### M7-T01f Web backups page and maintenance screen
- [x] done
- Reads also: FE (backups, maintenance and system pages)
- Do: extend `/settings/backups`; maintenance screen.
- Done when: component tests pass; e2e backs up, downloads and uploads. e2e restore only if the e2e server is restarted automatically; otherwise cover it by the integration tests and say so.

### M7-T02 System pages
Split into sub-tasks; M7-T02 is done when T02a–T02c all are.
- [ ] done

#### M7-T02a Status, health, jobs and logs API
- [x] done
- Reads: API§2.11 (system, health checks)
- Do: the three endpoints; keep level and attributes in the `logx` ring so `level=` can filter; never log secrets; authz matrix rows.
- Done when: tests for each health check and endpoint pass.

#### M7-T02b Update check
- [x] done
- Reads: API§2.11 (update check), CFG§1.1 (`THICKET_UPDATE_CHECK`)
- Do: daily check, cache, hand-written semver comparison (no new dependency), `GET /system/update`.
- Done when: tests against a stub server cover newer, equal, older, pre-release, failure and both off switches.

#### M7-T02c Web system pages
- [x] done
- Reads: FE (backups, maintenance and system pages)
- Do: `/system/status|tasks|logs` replacing the placeholders; update notice.
- Done when: e2e visits each page.

### M7-T03 Settings consolidation
- [x] done
- Reads: CFG§2
- Do: every setting in CFG§2 is reachable in the UI with validation and help text. Start by listing which keys have no control today.
- Done when: e2e visits each settings page.

### M7-T06 Performance pass at 100k pages
- [x] done
- Reads: prd.md §6
- Do: seed 100k pages; measure all NFR targets, using the 10k-page targets for page open and search at 100k too; fix regressions; update `docs/perf.md`; measure idle RAM of api and web.
- Done when: all targets are met, or each miss is recorded in `docs/perf.md` and accepted by the owner. A miss does not block the release by itself.

### M7-T07 Accessibility pass
- [x] done
- Reads: FE§7
- Do: `@axe-core/playwright` on setup, login, page, collection table, settings, share page, in light and dark themes; fix violations.
- Done when: no serious or critical violations remain.

### M7-T08 User documentation and templates
- [x] done
- Reads: S§6, API§2.11 (backups, restore), ADR-0015
- Do: `docs/user/`: install (compose), reverse proxy (Traefik, Caddy, Nginx Proxy Manager), backups and restore (backups are unencrypted, restore only your own, disk space, the CLI route), move to a new host (CLI restore or copying `./data`), upgrade and rollback, Postgres major upgrade, migrating from Obsidian, settings reference, FAQ (including "Is there AI? No."); `deploy/unraid/thicket.xml` template and a Portainer stack file, both marked untested.
- Done when: a fresh-machine walkthrough following only the docs succeeds on plain Docker Compose (owner verifies).

### M7-T09 Release v1.0
- [x] done — the owner waived the walkthrough on the rc and the screenshots (2026-12-29)
- Reads: ai-workflow.md §3.2
- Do: `CHANGELOG.md` (Keep a Changelog), commit report by task (`scripts/ai-provenance-report.sh`), README final, screenshots, awesome-selfhosted submission draft in `docs/launch.md`, compose image tags `${THICKET_VERSION:-1}`.
- Done when: the owner tags `v1.0.0-rc.1`, R8 passes and the walkthrough on the rc succeeds, then the owner tags `v1.0.0`.

**Gate R8** (full pre-release review, on the rc and before `v1.0.0`) — then tag `m7-done`.

---

# V1.1 — Interactions (first release after 1.0)

Product spec: `specs/polish.md`. It started with a throwaway clickable prototype covering both v1.1 and v1.2. V1.2-T15 deleted it, its spec and AGENTS.md §10, so the `V1.1-P*` tasks below refer to files that exist only in git history up to `v1.2.0`. The v1.1 product tasks follow the prototype tasks.

## Prototype, pass 1: interactions

### V1.1-P01 Frame and fake data
- [x] done
- Reads: AGENTS.md §10; `specs/prototype.md` §1, §3, §8
- Do: `index.html`, `css/`, `js/data.js`, `js/icons.js`, `js/router.js`, `js/sidebar.js`: the sidebar, top bar, the `page` and `collection` screens (empty for now), theme toggle, the read-only control (no effect yet), narrow layout.
- Done when: `node prototype/check.mjs P01` passes and the page looks right in a browser.

### V1.1-P02 Action registry, menus and sidebar actions
- [x] done
- Reads: AGENTS.md §10; `specs/prototype.md` §2, §4, §7 (Toast, Sidebar actions)
- Do: `js/actions.js`, `js/menu.js`, `js/toast.js`; the sidebar, space, favorite, recent and top bar menus.
- Done when: `node prototype/check.mjs P02` passes and the page looks right in a browser.

### V1.1-P03 Page blocks and block menu
- [x] done
- Reads: AGENTS.md §10; `specs/prototype.md` §4, §5 (the block table and the first four bullets)
- Do: `js/page.js`, `js/blocks.js`: all blocks, handles, block and turn into menus, duplicate, move, delete with undo, selecting several blocks. The table block can be a static `<table>` for now.
- Done when: `node prototype/check.mjs P03` passes and the page looks right in a browser.

### V1.1-P04 Selection toolbar, links, images, code
- [x] done
- Reads: AGENTS.md §10; `specs/prototype.md` §4, §5 (selection toolbar, link dialog, paste, code block)
- Do: `js/inline.js`: toolbar, link dialog and menu, image menu, paste over selection, language picker and highlighter.
- Done when: `node prototype/check.mjs P04` passes and the page looks right in a browser.

### V1.1-P05 Tables
- [x] done
- Reads: AGENTS.md §10; `specs/prototype.md` §4.1 (`table-row`, `table-col`), §5 (table)
- Do: `js/table.js`: row and column handles and every action in both menus.
- Done when: `node prototype/check.mjs P05` passes and the page looks right in a browser.

### V1.1-P06 Collection screen
- [x] done
- Reads: AGENTS.md §10; `specs/prototype.md` §4.1 (`row`, `view-tab`), §6
- Do: `js/collection.js`: the table, view tabs, both menus, inline rename.
- Done when: `node prototype/check.mjs P06` passes and the page looks right in a browser.

### V1.1-P07 Palette, read-only, narrow screens
- [x] done
- Reads: AGENTS.md §10; `specs/prototype.md` §3, §7
- Do: `js/palette.js`; read-only mode across every menu and handle; `⋯` buttons visible on narrow screens.
- Done when: `node prototype/check.mjs P07` passes and the page looks right in a browser.

**Gate P1** — the owner tries the interactions and lists changes. Changes go into the specs first.

## Prototype, pass 2: the look

The owner chose (2026-12-29) to have these built straight after pass 1, without waiting for Gate P1, and to review both passes together. Gate P1 still comes before any v1.1 product task.

### V1.1-P08 Design values, icons, tooltips, states
- [x] done
- Reads: AGENTS.md §10; `specs/prototype.md` §8, §9
- Do: apply the type scale and spacing, replace text-character icons, default page icons, tooltips, empty and loading states, both themes.
- Done when: `node prototype/check.mjs P08` passes and the page looks right in a browser.

### V1.1-P09 Layout cleanup and space home
- [x] done
- Reads: AGENTS.md §10; `specs/prototype.md` §9 (Sidebar, Page), §10 (Space home)
- Do: `js/space.js`; Search button, user menu, properties hidden when empty, both space home variants.
- Done when: `node prototype/check.mjs P09` passes and the page looks right in a browser.

### V1.1-P10 Search filters and tag management
- [x] done
- Reads: AGENTS.md §10; `specs/prototype.md` §10 (Search, Tags)
- Do: `js/search.js`, `js/tags.js`.
- Done when: `node prototype/check.mjs P10` passes and the page looks right in a browser.

**Gate P2** — the owner approves the look and picks a space home variant. Then the v1.2 tasks are written.

**Gate P1 passed** (owner, 2026-12-30, Q-041).

## Product tasks

Do these in order.

### V1.1-T01 lucide icons  (split from V1.1-T01 into T01a/T01b; both must pass before this ticks)
- [x] done (split into T01a/T01b; both must pass before this ticks)

#### V1.1-T01a Icons: dependency, app shell and tree
- [x] done
- Reads: FE§8.1; standards §4

#### V1.1-T01b Icons: collection features
- [x] done
- Reads: FE§8.1; standards §4
- Do: add `lucide-react`; replace every text character used as an icon in `apps/web` (`⋯ ▸ ▾ + ★ ▦ ☰` and similar) with lucide icons, keeping accessible names. Default icons: one for pages without an emoji, another for collections.
- Done when: `make check` passes; existing e2e tests that matched the old characters are updated to match accessible names, not weakened.

### V1.1-T02 Favicon, tab title, Settings link
- [x] done
- Reads: FE§8.5
- Do: `apps/web/public/favicon.svg` (a simple original mark) linked from `index.html`; tab title per FE§8.5; hide the Settings nav item from non-admins.
- Done when: unit tests for the title and the nav item; `make check` passes.

### V1.1-T03 Action registry and sidebar page menu [review]
Split into T03a and T03b (size guard).
- [x] done (parent: done when both sub-tasks are done and their e2e passes)

#### V1.1-T03a Registry and context-menu primitive
- [x] done
- Reads: FE§8.1–8.3 (Page)
- Do: add `@radix-ui/react-context-menu` (already in standards §4.2) and a `components/ui/context-menu.tsx`; create `features/actions/` with the action registry (definitions + the Page menu contents) and a `PageActionMenu` component that renders one menu from an ordered list of action ids. Shift+right-click must keep the browser menu; only pointer button 2 opens the menu.
- Done when: unit test for registry contents and availability filtering; `make check` passes.

#### V1.1-T03b Sidebar page menu on the registry
- [x] done
- Reads: FE§8.2–8.3 (Page)
- Do: move the tree row `⋯` dropdown onto the registry and add right-click, Shift+F10 and long-press opening the same menu. Menu contents per FE§8.3 Page table minus Duplicate (T09).
- Done when: e2e: the page menu by right-click, `⋯`, Shift+F10 and a touch viewport; Shift+right-click keeps the browser menu; a viewer sees no edit actions.

### V1.1-T04 Space, favorite, recent and TopBar menus
Split into T04a, T04b and T04c (size guard).
- [x] done (parent: done when all sub-tasks are done and their e2e passes)

#### V1.1-T04a Space menu
- [x] done
- Reads: FE§8.2, §8.3 (Space)
- Do: Space actions and the Space menu on the registry (New page, New collection — Export, Import — Settings); right-click, Shift+F10 and long press on the sidebar space row open it, via a reusable `ActionContextMenu` component. Space settings opens the existing dialog from the menu (controlled-open support).
- Done when: unit tests for the Space menu filtering; e2e opens the menu by mouse, keyboard and touch; `make check` passes.

#### V1.1-T04b Favorite and Recent menus
- [x] done
- Reads: FE§8.2, §8.3 (Favorite, Recent)
- Do: the Favorite and Recent menus on the registry (Open in new tab, Copy link — Add to / Remove from favorites) on the sidebar rows.
- Done when: e2e per menu (FE§8.2); `make check` passes.

#### V1.1-T04c TopBar page menu
- [x] done
- Reads: FE§8.2, §8.3 (Page)
- Do: a TopBar `⋯` on page routes rendering the Page menu plus History after Move to; the menu's actions run against the open page (rename focuses the title, move/export/import dialogs, delete navigates away, History opens the drawer).
- Done when: e2e: the menu opens by `⋯`, right click and Shift+F10; History opens the drawer; `make check` passes.

### V1.1-T05 Row and view tab menus
Split into T05a and T05b (size guard).
- [x] done (parent: done when all sub-tasks are done and their e2e passes)

#### V1.1-T05a Row menu
- [x] done
- Reads: FE§8.2, §8.3 (Row); `specs/collections.md` views
- Do: Row actions and ROW_MENU on the registry (Open, Open in new tab, Copy link — Delete; Duplicate joins in T09); right click, Shift+F10 and long press on a grid row open the menu; deleting a row soft-deletes its page and refreshes the view.
- Done when: unit tests for the Row menu filtering; e2e opens the menu by mouse, keyboard and touch; deleting a row removes it from the view; `make check` passes.

#### V1.1-T05b View tab menu
- [x] done
- Reads: FE§8.2, §8.3 (View tab)
- Do: View actions and the View tab menu on the registry (Rename, Duplicate — Delete); View Duplicate creates a copy of the view with the same definition; Delete is not offered on the last view.
- Done when: e2e per entry point; the last view cannot be deleted; `make check` passes.

### V1.1-T06 Undo for delete and move
- [x] done
- Reads: FE§8.5; API§2.4 (move), §2.7 (trash restore)
- Do: toast with an Undo action (extend `components/ui/toast.tsx`), for page delete, row delete and every page move including drag and drop.
- Done when: e2e: undo a delete, and undo a move back to the same position; unit tests for remembering the old neighbour.

### V1.1-T07 API: duplicate a page tree [complex] [review]
- [x] done
- Reads: API§2.4 (Duplicate), §1.2, §1.6; standards §1–3; `internal/page/import.go`
- Do: `POST /api/v1/pages/{pageId}/duplicate` for pages, tags and links: authz, 500-page limit, one transaction, id replacement, ordering. Collections and attachments are T08. Update OpenAPI and `make gen`.
- Done when: integration tests: subtree order, links inside and outside the copy, permissions (404 and 403), the limit, rollback on failure; `make check` passes.

### V1.1-T08 API: duplicate collections and attachments [complex] [review]
- [x] done
- Reads: API§2.4 (Duplicate); `specs/collections.md` schema and views; `specs/markdown.md` §4; `internal/transfer` collection import
- Do: extend duplicate: collection schemas and views, rows, attachment rows, and id replacement for views and attachments.
- Done when: integration tests: a copied collection works and its embedded views point at the copy; an image in the copy still downloads after the original is deleted.

### V1.1-T09a Duplicate in the Page and Row menus
- [x] done
- Reads: FE§8.3, §8.5
- Do: `page.duplicate` and `row.duplicate` in the action registry; duplicate API hooks; wire the ops in the tree, TopBar and collection grid.
- Done when: unit tests cover the new actions and menu order; the copy appears after the original in the tree.

### V1.1-T09b Palette actions for the current page
- [x] done
- Reads: FE§8.3, §8.5
- Do: the current-page actions in the quick switcher: Move to, Duplicate, Export, History, Publish (FE§8.5).
- Done when: e2e: duplicate a subtree and a row; each palette action runs.

### V1.1-T10 Editor: block actions [complex] [review]
- [x] done (split into T10a/T10b; both ticked)
- Reads: FE§6, §8.1, §8.3 (Block); ADR-0004; `packages/editor/src/milkdown/slash.ts`, `drag-handle.ts`
- Do: `actions.ts`: the eleven Turn into kinds, duplicate, move up, move down, delete, each for one block or a block selection; the slash menu uses the same list. Export through the adapter.
- Done when: unit tests for every action from several starting kinds; corpus cases show untouched blocks unchanged.

### V1.1-T10a The block action list
- [x] done
- Reads: FE§6, §8.1, §8.3 (Block); ADR-0004; `packages/editor/src/milkdown/slash.ts`, `drag-handle.ts`
- Do: `packages/editor/src/milkdown/actions.ts`: the eleven Turn into kinds plus duplicate, move up, move down, delete; each runs on one block or a block selection. Unit tests for every action from several starting kinds; corpus cases show untouched blocks unchanged.
- Done when: unit tests cover every action; a corpus-style document shows untouched blocks unchanged after an action.

### V1.1-T10b The slash menu and the adapter use the action list
- [x] done
- Reads: FE§6, §8.1; ADR-0004; `packages/editor/src/milkdown/slash.ts`, `create.ts`, `src/types.ts`
- Do: the slash menu's block items come from the same list as `actions.ts`; the list and `run(actionId)` are exported through the adapter (`EditorHandle.run`, the block action metadata).
- Done when: the slash menu still passes its tests and e2e, and the app can run a block action by id through the handle.

### V1.1-T11 Block menu
- [x] done (split into T11a/T11b; both ticked)
- Reads: FE§8.1–8.3 (Block)
- Do: `onMenu` and `run` in the adapter; right-click a block and click its handle to open the Block menu drawn by the app.
- Done when: e2e per FE§8.2; read-only and raw source mode show no block menu.

### V1.1-T11a The editor reports block menu requests
- [x] done
- Reads: FE§8.1–8.2; `packages/editor/src/milkdown/drag-handle.ts`, `create.ts`, `src/types.ts`
- Do: `EditorMenuRequest` and `onMenu` in the adapter; a Milkdown plugin reports a block request on right-click (not Shift+right-click), on Shift+F10, and on a click of the block handle; the selection moves to the clicked block so `run` acts on it; tables, images and read-only views report nothing. Unit tests for the pure request logic.
- Done when: unit tests cover report/decline cases; `make check` passes.

### V1.1-T11b The app draws the Block menu
- [x] done
- Reads: FE§8.1–8.3 (Block); `apps/web/src/features/actions/`, `apps/web/src/features/pages/page-screen.tsx`
- Do: a Block menu component in `apps/web` drawing from `BLOCK_ACTION_META` (labels from the editor list, icons and separators per FE§8.3), opened at the request position by mouse and keyboard and by tapping the handle; wired into the page screen with `editorRef.run(actionId)`.
- Done when: e2e per FE§8.2 (mouse, keyboard, touch viewport); read-only and raw source mode show no block menu.

### V1.1-T12 Selection toolbar
- [x] done
- Reads: FE§8.1, §8.4 (Selection toolbar)
- Do: `onSelectionToolbar` in the adapter; the toolbar in the app, with the Turn into menu. The Link button is added in T13.
- Done when: e2e: bold a word and turn its block into a heading from the toolbar; typing in the 500 KB page stays within the existing perf test.

### V1.1-T13 Links [review]
- [x] done (split into T13a/T13b; both ticked)
- Reads: FE§8.3 (Link), §8.4 (⌘K, Link dialog, Open link)
- Do: link mark actions in the editor package, the link dialog, `⌘K`, paste over selection, the Link menu, the toolbar Link button.
- Done when: unit tests for the address rule, including `javascript:` with odd casing and leading spaces; e2e for add, edit, remove, paste; corpus stays at zero diffs.

### V1.1-T13a Editor: address rule, link actions, Link menu report, paste (split from V1.1-T13)
- [x] done
- Reads: FE§8.3 (Link), §8.4 (Link dialog, paste rule); `packages/editor/src/milkdown/`
- Do: the address rule as a pure exported function with unit tests (odd casing, leading spaces, schemeless gets `https://`, `mailto:` and `/`-relative allowed); link mark actions run through `EditorHandle.run` (an optional argument carries the href); right-click on a link reports `{ kind: 'link', href }`; pasting one `http:`/`https:`/`mailto:` URL over a non-empty selection links the selected text.
- Done when: unit tests cover the address rule, the actions, the Link report and the paste; `make check` passes.

### V1.1-T13b App: link dialog, ⌘K, Link menu, toolbar Link button (split from V1.1-T13)
- [x] done
- Reads: FE§8.3 (Link), §8.4 (⌘K, Link dialog, Open link); `apps/web/src/components/ui/dialog.tsx`
- Do: the link dialog (one address field, Save and Cancel, the rejection message), ⌘K opens it while editor text is selected and the quick switcher otherwise, the Link menu (Open link, Edit link, Copy link, Remove link) on right-clicking a link, the toolbar Link button.
- Done when: e2e for add, edit, remove, paste; `make check` passes.

### V1.1-T14 Image menu
- [x] done
- Reads: FE§8.3 (Image), §8.4 (Open image)
- Do: the Image menu.
- Done when: e2e: each item; `make check` passes.

### V1.1-T15 Code highlighting and language picker [complex] [review]
- [x] done
- Reads: FE§8.4 (Code blocks); ADR-0004; standards §4
- Do: use `@milkdown/kit/component/code-block` with CodeMirror languages loaded on demand. If it needs a package that is not approved, escalate.
- Done when: corpus stays at zero diffs, including unknown languages and code fences with extra info; e2e picks a language; the initial bundle does not grow by the language packs.

### V1.1-T16 Table handles and menus
- [x] done (split into T16a/T16b; both ticked)
- Reads: FE§8.3 (Table row, Table column), §8.4 (Tables); `table-tools.ts`
- Do: row and column handles with the two menus, adding move row and column; remove the floating table toolbar.
- Done when: unit tests for each operation; e2e per menu; corpus stays at zero diffs.
- Split (V1.1 session): T16a and T16b below; both together satisfy T16.

#### V1.1-T16a Table move commands, toolbar removal
- [x] done
- Reads: as T16.
- Do: add move-row-up/down and move-column-left/right commands to `table-tools.ts` (header row never moves or deletes), wire `run('table:<op>')`, delete the floating table toolbar (plugin, CSS, test).
- Done when: unit tests for each operation pass; corpus stays at zero diffs.

#### V1.1-T16b Table row and column handles with menus
- [x] done (split into T16b1/T16b2; both ticked)
- Reads: as T16, plus FE§8.2.
- Split (V1.1 session): T16b1 and T16b2 below; both together satisfy T16b.

#### V1.1-T16b1 Table handles and menu requests in the editor
- [x] done
- Reads: as T16b.
- Do: a `table-handles.ts` plugin — hovering a table shows a row handle and a column handle (read-only: none), a handle click selects its row/column and reports a `table-row`/`table-col` request carrying the ops that can run, Shift+F10 in a table opens the row menu; the selection helpers it needs come from `table-tools.ts`; unit tests.
- Done when: unit tests pass; `make check` green.

#### V1.1-T16b2 Table row and column menus in the app
- [x] done
- Reads: as T16b.
- Do: Table row and Table column menu components per FE§8.3 with unavailable items omitted (header row, edges), wiring in `page-screen.tsx`, handle CSS, e2e per menu.
- Done when: e2e per menu (mouse, keyboard, touch) passes; viewer sees no menu; `make check` green.

### V1.1-T17 Sweep
- [x] done
- Reads: FE§7, §8.2
- Do: check every menu against §8.2 and fix gaps: keyboard, touch, read-only, both themes; add the new menus to the accessibility specs; update `CHANGELOG.md`.
- Done when: `make check` and `make e2e` pass.

### V1.1-T18 Story check
- [x] done
- Reads: `specs/polish.md` user stories 1–24
- Do: go through each story in the running app and list in `docs/reviews/V1.1.md` whether it works and which test covers it. Do not fix anything here; add a task for each gap.
- Done when: the file lists all 24 stories.

### V1.1-T19 Menu item shortcuts (V1.1-T18 gap, story 7)
- [x] done
- Reads: FE§5, §8.2, §8.3; `apps/web/src/features/actions/`, `packages/editor/src/milkdown/actions.ts`, `apps/web/src/features/pages/block-menu.tsx`
- Do: give menu items their shortcuts per FE§5 (History `⌘⇧H` in the TopBar menu, the block-kind shortcuts in the Block menu, etc.): populate `shortcut` in the app registry and `BLOCK_ACTION_META`, and render it in `block-menu.tsx` like `action-menu-items.tsx` does. Platform-aware display (`⌘` vs `Ctrl`) per FE§8.2.
- Done when: unit/e2e shows a shortcut on at least the History item and the Block menu kinds; `make check` passes.

### V1.1-T20 Turn into on a selection test (V1.1-T18 gap, story 2)
- [x] done
- Reads: `packages/editor/src/milkdown/actions.test.ts`
- Do: add a unit test that selects several blocks and runs a Turn into kind, asserting every covered block converts (FE§8.3: "With several blocks selected, Turn into, Duplicate and Delete apply to all of them").
- Done when: the test passes; `make check` passes.

### V1.1-T21 ⌘K link dialog e2e (V1.1-T18 gap, story 8)
- [x] done
- Reads: FE§8.4; `e2e/link.spec.ts`
- Do: e2e: with editor text selected, Ctrl/Cmd+K opens the Link dialog (not the quick switcher) and Save links the selection; with no selection the quick switcher opens.
- Done when: the e2e passes; `make check` passes.

### V1.1-T22 Row delete undo e2e (V1.1-T18 gap, story 19)
- [x] done
- Reads: FE§8.5; `e2e/undo.spec.ts`, `e2e/row-menu.spec.ts`
- Do: e2e: delete a collection row from its menu, click Undo in the toast, the row is back.
- Done when: the e2e passes; `make check` passes.

**Gate R9** — review, then release `v1.1.0` (owner).

---

# V1.2 — Look

Product spec: `specs/polish.md`; the agreed design: `docs/design/v1.2/`; how to run these: `docs/handoff-v1.2.md`. Gate P2 passed (owner, 2026-12-31, Q-048).

### V1.2-T01 Design record into the specs
- [x] done
- Reads: `docs/design/v1.2/README.md`; FE§3, FE§4
- Do:
  - Update FE§2–4, API§2 and DB§1; write these tasks.
- Done when: The specs state the agreed look.

### V1.2-T02 Colors, radius, default theme and mark
_Split into T02a and T02b (size guard): T02a is the values and the default theme, T02b the component chrome. Both must be ticked to close T02._

### V1.2-T02a Colors, radius, default theme and mark: tokens
- [x] done
- Reads: FE§4; `docs/design/v1.2/screens/after-page.png`, `v2-light.png`
- Do:
  - `apps/web/src/styles/globals.css`: replace the `--c-*` values with FE§4 (`:root` light, `.dark` dark) as space-separated RGB; add `raised`, `well`, `border-strong`, `accent-soft`, `on-accent`, `warn`, `warn-soft`, plus shadow and scrim variables. Set `color-scheme` for each theme.
  - `apps/web/tailwind.config.ts`: add the new color names; radius `control` 8px, `menu` 12px, `dialog` and `surface` 14px; `boxShadow.float` from the variable.
  - `apps/web/src/components/layout/theme.tsx`: default is `dark`. A stored `light`, `dark` or `system` is kept. Put `class="dark"` on `<html>` in `apps/web/index.html` so there is no light flash.
  - Replace `apps/web/public/favicon.svg` with `docs/design/v1.2/mark.svg`.
  - Do not touch published pages (`internal/share/public.go`): not designed yet.
- Tests: unit tests for the theme default and the stored `system` choice. `e2e/a11y.spec.ts` and `e2e/z-a11y.spec.ts` switch themes with `emulateMedia`, which only works with `system`: set `localStorage["thicket.theme"] = "system"` there, or they audit dark twice.
- Done when: Both themes use only FE§4 values, and `make check` and `make e2e` pass (including axe in both themes). If axe reports low contrast with a FE§4 value, escalate; do not change the value.

### V1.2-T02b Colors, radius, default theme and mark: component chrome
- [x] done
- Reads: FE§4; `docs/design/v1.2/screens/after-page.png`, `after-menu.png`
- Do:
  - `apps/web/src/components/ui/`: menus, dialogs, popover, toast and inputs use `raised`, `border-strong`, the new radius and shadow. The primary button uses `accent` with `on-accent`. Search `apps/web/src` and `packages/editor` for `text-white`, `bg-black/40` and `shadow-lg` and replace them with tokens.
- Done when: No `text-white`, `bg-black/40` or `shadow-lg` remains in `apps/web/src` or `packages/editor`; `make check` and `make e2e` pass.

### V1.2-T03 Frame and sidebar
- [x] done
- Reads: FE§3.1; `docs/design/v1.2/screens/after-space-b.png`, `v2-mobile-side.png`
- Do:
  - `apps/web/src/components/layout/app-shell.tsx`: frame on `bg-subtle`; content (top bar and main) as a sheet on `bg` with border, `rounded-surface`, 8px margin; no inset below 768px. Remove the top bar's bottom border.
  - `apps/web/src/components/layout/sidebar.tsx`: order is mark + `WorkspaceMenu`, **New page**, **Search** (with `⌘K`/`Ctrl K`), Favorites, Recent, Spaces; Trash and Settings (admin only) pinned to the bottom. `navItems` and its test change to match.
  - Search opens the quick switcher: add `features/search/switcher-request.ts` following `features/pages/history-request.ts`, and listen in `quick-switcher.tsx`. The `/search` page stays.
  - New page creates a root page in the current space (route or open page), else the first space you can edit; hidden when there is none. Reuse the logic in `features/pages/use-new-page-shortcut.ts`; do not change what `⌘N` does.
  - Active row `bg-accent-soft`; nested tree rows get a left guide line in `border`.
- Tests: unit tests for New page visibility (reader, editor, no spaces); e2e for New page, Search, and the drawer on a phone viewport.
- Done when: The sidebar matches FE§3.1 on desktop and phone.

### V1.2-T04 User menu and theme choice
- [x] done
- Reads: FE§3.1; `specs/polish.md` story 29
- Do:
  - `apps/web/src/features/auth/components/user-menu.tsx`: the menu holds Profile, Theme (dark, light, system, current one marked) and Log out; it moves to the sidebar bottom. Keep `data-testid="user-menu"`.
  - `apps/web/src/components/layout/top-bar.tsx`: remove the theme button and user menu from the bar. History lives in the page `⋯` menu; remove a separate History button if one is there.
  - The phone "More actions" menu keeps Publish and the page actions. The theme and account items stay reachable on a phone through the drawer.
  - `e2e/helpers.ts`, `e2e/mobile.spec.ts`, `e2e/auth.spec.ts` rely on the current places: update their selectors, keeping what they assert.
- Tests: e2e: change the theme from the user menu and reload.
- Done when: The top bar has no theme or user control and e2e passes.

### V1.2-T05 Space recent list and child counts  [review]
- [x] done
- Reads: API§2.3, API§2.4; S§1–3, S§5
- Do:
  - `apps/api/internal/page/query.sql`: a query for a space's live pages by `updated_at` desc with a limit (filter `deleted_at IS NULL`); add `child_count` to `ListChildren`.
  - OpenAPI in `packages/api-schema/openapi.yaml`: `GET /spaces/{spaceId}/recent` and optional `childCount` on `PageSummary`; `make gen`.
  - Service and handler with the same viewer check as the tree endpoint (unreadable space answers as the tree does). `excerpt`: the body without Markdown syntax (parse with `internal/markdown`'s parser, keep text nodes; skip code blocks, HTML and embeds; link pages show display text, never ids), whitespace collapsed, cut to 160 characters on a rune boundary. Never log it.
- Tests: integration: order, default and max limit, another user's private space, deleted pages, empty body, a wiki link (no UUID in the excerpt), `childCount` ignoring deleted children.
- Done when: The tests pass against real Postgres.

### V1.2-T06 Space home
- [x] done
- Reads: FE§3.2; `docs/design/v1.2/screens/after-space-b.png`
- Do:
  - Rebuild `apps/web/src/features/spaces/space-page.tsx`: mark (or space emoji), name, description, find field, up to three cards from `/spaces/{spaceId}/recent`, then the tree's top level in two columns with "n pages". One column below 768px.
  - The field opens the switcher limited to this space (extend `switcher-request.ts` with a `spaceId`; `/pages/suggest` already takes it). **+** creates a root page; hide it from readers.
  - Keep Export, Import and Settings in the page header, with their `data-testid`s. Keep `space-title`, `space-root-pages` and `space-recent`.
- Tests: unit tests for reader and editor, empty space; e2e in `e2e/layout.spec.ts`.
- Done when: The screen matches FE§3.2.

### V1.2-T07 Page look
- [x] done
- Reads: FE§4; `docs/design/v1.2/README.md`; `docs/design/v1.2/screens/after-page.png`
- Do:
  - Title 34px with tight letter spacing; tags as pills with a leading `#` on `raised`.
  - Properties without a box: a rule above and below (`properties-panel.tsx`).
  - Editor content (`globals.css`, `.thicket-*` and ProseMirror rules): quote with an `accent` bar, callout on `accent-soft` with 12px radius, code block on `well` with the language picker in a header, checkboxes in `accent` (dark outline `#6e7265`).
  - CSS and class changes only. Do not change stored Markdown or editor behaviour.
- Tests: existing editor and corpus tests; `make perf-e2e`.
- Done when: The page matches the screenshot, the round-trip corpus has zero diffs and perf stays under its limits.

### V1.2-T08 Drawn page and collection icons
- [x] done
- Reads: `specs/polish.md` story 28
- Do:
  - `apps/web/src/components/page-icon.tsx`: without an emoji, draw a `lucide-react` page icon, or a table icon for collections. Use it wherever a page is listed: tree, favorites, recent, breadcrumbs, switcher, search, tags, cards.
  - Replace any remaining text character used as an icon.
- Tests: unit test for the three cases (emoji, page, collection).
- Done when: Every list of pages shows an icon.

### V1.2-T09 Collections, quick switcher and stamps
- [x] done
- Reads: FE§4; `docs/design/v1.2/README.md`; `screens/after-collection.png`, `after-palette.png`
- Do:
  - View tabs and filters as pills (active: `accent-soft` and `accent`). Option chips become pills and keep their option colors. Table rows 40px with hover.
  - `apps/web/src/features/search/components/quick-switcher.tsx`: 560px, top 14%, scrim, selected row `accent-soft`, footer of key hints.
  - Timestamps, counts and shortcuts use `font-mono`.
- Tests: existing switcher and collection tests; e2e for the switcher by keyboard.
- Done when: Both match the screenshots and keyboard use is unchanged.

### V1.2-T10 Tooltips, empty and loading states
Split into sub-tasks (size guard, AGENTS §4); each commits separately.
- [x] done
- Reads: `specs/polish.md` stories 26, 27

#### V1.2-T10a Tooltips on icon-only buttons
- [x] done
- Every icon-only button has an `aria-label` and a tooltip from `components/ui/tooltip.tsx`, shown on hover and keyboard focus (Radix Tooltip default).
- Tests: e2e: a tooltip appears on keyboard focus; axe passes.

#### V1.2-T10b Empty states
- [x] done
- Empty states (space, collection, search, trash, tags) say what is missing and offer the next action if the user may take it.

#### V1.2-T10c Loading skeletons
- [x] done
- Replace "Loading…" text with skeleton blocks in `bg-hover`, announced with `role="status"`; no animation when reduced motion is asked for.

### V1.2-T11 Properties panel hidden when empty
- [x] done
- Reads: `specs/polish.md` story 32; FE§8.1–8.3
- Do:
  - A page with no properties shows no panel and no "Properties" toggle.
  - Add an `page.addProperty` action to `features/actions/registry.ts` (`edits: true`) in the top bar page menu; it shows the panel with an empty row. Follow how `page.history` reaches the page screen.
  - Collection rows always show their properties.
- Tests: unit and e2e for a page without properties, adding one, removing the last, a reader, and a row.
- Done when: All cases behave as listed.

### V1.2-T12 Search filters
- [x] done
- Reads: `specs/polish.md` story 33; API§2.6
- Do:
  - `apps/web/src/features/search/pages/`: selects for space, tag (from `GET /tags`) and updated (any time, today, past week, past month).
  - Each is kept in the address (`spaceId`, `tag`, `updated`); the API gets `updatedAfter` as an RFC 3339 time computed from `updated`.
  - Extend `useSearch` in `features/search/api.ts` and include every filter in its query key. No API change.
- Tests: unit tests for the address and query; e2e that each filter narrows the results.
- Done when: Filters combine and survive a reload.

### V1.2-T13 Tag changes: job and endpoints  [complex] [review]
- [x] done
- Reads: API§2.6 (Tag changes), API§2.11 step 5; DB§1; MD§2; S§1–3; `apps/api/internal/page/rename.go`
- Do:
  - Migration (`make db-new name=add_tag_change_job_kind`) inserting `TAG_CHANGE` into `ref_job_kind`; `make migrate && make gen`.
  - The three endpoints (OpenAPI, handlers, service), admin only.
  - `internal/page/tag_change.go`: handler modelled on `RenameLinksHandler`, including the presence retry; rewrite front-matter with `frontmatter.Patch`. Register it in `cmd/thicket-api/main.go` and add the kind to `requeueJobKinds` in `internal/backup/restore.go`.
  - A new sqlc query writes `frontmatter_raw` and `properties` the way `UpdatePageBody` writes content (same `updated_at` opt-out and version check).
- Tests: integration: non-admin 403; rename, case-only rename, merge into a tag the page already has, delete of the only tag; untouched front-matter lines; list and single-string `tags`; trashed page unchanged; presence retry; concurrent save wins.
- Done when: All cases pass. Split into T13a (endpoints) and T13b (job) if over the size guard. Do not start if the owner has changed Q-049.
- Split (over the size guard): T13a = migration + OpenAPI + the three admin endpoints enqueuing `TAG_CHANGE`; T13b = the job handler, the front-matter rewrite query, wiring and the behaviour integration tests. The Tests list above belongs to T13b.
  - [x] T13a endpoints and migration
  - [x] T13b job handler and rewrite

### V1.2-T14 Tag settings page
- [x] done
- Reads: `specs/polish.md` story 34; API§2.6; FE§2
- Do:
  - Route `/settings/tags`, admin only, linked in `features/settings/settings-layout.tsx`.
  - A table of tag and page count with rename (inline field), merge (dialog with a select) and delete (confirm dialog). Poll `GET /jobs/{jobId}` and refresh when it finishes; show the server's message on 409.
- Tests: unit tests for each action; e2e for rename and merge.
- Done when: An admin can do all three and a non-admin cannot open the page.

### V1.2-T15 Close v1.2
- [x] done
- Reads: `specs/polish.md` (Done when)
- Do:
  - After the owner approves the app's look: delete `prototype/`, `AGENTS.md` §10, `specs/prototype.md` and any Makefile or CI reference to them.
  - Add the CHANGELOG entries under Unreleased (the 1.1.0 fixes already there ship with v1.2). Do not tag or release: owner only.
- Done when: `make check` and `make e2e` pass.

---

# V1.3 — Connected tools

Product and technical spec: `specs/mcp.md`. Do the tasks in order. Comes before V1.4 (owner, 2027-01-01). Tasks marked [review] must be reviewed by a model other than the one that wrote them before the gate.

### V1.3-T01 Migrations and setting
- [ ] done
- Reads: MCP§2, DB§13, S§1–3
- Do: the migrations of DB§13; `make migrate && make gen`; setting `mcp.enabled` (bool, default true) in `internal/setting`.
- Done when: `make check` passes, including the upgrade and N-1 jobs' local targets (`make upgrade-check n1-check`).

### V1.3-T02 Access tokens: service and endpoints  [review]
- [ ] done
- Reads: MCP§3 (all but §3.3), API§1
- Do: `internal/accesstoken` (service, handler, `query.sql`), the six endpoints of MCP§3.4 in `openapi.yaml`, authz matrix rows.
- Done when: integration tests cover each endpoint, selectable spaces for a member and for an admin, limits, and that the secret is returned once and only its hash stored.

### V1.3-T03 What ends a token  [review]
- [ ] done
- Reads: MCP§3.3, DB§12
- Do: revoke on disable, admin reset and CLI reset; revoke all in the restore's step 5; retention purge of soft-deleted tokens and their space rows (children first, and when a user or space is purged).
- Done when: an integration test per trigger, and a purge test.

### V1.3-T04 History of tool writes  [review]
- [ ] done
- Reads: MCP§5, DB§5.1
- Do: a `via` argument on the page service's write path (`applyWrite`, create and row create); the snapshot-first rule; no coalescing into a tool's revision; `via` in the revision API and history drawer.
- Done when: integration tests for both cases in MCP§7 and for ordinary coalescing unchanged; a component test for the label.

### V1.3-T05 MCP endpoint and read tools  [complex] [review]
- [ ] done
- Reads: MCP§3.1–3.2, MCP§4.1–4.3, MCP§7
- Do: add the Go SDK; `internal/mcp`: sign-in middleware, the checks of MCP§4.2 in order, rate limits, a server built per request from the token's access, and the six read tools; mount `/mcp`; Caddy and Vite proxies.
- Done when: the read, sign-in and refusal tests of MCP§7 pass through the SDK client, and `/mcp` answers through the compose stack.

### V1.3-T06 Write tools  [complex] [review]
- [ ] done
- Reads: MCP§4.3–4.4, MCP§5
- Do: the four write tools through the `page` and `collection` services, with the refusals of MCP§4.4.
- Done when: every write and refusal test of MCP§7 passes.

### V1.3-T07 Web: access tokens page and switch
- [ ] done
- Reads: MCP§3.4, MCP§6, FE§1–4
- Do: `features/accesstokens`, the `/settings/access-tokens` route and navigation for every user, the admin list, the switch on General.
- Done when: component tests pass; an e2e creates a token, calls `list_spaces` on `/mcp` with it, revokes it and gets 401. `make e2e` passes.

### V1.3-T08 Documentation
- [ ] done
- Reads: MCP§1, MCP§3, MCP§6
- Do: `docs/user/connected-tools.md` (create a token; set up Claude Code and OpenCode, checked against the running server; what a tool can and cannot do; that page text a tool reads may be sent to its model provider; the HTTP warning). Add it to `docs/user/index.md`; update the FAQ, `docs/user/settings.md`, `docs/security-checklist.md`, the README (features; move "planned" to present) and `CHANGELOG.md` under Unreleased.
- Done when: a fresh install connects both tools by following the page only (say which you could not try).

**Gate R11** — review by a different model from the implementer. The owner tags `v1.3.0`.

---

# V1.4 — SSO

### V1.4-T01 Identity provider migrations
- [ ] done
- Reads: DB§10
- Do: migration DB§10.1; `make gen`.

### V1.4-T02 Generic OIDC with Google preset  [complex] [review]
- [ ] done
- Reads: API§2.12, ADR-0011
- Do: `internal/auth/oidc`:
  - provider config in settings (`auth.oidc.providers`: list of `{key, name, issuer, clientId, clientSecret, scopes, allowSignup}`; the secret is stored under the `secret.` prefix);
  - Google preset (issuer `https://accounts.google.com`);
  - discovery with `coreos/go-oidc/v3` and auth-code flow with PKCE, `state` and `nonce` via `x/oauth2`;
  - account linking: an existing identity logs in; else if `email_verified` and an existing live user has that email, link and log in; else create the user if `allowSignup` and the signup mode permits; else reject with a message;
  - settings `auth.password_login_enabled` (default true; cannot be disabled unless at least one admin has a linked identity).
- Done when: integration tests against a mock OIDC server (in-process, using go-oidc's test utilities or a minimal stub) cover each linking path; manual test against Google documented.

### V1.4-T03 Login UI and admin settings for providers
- [ ] done
- Reads: API§2.12, FE§2
- Do: provider buttons on login and signup; `/settings/authentication` with a provider list, add (Google preset or generic), test-connection button (discovery fetch), callback URL display.

### V1.4-T04 Documentation recipes
- [ ] done
- Do: `docs/user/sso.md` with Google, Authentik, Authelia, Keycloak and Pocket ID walkthroughs.

**Gate R12** — release `v1.4.0`.

Later 1.x candidates (order per `roadmap.md` post-1.0 backlog): trusted header auth, API tokens, collection relations/rollups, comments, mentions and notifications, PWA offline reading, optional real-time collaboration.
