# Thicket — AI Development Workflow and Provenance

_Status: v1.0 · 2026-12-20_

Thicket is an AI-driven open-source project. Code is written mostly by a local model and reviewed by a frontier model, under the owner's direction. This document defines who does what, how every change records which model produced it, and how reviews happen.

## 1. Roles

| Role | Who | Responsibilities |
|---|---|---|
| **Owner** | Project maintainer (human) | Runs sessions, answers `docs/questions.md`, approves review results, tags releases, final say on scope |
| **Implementer** | The owner's local model alias **`more-brain`** (OpenCode `omlx/more-brain`, served by oMLX), which points to the latest local Qwen. As of 2026-12-20 that is **`lmstudio-community/Qwen4-35B-A3B-MLX-6bit`**: Qwen4-35B-A3B, 6-bit MLX quantization, 1M-token context. | Executes tasks from `docs/implementation-plan.md` one at a time, following `AGENTS.md` |
| **Reviewer** | **Claude Opus 5.5** (`anthropic/claude-opus-5-5`) | Reviews each milestone (and flagged risky tasks), answers escalated questions, refines the next milestone's task list when needed |
| **Planner** | Claude Opus 5.5 (this planning phase) | Wrote the specs, standards, ADRs and plan |

Cost model: the implementer does all routine work locally (free per token). The reviewer is used at fixed gates and for escalations only, and reviews **diffs plus the relevant spec section**, never the whole repo.

## 2. Running the implementer well

- **One task per session.** Start a fresh session for each task ID so context stays small and focused.
- **Context budget:** each task is designed to need ≤ ~40k tokens of reading (AGENTS.md + task + listed spec sections + touched files). Qwen4's 1M native context is not needed; local quantized setups commonly run 64k–128k, which is ample.
- **Reasoning effort:** use `high` for tasks marked **[complex]** in the plan, otherwise the default.
- **Session opener prompt** (paste as the first message):
  ```
  Read AGENTS.md, then do task <ID> from docs/implementation-plan.md.
  Read only the files listed under that task's "Reads". Start with a short plan.
  ```
- **When the implementer gets stuck** (fails `make check` three times or hits an escalation trigger in AGENTS.md §7), it writes to `docs/questions.md` and stops. The owner answers or forwards the question to the reviewer.

## 3. Provenance: recording the model for every change

### 3.1 Commit trailers

```
Task: M2-T06
AI-Model: lmstudio-community/Qwen4-35B-A3B-MLX-6bit
AI-Model-Alias: more-brain
AI-Tool: opencode
```

Only `Task` is mandatory on every commit. The AI-provenance trailers are **optional and not enforced**: a harness cannot reliably know the actual model that produced a change, so they are filled best-effort from local git config (§3.1a) and may be missing or approximate. When written by hand:

- `AI-Model` names the model(s) believed to have produced the change, as `publisher/model`:
  - For local models, use the exact Hugging Face repository ID of the weights being served, including the quantization (e.g. `lmstudio-community/Qwen4-35B-A3B-MLX-6bit`).
  - For hosted models, use the provider's ID (e.g. `anthropic/claude-opus-5-5`).
  - Repeat the trailer if several models contributed. Use `none` for purely human commits.
- `AI-Model-Alias` records the local alias used to run it (`more-brain`). An alias is never a correct `AI-Model` value, because it moves when the owner upgrades Qwen and history would then be wrong.
- Optionally append the runtime in parentheses: `AI-Model: lmstudio-community/Qwen4-35B-A3B-MLX-6bit (oMLX)`.
- Review-fix commits add `AI-Reviewed-By:` and `Review:` (see §4).
- These are standard Git trailers, so they survive rebases and appear in `git log --format='%(trailers)'`.

### 3.1a Resolving the alias automatically

The implementer model cannot know what `more-brain` currently points to, so the commit hooks fill this in from local, per-machine git config instead of trusting the model:

```sh
git config thicket.ai.alias  "more-brain"
git config thicket.ai.model  "lmstudio-community/Qwen4-35B-A3B-MLX-6bit"
git config thicket.ai.tool   "opencode"
```

- `.githooks/prepare-commit-msg` adds `AI-Model`, `AI-Model-Alias` and `AI-Tool` from that config when the message lacks them. If the message says `AI-Model: more-brain` (or any value equal to `thicket.ai.alias`), the hook replaces it with the configured model and adds the alias trailer.
- **When you repoint `more-brain` to a newer Qwen, update `thicket.ai.model` at the same time.** That single command keeps provenance correct from then on.
- For reviewer sessions or human commits, override per commit by writing the trailers explicitly; the hook leaves explicit values that aren't the alias untouched.

### 3.2 Enforcement

1. **Local hooks** (installed with `make hooks`, which sets `core.hooksPath`; built in task M0-T01):
   - `.githooks/prepare-commit-msg` fills trailers per §3.1a when configured.
   - `.githooks/commit-msg` rejects commits missing the `Task` trailer. AI-provenance trailers are optional and never rejected.
2. **CI:** on every push to `main`, a job validates that every commit in the push range carries a `Task` trailer.
3. **Report:** `scripts/ai-provenance-report.sh [range]` prints a table of commits by model (with alias) and task, and totals (commits, lines changed per model). It is run for each release and pasted into the release notes.

### 3.3 Direct commits now, PRs later

- **Now (solo owner):** commits go directly to `main`. No PRs are required. Milestone completion is marked with a git tag (`m1-done`, …) and a review record (§4).
- **Later (outside contributors):** PRs become required. The PR template asks for the model(s) used, and squash-merge messages must keep the trailers. CI enforces the same trailer rules on the squash commit. Branch protection is turned on at that point.

### 3.4 Planning-phase commit

The documents written during planning should be committed with:
```
docs: add research, PRD, architecture, standards, specs and plan

Task: none
AI-Model: anthropic/claude-opus-5-5
AI-Tool: opencode
```

The planning commit (`9f1ccbd`) and the ADR "Deciders" lines write the reviewer as `anthropic/claude-opus-5.5`. That is the same model; `anthropic/claude-opus-5-5` is the provider's actual ID and is used from R0 on.

## 4. Review process (reviewer model)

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
3. Findings get IDs (`R2-F01` …). BLOCKERs and SHOULDs become fix tasks for the implementer. Each fix commit carries:
   ```
   Task: R2-F01
   Review: R2-F01
   AI-Model: lmstudio-community/Qwen4-35B-A3B-MLX-6bit
   AI-Model-Alias: more-brain
   AI-Tool: opencode
   AI-Reviewed-By: anthropic/claude-opus-5-5
   ```
4. When all BLOCKERs are fixed (the reviewer re-checks just those commits), the owner tags `m<n>-done`.

### 4.3 Review record template (`docs/reviews/R<n>.md`)

```markdown
# R<n> — Milestone M<n> review
- Range: <from-tag>..<commit>
- Reviewer: anthropic/claude-opus-5-5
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
- Answer (owner | anthropic/claude-opus-5-5, date): ...
- Follow-up: spec updated in <file>#<section> / no change
```

When an answer changes a spec, the spec is updated in the same commit as the answer, so the implementer never has to reconcile chat history with documents.

## 6. Keeping the plan alive

- At the start of each milestone the owner may ask the reviewer to **refine that milestone's tasks** against what was actually built (one short session, diff of the plan only). This is optional and should be skipped if `docs/questions.md` has no open items for the milestone.
- Specs are the contract. Code that disagrees with a spec is a bug in one of them, and the fix is recorded in `docs/questions.md`.
