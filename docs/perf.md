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
