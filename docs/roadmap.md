# Thicket — Roadmap and Milestones

_Status: v1.0 · 2026-12-20._
- _The task-level breakdown (IDs, files, acceptance criteria) is in `implementation-plan.md`._
- _The development process (local implementer, frontier reviewer, provenance) is in `ai-workflow.md`._

## Overview

| Milestone | Theme | Release | Review gate | Est.* |
|---|---|---|---|---|
| M0 | Foundations, provenance tooling, editor spike | — | R0 | 3–4 wks |
| M1 | Core notes (single user) | v0.1 alpha | R1 | 5–6 wks |
| M2 | Linking & search | v0.2 | R2 | 3–4 wks |
| M3 | Editor polish, properties, history, trash, retention | v0.3 | R3 | 4 wks |
| M4 | Multi-user & sharing | v0.4 beta | R5 (security) | 4–5 wks |
| M5 | Collections (lightweight databases) | v0.5 | R6 | 5 wks |
| M6 | Import / export | v0.6 | R7 | 4 wks |
| M7 | Hardening, backups, system pages, launch | **v1.0** | R8 | 3–4 wks |
| V1.1 | Interactions: context and block menus, selection toolbar, links, code, tables, duplicate, undo | v1.1 | R9 | — |
| V1.2 | Look: visual pass, layout cleanup, search filters, tag management | v1.2 | R10 | — |
| **Next** | **MCP server: let AI tools (harnesses) connect to Thicket** | to be decided | — | — |
| V1.3 | SSO: Google via generic OIDC | v1.3 | R11 | 2–3 wks |
| Later 1.x | v1.4 move in and capture, v1.5 finish collections (including the board view), v1.6 households and small groups; then the backlog below | v1.x | per release | ongoing |

\*Calendar estimates assume the owner runs implementer sessions part-time. Treat them as relative sizing, not commitments.

Sequencing rationale:
- **Core first** (owner priority): M1–M3 make single-user note-taking solid before anything multi-user.
- **M4 before M5** so a usable beta reaches homelabbers early.
- **Interactions and look first (v1.1, v1.2):** 1.0 has the features but does not feel finished (`specs/polish.md`). SSO moves to v1.3; its schema is purely additive.

## Milestone goals and exit criteria

### M0 — Foundations & editor spike
- **Goal:** a production-shaped empty skeleton: repo, provenance hooks, Makefile, baseline migrations, refgen, lints, API and web skeletons, images, compose and CI. Plus the editor decision.
- **Exit:**
  - `docker compose up` with only `POSTGRES_PASSWORD` serves the app shell on amd64 and arm64.
  - CI enforces trailers, schema drift, migration lint and licenses.
  - The editor spike report is accepted (ADR-0004).

### M1 — Core notes (v0.1 alpha)
- **Goal:** one user can set up Thicket and take real notes daily.
  - setup wizard and login;
  - spaces;
  - page tree with drag-and-drop;
  - editor with tables;
  - autosave with conflict handling;
  - attachments;
  - recent pages.
- **Exit:** the owner dogfoods it; the corpus round-trip is 100%; e2e smoke passes in CI.

### M2 — Linking & search (v0.2)
- **Goal:** `[[` linking with backlinks and rename-safe links; full-text search; ⌘K quick switcher; tags; favorites; job queue and scheduler.
- **Exit:** search p95 < 150 ms and suggest < 50 ms at 10k pages.

### M3 — Editor polish, properties, history, trash (v0.3)
- **Goal:**
  - callouts, toggles and table tools;
  - raw source mode;
  - properties panel;
  - revision history with diff and restore;
  - trash;
  - **configurable retention purges**;
  - presence;
  - mobile layout.
- **Exit:** a 500 KB page stays responsive; purge tests pass for every retention setting.

### M4 — Multi-user & sharing (v0.4 beta)
- **Goal:**
  - user admin, invites and signup modes;
  - space membership and roles, with an endpoint × role authorization matrix test;
  - publishing a page and its subpages, with copy link and optional password and expiry;
  - server-rendered published pages;
  - security hardening.
- **Assumes** a home or local network. Exposing Thicket to the public internet is not supported before a later 1.x release.
- **Exit:** R5 security review passes; beta is announced.

