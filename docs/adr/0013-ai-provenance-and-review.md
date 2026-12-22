# ADR-0013: AI-driven development with recorded provenance

- Status: Accepted
- Date: 2026-12-20
- Deciders: Owner, anthropic/claude-opus-5.5 (planning)

## Decision

Code is implemented by a local model (Qwen4-35B-A3B) and reviewed at milestone gates by Claude Opus 5.5. Every commit carries a `Task` trailer, enforced by a commit-msg hook and CI; `AI-Tool` is filled from git config when configured. **Which model wrote a change is not tracked**: there is no `AI-Model` or `AI-Model-Alias` trailer, and nothing fills them (`docs/ai-workflow.md` §3.1). Reviews are recorded in `docs/reviews/`. Commits go directly to `main` while the owner is the only contributor; PRs become required when others join.

## Why

- Transparency for an AI-driven open-source project.
- Cost control: local generation plus targeted frontier review.

## Consequences

- Specs must be explicit enough for a smaller model, which is why `docs/specs/` and `AGENTS.md` exist.
- Escalations go through `docs/questions.md`.

## Amendment (2026-12-20)

- Only the `Task` trailer is enforced (commit-msg hook and CI). The `AI-Model` / `AI-Model-Alias` / `AI-Tool` provenance trailers remain recorded best-effort via the prepare-commit-msg hook and local git config, but their presence is no longer mandatory: a harness cannot reliably know the actual model that produced a change. See `docs/ai-workflow.md` §3.1–3.2.

## Amendment (2026-12-21)

- Authorship is not tracked at all (`docs/questions.md` Q-013, option A). `AI-Model` and `AI-Model-Alias` are dropped rather than filled best-effort: a trailer that says `lmstudio-community/Qwen4-35B-A3B-MLX-6bit` on every commit because that is what `thicket.ai.model` happens to hold is a guess, and a guess in permanent history is worse than no trailer. `AI-Tool` stays (harness, not model), as do `Review` / `AI-Reviewed-By`, which name who reviewed.
