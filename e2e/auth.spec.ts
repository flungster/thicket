import { expect, test } from "@playwright/test";

/**
 * Fresh install → setup → lands in the app → logout → login
 * (implementation-plan M1-T04 done-when). The stack comes up with an empty
 * database on every run (scripts/e2e-api.sh).
 */
test("setup, land in the app, log out, log in", async ({ page }) => {
  // Fresh install: /me answers 503 SETUP_REQUIRED and the guard bounces the
  // visitor to /setup. Navigating to /setup directly would skip the redirect
  // (R1-F31: the error envelope never reached the client, so it silently
  // never fired).
  await page.goto("/");
  await expect(page).toHaveURL(/\/setup$/);

  // Step 1: workspace name.
  await page.getByLabel("Workspace name").fill("Homelab");
  await page.getByRole("button", { name: "Continue" }).click();

  // Step 2: the admin account.
  await page.getByLabel("Email").fill("ann@example.com");
  await page.getByLabel("Username").fill("ann");
  await page.getByLabel("Display name").fill("Ann");
  await page.getByLabel("Password").fill("correct horse battery");
  await page.getByRole("button", { name: "Finish setup" }).click();

  // Lands in the app, signed in. Setup creates Ann's personal space (M4),
  // so "/" redirects to the first space home instead of staying at "/".
  // The origin varies by harness (Vite :5173, Caddy :8080), so assert the
  // path, not the port.
  await expect(page).toHaveURL(/http:\/\/localhost:\d+\/(s\/[^/]+)?$/);
  await expect(page.getByTestId("user-menu")).toBeVisible();
  await expect(page.getByTestId("user-menu")).toHaveText("Ann");

  // Logout from the user menu.
  await page.getByTestId("user-menu").click();
  await page.getByRole("menuitem", { name: "Log out" }).click();
  await expect(page).toHaveURL(/\/login/);

  // Log back in.
  await page.getByLabel("Email or username").fill("ann");
  await page.getByLabel("Password").fill("correct horse battery");
  await page.getByRole("button", { name: "Log in" }).click();
  // "/" sends Ann to her space home (M4 personal space), like after setup.
  await expect(page).toHaveURL(/http:\/\/localhost:\d+\/(s\/[^/]+)?$/);
  await expect(page.getByTestId("user-menu")).toBeVisible();
});
