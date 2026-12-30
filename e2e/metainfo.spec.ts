import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * Backlinks, tags and favorites UI (implementation-plan M2-T09b
 * done-when): tag chips link to /tags/:name, the backlinks section lists
 * linking pages with snippets, and the TopBar star toggles the sidebar
 * Favorites list.
 *
 * auth.spec.ts consumes the one-shot setup, so this spec signs in via the
 * shared session helper (login rate limit is 5/min per IP).
 */
test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/** Creates a space plus a tagged target page and a linking source page. */
async function createWiki(page: Page) {
  const space = await page.request.post("/api/v1/spaces", {
    data: { name: "E2E meta info" },
  });
  expect(space.ok()).toBeTruthy();
  const { id: spaceId } = (await space.json()) as { id: string };

  const target = await page.request.post("/api/v1/pages", {
    data: {
      spaceId,
      title: "Axolotl guide",
      frontmatterRaw: "tags:\n  - guides\n  - quokkas",
      contentMd: "",
    },
  });
  expect(target.ok()).toBeTruthy();

  const source = await page.request.post("/api/v1/pages", {
    data: {
      spaceId,
      title: "Field notes",
      contentMd: "We saw the [[Axolotl guide]] in the wild <b>today</b>.",
    },
  });
  expect(source.ok()).toBeTruthy();
  return {
    targetId: ((await target.json()) as { id: string }).id,
    sourceId: ((await source.json()) as { id: string }).id,
  };
}

test("tag chips link to the tag page", async ({ page }) => {
  const { targetId } = await createWiki(page);
  await page.goto(`/p/${targetId}`);
  await expect(page.getByTestId("page-screen")).toBeVisible();

  const chip = page.getByTestId("tag-chip-guides");
  await expect(chip).toBeVisible();
  await chip.click();
  await expect(page).toHaveURL(/\/tags\/guides$/);
  await expect(page.getByTestId("tag-page")).toBeVisible();
  await expect(page.getByTestId("tag-title")).toHaveText("#guides");
  await expect(page.getByTestId("tag-page")).toContainText("Axolotl guide");
});

test("backlinks section lists the linking page with a snippet", async ({
  page,
}) => {
  const { targetId } = await createWiki(page);
  await page.goto(`/p/${targetId}`);

  const toggle = page.getByTestId("backlinks-toggle");
  await expect(toggle).toContainText("Backlinks (1)");
  await toggle.click();
  await expect(page.getByTestId("backlink-snippet")).toContainText(
    "[[Axolotl guide]]",
  );
  // The server-escaped snippet decodes to literal text: the <b> shows up
  // as written, never doubled as &lt;b&gt; and never as an element.
  await expect(page.getByTestId("backlink-snippet")).toContainText("<b>today</b>");
  await expect(page.getByTestId("backlink-snippet")).not.toContainText("&lt;");
  await page.getByTestId("backlinks-list").getByRole("link").click();
  await expect(page).toHaveURL(/\/p\//);
});

test("the star toggles the sidebar favorites list", async ({ page }) => {
  const { targetId } = await createWiki(page);
  await page.goto(`/p/${targetId}`);

  const star = page.getByTestId("favorite-toggle");
  await expect(star).toHaveAttribute("aria-pressed", "false");
  await star.click();
  await expect(star).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByTestId("favorites-list")).toContainText("Axolotl guide");

  await page.reload();
  await expect(page.getByTestId("favorite-toggle")).toHaveAttribute(
    "aria-pressed",
    "true",
  );

  await page.getByTestId("favorite-toggle").click();
  await expect(star).toHaveAttribute("aria-pressed", "false");
  // The only favorite is gone, so the sidebar section unmounts.
  await expect(page.getByTestId("favorites-list")).toHaveCount(0);
});