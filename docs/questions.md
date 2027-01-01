# Questions queue

Open questions that block or would change an implementation. Agents: when a spec is unclear, contradictory, or missing something security-relevant, stop and add an entry here instead of guessing (AGENTS.md §7). The owner or the reviewer model answers in the same file; answered entries are never edited except to append the answer and follow-up.

Entry format and numbering (`Q-nnn`, next: **Q-034**) are defined in [ai-workflow.md §5](../ai-workflow.md).

---

## Q-nnn (task ID) Short title
- Asked by: model, YYYY-MM-DD
- Question: what is being asked, with file:line references
- Options: A) … B) … (with trade-offs)
- Recommendation: A because …
- Answer (owner | reviewer model, date): _(pending)_
- Follow-up: spec updated in <file>#<section> / no change

## Q-001 (R0-F11) Go package naming: plural or singular
- Asked by: anthropic/claude-opus-5-5, 2026-12-20
- Question: engineering-standards.md §5 (Go layout) gives domain packages as plural examples (`internal/pages`, `spaces`), while AGENTS.md §6 says "the domain noun, singular: `page`, `space`, …". The code follows AGENTS.md (`internal/setting`). Which is canonical?
- Options: A) Singular (AGENTS.md §6); fix the examples in standards §5. B) Plural; rename `internal/setting` and the rest.
- Recommendation: A, because the code already uses it, it matches Go convention, and it means no churn.
- Answer (owner, 2026-12-20): Singular for models, package names and source file names; plural for collections and list variables. Existing files are renamed following Go and coding practice.
- Follow-up: naming rule added to engineering-standards.md §5 and the plural Go-layout examples fixed. Renames: `queries.sql` → `query.sql` (AGENTS.md, database.md §11, plan, sqlc, query-lint); sqlc model types made singular; `httpx/errors.go` → `error.go` (api.md); `setting/defaults.go` → `definition.go` (configuration.md); `api/queries.ts` → `query-key.ts` (frontend.md). Kept by convention: `routes.tsx`, `types.ts`, `globals.css`, `models.go`.

## Q-002 (M0-T11) Licence-check tools and `dbmate --strict` differ from the plan
- Asked by: anthropic/claude-opus-5-5, 2026-12-20
- Question: The M0-T11 plan names `go-licenses check` and `license-checker --onlyAllow`, and also `dbmate --strict up`. Here is what was built and why:
  - `license-checker@25` crashes on SPDX parsing, so CI uses `scripts/check-licenses-web.sh`, which runs `pnpm licenses list --prod --json` against the ADR-0012 allow-list.
  - `go-licenses check` reports the repo's own modules as `Unknown`, so `scripts/check-licenses-go.sh` uses `go-licenses csv` and filters out `github.com/flungster/thicket`.
  - dbmate v2.39 has no `--strict` flag (CI failed on it), so CI runs `dbmate up`. The committed `db/schema.sql` diff still detects any drift.
- Options: A) Accept the scripts and correct the plan's M0-T11 wording. B) Find a maintained alternative to `license-checker`.
- Recommendation: A. The scripts enforce the same allow-list, and nothing approved does it better.
- Answer (owner, 2026-12-20): A. Accept the scripts and plain `dbmate up`.
- Follow-up: implementation-plan.md M0-T11 wording updated.

## Q-003 (M0-T11) Release workflow not yet exercised by a test tag
- Asked by: anthropic/claude-opus-5-5, 2026-12-20
- Question: M0-T11's done-when needs "a test tag `v0.0.1-rc.1` builds and pushes both images for both architectures". Only the owner may push tags (AGENTS.md §9), so `release.yaml` has never run, but the task box is ticked.
- Options: A) The owner pushes `v0.0.1-rc.1` before tagging `m0-done` and confirms the GHCR images. B) Accept this as deferred to the first real release.
- Recommendation: A. The multi-arch buildx and GHCR permissions can only be verified this way.
- Answer (owner, 2026-12-20): B. Deferred; the release workflow is first exercised by the first real release.
- Follow-up: implementation-plan.md M0-T11 done-when updated.

## Q-004 (M0-T10) `deploy/compose.yaml` adds `name:` and `build:` beyond standards §6
- Asked by: anthropic/claude-opus-5-5, 2026-12-20
- Question: M0-T10 says "`deploy/compose.yaml` exactly as S§6". The file adds `name: thicket`, which keeps the project/volume names stable no matter which directory it is run from, and a local `build:` fallback for each image, which lets you build before GHCR images exist.
- Options: A) Keep both and add them to the standards §6 reference. B) Remove both so the file matches §6 exactly.
- Recommendation: A for `name:`. For `build:`, prefer B, so that end-user compose files only pull published images. A dev override file can provide the builds.
- Answer (owner, 2026-12-20): keep `name:`, drop `build:`; local builds via an override file.
- Follow-up: `name:` added to the engineering-standards.md §6 reference compose; `build:` moved to deploy/compose.build.yaml (a60f333).

## Q-005 (M0-T09, M0-T12) Toolchain dependencies not named in standards §4.2
- Asked by: anthropic/claude-opus-5-5, 2026-12-20
- Question: These devDependencies are not listed by name in §4.2, but each is a standard companion of an approved tool: `jsdom` (Vitest DOM environment), `@types/node`, `@types/react*`, `@eslint/js` and `globals` (ESLint flat config), and `@vitejs/plugin-react` (Vite). Unused runtime dependencies (`@milkdown/react`, `@milkdown/preset-gfm`, which `@milkdown/kit` already re-exports, and the editor's `@testing-library/react`) were removed under R0-F11.
- Options: A) Treat the companion packages of approved tools as approved, and add that sentence to §4.2. B) List each one explicitly in §4.2.
- Recommendation: A. It is less churn and keeps the list focused on real choices.
- Answer (owner, 2026-12-20): A. Companion packages of approved tools count as approved.
- Follow-up: sentence added under engineering-standards.md §4.2.

## Q-006 (R1-F17) E2E suite: compose stack or throwaway stack
- Asked by: anthropic/claude-opus-5-5, 2026-12-20
- Question: implementation-plan.md M1-T14 says "Playwright smoke suite running against the compose stack in CI (`make e2e`)". `scripts/e2e-api.sh:22-30` instead starts a bare `postgres:18` container, a locally built `thicket-api` and Vite. CI therefore never exercises `deploy/compose.yaml` or the built images.
- Options: A) Keep the throwaway stack for `make e2e` (fast, works without image builds) and correct the plan wording. B) Build both images in the CI e2e job and run the suite against `deploy/compose.yaml` plus `deploy/compose.build.yaml`. C) Both: throwaway stack locally, compose stack in CI.
- Recommendation: C. Local runs stay fast, and CI proves the images and the compose file actually work, which is what the plan wanted.
- Answer (owner, 2026-12-20): C. Throwaway stack for local `make e2e`; the CI e2e job builds the images and runs the suite against the compose stack.
- Follow-up: CI e2e job reworked to build + run against `deploy/compose.yaml` (+ `compose.build.yaml`). Done in a489776 (`make e2e-compose`, scripts/e2e-compose.sh; 8/8 specs pass against the built stack); the image builds it exposed needed a go.sum fix (a6ae14b).

## Q-007 (R1-F18) Strict server interface vs hand-parsed JSON
- Asked by: anthropic/claude-opus-5-5, 2026-12-20
- Question: api.md §1.1 says oapi-codegen generates "a strict server interface for chi" and handlers "never hand-parse JSON". The oapi-codegen config (from M0) generates the plain chi server, so M1 handlers decode bodies by hand (`decodeJSON`, `server.go:899`; a hand-written move body at `server.go:612-629`) in 12 places.
- Options: A) Switch to `strict-server: true` and port the handlers, as a planned refactor task (large: every handler changes signature). B) Keep the plain server, but decode only into the generated request types (no hand-written body structs), and change api.md §1.1 to say so.
- Recommendation: A, as its own task at the start of M2 before more handlers are added; it also gives typed responses and one place for error mapping (helps Q-009).
- Answer (owner, 2026-12-20): A. Port to the generated strict server as its own task at the start of M2.
- Follow-up: added as M2-T00 in implementation-plan.md, to run before M2-T01.

## Q-008 (R1-F19) Extra request fields: `visibility` on POST /spaces, `icon` on POST /pages
- Asked by: anthropic/claude-opus-5-5, 2026-12-20
- Question: api.md §2.3 gives `POST /spaces` as `{ name, slug?, icon?, description? }` and §2.4 gives `POST /pages` as `{ spaceId, parentId?, title?, afterId?, contentMd?, frontmatterRaw? }`. `openapi.yaml` (SpaceCreateRequest, PageCreateRequest) and the handlers (`server.go:388-394`, `695-699`) also accept `visibility` and `icon`.
- Options: A) Remove both fields from openapi.yaml and the handlers (visibility via PATCH, icon via PUT). B) Keep them and add them to api.md.
- Recommendation: B. Both are harmless conveniences already covered by authz (only the creator sets them) and avoid a second request; but it is a spec change, so it needs the owner.
- Answer (owner, 2026-12-20): A. Remove `visibility` from `POST /spaces` and `icon` from `POST /pages`; set them via PATCH/PUT afterwards.
- Follow-up: fields removed from openapi.yaml and the handlers (4f2e794); visibility is set via PATCH /spaces, icon via PUT /pages.

