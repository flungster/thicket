import AxeBuilder from "@axe-core/playwright";
import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";
import { createPage, openPage } from "./editor-helpers";

/**
 * Accessibility pass (implementation-plan M7-T07, FE§7) for the signed-in
 * screens: the page screen, the collection table, the settings pages and a
 * published share page -- each audited with @axe-core/playwright in light
 * and dark themes. The filename keeps it after auth.spec.ts, which runs the
 * one-shot setup and leaves the cached session the signIn helper reuses.
 *
 * The done-when is "no serious or critical violations".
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

/** Audits the current page in both themes; the app follows the OS theme. */
async function auditBothThemes(page: Page, label: string) {
  for (const colorScheme of ["light", "dark"] as const) {
    await page.emulateMedia({ colorScheme });
    await page.reload();
    await auditA11y(page, `${label} (${colorScheme})`);
  }
}

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

test("the page screen passes axe in both themes", async ({ page }) => {
  const pageId = await createPage(page, `A11y page ${Date.now()}`, {
    contentMd: "# Heading\n\nSome **body** text with a [link](/).\n",
  });
  await openPage(page, pageId);
  await auditBothThemes(page, "page screen");
});

test("the collection table passes axe in both themes", async ({ page }) => {
  const stamp = Date.now();
  const pageId = await createPage(page, `A11y collection ${stamp}`);
  const converted = await page.request.post(
    `/api/v1/pages/${pageId}/collection`,
  );
  expect(converted.ok()).toBeTruthy();

  // A column through the grid's New column dialog and a few rows through
  // the API, so the grid renders its real chrome and not the empty state.
  await page.goto(`/p/${pageId}`);
  await expect(page.getByTestId("collection-grid")).toBeVisible();
  await page.getByTestId("new-column-button").click();
  await page.getByTestId("column-name").fill(`Rank${stamp}`);
  await page.getByTestId("column-type").selectOption("Text");
  await page.getByTestId("column-create").click();
  await expect(
    page.getByRole("columnheader", { name: `Rank${stamp}` }),
  ).toBeVisible();
  for (const title of [`Alpha${stamp}`, `Beta${stamp}`]) {
    const row = await page.request.post(`/api/v1/collections/${pageId}/rows`, {
      data: { title, properties: { [`rank${stamp}`]: "1" } },
    });
    expect(row.ok()).toBeTruthy();
  }
  await page.reload();
  await expect(page.locator("[data-row-id]")).toHaveCount(2);

  await auditBothThemes(page, "collection table");
});

test("the settings pages pass axe in both themes", async ({ page }) => {
  for (const route of ["/settings/general", "/settings/retention"]) {
    await page.goto(route);
    await expect(page.locator("form").first()).toBeVisible();
    await auditBothThemes(page, route);
  }
});

test("a published share page passes axe in both themes", async ({ page }) => {
  const pageId = await createPage(page, `A11y share ${Date.now()}`, {
    contentMd: "# Shared\n\nRendered server-side for anonymous readers.\n",
  });
  const published = await page.request.post("/api/v1/shares", {
    data: { pageId },
  });
  expect(published.ok()).toBeTruthy();
  const share = (await published.json()) as { url: string };

  // The share link is public; visit it without the session cookies by using
  // a fresh context.
  const context = await page.context().browser()!.newContext();
  const visitor = await context.newPage();
  try {
    await visitor.goto(share.url);
    await expect(visitor.locator(".share-title")).toBeVisible();
    await auditBothThemes(visitor, "share page");
  } finally {
    await context.close();
  }
});
