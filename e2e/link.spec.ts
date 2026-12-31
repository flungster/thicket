import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";
import {
  createPage,
  editorBody,
  expectStored,
  openPage,
} from "./editor-helpers";

/**
 * Links (specs/frontend.md §8.3 Link, §8.4): add via the toolbar Link
 * button, edit and remove via the Link menu, and paste one URL over a
 * selection to link it.
 */

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

async function linkPage(page: Page, title: string, contentMd: string) {
  const pageId = await createPage(page, title, { contentMd });
  await openPage(page, pageId);
  return pageId;
}

test("the toolbar Link button links the selection", async ({ page }) => {
  const pageId = await linkPage(
    page,
    `Link add ${Date.now()}`,
    "Plain text here.\n",
  );
  // Double click near the left edge lands inside the first word.
  const paragraph = editorBody(page).getByText("Plain text here.");
  await paragraph.dblclick({ position: { x: 10, y: 8 } });
  const toolbar = page.getByTestId("selection-toolbar");
  await expect(toolbar).toBeVisible();
  await toolbar.getByRole("button", { name: "Link" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toBeVisible();
  await dialog.getByLabel("Link address").fill("https://example.com");
  await dialog.getByRole("button", { name: "Save" }).click();
  // Double click near the left edge lands inside the first word, "Plain".
  await expectStored(page, pageId, "[Plain](https://example.com)");
});

test("the Link menu edits and removes a link", async ({ page }) => {
  const pageId = await linkPage(
    page,
    `Link edit ${Date.now()}`,
    "See [the docs](https://example.com/docs) today.\n",
  );
  const link = editorBody(page).getByRole("link", { name: "the docs" });
  await expect(link).toBeVisible();
  await link.click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Open link" })).toBeVisible();
  await menu.getByRole("menuitem", { name: "Edit link" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toBeVisible();
  const address = dialog.getByLabel("Link address");
  await expect(address).toHaveValue("https://example.com/docs");
  await address.fill("https://example.com/new");
  await dialog.getByRole("button", { name: "Save" }).click();
  await expectStored(page, pageId, "[the docs](https://example.com/new)");

  await editorBody(page)
    .getByRole("link", { name: "the docs" })
    .click({ button: "right" });
  await menu.getByRole("menuitem", { name: "Remove link" }).click();
  await expectStored(page, pageId, "See the docs today.");
});

test("the Link menu opens with Shift+F10 on a link", async ({ page }) => {
  // FE§8.2: the keyboard trigger opens the menu a right-click opens.
  await linkPage(
    page,
    `Link keyboard ${Date.now()}`,
    "See [the docs](https://example.com/docs) today.\n",
  );
  const link = editorBody(page).getByRole("link", { name: "the docs" });
  await link.click();
  await page.keyboard.press("Shift+F10");
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Edit link" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();
});

test("the toolbar and Ctrl/Cmd+K open the dialog with a link's address", async ({
  page,
}) => {
  // R9-F16: editing an existing link must start from its own address, not a
  // blank field. Double clicking inside the mark keeps any word selected in it.
  await linkPage(
    page,
    `Link prefill ${Date.now()}`,
    "See [the docs](https://example.com/docs) today.\n",
  );

  // The toolbar Link button.
  const link = editorBody(page).getByRole("link", { name: "the docs" });
  await link.dblclick();
  const toolbar = page.getByTestId("selection-toolbar");
  await expect(toolbar).toBeVisible();
  await toolbar.getByRole("button", { name: "Link" }).click();
  let dialog = page.getByRole("dialog");
  await expect(dialog).toBeVisible();
  await expect(dialog.getByLabel("Link address")).toHaveValue(
    "https://example.com/docs",
  );
  await page.keyboard.press("Escape");

  // The shortcut.
  await link.dblclick();
  await expect(toolbar).toBeVisible();
  await page.keyboard.press("Meta+k");
  dialog = page.getByRole("dialog");
  await expect(dialog).toBeVisible();
  await expect(dialog.getByLabel("Link address")).toHaveValue(
    "https://example.com/docs",
  );
});

test("pasting one URL over a selection links the text", async ({ page }) => {
  const pageId = await linkPage(
    page,
    `Link paste ${Date.now()}`,
    "Keep this text.\n",
  );
  const paragraph = editorBody(page).getByText("Keep this text.");
  await paragraph.dblclick({ position: { x: 20, y: 8 } });
  await expect(page.getByTestId("selection-toolbar")).toBeVisible();
  // Hand the editor a real paste event carrying one URL.
  await editorBody(page).evaluate((el) => {
    const data = new DataTransfer();
    data.setData("text/plain", "https://example.com");
    el.dispatchEvent(
      new ClipboardEvent("paste", {
        bubbles: true,
        cancelable: true,
        clipboardData: data,
      }),
    );
  });
  // The double click landed inside the first word, "Keep".
  await expectStored(page, pageId, "[Keep](https://example.com)");
});

test("Ctrl/Cmd+K with a selection opens the Link dialog; without, ⌘K (V1.1-T21)", async ({
  page,
}) => {
  // FE§8.4: the shortcut serves the editor first — a selection gets the Link
  // dialog, and only an unselected caret (or focus elsewhere) opens the quick
  // switcher. Linux CI keyboard: Ctrl stands in for Mod/Cmd.
  const pageId = await linkPage(page, `Link cmdk ${Date.now()}`, "Plain text here.\n");

  // Selected: the Link dialog opens, not the palette. Double click near the
  // left edge lands inside the first word, "Plain".
  const paragraph = editorBody(page).getByText("Plain text here.");
  await paragraph.dblclick({ position: { x: 10, y: 8 } });
  await page.keyboard.press("Control+k");
  const dialog = page.getByRole("dialog").filter({ has: page.getByLabel("Link address") });
  await expect(dialog).toBeVisible();
  await expect(page.getByTestId("quick-switcher")).toHaveCount(0);
  await dialog.getByLabel("Link address").fill("https://example.com");
  await dialog.getByRole("button", { name: "Save" }).click();
  await expectStored(page, pageId, "[Plain](https://example.com)");

  // No selection: a single click collapses the caret, and ⌘K opens the quick
  // switcher instead.
  await editorBody(page).getByText("text here.").click();
  await page.keyboard.press("Control+k");
  const switcher = page.getByTestId("quick-switcher");
  await expect(switcher).toBeVisible();
  await page.keyboard.press("Escape");
});
