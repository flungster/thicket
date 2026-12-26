# R6 implementer handoff — what M5 produced and what is left

- Range: `c83525f..4d08c26` (43 commits, 114 files, ~25.5k insertions)
- Written by: the implementer (opencode), 2026-12-25, for the R6 reviewer
- Gate status: **open** — no `m5-done` tag, no release (owner only)

## Task ledger

M5 task IDs map to commits like this (fix commits for M5-T01's R6 findings are
listed under T01):

| Task | Commits | Status |
|---|---|---|
| M5-T01 migrations | `a9c419e`; review fixes `97dc2f6`, `e79dc03`, `d8456d2`, `3a7d404`, `4ff6f43`, `47d984c`; review record `b858ab1` | done, reviewed (R6-F01..F08) |
| M5-T02a convert/schema service | `0c17d24` | done |
| M5-T02b retype + option-rename jobs | `d2f746e` | done |
| M5-T03a query compiler | `95630fd` | done |
| M5-T03b compiler integration tests | `a8b4349` | done |
| M5-T04a member-list usernames | `e298161` | done |
| M5-T04b views CRUD | `8205dcc` | done |
| M5-T04c query/groups/row shape | `bdb7012` | done |
| M5-T04d rows create | `e0b0dfd` | done |
| M5-T05a collection page + sidebar | `dc2219f`, `c520ada`, `cf14f2f` | done |
| M5-T05b-1 grid skeleton | `dc85670` | done |
| M5-T05b-2 cell editing + new rows | `4978d65` | done |
| M5-T05c-1 select/status cells | `eeb5521` | done |
| M5-T05c-2 date cell | `a8772bc` | done |
| M5-T05c-3 person/page link cells | `48a5611` | done |
| M5-T05d-1 column layout | `010ed89` | done |
| M5-T05d-2 column menu | `015b476` | done |
| M5-T05d-3 drag reorder | `bb02235` | done |
| M5-T06a sort builder | `51c346e` | done |
| M5-T06b filter builder | `7c5e243` | done |
| M5-T06c group by + totals | `14365ed` | done |
| M5-T06d new rows under filter | `09d0df1` | done |
| M5-T08a thicket-view editor node | `0ebaea0` | done |
| M5-T08b embedded view + picker | `2970163` | done |
| M5-T08c published rows / placeholder | `bb84dd4` | done |
| M5-T09 collection serialize/parse | `bdcb3be` | done |
| M5-T10a CSV export | `e5f9fe6` | done |
| M5-T10b split (plan docs) | `23cccf7` | done |
| M5-T10b-1 import core | `835411b` | done |
| M5-T10b-2 preview endpoint | `14a1a5c` | done |
| M5-T10b-3 import endpoint + job | `3a7034a` | done |
| M5-T10c web import dialog | `7476308` | done |
| M5-T11 performance check | `d4cbd69` | done, recorded in `docs/perf.md` |
| M5-T07 board view | — | **not done — slipped to v1.1** by owner decision (`4d08c26`) |

Every task split is recorded in `docs/implementation-plan.md` (parent tasks
T02/T03/T04/T05/T06/T08/T10 carry their split notes; T05c and T06 parent
checkboxes were ticked retroactively in the commit that carries this file).

## Design decisions the reviewer should know about

These were made during implementation where the spec left room; each follows
the cited section but is not spelled out verbatim there:

1. **Draft view definition (T06a, `51c346e`).** `view-tabs.tsx` keeps a
   `draft` merged over the active view's stored definition
   (`effective = {...active.definition, ...draft}`); clearing a filter or
   groupBy stores `null` in the draft so "no filter" survives a merge.
2. **Published collections (T08c, `bb84dd4`).** `renderThicketView` emits
   only `<span class="embed-placeholder">Embedded content is not available.</span>`;
   the published collection page lists the first 1,000 children via
   `db.ListChildren` as plain links.
3. **Serialize (T09, `bdcb3be`).** `serialize.go` exports
   `MarshalCollection`/`ParseCollection` as an ordered JSON-token-stream ⇄ YAML
   conversion (front-matter block + body), with round-trip golden tests.
4. **CSV export (T10a, `e5f9fe6`).** `BuildExportQuery` shares
   `buildSelectQuery` with `BuildRowsQuery` (no LIMIT); export is headed
   `thicket_id, Title, <visible columns>`; the web button downloads under the
   view's name.
