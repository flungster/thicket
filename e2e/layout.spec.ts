import { expect, test } from "@playwright/test";
import { signIn } from "./helpers";
import { createPage, createSpace, openPage } from "./editor-helpers";

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

test("the page screen shows where the page is", async ({ page }) => {
  const space = await createSpace(page, `Crumbs ${Date.now()}`);
  const create = async (title: string, parentId?: string) => {
    const res = await page.request.post("/api/v1/pages", {
      data: { spaceId: space.id, title, parentId },
    });
    return ((await res.json()) as { id: string }).id;
  };
  const parent = await create("Parent");
  const child = await create("Child", parent);
  await openPage(page, child);

  const trail = page.getByTestId("breadcrumb");
  await expect(trail).toContainText(new RegExp(`${space.name}.*Parent.*Child`));
  await expect(trail.getByRole("link", { name: space.name })).toHaveAttribute(
    "href",
    `/s/${space.slug}`,
  );
  await trail.getByRole("link", { name: "Parent" }).click();
  await expect(page).toHaveURL(`/p/${parent}`);
});

test("the sidebar can be resized within its limits", async ({ page }) => {
  await page.goto("/");
  const sidebar = page.getByTestId("sidebar");
  const handle = page.getByRole("separator", { name: "Resize sidebar" });
  const width = async () => (await sidebar.boundingBox())?.width;
  expect(await width()).toBe(260);

  const box = (await handle.boundingBox())!;
  await page.mouse.move(box.x + box.width / 2, box.y + 100);
  await page.mouse.down();
  await page.mouse.move(340, box.y + 100);
  await page.mouse.up();
  expect(await width()).toBeGreaterThan(320);
  await page.reload();
  expect(await width()).toBeGreaterThan(320);

  await handle.focus();
  await page.keyboard.press("End");
  expect(await width()).toBe(420);
  await page.keyboard.press("Home");
  expect(await width()).toBe(200);
  await page.keyboard.press("ArrowRight");
  expect(await width()).toBe(210);
});

test("icon buttons show their tooltip on keyboard focus (V1.2-T10a)", async ({
  page,
}) => {
  const pageId = await createPage(page, `Tooltip ${Date.now()}`);
  await openPage(page, pageId);

  const star = page.getByTestId("favorite-toggle");
  await star.focus();
  const tooltip = page.getByRole("tooltip");
  await expect(tooltip).toContainText("Favorite");

  // Escape dismisses the tip (Radix Tooltip's own key handling).
  await page.keyboard.press("Escape");
  await expect(tooltip).toBeHidden();
});

test("home goes back to the last visited page", async ({ page }) => {
  const pageId = await createPage(page, `Last visited ${Date.now()}`);
  await openPage(page, pageId);
  await page.goto("/");
  await expect(page).toHaveURL(`/p/${pageId}`);
});

test("a space home shows root pages with counts and recent cards", async ({
  page,
}) => {
  const space = await createSpace(page, `Home ${Date.now()}`);
  const create = async (title: string, parentId?: string) => {
    const res = await page.request.post("/api/v1/pages", {
      data: { spaceId: space.id, title, parentId },
    });
    return ((await res.json()) as { id: string }).id;
  };
  const root = await create("Root page");
  const child = await create("Visited child", root);
  await openPage(page, child);
  await page.goto(`/s/${space.slug}`);

  // The hero: name and description; the recent cards come from the space
  // recent endpoint and carry the title as a link.
  await expect(page.getByTestId("space-title")).toHaveText(space.name);
  const recent = page.getByTestId("space-recent");
  await expect(
    recent.getByRole("link", { name: /Visited child/ }),
  ).toBeVisible();
  await expect(recent.getByRole("link", { name: /Root page/ })).toBeVisible();

  // The tree's top level: one root, with its subpage count.
  const roots = page.getByTestId("space-root-pages");
  await expect(roots.getByRole("link", { name: "Root page" })).toBeVisible();
  await expect(roots.getByText("1 page")).toBeVisible();

  // The find field opens the quick switcher limited to this space.
  await page.getByTestId("space-find-field").click();
  await expect(page.getByTestId("quick-switcher")).toBeVisible();
});

test("the space home's + creates a root page", async ({ page }) => {
  const space = await createSpace(page, `Plus ${Date.now()}`);
  await page.goto(`/s/${space.slug}`);
  await page.getByTestId("space-new-page-button").click();
  await expect(page).toHaveURL(/\/p\/[0-9a-f-]+$/);
  const roots = await page.request.get(`/api/v1/spaces/${space.id}/tree`);
  const items = ((await roots.json()) as { items: { title: string }[] }).items;
  expect(items).toHaveLength(1);
  expect(items[0].title).toBe("Untitled");
});

