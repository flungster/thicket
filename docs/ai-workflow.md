# Thicket — AI Development Workflow and Provenance

_Status: v1.1 · 2027-01-01_

Thicket is an AI-driven open-source project. Code is written mostly by local models, and specified and reviewed by Claude models, under the owner's direction. This document defines who does what, how every change records which model produced it, and how reviews happen.

## 1. Roles

The models and tools named here are the current setup, not a rule. They will
change over time, and the owner chooses them. Coding tools (harnesses) are
currently a mix of Claude Code and OpenCode.

| Role | Who | Responsibilities |
|---|---|---|
| **Owner** | Project maintainer (human) | Runs sessions, answers `docs/questions.md`, approves review results, tags releases, final say on scope |
| **Specification writer and reviewer** | **Claude Sonnet** (`anthropic/claude-sonnet-5-6`) | Writes specs and task lists, reviews code, answers escalated questions |
| **Implementer** | **`lmstudio-community/Qwen4-35B-A3B-MLX-6bit`** (local) | Initial development: executes tasks from `docs/implementation-plan.md` one at a time, following `AGENTS.md` |
| **First-pass fixer** | **`pjain001/arete-27b-8bit-mlx`** (local) | First attempt at fixing review findings and bugs |
| **Final fixer** | **Claude Opus** | Occasional final bug fixes |

The original planning documents and the earlier milestone reviews were done by Claude Opus 5.5; ADRs and review records name who did each.

Cost model: the local models do the routine work (free per token). Claude is used for specs, reviews, escalations and the occasional hard fix, and reviews **diffs plus the relevant spec section**, never the whole repo.

### 1.1 Skills

Skills are reusable instructions that a coding tool loads for a particular kind
of work. They are installed on the owner's machine, not kept in this repository.

| Skill | Used for |
|---|---|
| `grill-with-docs` | Before specifying: questions the owner until the open decisions are settled (using `grilling`), recording terms in `GLOSSARY.md` and decisions in ADRs (using `domain-modeling`) |
| `implement-spec` | Turning a written spec and its tasks into code |
| `code-review` | Reviews, on two axes: the repo's standards, and the spec (§4) |
| `ui-ux-pro-max` | Interface and visual design |

## 2. Running the implementer well

- **One task per session.** Start a fresh session for each task ID so context stays small and focused.
- **Context budget:** each task is designed to need ≤ ~40k tokens of reading (AGENTS.md + task + listed spec sections + touched files). The implementer's 1M native context is not needed; local quantized setups commonly run 64k–128k, which is ample.
- **Reasoning effort:** use `high` for tasks marked **[complex]** in the plan, otherwise the default.
- **Session opener prompt** (paste as the first message):
  ```
  Read AGENTS.md, then do task <ID> from docs/implementation-plan.md.
  Read only the files listed under that task's "Reads". Start with a short plan.
  ```
- **When the implementer gets stuck** (fails `make check` three times or hits an escalation trigger in AGENTS.md §7), it writes to `docs/questions.md` and stops. The owner answers or forwards the question to the reviewer.

## 3. Provenance: what commits record

### 3.1 Commit trailers

```
Task: M2-T06
AI-Tool: opencode
```

Only `Task` is mandatory on every commit (`none` for chores). **Do not record which
model wrote a change**: no `AI-Model` and no `AI-Model-Alias` trailer, and do not
fill either from git config. A harness cannot reliably know which model produced a
change, so those trailers were always guesses; leaving them out is more honest than
keeping an approximate value in the history.

- `AI-Tool` still names the harness (`opencode`, …) when you know it.
- Review-fix commits add `AI-Reviewed-By:` and `Review:` (see §4). That records who
  reviewed, not who wrote; keep it.
- These are standard Git trailers, so they survive rebases and appear in `git log --format='%(trailers)'`.

### 3.1a Nothing to resolve automatically

There is no `thicket.ai.model` or `thicket.ai.alias` config to keep in sync any
more; `.githooks/prepare-commit-msg` adds only `AI-Tool` from `thicket.ai.tool`.
If you find an older commit that carries `AI-Model`, leave it — history is never
rewritten to strip trailers that are already there.

### 3.2 Enforcement

1. **Local hooks** (installed with `make hooks`, which sets `core.hooksPath`; built in task M0-T01):
   - `.githooks/prepare-commit-msg` fills `AI-Tool` only. It no longer adds or replaces `AI-Model` / `AI-Model-Alias`.
   - `.githooks/commit-msg` rejects commits missing the `Task` trailer. Nothing else is enforced.
2. **CI:** on every push to `main`, a job validates that every commit in the push range carries a `Task` trailer.
3. **Report:** `scripts/ai-provenance-report.sh [range]` prints a table of commits by task, with totals per task (commits, files changed, lines added and deleted). It no longer groups by model.

### 3.3 Direct commits now, PRs later

- **Now (solo owner):** commits go directly to `main`. No PRs are required. Milestone completion is marked with a git tag (`m1-done`, …) and a review record (§4).
- **Later (outside contributors):** PRs become required. Squash-merge messages must keep the `Task` trailer. CI enforces the same trailer rules on the squash commit. Branch protection is turned on at that point.

### 3.4 Planning-phase commit

