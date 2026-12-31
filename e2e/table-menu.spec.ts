import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";
import {
  createPage,
  editorBody,
  expectStored,
  openPage,
  stored,
} from "./editor-helpers";

/**
 * The Table row and Table column menus (specs/frontend.md §8.3, V1.1-T16b):
 * the row and column handles open them by mouse and by tap, Shift+F10 opens
 * the row menu by keyboard, items the editor cannot run are left out (the
 * header row), and viewers see no handles and no menu. Right-click over a
 * table keeps the browser's own menu.
 */

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

const TABLE = [
  "| Name | Value |",
  "| --- | --- |",
  "| a | 1 |",
  "| b | 2 |",
  "",
].join("\n");

async function tablePage(page: Page, title: string) {
  const pageId = await createPage(page, title, { contentMd: TABLE });
  await openPage(page, pageId);
  return pageId;
}

const rowHandle = (page: Page) => page.locator(".thicket-table-row-handle");
const colHandle = (page: Page) => page.locator(".thicket-table-col-handle");

test("the row handle opens the row menu and deletes the row (mouse)", async ({
  page,
}) => {
  const pageId = await tablePage(page, `Table row mouse ${Date.now()}`);
  await editorBody(page).getByText("b", { exact: true }).hover();
  await expect(rowHandle(page)).toBeVisible();
  await rowHandle(page).click();
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  // A body row of a multi-row table keeps insert, moves and delete.
  await expect(
    menu.getByRole("menuitem", { name: "Insert row above", exact: true }),
  ).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Insert row below", exact: true }),
  ).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Move row up", exact: true }),
  ).toBeVisible();
  // The last body row cannot move down.
  await expect(
    menu.getByRole("menuitem", { name: "Move row down", exact: true }),
  ).toHaveCount(0);
  await expect(
    menu.getByRole("menuitem", { name: "Delete row", exact: true }),
  ).toBeVisible();
  await menu.getByRole("menuitem", { name: "Delete row", exact: true }).click();
  await expect(menu).toBeHidden();
  await expectStored(page, pageId, "| a");
  // Row b is gone; the stored table pads its cells, hence the regex.
  await expect
    .poll(async () => (await stored(page, pageId)).contentMd, {
      timeout: 15_000,
    })
    .not.toMatch(/\|\s+b\s+\|/);
});

test("with two tables the row handle acts on its own table (R9-F02)", async ({ page }) => {
  const md = [
    "| A | B |",
    "| --- | --- |",
    "| a1 | 1 |",
    "| a2 | 2 |",
    "",
    "between",
    "",
    "| C | D |",
    "| --- | --- |",
    "| c1 | 3 |",
    "| c2 | 4 |",
    "",
  ].join("\n");
  const pageId = await createPage(page, `Table two ${Date.now()}`, { contentMd: md });
  await openPage(page, pageId);
  // The caret sits in the first table; hover a row of the second.
  await editorBody(page).getByText("a1", { exact: true }).click();
  await editorBody(page).getByText("c1", { exact: true }).hover();
  await expect(rowHandle(page)).toBeVisible();
  await rowHandle(page).click();
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await menu.getByRole("menuitem", { name: "Delete row", exact: true }).click();
  // The second table lost the hovered row; the first is untouched.
  await expect.poll(async () => (await stored(page, pageId)).contentMd).not.toContain("c1");
  expect((await stored(page, pageId)).contentMd).toContain("a1");
});

test("Shift+F10 opens the row menu and omits the header row's ops (keyboard)", async ({
  page,
}) => {
  await tablePage(page, `Table row keyboard ${Date.now()}`);
  // The caret in the header row: no insert above, no moves, no delete.
  await editorBody(page).getByText("Name").click();
  await page.keyboard.press("Shift+F10");
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Insert row below", exact: true }),
  ).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Insert row above", exact: true }),
  ).toHaveCount(0);
  await expect(
    menu.getByRole("menuitem", { name: "Move row up", exact: true }),
  ).toHaveCount(0);
  await expect(
    menu.getByRole("menuitem", { name: "Move row down", exact: true }),
  ).toHaveCount(0);
  await expect(
    menu.getByRole("menuitem", { name: "Delete row", exact: true }),
  ).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();
});

test("the column handle opens the column menu and aligns (mouse)", async ({
  page,
}) => {
  const pageId = await tablePage(page, `Table col mouse ${Date.now()}`);
  await editorBody(page).getByRole("cell", { name: "a" }).hover();
  await expect(colHandle(page)).toBeVisible();
  await colHandle(page).click();
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Align left", exact: true }),
  ).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Align center", exact: true }),
  ).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Align right", exact: true }),
  ).toBeVisible();
  // Column 0 of two: no move left.
  await expect(
    menu.getByRole("menuitem", { name: "Move column left", exact: true }),
  ).toHaveCount(0);
  await menu.getByRole("menuitem", { name: "Align center", exact: true }).click();
  await expect(menu).toBeHidden();
  // Column A of the delimiter row is centred (`:--:` and friends).
  await expectStored(page, pageId, /:-+:/);
});

test.describe("touch", () => {
  test.use({ hasTouch: true });

  test("tapping the row handle opens the row menu and inserts a row", async ({
    page,
  }) => {
    const pageId = await tablePage(page, `Table row touch ${Date.now()}`);
    await editorBody(page).getByText("b", { exact: true }).hover();
    await expect(rowHandle(page)).toBeVisible();
    const box = await rowHandle(page).boundingBox();
    expect(box).not.toBeNull();
    await page.touchscreen.tap(box!.x + box!.width / 2, box!.y + box!.height / 2);
    const menu = page.getByRole("menu");
    await expect(menu).toBeVisible();
    await menu
      .getByRole("menuitem", { name: "Insert row below", exact: true })
      .click();
    await expect(menu).toBeHidden();
    await expectStored(page, pageId, /\| b\s*\|\s*2\s*\|\n\|/);
  });

  test("tapping the column handle opens the column menu", async ({ page }) => {
    await tablePage(page, `Table col touch ${Date.now()}`);
    await editorBody(page).getByRole("cell", { name: "a" }).hover();
    await expect(colHandle(page)).toBeVisible();
    const box = await colHandle(page).boundingBox();
    expect(box).not.toBeNull();
    await page.touchscreen.tap(box!.x + box!.width / 2, box!.y + box!.height / 2);
    const menu = page.getByRole("menu");
    await expect(menu).toBeVisible();
    await expect(
      menu.getByRole("menuitem", { name: "Delete column", exact: true }),
    ).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(menu).toBeHidden();
  });
});

test("right-click over a table keeps the browser menu", async ({ page }) => {
  await tablePage(page, `Table right ${Date.now()}`);
  await editorBody(page)
    .getByText("a", { exact: true })
    .click({ button: "right" });
  await expect(page.getByRole("menu")).toBeHidden();
});

test("a viewer sees no table handles or menus", async ({ page }) => {
  // Roles are faked in the browser, as in block-menu.spec: a MEMBER who is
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
  await tablePage(page, `Table viewer ${Date.now()}`);
  await editorBody(page).getByText("a", { exact: true }).hover();
  await expect(rowHandle(page)).toBeHidden();
  await expect(colHandle(page)).toBeHidden();
  await editorBody(page).getByText("a", { exact: true }).click({ button: "right" });
  await expect(page.getByRole("menu")).toBeHidden();
});