test("a page can be moved from its tree menu", async ({ page }) => {
  const stamp = Date.now();
  const from = await createSpace(page, `From ${stamp}`);
  const to = await createSpace(page, `To ${stamp}`);
  const create = async (spaceId: string, title: string) => {
    const res = await page.request.post("/api/v1/pages", {
      data: { spaceId, title },
    });
    return ((await res.json()) as { id: string }).id;
  };
  // Each is the first page of its space, so both hold the same position.
  const moved = await create(from.id, `Mover ${stamp}`);
  const target = await create(to.id, `Target ${stamp}`);
  const where = async () => {
    const res = await page.request.get(`/api/v1/pages/${moved}`);
    const { spaceId, parentId } = (await res.json()) as {
      spaceId: string;
      parentId: string | null;
    };
    return { spaceId, parentId: parentId ?? null };
  };
  await openPage(page, moved);

  const moveTo = async () => {
    const row = page.getByRole("treeitem", { name: `Mover ${stamp}` });
    await row.hover();
    await row
      .getByRole("button", { name: `Actions for Mover ${stamp}` })
      .click();
    await page.getByRole("menuitem", { name: "Move to" }).click();
  };
  await moveTo();
  await page
    .getByRole("textbox", { name: "Find a page" })
    .fill(`Target ${stamp}`);
  await page.getByRole("button", { name: `Target ${stamp}` }).click();
  await expect.poll(where).toEqual({ spaceId: to.id, parentId: target });
  await expect(page.getByTestId("breadcrumb")).toContainText(`Target ${stamp}`);

  await page
    .getByRole("treeitem", { name: `Target ${stamp}` })
    .getByRole("button", { name: "Expand" })
    .click();
  await moveTo();
  await page.getByRole("button", { name: `Top level of ${from.name}` }).click();
  await expect.poll(where).toEqual({ spaceId: from.id, parentId: null });
});

test("the workspace menu carries the workspace name", async ({ page }) => {
  await page.goto("/search");
  const menu = page.getByTestId("workspace-menu");
  await expect(menu).toHaveText("Homelab");
  await menu.click();
  await page.getByRole("menuitem", { name: "Settings" }).click();
  await expect(page).toHaveURL("/settings/general");
});

test("the sidebar's New page and Search rows work (FE§3.1)", async ({
  page,
}) => {
  const space = await createSpace(page, `Sidebar ${Date.now()}`);
  await page.goto(`/s/${space.slug}`);

  // New page creates a root page in the current space.
  await page.getByTestId("new-page-button").click();
  await expect(page).toHaveURL(/\/p\/[0-9a-f-]+$/);
  const crumbs = page.getByTestId("breadcrumb");
  await expect(crumbs).toContainText(space.name);
  await expect(crumbs).toContainText("Untitled");

  // Search opens the quick switcher; the /search page stays reachable.
  await page.goto(`/s/${space.slug}`);
  await page.getByRole("button", { name: "Search" }).click();
  await expect(page.getByTestId("quick-switcher")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("quick-switcher")).toBeHidden();
});

test.describe("the phone drawer (FE§3.1)", () => {
  test.use({ viewport: { width: 375, height: 667 } });

  test("New page lives in the drawer and closes it", async ({ page }) => {
    const space = await createSpace(page, `Drawer ${Date.now()}`);
    await page.goto(`/s/${space.slug}`);
    await expect(page.getByTestId("sidebar-drawer")).toBeHidden();

    await page.getByLabel("Toggle sidebar").click();
    const drawer = page.getByTestId("sidebar-drawer");
    await expect(drawer.getByTestId("new-page-button")).toBeVisible();
    await drawer.getByTestId("new-page-button").click();
    await expect(page).toHaveURL(/\/p\/[0-9a-f-]+$/);
    await expect(drawer).toBeHidden();
  });
});

test("the theme changes from the user menu and survives a reload", async ({
  page,
}) => {
  await page.goto("/");
  // The default theme is dark (FE§4); the user menu holds the choice (T04).
  await expect(page.locator("html")).toHaveClass(/dark/);
  await page.getByTestId("user-menu").click();
  await page.getByRole("menuitem", { name: "Light" }).click();
  await expect(page.locator("html")).not.toHaveClass(/dark/);
  await page.reload();
  await expect(page.locator("html")).not.toHaveClass(/dark/);
  // The top bar no longer carries a theme control (FE§3.1).
  await expect(page.getByRole("button", { name: /Theme:/ })).toHaveCount(0);
});