The documents written during planning should be committed with:
```
docs: add research, PRD, architecture, standards, specs and plan

Task: none
AI-Tool: opencode
```

The planning commit (`9f1ccbd`) and the ADR "Deciders" lines name `anthropic/claude-opus-5.5`, which is the same model as the provider's actual ID `anthropic/claude-opus-5-5`. Those are decisions about who reviewed, not about who wrote a commit, so they stay.

## 4. Review process (reviewer model)

**Review with a different model from the one that wrote the code.** A model tends
to miss the same things when checking its own work. This applies to fixes too: if
the reviewer writes a fix, a different model re-checks it. Which models fill the
roles can change; the table in §1 shows the current setup. Commits do not
record the author's model (§3.1), so the owner picks the reviewer when starting
the session. Review records name the reviewer.

### 4.1 When

| Gate | Trigger | Scope |
|---|---|---|
| **Milestone review `R<n>`** | All tasks of milestone M<n> ticked | `git diff m<n-1>-done..HEAD` + the milestone's spec sections |
| **Task review** | Tasks marked **[review]** in the plan (security-sensitive or tricky: auth, sharing, query compiler, migrations runner, backup/restore) | That task's commits |
| **Escalation** | An open entry in `docs/questions.md` | The question only |

### 4.2 How

1. Owner starts a reviewer session at the repo root and invokes the `code-review` skill (or the prompt below) against the fixed point (`m<n-1>-done` tag).
2. Reviewer prompt:
   ```
   Review changes since <tag> for milestone M<n>.
   Check against: docs/engineering-standards.md, AGENTS.md, and the spec sections listed in
   docs/implementation-plan.md for M<n>. Classify findings as BLOCKER / SHOULD / NIT with file:line.
   Pay special attention to: migration safety (additive only), soft-delete filters,
   ref-table usage, authz on every endpoint, input validation, and test coverage.
   Write the result to docs/reviews/R<n>.md using the template there.
   ```
3. Findings get IDs (`R2-F01` …). BLOCKERs and SHOULDs become fix tasks: the first-pass fixer tries them, and Claude Opus takes what is left. Each fix commit carries:
   ```
   Task: R2-F01
   Review: R2-F01
   AI-Tool: opencode
   AI-Reviewed-By: anthropic/claude-sonnet-5-6
   ```
4. When all BLOCKERs are fixed (the reviewer re-checks just those commits), the owner tags `m<n>-done`.

### 4.3 Review record template (`docs/reviews/R<n>.md`)

```markdown
# R<n> — Milestone M<n> review
- Range: <from-tag>..<commit>
- Reviewer: anthropic/claude-sonnet-5-6
- Date: YYYY-MM-DD
- Verdict: PASS | PASS WITH FIXES | FAIL

| ID | Severity | File:line | Finding | Status |
|---|---|---|---|---|
| R<n>-F01 | BLOCKER | apps/api/... | ... | open / fixed in <sha> |
```

## 5. Questions queue (`docs/questions.md`)

Each entry:

```markdown
## Q-007 (M3-T04) Revision coalescing when title-only changes
- Asked by: lmstudio-community/Qwen4-35B-A3B-MLX-6bit, 2027-02-03
- Question: ...
- Options: A) ... B) ...
- Recommendation: A because ...
- Answer (owner | anthropic/claude-sonnet-5-6, date): ...
- Follow-up: spec updated in <file>#<section> / no change
```

When an answer changes a spec, the spec is updated in the same commit as the answer, so the implementer never has to reconcile chat history with documents.

## 6. Keeping the plan alive

- At the start of each milestone the owner may ask the reviewer to **refine that milestone's tasks** against what was actually built (one short session, diff of the plan only). This is optional and should be skipped if `docs/questions.md` has no open items for the milestone.
- Specs are the contract. Code that disagrees with a spec is a bug in one of them, and the fix is recorded in `docs/questions.md`.

## 7. Upgrade fixtures and the upgrade path

Every release that changes the schema must stay upgradeable from the previous release (S§3.1, S§3.5). Two committed fixtures and two CI jobs make that testable:

- `db/fixtures/v0.5.0.sql.gz`, `db/fixtures/v0.6.0.sql.gz` — the dump of each release running on an empty database, seeded through its own HTTP API with invented data only.
- **Adding a fixture after tagging a release:** the owner tags, then anyone runs `make fixture TAG=vX.Y.0` and commits the new `db/fixtures/vX.Y.0.sql.gz`. The script builds that tag's api in a git worktree, seeds it on a throwaway Postgres 18 and dumps from the container's own `pg_dump`. If a seed step stops working at an old tag (an endpoint changed), fix the script so it still seeds every feature the fixture promises — the fixtures must stay comparable.
- **`make upgrade-check`** (CI job *Upgrade path*): restores every fixture, migrates to HEAD's `db/migrations` and checks the seeded data survived (`apps/api/internal/upgrade`). A migration that breaks an old database fails here.
- **`make n1-check`** (CI job *N-1 tests*): runs the newest non-prerelease tag's integration tests with HEAD's `db/migrations` copied over its own — the rollback direction: the previous image against the new schema.

Both need Docker. Fixtures are plain `pg_dump` output, restored with the container's own `psql`, so a fixture never depends on the runner's tools.
