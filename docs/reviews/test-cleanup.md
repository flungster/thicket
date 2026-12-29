# Tests to consider removing

Reviewed at `21fbd98` (2026-12-29), while the R8 fixes were still in progress.
Nothing has been removed. **Deferred until after 1.0** (roadmap post-1.0
backlog). The R8 fixes may change these files, so check that each entry still
holds, line numbers included, before acting.

## How far this review went

All Go and TypeScript tests were scanned for missing assertions, identical Go
bodies and skips. A second scan looked for code that only tests call. The small
test files and the suspicious ones were then read. **Not every test body was
read**, and there was no coverage or mutation analysis, so the large
integration suites may hold overlap that is not listed here.

No Go test without an assertion and no identical Go test bodies were found. The
great majority of what was read is worth keeping.

## Remove: the test protects nothing that ships

| ID | Test | Why | Also remove |
|---|---|---|---|
| T1 | `apps/api/internal/updates/updates_test.go`: `TestNewerSemver` | `updates.Newer` has no production caller. The web app compares versions itself (`compareVersions` in `features/system/api.ts`, tested in `system-pages.test.tsx`). | `Newer` in `updates.go`. Two other tests in the file use it as an assertion helper (lines 98 and 124); compare `result.Latest` directly. |
| T2 | `apps/api/internal/httpx/error_test.go`: `TestWriteValidationFailed` | `WriteValidationFailed` is called only by this test. `TestValidationErrorEnvelope` is in the same file. | `WriteValidationFailed` in `error.go`. |
| T3 | `packages/editor/src/milkdown/stubs.test.ts`: the whole file | Left over from the M0 stubs. `parseCalloutMarker` and `displayTitle` are not used by the app. Unknown callout markers are covered by `callout-node.test.ts`, and wiki-link escaping by `wiki-link.test.ts`. | `parseCalloutMarker` (and its export in `index.ts`), `displayTitle` and `WikiLinkDeps` if nothing else needs it. |
| T4 | `spikes/latency/editor-latency.spec.ts`: both tests | The M0-T12 spike. Neither `make` nor CI runs it, its limit (p95 < 2000 ms) would catch almost nothing, and `e2e/perf.spec.ts` measures a 500 KB page against 50 ms. | `playwright.config.ts`, the `/__editor-test` route (`routes/editor-test.tsx`, `routes.tsx`). Keep `docs/spikes/editor.md` as the record; it names the spec file. |

## Probably remove: already covered elsewhere

### T5: `apps/api/internal/api/role_matrix_integration_test.go` (940 lines)

`internal/authz/matrix_test.go` checks every registered route for all six roles,
and fails if a route is missing from its table. Of the 37 rows in the API
package's role matrix, 35 name a route that table already has, with the same
expected status for every role. The comparison was of statuses, not error codes.

Before deleting:

- Keep the two rows that are unique, `GET /spaces/{public}` and
  `GET /pages/{public}`. Move them into the authz matrix or a space test.
- Move `newFullHarness` to another file, because
  `members_integration_test.go` uses it. Compile with `-tags integration` to
  catch any other shared helper.

## Low value: your call

| ID | Test | Why it is marginal | Why you might keep it |
|---|---|---|---|
| T6 | `apps/api/cmd/thicket-seed/main_test.go`: `TestParagraphShape`, `TestParagraphDeterministic` | They test the filler-text generator of a development seeding tool. | Cheap, and the second guards repeatable seeding. |
| T7 | `packages/editor/src/roundtrip/corpus.test.ts`: the 500 KB test | The first test already round-trips `big.md` and checks it byte for byte. This one adds only a loose 10 s time limit. | It is the only automated limit on load time in that package. |

## Weak, but fix rather than remove

- `e2e/system.spec.ts`, "the logs page shows the buffered lines": it checks
  that the level picker is visible, not that any line is.
- `apps/api/internal/logx/logx_test.go`, `TestNewRespectsLevelAndFormat`: it
  checks the level only, not the format.

## Note for R8-F29

R8-F29 (rc installs never told about the final release) points at
`updates.go:218`, which is the unused `Newer` from T1. The behaviour users see
comes from `compareVersions` in `apps/web/src/features/system/api.ts`, so fix it
there.
