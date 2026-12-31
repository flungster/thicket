import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * The TopBar page menu (specs/frontend.md §8.3 Page): the ⋯ renders the Page
 * menu with History after Move to; right click, Shift+F10 and long press
 * open the same menu, and History opens the history drawer.
 */

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/** Creates a page and opens it; returns the page. */
async function openPage(page: Page, title: string): Promise<string> {
  const space = await page.request.post("/api/v1/spaces", {
    data: { name: `E2E ${title}` },
  });
  expect(space.ok()).toBeTruthy();
  const { id: spaceId } = (await space.json()) as { id: string };
  const created = await page.request.post("/api/v1/pages", {
    data: { spaceId, title, contentMd: "" },
  });
  expect(created.ok()).toBeTruthy();
  const { id } = (await created.json()) as { id: string };
  await page.goto(`/p/${id}`);
  await expect(page.getByTestId("page-title")).toBeVisible({ timeout: 10_000 });
  return id;
}

test("the TopBar menu opens by the ⋯ button", async ({ page }) => {
  await openPage(page, `TopDots ${Date.now()}`);
  await page.getByTestId("page-menu-button").click();
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Open in new tab" }),
  ).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Delete" })).toBeVisible();
});

test("History comes after Move to", async ({ page }) => {
  await openPage(page, `TopOrder ${Date.now()}`);
  await page.getByTestId("page-menu-button").click();
  const names = await page
    .getByRole("menu")
    .getByRole("menuitem")
    .allInnerTexts();
  const moveAt = names.findIndex((name) => name.trim() === "Move to");
  // History now carries its shortcut (V1.1-T19): "History Ctrl ⇧ H".
  const historyAt = names.findIndex((name) =>
    name.trim().startsWith("History"),
  );
  expect(moveAt).toBeGreaterThanOrEqual(0);
  expect(historyAt).toBe(moveAt + 1);
});

test("the TopBar menu opens by right click on the ⋯", async ({ page }) => {
  await openPage(page, `TopRight ${Date.now()}`);
  await page.getByTestId("page-menu-button").click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Copy link" })).toBeVisible();
});

test("the TopBar menu opens with Shift+F10", async ({ page }) => {
  await openPage(page, `TopKeys ${Date.now()}`);
  await page.getByTestId("page-menu-button").focus();
  await page.keyboard.press("Shift+F10");
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: /^History/ })).toBeVisible();
});

test.describe("touch", () => {
  test.use({ hasTouch: true });

  test("the TopBar menu opens by long press", async ({ page }) => {
    await openPage(page, `TopLong ${Date.now()}`);
    const button = page.getByTestId("page-menu-button");
    const client = await page.context().newCDPSession(page);
    const box = await button.boundingBox();
    expect(box).not.toBeNull();
    await client.send("Input.dispatchTouchEvent", {
      type: "touchStart",
      touchPoints: [
        { x: box!.x + box!.width / 2, y: box!.y + box!.height / 2 },
      ],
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

test("History opens the drawer", async ({ page }) => {
  await openPage(page, `TopHistory ${Date.now()}`);
  await page.getByTestId("page-menu-button").click();
  await page
    .getByRole("menu")
    .getByRole("menuitem", { name: /^History/ })
    .click();
  await expect(page.getByTestId("history-list")).toBeVisible({
    timeout: 10_000,
  });
});

test("Rename focuses the title after the menu closes (R9-F06)", async ({
  page,
}) => {
  await openPage(page, `TopRename ${Date.now()}`);
  await page.getByTestId("page-menu-button").click();
  await page.getByRole("menuitem", { name: "Rename" }).click();
  // The menu lets go of focus before the title takes it.
  await expect(page.getByRole("menu")).toHaveCount(0);
  await expect(page.getByTestId("page-title")).toBeFocused();
});
