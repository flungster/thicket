import { expect, test } from "@playwright/test";
import { signIn } from "./helpers";
import {
  caretAfter,
  createPage,
  editorBody,
  expectStored,
  openPage,
  stored,
} from "./editor-helpers";

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

test("content has document styles", async ({ page }) => {
  const pageId = await createPage(page, "Styled", {
    contentMd: "# Heading\n\nBody text.\n\n- bullet\n\n1. number\n",
  });
  await openPage(page, pageId);
  const style = (selector: string, property: string) =>
    editorBody(page)
      .locator(selector)
      .first()
      .evaluate(
        (el, name) => getComputedStyle(el).getPropertyValue(name),
        property,
      );
  expect(await style("p", "font-size")).toBe("16px");
  expect(parseFloat(await style("h1", "font-size"))).toBeGreaterThan(20);
  expect(await style("ul", "list-style-type")).toBe("disc");
  expect(await style("ol", "list-style-type")).toBe("decimal");
});

test("a task item has a checkbox that is saved", async ({ page }) => {
  const pageId = await createPage(page, "Tasks", {
    contentMd: "- [ ] water plants\n",
  });
  await openPage(page, pageId);
  const boxes = editorBody(page).getByRole("checkbox");
  await boxes.first().check();
  await expectStored(page, pageId, /^[-*] \[x\] water plants$/m);

  // The next item starts unchecked.
  await editorBody(page).getByText("water plants").click();
  await page.keyboard.press("End");
  await page.keyboard.press("Enter");
  await page.keyboard.type("feed cat");
  await expectStored(page, pageId, /^[-*] \[ \] feed cat$/m);
  await expect(boxes).toHaveCount(2);
});

test("empty lines are not saved as HTML", async ({ page }) => {
  const pageId = await createPage(page, "Blank lines");
  await openPage(page, pageId);
  await editorBody(page).click();
  await page.keyboard.type("one");
  await page.keyboard.press("Enter");
  await page.keyboard.press("Enter");
  await page.keyboard.press("Enter");
  await page.keyboard.type("two");
  await expectStored(page, pageId, "two");
  expect((await stored(page, pageId)).contentMd).toMatch(/^one\n+two\n$/);
});

test("an empty task item does not stop the page saving", async ({ page }) => {
  const pageId = await createPage(page, "Empty task", {
    contentMd: "Intro\n\n- [ ] one\n",
  });
  await openPage(page, pageId);
  await caretAfter(page, "one");
  await page.keyboard.press("Enter");
  await caretAfter(page, "Intro");
  await page.keyboard.type(" changed");
  await expectStored(page, pageId, "Intro changed");

  await openPage(page, pageId);
  await expect(editorBody(page).getByRole("checkbox")).toHaveCount(2);
});

test("a new to-do list saves before anything is typed", async ({ page }) => {
  const pageId = await createPage(page, "New to-do");
  await openPage(page, pageId);
  await editorBody(page).click();
  await page.keyboard.type("/todo");
  await page.keyboard.press("Enter");
  await expectStored(page, pageId, /^[-*] \[ \] &#x20;$/m);

  await openPage(page, pageId);
  await editorBody(page).getByRole("checkbox").check();
  await expectStored(page, pageId, "[x]");
});

test("editing a table keeps its page links", async ({ page }) => {
  const target = await createPage(page, "Linked");
  const link = `[[Linked\\|${target}]]`;
  const pageId = await createPage(page, "Table links", {
    contentMd: `| a   | b    |\n| --- | ---- |\n| ${link} | cell |\n`,
  });
  await openPage(page, pageId);
  await caretAfter(page, "cell");
  await page.keyboard.type(" edited");
  await expectStored(page, pageId, "cell edited");
  expect((await stored(page, pageId)).contentMd).toContain(link);

  await openPage(page, pageId);
  await expect(editorBody(page).locator("tr").nth(1).locator("td")).toHaveCount(
    2,
  );
});

test("Enter in a task item picks from the open slash menu", async ({ page }) => {
  const pageId = await createPage(page, "Task menu", {
    contentMd: "- [ ] item\n",
  });
  await openPage(page, pageId);
  await caretAfter(page, "item");
  await page.keyboard.type(" /link");
  await page.keyboard.press("Enter");
  await expect(editorBody(page).getByRole("listitem")).toHaveCount(1);
  await expectStored(page, pageId, "item");
  expect((await stored(page, pageId)).contentMd).not.toContain("/link");
});

test("a task item holding only a line break does not stop saving", async ({
  page,
}) => {
  const pageId = await createPage(page, "Broken line task", {
    contentMd: "Intro\n\n- [ ] one\n",
  });
  await openPage(page, pageId);
  await caretAfter(page, "one");
  await page.keyboard.press("Enter");
  await page.keyboard.press("Shift+Enter");
  await caretAfter(page, "Intro");
  await page.keyboard.type(" changed");
  await expectStored(page, pageId, "Intro changed");
});

test("an empty nested bullet leaves its parent a list item", async ({
  page,
}) => {
  const pageId = await createPage(page, "Nested empty", {
    contentMd: "- one\n",
  });
  await openPage(page, pageId);
  await caretAfter(page, "one");
  await page.keyboard.press("Enter");
  await page.keyboard.press("Tab");
  await expectStored(page, pageId, /^\s+[-*]/m);

  await openPage(page, pageId);
  await expect(editorBody(page).getByRole("listitem")).toHaveCount(2);
  await expect(editorBody(page).getByRole("heading")).toHaveCount(0);
});

test("Enter in a code block inside a task item adds a line", async ({
  page,
}) => {
  const pageId = await createPage(page, "Task code", {
    contentMd: "- [ ] run this\n\n  ```\n  ls\n  ```\n",
  });
  await openPage(page, pageId);
  await caretAfter(page, "ls");
  await page.keyboard.press("Enter");
  await page.keyboard.type("pwd");
  await expectStored(page, pageId, /ls\n\s*pwd/);
  await expect(editorBody(page).getByRole("checkbox")).toHaveCount(1);
});
