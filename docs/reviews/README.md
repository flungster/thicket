# Review records

One file per review gate, named `R<n>.md` (e.g. `R1.md` for the M1 milestone review). Triggers, scope and the reviewer prompt are in [ai-workflow.md §4](../ai-workflow.md). Findings get IDs `R<n>-F01`, `R<n>-F02`, …; fix commits reference them with `Review: R<n>-F01`.

Template for `R<n>.md`:

```markdown
# R<n> — Milestone M<n> review
- Range: <from-tag>..<commit>
- Reviewer: anthropic/claude-opus-5.5
- Date: YYYY-MM-DD
- Verdict: PASS | PASS WITH FIXES | FAIL

## Summary
Two or three sentences: what was reviewed, overall quality, main risks.

## Findings

| ID | Severity | File:line | Finding | Status |
|---|---|---|---|---|
| R<n>-F01 | BLOCKER | apps/api/... | ... | open / fixed in <sha> |
| R<n>-F02 | SHOULD | ... | ... | open |
| R<n>-F03 | NIT | ... | ... | open |

Severity: **BLOCKER** must be fixed before the milestone tag; **SHOULD** becomes a fix task in this or the next milestone; **NIT** is optional.

## Spec deviations
Where the code disagrees with a spec section, and which of the two is wrong (record in `docs/questions.md` if unresolved).

## Re-check
Reviewer re-verifies BLOCKER fixes here: verdict + date.
```
