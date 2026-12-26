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
