import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";
import {
  createPage,
  editorBody,
  expectStored,
  openPage,
  stored,
} from "./editor-helpers";

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

async function slash(page: Page, query: string) {
  await page.keyboard.type(`/${query}`);
  await expect(page.getByTestId("slash-menu")).toBeVisible();
  await page.keyboard.press("Enter");
}

const cases = [
  { query: "todo", saved: /^[-*] \[ \] typed$/m },
  { query: "quote", saved: /^> typed$/m },
  { query: "divider", saved: /^(\*\*\*|---|___)\n\ntyped$/m },
  { query: "table", saved: /^\| *Column 1 *\| *Column 2 *\| *Column 3 *\|$/m },
];

for (const { query, saved } of cases) {
  test(`the ${query} block is saved`, async ({ page }) => {
    const pageId = await createPage(page, `Slash ${query}`, {
      contentMd: "First.\n",
    });
    const errors: string[] = [];
    page.on("pageerror", (error) => errors.push(error.message));
    await openPage(page, pageId);
    await editorBody(page).getByText("First.").click();
    await page.keyboard.press("End");
    await page.keyboard.press("Enter");
    await slash(page, query);
    await page.keyboard.type("typed");
    await expectStored(page, pageId, saved);
    expect((await stored(page, pageId)).contentMd).toContain("First.\n");
    expect(errors).toEqual([]);
  });
}

test("the code block is inserted on an empty line (R9-F30)", async ({ page }) => {
  const pageId = await createPage(page, "Slash code", {
    contentMd: "First.\n",
  });
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  await openPage(page, pageId);
  await editorBody(page).getByText("First.").click();
  await page.keyboard.press("End");
  await page.keyboard.press("Enter");
  await slash(page, "code");
  await expectStored(page, pageId, /^First\.\n\n```\n```$/m);
  // Typing goes into the new block.
  await editorBody(page).locator(".cm-content").click();
  await page.keyboard.type("typed");
  await expectStored(page, pageId, /^First\.\n\n```\ntyped\n```$/m);
  expect(errors).toEqual([]);
});

test("the menu comes back after source mode", async ({ page }) => {
  const pageId = await createPage(page, "Slash again");
  await openPage(page, pageId);
  // Open and close it once in the first editor.
  await editorBody(page).click();
  await page.keyboard.type("/");
  await expect(page.getByTestId("slash-menu")).toBeVisible();
  await page.keyboard.press("Escape");
  await page.keyboard.press("Backspace");
  await page.keyboard.press("Control+/");
  await expect(page.getByTestId("source-editor")).toBeVisible();
  await page.keyboard.press("Control+/");
  await expect(editorBody(page)).toBeVisible();
  await editorBody(page).click();
  await slash(page, "quote");
  await page.keyboard.type("typed");
  await expectStored(page, pageId, /^> typed$/m);
});
