# R9 handoff — fixing the V1.1 review findings

- Code as of: `124dc3a`. Findings and verdict: [R9.md](R9.md).
- Written by: the reviewer (anthropic/claude-sonnet-5-6), 2026-12-30.
- In scope: every finding, R9-F01 to F29, and tasks V1.1-T19 to T22.

## Rules for the fixing session

The owner has asked for one unattended run that fixes everything. For this run only,
that replaces "one task per session" (AGENTS.md §3.1) and "end the session" (§7).
Every other rule stands.

- One finding at a time, one commit per finding. Finish it before starting the next.
- Write a failing test first and see it fail. Docs findings need no test.
- Make the smallest change that fixes it. Do not edit specs, ADRs or committed
  migrations, add no dependencies, and do not skip or weaken a test or lint.
- Run `make check` before each commit. Also run the e2e specs you touched
  (`pnpm exec playwright test --config playwright.e2e.config.ts e2e/auth.spec.ts
  e2e/<spec>`; `auth.spec.ts` must come first, and `make dev` must not be running).
- Set the finding's Status in [R9.md](R9.md) to `fixed` in the same commit.
  Stage files by name.
- Commit subject and body as in AGENTS.md §5. Trailers (the hook adds `AI-Tool`):
  ```
  Task: R9-Fxx
  Review: R9-Fxx
  AI-Reviewed-By: anthropic/claude-sonnet-5-6
  ```
  For V1.1-T21 and T22 use `Task: V1.1-T2x` alone, and tick them in the plan.
- A change over the size guard may take several commits with the same trailers.
- Do not push, tag or release.

### When a finding cannot be fixed

Do not stop and do not ask. Set its Status to `disputed: <why>` (the test passes
without a change) or `blocked: <why>` (needs a spec change, a new dependency, or
`make check` still fails after three distinct attempts). Undo your uncommitted changes
for it, add the question to `docs/questions.md`, commit, and take the next one.

The choices made below are decided. Follow them.

## Order

F01, F02, F03 (with F18 and V1.1-T20), F04 (with F19), F06 to F17, F20 to F28,
V1.1-T21, V1.1-T22, F05 last (it needs the final suite), F29.

## Fix notes

**F01 — menu dialogs freeze the app.** Cause: a modal dialog opens while the context
menu is still closing, and Radix restores the wrong `pointer-events` on `<body>`. Fix it
once, for `action-context-menu.tsx` and `tree.tsx`: run the chosen action after the menu
has closed (`onCloseAutoFocus`, as `tree.tsx` already does for Rename). If the tests
still fail, try `modal={false}` on `ContextMenu`. Then remove the `setTimeout` workaround
in `view-tabs.tsx` if it is no longer needed. Cover "Turn back into page" too.

**F02 — wrong table.** In `table-handles.ts` `activate`, move the caret unless it is
already in the hovered table: `findTable($head)?.start !== target.found.start`.
Test row and column handles with two tables, in the unit tests as well.

**F03, F18, T20 — Turn into.** No conversion may lose text, marks, images or nesting.
Read the node schemas first (`thicket_callout`, `thicket_toggle` with its `summary`
attribute, task items as `list_item` with `checked`).

| From | To | Result |
|---|---|---|
| list | another list kind | same items and nesting; change the list type and `checked` (to-do: `false`; others: `null`). Already checked to-do items stay checked for to-do |
| list | Text or heading | one block per item paragraph, in order, nested ones included |
| list | quote, callout, toggle | the list is wrapped unchanged |
| quote, callout, toggle | Text or heading | unwrapped; a toggle summary becomes the first block |
| quote, callout, toggle | another of these | wrapper replaced, not nested; a toggle summary is kept as the first block |
| quote, callout, toggle | list | one item per child block; a toggle summary is the first item |
| code block | Text or heading | one block; each line break becomes a hard break |
| code block | list | one item per line |
| anything with an image or link | Code block | keeps the Markdown source (`![alt](src)`, `[text](href)`) as text |
| table, image block, caret in a table cell | anything | no change; the command returns false |

For a caret in a table, the selection toolbar must also leave out its Turn into button.
Pass a second, optional argument `{ inTable: boolean }` to `onSelectionToolbar`, and note
the addition to FE§8.1 in `docs/questions.md`.
Unit tests: every row of the table, asserting the resulting Markdown or node structure,
plus one selection covering several blocks (T20). The corpus stays at zero diffs.

