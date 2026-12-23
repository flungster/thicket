import { expect, type Browser, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/** Creates a space through the API; returns its id and slug. */
export async function createSpace(page: Page, name: string) {
  const res = await page.request.post("/api/v1/spaces", { data: { name } });
  expect(res.ok()).toBeTruthy();
  return (await res.json()) as { id: string; slug: string; name: string };
}

/** One space for all these pages: every space adds a tree to the sidebar. */
async function sharedSpace(page: Page): Promise<string> {
  const res = await page.request.get("/api/v1/spaces");
  const { items } = (await res.json()) as {
    items: { id: string; name: string }[];
  };
  const found = items.find((space) => space.name === "E2E editor");
  return found?.id ?? (await createSpace(page, "E2E editor")).id;
}

/** Creates a page through the API; returns its id. */
export async function createPage(
  page: Page,
  title: string,
  data: { contentMd?: string; frontmatterRaw?: string } = {},
): Promise<string> {
  const spaceId = await sharedSpace(page);
  const res = await page.request.post("/api/v1/pages", {
    data: { spaceId, title, contentMd: "", ...data },
  });
  expect(res.ok()).toBeTruthy();
  return ((await res.json()) as { id: string }).id;
}

export interface StoredPage {
  version: number;
  title: string;
  frontmatterRaw: string;
  contentMd: string;
}

/** What the server holds for a page. */
export async function stored(page: Page, pageId: string): Promise<StoredPage> {
  const res = await page.request.get(`/api/v1/pages/${pageId}`);
  expect(res.ok()).toBeTruthy();
  return (await res.json()) as StoredPage;
}

/** Waits until the stored body matches. */
export async function expectStored(
  page: Page,
  pageId: string,
  expected: string | RegExp,
) {
  const poll = expect.poll(async () => (await stored(page, pageId)).contentMd, {
    timeout: 15_000,
  });
  if (typeof expected === "string") await poll.toContain(expected);
  else await poll.toMatch(expected);
}

export function editorBody(page: Page) {
  return page.locator('[data-testid="thicket-editor"] .ProseMirror');
}

export async function openPage(page: Page, pageId: string) {
  await page.goto(`/p/${pageId}`);
  await expect(editorBody(page)).toBeVisible();
}

/** Puts the caret at the end of the given text in the editor. */
export async function caretAfter(page: Page, text: string) {
  await editorBody(page).getByText(text).first().click();
  await page.keyboard.press("End");
}

export async function expectSaved(page: Page) {
  await expect(page.getByTestId("save-status")).toHaveText("Saved", {
    timeout: 10_000,
  });
}

/**
 * Opens one page in two contexts, saves "A first" from the first and leaves
 * the second holding an unsaved "B second", so its conflict dialog is up.
 */
export async function openConflict(
  page: Page,
  browser: Browser,
  title: string,
) {
  const pageId = await createPage(page, title);
  const context = await browser.newContext();
  const other = await context.newPage();
  await signIn(other);
  await openPage(page, pageId);
  await openPage(other, pageId);

  await editorBody(page).click();
  await page.keyboard.type("A first");
  await expectSaved(page);

  await editorBody(other).click();
  await other.keyboard.type("B second");
  await expect(other.getByTestId("conflict-keep-mine")).toBeVisible({
    timeout: 10_000,
  });
  return { pageId, other };
}
