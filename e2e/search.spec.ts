import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * Search UI (implementation-plan M2-T07b done-when): create pages → ⌘K
 * finds by partial title → Enter opens; full search shows highlighted
 * snippets.
 */
test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/** Creates a dedicated space + page through the API; returns the page id. */
async function createPage(
  page: Page,
  title: string,
  contentMd: string,
): Promise<string> {
  const space = await page.request.post("/api/v1/spaces", {
    data: { name: `E2E ${title}` },
  });
  expect(space.ok()).toBeTruthy();
  const { id: spaceId } = (await space.json()) as { id: string };
  const created = await page.request.post("/api/v1/pages", {
    data: { spaceId, title, contentMd },
  });
  expect(created.ok()).toBeTruthy();
  return ((await created.json()) as { id: string }).id;
}

test("⌘K finds a page by partial title and Enter opens it", async ({
  page,
}) => {
  const pageId = await createPage(
    page,
    "Quokka conservation notes",
    "Quokkas are small round marsupials.",
  );

  await page.keyboard.press("Control+k");
  const switcher = page.getByTestId("quick-switcher");
  await expect(switcher).toBeVisible();

  // cmdk labels the input after the dialog ("Quick switcher").
  await switcher.getByRole("combobox").fill("quokka");
  const hit = switcher.getByText("Quokka conservation notes", { exact: true });
  await expect(hit).toBeVisible();
  await page.keyboard.press("Enter");

  await expect(page).toHaveURL(new RegExp(`/p/${pageId}$`));
  await expect(page.getByTestId("page-screen")).toBeVisible();
});

test("the switcher moves its selection with the arrow keys", async ({
  page,
}) => {
  const firstId = await createPage(page, "Kz archive", "");
  const secondId = await createPage(page, "Kz binder", "");

  await page.keyboard.press("Control+k");
  const switcher = page.getByTestId("quick-switcher");
  await expect(switcher).toBeVisible();
  // The footer of key hints (FE§4) is part of the palette.
  await expect(switcher).toContainText("move");
  await expect(switcher).toContainText("open");
  await expect(switcher).toContainText("close");

  await switcher.getByRole("combobox").fill("Kz");
  // Arrow keys move the highlighted option and Enter opens it (keyboard use
  // is unchanged, V1.2-T09). Which of the two matches is highlighted first
  // follows the server's ranking, so assert the selected row and that Enter
  // opens one of the two pages.
  await page.keyboard.press("ArrowDown");
  const selected = switcher.locator('[cmdk-item][data-selected="true"]');
  await expect(selected).toHaveCount(1);
  await expect(selected).toContainText(/Kz (archive|binder)/);
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(new RegExp(`/p/(${firstId}|${secondId})$`));
});

test("full search shows highlighted snippets", async ({ page }) => {
  await createPage(
    page,
    "Marsupial survey",
    "Field notes mention the quokkas near the creek.",
  );

  await page.goto("/search?q=quokkas");
  await expect(page.getByTestId("search-page")).toBeVisible();
  await expect(
    page
      .getByTestId("search-page")
      .getByRole("link", { name: "Marsupial survey" }),
  ).toBeVisible();

  const snippet = page.getByTestId("search-snippet").first();
  await expect(snippet).toBeVisible();
  await expect(snippet.locator("mark")).toHaveText(/quokka/i);
});

test("a search result opens without a full page reload", async ({ page }) => {
  const pageId = await createPage(
    page,
    "Tasmanian devil survey",
    "Devils are stocky carnivorous marsupials.",
  );

  await page.goto("/search?q=devil");
  await expect(page.getByTestId("search-page")).toBeVisible();

  // A window marker set before the click survives only if the router
  // handled navigation client-side (no document reload).
  await page.evaluate(() => {
    (window as unknown as Record<string, unknown>).__spaMarker = "kept";
  });
  await page
    .getByTestId("search-page")
    .getByRole("link", { name: "Tasmanian devil survey", exact: true })
    .click();

  await expect(page).toHaveURL(new RegExp(`/p/${pageId}$`));
  expect(
    await page.evaluate(
      () => (window as unknown as Record<string, unknown>).__spaMarker,
    ),
  ).toBe("kept");
});
test("the search page has its own search box", async ({ page }) => {
  await page.goto("/search");
  await page.getByRole("searchbox", { name: "Search" }).fill("quokka");
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL("/search?q=quokka");
  await expect(page.getByTestId("search-summary")).toContainText("quokka");
});
