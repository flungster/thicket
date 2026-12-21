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

test("renaming the target rewrites the link text in linking pages", async ({
  page,
}) => {
  // Resolved-form link in the source (what the editor produces when the
  // user picks a suggestion), so the RENAME_LINKS job has display text to
  // rewrite.
  const space = await page.request.post("/api/v1/spaces", {
    data: { name: "E2E rename links" },
  });
  expect(space.ok()).toBeTruthy();
  const { id: spaceId } = (await space.json()) as { id: string };
  const target = await page.request.post("/api/v1/pages", {
    data: { spaceId, title: "Quokka care notes", contentMd: "" },
  });
  expect(target.ok()).toBeTruthy();
  const targetId = ((await target.json()) as { id: string }).id;
  const source = await page.request.post("/api/v1/pages", {
    data: {
      spaceId,
      title: "Rename source",
      contentMd: `See [[Quokka care notes|${targetId}]] for details.`,
    },
  });
  expect(source.ok()).toBeTruthy();
  const sourceId = ((await source.json()) as { id: string }).id;

  // Rename through the UI; the autosaved PUT enqueues RENAME_LINKS.
  await page.goto(`/p/${targetId}`);
  await expect(page.getByTestId("page-screen")).toBeVisible();
  await page.getByTestId("page-title").fill("Wallaby care notes");
  await expect(page.getByTestId("save-status")).toHaveText("Saved", {
    timeout: 10_000,
  });

  // The job worker rewrites the stored text of the source page within its
  // poll interval. Assert on the stored content, not the editor: the
  // editor resolves resolved-form links live and would show the new title
  // even while the job is still queued.
  await expect
    .poll(
      async () => {
        const res = await page.request.get(`/api/v1/pages/${sourceId}`);
        if (!res.ok()) return "";
        const p = (await res.json()) as { contentMd: string };
        return p.contentMd;
      },
      { timeout: 30_000 },
    )
    .toContain("[[Wallaby care notes|");

  // The rewritten text reaches the UI too: open the linking page, reload,
  // and check the editor renders the new title as a clickable link.
  await page.goto(`/p/${sourceId}`);
  await expect(page.getByTestId("page-screen")).toBeVisible();
  await page.reload();
  const link = editorBody(page).locator("a.wikilink");
  await expect(link).toHaveText("Wallaby care notes");
});
test("a stored unresolved link renders clickable from the page links", async ({
  page,
}) => {
  // The stored text stays [[Title]] after the server resolves the link
  // (markdown.md §3.1); the editor resolves it through the page's links
  // (Q-011) and renders it clickable.
  const space = await page.request.post("/api/v1/spaces", {
    data: { name: "E2E resolved render" },
  });
  expect(space.ok()).toBeTruthy();
  const { id: spaceId } = (await space.json()) as { id: string };
  const target = await page.request.post("/api/v1/pages", {
    data: { spaceId, title: "Okapi overview", contentMd: "" },
  });
  expect(target.ok()).toBeTruthy();
  const targetId = ((await target.json()) as { id: string }).id;
  const source = await page.request.post("/api/v1/pages", {
    data: { spaceId, title: "Unresolved source", contentMd: "See [[Okapi overview]]." },
  });
  expect(source.ok()).toBeTruthy();
  const sourceId = ((await source.json()) as { id: string }).id;

  await page.goto(`/p/${sourceId}`);
  await expect(page.getByTestId("page-screen")).toBeVisible();
  const link = editorBody(page).locator("a.wikilink");
  await expect(link).toHaveText("Okapi overview");
  await link.click();
  await expect(page).toHaveURL(new RegExp(`/p/${targetId}$`));
});
