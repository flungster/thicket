# ADR-0013: AI-driven development with recorded provenance

- Status: Accepted
- Date: 2026-12-20
- Deciders: Owner, anthropic/claude-opus-5.5 (planning)

## Decision

Code is implemented by a local model (Qwen4-35B-A3B) and reviewed at milestone gates by Claude Opus 5.5. Every commit carries `Task`, `AI-Model` and `AI-Tool` trailers, enforced by a commit-msg hook and CI. Reviews are recorded in `docs/reviews/`. Commits go directly to `main` while the owner is the only contributor; PRs become required when others join.

## Why

- Transparency for an AI-driven open-source project.
- Cost control: local generation plus targeted frontier review.

## Consequences

- Specs must be explicit enough for a smaller model, which is why `docs/specs/` and `AGENTS.md` exist.
- Escalations go through `docs/questions.md`.

## Amendment (2026-12-20)

- Only the `Task` trailer is enforced (commit-msg hook and CI). The `AI-Model` / `AI-Model-Alias` / `AI-Tool` provenance trailers remain recorded best-effort via the prepare-commit-msg hook and local git config, but their presence is no longer mandatory: a harness cannot reliably know the actual model that produced a change. See `docs/ai-workflow.md` §3.1–3.2.
