import { expect, test } from "@playwright/test";
import { signIn } from "./helpers";
import { createPage, stored } from "./editor-helpers";

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

test("a row's actions and rename field work from the keyboard", async ({
  page,
}) => {
  const title = `Keys ${Date.now()}`;
  const pageId = await createPage(page, title);
  await page.goto("/");
  const row = page.getByRole("treeitem", { name: title });
  await row.focus();

  // Tab goes from the row to its link, then to the + and ⋯ actions.
  await page.keyboard.press("Tab");
  await page.keyboard.press("Tab");
  await expect(
    row.getByRole("button", { name: `New page under ${title}` }),
  ).toBeFocused();
  await page.keyboard.press("Tab");
  await page.keyboard.press("Enter");
  await page.getByRole("menuitem", { name: "Rename" }).press("Enter");

  const input = page.getByTestId("rename-input");
  await expect(input).toBeFocused();
  await input.fill(`${title} new`);
  await page.keyboard.press("Home");
  await page.keyboard.type("Re: ");
  await page.keyboard.press("End");
  await page.keyboard.press("ArrowLeft");
  await page.keyboard.press("ArrowLeft");
  await page.keyboard.press("ArrowLeft");
  await page.keyboard.type("brand ");
  await expect(input).toBeFocused();
  await page.keyboard.press("Enter");
  await expect
    .poll(async () => (await stored(page, pageId)).title)
    .toBe(`Re: ${title} brand new`);
});
