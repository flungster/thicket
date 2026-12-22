import { expect, test } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * Mobile smoke test (implementation-plan M3-T09 done-when): at a phone
 * viewport the sidebar is an off-canvas drawer, the TopBar actions collapse
 * into a ⋯ menu, and the shortcuts dialog opens on "?".
 */
test.use({ viewport: { width: 375, height: 667 } });

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

test("the sidebar is a drawer and actions collapse on mobile", async ({
  page,
}) => {
  await page.goto("/");

  // The drawer starts closed on a phone viewport.
  await expect(page.getByTestId("sidebar-drawer")).toBeHidden();

  // The ☰ toggle opens it over a backdrop; a nav link closes it again.
  await page.getByLabel("Toggle sidebar").click();
  await expect(page.getByTestId("sidebar-drawer")).toBeVisible();
  await expect(page.getByTestId("sidebar-backdrop")).toBeVisible();
  await page.getByRole("link", { name: "Search" }).click();
  await expect(page).toHaveURL(/\/search$/);
  await expect(page.getByTestId("sidebar-drawer")).toBeHidden();

  // TopBar actions live behind the ⋯ menu; the theme picker and the
  // account actions are inside, and the standalone bars are gone.
  await page.goto("/");
  await expect(page.getByLabel("Theme")).toBeHidden();
  await expect(page.getByTestId("user-menu")).toBeHidden();
  await page.getByLabel("More actions").click();
  await expect(
    page.getByRole("menuitem", { name: "Theme: system" }),
  ).toBeVisible();
  await expect(page.getByRole("menuitem", { name: "Profile" })).toBeVisible();
  await expect(page.getByRole("menuitem", { name: "Log out" })).toBeVisible();
  await page.keyboard.press("Escape");
});

test("the ? key opens the shortcuts dialog", async ({ page }) => {
  await page.goto("/");
  await page.locator("body").click({ position: { x: 5, y: 300 } });
  await page.keyboard.press("?");
  await expect(page.getByTestId("shortcuts-dialog")).toBeVisible();
  await expect(page.getByText("Quick switcher").first()).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("shortcuts-dialog")).toBeHidden();
});