## Q-009 (R1-F20) Handlers in `internal/api` vs in each domain package
- Asked by: anthropic/claude-opus-5-5, 2026-12-20
- Question: engineering-standards.md §5 says "Each domain package has its service, its sqlc queries and its HTTP handlers" and "map domain errors to HTTP status codes in one place". Since M0 the generated server lives in `internal/api` and all handlers implement it there (`server.go`, 927 lines, plus `files.go`); error mapping is split across `writeSpaceError`, `writePageError`, `writeFileError` and inline switches.
- Options: A) Keep handlers in `internal/api` (one generated interface needs one implementing type), split `server.go` into one file per domain (`space.go`, `page.go`, …), and centralise error mapping in one function; update standards §5. B) Move handlers into the domain packages and compose them into the generated interface.
- Recommendation: A. B fights the generated single interface and creates import cycles with `httpx`/`api` types; A keeps the intent (small files, one error map) with little churn.
- Answer (owner, 2026-12-20): B. Handlers move into the domain packages and compose into the generated interface; each domain maps its own errors to status codes in one place.
- Follow-up: generated server types moved to a leaf package so domain handlers can implement the interface without import cycles; handler bodies moved out of `internal/api`. Done in 1621cb9..06a62f7: `internal/openapi` (generated types), per-domain `handlers.go` in auth/setup/space/page/file, shared plumbing in `httpx` (SetupGate, GuardSetup, DecodeJSON), `internal/api` reduced to the composition root.

## Q-010 (R1-F28) Make the AI-provenance trailers optional
- Asked by: anthropic/claude-opus-5-5, 2026-12-20 (recorded after the fact; the R1 re-check found the change had no entry here)
- Question: AGENTS.md §5 and ADR-0013 made `AI-Model`, `AI-Model-Alias` and `AI-Tool` mandatory on every commit, enforced by the commit-msg hook and CI. A harness cannot reliably know which model actually produced a change, so the trailers were either guessed or blocked commits. Keep enforcing them?
- Options: A) Keep enforcement. B) Remove enforcement only: hooks still fill the trailers from local git config when configured, but only `Task` is required. C) Drop the provenance trailers entirely.
- Recommendation: B. It keeps provenance where it is known without forcing guesses.
- Answer (owner, 2026-12-20): B. Remove enforcement only.
- Follow-up: done in 5d1948e (commit-msg hook, scripts/check-trailers.sh, CI job, AGENTS.md §5, ai-workflow.md §3.1–3.2, CONTRIBUTING.md, ADR-0013 amendment).

## Q-011 (R2-F12) How the editor learns that an unresolved-form `[[Title]]` link is resolved
- Asked by: anthropic/claude-opus-5-5, 2026-12-21
- Question: markdown.md §3.1 resolves `[[Title]]` server-side into `page_links` but does not rewrite the stored text. The editor renders links from the Markdown alone, so every `[[Title]]` without a uuid shows as `wikilink-missing` and is not clickable, even when the server resolved it. Neither api.md nor the `Page` schema exposes resolution state.
- Options: A) Add `links: [{ title, pageId | null }]` (the page's live outgoing `page_links`) to the `GET /pages/{pageId}` response, and have the editor resolve `[[Title]]` by title through it. B) Add a separate `GET /pages/{pageId}/links` endpoint the editor queries. C) The editor resolves each `[[Title]]` itself through `/pages/suggest` (one request per distinct title; approximates the server rule and can disagree with `page_links`).
- Recommendation: A. One request, the same source of truth as backlinks, and it applies the server's read-scoped resolution (after R2-F04). It changes api.md §2.4 and openapi.yaml, so it needs the owner.
- Answer (owner, 2026-12-21): A. Add `links` to the `Page` response.
- Follow-up: api.md §2.4 (`GET /pages/{pageId}` row) updated in this commit: `Page` carries `links: [{ title, pageId }]` on every endpoint that returns it, `pageId` null when unresolved or unreadable by the caller. Implementation is R2-F12 (docs/reviews/R2.md).

## Q-012 (R2-F30) Testing a typed `[[Title]]` link that stays clickable after reload
- Asked by: anthropic/claude-opus-5-5, 2026-12-21
- Question: R2-F30 asks for an e2e test that types `[[` + a page title + `]]` as plain text — closing the autocomplete popup with `Escape` before typing `]]` — then reloads and clicks the resulting `.wikilink`. The popup in `packages/editor/src/milkdown/wiki-autocomplete.ts` deletes the whole `[[` trigger on `Escape` (deliberate per R2-F19, so the brackets do not serialize as literal text), so the prescribed interaction cannot produce a literal `[[Title]]` in the document. Typing `]]` without dismissing the popup does not pick a uuid link either: `handleKeyDown` intercepts only Escape and the arrow keys, so `]` is typed as plain text (and once the query contains a `]`, `detectWikiTrigger` stops matching and the popup closes). The document keeps the brackets, but on save remark-stringify escapes the opening pair, so `GET /api/v1/pages/<linking id>` returns `contentMd` `"\[\[Okapi overview]]\n"` (the two backslashes before the opening brackets are literal) — no uuid, but not the literal `[[Okapi overview]]` R2-F30 asked for either. How should the test reach a literal unresolved-form link?
- Options: A) Keep the current e2e coverage (create the `[[Title]]` page through the API, then open it) and mark R2-F30 as blocked-as-designed: no interaction in the editor leaves literal `[[Title]]` text to click. B) Change the autocomplete's `Escape` handling so dismissal keeps the typed `[[Title]]` as plain text, and write the test R2-F30 describes. C) Have the editor resolve `[[Title]]` from the page's `links` on load regardless of how the text got there, and test that through the editor.
- Recommendation: A. The behaviour R2-F30 describes cannot occur through the UI, so weakening or deleting the assertion is worse than recording why it is unreachable; B and C both change editor behaviour that R2-F19 and R2-F12b already settled.
- Answer (owner, 2026-12-21): A. The owner confirmed the premise: users do not hand-write Markdown in the web editor — it is WYSIWYG (Milkdown, ADR-0004) — and the `[[` autocomplete popup is the only path to a wiki link. The e2e keeps the API-created `[[Title]]` coverage; no editor change.
- Follow-up: R2-F30's Status set to blocked-as-designed in `docs/reviews/R2.md`; the R2 review file is fully closed.

## Q-013 (none) Stop recording which model wrote a commit
- Asked by: lmstudio-community/Qwen4-35B-A3B-MLX-6bit, 2026-12-21
- Question: Q-010=B kept `AI-Model` / `AI-Model-Alias` as optional, hook-filled trailers. In practice they are still wrong: every commit since then says `AI-Model: lmstudio-community/Qwen4-35B-A3B-MLX-6bit` because that is what `git config thicket.ai.model` holds, whatever model actually ran. Should we keep them?
- Options: A) Drop the authorship trailers entirely: no `AI-Model` / `AI-Model-Alias`, and stop filling them from git config. B) Keep them optional but stop guessing: only write a trailer when the model is known for certain. C) Status quo (optional, hook-filled).
- Recommendation: A. A guessed trailer is worse than none: it looks authoritative and stays wrong forever. `AI-Reviewed-By` / `Review` stay, because they name who reviewed, not who wrote.
- Answer (owner, 2026-12-21): A. Do not track which model was responsible for a commit.
- Follow-up: `AGENTS.md` §5, `docs/ai-workflow.md` §3.1–3.2 and §4.2 step 3, `CONTRIBUTING.md`, `.githooks/prepare-commit-msg` and `scripts/ai-provenance-report.sh` updated in the first commit; `docs/adr/0013-ai-provenance-and-review.md` and the M0-T01 / CI / release entries in `docs/implementation-plan.md` updated in the follow-up commit, so no doc still asks for a model trailer. `docs/adr/0012-license-mit.md` said "provenance is recorded per commit (ADR-0013)"; updated afterwards in `5666ac5`. `docs/reviews/R1.md` R1-F28 and the Q-010 entry still describe the earlier decision; they are historical records and stay.

