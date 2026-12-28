import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * Data retention settings page (implementation-plan M3-T07c done-when):
 * change a retention value, reload keeps it. The last-purge-run stats block
 * arrives with M6 (docs/questions.md Q-015).
 */
test.beforeEach(async ({ page }) => {
  await signIn(page);
});

test("a retention value persists across reload", async ({ page }) => {
  await page.goto("/settings/retention");
  await expect(page.getByTestId("retention-page")).toBeVisible();

  const trashDays = page.getByTestId("retention.trash_days");
  const save = page
    .getByTestId("retention-page")
    .getByRole("button", { name: "Save" });
  await trashDays.fill("7");
  await save.click();
  await expect(saved(page)).toBeVisible();

  await page.reload();
  await expect(page.getByTestId("retention-page")).toBeVisible();
  await expect(page.getByTestId("retention.trash_days")).toHaveValue("7");

  // Leave the default behind for other specs.
  await trashDays.fill("30");
  await save.click();
  await expect(saved(page)).toBeVisible();
});

test("the general settings page renames the workspace and keeps it", async ({
  page,
}) => {
  await page.goto("/settings/general");
  await expect(page.getByTestId("general-page")).toBeVisible();

  const name = page.getByTestId("workspace-name");
  const save = page
    .getByTestId("general-page")
    .getByRole("button", { name: "Save" });
  await name.fill("E2E Workspace");
  await save.click();
  await expect(saved(page)).toBeVisible();

  await page.reload();
  await expect(page.getByTestId("workspace-name")).toHaveValue("E2E Workspace");

  await page.getByTestId("workspace-name").fill("Thicket");
  await save.click();
  await expect(saved(page)).toBeVisible();
});

/** The toast title; exact match avoids the duplicate a11y status span. */
function saved(
  page: Parameters<typeof expect>[1] extends never
    ? never
    : import("@playwright/test").Page,
) {
  return page.getByText("Settings saved.", { exact: true });
}

test("the backups page changes the scheduled export settings", async ({ page }) => {
  await page.goto("/settings/backups");
  await expect(page.getByTestId("backups-page")).toBeVisible();

  const keep = page.getByTestId("export.scheduled_markdown_keep");
  const save = page
    .getByTestId("backups-page")
    .getByRole("button", { name: "Save" });
  await keep.fill("5");
  await save.click();
  await expect(saved(page)).toBeVisible();

  await page.reload();
  await expect(page.getByTestId("backups-page")).toBeVisible();
  await expect(page.getByTestId("export.scheduled_markdown_keep")).toHaveValue("5");

  // Leave the default behind for other specs.
  await keep.fill("3");
  await save.click();
  await expect(saved(page)).toBeVisible();
});
