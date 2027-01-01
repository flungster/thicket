# Thicket — Product Requirements Document

_Status: Draft v0.3 · 2026-12-20 · See `research-findings.md` for evidence and `engineering-standards.md` for engineering rules._

> **v0.2 changes (round 2 research):** lightweight databases ("Collections") promoted into v1.0; "no AI" demoted from headline to supporting message; performance targets for large pages and tables added; free OIDC and Collections called out as the key contrast with open-core competitors.
>
> **v0.3 changes (owner decisions):** v1.0 auth simplified to local signup/login; Google login (via generic OIDC) moved to the first post-1.0 release. Operations requirements rewritten around *arr-style simplicity (self-migrating, UI settings, built-in backups, one data folder).

## 1. Summary

Thicket is an open-source, self-hosted, Notion-style workspace for notes and documents. It stores **plain Markdown**, makes **linking pages as easy as searching**, offers **simple databases built on page properties**, and deploys with **one `docker compose up`** on homelab hardware. Every feature is in the free edition. It has no AI features and minimal UI flourish.

**Positioning:** BookStack-simple to deploy, Outline-pleasant to use, Obsidian-portable data.

**Messaging order** (by evidence strength):
1. Easy to deploy and light on resources.
2. Your data is plain Markdown.
3. Everything is free, including databases and (from 1.x) SSO (no open-core).
4. Fast.
5. No built-in AI features (supporting point).

## 2. Problem

- Notion is fast to adopt but cloud-only, increasingly AI-centric, slow, and lossy on export.
- Self-hosted alternatives force a trade-off: easy to deploy but dated/rigid (BookStack, Wiki.js), or polished but heavy / open-core / IdP-dependent (Outline, Docmost, AppFlowy, AFFiNE).
- Markdown-native tools (Obsidian, SilverBullet, Logseq) are single-user and lack web sharing.

## 3. Target users

| Persona | Description | Key needs |
|---|---|---|
| **Homelab Hannah** (primary) | Runs Docker on a NAS/mini-PC/Pi behind a reverse proxy. 1–2 users. | Easy deploy, low RAM, backups, Markdown portability, local login |
| **Household / small group** | Family or club sharing recipes, manuals, plans. 2–10 users. | Simple sharing, permissions per space, public links |
| **Small team / tinkerer org** | Homelab-adjacent small business or OSS project. 5–25 users. | OIDC, public docs space, history, export |

Non-target (v1): enterprises, large real-time co-editing teams, mobile-native app users.

## 4. Goals and non-goals

**Goals**
1. Feel like Notion: clean page canvas, sidebar page tree, slash menu, drag-to-reorder.
2. Markdown is the source of truth; any workspace can be exported to a folder of `.md` files and re-imported without loss.
3. Link any page in two keystrokes (`[[` then type) with automatic backlinks.
4. Fast: page open < 200 ms on LAN; search results < 150 ms at 10k pages.
5. Deploy: 3 long-running containers, no required external services, arm64 + amd64.
6. Fully open source; every feature (including Collections, and SSO when it ships) in the core edition.
7. Notion-style databases at the level most users need: typed page properties with table and board views. Data stays in each page's Markdown front-matter.

**Non-goals**
- Built-in AI features (generation, summarization, AI-powered search, embeddings, chat, agents). An MCP server that lets external AI tools use the data stored in Thicket is not one of these: it ships in v1.3 (`specs/mcp.md`).
- Full Notion database parity in v1.0: relations, rollups, formulas and automations. Relations are a post-1.0 candidate.
- Whiteboards/canvas, project management, calendar.
- Native mobile apps (responsive web/PWA only).
- Real-time multi-cursor collaboration in v1.0 (planned post-1.0, optional).

## 5. Feature requirements

Priority uses MoSCoW for v1.0. Evidence: **[S]** survey/metrics, **[R]** competitor issue reactions, **[C]** competitor gap, **[J]** judgement.

### 5.1 Pages and organization

| ID | Requirement | Priority | Evidence |
|---|---|---|---|
| ORG-1 | Create, rename, delete (to trash), restore pages | Must | [J] |
| ORG-2 | **Spaces** (top-level workspaces) containing a free-form page tree of unlimited depth | Must | BookStack rigidity complaints [C] |
| ORG-3 | Sidebar tree with drag-and-drop reorder/re-parent | Must | Notion parity [J] |
| ORG-4 | Page icon (emoji) and optional cover | Should | Docmost #240 (34) [R] |
| ORG-5 | Tags on pages; tag browse view | Should | Outline #765 (137) [R] |
| ORG-6 | Favorites/pinned pages, recent pages | Should | [J] |
| ORG-7 | Page properties (front-matter key/values) shown and edited in a header panel | Must | Required by Collections (5.3a). From v1.2 the panel is hidden on pages without properties |
| ORG-8 | Templates (any page can be marked as a template) | Could | [J] |