## Q-014 (none) M3 scope decisions from the pre-implementation grilling
- Asked by: the grilling session (owner-initiated, "m3 and all related tasks"), 2026-12-21
- Question: Before starting M3, three rounds of grilling settled scope, terminology and editor questions. All answers below are the owner's, given 2026-12-21.
- Decisions:
  1. Scope: close the R2 leftovers first (Q-012 = A; R2-F37 stays a recorded deviation), then M3-T01…T10 in plan order, one task per commit; then the R3 review gate, then tag `m3-done` and release `v0.3.0`.
  2. Font sizes and text-size controls: rejected. Markdown has no font-size syntax (ADR-0001), and Notion — the reference product — has no font-size picker either; its closest features (Default/Serif/Mono page font, small-text toggle) are page-level presentation that does not survive Markdown export. Headings and bold/italic cover emphasis and hierarchy.
  3. Right-click context menus and a selection formatting bubble menu: deferred to post-1.0 and listed first in the roadmap's Later 1.x row; the exact milestone is decided during M7 planning. The slash menu plus Markdown shortcuts remain sufficient for v0.3.
  4. Smart lists: M3-T01 verifies the `- ` / `1. ` input rules (typing and paste) and adds Tab/Shift-Tab sub-bullet nesting if missing.
  5. Undo/redo: new task M3-T01a, editor-only (⌘Z / ⌘⇧Z; CodeMirror's native undo in raw mode). No undo for destructive actions — trash keeps its confirmation dialog; undo-toasts join the post-1.0 list.
  6. "Restore" keeps one word for both operations (trash restore, revision restore), disambiguated by location, never by renaming. Restoring a revision of a trashed page is rejected with 409: restore the page from the trash first.
  7. Presence is advisory only: in-memory, never blocking, never stored; its only side effect is delaying rename propagation for pages with an active editor.
  8. `GLOSSARY.md` is created at the repository root and seeded with the M3 terms; new terms are added as they crystallise.
- Follow-up: `docs/implementation-plan.md` (M3-T01 Do/Done-when lines, new M3-T01a), `docs/specs/frontend.md` §5 (undo/redo shortcuts), `docs/roadmap.md` (Later 1.x row), `GLOSSARY.md` (new), `AGENTS.md` §2 (map row) — all in one follow-up commit.

## Q-015 (M3-T07c) Last purge run stats on the retention page
- Asked by: M3-T07c implementer, 2026-12-21
- Question: CFG§2 and implementation-plan M3-T07c require the retention page to show the timestamp and row counts of the last purge run. T07a stores exactly that in the PURGE job's `result` column, but the only APIs that read job results (API§2.10: `GET /jobs/{jobId}`, `GET /system/jobs`) are M6 scope. No endpoint exists yet to fetch the stats.
- Options: A) Defer the stats block to M6 and ship the fields + plain-language summaries now. B) Add a narrow admin endpoint (e.g. `GET /api/v1/settings/purge-status`) in M3, outside the spec's endpoint table. C) Pull `GET /system/jobs` forward from M6.
- Recommendation: A. The M6 endpoint is the spec's intended source; a parallel endpoint would be throwaway API surface, and pulling M6 forward mixes milestones. The web change in M6 is one hook + a block in `retention-page.tsx`.

## Q-016 (R3-F38) Who counts as "editing" in the presence banner
- Asked by: R3-F38 implementer, 2026-12-22
- Question: The banner says "X is also editing" for people who only have the page open (`apps/web/src/features/pages/page-screen.tsx`, `presence-banner`). The client already sends `editing` with each heartbeat and `internal/presence/store.go` stores it, but API§2.7 defines the response as `{ editors: [{ id, displayName }] }`, "others active in last 45 s", so the web app cannot tell readers from editors. No spec says who counts as editing. A related limit: the client reports `editing: true` only for 15 s after a keystroke and beats every 20 s, so a short edit can be missed.
- Options: A) Add `editing: boolean` to each entry (amend API§2.7 and OpenAPI); the banner names only editors, the TopBar initials keep showing everyone. Also widen the client's editing window to at least the 20 s beat. B) Return only editing users; changes what "others active" means and also hides readers from the TopBar. C) Keep the behaviour and change the banner copy to "X is also here" (plan M3-T08 says "is also editing").
- Recommendation: A. It is additive, and the data is already collected.
- Answer (owner | reviewer model, date): **A** (owner, 2026-12-23). API§2.7 amended.

## Q-017 (R4-F39) Attachment still referenced after its owning page is purged
- Asked by: R4-F39 implementer, 2026-12-23
- Question: database.md §12 deletes attachments "only referenced by purged pages". An attachment is owned by one page (`attachments.page_id`), and download access follows that page. When the owner is purged while another page still links the file, the file must be kept and needs a new owner. The spec does not say which, and the choice decides who can read it.
- Options: A) Move it to a referring page: live before trashed, the old owner's space before others (implemented). A link from another space then makes the file readable to that space. B) Move it only within the same space, otherwise keep it with no owner: nothing gains access, but the image breaks on the referring page. C) Check `[viewer]` against every referring page at download time (api.md §2.5 change).
- Recommendation: A. The referring page is meant to show the file, and writing the link needs the attachment id.
- Answer (owner | reviewer model, date): **A** (owner, 2026-12-23). Keep as implemented.

## Q-018 (R4-F13) Should a CLI password reset revoke the user's sessions?
- Asked by: R4-F13 implementer, 2026-12-23
- Question: `thicket-api user reset-password` sets a temporary password but keeps the user's sessions (`auth.ResetPassword`). The spec requires revocation only for the admin reset endpoint and says nothing about the CLI. An operator may use the CLI because the account was taken over, and the intruder then stays signed in.
- Options: A) The CLI revokes every session of the user, like the admin endpoint. B) Keep sessions (current behaviour). C) Keep them unless a `--revoke-sessions` flag is given.
- Recommendation: A. A reset is rare, signing in again is cheap, and both reset paths would behave the same. The change is one call to `RevokeAllExcept(userID, uuid.Nil)` plus a line in the spec.
- Answer (owner | reviewer model, date): **A** (owner, 2026-12-23). API§2.2 amended.

## Q-019 (R4-F47) How large may a page be?
- Asked by: R4-F47 implementer, 2026-12-23
- Question: No spec gives a page size limit, yet every non-upload request body is capped at 1 MiB (`api.maxJSONBody`), so a larger page cannot be saved. Over the cap the API now answers 413 `PAYLOAD_TOO_LARGE` instead of 500 or 400. The value itself protects memory, including on public routes, so it is not simply removed. Note that Postgres also limits the generated `pages.search` tsvector to 1 MB.
- Options: A) Keep 1 MiB for everything and write it into api.md §2.4. B) Keep 1 MiB as the default but allow more (say 5 MiB) on the page write routes, and state that in api.md §2.4. C) Make it an env var like `THICKET_MAX_UPLOAD_MB`.
- Recommendation: A. 1 MiB of Markdown is several hundred printed pages, and one limit is simplest.
- Answer (owner | reviewer model, date): **A** (owner, 2026-12-23). Written into API§1.2 and §2.4.

## Q-020 (R4-F53) Workspace name for people who are not admins

**Question:** frontend.md §3 puts the workspace name at the top of the sidebar.
`workspace.name` is only readable through `GET /api/v1/settings`, which is
admin-only, so members cannot be shown it.

**Options:**
- A: add `workspaceName` to a response every signed-in user can read (for
  example `GET /me`). Needs an api.md change and backend work.
- B: keep the product name for members.

**Recommendation:** A. Until then the web app does B: admins see the workspace
name, others see "Thicket".
- Answer (owner | reviewer model, date): **A** (owner, 2026-12-23). `GET /me` carries `workspaceName`; API§2.2 amended.

## Q-021 (none) M4 scope decisions from the pre-implementation grilling
- Asked by: the grilling session (owner-initiated, "m4"), 2026-12-23
- Question: Before starting M4, grilling settled scope, the deployment assumed, publishing and accounts. All answers below are the owner's.
- Decisions:
  1. Scope: M4 is the roadmap goals only (M4-T01…T05). Groups, page-level permissions, email, comments and API tokens stay out. Follow what Notion does where a choice is open.
  2. Deployment: a home or local network. Public internet exposure is a post-1.x concern. The planned security controls stay; none are added for public exposure.
  3. M4's review gate is R5 (R4 was used by the M0–M3 review); later gates move up one.
  4. Do not call Thicket or its features a "wiki"; `[[…]]` links are "page links". Code and stored names are unchanged.
  5. Anonymous access is publishing only, as in Notion: a page and its subpages, with publish, unpublish, copy link, optional password and expiry. No whole-space or single-page scope, no search indexing, no custom domains. `PUBLIC` visibility is not offered.
  6. Only the published subtree is visible. Later subpages are included; trashing takes it offline and restoring brings it back; moving to another space unpublishes. The link survives its creator; editors of the space can unpublish.
  7. The link token is stored readably so it can be copied again (instead of a hash shown once).
  8. Sharing a page with a list of email addresses waits until after 1.0.
  9. Owners and admins add members and see the user list. Admins access every space. Each new account gets a personal space.
  10. Temporary passwords are 14 characters; the minimum stays 10.
  11. Social logins stay out of M4; Apple and Facebook join the post-1.x backlog.
  12. Disabled users do not count as the last owner or admin; bad invites give one error; invites set the role in open mode too; `Referrer-Policy` stays `no-referrer`; signup mode and session length get settings controls; login ends the previous session; password change is rate limited.
  13. Existing problems fixed in M4: share tokens in access logs (T03), titles leaking through rename propagation (T02), purge of published pages (T03), forwarded headers lost in Caddy (T05), `THICKET_BASE_URL` unused (T01).
