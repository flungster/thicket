import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * Collections in the UI (implementation-plan M5-T05a done-when): create a
 * collection both ways — the sidebar's "New collection" and a page's "Turn
 * into collection" — manage its view tabs, turn it back into a page, and
 * see the rows as subpages.
 *
 * auth.spec.ts consumes the one-shot setup, so this spec signs in via the
 * shared session helper (login rate limit is 5/min per IP).
 */
test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/** Creates a space through the API and returns its id and slug. */
async function createSpace(
  page: Page,
  name: string,
): Promise<{ id: string; slug: string }> {
  const res = await page.request.post("/api/v1/spaces", {
    data: { name },
  });
  expect(res.ok()).toBeTruthy();
  const space = (await res.json()) as { id: string; slug: string };
  return space;
}

/** Creates a page through the API; returns its id. */
async function createDoc(
  page: Page,
  spaceId: string,
  title: string,
): Promise<string> {
  const res = await page.request.post("/api/v1/pages", {
    data: { spaceId, title, contentMd: "" },
  });
  expect(res.ok()).toBeTruthy();
  return ((await res.json()) as { id: string }).id;
}

/** The tree row of one page, keyed by its id. */
function row(page: Page, id: string) {
  return page.locator(`[data-page-id="${id}"]`);
}

test("a new collection from the sidebar gets views that can be managed", async ({
  page,
}) => {
  const stamp = Date.now();
  const spaceName = `Coll side ${stamp}`;
  const space = await createSpace(page, spaceName);
  await page.goto(`/s/${space.slug}`);

  // FE§3: "New collection" sits next to "New page" in the sidebar.
  await page
    .getByRole("button", { name: `New collection in ${spaceName}` })
    .click();

  // Wait until the created collection shows up as a leaf in the tree.
  let leafId = "";
  await expect
    .poll(async () => {
      const tree = (await (
        await page.request.get(`/api/v1/spaces/${space.id}/tree`)
      ).json()) as { items: { id: string; isCollection: boolean }[] };
      leafId = tree.items.find((item) => item.isCollection)?.id ?? "";
      return leafId !== "";
    })
    .toBe(true);
  await page.goto(`/p/${leafId}`);

  // The collection page shows the default view's tab.
  await expect(page.getByTestId("page-screen")).toBeVisible();
  await expect(page.getByTestId("view-tabs")).toBeVisible();
  await expect(page.getByTestId("view-tab-All")).toBeVisible();

  // Create a second view through the dialog.
  await page.getByTestId("new-view-button").click();
  await page.getByTestId("new-view-name").fill("Second");
  await page.getByTestId("create-view-submit").click();
  await expect(page.getByTestId("view-tab-Second")).toBeVisible();

  // Rename it by double-clicking the tab.
  await page.getByTestId("view-tab-Second").dblclick();
  const rename = page.getByTestId("view-rename-input");
  await rename.fill("Renamed");
  await rename.press("Enter");
  await expect(page.getByTestId("view-tab-Renamed")).toBeVisible();

  // Delete it after confirming.
  await page.getByTestId("view-tab-Renamed").click();
  await page.getByRole("button", { name: "Delete view Renamed" }).click();
  await page.getByTestId("confirm-delete-view").click();
  await expect(page.getByTestId("view-tab-Renamed")).toHaveCount(0);
  await expect(page.getByTestId("view-tab-All")).toBeVisible();
});

test("turning a page into a collection and back keeps its rows as subpages", async ({
  page,
}) => {
  const stamp = Date.now();
  const spaceName = `Coll turn ${stamp}`;
  const space = await createSpace(page, spaceName);
  const docId = await createDoc(page, space.id, `Docs ${stamp}`);
  const rowId = await createDoc(page, space.id, `Row ${stamp}`);
  // Make the row a child of the doc, so it becomes a collection row.
  const moved = await page.request.post(`/api/v1/pages/${rowId}/move`, {
    data: { parentId: docId },
  });
  expect(moved.ok()).toBeTruthy();

  await page.goto(`/s/${space.slug}`);

  // FE§3: "Turn into collection" lives in the page's ⋯ menu.
  await row(page, docId).hover();
  await page
    .getByRole("button", { name: `Actions for Docs ${stamp}` })
    .click();
  await page.getByRole("menuitem", { name: "Turn into collection" }).click();
  // The tree refetches once the conversion lands: the page is a leaf now.
  await expect(
    row(page, docId).getByRole("button", { name: "Expand" }),
  ).toHaveCount(0);

  // The page is now a collection with the default view.
  await page.goto(`/p/${docId}`);
  await expect(page.getByTestId("view-tab-All")).toBeVisible();

  // Turn it back: confirmation dialog first, then the views are gone.
  await page.goto(`/s/${space.slug}`);
  await row(page, docId).hover();
  await page
    .getByRole("button", { name: `Actions for Docs ${stamp}` })
    .click();
  await page.getByRole("menuitem", { name: "Turn back into page" }).click();
  await page.getByTestId("confirm-turn-back").click();
  // The tree refetches once the turn-back lands: the page can expand again.
  await expect(
    row(page, docId).getByRole("button", { name: "Expand" }),
  ).toBeVisible();

  await page.goto(`/p/${docId}`);
  await expect(page.getByTestId("view-tabs")).toHaveCount(0);
  // The rows are ordinary subpages now, listed under the body.
  const subpages = page.getByTestId("subpages-section");
  await expect(subpages).toBeVisible();
  await expect(
    subpages.getByRole("link", { name: `Row ${stamp}` }),
  ).toBeVisible();
});