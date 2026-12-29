# R7 handoff — the open findings after the second re-check

- Code as of: `6d239df`. Findings and verdict: [R7.md](R7.md).
- Written by: the reviewer (anthropic/claude-sonnet-5-6), 2026-12-28.
- Open: R7-F06 (reopened), R7-F33, R7-F34. All SHOULD; none blocks `m6-done`.

All three break one rule, MD§7.1: "a bad file does not stop the import; it is
listed in the report". Paths below are under `apps/api/internal/`.

## R7-F06 — a bad page can still abort the import

**A. A dirty file skips the field cleaning.** `transfer/importzip.go:785` and
`transfer/importmd.go:252` both read:

```go
if dirty || cleanPageFields(pg) {
```

`dirty` is true when the raw file held a NUL byte or invalid UTF-8. Go then does
not call `cleanPageFields`, so the title is not cut and escaped NULs in parsed
fields stay. `invalidPageFile` calls it unconditionally and is not affected.

| Input | Server error |
|---|---|
| NUL byte or invalid UTF-8, plus `thicket.title` of 600 characters | `title: must be at most 500 characters` |
| NUL byte, plus `thicket.title: "t\0"` | invalid byte sequence |
| Markdown import: NUL byte, plus a 600-character file name | `title: must be at most 500 characters` |

**B. NULs in collection definitions.** `holdsNUL` checks only the user's
front-matter. The `thicket.collection` block is parsed separately, so `"v\0"` as
a view name, or `"n\0"` as a property name, reaches Postgres and is refused.

## R7-F33 — icons are not limited

`cleanPageFields` and `cleanSpaceFields` do not apply the 32-character icon limit
(`space/service.go` `CreateInput.validate`; pages have the same limit), and
`cleanSpaceFields` does not remove NULs from the icon. Any of these fails the
whole import.

Reproduced by the reviewer: a 33-character page icon. Reported as reproduced by
the implementer, not re-run: a space icon over 32 characters, a NUL in a space
icon. Check these two with a failing test first. A wrapper page also takes the
space's icon (`planImportPlacements`).

## R7-F34 — imported collections are not validated

`parseThicketPageFile` calls `collection.ParseCollection`, which checks only the
YAML shape. `collection/serialize.go` says "the importer runs ParseSchema and
ParseViewDefinition", but it runs neither, and `RestoreImportedInTx` stores what
it is given.

| Input | Result |
|---|---|
| view `type: NOPE` | the whole import fails on a foreign key |
| property `type: NOPE` | import succeeds; `GET /collections/{pageId}/schema` then answers 400 |

Things to watch:

- `checkDefinitionCompiles` (`collection/views.go`) is not exported. One exported
  function in `collection` that validates an imported schema and its views would
  keep the rules in one place.
- A genuine export must still import. Schema changes prune saved views
  (`pruneViewsForSchema`), so stored views should compile, but this is not
  tested across a round trip. Add a case: a collection with a filtered and sorted
  view, one of whose properties was removed and another retyped, exported and
  imported again. If it fails validation, stop and escalate (AGENTS §7).

## Reproduction

Save as `apps/api/internal/api/r7_repro_integration_test.go` and run
`cd apps/api && go test -tags integration ./internal/api -run TestR7Repro -v`.
On `6d239df` the two controls pass and the other nine cases fail. Use it to check
the fixes; move the cases into the existing import tests rather than committing
this file. It does not cover the space icon cases.