- Follow-up: API, database, configuration, markdown and frontend specs, architecture.md, implementation-plan.md (M4 and gate numbers), roadmap.md, prd.md, README.md and GLOSSARY.md updated in the same commit.

## Q-022 (M4-T04) API§2.8 file scope: "same space" vs "published subtree"
- Asked by: opencode (M4 code-review fix-up), 2026-12-24
- Question: The public file route (specs/api.md §2.8, "Public share routes" table, GET `/share/{token}/files/{fileId}/{filename}`) says a file serves when "a published page uses [it] and whose owning page is in the same space". But the publishing rules directly above ("Nothing else is visible through it") and Q-021 #6 ("Only the published subtree is visible") describe subtree scope, not space scope. M4-T04 implemented the stricter subtree reading: an attachment serves only when its owning page is inside the published subtree (integration-tested, `TestPublicShareFiles`). The two readings disagree for a file owned by a same-space page outside the published subtree: the literal wording serves it, the subtree reading 404s.
- Options: A) Amend §2.8's file row to "…whose owning page is in the published subtree", matching the implementation and Q-021 #6. B) Loosen the implementation to same-space scope, which would leak same-space files through a share and contradict Q-021 #6.
- Recommendation: A — the stricter reading is the safe direction, is what Q-021 #6 decided, and is what the tests pin; only the wording lags.
- Answer (owner | reviewer model, date): R5 reviewer, 2026-12-24 — neither option as framed: R5-F09 directs api.md §2.8's literal wording, implemented as a middle path — a file serves only when a live published-subtree page references it AND its owning page is live and in the share's space. Ownership alone serves nothing (no leak of unreferenced same-space files), and a file embedded by published content serves even when owned outside the subtree.
- Follow-up: implemented in 375f36c (`serveFile` + `SubtreeUsesFile`; `TestPublicShareFiles` re-pinned to the spec wording). Option A's spec amendment not needed; option B's "leak" is prevented by the reference check.

## Q-023 (M4-T04) "A file that a published page uses" vs any file the subtree owns
- Asked by: opencode (M4 code-review fix-up), 2026-12-24
- Question: Same §2.8 file row: the implementation serves any live attachment owned by a page in the published subtree, even when no published page actually references or embeds it ("uses" in the spec sentence could be read as a usage/reference check). The reference-check reading would 404 unreferenced files.
- Options: A) Keep the implementation (ownership within the subtree is the gate) and read "uses" loosely, or reword the row to "owned by a page in the published subtree". B) Tighten the implementation to check references, which adds a link-table lookup per file request and can break legitimately uploaded-but-not-yet-embedded files.
- Recommendation: A — ownership in the subtree is already leak-free (Q-021 #6), and the reference check adds cost and edge cases without a security gain.
- Answer (owner | reviewer model, date): R5 reviewer, 2026-12-24 — B: R5-F09 treats "uses" literally; a file no published page references 404s even when a subtree page owns it. The cost concern is answered by the retention referrer pattern (one `strpos` count over the subtree's content, no link-table join).
- Follow-up: implemented in 375f36c (`SubtreeUsesFile` query, `serveFile` gate).

## Q-024 (M4-T05) API§1.5 session revocation wording vs Q-021 #12
- Asked by: opencode (M4 code-review fix-up), 2026-12-24
- Question: specs/api.md §1.5 (line 50) says "Logging in or signing up revokes the session named by the request's cookie, if any" — i.e. only the session the caller carries dies; sessions on other devices survive. Q-021 #12 says "login ends the previous session", which reads the same but could also be heard as "ends all previous sessions". The implementation (auth.RevokeCookieSession, `TestLoginRevokesPreviousSession`) follows the literal §1.5 wording.
- Options: A) Confirm the literal §1.5 wording is intended (cookie session only) and close; optionally reword Q-021-style shorthand in docs. B) Change the implementation to revoke all of the account's sessions on login, which would sign out every device.
- Recommendation: A — the literal wording is unambiguous, is what is built and tested, and B would be a UX regression for multi-device users.
- Answer (owner | reviewer model, date): _(pending)_
- Follow-up: no change yet

## Q-025 (M4-T05) `THICKET_WEB_TRUSTED_PROXIES` and the `Permissions-Policy` value are unspecified
- Asked by: opencode (M4 code-review fix-up), 2026-12-24
- Question: Two M4-T05 artifacts exist with no spec home. (1) `THICKET_WEB_TRUSTED_PROXIES` (space-separated CIDRs Caddy trusts for inbound X-Forwarded-*; `apps/web/Caddyfile`, `deploy/compose.yaml`) is not listed in specs/configuration.md §1.2, which enumerates the env vars. (2) The `Permissions-Policy` response header value (`camera=(), microphone=(), geolocation=()`, `httpx.SecurityHeaders`) is not fixed by any spec; the checklist documents the choice.
- Options: A) The owner adds the env var to configuration.md §1.2 and decides whether the Permissions-Policy value deserves a spec line or stays an implementation default. B) Leave both undocumented in the spec and rely on the deploy README and docs/security-checklist.md.
- Recommendation: A — configuration.md §1.2 claims to list the env vars, and a silently missing one is how the Caddy trusted-proxy bug survived to review.
- Answer (owner | reviewer model, date): _(pending)_
- Follow-up: no change yet

## Q-026 (R5-F12) How to let the unlock form post over plain HTTP
- Asked by: anthropic/claude-sonnet-5-6 (R5 second pass), 2026-12-24
- Question: With `Referrer-Policy: no-referrer` the browser posts the unlock form with `Origin: null`, and over plain HTTP on a LAN sends no `Sec-Fetch-Site`, so cross-origin protection refuses it. Q-021 #12 keeps `no-referrer`.
- Options: A) Exempt only `POST /share/{token}/unlock` from cross-origin protection (`AddInsecureBypassPattern`). B) Send `Referrer-Policy: same-origin` on the unlock page, changing Q-021 #12.
- Recommendation: A. The route acts only for someone who knows the password and uses no ambient credential, so a cross-site post gains an attacker nothing they could not do directly; rate limiting still applies.
- Answer (owner | reviewer model, date): **A** (owner, 2026-12-24). Exempt only the unlock route; `Referrer-Policy` stays `no-referrer`.
- Follow-up: api.md §2.8 amended; code fix tracked as R5-F12.

## Q-027 (R5-F13) Which proxies Caddy trusts by default
- Asked by: anthropic/claude-sonnet-5-6 (R5 second pass), 2026-12-24
- Question: `THICKET_WEB_TRUSTED_PROXIES` defaults to all private ranges, so any LAN client can forge `X-Forwarded-For`. See also Q-025.
- Options: A) Default it to loopback only (`127.0.0.0/8 ::1/128`); operators with a TLS proxy add its address. The API default (configuration.md §1.2) stays. B) Keep the default and add rate limits that do not depend on IP, such as per share. C) Both.
- Recommendation: A. It closes the bypass for the shipped stack. Cost: an existing TLS-proxy setup must set the variable, or client IP and `X-Forwarded-Proto` (and so `Secure` cookies) are lost, so the deploy docs must say so clearly.
- Answer (owner | reviewer model, date): **A** (owner, 2026-12-24). Caddy trusts only loopback by default; operators add their own proxy.
- Follow-up: no spec change; code and deploy docs fix tracked as R5-F13.

## Q-028 (R5-F14) Limits on embeds in published pages
- Asked by: anthropic/claude-sonnet-5-6 (R5 second pass), 2026-12-24
- Question: markdown.md limits embed depth but not the number or total size of embeds, which lets a public page exhaust memory.
- Options: A) Render each target once per request, expand at most 100 embeds per page, and stop at 5 MiB of embedded output; later embeds show the placeholder. B) Expand each target only once per page. C) Other limits.
- Recommendation: A, and record the limits in markdown.md §3.2.
- Answer (owner | reviewer model, date): **A** (owner, 2026-12-24). Restrict now; design something better, probably with caching, in a post-1.x release.
- Follow-up: markdown.md §3.2 amended; roadmap.md post-1.0 backlog item 14; code fix tracked as R5-F14.