### M5 — Collections (v0.5)
- **Goal:**
  - Notion-style databases: typed properties in front-matter;
  - table and board views with filter, sort and group;
  - embedded views;
  - CSV import (can update matching rows) and export.
- **Order:** the board view is built last, so it can slip to v1.1 without holding up the release (Q-029).
- **Exit:** 5k-row query p95 < 300 ms; schema and views round-trip through Markdown export.

### M6 — Import / export (v0.6)
- **Goal:**
  - Markdown ZIP and HTML export;
  - Pandoc/Typst sidecar for PDF (built last, so it can slip to v1.1);
  - importers for Thicket ZIP (lossless), Markdown and Obsidian;
  - scheduled Markdown export.
- **Exit:** export → import → export round-trip is identical, apart from IDs and timestamps.

### M7 — Hardening & launch (v1.0)
- **Goal:**
  - built-in backups with UI and CLI restore, taken automatically before upgrades and restores;
  - System pages and update notice;
  - all settings in the UI;
  - the first contract migration;
  - upgrade-with-data and N-1 CI;
  - 100k-page performance pass;
  - accessibility;
  - user docs, Unraid and Portainer templates.
- **Order:** fix R7-F35/F36 and release `v0.6.0`, build M7, tag `v1.0.0-rc.1`, run R8 and the owner walkthrough on it, then tag `v1.0.0` (Q-037). No Docker Hub images.
- **Exit:** the owner completes a fresh-machine install, upgrade, backup, restore and move to a new host using only the docs; `v1.0.0` is tagged.

### V1.1 — Interactions
- **Goal:** stories 1–24 of `specs/polish.md`, after a clickable prototype (deleted after v1.2).
- **Exit:** every menu works by mouse, keyboard and touch.

### V1.2 — Look
- **Goal:** stories 25–34 of `specs/polish.md`.
- **Exit:** the app matches the approved prototype.

### Next — MCP server (top priority)
Decided by the owner on 2027-01-01: this comes before anything else, including V1.3. Not specified or started.

- **Goal:** AI coding tools and assistants can connect to a Thicket installation through the Model Context Protocol and work with its pages, as the signed-in user allows.
- **To settle before writing the spec:**
  - what a connected tool may do: read and search only, or also create and edit;
  - how it signs in. Personal API tokens (PRD AUTH-5, backlog item 1) do not exist yet and are probably needed first;
  - that it can see only what its user can see, and whether it is off until an admin turns it on;
  - how it connects (transport), given that Thicket is for a home network and serves plain HTTP by default;
  - any new dependency, which needs approval (`engineering-standards.md` §4.2);
  - how it fits the "no AI features" statements in the PRD, `AGENTS.md` and the README. The server adds no AI to Thicket, but it lets AI tools read notes.
- **Release number:** to be decided, including whether SSO stays v1.3.

### V1.3 — SSO
- **Goal:**
  - Google login built as generic OIDC (so Authentik, Authelia, Keycloak and Pocket ID also work);
  - account linking by verified email;
  - provider settings UI;
  - option to disable password login.
- **Exit:** linking paths are tested against a mock IdP; the recipes are documented.

## Post-1.0 backlog (ordered by evidence)

Items now planned in v1.1 and v1.2 (`specs/polish.md`): tooltips, the default page icon, the properties panel. The board view is planned for v1.5.

