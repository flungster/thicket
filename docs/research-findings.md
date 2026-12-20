# Thicket — Research Findings

_Compiled 2026-12-20. Round 1 (§1–8) fetched sources directly; web search was unavailable and G2/Capterra/Reddit returned 403. Round 2 (§9) re-ran with search working, using search snippets for Reddit and review sites, and **changes several recommendations; see §9.6**. Evidence strength is flagged throughout._

## 1. Key takeaways

1. **Markdown is what this audience actually uses.** Stack Overflow 2025: "Markdown File" is used by 34.8% of developers for documentation — more than Confluence (32.8%) and ~2x Notion (16.5%). In the selfh.st 2025 survey (n=4,081), **Obsidian (1,041 votes) is ~3x the next note tool** even among self-hosters.
2. **No self-hosted tool has won.** Self-hosted note/wiki tools each hold ~3–7% (BookStack 303, Joplin 268, Trilium 182, Wiki.js 156, Docmost 141, Outline 132, AFFiNE 101). The market is fragmented.
3. **Search is the primary navigation mode.** NN/g: more than half of users are search-dominant, ~1/5 link-dominant. Atlassian State of Teams 2025: teams lose ~25% of time searching. Wikipedia click-log research (Dimitrov et al., 2017): few links are ever clicked; clicked ones are prominent and semantically related.
4. **Notion's own top pain points are performance and offline.** Offline mode was Notion's "#1 requested feature for many years" (shipped Aug 2025); Notion built a dedicated speed team.
5. **AI is a revenue driver for Notion (>50% of paying customers), not a homelab want.** The anti-AI sentiment in the homelab space is anecdotal but consistent; "no AI" is a positioning choice.
6. **Homelab audience profile (selfh.st 2025):** Docker in 3,637/3,932 container users; containers preferred 2,720 vs 174 bare-metal; ~48% of setups serve 1–2 users; reverse proxy (2,716) or VPN (2,902) access; authentik 722 / Authelia 390 / Pocket ID 310.

## 2. Usage metrics

| Claim | Number | Source | Strength |
|---|---|---|---|
| Notion users | 100M+ (Aug 2024) | https://www.notion.com/blog/100-million-of-you | Strong |
| Notion business mix | ~90% "multiplayer"; >$500M ARR | https://www.cnbc.com/2025/09/18/notion-launches-ai-agent-as-it-crosses-500-million-in-annual-revenue.html | Strong |
| Notion AI attach | >50% of paying customers | same | Strong (teams, not homelab) |
| Offline demand | "#1 requested feature for many years" | https://www.notion.com/blog/how-we-made-notion-available-offline | Strong |
| Performance | Dedicated speed team; SQLite cache gave 50% faster nav | https://www.notion.com/blog/faster-page-load-navigation | Strong |
| Block/database/template usage | **No public data** | — | Gap |

## 3. Surveys

- **selfh.st 2025** (n=4,081) — https://selfh.st/survey/2025-results/ (raw JSON: https://raw.githubusercontent.com/selfhst/cdn/refs/heads/main/assets/surveys/annual/2025-results.json). Note tools: Obsidian 1,041; Nextcloud Notes 321; BookStack 303; Joplin 268; Trilium 182; Memos 167; Wiki.js 156; Docmost 141; Outline 132; AFFiNE 101; SilverBullet 99. Motivations: hobby 3,862, privacy 3,520. 34% keep data in only one location (backup story matters).
- **Stack Overflow 2025** — https://survey.stackoverflow.co/2025/technology. Markdown File 34.8%, Confluence 32.8%, Notion 16.5%, Obsidian 16.1%, Wikis 10.4%.
- **Atlassian State of Teams 2025** — https://www.atlassian.com/blog/state-of-teams-2025 (vendor survey; 25% time searching).
- **NN/g** — https://www.nngroup.com/articles/search-and-you-may-find/ (older, general web).
- **Dimitrov et al. WWW'17** — https://arxiv.org/abs/1611.02508.

## 4. Notion complaints (evidence)

| Complaint | Evidence | Strength |
|---|---|---|
| Offline | Notion's own #1 request | Strong |
| Slowness | Notion speed blog; HN 36511964, 43694692, 47828132 | Strong existence, anecdotal frequency |
| Export / lock-in | https://www.notion.com/help/export-your-content — databases → CSV, callouts → HTML, subpage PDF on Business+, teamspace export Enterprise-only, admins can disable export | Strong (first-party) |
| AI bloat | Anecdotal | Weak |
| Pricing gating | Documented plan gating | Moderate |