## Q-029 (none) M5 scope decisions from the pre-implementation grilling
- Asked by: the grilling session (owner-initiated, "m5"), 2026-12-24
- Question: Before starting M5, grilling settled scope, behavior the specs left open, and contradictions between them. The decisions below are the owner's.
- Decisions:
  1. Scope: M5-T01…T11. The board stays but is built last, so it can slip to v1.1. Column summaries, relations, rollups, formulas, calendar and gallery stay out. Follow Notion where a choice is open.
  2. Collections are created with "New collection" in the sidebar or "Turn into collection" on a page; no slash command creates one. "Turn back into page" undoes it and keeps row values.
  3. The collection page's body stays editable above the view tabs.
  4. A collection is a leaf in the sidebar. If rows are ever shown there, they load a page at a time.
  5. A row is any page directly inside a collection, including another collection. Pages move in and out freely and keep their values.
  6. Usernames of a space's members are visible to everyone who can read the space, so person properties can store them. This relaxes the M4 rule; email stays hidden.
  7. A `tags` column is allowed, as a multi-select that edits the page's real tags. Tags stay shared across all spaces; separate tags per space is parked for after 1.0.
  8. Status is a select prefilled with Todo, Doing and Done, without Notion's groups.
  9. Renaming an option updates rows, saved filters and board columns. Deleting one leaves row values, shown greyed; the dialog says how many rows use it.
  10. Published collections show title, body and a plain row list, without columns or values. Read-only public tables wait until after 1.0.
  11. CSV import infers types for new columns. Lines match rows by id, then by an unambiguous title; a preview asks once per file whether to update or create. Missing columns are left alone, blank cells clear values, and each updated row gets a history entry.
  12. A type change keeps values that do not convert and reports the outcome in the UI. No history entries.
  13. Filter, sort and group changes are private until saved; column layout saves at once for editors; viewers adjust locally.
  14. New rows take values from the filter or group. Rows that do not match stay visible, with a note, until a reload.
  15. Groups load separately, 50 rows at a time, with true totals.
  16. One manual row order per collection, by dragging in unsorted tables and boards.
  17. Embedded views are editable and follow the collection's permissions; no access and deleted look the same.
  18. Page link properties show the current title. Backlinks and rename handling for them wait until after 1.0.
  19. Defaults accepted: `TODAY` uses the viewer's time zone; deleting a column asks first and only hides values; the job endpoint and import sources move from M6 to M5; the compiler uses containment for equality and tolerates invalid dates; purge covers schemas and views; `isCollection` is real.
- Details filled in while writing the specs, not discussed with the owner: the CSV id column is called `thicket_id`, because other tools' files often have an `id` column; option values cannot contain commas; "is not" filters include empty rows; a person property holding several names groups under the first; views cannot be reordered; published collections list at most 1,000 rows; CSV cells are not escaped against spreadsheet formulas.
- Follow-up: collections, API, database, markdown and frontend specs, architecture.md, implementation-plan.md (M5, M6-T01), roadmap.md, prd.md and GLOSSARY.md updated in the same commit.

## Q-030 (R6-F01) Attribution columns on collection schemas and views
- Asked by: anthropic/claude-opus-5-6 (M5-T01 review), 2026-12-25
- Question: database.md §7.3 defines `collection_schemas` and `collection_views` without `created_by` / `updated_by`, but standards §1.1 requires them on attributable tables, and editors change both through the API (api.md §2.9). Which one is right?
- Options: A) Add both nullable columns to both tables in a new migration. B) Leave them out and record an exception to standards §1.1.
- Recommendation: A, because it follows the standard and the R5-F01 precedent on `shares`, and it is cheapest before any code writes these tables.
- Answer (anthropic/claude-opus-5-6, 2026-12-25): **A**. AGENTS.md §2 lets the standards win over a spec on how to write code. The columns are not exposed in the API.
- Follow-up: database.md §7.3 updated; M5-T02a and M5-T04 in the plan set the columns; migration tracked as R6-F01.

## Q-031 (R6-F17) Import file removal is not atomic with the commit
- Asked by: anthropic/claude-sonnet-5-6 (R6-F17 fix), 2026-12-25
- Question: The IMPORT job now runs in one transaction and removes its staged CSV file only after the commit succeeds. A crash between the commit and `os.Remove` leaves a committed import with its file still present; if the job is retried, it imports again (duplicate rows).
- Options: A) Accept the window and document it; move the file aside (rename to `.done`) before committing, then delete after. B) Track imported files in the jobs table and check for a completed job with the same file on retry. C) Other idempotency (e.g., a per-file import token).
- Recommendation: A for now — the window is small, retry after a crash in it is rare, and B/C need schema or state the spec does not ask for.
- Answer (reviewer model, 2026-12-27): Option A — the window is accepted and documented as a known limitation; no retry deduplication was built (R6-F17's note said "do not build more for it").
- Status: recorded per R6-F17's note; no further build requested ("do not build more for it").
- Follow-up: none — noted as a known limitation of the import job.

## Q-032 (R6-F54) Subpages section needs to know if an ancestor is a collection
- Asked by: opencode (R6-F54 NITs), 2026-12-27
- Question: FE§3 asks that the Subpages section (FE§3, `subpages.tsx`) show only on collection rows and pages below them, "since the sidebar does not show them". The client gets `page.breadcrumbs` (`{ id, title, icon }`, api.md §1.7) and `page.parentId` (PageSummary), but neither says whether any ancestor is a collection, so the web app cannot tell a row (or a page below one) from an ordinary nested page. The server already walks the ancestor chain in `PageBreadcrumbs` (`apps/api/internal/page/query.sql:92`) and could select `is_collection` there.
- Options: A) Add an optional/required `isCollection` to the Breadcrumb schema (api.md §1.7, openapi.yaml) and select it in `PageBreadcrumbs`; the screen then hides the section unless a crumb is a collection. B) Keep the API as-is and accept that ordinary nested pages also show the section (status quo). C) Fetch ancestors client-side (one request per level; rejected as wasteful).
- Recommendation: A — it is additive, uses the query that already walks the chain, and makes FE§3 implementable without guessing.
- Answer: A (owner, 2026-12-27).
- Status: answered; implemented (R6-F54).

## Q-033 (R6-F85) What may a failed job tell its creator?
- Asked by: claude-code (R6 fourth-pass fixes), 2026-12-27
- Question: `jobs.last_error` holds the raw Go error of the last attempt. `GET /jobs/{jobId}` returns it as `error` to the job's creator, who need not be an admin, and the web app prints it in the import dialog and the type-change report. It can hold SQL errors with table and constraint names, server file paths (`open /data/imports/….csv`) and front-matter fragments from YAML errors. api.md §2.10 lists `error?` but does not say what it may contain.
- Options: A) Store a short safe message in `last_error` and write the full error to the server log only. A handler may choose the message (for an import: "You no longer have access to this collection." or the same file error the preview shows); anything else is "The job failed." B) Keep the full error in `last_error`, but return it to admins only; other creators always get "The job failed." C) Keep today's behaviour and document it.
- Recommendation: A. The default is safe, so a new job kind cannot leak by accident; the person still learns what they can act on; and the log already carries the job id with the full error. Rows written before the change keep their old text until the jobs retention purge removes them. api.md §2.10 would get one sentence.
- Answer: A (owner, 2026-12-27). `last_error` stores a message chosen by the handler, "The job failed." by default; the full error goes to the server log only.
- Status: answered; implemented in R6-F85.

## Q-034 (none) M6 scope decisions from the pre-implementation grilling
- Asked by: the grilling session (owner-initiated, "m6"), 2026-12-27
- Question: Before starting M6, grilling settled scope and behavior the specs left open. The decisions below are the owner's.
- Decisions:
  1. Build order: T01, T02, T04, T05, T07, then the PDF sidecar (T03), which can slip to v1.1.
  2. Besides Markdown ZIP, only HTML and PDF. DOCX is after v1.0; ODT and EPUB are dropped for now.
  3. HTML and PDF cover a single page. Markdown ZIP covers page, page tree, space and workspace.
  4. PDF stays server-side in the optional Pandoc + Typst sidecar.
  5. HTML export embeds every image.
  6. A collection page in HTML or PDF shows title, body and a plain row list.
  7. A Thicket round trip keeps content and arrangement, including page order, space details and titles that cannot be file names. History, members, shares, favorites and trash belong to backups.
  8. An admin can recreate spaces from a workspace ZIP; everyone else imports into a chosen space or page. A ZIP with one space folder adds no extra level.
  9. Imports always create new pages (accepted "for now"). CSV import into a collection stays the only one that updates, and stays inside the collection.
  10. Import ZIPs have their own limit, `THICKET_MAX_IMPORT_MB`, default 500.
  11. A bad file is reported and the rest is imported; a broken or unsafe archive imports nothing.
  12. Markdown and Obsidian imports go under one new page; Thicket imports do not.
  13. A Thicket import keeps created and updated times; the importing user is the author.
  14. The Notion importer moves to after v1.0, until the owner supplies a real export.
  15. Export and Import sit in the page and space menus, workspace ones under `/settings/general`. After v1.0 they move to right-click context menus.
- Details filled in while writing the specs, not discussed with the owner: space details are in `<space>/_space.yaml`; page order is `thicket.order` and the real title `thicket.title`; recreated spaces are private; the date in the wrapper page title; the row list is capped at 1,000 as on published pages.
- Follow-up: markdown, API, database, configuration and frontend specs, architecture.md, implementation-plan.md (M6, M7-T08), roadmap.md, prd.md, README.md and GLOSSARY.md.