```go
//go:build integration

package api_test

import (
	"net/http"
	"strings"
	"testing"
)

// Every case should pass: the import succeeds, and an imported collection's
// schema can be read back.
func TestR7Repro(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	long := strings.Repeat("L", 600)
	page := func(extra, body string) string {
		return "---\nthicket:\n  id: " + mustV7(t) + "\n  createdAt: \"2026-12-01T10:00:00Z\"\n" +
			"  updatedAt: \"2026-12-01T10:00:00Z\"\n  order: 1\n" + extra + "---\n\n" + body
	}
	coll := func(viewName, viewType, propName, propType string) string {
		return page("  collection:\n    schema:\n      properties: [{key: p_abcdefgh, name: "+propName+", type: "+propType+"}]\n"+
			"    views:\n      - id: "+mustV7(t)+"\n        name: "+viewName+"\n        type: "+viewType+"\n        definition: {}\n", "x\n")
	}
	for name, c := range map[string]struct{ source, file, content string }{
		"control: long title":          {"THICKET", "S/A.md", page("  title: "+long+"\n", "ok\n")},
		"control: collection":          {"THICKET", "S/A.md", coll("v", "TABLE", "n", "TEXT")},
		"F06 NUL byte + long title":    {"THICKET", "S/A.md", page("  title: "+long+"\n", "a\x00b\n")},
		"F06 bad UTF-8 + long title":   {"THICKET", "S/A.md", page("  title: "+long+"\n", "caf\xe9\n")},
		"F06 NUL byte + escaped title": {"THICKET", "S/A.md", page("  title: \"t\\0\"\n", "a\x00b\n")},
		"F06 markdown NUL + long name": {"MARKDOWN", long + ".md", "a\x00b\n"},
		"F06 escaped NUL view name":    {"THICKET", "S/A.md", coll(`"v\0"`, "TABLE", "n", "TEXT")},
		"F06 escaped NUL property":     {"THICKET", "S/A.md", coll("v", "TABLE", `"n\0"`, "TEXT")},
		"F33 33-character page icon":   {"THICKET", "S/A.md", page("  icon: "+strings.Repeat("i", 33)+"\n", "x\n")},
		"F34 unknown view type":        {"THICKET", "S/A.md", coll("v", "NOPE", "n", "TEXT")},
		"F34 unknown property type":    {"THICKET", "S/A.md", coll("v", "TABLE", "n", "NOPE")},
	} {
		t.Run(name, func(t *testing.T) {
			target := createSpaceReq(t, h, admin, map[string]any{"name": name})
			entries := [][2]string{{c.file, c.content}}
			if c.source == "THICKET" {
				entries = append(entries, [2]string{"S/_space.yaml", "name: S\n"})
			}
			resp, body := h.importUpload(t, "p.zip", buildZipBytes(t, entries),
				map[string]string{"source": c.source, "spaceId": target}, admin)
			statusCode(t, resp, body, http.StatusAccepted)
			if status := waitForJob(t, h, admin, jsonField(t, body, "jobId")); status != "SUCCEEDED" {
				t.Fatalf("import job status = %s (the cause is in the server log)", status)
			}
			for _, it := range spaceTree(t, h, admin, target) {
				if it.IsCollection {
					resp, body = h.do(t, http.MethodGet, "/collections/"+it.ID+"/schema", nil, admin)
					statusCode(t, resp, body, http.StatusOK)
				}
			}
		})
	}
}
```

## Not findings

- Math inside `\mathop{\text{…}}` reaches Typst unquoted. It cannot call
  anything, but an unknown name makes that page's PDF export fail.
- An explicit heading ID `{#.}` or `{#..}` also makes the PDF export fail.
- The sidecar container's network access is not restricted
  (`docs/security-checklist.md` says so).

## Prompt for the fixing session

```
Fix the open findings from the R7 review in this repo: R7-F06, R7-F33 and
R7-F34, in that order.

Read AGENTS.md, then docs/reviews/R7-handoff.md, then in docs/reviews/R7.md the
"Fix instructions" section and "Fix instructions for the second re-check".
For the spec, read docs/specs/markdown.md §6 and §7, and docs/specs/collections.md
§2 and §3.

For each finding:
- Write a failing test first and see it fail.
- Make the smallest change that fixes it. Do not edit specs, ADRs or committed
  migrations, and add no dependencies.
- Run `make check`, set the finding's Status to `fixed` in docs/reviews/R7.md,
  and commit that one finding with these trailers:
    Task: R7-Fxx
    Review: R7-Fxx
    AI-Reviewed-By: anthropic/claude-sonnet-5-6
    AI-Tool: claude-code
  Add no other trailers (docs/ai-workflow.md §3.1).

If a fix would reject a genuine Thicket export, or needs a spec change, record it
in docs/questions.md and stop (AGENTS.md §7).

Do not push, tag or release. When you finish, report the commit range, what each
test covers, and anything you found that is outside these three findings.
```
