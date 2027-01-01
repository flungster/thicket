import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";
import {
  caretAfter,
  createPage,
  editorBody,
  expectStored,
  openPage,
} from "./editor-helpers";

/**
 * The Block menu (specs/frontend.md §8): right click, Shift+F10 and a tap on
 * the block handle open the same menu, Shift+right-click keeps the browser's
 * own, and viewers and raw source mode show no block menu.
 */

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/** The FE§8.3 Block menu entries, in order. */
const MENU_ITEMS = [
  "Text",
  "Heading 1",
  "Heading 2",
  "Heading 3",
  "Bulleted list",
  "Numbered list",
  "To-do list",
  "Quote",
  "Callout",
  "Toggle",
  "Code block",
  "Duplicate",
  "Move up",
  "Move down",
  "Delete",
];

async function blockPage(page: Page, title: string) {
  const pageId = await createPage(page, title, {
    contentMd: ["First.", "", "Second.", ""].join("\n"),
  });
  await openPage(page, pageId);
  return pageId;
}

async function expectMenuEntries(menu: ReturnType<Page["getByRole"]>) {
  for (const item of MENU_ITEMS) {
    // V1.1-T19: items with a shortcut append it to their name, e.g.
    // "Heading 1 Ctrl ⌥ 1"; match the label at the start of the name.
    await expect(
      menu.getByRole("menuitem", { name: new RegExp(`^${item}( |$)`) }),
    ).toBeVisible();
  }
}

test("right-clicking a block opens the menu and turns it into a heading", async ({
  page,
}) => {
  const pageId = await blockPage(page, `Block mouse ${Date.now()}`);
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  await editorBody(page).getByText("First.").click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expectMenuEntries(menu);
  await menu.getByRole("menuitem", { name: "Heading 2" }).click();
  await expect(menu).toBeHidden();
  await expect(
    editorBody(page).getByRole("heading", { level: 2, name: "First." }),
  ).toBeVisible();
  await expectStored(page, pageId, /^## First\.$/m);
  expect(errors).toEqual([]);
});

test("Shift+F10 opens the menu for the caret block", async ({ page }) => {
  const pageId = await blockPage(page, `Block keys ${Date.now()}`);
  await editorBody(page).getByText("Second.").click();
  await page.keyboard.press("Shift+F10");
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expectMenuEntries(menu);
  await menu.getByRole("menuitem", { name: "Quote" }).click();
  await expect(menu).toBeHidden();
  await expectStored(page, pageId, /^> Second\.$/m);
});

test.describe("touch", () => {
  test.use({ hasTouch: true });

  test("tapping the block handle opens the menu and duplicates", async ({
    page,
  }) => {
    const pageId = await blockPage(page, `Block touch ${Date.now()}`);
    // Hovering a block shows its grip; tapping the grip opens the menu.
    await editorBody(page).getByText("First.").hover();
    const grip = page.locator(".thicket-drag-handle");
    await expect(grip).toBeVisible();
    const box = await grip.boundingBox();
    expect(box).not.toBeNull();
    await page.touchscreen.tap(
      box!.x + box!.width / 2,
      box!.y + box!.height / 2,
    );
    const menu = page.getByRole("menu");
    await expect(menu).toBeVisible();
    await menu.getByRole("menuitem", { name: "Duplicate" }).click();
    await expect(menu).toBeHidden();
    await expectStored(page, pageId, "First.\n\nFirst.");
  });
});

test("Shift+right-click keeps the browser menu", async ({ page }) => {
  await blockPage(page, `Block shift ${Date.now()}`);
  await editorBody(page)
    .getByText("First.")
    .click({ button: "right", modifiers: ["Shift"] });
  // The app menu must stay closed; the browser shows its own, which
  // Playwright cannot observe.
  await expect(page.getByRole("menu")).toBeHidden();
});

test("a viewer sees no block menu", async ({ page }) => {
  // Roles are faked in the browser, as in page-menu.spec: a MEMBER who is
  // VIEWER in the space cannot edit.
  await page.route("**/api/v1/me", async (route) => {
    const response = await route.fetch();
    await route.fulfill({
      json: { ...(await response.json()), role: "MEMBER" },
    });
  });
  await page.route("**/api/v1/spaces", async (route) => {
    const response = await route.fetch();
    const { items } = (await response.json()) as { items: object[] };
    await route.fulfill({
      json: {
        items: items.map((item) => ({ ...item, myRole: "VIEWER" })),
      },
    });
  });
  const pageId = await blockPage(page, `Block viewer ${Date.now()}`);
  await editorBody(page).getByText("First.").click({ button: "right" });
  await expect(page.getByRole("menu")).toBeHidden();
});

test("raw source mode shows no block menu", async ({ page }) => {
  await blockPage(page, `Block source ${Date.now()}`);
  // Toggle into source mode (Linux CI keyboard: Ctrl+/).
  await page.keyboard.press("Control+/");
  await expect(page.getByTestId("source-editor")).toBeVisible();
  await page.getByTestId("source-editor").click({ button: "right" });
  await expect(page.getByRole("menu")).toBeHidden();
});

test("right-click on a link inside a table opens the Link menu (R9-F07)", async ({
  page,
}) => {
  const md = [
    "Intro.",
    "",
    "| Name | Value |",
    "| --- | --- |",
    "| [cell link](https://example.com/cell) | two |",
  ].join("\n");
  const pageId = await createPage(page, `Block table link ${Date.now()}`, {
    contentMd: md,
  });
  await openPage(page, pageId);
  // The tables' own menus stay away: this is the Link menu.
  await editorBody(page).getByText("cell link").click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Copy link" })).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Edit link" })).toBeVisible();
});

