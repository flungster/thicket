import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * Mobile smoke test (implementation-plan M3-T09 done-when): at a phone
 * viewport the sidebar is an off-canvas drawer, the TopBar actions collapse
 * into a ⋯ menu, and the shortcuts dialog opens on "?".
 */
test.use({ viewport: { width: 375, height: 667 } });

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

test("the sidebar is a drawer and actions collapse on mobile", async ({
  page,
}) => {
  await page.goto("/");

  // The drawer starts closed on a phone viewport.
  await expect(page.getByTestId("sidebar-drawer")).toBeHidden();

  // The ☰ toggle opens it over a backdrop; actions close it again.
  await page.getByLabel("Toggle sidebar").click();
  await expect(page.getByTestId("sidebar-drawer")).toBeVisible();
  await expect(page.getByTestId("sidebar-backdrop")).toBeVisible();
  // Search opens the quick switcher and closes the drawer (FE§3.1).
  await page.getByRole("button", { name: "Search" }).click();
  await expect(page.getByTestId("quick-switcher")).toBeVisible();
  await expect(page.getByTestId("sidebar-drawer")).toBeHidden();
  await page.keyboard.press("Escape");
  // A bottom nav link closes the drawer too.
  await page.getByLabel("Toggle sidebar").click();
  await page.getByRole("link", { name: "Trash" }).click();
  await expect(page).toHaveURL(/\/trash$/);
  await expect(page.getByTestId("sidebar-drawer")).toBeHidden();

  // The TopBar no longer shows the theme or the user (FE§3.1): both live in
  // the drawer's user menu, and ⋯ keeps Publish and the page actions.
  await page.goto("/");
  await expect(page.getByLabel("Theme")).toBeHidden();
  await expect(page.getByTestId("user-menu")).toBeHidden();
  await page.getByLabel("Toggle sidebar").click();
  const drawer = page.getByTestId("sidebar-drawer");
  await drawer.getByTestId("user-menu").click();
  await expect(page.getByRole("menuitem", { name: "Dark" })).toBeVisible();
  await expect(page.getByRole("menuitem", { name: "Log out" })).toBeVisible();
  await page.keyboard.press("Escape");
  // Right of the 260px drawer, where the backdrop is exposed.
  await page.getByTestId("sidebar-backdrop").click({ position: { x: 350, y: 300 } });
  await expect(page.getByTestId("sidebar-drawer")).toBeHidden();
  // The page actions still arrive through ⋯ (R9-F20); theme and account no
  // longer do.
  await page.getByLabel("More actions").click();
  await expect(page.getByRole("menuitem", { name: "Log out" })).toBeHidden();
  await page.keyboard.press("Escape");
});

test("the Page menu lives in More actions on a phone (R9-F20)", async ({
  page,
}) => {
  const stamp = Date.now();
  const spaceRes = await page.request.post("/api/v1/spaces", {
    data: { name: `Mobile pages ${stamp}` },
  });
  expect(spaceRes.ok()).toBeTruthy();
  const space = (await spaceRes.json()) as { id: string };
  const pageRes = await page.request.post("/api/v1/pages", {
    data: { spaceId: space.id, title: `Mobile ${stamp}`, contentMd: "" },
  });
  expect(pageRes.ok()).toBeTruthy();
  const created = (await pageRes.json()) as { id: string };
  await page.goto(`/p/${created.id}`);

  // The standalone TopBar Page button does not fit at this width...
  await expect(page.getByTestId("page-menu-button")).toBeHidden();

  // ...so the Page menu's items join the collapsed More actions menu (FE§3).
  await page.getByLabel("More actions").click();
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Copy link" })).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "History" })).toBeVisible();
});

/** Creates a page in its own space and opens it. */
async function openNewPage(page: Page, spaceName: string, title: string) {
  const spaceRes = await page.request.post("/api/v1/spaces", {
    data: { name: spaceName },
  });
  expect(spaceRes.ok()).toBeTruthy();
  const { id: spaceId } = (await spaceRes.json()) as { id: string };
  const pageRes = await page.request.post("/api/v1/pages", {
    data: { spaceId, title, contentMd: "" },
  });
  expect(pageRes.ok()).toBeTruthy();
  const { id } = (await pageRes.json()) as { id: string };
  await page.goto(`/p/${id}`);
  await expect(page.getByTestId("page-title")).toHaveValue(title);
  return id;
}

test("the dialogs of the Page menu open from More actions (R9-F36)", async ({
  page,
}) => {
  // Short names, so the button is on screen whatever the breadcrumb does.
  await openNewPage(page, "S36", "P36");
  for (const item of ["Move to", "Export", "Import"]) {
    await page.getByLabel("More actions").click();
    await page.getByRole("menuitem", { name: item, exact: true }).click();
    await expect(page.getByRole("dialog"), item).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toHaveCount(0);
  }
});

test("Turn back into page works from More actions (R9-F36)", async ({
  page,
}) => {
  const id = await openNewPage(page, "B36", "Q36");
  const isCollection = async () => {
    const res = await page.request.get(`/api/v1/pages/${id}`);
    return ((await res.json()) as { isCollection: boolean }).isCollection;
  };
  await page.getByLabel("More actions").click();
  await page.getByRole("menuitem", { name: "Turn into collection" }).click();
  await expect.poll(isCollection).toBe(true);
  await page.getByLabel("More actions").click();
  await page.getByRole("menuitem", { name: "Turn back into page" }).click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Turn back into page" })
    .click();
  await expect.poll(isCollection).toBe(false);
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

for (const { name, space, title, depth } of [
  { name: "ordinary", space: "Homelab", title: "Infrastructure", depth: 0 },
  {
    name: "long",
    space: "The whole family's shared household and homelab space",
    title: "Everything about the network, the servers and the backups",
    depth: 0,
  },
  { name: "deeply nested", space: "Nested", title: "Nested page", depth: 8 },
]) {
  test(`More actions stays on screen with ${name} names (R9-F37)`, async ({
    page,
  }) => {
    let id = await openNewPage(page, `${space} ${Date.now()}`, title);
    for (let level = 0; level < depth; level++) {
      const parent = await page.request.get(`/api/v1/pages/${id}`);
      const { spaceId } = (await parent.json()) as { spaceId: string };
      const res = await page.request.post("/api/v1/pages", {
        data: { spaceId, parentId: id, title, contentMd: "" },
      });
      expect(res.ok()).toBeTruthy();
      id = ((await res.json()) as { id: string }).id;
    }
    await page.goto(`/p/${id}`);
    await expect(page.getByTestId("breadcrumb")).toContainText(title);

    // The save status takes its room too.
    await page.getByTestId("page-title").fill(`${title} again`);
    await expect(page.getByTestId("save-status")).toHaveText("Saved");
    for (const control of [
      page.getByLabel("Toggle sidebar"),
      page.getByTestId("favorite-toggle"),
      page.getByTestId("save-status"),
      page.getByLabel("More actions"),
    ]) {
      await expect(control).toBeInViewport({ ratio: 1 });
    }
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(375);
    await page.getByLabel("More actions").click();
    await expect(
      page.getByRole("menuitem", { name: "Move to" }),
    ).toBeVisible();
  });
}

test("the ? key opens the shortcuts dialog", async ({ page }) => {
  await page.goto("/");
  await page.locator("body").click({ position: { x: 5, y: 300 } });
  await page.keyboard.press("?");
  await expect(page.getByTestId("shortcuts-dialog")).toBeVisible();
  await expect(page.getByText("Quick switcher").first()).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("shortcuts-dialog")).toBeHidden();
});
