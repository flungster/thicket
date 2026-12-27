import { expect, test } from "@playwright/test";
import { runSql, signIn } from "./helpers";
import {
  caretAfter,
  createPage,
  editorBody,
  expectSaved,
  expectStored,
  openConflict,
  openPage,
  stored,
} from "./editor-helpers";

/** Review R4: cases where typed or stored text used to be lost. */
test.beforeEach(async ({ page }) => {
  await signIn(page);
});

test("reloading during a conflict does not overwrite theirs", async ({
  page,
  browser,
}) => {
  const { pageId, other } = await openConflict(page, browser, "Reload conflict");

  await other.reload();
  await expect(other.getByTestId("conflict-keep-mine")).toBeVisible({
    timeout: 10_000,
  });
  // Longer than the autosave debounce.
  await other.waitForTimeout(2_500);
  expect((await stored(page, pageId)).contentMd).toContain("A first");
  expect((await stored(page, pageId)).contentMd).not.toContain("B second");
});

test("reload theirs replaces the text in source mode", async ({
  page,
  browser,
}) => {
  const pageId = await createPage(page, "Source conflict", {
    contentMd: "Base.\n",
  });
  const context = await browser.newContext();
  const other = await context.newPage();
  await signIn(other);
  await openPage(page, pageId);
  await openPage(other, pageId);
  await other.keyboard.press("Control+/");
  const source = other.locator(".cm-content");
  await expect(source).toContainText("Base.");

  await editorBody(page).click();
  await page.keyboard.type("A first ");
  await expectSaved(page);
  await source.click();
  await other.keyboard.type("B second ");

  await other.getByTestId("conflict-reload-theirs").click();
  await expect(source).toContainText("A first");
  await expect(source).not.toContainText("B second");

  await source.click();
  await other.keyboard.press("Control+End");
  await other.keyboard.type("after reload");
  await expectStored(page, pageId, "after reload");
  expect((await stored(page, pageId)).contentMd).toContain("A first");
  expect((await stored(page, pageId)).contentMd).not.toContain("B second");
});

test("a history restore replaces the text in source mode", async ({ page }) => {
  const pageId = await createPage(page, "Source restore");
  const save = async (version: number, contentMd: string) => {
    const res = await page.request.put(`/api/v1/pages/${pageId}`, {
      headers: { "If-Match": `"${version}"` },
      data: { title: "Source restore", contentMd },
    });
    expect(res.ok()).toBeTruthy();
  };
  await save(1, "Original.\n");
  // Outside the coalescing window, so the next save is its own revision.
  runSql(
    `UPDATE page_revisions SET created_at = now() - interval '11 minutes' WHERE page_id = '${pageId}'`,
  );
  await save(2, "Replaced.\n");

  await openPage(page, pageId);
  await page.keyboard.press("Control+/");
  const source = page.locator(".cm-content");
  await expect(source).toContainText("Replaced.");
  await page.getByTestId("history-button").click();
  await page.getByTestId("history-list").locator("button").last().click();
  await page.getByTestId("history-restore").click();
  await page.getByTestId("history-restore-confirm").click();

  await expect(source).toContainText("Original.");
  await source.click();
  await page.keyboard.press("Control+End");
  await page.keyboard.type("after restore");
  await expectStored(page, pageId, "after restore");
  expect((await stored(page, pageId)).contentMd).toContain("Original.");
});

test("editing around an embed saves it as an embed", async ({ page }) => {
  const embed = "![[Elsewhere|0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e]]";
  const target = await createPage(page, "Embed target");
  const link = embed.replace("0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e", target);
  const pageId = await createPage(page, "Embed host", {
    contentMd: `Before ${link} after.\n`,
  });
  await openPage(page, pageId);
  await caretAfter(page, "after.");
  await page.keyboard.type(" More");
  await expectStored(page, pageId, "after. More");
  expect((await stored(page, pageId)).contentMd).toBe(
    `Before ${link} after. More\n`,
  );
});

const FILE_LINK =
  /^\[notes\.txt\]\(\/api\/v1\/files\/[0-9a-f-]{36}\/notes\.txt\)$/m;

test("a pasted file is saved as a link", async ({ page }) => {
  const pageId = await createPage(page, "Paste file");
  await openPage(page, pageId);
  await editorBody(page).click();
  await editorBody(page).evaluate((editor) => {
    const data = new DataTransfer();
    data.items.add(new File(["hello"], "notes.txt", { type: "text/plain" }));
    editor.dispatchEvent(
      new ClipboardEvent("paste", { bubbles: true, clipboardData: data }),
    );
  });
  await expectStored(page, pageId, FILE_LINK);
});

