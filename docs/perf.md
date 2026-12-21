# Performance results

Recorded measurements for the performance targets in the implementation plan
(prd.md §6). Each entry notes the machine, the data size and the tooling, so
later runs can be compared.

## M2-T10 — search and suggest at 10k pages (2026-12-21)

Target (prd.md §6): search results < 150 ms; the plan tightens suggest to
< 50 ms at 10k pages.

- Data: `make seed n=10000` — 10,000 pages across 5 spaces, lorem prose with
  wiki links and front-matter tags (seeded in ~34 s with 8 workers).
- Tooling: `apps/api/cmd/thicket-perf` (`make perf`), which serves the real
  API over httptest against the dev database and measures end-to-end HTTP
  latency: 5 warm-up + 50 measured requests per endpoint, alternating two
  queries (`/search?q=labore`, `/search?q=veniam+et`;
  `/pages/suggest?q=Seeded+p`, `/pages/suggest?q=hub`).
- Machine: aarch64, 6 cores, 11 GiB RAM; PostgreSQL 18.7 in Docker; single
  dev machine, API and DB on the same host.

| Endpoint | p50 | p95 | max | Target |
|---|---|---|---|---|
| GET /api/v1/search | 15–18 ms | 24.6–24.8 ms | 27.9 ms | < 150 ms |
| GET /api/v1/pages/suggest | 29–31 ms | 41.6–42.1 ms | 44.3 ms | < 50 ms |

Both runs (n=50 and n=200 samples) agree within noise. Search lands an order
of magnitude under target; suggest sits under 50 ms but with ~20% headroom —
worth re-checking after M5-T11-type index work if the corpus grows.