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

test("the backups page changes the scheduled export settings", async ({
  page,
}) => {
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
  await expect(page.getByTestId("export.scheduled_markdown_keep")).toHaveValue(
    "5",
  );

  // Leave the default behind for other specs.
  await keep.fill("3");
  await save.click();
  await expect(saved(page)).toBeVisible();
});

/**
 * The backup archives (implementation-plan M7-T01f done-when): "Back up
 * now" writes an archive through the BACKUP job, the listing shows it, and
 * it downloads and uploads back. Restore is not exercised here: a committed
 * restore exits the server, and the e2e stack does not restart it on its
 * own; the restore flow is covered by the api integration tests.
 */
test("the backups page backs up, downloads and uploads", async ({ page }) => {
  test.slow(); // the BACKUP job runs pg_dump + tar of the whole instance.
  await page.goto("/settings/backups");
  await expect(page.getByTestId("backups-page")).toBeVisible();
  await expect(page.getByTestId("backup-archives")).toBeVisible();

  const before = await page.getByTestId("backup-item").count();

  await page.getByTestId("backup-now").click();
  await expect(page.getByTestId("backup-item")).toHaveCount(before + 1, {
    timeout: 120_000,
  });

  // Download the newest archive.
  const [download] = await Promise.all([
    page.waitForEvent("download"),
    page
      .getByTestId("backup-item")
      .first()
      .getByRole("button", { name: "Download" })
      .click(),
  ]);
  expect(download.suggestedFilename()).toMatch(
    /^thicket-backup-\d{8}-\d{6}-(scheduled|manual)(-\d+)?\.zip$/,
  );
  const archive = await download.path();
  expect(archive).not.toBeNull();

  // Upload it back: it validates and lands as a new MANUAL archive.
  await page.getByTestId("upload-backup-file").setInputFiles(archive!);
  await expect(page.getByTestId("backup-item")).toHaveCount(before + 2, {
    timeout: 60_000,
  });
});

test("the system settings page toggles the update check", async ({ page }) => {
  await page.goto("/settings/system");
  await expect(page.getByTestId("system-page")).toBeVisible();

  const checkbox = page.getByTestId("updates.check_enabled");
  await expect(checkbox).toBeVisible();
  const save = page
    .getByTestId("system-page")
    .getByRole("button", { name: "Save" });
  await expect(save).toBeDisabled();

  // Flip the switch and back so later specs see the default.
  const before = await checkbox.isChecked();
  await checkbox.setChecked(!before);
  await save.click();
  await expect(checkbox).toBeChecked({ checked: !before });
  await checkbox.setChecked(before);
  await save.click();
  await expect(checkbox).toBeChecked({ checked: before });
});