test("a file from the slash menu is saved as a link", async ({ page }) => {
  const pageId = await createPage(page, "Slash file");
  await openPage(page, pageId);
  await editorBody(page).click();
  await page.keyboard.type("/image");
  const chooser = page.waitForEvent("filechooser");
  // The menu renders after the query updates; Enter before that types instead.
  await expect(page.getByTestId("slash-menu")).toBeVisible();
  await page.keyboard.press("Enter");
  await (
    await chooser
  ).setFiles({
    name: "notes.txt",
    mimeType: "text/plain",
    buffer: Buffer.from("hello"),
  });
  await expectStored(page, pageId, FILE_LINK);
});

test("text typed just before switching to source mode is kept", async ({
  page,
}) => {
  const pageId = await createPage(page, "Quick toggle");
  await openPage(page, pageId);
  await editorBody(page).click();
  await page.keyboard.type("typed quickly");
  await page.keyboard.press("Control+/");
  await expect(page.locator(".cm-content")).toContainText("typed quickly");
  await expectStored(page, pageId, "typed quickly");
});

test("text typed just before leaving the page is saved", async ({ page }) => {
  const pageId = await createPage(page, "Quick leave");
  await openPage(page, pageId);
  await editorBody(page).click();
  await page.keyboard.type("typed quickly");
  await page.getByRole("link", { name: "Trash" }).click();
  await expect(page).toHaveURL(/\/trash$/);
  await expectStored(page, pageId, "typed quickly");
});

test("renaming the open page from the tree is not a conflict", async ({
  page,
}) => {
  const title = `Rename open ${Date.now()}`;
  const pageId = await createPage(page, title, { contentMd: "Base.\n" });
  await openPage(page, pageId);

  const row = page.getByRole("treeitem", { name: title });
  await row.hover();
  await row.getByRole("button", { name: `Actions for ${title}` }).click();
  await page.getByRole("menuitem", { name: "Rename" }).click();
  await page.getByTestId("rename-input").fill(`${title} renamed`);
  await page.keyboard.press("Enter");

  await expect(page.getByTestId("page-title")).toHaveValue(`${title} renamed`);
  await caretAfter(page, "Base.");
  await page.keyboard.type(" More");
  await expectStored(page, pageId, "Base. More");
  expect((await stored(page, pageId)).title).toBe(`${title} renamed`);
  await expect(page.getByTestId("conflict-keep-mine")).toBeHidden();
});

test("coming back to a page shows what is stored now", async ({ page }) => {
  const title = `Stale cache ${Date.now()}`;
  const pageId = await createPage(page, title, { contentMd: "Before.\n" });
  await openPage(page, pageId);
  await page.getByRole("link", { name: "Trash" }).click();
  await expect(page.getByRole("heading", { name: "Trash" })).toBeVisible();
  const res = await page.request.put(`/api/v1/pages/${pageId}`, {
    headers: { "If-Match": '"1"' },
    data: { title, contentMd: "Changed elsewhere.\n" },
  });
  expect(res.ok()).toBeTruthy();

  await page.getByRole("treeitem", { name: title }).getByRole("link").click();
  await expect(editorBody(page)).toContainText("Changed elsewhere.");
});

test("Compare shows title, properties and text side by side", async ({
  page,
  browser,
}) => {
  const { pageId, other } = await openConflict(page, browser, "Side by side");
  await page.request.put(`/api/v1/pages/${pageId}`, {
    headers: { "If-Match": `"${(await stored(page, pageId)).version}"` },
    data: { title: "Their title", frontmatterRaw: "owner: ann\n" },
  });
  await other.getByTestId("conflict-compare").click();
  const mine = other.getByTestId("diff-new");
  const theirs = other.getByTestId("diff-old");
  await expect(theirs.filter({ hasText: "Their title" })).toBeVisible();
  await expect(theirs.filter({ hasText: "owner: ann" })).toBeVisible();
  await expect(mine.filter({ hasText: "Side by side" })).toBeVisible();
  await expect(mine.filter({ hasText: "B second" })).toBeVisible();
  const [left, right] = await Promise.all([
    theirs.first().boundingBox(),
    mine.first().boundingBox(),
  ]);
  expect(left!.y).toBe(right!.y);
  expect(left!.x).toBeLessThan(right!.x);
});
