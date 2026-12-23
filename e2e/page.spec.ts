import { expect, test, type Browser, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * Page screen autosave and conflicts (implementation-plan M1-T11b
 * done-when): type → reload shows content; two contexts produce the
 * conflict dialog; the draft survives a forced offline save failure.
 *
 * auth.spec.ts consumes the one-shot setup, so this spec signs in via the
 * shared session helper (login rate limit is 5/min per IP).
 */
test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/** Creates a dedicated space + page through the API; returns the page id. */
async function createPage(page: Page, title: string): Promise<string> {
  const space = await page.request.post("/api/v1/spaces", {
    data: { name: `E2E ${title}` },
  });
  expect(space.ok()).toBeTruthy();
  const { id: spaceId } = (await space.json()) as { id: string };
  const created = await page.request.post("/api/v1/pages", {
    data: { spaceId, title, contentMd: "" },
  });
  expect(created.ok()).toBeTruthy();
  return ((await created.json()) as { id: string }).id;
}

function editorBody(page: Page) {
  return page.locator('[data-testid="thicket-editor"] .ProseMirror');
}

test("typing autosaves and a reload shows the content", async ({ page }) => {
  const pageId = await createPage(page, "Autosave note");
  await page.goto(`/p/${pageId}`);
  await expect(page.getByTestId("page-screen")).toBeVisible();

  await editorBody(page).click();
  await page.keyboard.type("autosave body text");
  await expect(page.getByTestId("save-status")).toHaveText("Saved", {
    timeout: 10_000,
  });

  await page.reload();
  await expect(editorBody(page)).toContainText("autosave body text");
});

/**
 * openConflict opens one page in two contexts, saves from the first and
 * leaves the second holding an unsaved edit, so its save is rejected and the
 * conflict dialog is up. Returns the second context's page.
 */
async function openConflict(
  page: Page,
  browser: Browser,
  title: string,
): Promise<Page> {
  const pageId = await createPage(page, title);

  // Both contexts open the page at the same version.
  const contextB = await browser.newContext();
  const pageB = await contextB.newPage();
  await signIn(pageB);
  await page.goto(`/p/${pageId}`);
  await pageB.goto(`/p/${pageId}`);

  // Context A saves first.
  await editorBody(page).click();
  await page.keyboard.type("A first");
  await expect(page.getByTestId("save-status")).toHaveText("Saved", {
    timeout: 10_000,
  });

  // Context B still holds the old version: its save is rejected.
  await editorBody(pageB).click();
  await pageB.keyboard.type("B second");
  await expect(pageB.getByTestId("save-status")).toHaveText("Conflict", {
    timeout: 10_000,
  });

  return pageB;
}

test("reloading theirs discards the local draft", async ({ page, browser }) => {
  const pageB = await openConflict(page, browser, "Conflict note");

  // Reload theirs discards B's local text and shows A's version.
  await pageB.getByTestId("conflict-reload-theirs").click();
  await expect(editorBody(pageB)).toContainText("A first", { timeout: 10_000 });
});

test("keeping mine keeps the local draft", async ({ page, browser }) => {
  const pageB = await openConflict(page, browser, "Conflict draft");

  // Keep mine closes the dialog and leaves B's unsaved text in place.
  await pageB.getByTestId("conflict-keep-mine").click();
  await expect(pageB.getByTestId("conflict-keep-mine")).toBeHidden();

  // The draft survives a reload: the editor still holds B's text.
  await pageB.reload();
  await expect(editorBody(pageB)).toContainText("B second", { timeout: 10_000 });
});

test("the conflict dialog's Compare shows both versions", async ({
  page,
  browser,
}) => {
  const pageB = await openConflict(page, browser, "Conflict diff");

  // Compare shows the diff of B's draft against A's saved version.
  await pageB.getByTestId("conflict-compare").click();
  await expect(pageB.getByTestId("diff-view")).toBeVisible();

  // Back returns to the three choices.
  await pageB.getByTestId("conflict-compare-close").click();
  await expect(pageB.getByTestId("conflict-keep-mine")).toBeVisible();
});

test("the draft survives a forced offline save failure", async ({ page }) => {
  const pageId = await createPage(page, "Offline note");
  await page.goto(`/p/${pageId}`);

  // Baseline save while online.
  await editorBody(page).click();
  await page.keyboard.type("first saved text");
  await expect(page.getByTestId("save-status")).toHaveText("Saved", {
    timeout: 10_000,
  });

  // Force a save failure: offline, then type again.
  await page.context().setOffline(true);
  await page.keyboard.type(" plus offline edit");
  await expect(page.getByTestId("save-status")).toHaveText(
    "Offline — retrying",
    {
      timeout: 10_000,
    },
  );

  // The unsaved text is in the localStorage draft.
  const draft = await page.evaluate(
    (id) => localStorage.getItem(`thicket:draft:${id}`),
    pageId,
  );
  expect(draft).toContain("first saved text plus offline edit");

  // Back online: the draft comes back after a reload and saves cleanly.
  await page.context().setOffline(false);
  await page.reload();
  await expect(editorBody(page)).toContainText(
    "first saved text plus offline edit",
    {
      timeout: 10_000,
    },
  );
  await expect(page.getByTestId("save-status")).toHaveText("Saved", {
    timeout: 10_000,
  });

  const cleared = await page.evaluate(
    (id) => localStorage.getItem(`thicket:draft:${id}`),
    pageId,
  );
  expect(cleared).toBeNull();
});

test("pasted image uploads and survives a reload", async ({ page }) => {
  const pageId = await createPage(page, "Image note");
  await page.goto(`/p/${pageId}`);
  await editorBody(page).click();

  // Paste a tiny PNG through a synthetic clipboard event.
  await page.evaluate(async () => {
    // 1x1 transparent PNG bytes.
    const bytes = Uint8Array.from(
      atob(
        "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==",
      ),
      (c) => c.charCodeAt(0),
    );
    const file = new File([bytes], "pixel.png", { type: "image/png" });
    const dt = new DataTransfer();
    dt.items.add(file);
    const editor = document.querySelector(
      '[data-testid="thicket-editor"] .ProseMirror',
    ) as HTMLElement;
    editor.dispatchEvent(
      new ClipboardEvent("paste", { bubbles: true, clipboardData: dt }),
    );
  });

  // The image node lands in the document and autosaves (the alt text is the
  // filename; ProseMirror adds hidden separator imgs we must not match).
  const img = editorBody(page).locator('img[alt="pixel.png"]');
  await expect(img).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId("save-status")).toHaveText("Saved", {
    timeout: 10_000,
  });

  // After reload the image loads from the files endpoint.
  await page.reload();
  await expect(editorBody(page).locator('img[alt="pixel.png"]')).toBeVisible({
    timeout: 10_000,
  });
});

test("the sidebar recent list tracks navigation", async ({ page }) => {
  const pageA = await createPage(page, "Recent A");
  const pageB = await createPage(page, "Recent B");

  // Visit A, then B. The editor only mounts once the page has loaded, so
  // waiting for it guarantees the server recorded the view.
  await page.goto(`/p/${pageA}`);
  await expect(editorBody(page)).toBeVisible({ timeout: 10_000 });
  await page.goto(`/p/${pageB}`);
  await expect(editorBody(page)).toBeVisible({ timeout: 10_000 });

  const recent = page.getByTestId("recent-list");
  await expect(recent.getByRole("link", { name: "Recent B" })).toBeVisible({
    timeout: 10_000,
  });
  await expect(recent.getByRole("link", { name: "Recent A" })).toBeVisible();

  // B (viewed last) comes before A.
  const titles = await recent.getByRole("link").allInnerTexts();
  expect(titles.indexOf("Recent B")).toBeGreaterThanOrEqual(0);
  expect(titles.indexOf("Recent B")).toBeLessThan(titles.indexOf("Recent A"));
});
