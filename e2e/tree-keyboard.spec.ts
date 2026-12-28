import { expect, test } from "@playwright/test";
import { signIn } from "./helpers";
import { createPage, openPage, stored } from "./editor-helpers";

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

test("a row's actions and rename field work from the keyboard", async ({
  page,
}) => {
  const title = `Keys ${Date.now()}`;
  const pageId = await createPage(page, title);
  // The sidebar keeps the open page's space expanded; "/" then lands here.
  await openPage(page, pageId);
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

test("selecting text in the rename field does not drag the row", async ({
  page,
}) => {
  const title = `Select ${Date.now()}`;
  await createPage(page, `${title} sibling`);
  const pageId = await createPage(page, title);
  const moves: string[] = [];
  page.on("request", (request) => {
    if (request.url().endsWith("/move")) moves.push(request.url());
  });
  // The sidebar keeps the open page's space expanded; "/" then lands here.
  await openPage(page, pageId);
  await page.goto("/");
  const row = page.getByRole("treeitem", { name: new RegExp(`${title}$`) });
  await row.hover();
  await row
    .getByRole("button", { name: `Actions for ${title}`, exact: true })
    .click();
  await page.getByRole("menuitem", { name: "Rename" }).click();

  const input = page.getByTestId("rename-input");
  const box = (await input.boundingBox())!;
  // A row of the same tree, above this one.
  const other = (await page
    .getByRole("treeitem", { name: `${title} sibling` })
    .boundingBox())!;
  await page.mouse.move(box.x + 5, box.y + box.height / 2);
  await page.mouse.down();
  await page.mouse.move(other.x + 40, other.y + other.height / 2, {
    steps: 10,
  });
  await page.mouse.up();
  await expect(input).toBeFocused();
  expect(
    await input.evaluate((el: HTMLInputElement) => el.selectionStart),
  ).toBe(0);
  expect(moves).toEqual([]);
});
