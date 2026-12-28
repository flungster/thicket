import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/** Creates a space through the API; returns its id and slug. */
async function createSpace(
  page: Page,
  name: string,
): Promise<{ id: string; slug: string }> {
  const res = await page.request.post("/api/v1/spaces", {
    data: { name },
  });
  expect(res.ok()).toBeTruthy();
  return (await res.json()) as { id: string; slug: string };
}

/** Creates a page (optionally under a parent) through the API; returns its id. */
async function createPage(
  page: Page,
  spaceId: string,
  title: string,
  parentId?: string,
): Promise<string> {
  const res = await page.request.post("/api/v1/pages", {
    data: { spaceId, parentId, title, contentMd: "" },
  });
  expect(res.ok()).toBeTruthy();
  return ((await res.json()) as { id: string }).id;
}

/**
 * The page export from the tree's ⋯ menu (M6-T01d done-when): export a page
 * with subpages, follow the job, download the ZIP.
 */
test.beforeEach(async ({ page }) => {
  await signIn(page);
});

test("exporting a page with subpages produces a ZIP", async ({ page }) => {
  const stamp = Date.now();
  const spaceName = `Export ${stamp}`;
  const space = await createSpace(page, spaceName);
  const docId = await createPage(page, space.id, `Guide ${stamp}`);
  await createPage(page, space.id, `Step one ${stamp}`, docId);

  await page.goto(`/s/${space.slug}`);
  const row = page.locator(`[data-page-id="${docId}"]`);
  await row.hover();
  await page
    .getByRole("button", { name: `Actions for Guide ${stamp}` })
    .click();
  await page.getByRole("menuitem", { name: "Export" }).click();

  // The dialog offers the scope choice for a page: widen it to the subtree.
  const dialog = page.getByTestId("export-dialog");
  await expect(dialog).toBeVisible();
  await page.getByTestId("export-scope-tree").check();
  await page.getByTestId("export-start").click();

  // The job runs and the dialog follows it to a download.
  await expect(page.getByTestId("export-download")).toBeVisible({
    timeout: 60_000,
  });
  const [download] = await Promise.all([
    page.waitForEvent("download"),
    page.getByTestId("export-download").click(),
  ]);
  expect(download.suggestedFilename()).toMatch(/\.zip$/);

  await page.getByTestId("export-close").click();
  await expect(dialog).toHaveCount(0);
});