**F04, F19 — Undo move.** In `tree/api.ts`, pass `vars.fromParentId ?? null` to
`undoMoveBody`. For F19, if the old parent's children are not cached in `onMutate`,
fetch them there before the move so Undo knows the neighbour.

**F06.** Start the rename from the TopBar dropdown's `onCloseAutoFocus`, as `tree.tsx`
does.

**F07, F08.** In `block-menu.ts`, check in this order, for right-click and Shift+F10:
image; then link (in or out of a table, editable or not); then block (editable, not a
table). For viewers the app's Link menu omits Edit link and Remove link.

**F09.** Remember the `pointerType` of the last `pointerdown`. For `touch`, the
`contextmenu` handler returns false on editor text (block and link); images are
unchanged. If an existing touch test for a menu cannot pass with this, mark F09
`blocked` (FE§8.2 asks for both).

**F10.** Use `copyToClipboard` from `lib/clipboard.ts`; toast when it returns false.

**F11.** `uuid.NewV7()` in `duplicate.go`, returning its error.

**F12.** A missing checkbox value shows the empty `Square` icon labelled `unchecked`,
for editors and viewers.

**F13, F14.** Portal the Row menu's trigger out of `<tbody>`. Ignore `contextmenu` and
Shift+F10 whose target is outside the row's DOM (popovers) or inside an `input`,
`textarea`, `select` or `[contenteditable]`.

**F15 (this is V1.1-T19).** Follow that task in the plan and tick it.

**F16.** Prefill the Link dialog with the selection's link address from both `⌘K` and
the toolbar. Add `linkAtSelection(): string | null` to `EditorHandle` and note it in
`docs/questions.md`.

**F17.** Add `lucide-react` icons to every Link, Image and Table menu item.

**F20.** Offer the Page menu in the TopBar on phones. If it does not fit at 375px, put
its items in the existing "More actions" menu.

**F21.** Check `response.ok`; toast on any download failure.
**F22.** Re-report or hide the selection toolbar on scroll.
**F23.** Palette and Link and Image menu items come from action lists under
`features/actions/`, as FE§8.1 says.
**F24.** Add a `⋯` button to each collection row that opens the Row menu; hide it when
the menu is empty.
**F25.** Truncate the duplicated view name so that with ` (copy)` it is at most 100.
**F26.** Replace ids case-insensitively.
**F27.** Share the Page menu operations and the "Turn back into page" dialog between
`tree.tsx` and `top-bar.tsx`. Leave the other smells.
**F28.** Add ticked "done" lines to the parents T10, T11, T13, T16 and T16b.
**F29.** History is not rewritten. Set Status to `won't fix: published history`.

**F05 — `make e2e` fails** on the two tests in `undo.spec.ts` (lines 81 and 104), which
pass when run with only `auth.spec.ts`. Run the full suite with `--trace on`, open the
trace and find why the delete and the drag do not show in the tree. Fix the cause. A
longer timeout is only acceptable if the trace shows the request succeeding slowly.

## Tests

Save as `e2e/r9-repro.spec.ts`. On `124dc3a` all five fail after `auth.spec.ts`.
They cover F01 (twice), F02, F04 and F06. Move each case into the matching spec file
(`page-menu`, `space-menu`, `table-menu`, `undo`, `topbar-menu`) in the commit that
fixes it; never commit a failing one.

