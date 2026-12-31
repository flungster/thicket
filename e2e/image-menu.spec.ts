import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";
import {
  createPage,
  editorBody,
  expectStored,
  openPage,
} from "./editor-helpers";

/**
 * The Image menu (specs/frontend.md §8.3, §8.4): Open image, Download
 * image, Copy link — Remove image, on a right-click inside an image.
 */

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/** A page holding one image pointing at a same-origin URL. */
async function imagePage(page: Page, title: string) {
  // The upload endpoint attaches the file to a page, so the target page
  // exists first; the image then points at its file URL.
  const carrierId = await createPage(page, `Image carrier ${title}`);
  const bytes = Uint8Array.from(
    atob(
      "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==",
    ),
    (c) => c.charCodeAt(0),
  );
  const form = new FormData();
  form.append("file", new Blob([bytes], { type: "image/png" }), "pixel.png");
  form.append("pageId", carrierId);
  const res = await page.request.post("/api/v1/files", { multipart: form });
  expect(res.ok()).toBeTruthy();
  const { url } = (await res.json()) as { url: string };

  const pageId = await createPage(page, title, {
    contentMd: `Before ![pixel.png](${url}) after.\n`,
  });
  await openPage(page, pageId);
  const img = editorBody(page).locator('img[alt="pixel.png"]');
  await expect(img).toBeVisible({ timeout: 10_000 });
  return { pageId, img };
}

test("the Image menu opens on an image with its items", async ({ page }) => {
  const { img } = await imagePage(page, `Image menu ${Date.now()}`);
  await img.click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Open image" }),
  ).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Download image" }),
  ).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Copy link" })).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Remove image" }),
  ).toBeVisible();
});

test("Shift+F10 on an image opens the same menu", async ({ page }) => {
  // FE§8.2: the keyboard trigger opens the menu a right-click opens.
  const { img } = await imagePage(page, `Image keyboard ${Date.now()}`);
  await img.click();
  await page.keyboard.press("Shift+F10");
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Copy link" }),
  ).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();
});

test("Open image opens the image in a new tab", async ({ page }) => {
  const { img } = await imagePage(page, `Image open ${Date.now()}`);
  await img.click({ button: "right" });
  const menu = page.getByRole("menu");
  const [opened] = await Promise.all([
    page.waitForEvent("popup"),
    menu.getByRole("menuitem", { name: "Open image" }).click(),
  ]);
  expect(opened.url()).not.toBe("about:blank");
  await opened.close();
});

test("Download image saves the file", async ({ page }) => {
  const { img } = await imagePage(page, `Image download ${Date.now()}`);
  await img.click({ button: "right" });
  const menu = page.getByRole("menu");
  const [download] = await Promise.all([
    page.waitForEvent("download"),
    menu.getByRole("menuitem", { name: "Download image" }).click(),
  ]);
  expect(download.suggestedFilename()).toBe("pixel.png");
});

test("Copy link copies the absolute image URL", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  const { img } = await imagePage(page, `Image copy ${Date.now()}`);
  await img.click({ button: "right" });
  const menu = page.getByRole("menu");
  await menu.getByRole("menuitem", { name: "Copy link" }).click();
  await expect
    .poll(() => page.evaluate(() => navigator.clipboard.readText()))
    .toMatch(/\/files\/.*pixel\.png$|pixel\.png$/);
});

test("Remove image deletes the image from the document", async ({ page }) => {
  const { pageId, img } = await imagePage(page, `Image remove ${Date.now()}`);
  await img.click({ button: "right" });
  const menu = page.getByRole("menu");
  await menu.getByRole("menuitem", { name: "Remove image" }).click();
  await expect(editorBody(page).locator('img[alt="pixel.png"]')).toHaveCount(
    0,
  );
  await expectStored(page, pageId, "Before");
  await expectStored(page, pageId, /Before\s+after/);
});