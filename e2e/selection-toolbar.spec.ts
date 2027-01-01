import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";
import {
  createPage,
  editorBody,
  expectStored,
  openPage,
} from "./editor-helpers";

/**
 * The selection toolbar (specs/frontend.md §8.4): it appears above the
 * selected editor text with the marks and Turn into, and hides when nothing
 * is selected or the view is read-only.
 */

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

async function toolbarPage(page: Page, title: string) {
  const pageId = await createPage(page, title, {
    contentMd: "Bold the word.\n",
  });
  await openPage(page, pageId);
  return pageId;
}

const toolbar = (page: Page) => page.getByTestId("selection-toolbar");

test("the toolbar bolds a word and turns its block into a heading", async ({
  page,
}) => {
  const pageId = await toolbarPage(page, `Toolbar ${Date.now()}`);
  // Before bolding there is no "Bold" element of its own; a double click
  // near the left edge lands inside the first word.
  const paragraph = editorBody(page).getByText("Bold the word.");
  await paragraph.dblclick({ position: { x: 10, y: 8 } });
  await expect(toolbar(page)).toBeVisible();
  await toolbar(page).getByRole("button", { name: "Bold" }).click();
  await expectStored(page, pageId, "**Bold** the word.");
  // The toolbar stays while the selection is still there; reselect the now
  // distinct word and turn the block into a heading.
  await editorBody(page).getByText("Bold", { exact: true }).dblclick();
  await toolbar(page).getByRole("button", { name: "Turn into" }).click();
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await menu.getByRole("menuitem", { name: "Heading 2" }).click();
  await expectStored(page, pageId, /^## \*\*Bold\*\* the word\.$/m);
  await expect(
    editorBody(page).getByRole("heading", { level: 2, name: /Bold the word/ }),
  ).toBeVisible();
});

test("the toolbar leaves out Turn into inside a table cell (R9-F03)", async ({
  page,
}) => {
  const md = ["| Name | Value |", "| --- | --- |", "| cell one | two |"].join(
    "\n",
  );
  const pageId = await createPage(page, `Toolbar table ${Date.now()}`, {
    contentMd: md,
  });
  await openPage(page, pageId);
  // Select a word inside the cell.
  await editorBody(page).getByText("one").dblclick();
  await expect(toolbar(page)).toBeVisible();
  // The marks stay, but Turn into is left out: turn-into declines in tables.
  await expect(
    toolbar(page).getByRole("button", { name: "Bold" }),
  ).toBeVisible();
  await expect(
    toolbar(page).getByRole("button", { name: "Turn into" }),
  ).toBeHidden();
});

test("scrolling hides the fixed toolbar (R9-F22)", async ({ page }) => {
  const lines = [
    "First line.",
    ...Array.from({ length: 40 }, (_, i) => `Line ${i + 2}.`),
  ].join("\n\n");
  const pageId = await createPage(page, `Toolbar scroll ${Date.now()}`, {
    contentMd: lines,
  });
  await openPage(page, pageId);

  // Double click the first word: the toolbar renders near the top.
  const paragraph = editorBody(page).getByText("First line.");
  await paragraph.dblclick({ position: { x: 10, y: 8 } });
  await expect(toolbar(page)).toBeVisible();

  // The toolbar is fixed and only re-reports on selection change, so it
  // hides when scrolling moves the page away from its position (R9-F22).
  await page.evaluate(() => {
    document.querySelector("main")?.scrollBy({ top: 600 });
  });
  await expect(toolbar(page)).toBeHidden();
});

test("the toolbar hides when the selection collapses", async ({ page }) => {
  await toolbarPage(page, `Toolbar hidden ${Date.now()}`);
  const paragraph = editorBody(page).getByText("Bold the word.");
  await paragraph.dblclick({ position: { x: 10, y: 8 } });
  await expect(toolbar(page)).toBeVisible();
  await paragraph.click({ position: { x: 2, y: 8 } });
  await expect(toolbar(page)).toBeHidden();
});

test("a viewer sees no toolbar", async ({ page }) => {
  // Roles are faked in the browser, as in page-menu.spec: a MEMBER who is
  // VIEWER in the space cannot edit.
  await page.route("**/api/v1/me", async (route) => {
    const response = await route.fetch();
    await route.fulfill({
      json: { ...(await response.json()), role: "MEMBER" },
    });
  });
  await page.route("**/api/v1/spaces", async (route) => {
    const response = await route.fetch();
    const { items } = (await response.json()) as { items: object[] };
    await route.fulfill({
      json: {
        items: items.map((item) => ({ ...item, myRole: "VIEWER" })),
      },
    });
  });
  await toolbarPage(page, `Toolbar viewer ${Date.now()}`);
  await editorBody(page)
    .getByText("Bold the word.")
    .dblclick({ position: { x: 10, y: 8 } });
  await expect(toolbar(page)).toBeHidden();
});

test("Turn into leaves out Code block in a list (Q-044)", async ({ page }) => {
  const pageId = await createPage(page, `Toolbar list ${Date.now()}`, {
    contentMd: "- item\n\nplain\n",
  });
  await openPage(page, pageId);
  for (const [text, offered] of [
    ["item", false],
    ["plain", true],
  ] as const) {
    await editorBody(page).getByText(text, { exact: true }).dblclick();
    await toolbar(page).getByRole("button", { name: "Turn into" }).click();
    await expect(page.getByRole("menuitem", { name: "Quote" })).toBeVisible();
    await expect(
      page.getByRole("menuitem", { name: "Code block" }),
    ).toHaveCount(offered ? 1 : 0);
    await page.keyboard.press("Escape");
    await expect(page.getByRole("menu")).toBeHidden();
  }
});
