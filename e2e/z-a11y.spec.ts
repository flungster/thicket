import AxeBuilder from "@axe-core/playwright";
import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";
import {
  createPage,
  editorBody,
  openPage,
} from "./editor-helpers";

/**
 * Accessibility pass (implementation-plan M7-T07, FE§7) for the signed-in
 * screens: the page screen, the collection table, the settings pages and a
 * published share page -- each audited with @axe-core/playwright in light
 * and dark themes. The filename keeps it after auth.spec.ts, which runs the
 * one-shot setup and leaves the cached session the signIn helper reuses.
 *
 * The done-when is "no serious or critical violations".
 */

async function auditA11y(page: Page, label: string, scope?: string) {
  const builder = new AxeBuilder({ page });
  if (scope) builder.include(scope);
  const results = await builder.analyze();
  const blocking = results.violations.filter(
    (violation) =>
      violation.impact === "serious" || violation.impact === "critical",
  );
  expect(blocking, `${label}: ${JSON.stringify(blocking, null, 2)}`).toEqual(
    [],
  );
}

/** Audits the current page in both themes; the app follows the OS theme.
 * `rendered` waits for what is to be audited: an audit straight after the
 * reload would pass on a page that is still loading (R9-F49). */
async function auditBothThemes(
  page: Page,
  label: string,
  rendered?: () => Promise<void>,
) {
  for (const colorScheme of ["light", "dark"] as const) {
    await page.emulateMedia({ colorScheme });
    await page.reload();
    await rendered?.();
    await auditA11y(page, `${label} (${colorScheme})`);
  }
}

test.beforeEach(async ({ page }) => {
  // The default theme is dark (FE§4) and emulateMedia only reaches the app
  // while the theme is `system`; without a stored choice both audits below
  // would audit dark twice. The published share page in its own context keeps
  // its own styles and follows the OS directly, so it needs no stored theme.
  await page.addInitScript(() => localStorage.setItem("thicket.theme", "system"));
  await signIn(page);
});

test("the page screen passes axe in both themes", async ({ page }) => {
  const pageId = await createPage(page, `A11y page ${Date.now()}`, {
    contentMd: "# Heading\n\nSome **body** text with a [link](/).\n",
  });
  await openPage(page, pageId);
  await auditBothThemes(page, "page screen", () =>
    expect(editorBody(page)).toContainText("body"),
  );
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

  await auditBothThemes(page, "collection table", () =>
    expect(page.locator("[data-row-id]")).toHaveCount(2),
  );
});

test("the settings pages pass axe in both themes", async ({ page }) => {
  for (const route of ["/settings/general", "/settings/retention"]) {
    await page.goto(route);
    await auditBothThemes(page, route, () =>
      expect(page.locator("form").first()).toBeVisible(),
    );
  }
});

test("the editor menus pass axe in both themes", async ({ page }) => {
  // The V1.1 menus (implementation-plan V1.1-T17): the Block menu and the
  // table row and column menus, open, in both themes. The audit is scoped
  // to the open menu: while it is up, Radix marks the rest of the document
  // aria-hidden (standard modal behaviour), and the sidebar's links under it
  // would fail aria-hidden-focus through no fault of the menu.
  const pageId = await createPage(page, `A11y menus ${Date.now()}`, {
    contentMd: [
      "Body text.",
      "",
      "| Name | Value |",
      "| --- | --- |",
      "| a | 1 |",
      "",
    ].join("\n"),
  });
  for (const colorScheme of ["light", "dark"] as const) {
    await page.emulateMedia({ colorScheme });
    await openPage(page, pageId);
    await editorBody(page).getByText("Body text.").click({ button: "right" });
    await expect(page.getByRole("menu")).toBeVisible();
    await auditA11y(page, `block menu (${colorScheme})`, '[role="menu"]');
    await page.keyboard.press("Escape");
    await expect(page.getByRole("menu")).toBeHidden();
    await editorBody(page).getByText("a", { exact: true }).hover();
    const rowHandle = page.locator(".thicket-table-row-handle");
    await expect(rowHandle).toBeVisible();
    await rowHandle.click();
    await expect(page.getByRole("menu")).toBeVisible();
    await auditA11y(page, `table row menu (${colorScheme})`, '[role="menu"]');
    await page.keyboard.press("Escape");
    await expect(page.getByRole("menu")).toBeHidden();
    // The row click dispatched a selection change, which hides the handles;
    // hover the cell again to show the pair before reaching for the column
    // handle.
    await editorBody(page).getByText("a", { exact: true }).hover();
    const colHandle = page.locator(".thicket-table-col-handle");
    await expect(colHandle).toBeVisible();
    await colHandle.click();
    await expect(page.getByRole("menu")).toBeVisible();
    await auditA11y(page, `table column menu (${colorScheme})`, '[role="menu"]');
    await page.keyboard.press("Escape");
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
