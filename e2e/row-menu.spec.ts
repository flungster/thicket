import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * The collection Row menu (specs/frontend.md §8.3 Row): right click,
 * Shift+F10 and long press open the same menu; Delete removes the row from
 * the view; viewers see no edit actions.
 */

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/** Creates a collection with one row and opens it; returns the row. */
async function collectionRow(page: Page, title: string) {
  const stamp = Date.now();
  const space = (await (
    await page.request.post("/api/v1/spaces", {
      data: { name: `RowMenus ${stamp}` },
    })
  ).json()) as { id: string };
  const collection = (await (
    await page.request.post("/api/v1/pages", {
      data: { spaceId: space.id, title: `Coll ${stamp}`, contentMd: "" },
    })
  ).json()) as { id: string };
  const converted = await page.request.post(
    `/api/v1/pages/${collection.id}/collection`,
  );
  expect(converted.ok()).toBeTruthy();
  const row = (await (
    await page.request.post("/api/v1/pages", {
      data: {
        spaceId: space.id,
        parentId: collection.id,
        title,
        contentMd: "",
      },
    })
  ).json()) as { id: string };
  await page.goto(`/p/${collection.id}`);
  const tr = page.locator(`[data-row-id="${row.id}"]`);
  await expect(tr).toBeVisible({ timeout: 10_000 });
  return { tr, rowId: row.id };
}

test("the row menu opens by right click", async ({ page }) => {
  const title = `RowRight ${Date.now()}`;
  const { tr } = await collectionRow(page, title);
  await tr.click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Open", exact: true }),
  ).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Open in new tab" }),
  ).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Copy link" })).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Delete" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();
});

test("the ⋯ button opens the same menu (R9-F24)", async ({ page }) => {
  const title = `RowBtn ${Date.now()}`;
  await collectionRow(page, title);
  await page.getByTestId("row-menu-button").click();
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  for (const name of ["Open", "Copy link", "Duplicate", "Delete"]) {
    await expect(menu.getByRole("menuitem", { name, exact: true })).toBeVisible();
  }
  await page.keyboard.press("Escape");
});

test("the row menu opens with Shift+F10", async ({ page }) => {
  const title = `RowKeys ${Date.now()}`;
  const { tr } = await collectionRow(page, title);
  // The row itself is not focusable; the title link inside it is.
  await tr.getByRole("link").first().focus();
  await page.keyboard.press("Shift+F10");
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Delete" })).toBeVisible();
});

test.describe("touch", () => {
  test.use({ hasTouch: true });

  test("the row menu opens by long press", async ({ page }) => {
    const title = `RowLong ${Date.now()}`;
    const { tr } = await collectionRow(page, title);
    const client = await page.context().newCDPSession(page);
    await tr.scrollIntoViewIfNeeded();
    const box = await tr.boundingBox();
    expect(box).not.toBeNull();
    await client.send("Input.dispatchTouchEvent", {
      type: "touchStart",
      touchPoints: [{ x: box!.x + 40, y: box!.y + box!.height / 2 }],
    });
    // The menu opens after a 700ms hold (FE§8.2).
    const menu = page.getByRole("menu");
    await expect(menu).toBeVisible({ timeout: 3_000 });
    await client.send("Input.dispatchTouchEvent", {
      type: "touchEnd",
      touchPoints: [],
    });
  });
});

test("Delete removes the row from the view", async ({ page }) => {
  const title = `RowDel ${Date.now()}`;
  const { tr, rowId } = await collectionRow(page, title);
  await tr.click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await menu.getByRole("menuitem", { name: "Delete" }).click();
  await expect(page.locator(`[data-row-id="${rowId}"]`)).toHaveCount(0, {
    timeout: 10_000,
  });
});

test("Delete offers Undo in a toast and puts the row back (V1.1-T22)", async ({
  page,
}) => {
  const title = `RowUndo ${Date.now()}`;
  const { tr, rowId } = await collectionRow(page, title);

  await tr.click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await menu.getByRole("menuitem", { name: "Delete" }).click();

  // The row is gone from the view...
  await expect(page.locator(`[data-row-id="${rowId}"]`)).toHaveCount(0, {
    timeout: 10_000,
  });

  // ...and the toast offers Undo (FE§8.5): it restores from trash.
  const undo = page.getByRole("button", { name: "Undo", exact: true });
  await expect(undo).toBeVisible();
  await undo.click();

  const restored = page.locator(`[data-row-id="${rowId}"]`);
  await expect(restored).toBeVisible({ timeout: 10_000 });
});

test("a viewer sees no edit actions", async ({ page }) => {
  // Roles are faked in the browser, as in page-menu.spec.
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

  const title = `RowView ${Date.now()}`;
  const { tr } = await collectionRow(page, title);
  await tr.click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Open in new tab" }),
  ).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Delete" })).toBeHidden();
});
