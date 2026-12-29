# Performance records

Measurements for the targets in `prd.md` §6. Each record names the task
that produced it, the environment and the method, so later changes can
compare like with like.

## Large-page editor check (M3-T10, 2026-12-21)

Environment: dev machine (Linux, containerized Postgres 18 via Docker),
`make perf-e2e` (Playwright, headless Chromium, throwaway stack from
`scripts/e2e-api.sh`), `e2e/perf.spec.ts`.

Method: a 500,192-byte Markdown corpus page is created through the API and
opened in the editor. Input latency = wall clock per keystroke over 100
single-character presses (upper bound: includes the CDP round trip). Save
time = wall clock of the debounced autosave's `PUT /api/v1/pages/{id}` round
trip. Two consecutive runs agreed within 1 ms:

| Metric                                  | Target (prd.md §6)         | Run 1  | Run 2  |
| --------------------------------------- | -------------------------- | ------ | ------ |
| Input latency p50                       | < 50 ms (usable at 500 KB) | 4 ms   | 4 ms   |
| Input latency p95                       | < 50 ms                    | 7 ms   | 7 ms   |
| Save round trip                         | —                          | 81 ms  | 81 ms  |
| Page open (navigation → editor visible) | —                          | 967 ms | 974 ms |

Result: no hotspots to fix — the existing 1,000 ms debounced serialization
and ProseMirror's incremental document handling keep a 500 KB page usable
with a wide margin. The spec test enforces the p95 < 50 ms target and runs
only with `THICKET_E2E_PERF=1` (`make perf-e2e`) so the regular e2e suite stays
fast.

## Re-measurement with in-page input latency (R3-F21, 2026-12-22)

The M3-T10 method above wall-clocked the whole CDP round trip per
keystroke, so its "input latency" was an upper bound on it, not the metric
prd.md §6 names. The spec now measures latency inside the page: `keydown`
starts a `performance.now()` timer and a `MutationObserver` stops it when
the editor DOM updates for that keystroke (100 single-character presses).
Same environment, two consecutive runs:

| Metric                                  | Target (prd.md §6)         | Run 1  | Run 2  |
| --------------------------------------- | -------------------------- | ------ | ------ |
| Input latency p50                       | < 50 ms (usable at 500 KB) | 3 ms   | 3 ms   |
| Input latency p95                       | < 50 ms                    | 4 ms   | 3 ms   |
| Save round trip                         | —                          | 82 ms  | 77 ms  |
| Page open (navigation → editor visible) | —                          | 998 ms | 998 ms |

Result: unchanged conclusion, now against the real metric — p95 stays far
below the 50 ms target (the CDP round trip accounted for most of the old
numbers).

## Collections query check (M5-T11, 2026-12-25)

Environment: dev machine (Linux, containerized Postgres 18 via Docker),
`apps/api/cmd/thicket-collectionperf` against the dev database: it seeds a
5,000-row collection (STATUS/NUMBER/DATE schema, statuses and counts cycling
so the filter matches a quarter of the rows) straight into the database and
measures through the collection service, the code path behind
`POST /collections/{pageId}/query` and `/groups`. The measured view has two
filters (`status = Todo` AND `count >= 250`) and one sort (`count ASC`,
limit 200); the group view adds `groupBy: status`. 50 measured queries plus
5 warm-up each; the seeded data is removed afterwards. Two consecutive runs
agreed within 1 ms:

| Metric                                   | Target (COL§8)         | Run 1  | Run 2  |
| ---------------------------------------- | ---------------------- | ------ | ------ |
| Query (2 filters + 1 sort) p50           | < 300 ms p95           | 4.3 ms | 4.5 ms |
| Query (2 filters + 1 sort) p95           | < 300 ms p95           | 4.9 ms | 5.1 ms |
| Groups (totals) p50                      | —                      | 2.0 ms | 2.0 ms |
| Groups (totals) p95                      | —                      | 2.2 ms | 2.4 ms |

Result: the p95 target is met with two orders of magnitude to spare — the
jsonb property predicates and the position ordering need no extra indexes at
5,000 rows, so no index migration was added.

## M7-T06 — 100k-page performance pass (2026-12-29)

Environment: dev machine (aarch64, 6 cores, Linux, PostgreSQL 18 in Docker),
`make seed n=100000` (110,188 live pages across 5 spaces, ~29 min),
`make perf` (`apps/api/cmd/thicket-perf`, real API over httptest against the
dev DB, 5 warm-up + 50 measured requests per endpoint). The perf tool gained
a `-search` flag (comma-separated terms, measured pairwise) and a page-open
measurement (`GET /pages/{id}` on seeded pages, ids via `/pages/suggest`).

Targets from prd.md §6, using the 10k-page targets at 100k as the plan
directs: page open p95 < 200 ms, search p95 < 150 ms.

| Measurement                          | p50     | p95      | Target   | Verdict |
| ------------------------------------ | ------- | -------- | -------- | ------- |
| Page open (`GET /pages/{id}`)        | 1.8 ms  | 2.6 ms   | < 200 ms | met     |
| Search, selective terms              | 35 ms   | 109 ms   | < 150 ms | met     |
| Search, dense single words           | 164 ms  | 239 ms   | < 150 ms | missed  |

Selective terms = `lorem ipsum dolor sit` (3,224 matches) and
`consectetur adipiscing` (19,319) — realistic multi-word queries. Dense
terms = `labore` (48,577 matches) and `veniam et` (51,906): the seed corpus
is lorem prose, so every common word matches half the database; no real
workspace search looks like this. The miss is recorded here for owner
acceptance; the task's done-when allows a miss that does not block release.

Fix applied during this pass (`SearchPages` in `internal/search/query.sql`):
`ts_headline` snippets are now computed only for the rows that survive
`ORDER BY ... LIMIT`, in a CTE. Before the fix a dense query on this corpus
was p95 311 ms; after, 239 ms. The remaining time is the GIN bitmap scan and
`ts_rank_cd` over 48–70k matches, which is inherent to full-text ranking of
a corpus where every word is on half the pages. The raw DB query for the
heaviest measured term is 95 ms; the rest is the scope lookup, the hit re-read
(`HitPages`, ~30 ms for 50 rows) and HTTP.

Other NFR areas are unchanged by corpus size and keep their existing records:
editor input latency on 500 KB pages (M3-T10: p95 7 ms), collection table of
5,000 rows (collections perf: p95 5.1 ms).

Idle RAM of the production compose stack (images built from this checkout,
`docker compose up -d` without the export profile, after startup and one
request cycle, measured with `docker stats --no-stream`):

| Container   | RSS      |
| ----------- | -------- |
| thicket-api | 14.6 MiB |
| thicket-web | 12.4 MiB |
| combined    | ~27 MiB  |

Target: api + web idle RAM < 100 MB combined (excluding Postgres) — met with
~4x headroom. Postgres idled at 22–40 MiB in the same run.

Result: page open and selective search meet their targets at 100k pages; the
dense-word search miss and its cause are recorded above for owner acceptance.

Acceptance: the owner accepted the dense-word search miss on 2026-12-29;
M7-T06 ticked in the implementation plan.
