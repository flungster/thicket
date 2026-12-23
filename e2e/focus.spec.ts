import { expect, test, type Locator } from "@playwright/test";
import { signIn } from "./helpers";
import { createPage, openPage } from "./editor-helpers";

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/** The focus ring is drawn as a box shadow (FE§7). */
async function expectRing(field: Locator) {
  await expect(field).toBeFocused();
  expect(
    await field.evaluate((el) => getComputedStyle(el).boxShadow),
  ).not.toBe("none");
}

test("the page title and quick switcher show their focus", async ({ page }) => {
  await openPage(page, await createPage(page, "Focus"));
  const title = page.getByTestId("page-title");
  // Reach it from the icon button before it, as a keyboard user does.
  await page.getByTestId("page-icon-button").focus();
  await page.keyboard.press("Tab");
  await expectRing(title);

  await page.keyboard.press("Control+k");
  await expectRing(page.getByTestId("quick-switcher").locator("input"));
});
