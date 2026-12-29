import { expect, test } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * The system pages (implementation-plan M7-T02c done-when): an admin
 * visits each of /system/status, /system/tasks and /system/logs and the
 * read-only content renders. The endpoints' behaviour is pinned by the
 * Go integration tests; this is the page-visit coverage.
 */
test.beforeEach(async ({ page }) => {
  await signIn(page);
});

test("the system status page shows the version and the health checks", async ({
  page,
}) => {
  await page.goto("/system/status");
  await expect(page.getByTestId("system-status-page")).toBeVisible();
  await expect(page.getByTestId("health-list")).toBeVisible();
  await expect(page.getByTestId("health-list")).toContainText("database");
  await expect(page.getByTestId("health-list")).toContainText("migrations");
  await expect(page.getByTestId("health-list")).toContainText("exportSidecar");
});

test("the tasks page lists the jobs read only", async ({ page }) => {
  await page.goto("/system/tasks");
  await expect(page.getByTestId("system-tasks-page")).toBeVisible();
  // No run or retry controls exist on this page by design (API§2.11).
  await expect(
    page.getByRole("button", { name: /run|retry/i }),
  ).toHaveCount(0);
});

test("the logs page shows the buffered lines", async ({ page }) => {
  await page.goto("/system/logs");
  await expect(page.getByTestId("system-logs-page")).toBeVisible();
  await expect(page.getByRole("combobox")).toBeVisible();
});