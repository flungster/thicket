import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * The sidebar Space menu (specs/frontend.md §8.3 Space): right click, ⋯,
 * Shift+F10 and long press open the same menu, Shift+right-click keeps the
 * browser's own, and viewers see only Export.
 */

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/** Creates a space and returns its sidebar row link. */
async function spaceRow(page: Page) {
  const name = `SpaceMenus ${Date.now()}`;
  const space = (await (
    await page.request.post("/api/v1/spaces", { data: { name } })
  ).json()) as { id: string };
  await page.goto("/");
  const link = page.getByRole("link", { name, exact: true });
  await expect(link).toBeVisible();
  return { name, space, link };
}

test("context menu dialogs leave the app clickable", async ({ page }) => {
  // R9-F01: opening a dialog from the right-click menu used to leave body
  // with pointer-events none until reload.
  const { name, space, link } = await spaceRow(page);
  for (const item of ["Settings", "Export", "Import"]) {
    await link.click({ button: "right" });
    await page.getByRole("menuitem", { name: item, exact: true }).click();
    await expect(page.getByRole("dialog")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect.poll(() => page.evaluate(() => document.body.style.pointerEvents), { message: item }).not.toBe("none");
  }
});

test("the space menu opens by right click", async ({ page }) => {
  const { name, link } = await spaceRow(page);
  await link.click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "New page" })).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "New collection" }),
  ).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Export" })).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Settings" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();
});

test("the space menu opens by the ⋯ button", async ({ page }) => {
  const { name } = await spaceRow(page);
  await page.getByRole("button", { name: `Actions for ${name}` }).click();
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Import" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();
});

test("the space menu opens with Shift+F10", async ({ page }) => {
  const { link } = await spaceRow(page);
  await link.focus();
  await page.keyboard.press("Shift+F10");
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "New page" })).toBeVisible();
});

test.describe("touch", () => {
  test.use({ hasTouch: true });

  test("the space menu opens by long press", async ({ page }) => {
    const { link } = await spaceRow(page);
    const client = await page.context().newCDPSession(page);
    // The suite leaves many spaces behind, so the row may be scrolled out
    // of the sidebar; the touch coordinates are absolute.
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
  const { link } = await spaceRow(page);
  await link.click({ button: "right", modifiers: ["Shift"] });
  // The app menu must stay closed; the browser shows its own, which
  // Playwright cannot observe.
  await expect(page.getByRole("menu")).toBeHidden();
});

test("a viewer sees only Export", async ({ page }) => {
  // Roles are faked in the browser, as in page-menu.spec: a MEMBER who is
  // VIEWER in the space cannot edit and does not manage it. Only GETs are
  // rewritten; the setup POST goes through untouched. A fetch the app
  // cancelled itself falls through instead of failing the test.
  await page.route("**/api/v1/me", async (route) => {
    if (route.request().method() !== "GET") return route.fallback();
    try {
      const response = await route.fetch();
      await route.fulfill({
        json: { ...(await response.json()), role: "MEMBER" },
      });
    } catch {
      await route.fallback();
    }
  });
  await page.route("**/api/v1/spaces", async (route) => {
    if (route.request().method() !== "GET") return route.fallback();
    try {
      const response = await route.fetch();
      const body = (await response.json()) as { items?: object[] };
      if (!Array.isArray(body.items)) return route.fulfill({ response });
      await route.fulfill({
        json: {
          items: body.items.map((item) => ({ ...item, myRole: "VIEWER" })),
        },
      });
    } catch {
      await route.fallback();
    }
  });

  const { link } = await spaceRow(page);
  await link.click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Export" })).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "New page" })).toBeHidden();
  await expect(
    menu.getByRole("menuitem", { name: "New collection" }),
  ).toBeHidden();
  await expect(menu.getByRole("menuitem", { name: "Import" })).toBeHidden();
  await expect(menu.getByRole("menuitem", { name: "Settings" })).toBeHidden();
});
