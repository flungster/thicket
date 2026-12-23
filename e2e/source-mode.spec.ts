import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * Raw source mode (implementation-plan M3-T02b done-when): ⌘/Ctrl / toggles
 * a CodeMirror view of the full file; editing front-matter and body there is
 * autosaved and the page reflects both after switching back.
 *
 * auth.spec.ts consumes the one-shot setup, so this spec signs in via the
 * shared session helper (login rate limit is 5/min per IP).
 */
test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/** Creates a dedicated space + page through the API; returns the page id. */
async function createPage(page: Page): Promise<string> {
  const space = await page.request.post("/api/v1/spaces", {
    data: { name: "E2E source mode" },
  });
  expect(space.ok()).toBeTruthy();
  const { id: spaceId } = (await space.json()) as { id: string };
  const created = await page.request.post("/api/v1/pages", {
    data: {
      spaceId,
      title: "Source doc",
      contentMd: "# Source doc\n\nOld body.\n",
    },
  });
  expect(created.ok()).toBeTruthy();
  return ((await created.json()) as { id: string }).id;
}

/** Fetches the stored front-matter and body of a page. */
async function storedFile(page: Page, pageId: string): Promise<string> {
  const res = await page.request.get(`/api/v1/pages/${pageId}`);
  expect(res.ok()).toBeTruthy();
  const json = (await res.json()) as {
    frontmatterRaw: string;
    contentMd: string;
  };
  return `${json.frontmatterRaw}\n---\n${json.contentMd}`;
}

test("edit front-matter and body in source mode", async ({ page }) => {
  const pageId = await createPage(page);
  await page.goto(`/p/${pageId}`);
  await expect(page.getByTestId("thicket-editor")).toBeVisible();

  // Toggle into source mode (Linux CI keyboard: Ctrl+/).
  await page.keyboard.press("Control+/");
  await expect(page.getByTestId("source-editor")).toBeVisible();
  await expect(page.getByTestId("thicket-editor")).toBeHidden();

  // The full file is shown, fences included.
  await expect(page.locator(".cm-content")).toContainText("Old body.");

  // Replace the whole document: new front-matter and a new body.
  await page.locator(".cm-content").click();
  await page.keyboard.press("Control+a");
  await page.keyboard.type(
    "---\nstatus: draft\n---\n# Source doc\n\nNew body from source.\n",
  );

  // Autosave (1s debounce) stores the split result; poll for it.
  await expect
    .poll(() => storedFile(page, pageId), {
      timeout: 15_000,
      message: "autosave of source edit",
    })
    .toContain("status: draft");
  await expect
    .poll(() => storedFile(page, pageId), { timeout: 15_000 })
    .toContain("New body from source.");

  // Toggle back: the editor remounts with the source-edited content.
  await page.keyboard.press("Control+/");
  await expect(page.getByTestId("thicket-editor")).toBeVisible();
  await expect(page.getByTestId("thicket-editor")).toContainText(
    "New body from source.",
  );
  await expect(page.getByTestId("source-editor")).toBeHidden();
  // The properties panel reflects the front-matter typed in source mode.
  await expect(page.getByTestId("property-key-input")).toHaveValue("status");
  await expect(page.getByTestId("property-value-input")).toHaveValue("draft");
});

test("leaving an untouched source mode keeps the page unchanged", async ({
  page,
}) => {
  const pageId = await createPage(page);
  await page.goto(`/p/${pageId}`);
  await expect(page.getByTestId("thicket-editor")).toBeVisible();

  await page.keyboard.press("Control+/");
  await expect(page.getByTestId("source-editor")).toBeVisible();
  await expect(page.locator(".cm-content")).toContainText("# Source doc");

  await page.keyboard.press("Control+/");
  await expect(page.getByTestId("thicket-editor")).toBeVisible();
  await expect(page.getByTestId("thicket-editor")).toContainText("Old body.");
  expect(await storedFile(page, pageId)).toContain("Old body.");
});
