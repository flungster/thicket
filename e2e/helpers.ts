import { execSync } from "node:child_process";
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

/**
 * The Postgres container of whichever stack the suite runs against: both
 * `make e2e` (scripts/e2e-api.sh) and `make e2e-compose`
 * (deploy/compose.e2e.yaml's `container_name`) name it the same, so specs
 * that need to fake time can reach it without guessing.
 */
const DB_CONTAINER = process.env.E2E_DB_CONTAINER ?? "thicket-e2e-db";

/**
 * Runs one SQL statement against the stack's app database and returns the
 * output. The container holds that database under a different name in each
 * setup (`thicket_e2e_<pid>` versus `thicket`), so the helper looks them up
 * rather than hard-coding one: every non-template, non-`postgres` database.
 */
export function runSql(statement: string): string {
  const list = execSync(
    `docker exec ${DB_CONTAINER} psql -U thicket -d postgres -Atc ` +
      `"SELECT datname FROM pg_database WHERE datname NOT LIKE 'template%' AND datname <> 'postgres'"`,
    { encoding: "utf8" },
  );
  const databases = list.trim().split("\n").filter(Boolean);
  if (databases.length === 0) {
    throw new Error(`no app database found in ${DB_CONTAINER}`);
  }

  const escaped = statement.replaceAll(`"`, `\\"`);
  return databases
    .map(
      (db) =>
        execSync(
          `docker exec ${DB_CONTAINER} psql -U thicket -d ${db} -Atc "${escaped}"`,
          { encoding: "utf8" },
        ).trim(),
    )
    .join("\n");
}
