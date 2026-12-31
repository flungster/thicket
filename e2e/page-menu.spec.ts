import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * The sidebar page menu (specs/frontend.md §8): every entry point — right
 * click, ⋯, Shift+F10, long press — opens the same menu, Shift+right-click
 * keeps the browser's own, and viewers see no edit actions.
 */

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/** Creates a space with one page and returns the sidebar row. */
async function pageRow(page: Page, title: string) {
  const stamp = Date.now();
  const name = `Menus ${stamp}`;
  const space = await (
    await page.request.post("/api/v1/spaces", { data: { name } })
  ).json() as { id: string };
  const res = await page.request.post("/api/v1/pages", {
    data: { spaceId: space.id, title },
  });
  expect(res.ok()).toBeTruthy();
  await page.goto("/");
  // The sidebar lists the space collapsed; open it to reach the tree.
  await page.getByRole("button", { name: `Expand ${name}` }).click();
  const row = page.getByRole("treeitem", { name: title });
  await expect(row).toBeVisible();
  return row;
}

test("the page menu opens by right click", async ({ page }) => {
  const title = `Right ${Date.now()}`;
  const row = await pageRow(page, title);
  await row.click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Rename" })).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Open in new tab" }),
  ).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();
});

test("the page menu opens by the ⋯ button", async ({ page }) => {
  const title = `Dots ${Date.now()}`;
  const row = await pageRow(page, title);
  await row.hover();
  await row
    .getByRole("button", { name: `Actions for ${title}` })
    .click();
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Delete" })).toBeVisible();
});

test("the page menu opens with Shift+F10", async ({ page }) => {
  const title = `Keys ${Date.now()}`;
  const row = await pageRow(page, title);
  await row.focus();
  await page.keyboard.press("Shift+F10");
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Copy link" }),
  ).toBeVisible();
});

test.describe("touch", () => {
  test.use({ hasTouch: true });

  test("the page menu opens by long press", async ({ page }) => {
    const title = `Long ${Date.now()}`;
    const row = await pageRow(page, title);
    const client = await page.context().newCDPSession(page);
    const box = await row.boundingBox();
    expect(box).not.toBeNull();
    const x = box!.x + box!.width / 2;
    const y = box!.y + box!.height / 2;
    await client.send("Input.dispatchTouchEvent", {
      type: "touchStart",
      touchPoints: [{ x, y }],
    });
    // The trigger opens after a 700ms hold (FE§8.2).
    const menu = page.getByRole("menu");
    await expect(menu).toBeVisible({ timeout: 3_000 });
    await client.send("Input.dispatchTouchEvent", {
      type: "touchEnd",
      touchPoints: [],
    });
  });
});

test("Shift+right-click keeps the browser menu", async ({ page }) => {
  const title = `Shift ${Date.now()}`;
  const row = await pageRow(page, title);
  await row.click({ button: "right", modifiers: ["Shift"] });
  // The app menu must stay closed; the browser shows its own, which
  // Playwright cannot observe.
  await expect(page.getByRole("menu")).toBeHidden();
});

test("context menu dialogs leave the app clickable", async ({ page }) => {
  // R9-F01: opening a dialog from the right-click menu used to leave body
  // with pointer-events none until reload.
  const stamp = Date.now();
  const space = (await (
    await page.request.post("/api/v1/spaces", { data: { name: `Dialog ${stamp}` } })
  ).json()) as { id: string };
  const created = await page.request.post("/api/v1/pages", { data: { spaceId: space.id, title: "R9Page" } });
  const id = ((await created.json()) as { id: string }).id;
  for (const item of ["Move to", "Export", "Import"]) {
    await page.goto(`/p/${id}`);
    const row = page.locator(`[data-space-id="${space.id}"] [data-page-id="${id}"]`);
    await row.click({ button: "right" });
    await page.getByRole("menuitem", { name: item, exact: true }).click();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect.poll(() => page.evaluate(() => document.body.style.pointerEvents), { message: item }).not.toBe("none");
  }
});

test("Turn back into page from the context menu leaves the app clickable", async ({ page }) => {
  const stamp = Date.now();
  const space = (await (
    await page.request.post("/api/v1/spaces", { data: { name: `Back ${stamp}` } })
  ).json()) as { id: string };
  const created = await page.request.post("/api/v1/pages", { data: { spaceId: space.id, title: "R9Back" } });
  const id = ((await created.json()) as { id: string }).id;
  // Make it a collection so the menu lists "Turn back into page".
  await page.request.post(`/api/v1/pages/${id}/collection`);
  await page.goto(`/p/${id}`);
  const row = page.locator(`[data-space-id="${space.id}"] [data-page-id="${id}"]`);
  await row.click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await page.getByRole("menuitem", { name: "Turn back into page", exact: true }).click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect.poll(() => page.evaluate(() => document.body.style.pointerEvents)).not.toBe("none");
});

test("a viewer sees no edit actions", async ({ page }) => {
  // Members arrive with M4, so the roles are faked in the browser, as in
  // read-only.spec: a MEMBER who is VIEWER in the space cannot edit.
  await page.route("**/api/v1/me", async (route) => {
    const response = await route.fetch();
    await route.fulfill({ json: { ...(await response.json()), role: "MEMBER" } });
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

  const title = `Viewer ${Date.now()}`;
  const row = await pageRow(page, title);
  await row.click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Open in new tab" }),
  ).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Rename" })).toBeHidden();
  await expect(
    menu.getByRole("menuitem", { name: "Add subpage" }),
  ).toBeHidden();
  await expect(menu.getByRole("menuitem", { name: "Move to" })).toBeHidden();
  await expect(menu.getByRole("menuitem", { name: "Delete" })).toBeHidden();
});