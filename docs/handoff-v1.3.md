# v1.3 implementation handoff

_Written 2027-01-01 by claude-code for the local implementer. No v1.3 app code has been written._

## Prompt

Paste this at the start of a session in the repository root. To resume after a
stop, paste it again: it picks up at the first unticked task.

```
Read AGENTS.md. Then implement v1.3: every task from V1.3-T01 to V1.3-T08 in
docs/implementation-plan.md, in order. I am asking for all of them in one go
(AGENTS.md §3 rule 1). Start at the first task that is not ticked.

For each task:
1. Read only what its "Reads" lists. MCP§ means docs/specs/mcp.md, DB§
   docs/specs/database.md, API§ docs/specs/api.md, FE§ docs/specs/frontend.md,
   S§ docs/engineering-standards.md.
2. Write a short plan, then the tests, then the code.
3. Run `make check` (and `make e2e` for tasks that change the web app). Do not
   go on while anything fails.
4. Tick the task and commit it on its own, with the trailer `Task: <id>`.
   If it passes about 600 changed lines or 12 files, split it into a, b, c in
   the plan and commit each part.

Security rules that must hold; each needs a test:
- A token never gets admin rights: call services as the user with role MEMBER.
- Every MCP tool checks the token's effective spaces before anything else.
- Published pages are read only to tools.
- The token secret is shown once, stored only as a hash, and never logged.

The MCP Go SDK is approved. Check its API with `go doc`, not from memory.

Stop only as AGENTS.md §7 says: write the question in docs/questions.md,
commit it and end. Never change a spec to fit your code, never weaken a test or
lint, and never push, tag or release.

When T08 is done, report: each task and its commit, anything you skipped or
could not test, and the [review] tasks that still need a review by a
different model.
```

## After it finishes

- Have a different model review the [review] tasks (T02 to T06) and the whole
  range for gate R11 (`ai-workflow.md` §4).
- `specs/mcp.md` wins over the task text if they disagree.
- One session may be too long for a local model. Running the prompt again in a
  fresh session is safe, because ticked tasks are skipped.
