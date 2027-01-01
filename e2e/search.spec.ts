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

test("search filters narrow the results and survive a reload (V1.2-T12)", async ({
  page,
}) => {
  // Two spaces each hold a "Zebra survey"; one carries the tag "guides".
  const spaceA = await page.request.post("/api/v1/spaces", {
    data: { name: "E2E filter A" },
  });
  expect(spaceA.ok()).toBeTruthy();
  const { id: spaceAId } = (await spaceA.json()) as { id: string };
  const spaceB = await page.request.post("/api/v1/spaces", {
    data: { name: "E2E filter B" },
  });
  expect(spaceB.ok()).toBeTruthy();
  const { id: spaceBId } = (await spaceB.json()) as { id: string };
  const tagged = await page.request.post("/api/v1/pages", {
    data: {
      spaceId: spaceAId,
      title: "Zebra survey",
      frontmatterRaw: "tags:\n  - guides",
      contentMd: "Stripes.",
    },
  });
  expect(tagged.ok()).toBeTruthy();
  const plain = await page.request.post("/api/v1/pages", {
    data: { spaceId: spaceBId, title: "Zebra survey", contentMd: "Stripes." },
  });
  expect(plain.ok()).toBeTruthy();

  // Track the search requests so the updated filter can be verified at the
  // API level too: both pages were just created, so "today" cannot empty the
  // list; what matters is that the filter reaches the server as updatedAfter.
  const searchUrls: string[] = [];
  page.on("request", (request) => {
    if (request.url().includes("/api/v1/search?"))
      searchUrls.push(request.url());
  });

  // Indexing runs as a background job and the results page fetches once per
  // filter, so wait until the API itself finds both pages before loading the
  // UI; a loaded stack can take a while to index.
  await expect
    .poll(
      async () => {
        const res = await page.request.get("/api/v1/search?q=zebra");
        const body = (await res.json()) as { items: unknown[] };
        return body.items.length;
      },
      { timeout: 30_000 },
    )
    .toBe(2);

  const summary = page.getByTestId("search-summary");
  async function expectCount(text: string) {
    await expect
      .poll(async () => (await summary.textContent()) ?? "", {
        timeout: 30_000,
      })
      .toContain(text);
  }

  await page.goto("/search?q=zebra");
  await expectCount("2 results");

  // Space narrows to one hit and lands in the address.
  await page.getByTestId("filter-space").selectOption(spaceAId);
  await expectCount("1 result");
  await expect(page).toHaveURL(new RegExp(`spaceId=${spaceAId}`));

  // Filters survive a reload.
  await page.reload();
  await expectCount("1 result");
  await expect(page.getByTestId("filter-space")).toHaveValue(spaceAId);

  // Space cleared, tag narrows to the tagged page.
  await page.getByTestId("filter-space").selectOption("");
  await expect(page).not.toHaveURL(/spaceId=/);
  await expectCount("2 results");
  await page.getByTestId("filter-tag").selectOption("guides");
  await expectCount("1 result");
  await expect(
    page.getByTestId("search-page").getByRole("link", { name: "Zebra survey" }),
  ).toHaveCount(1);

  // The updated filter combines with the others and reaches the API as
  // updatedAfter (an RFC 3339 timestamp). Each change is waited on in the
  // address before the next: back-to-back selectOption calls can race the
  // router's URL commit and lose the first filter change.
  await page.getByTestId("filter-tag").selectOption("");
  await expect(page).not.toHaveURL(/tag=/);
  await page.getByTestId("filter-updated").selectOption("today");
  await expect(page).toHaveURL(/updated=today/);
  await expect
    .poll(() => searchUrls.some((url) => url.includes("updatedAfter=")), {
      timeout: 10_000,
    })
    .toBeTruthy();
  await expectCount("2 results");
});

test("the updated filter leaves out older pages (V1.2-T12)", async ({
  page,
}) => {
  const older = await createPage(page, "Okapi field notes", "Stripes.");
  await page.waitForTimeout(1_000);
  const newer = await createPage(page, "Okapi sightings", "Stripes.");
  const updatedAt = async (id: string) => {
    const res = await page.request.get(`/api/v1/pages/${id}`);
    return Date.parse(((await res.json()) as { updatedAt: string }).updatedAt);
  };
  const [olderAt, newerAt] = [await updatedAt(older), await updatedAt(newer)];
  expect(newerAt).toBeGreaterThan(olderAt);

  // updated_at cannot be set through the API, so the browser's clock moves
  // instead: a week and a bit later, one page is just older than a week.
  const week = 7 * 24 * 60 * 60 * 1000;
  await page.clock.setFixedTime((olderAt + newerAt) / 2 + week);

  const results = page.getByTestId("search-page");
  await page.goto("/search?q=okapi");
  await expect(results.getByRole("link", { name: /Okapi/ })).toHaveCount(2);

  await page.getByTestId("filter-updated").selectOption("week");
  await expect(page).toHaveURL(/updated=week/);
  await expect(results.getByRole("link", { name: /Okapi/ })).toHaveCount(1);
  await expect(
    results.getByRole("link", { name: "Okapi sightings" }),
  ).toBeVisible();

  await page.getByTestId("filter-updated").selectOption("today");
  await expect(results.getByRole("link", { name: /Okapi/ })).toHaveCount(0);

  await page.getByTestId("filter-updated").selectOption("month");
  await expect(results.getByRole("link", { name: /Okapi/ })).toHaveCount(2);
});