test("a viewer gets the Link menu without its edit actions (R9-F08)", async ({
  page,
}) => {
  // Roles are faked in the browser, as above: a MEMBER who is VIEWER here.
  await page.route("**/api/v1/me", async (route) => {
    const response = await route.fetch();
    await route.fulfill({
      json: { ...(await response.json()), role: "MEMBER" },
    });
  });
  await page.route("**/api/v1/spaces", async (route) => {
    const response = await route.fetch();
    const { items } = (await response.json()) as { items: object[] };
    await route.fulfill({
      json: { items: items.map((item) => ({ ...item, myRole: "VIEWER" })) },
    });
  });
  const md = ["See [the docs](https://example.com/docs) today.", ""].join("\n");
  const pageId = await createPage(page, `Block link viewer ${Date.now()}`, {
    contentMd: md,
  });
  await openPage(page, pageId);
  await editorBody(page).getByText("the docs").click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  // Open and Copy stay; Edit link and Remove link are edit actions.
  await expect(menu.getByRole("menuitem", { name: "Open link" })).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Copy link" })).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Edit link" })).toBeHidden();
  await expect(
    menu.getByRole("menuitem", { name: "Remove link" }),
  ).toBeHidden();
});

test("the Block menu shows its shortcuts (V1.1-T19)", async ({ page }) => {
  await blockPage(page, `Block keys ${Date.now()}`);
  await editorBody(page).getByText("First.").click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  // FE§8.2: ⌘ on macOS, Ctrl elsewhere; CI is Linux.
  await expect(menu.getByRole("menuitem", { name: /Heading 1/ })).toContainText(
    "Ctrl \u2325 1",
  );
});

test("Mod-Alt and Mod-Shift run the Turn into actions (V1.1-T19)", async ({
  page,
}) => {
  const md = ["First.", "", "Second.", "", "Third."].join("\n");
  const pageId = await createPage(page, `Block keys run ${Date.now()}`, {
    contentMd: md,
  });
  await openPage(page, pageId);
  // Linux CI keyboard: Ctrl stands in for Mod. Each shortcut hits a different
  // block, so the assertions stay independent.
  await caretAfter(page, "Third.");
  await page.keyboard.press("Control+Alt+1"); // Heading 1: Mod-Alt-1
  await expectStored(page, pageId, /^# Third\.$/m);

  // Quote is Mod-Shift-B; on Linux that is Ctrl+Shift+B.
  await caretAfter(page, "Second.");
  await page.keyboard.press("Control+Shift+B"); // Quote: Mod-Shift-B
  await expectStored(page, pageId, /^> Second\.$/m);

  // Bulleted list is Mod-Alt-8.
  await caretAfter(page, "First.");
  await page.keyboard.press("Control+Alt+8"); // Bulleted: Mod-Alt-8
  await expectStored(page, pageId, /^- First\.$/m);
});

test("a quote holding a nested list keeps it as a numbered list (R9-F32)", async ({
  page,
}) => {
  const md = [
    "> Intro.",
    ">",
    "> - one **bold**",
    ">   - sub [[Some Page]]",
    "",
  ].join("\n");
  const pageId = await createPage(page, `Block quote list ${Date.now()}`, {
    contentMd: md,
  });
  await openPage(page, pageId);
  await editorBody(page).getByText("Intro.").click({ button: "right" });
  await page.getByRole("menuitem", { name: "Numbered list" }).click();
  await expectStored(page, pageId, /^1\. Intro\.$/m);
  await expectStored(page, pageId, /^2\. one \*\*bold\*\*$/m);
  await expectStored(page, pageId, /^ {3}\S+ sub \[\[Some Page\]\]$/m);
});

test("the Block menu leaves out Code block on a list and a quote (Q-044)", async ({
  page,
}) => {
  const pageId = await createPage(page, `Block no code ${Date.now()}`, {
    contentMd: "- item\n\n> quoted\n\nplain\n",
  });
  await openPage(page, pageId);
  const code = page.getByRole("menuitem", { name: /^Code block/ });
  for (const [text, offered] of [
    ["item", false],
    ["quoted", false],
    ["plain", true],
  ] as const) {
    await editorBody(page)
      .getByText(text, { exact: true })
      .click({ button: "right" });
    await expect(page.getByRole("menuitem", { name: /^Quote/ })).toBeVisible();
    await expect(code).toHaveCount(offered ? 1 : 0);
    await page.keyboard.press("Escape");
    await expect(page.getByRole("menu")).toBeHidden();
  }
});

test("a mouse can move from a block to its handle (R9-F48)", async ({
  page,
}) => {
  const pageId = await createPage(page, `Block mouse handle ${Date.now()}`, {
    contentMd: "- item\n\nFirst line of a paragraph.\\\nSecond.\\\nThird.\n",
  });
  await openPage(page, pageId);
  const grip = page.locator(".thicket-drag-handle");
  // Straight left from a list item, and from the last line of a paragraph
  // down and left of its handle.
  for (const text of ["item", "Third."]) {
    const from = (await editorBody(page).getByText(text).boundingBox())!;
    await page.mouse.move(from.x + 10, from.y + from.height - 4, { steps: 5 });
    await expect(grip).toBeVisible();
    const to = (await grip.boundingBox())!;
    await page.mouse.move(to.x + to.width / 2, to.y + to.height / 2, {
      steps: 20,
    });
    await page.mouse.down();
    await page.mouse.up();
    await expect(page.getByRole("menu"), text).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("menu")).toBeHidden();
  }
});