```ts
import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";
import { createPage, editorBody, openPage, stored } from "./editor-helpers";

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

async function spaceWith(page: Page, name: string, titles: string[]) {
  const space = await (await page.request.post("/api/v1/spaces", { data: { name } })).json();
  const ids: string[] = [];
  for (const title of titles) {
    const res = await page.request.post("/api/v1/pages", { data: { spaceId: space.id, title, contentMd: "" } });
    ids.push((await res.json()).id);
  }
  return { space, ids };
}

const bodyPointerEvents = (page: Page) => page.evaluate(() => document.body.style.pointerEvents);

test("R9-F01 page context menu dialogs leave the app clickable", async ({ page }) => {
  const { space, ids } = await spaceWith(page, `R9 f01 ${Date.now()}`, ["R9Page"]);
  for (const item of ["Move to", "Export", "Import"]) {
    await page.goto(`/p/${ids[0]}`);
    await page.locator(`[data-space-id="${space.id}"] [data-page-id="${ids[0]}"]`).click({ button: "right" });
    await page.getByRole("menuitem", { name: item, exact: true }).click();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect.poll(() => bodyPointerEvents(page), { message: item }).not.toBe("none");
  }
});

test("R9-F01 space context menu dialogs leave the app clickable", async ({ page }) => {
  const { space, ids } = await spaceWith(page, `R9 f01s ${Date.now()}`, ["R9Page"]);
  for (const item of ["Settings", "Export", "Import"]) {
    await page.goto(`/p/${ids[0]}`);
    await page.locator(`[data-space-id="${space.id}"]`).getByText(space.name, { exact: true }).click({ button: "right" });
    await page.getByRole("menuitem", { name: item, exact: true }).click();
    await expect(page.getByRole("dialog")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect.poll(() => bodyPointerEvents(page), { message: item }).not.toBe("none");
  }
});

test("R9-F02 a row handle acts on its own table", async ({ page }) => {
  const md = "| A | B |\n| --- | --- |\n| a1 | 1 |\n| a2 | 2 |\n\nbetween\n\n| C | D |\n| --- | --- |\n| c1 | 3 |\n| c2 | 4 |\n";
  const id = await createPage(page, `R9 f02 ${Date.now()}`, { contentMd: md });
  await openPage(page, id);
  await editorBody(page).getByText("a1", { exact: true }).click();
  await editorBody(page).getByText("c1", { exact: true }).hover();
  await page.locator(".thicket-table-row-handle").click();
  await page.getByRole("menuitem", { name: "Delete row", exact: true }).click();
  await expect.poll(async () => (await stored(page, id)).contentMd).not.toContain("c1");
  expect((await stored(page, id)).contentMd).toContain("a1");
});

test("R9-F04 undo returns a reparented page to its old parent", async ({ page }) => {
  const { ids } = await spaceWith(page, `R9 f04 ${Date.now()}`, ["R9Target", "R9Mover"]);
  const mover = ids[1];
  await page.goto(`/p/${mover}`);
  await page.getByTestId("page-menu-button").click();
  await page.getByRole("menuitem", { name: "Move to", exact: true }).click();
  await page.getByLabel("Find a page").fill("R9Target");
  await page.getByRole("dialog").getByRole("button", { name: "R9Target" }).first().click();
  const parentOf = async () => (await (await page.request.get(`/api/v1/pages/${mover}`)).json()).parentId;
  await expect.poll(parentOf).not.toBeNull();
  await page.getByRole("button", { name: "Undo", exact: true }).click();
  await expect.poll(parentOf).toBeNull();
});

test("R9-F06 TopBar Rename focuses the title", async ({ page }) => {
  const id = await createPage(page, `R9 f06 ${Date.now()}`, { contentMd: "" });
  await openPage(page, id);
  await page.getByTestId("page-menu-button").click();
  await page.getByRole("menuitem", { name: "Rename" }).click();
  await expect(page.getByRole("menu")).toHaveCount(0);
  await expect(page.getByTestId("page-title")).toBeFocused();
});
```

## Finishing

Run `make check`, `make e2e` and `make perf-e2e`. All three must pass. Add one line per
user-visible fix to `CHANGELOG.md` in a `docs:` commit with `Task: none`. The reviewer
then re-checks F01 to F04.

## Prompt for the fixing session

The same prompt resumes a run that was cut off, because progress is kept in R9.md.

```
Fix every open finding from the R9 review in this repo (/workspace/thicket).
Work unattended: do not stop to ask me anything or to have me confirm anything.
I authorise many tasks in this one session, and committing to main.

Read AGENTS.md, then docs/reviews/R9-handoff.md, then docs/reviews/R9.md.

Start with `git status`. If docs/reviews/R9.md or R9-handoff.md are not yet
committed, commit just those two as "docs(reviews): record the R9 review and
handoff" with a body and "Task: none". If an earlier run left other uncommitted
changes for a finding, review them and finish that finding first.

Then repeat until nothing in the handoff's "Order" list is still open:
  1. Re-read the handoff's rules, its note for the next item and that item's row
     in R9.md. Read only the files you need.
  2. Write a failing test and see it fail.
  3. Make the smallest change that fixes it, following the handoff's note.
  4. Run `make check` and the e2e specs you touched until green.
  5. Set the Status in R9.md and commit that one item.
  6. Go straight on to the next one.

If something cannot be fixed, follow "When a finding cannot be fixed" and
continue. A summary, plan or progress report is not a reason to stop. Never
skip, delete or weaken a test to get green. Do not push, tag or release.

Finish with the handoff's "Finishing" section. Then report: each item's final
status and commit, the last results of `make check`, `make e2e` and
`make perf-e2e` as they actually came out, every blocked or disputed item with
its reason, and anything you noticed outside the findings.
```

