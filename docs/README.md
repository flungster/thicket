# Thicket documentation

These are the working documents used to build Thicket. To install or use it, read the [user guide](user/). **Agents start at `/AGENTS.md`.**

## For implementation (binding)

| Document | Contents |
|---|---|
| [../AGENTS.md](../AGENTS.md) | Rules, workflow, commit format, defaults and escalation for AI coding agents |
| [implementation-plan.md](implementation-plan.md) | Every task (M0–V1.2) with reads, deliverables and acceptance criteria |
| [engineering-standards.md](engineering-standards.md) | DB columns and soft delete, reference tables, non-destructive migrations, libraries, code style, *arr-style deployment |
| [specs/database.md](specs/database.md) | Exact tables, indexes, migration order, query rules, retention purge |
| [specs/api.md](specs/api.md) | API conventions, errors, auth, every endpoint by milestone |
| [specs/markdown.md](specs/markdown.md) | Markdown dialect, front-matter, attachments, rendering, export/import layout |
| [specs/collections.md](specs/collections.md) | Collection schema, view JSON, query compiler rules, CSV |
| [specs/frontend.md](specs/frontend.md) | Web app structure, routes, layout, tokens, shortcuts, editor adapter |
| [specs/mcp.md](specs/mcp.md) | MCP server and access tokens (v1.3) |
| [specs/configuration.md](specs/configuration.md) | Environment variables and UI settings (including retention) |
| [adr/](adr/README.md) | Architecture decision records 0001–0014 |
| [design/v1.2/README.md](design/v1.2/README.md) | The agreed v1.2 look: decisions, mockup and screenshots |
| [handoff-v1.2.md](handoff-v1.2.md) | How to run the v1.2 tasks |
| [handoff-v1.3.md](handoff-v1.3.md) | The prompt that runs the v1.3 tasks |
| [ai-workflow.md](ai-workflow.md) | Roles and models (local implementer and fixer, Claude specs and review), provenance trailers, review gates |

## Product and background

| Document | Contents |
|---|---|
| [prd.md](prd.md) | Product requirements, priorities, decisions |
| [roadmap.md](roadmap.md) | Milestones, exit criteria, backlog, risks |
| [architecture.md](architecture.md) | Architecture overview (specs win on detail) |
| [research-findings.md](research-findings.md) | Usage data, community sentiment, competitors, technical research |

## Created during development
`questions.md` (escalations), `reviews/` (review records), `spikes/`, `perf.md`, `security-checklist.md`, `user/` (end-user docs).
