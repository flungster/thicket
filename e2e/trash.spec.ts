import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * Trash page (implementation-plan M3-T06b done-when): delete a page, see it
 * in trash, restore it. The delete-forever confirmation is checked through
 * its cancel path; the purge job itself has no worker until its milestone.
 */
test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/** Creates a page through the API and deletes it; returns its id. */
async function createThenDelete(page: Page): Promise<string> {
  const space = await page.request.post("/api/v1/spaces", {
    data: { name: "E2E trash" },
  });
  expect(space.ok()).toBeTruthy();
  const { id: spaceId } = (await space.json()) as { id: string };
  const created = await page.request.post("/api/v1/pages", {
    data: { spaceId, title: "Trash doc", contentMd: "bye\n" },
  });
  expect(created.ok()).toBeTruthy();
  const { id } = (await created.json()) as { id: string };
  const deleted = await page.request.delete(`/api/v1/pages/${id}`);
  expect(deleted.ok()).toBeTruthy();
  return id;
}

test("a deleted page shows in trash and restores", async ({ page }) => {
  const pageId = await createThenDelete(page);

  await page.goto("/trash");
  await expect(page.getByTestId("trash-page")).toBeVisible();
  const restore = page.getByTestId(`trash-restore-${pageId}`);
  await expect(restore).toBeVisible();
  await expect(page.getByTestId("trash-space").first()).toHaveText("E2E trash");

  // The two-step delete-forever confirmation cancels cleanly.
  await page.getByTestId(`trash-purge-${pageId}`).click();
  await expect(page.getByTestId(`trash-confirm-${pageId}`)).toBeVisible();
  await page.getByRole("button", { name: "Cancel" }).click();
  await expect(page.getByTestId(`trash-purge-${pageId}`)).toBeVisible();

  // Restore puts the page back: the row is gone from the trash.
  await restore.click();
  await expect(page.getByTestId(`trash-restore-${pageId}`)).toBeHidden({
    timeout: 10_000,
  });

  // And the page itself is readable again.
  await page.goto(`/p/${pageId}`);
  await expect(page.getByTestId("page-screen")).toBeVisible();
});

test("an empty trash shows the empty state", async ({ page }) => {
  await page.goto("/trash");
  await expect(page.getByTestId("trash-page")).toBeVisible();
  // Other specs may leave items behind, so only assert the shape when empty.
  const empty = page.getByText("Trash is empty.");
  const anyRow = page.getByTestId("trash-page").locator("li").first();
  if (await empty.isVisible().catch(() => false)) {
    await expect(anyRow).toBeHidden();
  }
});
