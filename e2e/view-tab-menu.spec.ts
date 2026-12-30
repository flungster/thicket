import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * The collection View tab menu (specs/frontend.md §8.3 View tab): right
 * click, Shift+F10 and long press open the same menu; Duplicate copies the
 * view; Delete is not offered on the last view; viewers see no menu at all.
 */

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/** Creates a collection with the default view and opens it; returns the page id. */
async function collection(page: Page, name: string): Promise<string> {
  const stamp = Date.now();
  const space = (await (
    await page.request.post("/api/v1/spaces", {
      data: { name: `ViewMenus ${stamp}` },
    })
  ).json()) as { id: string };
  const leaf = (await (
    await page.request.post("/api/v1/pages", {
      data: { spaceId: space.id, title: `Coll ${stamp}`, contentMd: "" },
    })
  ).json()) as { id: string };
  const converted = await page.request.post(
    `/api/v1/pages/${leaf.id}/collection`,
  );
  expect(converted.ok()).toBeTruthy();
  await page.goto(`/p/${leaf.id}`);
  await expect(page.getByTestId("view-tabs")).toBeVisible({ timeout: 10_000 });
  return leaf.id;
}

/** Adds a second view through the API and waits for its tab. */
async function addView(page: Page, pageId: string, name: string) {
  const res = await page.request.post(`/api/v1/collections/${pageId}/views`, {
    data: { name, type: "TABLE" },
  });
  expect(res.ok()).toBeTruthy();
  // The page loaded before the view existed; refetch its views.
  await page.reload();
  await expect(page.getByTestId(`view-tab-${name}`)).toBeVisible({
    timeout: 10_000,
  });
}

test("the view tab menu opens by right click", async ({ page }) => {
  const pageId = await collection(page, `ViewRight ${Date.now()}`);
  await addView(page, pageId, "Grid");
  await page.getByTestId("view-tab-Grid").click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Rename" })).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Duplicate" })).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Delete" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();
});

test("the view tab menu opens with Shift+F10", async ({ page }) => {
  const pageId = await collection(page, `ViewKeys ${Date.now()}`);
  await addView(page, pageId, "Keys");
  await page.getByTestId("view-tab-Keys").focus();
  await page.keyboard.press("Shift+F10");
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Rename" })).toBeVisible();
});

test.describe("touch", () => {
  test.use({ hasTouch: true });

  test("the view tab menu opens by long press", async ({ page }) => {
    const pageId = await collection(page, `ViewLong ${Date.now()}`);
    await addView(page, pageId, "LongPress");
    const tab = page.getByTestId("view-tab-LongPress");
    const client = await page.context().newCDPSession(page);
    await tab.scrollIntoViewIfNeeded();
    const box = await tab.boundingBox();
    expect(box).not.toBeNull();
    await client.send("Input.dispatchTouchEvent", {
      type: "touchStart",
      touchPoints: [
        { x: box!.x + box!.width / 2, y: box!.y + box!.height / 2 },
      ],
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

test("Duplicate copies the view and opens the copy", async ({ page }) => {
  const pageId = await collection(page, `ViewDup ${Date.now()}`);
  await addView(page, pageId, "Copyable");
  await page.getByTestId("view-tab-Copyable").click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await menu.getByRole("menuitem", { name: "Duplicate" }).click();
  await expect(page.getByTestId("view-tab-Copyable (copy)")).toBeVisible({
    timeout: 10_000,
  });
  // The copy is the active tab.
  await expect(page.getByTestId("view-tab-Copyable (copy)")).toHaveAttribute(
    "aria-selected",
    "true",
  );
});

test("Delete removes the view but not the last one", async ({ page }) => {
  const pageId = await collection(page, `ViewDel ${Date.now()}`);
  await addView(page, pageId, "Doomed");
  await page.getByTestId("view-tab-Doomed").click({ button: "right" });
  let menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await menu.getByRole("menuitem", { name: "Delete" }).click();
  await expect(page.getByTestId("confirm-delete-view")).toBeVisible();
  await page.getByTestId("confirm-delete-view").click();
  await expect(page.getByTestId("view-tab-Doomed")).toHaveCount(0, {
    timeout: 10_000,
  });

  // One view left: its menu offers no Delete (FE§8.3).
  const only = page.getByTestId("view-tab-All");
  await only.click({ button: "right" });
  menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Delete" })).toHaveCount(0);
  await page.keyboard.press("Escape");
});

test("a viewer sees no view tab menu", async ({ page }) => {
  // Roles are faked in the browser, as in row-menu.spec.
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

  const pageId = await collection(page, `ViewView ${Date.now()}`);
  await addView(page, pageId, "Viewersees");
  await expect(
    page.getByRole("button", { name: /Actions for .* view/ }),
  ).toHaveCount(0);
  await page.getByTestId("view-tab-Viewersees").click({ button: "right" });
  await expect(page.getByRole("menu")).toBeHidden();
});
