import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { expect, type Page } from "@playwright/test";

/**
 * Shared sign-in for specs that run after auth.spec consumed the one-shot
 * setup. The login rate limit is 5/min per IP (specs/api.md §1.5), so the
 * session is cached on disk and reused: only the first spec signs in.
 */
const STATE_FILE = path.join(os.tmpdir(), "thicket-e2e-auth.json");

export const CREDENTIALS = {
  user: "ann",
  password: "correct horse battery",
};

/** The account menu on wide screens, the ⋯ menu that holds it on phones. */
function signedIn(page: Page) {
  return page.locator(
    '[data-testid="user-menu"]:visible, [aria-label="More actions"]:visible',
  );
}

/** Signs in once and reuses the session cookies for later specs/tests. */
export async function signIn(page: Page) {
  if (fs.existsSync(STATE_FILE)) {
    const state = JSON.parse(fs.readFileSync(STATE_FILE, "utf8")) as {
      cookies: { name: string; value: string; domain: string; path: string }[];
    };
    await page.context().addCookies(
      state.cookies.map((cookie) => ({
        name: cookie.name,
        value: cookie.value,
        domain: cookie.domain,
        path: cookie.path,
      })),
    );
    await page.goto("/");
    try {
      await expect(signedIn(page)).toBeVisible({ timeout: 3_000 });
      return;
    } catch {
      // Cached session is stale: fall through to a fresh sign-in.
      await page.context().clearCookies();
    }
  }

  await page.goto("/login");
  await page.getByLabel("Email or username").fill(CREDENTIALS.user);
  await page.getByLabel("Password").fill(CREDENTIALS.password);
  await page.getByRole("button", { name: "Log in" }).click();
  await expect(signedIn(page)).toBeVisible();
  fs.writeFileSync(
    STATE_FILE,
    JSON.stringify(await page.context().storageState()),
  );
}

/** Signs an extra browser context in with the cached session (or fresh). */
export async function signInContext(page: Page) {
  await signIn(page);
}