1. Trusted reverse-proxy header auth; personal API tokens.
2. Collection relations and rollups; calendar and gallery views (relations are the "power-user line"; Docmost charges for them).
3. Comments (inline + page): Outline #457, BookStack #1265.
4. @mentions + notifications (in-app, email, webhook/ntfy/Gotify): BookStack #560 (144).
5. PWA offline reading cache, then offline edits (Notion's #1 request; a top G2 complaint).
6. Optional real-time collaboration service (Hocuspocus/Yjs): BookStack #395 (119); rarely cited on Reddit.
7. Query-based views (Obsidian Bases-style).
8. Read-only Markdown mirror to disk / Git push.
9. Templates; page-level permissions, including sharing a page with particular people by email; groups.
10. Webhooks; Mermaid/KaTeX rendering; S3 storage driver; Prometheus metrics; optional search engine backend.
11. Additional importers (Outline, BookStack, Confluence).
12. Apple and Facebook login (passwordless accounts, like Google in v1.3).
13. Hardening for exposure to the public internet.
14. A better design for embeds than the fixed limits (Q-028), for example caching rendered content across requests to save database lookups and rendering. It must handle invalidation on edit and rename, respect what each share may show, and still bound page size.
15. Collections follow-ups (Q-029): read-only tables on published pages; backlinks and rename handling for page link properties (with relations, item 2); possibly status groups, private views, and rows in the sidebar loaded a page at a time.
16. Consider separate tags per space. Tags are shared across all spaces today; a "this space only" filter may be enough.
17. UI polish pass (owner walkthrough, 2026-12-29): modal spacing issues; the move dialog's page-suggest search box appears to overlap something (`features/tree/move-dialog.tsx`), and whether a search-suggest box is the right interaction for moving a page at all needs design/UX thought before fixing.
18. Days-based backup retention (owner, 2026-12-29): a `backup.max_age_days` setting (0 = off) so the daily job deletes any backup older than N days, including manual ones. Today pruning is count-based (keep N scheduled, 3+3 pre-upgrade/pre-restore; manual never pruned), so manual backups are the unbounded disk-growth path. Needs an API§2.11 and CFG§2 spec change; deferred past 1.0 by owner decision. Meanwhile `docs/user/backups.md` could grow a warning that manual backups are never deleted.
17. Self-service password reset ("Forgot password?" on the sign-in page) with a one-time link by email. Optional, because it needs an SMTP server; share the email setup with notifications (item 4). Until then an admin resets passwords in the UI or with `thicket-api user reset-password`.
18. Tooltips on every icon button, on hover and on keyboard focus, saying what it does. Most have only a screen-reader label today; `components/ui/tooltip.tsx` exists but nothing uses it.
19. A new default page icon. Pages without an icon show the 📄 emoji, which looks like a broken image. Use a drawn icon in the theme's colors, the same wherever a page is listed, with a different one for collections.
20. Move page properties out of the page header. Today every page shows the panel under its title, even when it is empty. Open it instead from "Properties" in the right-click menu of a page or collection in the sidebar (with the context menus planned for Later 1.x), and from a menu on the page itself, because touch screens have no right-click. To decide: whether collection rows keep their properties in view, since those are the collection's columns, and where tags go. Changes PRD ORG-7.
21. Export a set of selected pages to PDF, chosen in the sidebar tree or a collection table. Builds on the PDF export of M6 (M6-T03, PRD EXP-4), which covers a single page. To decide: one combined PDF, with links between the chosen pages kept working, or a ZIP with one PDF per page; and whether the same selection should also work for the other export formats.
22. Notion importer (M6-T06, PRD IMP-3; databases → Collections). Moved out of v1.0 until there is a real Notion export to test against (Q-034).
23. DOCX export through the PDF sidecar (Q-034). ODT and EPUB are not planned for now.
24. Test suite cleanup: remove tests that guard nothing that ships and the duplicate role matrix, and tighten two weak tests. The candidates, and what to do before removing each, are in `reviews/test-cleanup.md`. Deferred past 1.0 by owner decision (2026-12-29).

## Risks

| Risk | Mitigation |
|---|---|
| Local implementer model makes architectural or security mistakes | Decisions pre-made in specs/ADRs; AGENTS.md defaults and escalation rules; small tasks; [review] flags on risky tasks; milestone gates with the frontier reviewer |
| Markdown round-trip fidelity in a WYSIWYG editor | M0 decision gate; golden corpus in CI; raw source mode escape hatch |
| Milkdown single-maintainer bus factor | Editor adapter package; TipTap fallback; consider sponsoring upstream |
| Collections scope creep | v1.0 limited to typed properties + table/board; relations post-1.0; formulas out |
| Collection query performance on jsonb | Server-side filter/sort, GIN index, expression indexes when profiling shows need, virtualized grid |
| A migration breaks existing installs or rollback | Additive-only policy, migration lint, upgrade-with-data and N-1 tests |
| Soft delete everywhere causes bloat or leaks deleted rows | Partial indexes, configurable retention purges, query lint |
| v1.0 lacks SSO | planned for v1.3 |
| Provenance gaps (alias models, forgotten trailers) | Hooks auto-fill from git config; CI rejects missing trailers; alias never accepted as the model value |
| Owner bandwidth | Betas from M4; small dependency surface; ADRs and specs carry context so sessions start cheaply |
