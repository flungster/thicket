import { execSync } from "node:child_process";
import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * History drawer (implementation-plan M3-T05b done-when): edit, edit,
 * restore the older version. Coalescing merges a 10-minute burst into one
 * revision, so the test ages the first revision past the window through the
 * e2e Postgres container (the plan allows "wait or fake time").
 *
 * auth.spec.ts consumes the one-shot setup, so this spec signs in via the
 * shared session helper (login rate limit is 5/min per IP).
 */
test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/** Creates a dedicated space + page through the API; returns the page id. */
async function createPage(page: Page): Promise<string> {
  const space = await page.request.post("/api/v1/spaces", {
    data: { name: "E2E history" },
  });
  expect(space.ok()).toBeTruthy();
  const { id: spaceId } = (await space.json()) as { id: string };
  const created = await page.request.post("/api/v1/pages", {
    data: { spaceId, title: "History doc", contentMd: "start\n" },
  });
  expect(created.ok()).toBeTruthy();
  return ((await created.json()) as { id: string }).id;
}

/** Ages every revision of a page past the 10-minute coalescing window. */
function ageRevisions(pageId: string) {
  const dbs = execSync(
    `docker exec thicket-e2e-db psql -U thicket -d postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'thicket_e2e%'"`,
  )
    .toString()
    .trim()
    .split("\n")
    .filter(Boolean);
  for (const db of dbs) {
    execSync(
      `docker exec thicket-e2e-db psql -U thicket -d ${db} -Atc "UPDATE page_revisions SET created_at = now() - interval '11 minutes' WHERE page_id = '${pageId}'"`,
    );
  }
}

test("edit, edit, restore the older version", async ({ page }) => {
  const pageId = await createPage(page);
  await page.goto(`/p/${pageId}`);
  const editor = page.locator('[data-testid="thicket-editor"] .ProseMirror');
  await expect(editor).toBeVisible();

  // First edit, saved as its own revision.
  await editor.click();
  await page.keyboard.type(" first edit");
  await expect(page.getByTestId("save-status")).toHaveText("Saved", {
    timeout: 10_000,
  });
  ageRevisions(pageId);

  // Second edit: a new revision because the burst was aged out. (The save
  // status still reads "Saved" from the first save, so wait on the API.)
  await editor.click();
  await page.keyboard.type(" second edit");
  await expect
    .poll(
      async () => {
        const res = await page.request.get(`/api/v1/pages/${pageId}`);
        const json = (await res.json()) as { contentMd: string };
        return json.contentMd;
      },
      { timeout: 15_000 },
    )
    .toContain("second edit");

  // Open the history drawer with ⌘⇧H and pick the older revision.
  await page.keyboard.press("Control+Shift+H");
  await expect(page.getByTestId("history-list")).toBeVisible();
  const items = page.getByTestId("history-list").locator("button");
  await expect(items).toHaveCount(2);
  await items.last().click(); // oldest

  // The preview diffs the current content against the revision.
  await expect(page.getByTestId("diff-view")).toBeVisible();
  await expect(page.getByTestId("diff-view")).toContainText("first edit");

  // Restore with confirmation.
  await page.getByTestId("history-restore").click();
  await page.getByTestId("history-restore-confirm").click();

  // The drawer closes and the editor shows the restored content.
  await expect(page.getByTestId("history-list")).toBeHidden({
    timeout: 10_000,
  });
  await expect(editor).toContainText("first edit", { timeout: 15_000 });
  await expect(editor).not.toContainText("second edit");
});