## Q-035 (M6-T04) `make e2e` blocked by a React 19 dev-mode nestedUpdateCount false positive
- Asked by: opencode (M6-T04c verification), 2026-12-28
- Question: M6-T04c (web import dialog) is code-complete, but `make e2e` fails intermittently (1–4 of the slash-menu specs) with `expect(errors).toEqual([])` seeing "Maximum update depth exceeded". The trigger is `e2e/import.spec.ts` being present in the run: it creates two extra spaces, so every later page load mounts two more sidebar `SpaceTree`s. Nine instrumented runs (patched React and react-query dev bundles, reverted afterwards) established the mechanism: React 19 counts `nestedUpdateCount` across consecutive commits within the same millisecond and throws at 50; `useSyncExternalStore` updates ride the sync lane and cannot yield between commits. The burst is a wide fan-out, not a loop — per run: no query key notifies more than ~10 times per page, no observer result object is replaced 8+ times, no tracked prop flips repeatedly; `forceStoreRerender` fires ~30× per page spread over ~14 SpaceTree fibers during the app-load storm (StrictMode doubles the commits). Removing StrictMode makes the suite pass; React 19.3.1 is the latest stable, so there is no upstream patch to take. `slash-menu.spec.ts` is the only spec that asserts zero pageerrors, so the error likely fires on other dev-mode page loads unobserved; the compose/CI e2e path runs the production build, which never double-invokes under StrictMode and has never shown this. Known upstream pattern: react/react#31978, shadcn-ui/ui#13215.
- What was tried and rejected: memoized context values in breadcrumbs/sidebar/theme providers and memoized tree rows (kept — real improvements, partial mitigation only); a stable-options wrapper for `useQuery` (broke TS inference; the per-query churn premise was disproven by measurement); staleTime/refetch knobs (do not affect the initial mount burst); React bump (no newer version).
- Options: A) Accept the dev-mode artifact: let slash-menu's pageerror assertion filter this exact message with a comment pointing here, keeping the assertion for everything else. B) Defer sidebar tree mounting until after first paint (a real first-paint improvement; spreads the burst across milliseconds; unproven it drops the count under 50). C) Change the e2e setup to run against the production build like `make e2e-compose` (biggest change, best fidelity). D) Leave T04c uncommitted until React fixes the heuristic.
- Recommendation: A now (one-line, documented, unblocks T04c and every future spec that grows the fixture data), with B considered for its own perf merit later. C is the right long-term direction but out of scope here.
- Status: resolved 2026-12-28 by owner: fix at the source. The sidebar keeps
  only the route's space expanded (the `/s/` space, or the open page's
  space, sticky; manual toggles win), capping the sidebar at one mounted tree
  regardless of space count. Implemented as sub-task M6-T04d; the message is
  not filtered anywhere.

## Q-036 (R7-F34) The compile check would reject a genuine export of a board
- Asked by: claude-code (R7 second re-check fixes), 2026-12-28
- Question: R7-F34 asks the importer to validate each view with `collection.ParseViewDefinition` and the compile check of `checkDefinitionCompiles` (`apps/api/internal/collection/views.go:241`), and to keep the file as text if one fails. That check also compiles the group totals. A `BOARD` view keeps its `groupBy` when that property is removed or retyped, on purpose: `pruneDefinition` (`apps/api/internal/collection/rename.go`) says a board needs it (COL§3), and `TestViewSurvivesSchemaChange` covers it. So a stored board can fail the check, and a genuine export of it would import as text: the page is no longer a collection, and all its views are lost, not only the board. MD§7 says a Thicket ZIP import is the exact reverse of the export.
- Checked on `1b072c5` with a round trip over the API. A `STATUS` property is used by a filtered, sorted and grouped table and by a board; it is then removed, or retyped to `TEXT`; the space is exported and imported. In both cases the schema, `ParseViewDefinition` and the rows query (`BuildRowsQuery`) pass for every view, and the table passes everything. Only the board fails: `group: unknown property "status"` and `group: TEXT cannot group`.
- Options: A) Validate the schema, the view type, `ParseViewDefinition` and the rows query for every view, and the group totals for every view except a `BOARD`. A hand-edited board with a bad `groupBy` then imports in the same state a schema change leaves behind. B) Validate as the finding says and accept that such an export loses its collection. C) Change what a schema change does to a board (for example, refuse to remove its grouping property), then validate as the finding says. This needs a spec change and does not help collections that are already in this state.
- Recommendation: A. It rejects both inputs in the finding (an unknown view type and an unknown property type) and accepts every view in the round trip above. That round trip should become a test in the same commit.
- Answer: A (owner, 2026-12-28).
- Status: answered; implemented in R7-F34.

## Q-037 (none) M7 decisions from the pre-implementation grilling
- Asked by: the grilling session (owner-initiated, "m7"), 2026-12-28
- Question: Before starting M7, grilling settled scope and behavior the specs left open or got wrong. The decisions below are the owner's.
- Decisions:
  1. v1.0 is M7-T01…T09 only. Right-click menus and the rest of the backlog come after 1.0 (closes Q-014 decision 3).
  2. Order: fix R7-F35/F36, tag `v0.6.0`, build M7 (T05 before T04), tag `v1.0.0-rc.1`, R8 and the owner walkthrough on the rc, tag `v1.0.0`. Fixtures cover `v0.5.0` and `v0.6.0` only.
  3. Restore replaces the whole installation. It takes a safety backup first, loads into an empty database instead of using `pg_restore --clean`, and returns to the old data if anything fails.
  4. "Restore" keeps one word with three senses; the UI says "Restore backup".
  5. A backup is taken before every upgrade and restore, even with scheduled backups off. A failed one stops the operation.
  6. Moving hosts uses the CLI or a copy of `./data`; the setup screen has no restore.
  7. The CLI refuses to restore while a server is running.
  8. The PDF sidecar never fails a health check (`compose.yaml` always sets `THICKET_EXPORT_URL`).
  9. No Docker Hub images; PRD OPS-2 amended.
  10. The 10k-page targets are also measured at 100k; recorded misses can be accepted.
  11. A restore signs everyone out and warns about published links, users and members.
  12. Unfinished jobs in a backup are failed, except consistency work, which is queued again.
  13. A backup holds the database and attachments, unencrypted.
  14. Kinds are pruned separately: scheduled `backup.keep`, before upgrade 3, before restore 3, manual and uploaded never. Backups can be deleted in the UI.
  15. Backup uploads have no size limit.
  16. Unraid and Portainer files ship marked untested.
  17. The update check ignores pre-releases; accessibility covers both themes; the System job view is read only; a backup from a newer version is refused.
- Details filled in while writing the specs, not discussed with the owner: the database swap (ADR-0015) and its `CREATEDB` requirement; the raw-SQL exception for `internal/backup`; the journal and restart after a restore; the public `GET /api/v1/maintenance`; file name and manifest layout; `SEARCH_INDEX` and `BACKFILL` counted as consistency work.
- Follow-up: ADR-0015, api, configuration and frontend specs, engineering-standards.md, AGENTS.md (rules 6 and 9), architecture.md, implementation-plan.md (M7), roadmap.md, prd.md, GLOSSARY.md.

## Q-038 (R8-F22) The flaky web test could not be reproduced
- Asked by: opencode, 2026-12-29
- Question: R8-F22 reports `make check` failing 1 of 6 web runs with `ReferenceError: window is not defined` after teardown, blaming `apps/web/src/features/auth/api.test.tsx`. The handoff says to run the suite repeatedly and fix the test that leaves work running after teardown, or mark it blocked after 20 clean runs. I ran `pnpm -C apps/web test` (vitest run) 20 times after the R8-F14/F15 changes; every run passed (268 tests).
- What I saw: no failure in 20 runs. The suspected mechanism is visible in the code — `vite.config.ts` sets `globals: false`, so Testing Library's automatic cleanup never runs, and several hook tests (`auth/api.test.tsx`, `tree/api.test.tsx`, others) never call `unmount()`; `auth` also wraps an unawaited `mutateAsync()` in a synchronous `act`. That can leave react-query updates running after the jsdom environment is torn down.
- Options: A) Apply a speculative fix anyway (global `cleanup` in the setup file plus explicit unmounts and awaited mutations). B) Leave it blocked; if `make check` flakes again, apply the fix then with a reproduction in hand.
- Recommendation: B for now — the finding itself says to mark blocked after 20 clean runs, and a fix verified against nothing may hide the real trigger. If it recurs, option A is ready.
- Status: open (R8-F22 marked blocked).

## Q-039 (none) Order after 1.0, and how the prototype is built
- Asked by: the grilling sessions (owner-initiated), 2026-12-29
- Question: What follows 1.0, and how is the v1.1 prototype specified so a local model can build it?
- Decisions:
  1. v1.1 is interactions, v1.2 the look (`specs/polish.md`). SSO moves to v1.3.
  2. The board view moves past v1.1, to v1.5.
  3. Only the prototype is specified now; v1.1 product tasks follow its approval.
  4. The local model builds the prototype. The reviewer wrote only its spec and `prototype/check.mjs`.
  5. It is plain static files with no build or dependencies, opened from disk, with menus that change fake content.
  6. It is approved in two passes: interactions, then look. The look does not block v1.1.
  7. The spec gives exact design values; the space home has two variants to choose from.
  8. `prototype/` is exempt from the test and code layout rules (AGENTS.md §10) and is deleted after v1.2.
  9. Narrow screens show ⋯ buttons; long press and Shift+F10 are left to the product.