5. **CSV import (T10b-1..3, `835411b`/`14a1a5c`/`3a7034a`).** Key choices:
   - `ref_import_source` seeded THICKET/MARKDOWN/OBSIDIAN/NOTION/CSV; only
     THICKET is implemented (the rest are future sources — nothing else writes
     them yet).
   - Inference ladder per COL§7, with `tags` → MULTI_SELECT and a column named
     `Status` with ≤ 10 distinct values → STATUS.
   - Matching: `thicket_id` first, then unique case-insensitive title. An
     ambiguous title makes the line **unclear** and the line is still created
     as a new row (never guessed).
   - `ImportCSV` (endpoint path) validates the CSV up front so a broken file
     is a 400, then stages it as `<uuid>.csv` (0600, dir 0750) under
     `<dataDir>/imports/` and enqueues an IMPORT job; 202 returns the job id.
   - `ImportHandler` re-plans from the staged file, deletes the file via
     `defer os.Remove`, applies schema first (new properties, missing option
     values in GRAY), then rows.
   - Row updates go through `UpdatePageContent` + `InsertPageRevision`
     directly — **not** `UpdateProperties` — because the latter coalesces
     revisions and COL§7 wants one non-coalesced revision per updated row.
     No change → skip (an unchanged export→import is a no-op, version does
     not move). Body (`content_md`) is never touched.
   - No search-index enqueue after import, following the precedent of the
     retype/option-rename jobs in `jobs.go`.
   - Preview (`14a1a5c`) saves nothing and stages no file; staging exists only
     for the async job.
6. **Authz.** Every new route was added to
   `apps/api/internal/authz/matrix_rows_test.go`; import-csv is `[editor]`
   (anonymous 401, owner/editor/admin 202, viewer 403, non-member 404).
   A new `_202` expect constant was added.
7. **Performance (T11, `d4cbd69`).** `cmd/thicket-collectionperf` seeds 5,000
   rows with batched raw-SQL inserts (dev tool, not product code — the
   sqlc-only rule targets `internal/`), measures through the collection
   service, and hard-deletes its seed data afterwards. Result: query p95
   5.1 ms vs the 300 ms COL§8 target; **no expression-index migration was
   added** (none needed at 5k rows).

## Testing state

- Unit: `csvimport_test.go` (parse, inference, coercion, key derivation,
  plan building), plus the pre-existing per-feature web tests.
- Integration (testcontainers): compiler, services, jobs, preview, and the
  import tests in `csv_integration_test.go` — update-matching, create-all-as-new,
  unclear titles, export→import no-op (version unchanged), one-revision-per-row,
  bad-input rejection. Import tests drive `ImportCSV` then invoke
  `ImportHandler` directly with the enqueued payload (the worker contract).
- Authz matrix covers every new endpoint.
- E2E: `e2e/collections.spec.ts` grew "export, edit, import and update a
  collection over CSV" (passes, with `auth.spec.ts` in the same run — the
  suite rebuilds a fresh DB per invocation because of `reuseExistingServer: false`).
- `make check` was green at every commit above.

## Not done / caveats for the review

- **M5-T07 (board view) is entirely unbuilt.** The API-side `BoardDef` in
  view definitions exists (T03), but there is no board UI, no board e2e. The
  board e2e "done when" is therefore unmet; the plan records the slip.
- **Gate R6 is open**: run the review over `c83525f..HEAD`, then the owner
  tags. Nothing here closes it.
- The web import dialog polls `GET /jobs/{jobId}` and treats `SUCCEEDED` as
  terminal (an earlier draft wrongly used `COMPLETED`; caught by the e2e run).
- The perf command's cleanup hard-deletes seeded rows/pages (explicitly allowed
  for non-user data per AGENTS.md §9's retention carve-out); it never runs
  outside an explicit invocation.
- Known lint quirk (pre-existing, untouched): `chain_integration_test.go`
  has no trailing newline and golangci-lint's gofmt flags it.
- `docs/perf.md` numbers come from the dev machine (containerized Postgres 18
  on Docker), not a Pi-5-class box; the margin (~60×) should absorb that, but
  the record says so plainly.