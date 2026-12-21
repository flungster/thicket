import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * Wiki links end to end (implementation-plan M2-T08 done-when): type `[[`,
 * pick a page from the popup, autosave, reload — the link renders resolved —
 * and clicking it navigates.
 *
 * auth.spec.ts consumes the one-shot setup, so this spec signs in via the
 * shared session helper (login rate limit is 5/min per IP).
 */
test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/** Creates a space with a target page and an empty source page. */
async function createWikiPages(page: Page) {
  const space = await page.request.post("/api/v1/spaces", {
    data: { name: "E2E wiki links" },
  });
  expect(space.ok()).toBeTruthy();
  const { id: spaceId } = (await space.json()) as { id: string };
  const target = await page.request.post("/api/v1/pages", {
    data: { spaceId, title: "Quokka conservation", contentMd: "" },
  });
  expect(target.ok()).toBeTruthy();
  const source = await page.request.post("/api/v1/pages", {
    data: { spaceId, title: "Field notes", contentMd: "" },
  });
  expect(source.ok()).toBeTruthy();
  return {
    targetId: ((await target.json()) as { id: string }).id,
    sourceId: ((await source.json()) as { id: string }).id,
  };
}

function editorBody(page: Page) {
  return page.locator('[data-testid="thicket-editor"] .ProseMirror');
}

test("[[ picks a page, reload renders the link, click navigates", async ({
  page,
}) => {
  const { targetId, sourceId } = await createWikiPages(page);
  await page.goto(`/p/${sourceId}`);
  await expect(page.getByTestId("page-screen")).toBeVisible();

  await editorBody(page).click();
  await page.keyboard.type("[[quokka");
  const popup = page.getByTestId("wiki-autocomplete");
  await expect(popup).toContainText("Quokka conservation", { timeout: 10_000 });
  await page.keyboard.press("Enter");
  await expect(popup).toBeHidden();
  await expect(editorBody(page)).toContainText("Quokka conservation");

  await expect(page.getByTestId("save-status")).toHaveText("Saved", {
    timeout: 10_000,
  });

  await page.reload();
  const link = editorBody(page).locator("a.wikilink");
  await expect(link).toHaveText("Quokka conservation");
  await link.click();
  await expect(page).toHaveURL(new RegExp(`/p/${targetId}$`));
});