### 5.2 Editor and formatting

| ID | Requirement | Priority | Evidence |
|---|---|---|---|
| ED-1 | WYSIWYG Markdown editor with Markdown shortcuts (`#`, `-`, `>`, ``` ``` ```, `**`) | Must | SO 34.8% Markdown [S] |
| ED-2 | Slash menu for block insertion | Must | Notion parity |
| ED-3 | Headings, bold/italic/strike/code, lists, checklists, quotes, code blocks with highlighting, dividers, links, images | Must | [J] |
| ED-4 | **GFM tables**: insert, add/remove rows/cols, alignment, keyboard nav | Must | Docmost #78 (166) [R] |
| ED-5 | Callouts (GitHub alert syntax `> [!NOTE]`) and toggles (`<details>`) | Should | Notion export loses callouts [S] |
| ED-6 | Block drag handle for reordering | Should | Notion parity |
| ED-7 | Raw Markdown source mode toggle (CodeMirror) | Should | Markdown-first audience |
| ED-8 | Autosave with conflict detection (optimistic lock) | Must | [J] |
| ED-9 | Sort a Markdown table by column in read view | Could | Superseded for structured data by Collections |
| ED-10 | Mermaid diagrams, math (KaTeX) | Could | Docmost feature parity |
| ED-11 | Table of contents block; child-pages list block | Could | Docmost #95 (31) |

### 5.3 Linking and search

| ID | Requirement | Priority | Evidence |
|---|---|---|---|
| LNK-1 | `[[` triggers inline search; selecting inserts a page link | Must | Search-dominant users [S] |
| LNK-2 | Links are rename-safe (stored as `[[Title|id]]`) | Must | [J] |
| LNK-3 | Backlinks panel on every page | Must | [C] |
| LNK-4 | Unresolved links show as "create page" links | Should | Wiki convention |
| LNK-5 | Quick switcher (Ctrl/Cmd-K) with fuzzy title search | Must | [S] |
| SRC-1 | Full-text search across permitted pages with snippets and highlighting | Must | Atlassian 25% [S] |
| SRC-2 | Filters: space, tag, updated date (v1.2) | Should | [J] |
| LNK-6 | `@mention` of users | Could | BookStack #560 (144) — needs notifications |

### 5.3a Collections (lightweight databases)

A **Collection** is a page whose child pages are its rows. The collection defines a property schema and saved views. Each row is an ordinary Markdown page whose property values live in its YAML front-matter. The schema and views live in the collection page's front-matter. Exporting a collection therefore produces plain `.md` files that Obsidian (Bases), static site generators and scripts can read. The design follows Obsidian Bases, adapted to a server with a schema.

Evidence: databases are the most-cited gap in Reddit threads (9 of ~28); Docmost #78 (166) was closed as paid-only; Notion's own data shows 39% of users edit databases versus 56% editing docs.

| ID | Requirement | Priority |
|---|---|---|
| COL-1 | Convert any page into a Collection; new child pages become rows | Must |
| COL-2 | Property types: text, number, select, multi-select, status, date, checkbox, URL, person, page link | Must |
| COL-3 | Table view: inline cell editing, add/hide/reorder columns, column widths | Must |
| COL-4 | Filter (and/or), multi-key sort, group by one property; saved per view | Must |
| COL-5 | Multiple named views per collection | Must |
| COL-6 | Board (kanban) view grouped by select/status, with drag between columns writing the property | Should |
| COL-7 | Embed a collection view inline in another page | Should |
| COL-8 | Column summaries (count, sum, min/max, % checked) | Could |
| COL-9 | Calendar and gallery views | Could (post-1.0) |
| COL-10 | Relations (property holding `[[page]]` links) and rollups | Post-1.0 |
| COL-11 | Formulas | Won't (v1) |
| COL-12 | CSV import into a collection (with a preview, and updating matching rows) and CSV export of a view | Should |

Performance: table view of 5,000 rows with filter and sort should render in under 300 ms (server-side filter/sort, virtualized rows).

### 5.4 History and safety

| ID | Requirement | Priority |
|---|---|---|
| HIS-1 | Page revision history with diff view and restore | Must |
| HIS-2 | Trash with restore; permanent purge after an admin-configurable number of days (0 = never) | Must |
| HIS-4 | Admin-configurable retention for every hard-delete (revisions, sessions, jobs, page views, other deleted records) with a summary of the last purge | Must |
| HIS-3 | Soft edit lock / "X is editing" presence indicator | Should (BookStack #395, 119) |

### 5.5 Users, permissions, sharing

| ID | Requirement | Priority | Evidence |
|---|---|---|---|
| AUTH-1 | Local accounts (email/username + password); first-run admin setup wizard; change own password | Must | Outline #1881 (341) [R] |
| AUTH-2 | **Google login, built as generic OIDC** (so authentik, Authelia, Keycloak, Pocket ID also work), in core | **v1.4** | Owner decision; Docmost #22 gated in EE [R][S] |
| AUTH-3 | Trusted reverse-proxy header auth (opt-in, CIDR-restricted) | Post-1.0 | Homelab forward-auth [S] |
| AUTH-4 | Signup mode setting: invite-only (default), open, disabled; invite links | Must | [J] |
| AUTH-5 | Personal API tokens | Post-1.0 | [J] |
| AUTH-7 | Personal **access tokens** for connected tools: named, expiring, limited to chosen spaces, read only by default | **v1.3** | Owner decision |
| MCP-1 | **MCP server**: connected tools search, read, create and edit pages and rows as their user allows | **v1.3** | Owner decision |
| AUTH-6 | Admin password reset (UI and CLI); no SMTP required | Must | Homelab simplicity |
| PERM-1 | Space roles: Owner, Editor, Viewer; space visibility (private/members/all users) | Must | [J] |
| PERM-2 | Page-level permission overrides | Could | Outline #11760 |
| SHR-1 | Publish a page and its subpages as a read-only link | Must | Outline #1160, Docmost #203 [R] |
| SHR-2 | ~~Publish a whole space~~ Dropped (Q-021): publish a top-level page instead | — | Docmost #23 (81), #1090 [R] |
| SHR-3 | Published-link password and expiry; unpublish | Should | Docmost #1098 [R] |
| SHR-4 | Groups | Could | |

### 5.6 Import and export

| ID | Requirement | Priority | Evidence |
|---|---|---|---|
| EXP-1 | Export page / subtree / space / whole workspace as ZIP of `.md` + attachments with relative links and YAML front-matter | Must | AppFlowy #3334 [R]; Notion lock-in [S] |
| EXP-2 | Export page as HTML (self-contained) | Must | |
| EXP-3 | Print-friendly view (browser Print to PDF) | Must | |
| EXP-4 | PDF export of a page via optional Pandoc + Typst sidecar (DOCX after v1.0) | Should | User request (open formats) |
| IMP-1 | Import Markdown folder / Thicket export ZIP (lossless round trip) | Must | |
| IMP-2 | Import Obsidian vault (wiki-links, embeds, attachments, front-matter) | Should | Obsidian dominance [S] |
| IMP-3 | Import Notion Markdown & CSV export (strip IDs, rewrite links, **database CSVs → Collections** with inferred property types). After v1.0 (Q-034) | Should | AppFlowy #20 (73) [R]; 2 Reddit threads |
| IMP-4 | Import from Outline/BookStack/Confluence | Could | Confluence import is paid in Docmost |

### 5.7 Attachments

| ID | Requirement | Priority |
|---|---|---|
| ATT-1 | Paste/drag images and files; stored on a local volume | Must |
| ATT-2 | S3-compatible storage driver (Garage/MinIO/SeaweedFS) | Could |
| ATT-3 | Orphan attachment cleanup | Should |

### 5.8 Operations

| ID | Requirement | Priority |
|---|---|---|
Guiding benchmark: **as easy to stand up, upgrade and move as Sonarr/Radarr** (details in `engineering-standards.md` §6).

| ID | Requirement | Priority |
|---|---|---|
| OPS-1 | Single `compose.yaml` with three services (web, api, postgres), two bind-mounted data folders, one required variable (`POSTGRES_PASSWORD`) | Must |
| OPS-2 | Multi-arch images (amd64, arm64) on GHCR, tags `latest` / major / minor / patch | Must |
| OPS-3 | Database migrates automatically on api startup; upgrade = pull + restart; rollback within a major = previous tag | Must |
| OPS-4 | Health/readiness endpoints; structured JSON logs | Must |
| OPS-5 | Application settings managed in the UI (not env files); secrets generated on first start | Must |
| OPS-6 | Built-in scheduled backups (DB + attachments) with download and restore from UI and CLI | Must |
| OPS-7 | `PUID` / `PGID` / `TZ` support; non-root | Must (Docmost #1264) |
| OPS-8 | System pages: status, tasks, logs, health, update-available notice (opt-out, no telemetry) | Should |
| OPS-9 | Scheduled Markdown export to a folder (human-readable backup) | Should |
| OPS-10 | Works behind reverse proxy at a sub-path | Should |
| OPS-11 | Unraid template, Portainer stack | Should |
| OPS-12 | Prometheus metrics endpoint | Could |

### 5.9 UX principles

- Content first: no banners, upsells, onboarding carousels, or AI buttons.
- Keyboard-first: every core action reachable from the keyboard; Cmd-K everywhere.
- Light and dark themes; respects `prefers-color-scheme`.
- Responsive down to phone width for reading and light editing.
- Accessible: WCAG 2.1 AA target for non-editor UI.

## 6. Non-functional requirements

| Area | Target |
|---|---|
| Footprint | api + web idle RAM < 100 MB combined (excluding Postgres); total stack runs on 1 GB RAM Pi |
| Performance | Page open p95 < 200 ms (LAN, 10k pages); search p95 < 150 ms; editor input latency < 16 ms on a 50-page document, and usable (< 50 ms) on a 500 KB page; collection table of 5,000 rows filtered and sorted < 300 ms. Slow large pages and databases are a top Notion complaint (G2: 689 "slow performance" mentions) |
| Scale | Comfortable to 100k pages / 100 users on a single node |
| Data integrity | Markdown round-trip golden tests: 0 diffs on the supported syntax corpus |
| Security | argon2id passwords; HttpOnly/SameSite cookies; CSRF protection; rate-limited login; sanitized HTML rendering; share tokens ≥128-bit |
| Upgrades | Forward-only DB migrations applied automatically; no manual steps for minor versions |
| Licensing | MIT; dependencies limited to permissive licenses (ADR-0012) |

## 7. Success metrics (for an OSS project)

- Time from `git clone` / compose download to first page: < 5 minutes.
- GitHub: 1k stars within 6 months of 1.0; listed on awesome-selfhosted and selfh.st.
- Appears in the selfh.st annual survey note-taking category within 1–2 years.
- Issue signal: top-requested items are features, not deploy/auth problems.
- Opt-in, anonymous, off-by-default telemetry **not** planned; use GitHub/discussion signals instead.

## 8. Release scope

- **v0.x (alpha/beta):** Must items for ORG, ED, LNK/SRC, COL, HIS, AUTH-1/4/6, PERM-1, SHR-1, EXP-1/2/3, IMP-1, ATT-1, OPS-1–5, OPS-7.
- **v1.0:** all Must + most Should (the board view moved to v1.6; Notion import moved to after v1.0, Q-034).
- **Post-1.0:** Google/OIDC login first (AUTH-2), then header auth and API tokens; Could items, collection relations/rollups and calendar/gallery views, real-time collaboration, comments/mentions/notifications, PWA offline reading, optional Git mirror of the Markdown.

## 9. Decisions and open questions

**Decided** (see `docs/adr/`):
1. **License: MIT** (ADR-0012). Chosen as the most open-source-friendly option for reuse in other projects, with no open-core.
2. **Editor:** Milkdown/Crepe behind an adapter, confirmed or replaced by TipTap in the M0 spike (ADR-0004).
3. **Collections:** rows are child pages only (Notion-style) in v1.0; query-based views are post-1.0. **Board view** (M5-T07) did not ship in v1.0; it is planned for v1.6.
4. **Markdown mirror to disk:** post-1.0. v1.0 offers the scheduled Markdown ZIP export (OPS-9) instead.
5. **Comments:** post-1.0, to keep focus on core functionality.
6. **SSO:** Google via generic OIDC in v1.4, after the interaction and look releases (ADR-0011).
7. **Retention:** every hard-delete window is admin-configurable (ADR-0010).

**Open (owner):**
1. Project name, domain and trademark checks for "Thicket". (GitHub owner decided: `flungster`; repo `github.com/flungster/thicket`; images `ghcr.io/flungster/…`.)