- Details filled in while writing, not discussed with the owner: the menu contents and order (`specs/prototype.md` §4), the fake data, the color and type values, the two space home variants.
- Follow-up: roadmap, implementation-plan, prd, ADR-0011, architecture, AGENTS.md, GLOSSARY.md, specs/polish.md.


## Q-040 (V1.1-P03) Owner wants turn-into flattened, but check.mjs P03 requires the submenu
- Asked by: opencode, 2026-12-30
- Question: The owner reviewed the prototype and asked that the block context menu show the transform targets ("text, H1, H2, …") directly instead of a "Turn into" item, calling the submenu "one too many clicks". This conflicts with two fixed rules: `docs/specs/prototype.md` §4.1 specifies "Turn into" as a submenu in the block menu, and `prototype/check.mjs` P03 asserts the block menu equals `turn-into duplicate move-up move-down delete` and that clicking `turn-into` opens `menu[data-menu="turn-into"]` with the `to-*` items. AGENTS.md §10 forbids editing or weakening check.mjs, and the specs are off-limits for the same reason.
- Options: A) Keep the submenu but make it hover-open with a chevron (done in the owner-feedback commit), so the options are visible with no extra click; B) Owner updates `specs/prototype.md` §4.1 and `check.mjs` P03 to the flattened design, then the prototype replaces the submenu with the nine `to-*` items inline (or as a second click-free column); C) leave as-is.
- Recommendation: A for now, since it removes the click while every check stays green; B only if the owner still wants the literal flattening and is willing to change the check and spec first.
- Answer (owner | reviewer model, date): anthropic/claude-sonnet-5-6, 2026-12-30 — **B, flatten.** The owner asked for the targets in the block menu itself. Hover-open (A) does not do that, and on touch and keyboard the submenu still costs a step. The block menu is the eleven `to-*` actions, separator, `duplicate`, `move-up`, `move-down`, separator, `delete`, in one column with no "Turn into" item. The selection toolbar keeps its `turn-into` button and menu.
- Follow-up: spec updated in specs/prototype.md §4 and §4.1, and specs/polish.md "Block menu". `prototype/check.mjs` changed, so the current prototype fails until the implementer does this (task V1.1-P03, `Task: V1.1-P03`):
  1. In `js/actions.js`, make `MENUS.block` the list above. Keep `MENUS["turn-into"]` and the `turn-into` action for the toolbar.
  2. Remove the hover-open submenu code and chevron from `js/menu.js` and `css/app.css`; nothing opens a submenu any more. Fix the toolbar's `turn-into` button, which opens nothing today: the click reaches the document handler in `js/menu.js`, which closes the menu just opened (stopping propagation in the toolbar's click handler in `js/inline.js` is enough).
  3. Let a menu taller than the window scroll (`max-height` and `overflow-y: auto`).
  Check changes: P03 "block and turn into menus" is now "block menu lists the turn into targets" (asserts the flat list, one open menu, the `to-h1` shortcut); the two other P03 checks click `to-h1` and `to-todo` directly; P04 "selection toolbar and link dialog" also asserts the `turn-into` menu's contents, which P03 no longer reaches.
  Result on the current prototype (f5b3eef): 21/25. Failing: the three P03 checks above (item 1) and P04 "selection toolbar and link dialog" (item 2). A scratch copy with item 1 and the toolbar fix passes 25/25.

  4. Found while checking §3, separate from Q-040: below 768px the open sidebar covers `☰`, so it cannot be closed. Start the overlay below the 48px top bar.

  Other owner feedback from the same review is now normative: the wide-screen sidebar collapse and the Trash and Settings icons (specs/prototype.md §3). The shipped code already matches apart from item 4.

## Q-041 (none) Start v1.1 development
- Asked by: owner, 2026-12-30
- Question: Begin building v1.1 with the local model instead of further prototype work.
- Options: A) finish the Q-040 prototype follow-up first; B) treat the interactions as approved and write the product tasks now.
- Recommendation: B.
- Answer (owner | reviewer model, date): owner, 2026-12-30: B (Gate P1 passed). Reviewer's choices while writing the tasks: the Q-040 prototype follow-up is not required for v1.1, since `specs/frontend.md` §8 carries the decision; links and tables use our own menus and only the code block uses the `@milkdown/kit` component; a duplicate gets its own attachment records so it does not depend on the original; link addresses are limited to http, https, mailto and relative paths.
- Follow-up: spec updated in specs/frontend.md §8, specs/api.md §2.4, specs/polish.md, engineering-standards.md §4.2; tasks V1.1-T01 to T18 in implementation-plan.md

## Q-042 (R9-F03) FE§8.1 `onSelectionToolbar` gains a second argument
- Asked by: opencode, 2026-12-30 (fixing R9-F03)
- Question: Inside a table the Turn into button must be left out of the selection toolbar (`specs/frontend.md` §8.4 lists its contents). The editor only knows whether the selection sits inside a table cell, so `onSelectionToolbar` now reports `(rect, { inTable })`; the web toolbar hides Turn into when `inTable` is true. FE§8.1 documents only `(rect: DOMRect | null)`.
- Options: A) add the context argument now and update FE§8.1 in a later docs pass; B) keep it internal to the editor and never report it (the web app could not hide the button).
- Recommendation: A. The spec describes the callback contract; leaving it stale means an implementer following FE§8.1 alone would miss the table case.
- Answer (owner | reviewer model, date): _pending_ — implemented with A in the R9-F03 commit; `specs/frontend.md` §8.1 should be updated to document the second argument (`{ inTable }`) and the toolbar's omission of Turn into inside tables (§8.4).