Reasons people leave (inferred): privacy/data ownership, "file over app" (https://stephango.com/file-over-app), speed/offline, export friction, AI/enterprise drift.

## 5. Competitive landscape (stars as of 2026-12-20)

| Project | ★ | License | Stack / storage | Deploy | Main homelab complaints |
|---|---|---|---|---|---|
| Outline | 41.6k | BSL 1.1 | TS, ProseMirror, Postgres + Redis | app+pg+redis; **no local password login** | Needs IdP/SMTP; not OSI; no tags |
| Docmost | 22.7k | AGPL + proprietary EE | TS/NestJS, Tiptap/Yjs, Postgres + Redis | 3 services | SSO & some features in paid EE; no databases; JSON storage |
| AppFlowy | 80.7k | AGPL | Flutter + Rust, Postgres | ~11 services | Heavy, breaks on upgrade, AI-forward, no bulk md export |
| AFFiNE | 83.1k | MIT + EE | TS/Rust, BlockSuite, Postgres + Redis | 4 services | Heavy RAM, AI-centric, weak md fidelity |
| BookStack | 19.2k | MIT | PHP, MariaDB only | 2 services | Rigid 4-level hierarchy, no Postgres, dated look |
| Wiki.js | 29.5k | AGPL | Node/Vue, Postgres | 2 services | v3 stalled; clunky editor |
| TriliumNext | 39.6k | AGPL | TS, CKEditor, SQLite | 1 | Power-user; HTML storage; single-user |
| SiYuan | 47.8k | AGPL | Go/TS, JSON blocks, SQLite | 1 | Single-user; paid sync; proprietary format |
| Joplin Server | 57.7k | AGPL/custom | TS, Postgres | 2 | Sync target, weak web UI |
| HedgeDoc | 7.6k | AGPL | Node, CodeMirror | 2 | No organization/tree |
| Memos | 65.2k | MIT | Go + React | 1 | Microblog, not documents |
| Logseq | 46.0k | AGPL | Clojure, md files | none | Outliner-only; no self-host collab |
| Anytype | 9.2k | source-available | TS/Go | ~10 services | Hardest to self-host |
| SilverBullet | 6.8k | MIT | TS/Go, md files | 1 | Single user, programmer-oriented |
| Notesnook | 15.1k | GPL | TS/.NET, Mongo | ~12 services | Complex self-host |
| Plane Pages | 64.5k | AGPL | Django/Next, Tiptap | many | Pages is a side feature |

### Top feature requests (GitHub reactions)

- **Outline:** Local authentication **341** (#1881, open); Document tags 137 (#765, open); Attachments 116; Comments 89; Public collection sharing 60.
- **Docmost:** Notion-style databases **166** (#78); Public wiki 81 (#23); OIDC SSO 79 (#22, shipped in EE); Publish page 45; Custom icons 34. Also: share whole space (#1090), password-protected shares (#1098), PUID/PGID (#1264).
- **AppFlowy:** Web interface 150; Run as web app 131; Vim keys 87; Notion import 73; Collab server 67; **Bulk .md export 49 (open)**.
- **BookStack:** Mentions/notify 144; Collaborative editing/locking 119; Review workflow 102; Localized content 85; **Postgres support 84 (declined)**; Inline comments 83; Per-user editor type 82.

## 6. Gap analysis → Thicket positioning

> **"BookStack-simple to deploy, Outline-pleasant to use, Obsidian-portable data."**

1. 3 long-running containers (web, api, postgres) + one-shot migrate; no Redis/S3/IdP required.
2. Local accounts built-in; OIDC and header auth free and in core — **no EE split**.
3. Markdown is the canonical stored format (nobody multi-user + web does this today).
4. Whole-workspace export to Markdown ZIP with relative links; lossless re-import; Notion/Obsidian import.
5. Linking via search (`[[`), rename-safe links, automatic backlinks, tags + free-form tree.
6. Good GFM tables, plus lightweight "Collections" (table/board views over front-matter properties) in v1.0. _Revised in round 2; originally deferred._
7. Complete sharing: public page, public space, password + expiry.
8. Low footprint: target <200 MB RAM idle total for app containers, arm64 images, PUID/PGID.
9. No AI, stated explicitly.

## 7. Technical research summary

| Topic | Finding | Recommendation |
|---|---|---|
| Editor | Milkdown/Crepe is remark-native with `preserveSource`; TipTap markdown is beta and normalizes; BlockNote is self-described lossy | Milkdown/Crepe + CodeMirror 6 source mode; validate with golden round-trip suite (TipTap fallback) |
| Collaboration | Yjs + Hocuspocus (Node-only); persist ydoc + Markdown snapshot | v1: optimistic locking (etag/409) + soft presence; post-1.0 optional collab service |
| API language | Go ~15–40 MB idle, static multi-arch binary, pgx + sqlc reads dbmate schema | **Go** |
| Frontend | React has the largest editor/contributor ecosystem; Svelte leaner | **React + TypeScript + Vite SPA** |
| Search | Postgres tsvector + GIN + `websearch_to_tsquery` + `ts_headline`; `pg_trgm` for fuzzy titles; adequate to ~100k pages | Postgres only, behind an interface |
| Export | `pandoc/core` ~64–68 MB; Typst for PDF; LaTeX image >1 GB | Built-in md/HTML; optional pandoc+typst sidecar for PDF/DOCX/ODT/EPUB |
| Auth | go-oidc works with authentik/Authelia/Keycloak/Pocket ID; header auth needs trusted-proxy CIDR | Local + OIDC + opt-in trusted header |
| Storage | Local volume default; S3-compatible driver (Garage preferred for homelab) | `BlobStore` interface, content-addressed local |
| dbmate | One-shot compose service, `--wait migrate`, `DBMATE_MIGRATION_LOCK=true`, `--strict` in CI, commit `schema.sql`, CI diff check | As stated |
| Data model | Adjacency list + fractional index positions; `page_links` table with unresolved titles; full-Markdown revisions coalesced | As stated |

## 8. Evidence gaps (after round 2)

- Still no public data on block-type usage or template popularity. Database usage now has one vendor data point (§9.2).
- No feature-level PKM/Obsidian survey exists publicly.
- Reddit and review sites were read via search snippets only (direct fetch is bot-blocked), so thread vote counts are unavailable and the thread tally is anecdotal and biased by search terms.

## 9. Round 2 research (search-enabled re-run, 2026-12-20)

Round 1 ran without a working web search and could not reach Reddit or review sites. Round 2 used search-result snippets for those sources.

### 9.1 Community sentiment (Reddit, ~28 threads 2024–2026, snippets only)

| Feature cited as essential / pain point | Threads | Notes |
|---|---|---|
| **Databases** (table views, properties, relations) | **9** | Most-cited gap in self-hosted tools. "Nothing open source/selfhosted… does databases the way Notion does" (r/selfhosted /1kbcnoe). On Docmost: "No databases? No real alternative." (/1iyfig5) |
| AI-free / AI bloat | 8 | Inflated by search terms. Complaints: intrusive (spacebar prompt), slowdowns, data sent to OpenAI |
| Easy deploy / lightweight | 5 | AppFlowy compose "never going to bother"; La Suite Docs "possibly the longest docker-compose" |
| OIDC/SSO | 5 | Decides Outline vs Docmost in several threads |
| Performance | 4 | |
| Offline / data ownership | 3 | |
| Markdown-first | 2–3 | |
| Mobile | 2 | |
| Notion import | 2 | |
| Page-level permissions | 2 | |
| Export | 1 | |
| Real-time collaboration | ~1 | Supports deferring CRDT collab |
| Sharing/publishing | 0 explicit | GitHub reaction data (§5) still shows demand |

### 9.2 Quantitative additions

- **Notion's own data** (Notion blog, Nov 2026, "Research on the shape of context at work"): among non-AI users, **56% edit docs, 39% edit databases, 15% comment**. This is the best available usage split. Databases are a large minority activity, not a niche, and pages remain the majority.
- **G2 Notion cons** (all-time counts, from snippets): Learning curve 1,895; Limited features ~845–1,027; **Slow performance 689**; Performance issues 194. Lag is attributed to "large or complex pages and databases". "AI features" is a top *pro* (2,436).
- **App-store review study** (6,214 1–3★ reviews, 11 apps; research.district-ai.com/studies/notes_pkm_tasks): reliability 16.3%, missing features 14.9%, ads/upsell 7.6%, complexity 5.6%, slowness 4.9%. Share of reviews at 1–3★: Notion 42%, Obsidian 33%.
- **selfh.st trend 2024 → 2025:** Obsidian 686 → 1,041 (+52%); Docmost 76 → 141; AFFiNE 54 → 101; SilverBullet 63 → 99; while BookStack 407 → 303, Wiki.js 211 → 156, DokuWiki 127 → 93. **Notion-style tools are rising and classic wikis are falling.**
- **Notion template sample** (309 of 70K+): formulas in 102, AI in 1; top categories Life, Work, Productivity. Small sample, directional only.
- **Anti-AI, general population:** ZDNET/Aberdeen: 31% of US adults would stop using a product whose AI they couldn't turn off; 8% would pay extra for AI. Pew (n=5,023): ~60% want more control over AI.

### 9.3 New / missed competitors

| Project | ★ / License | Stack | Services | Markdown-native | Databases | Notes |
|---|---|---|---|---|---|---|
| La Suite Docs | ~16.9k, MIT | Django, Next.js, BlockNote, Yjs, Postgres | ~7 incl. Redis/Valkey, S3, **OIDC required** | No (Yjs binary) | No | Government-backed, polished, heavy |
| Alexandrie | ~2.7k | **Go API**, Nuxt/Vue, CodeMirror 6, MySQL, S3 | 4 | **Yes** | No (kanban workspaces) | Closest overlap with Thicket; OIDC, PWA |
| Colanode | ~5.2k, Apache-2.0 | TS, SQLite local-first, Postgres+pgvector, Redis | 4 | No | Yes | AI built in; possibly unmaintained |
| Morrow | new, Apache-2.0 | Electron desktop | 0 (local folder) | **Yes**: rows are `.md` files with front-matter | Yes (5 views) | Shows "Markdown + databases + no AI" is the emerging niche |
| Huly | ~28k, EPL-2.0 | TS/Svelte + many services | 30+ | No | PM-focused | Not a homelab contender |

### 9.4 Status updates

- **Docmost shipped databases ("Bases") but only in paid editions.** Issue #78 was closed 2026-08-30 as "available in the paid editions" and drew negative reactions. Relations, timeline and calendar views (v0.98.1) and CSV import are also paid. OIDC remains EE. **Free databases plus free OIDC is now a clear opening.**
- **Outline #1881 (local auth)** is still open after nearly six years.
- **TipTap `@tiptap/markdown`** (since 3.7.0, now 3.35.x) is still labelled "early release". Open bugs include #8779 (headless parse→serialize escapes its own output) and #8471 (over-escaping). This confirms the editor ranking.
- **Milkdown** is very active (v7.26.1 released 2026-12-20; 1–3 releases/month; 17 open issues) but has **bus-factor risk**: commits are almost entirely one maintainer.

### 9.5 What a "minimum viable database" means to users

- **Table stakes:** a table of pages with typed properties (text, number, select, multi-select, status, date, checkbox, URL), with filter, sort, group and inline cell editing.
- **Next:** board/kanban grouped by status, then calendar and gallery.
- **Power-user line:** relations and rollups. Formulas are nice-to-have. Nextcloud Tables and Obsidian Bases ship without rollups and are still accepted for "trackers and boards".
- **Reference design, Obsidian Bases:** data lives only in front-matter of ordinary `.md` files. A view is a separate YAML definition with `filters`, `formulas`, `properties`, `summaries` and `views[]` (`type`, `order`, `sort`, `groupBy`, `limit`). Editing a cell writes the note's front-matter. This is a proven way to deliver databases **without giving up Markdown as the source of truth**.

### 9.6 Implications (applied to the PRD, architecture and roadmap)

1. **Databases are promoted** from post-1.0 "Could" to a v1.0 **"Collections"** feature (table + board views over pages' front-matter properties, Bases-style), without relations/rollups/formulas at first.
2. **"No AI" becomes a supporting message**, not the headline. Lead with: easy deploy, Markdown you own, free OIDC and databases (no open-core).
3. **Performance on large pages and tables** becomes an explicit non-functional target.
4. **Editor:** stay with Milkdown, but put it behind a thin adapter, and keep TipTap as a documented fallback because of Milkdown's bus factor.
5. **Notion import** gains value: Notion's CSV databases can now map to Collections instead of flat tables.
6. **Real-time collaboration** stays deferred (barely cited).
7. **Positioning against Alexandrie and La Suite Docs:** Postgres plus local accounts plus databases, without required OIDC/S3.
