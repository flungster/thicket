import AxeBuilder from "@axe-core/playwright";
import { expect, test, type Page } from "@playwright/test";

/**
 * Accessibility pass (implementation-plan M7-T07, FE§7): @axe-core/playwright
 * on the main screens in light and dark themes. This file covers the two
 * public screens -- the setup wizard and the login page -- and must keep
 * sorting before auth.spec.ts, which consumes the one-shot install. The
 * authenticated screens live in z-a11y.spec.ts.
 *
 * The done-when is "no serious or critical violations": minor and moderate
 * findings (which axe reports for things like landmark structure) do not
 * fail the run but stay visible in the failure message when they do.
 */

async function auditA11y(page: Page, label: string) {
  const results = await new AxeBuilder({ page }).analyze();
  const blocking = results.violations.filter(
    (violation) =>
      violation.impact === "serious" || violation.impact === "critical",
  );
  expect(blocking, `${label}: ${JSON.stringify(blocking, null, 2)}`).toEqual(
    [],
  );
}

test.beforeEach(async ({ page }) => {
  // The default theme is dark (FE§4) and emulateMedia only reaches the app
  // while the theme is `system`; without a stored choice both audits below
  // would audit dark twice.
  await page.addInitScript(() =>
    localStorage.setItem("thicket.theme", "system"),
  );
});

/** Audits the current page in both themes; the theme picker follows the OS. */
async function auditBothThemes(page: Page, label: string) {
  for (const colorScheme of ["light", "dark"] as const) {
    await page.emulateMedia({ colorScheme });
    await page.reload();
    await auditA11y(page, `${label} (${colorScheme})`);
  }
}

test("the setup wizard passes axe in both themes", async ({ page }) => {
  // Fresh install: the guard bounces / to /setup (R1-F31), so navigating
  // straight to /setup is the reliable way in -- and nothing here completes
  // the setup, so auth.spec.ts still finds an empty database.
  await page.goto("/setup");
  await expect(page.getByLabel("Workspace name")).toBeVisible();
  await auditBothThemes(page, "setup");

  // Step 2 of the wizard: fill step 1 without submitting.
  await page.emulateMedia({ colorScheme: "light" });
  await page.getByLabel("Workspace name").fill("Homelab");
  await page.getByRole("button", { name: "Continue" }).click();
  await expect(page.getByLabel("Username")).toBeVisible();
  await auditA11y(page, "setup step 2 (light)");
});

test("the login page passes axe in both themes", async ({ page }) => {
  await page.goto("/login");
  await expect(page.getByLabel("Email or username")).toBeVisible();
  await auditBothThemes(page, "login");
});