## Round 2 — fixing the re-check findings

- Code as of: `e267fd4`. Findings: the "Re-check" section of [R9.md](R9.md).
- Written by: the reviewer (anthropic/claude-sonnet-5-6), 2026-12-31.
- In scope: R9-F30 to F39. F30 to F35 together close the reopened F03; F36 and F37
  close the reopened F20.
- Answers assumed: option A for Q-044 and Q-045 in `docs/questions.md`.

The rules and "When a finding cannot be fixed" above still apply. Every fix commit
carries all three trailers, and names one finding. Five commits of the first round
lacked `Review:` and `AI-Reviewed-By:`.

Order: F30, F31, F32, F33, F34, F35, F36, F37, F39, F38 last.

### Fix notes

**F30 — empty text.** `schema.text('')` throws. Check every `schema.text` call in
`actions.ts`, not only the one in `turnIntoCode`. Test an empty line and an empty code
block as the start of every conversion, and `/code` on an empty line in e2e.

**F31 — wiki link lost.** Use the Markdown source for a block that holds a link mark or
any inline node other than text and hard break, so a wiki link stays `[[Some Page]]`.

**F32, F33 — wrapped content.** The rule is that a conversion keeps everything or does
nothing (returns false).

| From | To | Result |
|---|---|---|
| list item holding a table, divider, code block, quote or image | Text or heading | those blocks are kept unchanged, in place |
| quote, callout, toggle holding a list | list | that list's items join the new list with their nesting and marks |
| quote, callout, toggle holding a table, code block or other block that is not a paragraph, heading or list | list | no change |

Run the tests for quote, callout and toggle each.

**F34.** List → another list kind changes nested lists too.

**Code block from a list, quote, callout or toggle (Q-044).** No change, and the menus do
not offer it there. If the web app needs more context from the editor for that, pass it
the way `inTable` is passed and note it in `docs/questions.md`.

**F35.** Code block → Code block does nothing, so the language stays.

**F36.** Render `menu.dialogs` once for both layouts. In e2e at 375px, open Move to,
Export and Import, and run Turn back into page.

**F37.** Let the breadcrumb shrink and truncate. In e2e at 375px, with a long space name
and page title, "More actions" is inside the viewport.

**F39.** The `EXIT` trap must run. Removing `exec` alone may not be enough if Playwright
kills the web server outright; check with `docker ps -a` after a run.

**F38.** Make the CHANGELOG lines match the behaviour after these fixes.

### Finishing

Run `make check`, `make e2e` and `make perf-e2e`. All three must pass.

### Prompt for the fixing session

```
Fix the R9 re-check findings (R9-F30 to F39) in this repo (/workspace/thicket).
Work unattended: do not stop to ask me anything or to have me confirm anything.
I authorise many tasks in this one session, and committing to main. I accept
option A for Q-044 and Q-045; record that as the owner's answer in
docs/questions.md in a docs commit with "Task: none".

Read AGENTS.md, then docs/reviews/R9-handoff.md (the rules and its "Round 2"
section), then the "Re-check" section of docs/reviews/R9.md. Start with
`git status`.

Take the findings in the Round 2 order, one at a time:
  1. Write a failing test and see it fail (docs findings need none).
  2. Make the smallest change that fixes it, following the fix note.
  3. Run `make check` and the e2e specs you touched until green.
  4. Set the Status in R9.md (F03 and F20 too, once their findings are fixed)
     and commit that one finding.

Commit trailers are `Task: R9-Fxx`, `Review: R9-Fxx` and
`AI-Reviewed-By: anthropic/claude-sonnet-5-6`, and no others: no Co-Authored-By.
Commit with `git -c thicket.ai.tool=claude-code commit`, or the hook will record
the wrong tool.

For Turn into, do not stop at the cases named in R9.md: test each conversion from
empty, nested, table-holding and wiki-link starts, and check that no text, mark,
link, image or nesting is lost. Never skip, delete or weaken a test to get green.
Do not edit specs or ADRs. Do not push, tag or release.

Finish with `make check`, `make e2e` and `make perf-e2e`. Then report each
finding's status and commit, the gate results as they actually came out, anything
blocked and why, and anything you noticed outside the findings.
```
