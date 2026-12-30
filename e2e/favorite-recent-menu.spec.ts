import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * The sidebar Favorite and Recent menus (specs/frontend.md §8.3): every
 * entry point — right click, ⋯, Shift+F10, long press — opens the same
 * menu, and Shift+right-click keeps the browser's own.
 */

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

// The suite shares one database, so favorites made here are removed again:
// other specs assert on the state of the favorites list.
const favoriteIds: string[] = [];

test.afterEach(async ({ page }) => {
  for (const pageId of favoriteIds.splice(0)) {
    await page.request.delete(`/api/v1/me/favorites/${pageId}`);
  }
});

async function createPage(page: Page, title: string): Promise<string> {
  const space = await page.request.post("/api/v1/spaces", {
    data: { name: `E2E ${title}` },
  });
  expect(space.ok()).toBeTruthy();
  const { id: spaceId } = (await space.json()) as { id: string };
  const created = await page.request.post("/api/v1/pages", {
    data: { spaceId, title, contentMd: "" },
  });
  expect(created.ok()).toBeTruthy();
  return ((await created.json()) as { id: string }).id;
}

/** A favorited page, visible in the sidebar favorites list. */
async function favoritePage(page: Page, title: string) {
  const pageId = await createPage(page, title);
  const favorited = await page.request.put(`/api/v1/me/favorites/${pageId}`);
  expect(favorited.ok()).toBeTruthy();
  favoriteIds.push(pageId);
  await page.goto("/");
  const link = page
    .getByTestId("favorites-list")
    .getByRole("link", { name: title, exact: true });
  await expect(link).toBeVisible({ timeout: 10_000 });
  return link;
}

/** A viewed page, visible in the sidebar recent list. */
async function recentPage(page: Page, title: string) {
  const pageId = await createPage(page, title);
  await page.goto(`/p/${pageId}`);
  await expect(page.getByTestId("page-title")).toBeVisible({ timeout: 10_000 });
  await page.goto("/");
  const link = page
    .getByTestId("recent-list")
    .getByRole("link", { name: title, exact: true });
  await expect(link).toBeVisible({ timeout: 10_000 });
  return { pageId, link };
}

test("the favorite menu opens by right click", async ({ page }) => {
  const title = `FavRight ${Date.now()}`;
  const link = await favoritePage(page, title);
  await link.click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Open in new tab" }),
  ).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Copy link" })).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Remove from favorites" }),
  ).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();
});

test("the recent menu's ⋯ adds the page to favorites", async ({ page }) => {
  const title = `RecentAdd ${Date.now()}`;
  const { pageId, link } = await recentPage(page, title);
  favoriteIds.push(pageId);
  await link.hover();
  await page.getByRole("button", { name: `Actions for ${title}` }).click();
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await menu.getByRole("menuitem", { name: "Add to favorites" }).click();
  // The favorites list picks the page up.
  await expect(
    page
      .getByTestId("favorites-list")
      .getByRole("link", { name: title, exact: true }),
  ).toBeVisible({ timeout: 10_000 });
});

test("the favorite menu opens with Shift+F10", async ({ page }) => {
  const title = `FavKeys ${Date.now()}`;
  const link = await favoritePage(page, title);
  await link.focus();
  await page.keyboard.press("Shift+F10");
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Remove from favorites" }),
  ).toBeVisible();
});

test.describe("touch", () => {
  test.use({ hasTouch: true });

  test("the recent menu opens by long press", async ({ page }) => {
    const title = `RecentLong ${Date.now()}`;
    const { link } = await recentPage(page, title);
    const client = await page.context().newCDPSession(page);
    // The touch coordinates are absolute, so the row must be on screen.
    await link.scrollIntoViewIfNeeded();
    const box = await link.boundingBox();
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

test("Shift+right-click keeps the browser menu", async ({ page }) => {
  const title = `FavShift ${Date.now()}`;
  const link = await favoritePage(page, title);
  await link.click({ button: "right", modifiers: ["Shift"] });
  await expect(page.getByRole("menu")).toBeHidden();
});