## Q-043 (R9-F15 / V1.1-T19) Block-kind menu shortcuts are not real in FE§5 or the app
- Asked by: opencode, 2026-12-31 (fixing R9-F15)
- Question: V1.1-T19 says to give menu items shortcuts "per FE§5" — History `⌘⇧H` in the TopBar menu and "the block-kind shortcuts in the Block menu" — populating `shortcut` in the app registry and `BLOCK_ACTION_META`. FE§5 lists only app-level shortcuts (`⌘K`, `⌘P`, `⌘N`, `⌘\`, `⌘/`, `⌘⇧H`, undo/redo); it defines no block-kind bindings. The implemented editor (`packages/editor`) registers no keymap for them (no `keymap` plugin, no Mod-Alt bindings anywhere), so only History (`⌘⇧H`) and the app-level ones are real. The only place block-kind shortcuts are listed is `specs/prototype.md` §4.2 (`to-text ⌘⌥0`, `to-h1..3 ⌘⌥1/2/3`, `to-bulleted ⌘⌥8`, `to-numbered ⌘⌥7`, `to-quote ⌘⇧B`, `to-code ⌘⌥C`), which calls them "the editor's real ones" — but they are not implemented in the product, and FE§8 says prototype code is reference only.
- Options: A) show shortcuts only for actions that are actually bound (History `⌘⇧H` now; block kinds stay blank) and leave T19's "Block menu kinds" done-when unsatisfied until the bindings exist; B) implement the keybindings in `packages/editor` (`Mod-Alt-0/1/2/3`, `Mod-Alt-7/8/C`? and quote) as a new task, then populate and render them per prototype §4.2; C) display the prototype list as-is (decorative).
- Recommendation: B if these shortcuts are wanted for v1.1 — polish.md says existing editor shortcuts "are kept and shown in menus", so they should exist, not just be displayed. Until the owner decides, F15 is blocked rather than shipping dead shortcuts (C) or an incomplete T19.
- Answer (owner | reviewer model, 2026-12-31): B — the block-kind bindings now exist in `packages/editor` (`block-shortcuts.ts`, wired in `create.ts`) with the prototype §4.2 combinations (Text `Mod-Alt-0`, Heading 1–3 `Mod-Alt-1..3`, Numbered `Mod-Alt-7`, Bulleted `Mod-Alt-8`, Code block `Mod-Alt-C`, Quote `Mod-Shift-B`), and the Block menu shows them via `BLOCK_ACTION_META.shortcut`; History (`Mod-Shift-H`) is shown in the TopBar menu. FE§5 lists only app-level shortcuts, so these editor bindings are documented here rather than in that table; polish.md ("existing editor shortcuts are kept and shown") is satisfied with real bindings, not decoration. V1.1-T19 ticked; R9-F15 fixed. (R9-F16) `EditorHandle` gains `linkAtSelection()`
- Asked by: opencode, 2026-12-31 (fixing R9-F16)
- Question: Both `⌘K` and the selection-toolbar Link button must open the dialog prefilled with the link's current address when editing an existing link (FE§8.4 story 8), but the app never receives that address: FE§6 documents `EditorHandle` with only `flush()` and `run()`. I added `linkAtSelection(): string | null` to the adapter (`packages/editor/src/types.ts`) and implemented it in `createMilkdown`, so page-screen prefills the dialog from both call sites.
- Options: A) extend `EditorHandle` (done); B) expose the href through a callback instead.
- Recommendation: A — it is an imperative query of editor state, matching `flush`/`run`.
- Answer (owner | reviewer model, date): _pending_ — implemented with A in the R9-F16 commit; `specs/frontend.md` §6 should list `linkAtSelection()` on `EditorHandle`.

## Q-044 (R9-F30 to F35) Turn into still loses content after the F03 fix
- Asked by: reviewer (anthropic/claude-sonnet-5-6), 2026-12-31 (R9 re-check)
- Question: R9-F30 to F35 in `reviews/R9.md` are regressions or gaps in the F03 fix. Separately, the handoff table does not say what list, quote, callout or toggle → Code block should do; today they do nothing although the menu offers it. Fix before the V1.1 gate?
- Options: A) fix F30 to F35 now, and leave Code block out of the menu (or decline visibly) for lists and containers; B) fix only the blockers (F30 to F32); C) ship with them listed as known issues.
- Recommendation: A. Conversions that cannot keep the content should decline, as tables already do. Each fix needs a test with nested, table-holding, wiki-link and empty-line starts.
- Answer (owner | reviewer model, date): owner, 2026-12-31: **A**.

## Q-045 (R9-F36, F37) The page menu on phones
- Asked by: reviewer (anthropic/claude-sonnet-5-6), 2026-12-31 (R9 re-check)
- Question: The F20 fix shows Page actions in "More actions" but four of them open nothing (F36), and long names push the button off a 375px screen (F37, not introduced by the fixes). Fix before the V1.1 gate?
- Options: A) fix both now; B) fix F36 only and track F37.
- Recommendation: A. Render `menu.dialogs` on both layouts, and let the breadcrumb shrink and truncate so the buttons stay on screen. The F20 e2e test should open a dialog and use a long name.
- Answer (owner | reviewer model, date): owner, 2026-12-31: **A**.

## Q-046 (R9-F03) The menus need to know where Code block cannot run
- Asked by: claude-code, 2026-12-31 (fixing the R9 re-check findings, after Q-044)
- Question: Q-044 (option A) leaves Code block out of the menus for lists, quotes, callouts and toggles, but the app cannot see what the selection covers. Following the handoff, the editor passes it the way `inTable` is passed (Q-042): a `block` `EditorMenuRequest` and the second argument of `onSelectionToolbar` carry an optional `noCodeBlock: true`. The slash menu, which the editor draws itself, leaves the item out in the same places. FE§8.1 documents neither field.
- Options: A) keep the optional field and document it in FE§8.1 with the Q-042 argument; B) report the full list of runnable actions, as `tableOps` does for tables.
- Recommendation: A. Code block is the only kind that is left out; B is worth it once more kinds depend on the selection.
- Answer (owner | reviewer model, date): reviewer (anthropic/claude-sonnet-5-6), 2026-12-31: **A**. `specs/frontend.md` §8.1 should document `noCodeBlock` with the Q-042 change.

## Q-047 (R9-F40, F41, F47, F48) What must be fixed before the V1.1 gate
- Asked by: reviewer (anthropic/claude-sonnet-5-6), 2026-12-31 (R9 re-check 2)
- Question: R9-F40 (Heading 3 drops line breaks) keeps R9-F03 open. F41 is a gap in the same fix. F47 (heading at the start of a list item is saved broken) and F48 (block handle unreachable by mouse) are not from these fixes. Which block the gate?
- Options: A) fix F40, F41 and F38 before the gate, and track F47 and F48 as fix tasks; B) also fix F47 and F48 first; C) ship with F40 listed as a known issue and the CHANGELOG line narrowed.
- Recommendation: A. F40 and F41 are small guards in `actions.ts` with a test each. F47 is a serializer change that needs its own corpus tests.
- Answer (owner | reviewer model, date): owner, 2026-12-31: **C**, by asking for the v1.1.0 release after the re-check. F40, F41, F47 and F48 are listed as known issues in the CHANGELOG; R9-F03 and F38 stay reopened.


## Q-048 (V1.2-T01) Gate P2, the default theme and what the design left open
- Asked by: claude-code, 2026-12-31
- Question: The agreed design (`design/v1.2/`) changes the default theme from system to dark, and leaves two points "proposed, not discussed": what the find field and New page do, and whether the space home's recent cards mean recently edited or recently viewed.
- Options: A) follow the proposals: the field searches the space, New page creates in the current space, cards show recently edited pages; B) cards show the reader's recently viewed pages.
- Recommendation: A.
- Answer (owner | reviewer model, date): owner, 2026-12-31: asked for the prototyped v1.2 changes to be built, which passes Gate P2 with dark as the default. A stored theme choice is kept. The two proposals are built as A and have **not** been confirmed separately.

## Q-049 (V1.2-T13) How tag changes work
- Asked by: claude-code, 2026-12-31 (writing the v1.2 tasks)
- Question: `specs/polish.md` asks for tag rename, merge and delete but names no endpoints or job. What are they?
- Options: A) three `[admin]` POST endpoints and one `TAG_CHANGE` job, as now written in `specs/api.md` §2.6; B) a separate job kind for each change.
- Recommendation: A.
- Answer (owner | reviewer model, date): written into the specs as A on 2026-12-31; the owner has **not** reviewed it. Change the specs before T13 starts if it should differ.

## Q-050 (R10, V1.2-T13) An editor still open after a tag rewrite can bring the old tag back
- Asked by: claude-code, 2027-01-01 (fixing R10)
- Question: A tag change bumps no page version (API§2.6), so an editor that loaded the page before the rewrite can autosave its old front-matter without a conflict. The old tag is then back on that page and in the tag list. This follows the forced rewrite after six deferrals, and also an ordinary one when the editor's presence had lapsed (no heartbeat for 45 s, for example a sleeping laptop). Link rename propagation has the same gap for link titles. Is that accepted?
- Options: A) accept it and say so in API§2.6: one page shows the old tag again and the admin can repeat the change; B) bump the version when a rewrite goes through with someone present, so the editor gets the conflict dialog: nothing comes back unnoticed, but it interrupts someone for a change they did not make, misses the lapsed case unless every rewrite bumps, and changes the "no version bump" rule; C) keep the version and have the job look at forced pages once more after the editor has left.
- Recommendation: A. It is rare, visible and repairable, it loses no text, and it keeps tags and links under one rule. If it turns out to matter, C is the next step, for both jobs.
- Answer (owner | reviewer model, date): owner, 2027-01-01: **A**. Written into API§2.6; the behaviour is unchanged.

## Q-051 (R10-F01, F05) The `TAG_CHANGE` follow-up names its pages
- Asked by: claude-code, 2027-01-01 (fixing R10)
- Question: API§2.6 gives the payload as `{ from, to, attempt }`. A follow-up now also carries `pageIds`, the pages the last run deferred (it replaces an undocumented `tagId`), and queueing a change updates `to` in unfinished jobs it outdates. With the three fields alone a follow-up would take every page carrying `from` at that time, including pages tagged or merged into it since. Keep it?
- Options: A) keep it and add `pageIds` to the payload in API§2.6; B) follow the three fields literally and accept that a follow-up also changes pages tagged later.
- Recommendation: A. With B, merging a tag into one whose delete still waits for an editor strips the merged pages.
- Answer (owner | reviewer model, date): owner, 2027-01-01: **A**, if it is safe and necessary. Necessary: without `pageIds` the test that merges into a tag being deleted loses the merged page's tag. Safe: it holds page ids only, no endpoint returns job payloads, and it needs no migration. Written into API§2.6.

## Q-052 (none) V1.3 scope: MCP server decisions from the grilling session
- Asked by: the grilling session (owner-initiated, "MCP server"), 2027-01-01
- Question: Before specifying the MCP server, settle who connects, what a tool may do and how it signs in.
- Answer (owner, 2027-01-01): all of the following.
  1. Tools on the local network only (Claude Code, OpenCode). Called **connected tools**.
  2. Each user manages their own named access tokens with an expiry (30, 90 default, 365 days). Tokens are required; no OAuth (ADR-0016).
  3. MCP is on by default, with an admin off switch.
  4. A token lists its spaces (no "all"), never another person's unshared personal space; read only by default.
  5. Tools search, read, create and edit pages and rows. No delete, move, publish, admin, collection structure or attachments.
  6. Published pages are read only to tools. A page someone is typing in is refused. Every tool edit is its own history entry.
  7. Tokens end on revoke, disable, admin password reset and backup restore. MCP only, not the REST API.
  8. Built into Thicket at `/mcp` with the official Go SDK (approved). Plain HTTP is accepted, with a warning.
  9. Ships as v1.3; SSO and later releases move up one.
- Choices made while writing the spec, not discussed: selectable spaces are those you are a member of or that everyone can read (so an admin cannot pick a private space they are not a member of); 50 tokens per user; 120 requests per minute per token and 10 failed sign-ins per minute per IP; a title change is refused when a published page links to the page.
- Follow-up: `specs/mcp.md`, tasks V1.3-T01 to T08.

