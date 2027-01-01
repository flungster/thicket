import fs from "node:fs";
import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";
import { editorBody, expectStored, openPage, stored } from "./editor-helpers";

/**
 * Collections in the UI (implementation-plan M5-T05a done-when): create a
 * collection both ways — the sidebar's "New collection" and a page's "Turn
 * into collection" — manage its view tabs, turn it back into a page, and
 * see the rows as subpages.
 *
 * auth.spec.ts consumes the one-shot setup, so this spec signs in via the
 * shared session helper (login rate limit is 5/min per IP).
 */
test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/** Creates a space through the API and returns its id and slug. */
async function createSpace(
  page: Page,
  name: string,
): Promise<{ id: string; slug: string }> {
  const res = await page.request.post("/api/v1/spaces", {
    data: { name },
  });
  expect(res.ok()).toBeTruthy();
  const space = (await res.json()) as { id: string; slug: string };
  return space;
}

/** Creates a page through the API; returns its id. */
async function createDoc(
  page: Page,
  spaceId: string,
  title: string,
  data: { contentMd?: string } = {},
): Promise<string> {
  const res = await page.request.post("/api/v1/pages", {
    data: { spaceId, title, contentMd: "", ...data },
  });
  expect(res.ok()).toBeTruthy();
  return ((await res.json()) as { id: string }).id;
}

/** Converts a page into a collection through the API; returns the first view's id. */
async function makeCollection(page: Page, pageId: string): Promise<string> {
  const converted = await page.request.post(
    `/api/v1/pages/${pageId}/collection`,
  );
  expect(converted.ok()).toBeTruthy();
  const views = (await (
    await page.request.get(`/api/v1/collections/${pageId}/views`)
  ).json()) as { items: { id: string }[] };
  return views.items[0]?.id ?? "";
}

/** The tree row of one page, keyed by its id. */
function row(page: Page, id: string) {
  return page.locator(`[data-page-id="${id}"]`);
}

test("empty states offer the next action to editors (V1.2-T10b)", async ({
  page,
}) => {
  const space = await createSpace(page, `Empty ${Date.now()}`);

  // A brand-new space points at the + that creates a root page.
  await page.goto(`/s/${space.slug}`);
  await expect(page.getByTestId("space-root-pages")).toContainText(
    "No pages yet. Create one with the + above.",
  );

  // An empty collection grid points at New row.
  const doc = await createDoc(page, space.id, "Empty");
  await makeCollection(page, doc);
  await openPage(page, doc);
  await expect(page.getByTestId("grid-empty")).toContainText(
    "No rows yet. Add one with + New row above.",
  );
});

test("a new collection from the sidebar gets views that can be managed", async ({
  page,
}) => {
  const stamp = Date.now();
  const spaceName = `Coll side ${stamp}`;
  const space = await createSpace(page, spaceName);
  await page.goto(`/s/${space.slug}`);

  // FE§3: "New collection" sits next to "New page" in the sidebar.
  await page
    .getByRole("button", { name: `New collection in ${spaceName}` })
    .click();

  // Wait until the created collection shows up as a leaf in the tree.
  let leafId = "";
  await expect
    .poll(async () => {
      const tree = (await (
        await page.request.get(`/api/v1/spaces/${space.id}/tree`)
      ).json()) as { items: { id: string; isCollection: boolean }[] };
      leafId = tree.items.find((item) => item.isCollection)?.id ?? "";
      return leafId !== "";
    })
    .toBe(true);
  await page.goto(`/p/${leafId}`);

  // The collection page shows the default view's tab.
  await expect(page.getByTestId("page-screen")).toBeVisible();
  await expect(page.getByTestId("view-tabs")).toBeVisible();
  await expect(page.getByTestId("view-tab-All")).toBeVisible();

  // Create a second view through the dialog.
  await page.getByTestId("new-view-button").click();
  await page.getByTestId("new-view-name").fill("Second");
  await page.getByTestId("create-view-submit").click();
  await expect(page.getByTestId("view-tab-Second")).toBeVisible();

  // Rename it by double-clicking the tab.
  await page.getByTestId("view-tab-Second").dblclick();
  const rename = page.getByTestId("view-rename-input");
  await rename.fill("Renamed");
  await rename.press("Enter");
  await expect(page.getByTestId("view-tab-Renamed")).toBeVisible();

  // Delete it after confirming.
  await page.getByTestId("view-tab-Renamed").click();
  await page.getByRole("button", { name: "Delete view Renamed" }).click();
  await page.getByTestId("confirm-delete-view").click();
  await expect(page.getByTestId("view-tab-Renamed")).toHaveCount(0);
  await expect(page.getByTestId("view-tab-All")).toBeVisible();
});

test("turning a page into a collection and back keeps its rows", async ({
  page,
}) => {
  const stamp = Date.now();
  const spaceName = `Coll turn ${stamp}`;
  const space = await createSpace(page, spaceName);
  const docId = await createDoc(page, space.id, `Docs ${stamp}`);
  const rowId = await createDoc(page, space.id, `Row ${stamp}`);
  // Make the row a child of the doc, so it becomes a collection row.
  const moved = await page.request.post(`/api/v1/pages/${rowId}/move`, {
    data: { parentId: docId },
  });
  expect(moved.ok()).toBeTruthy();

  await page.goto(`/s/${space.slug}`);

  // FE§3: "Turn into collection" lives in the page's ⋯ menu.
  await row(page, docId).hover();
  await page.getByRole("button", { name: `Actions for Docs ${stamp}` }).click();
  await page.getByRole("menuitem", { name: "Turn into collection" }).click();
  // The tree refetches once the conversion lands: the page is a leaf now.
  await expect(
    row(page, docId).getByRole("button", { name: "Expand" }),
  ).toHaveCount(0);

  // The page is now a collection with the default view.
  await page.goto(`/p/${docId}`);
  await expect(page.getByTestId("view-tab-All")).toBeVisible();

  // Turn it back: confirmation dialog first, then the views are gone.
  await page.goto(`/s/${space.slug}`);
  await row(page, docId).hover();
  await page.getByRole("button", { name: `Actions for Docs ${stamp}` }).click();
  await page.getByRole("menuitem", { name: "Turn back into page" }).click();
  await page.getByTestId("confirm-turn-back").click();
  // The tree refetches once the turn-back lands: the page can expand again.
  await expect(
    row(page, docId).getByRole("button", { name: "Expand" }),
  ).toBeVisible();

  await page.goto(`/p/${docId}`);
  await expect(page.getByTestId("view-tabs")).toHaveCount(0);
  // The rows are ordinary subpages now: the sidebar shows them, the page need not.
  await row(page, docId).getByRole("button", { name: "Expand" }).click();
  await expect(row(page, rowId)).toBeVisible();
  await expect(page.getByTestId("subpages-section")).toHaveCount(0);
});

test("a row lists its subpages, which the sidebar does not show", async ({
  page,
}) => {
  const stamp = Date.now();
  const space = await createSpace(page, `Coll subpages ${stamp}`);
  const collectionId = await createDoc(page, space.id, `Docs ${stamp}`);
  await makeCollection(page, collectionId);
  const create = async (parentId: string, title: string) => {
    const res = await page.request.post("/api/v1/pages", {
      data: { spaceId: space.id, parentId, title, contentMd: "" },
    });
    expect(res.ok()).toBeTruthy();
    return ((await res.json()) as { id: string }).id;
  };
  const rowId = await create(collectionId, `Row ${stamp}`);
  const belowId = await create(rowId, `Below ${stamp}`);
  await create(belowId, `Deep ${stamp}`);

  await page.goto(`/p/${rowId}`);
  const subpages = page.getByTestId("subpages-section");
  await subpages.getByRole("link", { name: `Below ${stamp}` }).click();
  await expect(
    subpages.getByRole("link", { name: `Deep ${stamp}` }),
  ).toBeVisible();
});

test("the grid adds columns of the four basic types and edits cells", async ({
  page,
}) => {
  const stamp = Date.now();
  const space = await createSpace(page, `Coll grid ${stamp}`);
  await page.goto(`/s/${space.slug}`);
  await page
    .getByRole("button", { name: `New collection in Coll grid ${stamp}` })
    .click();
  let leafId = "";
  await expect
    .poll(async () => {
      const tree = (await (
        await page.request.get(`/api/v1/spaces/${space.id}/tree`)
      ).json()) as { items: { id: string; isCollection: boolean }[] };
      leafId = tree.items.find((item) => item.isCollection)?.id ?? "";
      return leafId !== "";
    })
    .toBe(true);
  await page.goto(`/p/${leafId}`);

  // Add the four basic property types through the column dialog.
  for (const [name, type] of [
    ["Notes", "Text"],
    ["Count", "Number"],
    ["Done", "Checkbox"],
    ["Site", "URL"],
  ] as const) {
    await page.getByTestId("new-column-button").click();
    await page.getByTestId("column-name").fill(name);
    await page.getByTestId("column-type").selectOption(type);
    await page.getByTestId("column-create").click();
    await expect(page.getByRole("columnheader", { name })).toBeVisible();
  }

  // One row to edit.
  await page.getByTestId("new-row-button").click();
  const title = page.getByTestId("row-title-Untitled");
  await expect(title).toBeVisible();

  // Edit one cell of each editable type; Enter or blur saves.
  const notes = page.getByTestId("cell-notes");
  await notes.click();
  await page.getByTestId("cell-editor-notes").fill("hello grid");
  await page.getByTestId("cell-editor-notes").press("Enter");
  await expect(notes).toHaveText("hello grid");

  const count = page.getByTestId("cell-count");
  await count.click();
  await page.getByTestId("cell-editor-count").fill("7");
  await page.getByTestId("cell-editor-count").press("Enter");
  await expect(count).toHaveText("7");

  const done = page.getByTestId("cell-done");
  await done.click();
  // The checkbox state is the aria-checked attribute (the lucide icon
  // carries no text) — V1.1-T01.
  await expect(done).toHaveAttribute("aria-checked", "true");

  const site = page.getByTestId("cell-site");
  await site.click();
  await page.getByTestId("cell-editor-site").fill("https://example.com");
  await page.getByTestId("cell-editor-site").press("Enter");
  await expect(
    site.getByRole("link", { name: "https://example.com" }),
  ).toBeVisible();

  // Reload: the values persisted through the properties patch.
  await page.reload();
  await expect(page.getByTestId("cell-notes")).toHaveText("hello grid");
  await expect(page.getByTestId("cell-count")).toHaveText("7");
  await expect(page.getByTestId("cell-done")).toHaveAttribute(
    "aria-checked",
    "true",
  );
  await expect(
    page
      .getByTestId("cell-site")
      .getByRole("link", { name: "https://example.com" }),
  ).toBeVisible();
});

test("text and checkbox cells edit with only the keyboard", async ({
  page,
}) => {
  const stamp = Date.now();
  const { leafId } = await newCollection(page, `Coll kbd ${stamp}`);
  await page.goto(`/p/${leafId}`);

  // A text and a checkbox column.
  for (const [name, type] of [
    ["Note", "Text"],
    ["Done", "Checkbox"],
  ] as const) {
    await page.getByTestId("new-column-button").click();
    await page.getByTestId("column-name").fill(`${name}${stamp}`);
    await page.getByTestId("column-type").selectOption(type);
    await page.getByTestId("column-create").click();
  }

  // One row.
  await page.getByTestId("new-row-button").click();

  const note = page.getByTestId(`cell-note${stamp}`);
  await expect(note).toBeVisible();

  await note.focus();
  await page.keyboard.press("Enter");
  const editor = page.getByTestId(`cell-editor-note${stamp}`);
  await expect(editor).toBeVisible();
  await page.keyboard.type(`typed ${stamp}`);
  // Enter saves, and focus returns to the cell.
  await page.keyboard.press("Enter");
  await expect(note).toHaveText(`typed ${stamp}`);
  await expect(note).toBeFocused(); // auto-retries: fails if focus never returns.

  // The checkbox is a button with role=checkbox; Space toggles it.
  const done = page.getByTestId(`cell-done${stamp}`);
  await expect(done).toHaveAttribute("role", "checkbox");
  await done.focus();
  await page.keyboard.press("Space"); // Enter works too: a native button fires on both.
  await expect(done).toHaveAttribute("aria-checked", "true");
});

test("option cells pick, rename and delete options", async ({ page }) => {
  const stamp = Date.now();
  const space = await createSpace(page, `Coll opts ${stamp}`);
  await page.goto(`/s/${space.slug}`);
  await page
    .getByRole("button", { name: `New collection in Coll opts ${stamp}` })
    .click();
  let leafId = "";
  await expect
    .poll(async () => {
      const tree = (await (
        await page.request.get(`/api/v1/spaces/${space.id}/tree`)
      ).json()) as { items: { id: string; isCollection: boolean }[] };
      leafId = tree.items.find((item) => item.isCollection)?.id ?? "";
      return leafId !== "";
    })
    .toBe(true);
  await page.goto(`/p/${leafId}`);

  // Add a STATUS column; the UI creates it with the default options (COL§2).
  await page.getByTestId("new-column-button").click();
  await page.getByTestId("column-name").fill("State");
  await page.getByTestId("column-type").selectOption("Status");
  await page.getByTestId("column-create").click();
  await expect(page.getByRole("columnheader", { name: "State" })).toBeVisible();

  await page.getByTestId("new-row-button").click();
  await expect(page.getByTestId("row-title-Untitled")).toBeVisible();

  // Pick a value in the option popover.
  await page.getByTestId("cell-state").click();
  await page.getByTestId("option-Doing").click();
  await expect(page.getByTestId("option-chip-Doing")).toBeVisible();

  // Rename the option: the schema PUT carries optionRenames (COL§2.3) and
  // the server job updates the rows. The schema refetches at once; the cell
  // only changes when the job ends and the rows are invalidated — no reload.
  await page.getByTestId("cell-state").click();
  await page.getByTestId("option-rename-Doing").click();
  const rename = page.getByTestId("option-rename-input");
  await rename.fill("In progress");
  await rename.press("Enter");

  // Close the popover the rename left open.
  await page.keyboard.press("Escape");
  // The chip inside the cell updates only when the job
  // ends and invalidates the rows (COL§2.3). Fails if that invalidation is gone.
  await expect(
    page.getByTestId("cell-state").getByTestId("option-chip-In progress"),
  ).toBeVisible({ timeout: 15000 });

  // Delete an option: the row keeps its value, shown greyed (COL§2).
  await page.getByTestId("cell-state").click();
  await page.getByTestId("option-delete-In progress").click();
  await expect(page.getByTestId("option-delete-confirm")).toBeVisible();
  await page.getByTestId("option-delete-yes").click();

  await page.reload();
  const chip = page.getByTestId("option-chip-In progress");
  await expect(chip).toBeVisible();
  // Greyed: an unknown option value carries no option color classes.
  await expect(chip).toHaveClass(/text-text-muted/);
});

test("select cells pick options that persist", async ({ page }) => {
  const stamp = Date.now();
  const space = await createSpace(page, `Coll select ${stamp}`);
  await page.goto(`/s/${space.slug}`);
  await page
    .getByRole("button", { name: `New collection in Coll select ${stamp}` })
    .click();
  let leafId = "";
  await expect
    .poll(async () => {
      const tree = (await (
        await page.request.get(`/api/v1/spaces/${space.id}/tree`)
      ).json()) as { items: { id: string; isCollection: boolean }[] };
      leafId = tree.items.find((item) => item.isCollection)?.id ?? "";
      return leafId !== "";
    })
    .toBe(true);
  await page.goto(`/p/${leafId}`);

  // A Select column starts with no options (COL§2), so create two in the cell.
  await page.getByTestId("new-column-button").click();
  await page.getByTestId("column-name").fill("Label");
  await page.getByTestId("column-type").selectOption("Select");
  await page.getByTestId("column-create").click();

  await page.getByTestId("new-row-button").click();
  await expect(page.getByTestId("row-title-Untitled")).toBeVisible();

  await page.getByTestId("cell-label").click();
  for (const name of ["Red", "Blue"]) {
    await page.getByTestId("option-new-name").fill(name);
    await page.getByTestId("option-create").click();
  }

  // Single-select closes the popover when an option is picked.
  await page.getByTestId("option-Red").click();
  await expect(page.getByTestId("option-chip-Red")).toBeVisible();

  // The value survives a reload.
  await page.reload();
  await expect(page.getByTestId("option-chip-Red")).toBeVisible({
    timeout: 15000,
  });
});

test("multi-select cells toggle a list that persists", async ({ page }) => {
  const stamp = Date.now();
  const space = await createSpace(page, `Coll multi ${stamp}`);
  await page.goto(`/s/${space.slug}`);
  await page
    .getByRole("button", { name: `New collection in Coll multi ${stamp}` })
    .click();
  let leafId = "";
  await expect
    .poll(async () => {
      const tree = (await (
        await page.request.get(`/api/v1/spaces/${space.id}/tree`)
      ).json()) as { items: { id: string; isCollection: boolean }[] };
      leafId = tree.items.find((item) => item.isCollection)?.id ?? "";
      return leafId !== "";
    })
    .toBe(true);
  await page.goto(`/p/${leafId}`);

  // A Multi-select column starts with no options (COL§2), so create two.
  await page.getByTestId("new-column-button").click();
  await page.getByTestId("column-name").fill("Tags");
  await page.getByTestId("column-type").selectOption("Multi-select");
  await page.getByTestId("column-create").click();

  await page.getByTestId("new-row-button").click();
  await expect(page.getByTestId("row-title-Untitled")).toBeVisible();

  // The popover stays open between toggles; each pick appends to the list.
  await page.getByTestId("cell-tags").click();
  for (const name of ["Home", "Lab"]) {
    await page.getByTestId("option-new-name").fill(name);
    await page.getByTestId("option-create").click();
  }

  // The popover lists every option with its own chip, so the cell's chips are
  // scoped to cell-tags.
  const chip = (name: string) =>
    page.getByTestId("cell-tags").getByTestId(`option-chip-${name}`);
  await page.getByTestId("option-Home").click();
  await expect(chip("Home")).toBeVisible();
  await page.getByTestId("option-Lab").click();
  // Both chips sit in the cell at once: a list, not one replaced value.
  await expect(chip("Home")).toBeVisible();
  await expect(chip("Lab")).toBeVisible();

  // Toggling one back off removes only that entry.
  await page.getByTestId("option-Home").click();
  await expect(chip("Home")).toBeHidden();

  // The remaining list survives a reload.
  await page.keyboard.press("Escape");
  await page.reload();
  await expect(chip("Lab")).toBeVisible({ timeout: 15000 });
});

test("the date cell picks and types dates that persist", async ({ page }) => {
  const stamp = Date.now();
  const space = await createSpace(page, `Coll date ${stamp}`);
  await page.goto(`/s/${space.slug}`);
  await page
    .getByRole("button", { name: `New collection in Coll date ${stamp}` })
    .click();
  let leafId = "";
  await expect
    .poll(async () => {
      const tree = (await (
        await page.request.get(`/api/v1/spaces/${space.id}/tree`)
      ).json()) as { items: { id: string; isCollection: boolean }[] };
      leafId = tree.items.find((item) => item.isCollection)?.id ?? "";
      return leafId !== "";
    })
    .toBe(true);
  await page.goto(`/p/${leafId}`);

  await page.getByTestId("new-column-button").click();
  await page.getByTestId("column-name").fill("Due");
  await page.getByTestId("column-type").selectOption("Date");
  await page.getByTestId("column-create").click();
  await expect(page.getByRole("columnheader", { name: "Due" })).toBeVisible();

  await page.getByTestId("new-row-button").click();
  await expect(page.getByTestId("row-title-Untitled")).toBeVisible();

  // Pick a day from the calendar.
  await page.getByTestId("date-open").click();
  await page.getByTestId("date-day-15").click();
  const cell = page.getByTestId("cell-due");
  await expect(cell.getByRole("textbox")).toHaveValue(/-\d{2}-15$/);

  // Reload persists it.
  await page.reload();
  await expect(cell.getByRole("textbox")).toHaveValue(/-\d{2}-15$/);

  // Typing a full date also saves.
  const editor = cell.getByRole("textbox");
  await editor.fill("2027-03-14");
  await editor.press("Enter");
  await page.reload();
  await expect(cell.getByRole("textbox")).toHaveValue("2027-03-14");
});

test("person and page link cells pick values that persist", async ({
  page,
}) => {
  const stamp = Date.now();
  const space = await createSpace(page, `Coll links ${stamp}`);
  // A page for the PAGE_LINK picker to suggest.
  await createDoc(page, space.id, `Target ${stamp}`);

  await page.goto(`/s/${space.slug}`);
  await page
    .getByRole("button", { name: `New collection in Coll links ${stamp}` })
    .click();
  let leafId = "";
  await expect
    .poll(async () => {
      const tree = (await (
        await page.request.get(`/api/v1/spaces/${space.id}/tree`)
      ).json()) as { items: { id: string; isCollection: boolean }[] };
      leafId = tree.items.find((item) => item.isCollection)?.id ?? "";
      return leafId !== "";
    })
    .toBe(true);
  await page.goto(`/p/${leafId}`);

  // Two columns: PERSON and PAGE_LINK.
  for (const [name, type] of [
    ["Owner", "Person"],
    ["Related", "Page link"],
  ] as const) {
    await page.getByTestId("new-column-button").click();
    await page.getByTestId("column-name").fill(name);
    await page.getByTestId("column-type").selectOption(type);
    await page.getByTestId("column-create").click();
    await expect(page.getByRole("columnheader", { name })).toBeVisible();
  }

  await page.getByTestId("new-row-button").click();
  await expect(page.getByTestId("row-title-Untitled")).toBeVisible();

  // The person picker lists space members by username. Scoped to the cell:
  // the column menu button's label also contains the column name.
  await page
    .getByTestId("cell-owner")
    .getByRole("button", { name: "Owner" })
    .click();
  await page.getByTestId("person-ann").click();
  await expect(page.getByTestId("cell-owner")).toContainText("ann");

  // The page link picker suggests pages; the cell shows the target's title.
  await page
    .getByTestId("cell-related")
    .getByRole("button", { name: "Related" })
    .click();
  const query = page.getByTestId("link-query");
  await query.fill(`Target ${stamp}`);
  await page.getByTestId(`link-Target ${stamp}`).click();
  await expect(page.getByTestId("cell-related")).toContainText(
    `Target ${stamp}`,
  );

  // Reload: both values persist and the link still resolves to its title.
  await page.reload();
  await expect(page.getByTestId("cell-owner")).toContainText("ann");
  await expect(page.getByTestId("cell-related")).toContainText(
    `Target ${stamp}`,
  );
});

/** Creates a space and a collection in it; returns the collection page id. */
async function newCollection(
  page: Page,
  name: string,
): Promise<{ spaceId: string; leafId: string }> {
  const space = await createSpace(page, name);
  await page.goto(`/s/${space.slug}`);
  await page.getByRole("button", { name: `New collection in ${name}` }).click();
  let leafId = "";
  await expect
    .poll(async () => {
      const tree = (await (
        await page.request.get(`/api/v1/spaces/${space.id}/tree`)
      ).json()) as { items: { id: string; isCollection: boolean }[] };
      leafId = tree.items.find((item) => item.isCollection)?.id ?? "";
      return leafId !== "";
    })
    .toBe(true);
  return { spaceId: space.id, leafId };
}

/** Adds a text column through the grid's New column dialog. */
async function addTextColumn(page: Page, name: string) {
  await page.getByTestId("new-column-button").click();
  await page.getByTestId("column-name").fill(name);
  await page.getByTestId("column-type").selectOption("Text");
  await page.getByTestId("column-create").click();
  await expect(page.getByRole("columnheader", { name })).toBeVisible();
}

test("an editor's column layout persists across reload", async ({ page }) => {
  const stamp = Date.now();
  const { leafId } = await newCollection(page, `Coll layout ${stamp}`);
  await page.goto(`/p/${leafId}`);
  await addTextColumn(page, `Alpha${stamp}`);
  await addTextColumn(page, `Beta${stamp}`);

  // Drag the Alpha header onto Beta: the order becomes Title, Beta, Alpha.
  const alpha = page.getByTestId(`column-header-alpha${stamp}`);
  const beta = page.getByTestId(`column-header-beta${stamp}`);
  const a = await alpha.boundingBox();
  const b = await beta.boundingBox();
  expect(a && b).toBeTruthy();
  await page.mouse.move(a!.x + a!.width / 2, a!.y + a!.height / 2);
  await page.mouse.down();
  await page.mouse.move(b!.x + b!.width - 4, b!.y + b!.height / 2, {
    steps: 10,
  });
  await page.mouse.up();
  await expect
    .poll(async () =>
      (await page.getByRole("columnheader").allTextContents())
        .map((t) => t.trim())
        .join("|"),
    )
    .toBe(`Title|Beta${stamp}|Alpha${stamp}`);

  // Resize Alpha by +120px via its right-edge handle.
  const handle = page.getByTestId(`column-resize-alpha${stamp}`);
  const hbox = await handle.boundingBox();
  expect(hbox).toBeTruthy();
  const before = (await alpha.boundingBox())!.width;
  await page.mouse.move(hbox!.x + 1, hbox!.y + hbox!.height / 2);
  await page.mouse.down();
  await page.mouse.move(hbox!.x + 121, hbox!.y + hbox!.height / 2, {
    steps: 5,
  });
  await page.mouse.up();
  await expect
    .poll(async () => (await alpha.boundingBox())!.width)
    .toBeGreaterThan(before + 60);

  // Hide Beta through the Columns menu.
  await page.getByTestId("columns-button").click();
  await page.getByTestId(`column-toggle-beta${stamp}`).uncheck();
  await expect(
    page.getByRole("columnheader", { name: `Beta${stamp}` }),
  ).toBeHidden();

  // Reload: order, width and visibility all survived (editor saved at once).
  // Beta stays hidden — the reload poll sees the visible columns only.
  await page.reload();
  await expect
    .poll(async () =>
      (await page.getByRole("columnheader").allTextContents())
        .map((t) => t.trim())
        .join("|"),
    )
    .toBe(`Title|Alpha${stamp}`);
  await expect(
    page.getByRole("columnheader", { name: `Beta${stamp}` }),
  ).toBeHidden();
  await expect
    .poll(
      async () =>
        (await page.getByTestId(`column-header-alpha${stamp}`).boundingBox())!
          .width,
    )
    .toBeGreaterThan(before + 60);
});

test("a column added after a saved layout shows in that view", async ({
  page,
}) => {
  const stamp = Date.now();
  const { leafId } = await newCollection(page, `Coll addcol ${stamp}`);
  await page.goto(`/p/${leafId}`);
  await addTextColumn(page, `Alpha${stamp}`);

  // Save the layout by resizing Alpha: this writes columns into the view.
  const handle = page.getByTestId(`column-resize-alpha${stamp}`);
  const hbox = await handle.boundingBox();
  expect(hbox).toBeTruthy();
  await page.mouse.move(hbox!.x + 1, hbox!.y + hbox!.height / 2);
  await page.mouse.down();
  await page.mouse.move(hbox!.x + 121, hbox!.y + hbox!.height / 2, {
    steps: 5,
  });
  await page.mouse.up();

  // The saved layout lists Alpha only; a new column must still appear.
  await addTextColumn(page, `Beta${stamp}`);
  const beta = page.getByRole("columnheader", { name: `Beta${stamp}` });
  await expect(beta).toBeVisible();

  await page.reload();
  await expect(beta).toBeVisible();
  await expect
    .poll(async () =>
      (await page.getByRole("columnheader").allTextContents())
        .map((t) => t.trim())
        .join("|"),
    )
    .toBe(`Title|Alpha${stamp}|Beta${stamp}`);
});

test("a viewer adjusts columns locally without saving", async ({ page }) => {
  const stamp = Date.now();
  const { spaceId, leafId } = await newCollection(
    page,
    `Coll vlayout ${stamp}`,
  );
  await page.goto(`/p/${leafId}`);
  await addTextColumn(page, `Hidden${stamp}`);

  // Fake a viewer role in the browser (as read-only.spec.ts does): both the
  // space role and the account role, since a global ADMIN may edit anywhere.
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
  await page.goto(`/p/${leafId}`);

  await page.getByTestId("columns-button").click();
  await page.getByTestId(`column-toggle-hidden${stamp}`).uncheck();
  await expect(
    page.getByRole("columnheader", { name: `Hidden${stamp}` }),
  ).toBeHidden();

  // A reload brings the column back: nothing was saved (COL§3.2).
  await page.reload();
  await expect(
    page.getByRole("columnheader", { name: `Hidden${stamp}` }),
  ).toBeVisible();

  // The saved view definition holds only the layout written when the column
  // was added; the viewer's local toggle saved nothing.
  const views = (await (
    await page.request.get(`/api/v1/collections/${leafId}/views`)
  ).json()) as { items: { definition: Record<string, unknown> }[] };
  expect(views.items[0]?.definition.columns).toEqual([
    { key: `hidden${stamp}` },
  ]);
  void spaceId;
});

test("the column menu renames, deletes and retypes a column", async ({
  page,
}) => {
  const stamp = Date.now();
  const { leafId } = await newCollection(page, `Coll menu ${stamp}`);
  await page.goto(`/p/${leafId}`);
  await addTextColumn(page, `Alpha${stamp}`);

  // A row with a value in the column, so the delete keeps data.
  await page.getByTestId("new-row-button").click();
  const cell = page.getByTestId(`cell-alpha${stamp}`);
  await cell.click();
  await page.getByTestId(`cell-editor-alpha${stamp}`).fill("keep me");
  await page.getByTestId(`cell-editor-alpha${stamp}`).press("Enter");
  await expect(cell).toHaveText("keep me");

  // Delete: the confirmation removes the column; the row data stays
  // (COL§2). The key is immutable, so re-adding the same name shows the
  // value again under the same key.
  await page.getByTestId(`column-menu-button-alpha${stamp}`).click();
  await page.getByRole("menuitem", { name: "Delete" }).click();
  await page.getByTestId("column-delete-confirm").click();
  await expect(
    page.getByRole("columnheader", { name: `Alpha${stamp}` }),
  ).toBeHidden();
  await page.getByTestId("new-column-button").click();
  await page.getByTestId("column-name").fill(`Alpha${stamp}`);
  await page.getByTestId("column-type").selectOption("Text");
  await page.getByTestId("column-create").click();
  await expect(page.getByTestId(`cell-alpha${stamp}`)).toHaveText("keep me");

  // Rename: the menu's Rename item reaches the header; the key stays.
  await page.getByTestId(`column-menu-button-alpha${stamp}`).click();
  await page.getByRole("menuitem", { name: "Rename" }).click();
  await page.getByTestId("column-rename-input").fill(`Renamed${stamp}`);
  await page.getByTestId("column-rename-save").click();
  await expect(
    page.getByRole("columnheader", { name: `Renamed${stamp}` }),
  ).toBeVisible();

  // Type change: the dialog reports the COLLECTION_RETYPE outcome. The value
  // "keep me" does not convert to a number, so it stays unconverted.
  await page.getByTestId(`column-menu-button-alpha${stamp}`).click();
  await page.getByRole("menuitem", { name: "Change type" }).click();
  await page.getByTestId("column-type-select").selectOption("Number");
  await page.getByTestId("column-type-confirm").click();
  const result = page.getByTestId("retype-result");
  await expect(result).toBeVisible();
  await expect(result).toContainText("did not convert");
  await page.getByTestId("retype-close").click();
});

test("row drag reorders an unsorted view and a sorted view shows no drag", async ({
  page,
}) => {
  const stamp = Date.now();
  const { spaceId, leafId } = await newCollection(page, `Coll order ${stamp}`);

  // Three rows with distinct titles, created through the API in order.
  const titles = [`One${stamp}`, `Two${stamp}`, `Three${stamp}`];
  for (const title of titles) {
    const res = await page.request.post("/api/v1/pages", {
      data: { spaceId, parentId: leafId, title, contentMd: "" },
    });
    expect(res.ok()).toBeTruthy();
  }
  await page.goto(`/p/${leafId}`);

  const rowOrder = async () =>
    (await page.locator("[data-row-id]").allTextContents()).map((t) =>
      t.trim(),
    );
  await expect.poll(rowOrder).toEqual(titles);

  // A drop must not follow the dragged row's title link.
  await page.evaluate(() => Object.assign(window, { sameDocument: true }));
  const url = page.url();

  // Drag the first row onto the last: the order becomes Two, Three, One.
  const first = await page.locator("[data-row-id]").nth(0).boundingBox();
  const last = await page.locator("[data-row-id]").nth(2).boundingBox();
  expect(first && last).toBeTruthy();
  await page.mouse.move(first!.x + 100, first!.y + first!.height / 2);
  await page.mouse.down();
  await page.mouse.move(last!.x + 100, last!.y + last!.height / 2, {
    steps: 12,
  });
  await page.mouse.up();

  const reordered = [titles[1], titles[2], titles[0]];
  await expect.poll(rowOrder).toEqual(reordered);
  expect(await page.evaluate(() => "sameDocument" in window)).toBe(true);
  expect(page.url()).toBe(url);

  // The server kept the order.
  await page.reload();
  await expect.poll(rowOrder).toEqual(reordered);

  // A view with a sort turns row dragging off (COL§6).
  const res = await page.request.post(`/api/v1/collections/${leafId}/views`, {
    data: {
      name: `Sorted ${stamp}`,
      type: "TABLE",
      definition: { sort: [{ property: "title", direction: "ASC" }] },
    },
  });
  expect(res.ok()).toBeTruthy();
  // Reload so the view tabs refetch (the list is cached client-side).
  await page.reload();
  await page.getByTestId(`view-tab-Sorted ${stamp}`).click();
  await expect(page.locator("[data-row-drag]")).toHaveCount(0);
});

test("the sort builder sorts rows, saves to the view and resets", async ({
  page,
}) => {
  const stamp = Date.now();
  const { leafId } = await newCollection(page, `Coll sort ${stamp}`);
  await page.goto(`/p/${leafId}`);
  await addTextColumn(page, `Rank${stamp}`);

  // Three rows in insertion order, with rank values that sort differently.
  const seed = [
    { title: `Beta${stamp}`, rank: "2" },
    { title: `Gamma${stamp}`, rank: "3" },
    { title: `Alpha${stamp}`, rank: "1" },
  ];
  for (const r of seed) {
    const res = await page.request.post(`/api/v1/collections/${leafId}/rows`, {
      data: { title: r.title, properties: { [`rank${stamp}`]: r.rank } },
    });
    expect(res.ok()).toBeTruthy();
  }
  // Reload so the grid's cached row query picks up the seeded rows.
  await page.reload();

  // The title link carries the row title; cells hold the rank values.
  const rowOrder = async () =>
    (await page.locator("[data-row-id] a").allTextContents()).map((t) =>
      t.trim(),
    );
  await expect
    .poll(rowOrder)
    .toEqual([`Beta${stamp}`, `Gamma${stamp}`, `Alpha${stamp}`]);

  // Sort by rank ASC, then by title ASC: two sort keys.
  await page.getByTestId("sort-button").click();
  await page.getByTestId("add-sort").click();
  await page.getByTestId("sort-property-0").selectOption(`rank${stamp}`);
  await page.getByTestId("add-sort").click();
  await page.getByTestId("sort-property-1").selectOption("title");
  await page.getByTestId("sort-direction-1").selectOption("ASC");
  await page.keyboard.press("Escape");
  await expect
    .poll(rowOrder)
    .toEqual([`Alpha${stamp}`, `Beta${stamp}`, `Gamma${stamp}`]);
  await expect(page.getByTestId("unsaved-indicator")).toBeVisible();

  // Reset drops the unsaved sort.
  await page.getByTestId("reset-view-button").click();
  await expect
    .poll(rowOrder)
    .toEqual([`Beta${stamp}`, `Gamma${stamp}`, `Alpha${stamp}`]);
  await expect(page.getByTestId("unsaved-indicator")).toHaveCount(0);

  // Sort again and save: the order survives a reload.
  await page.getByTestId("sort-button").click();
  await page.getByTestId("add-sort").click();
  await page.getByTestId("sort-property-0").selectOption(`rank${stamp}`);
  await page.keyboard.press("Escape");
  await expect
    .poll(rowOrder)
    .toEqual([`Alpha${stamp}`, `Beta${stamp}`, `Gamma${stamp}`]);
  await page.getByTestId("save-view-button").click();
  await expect(page.getByTestId("unsaved-indicator")).toHaveCount(0);
  await page.reload();
  await expect
    .poll(rowOrder)
    .toEqual([`Alpha${stamp}`, `Beta${stamp}`, `Gamma${stamp}`]);
});

test("the filter builder hides rows and saves to the view", async ({
  page,
}) => {
  const stamp = Date.now();
  const { leafId } = await newCollection(page, `Coll filter ${stamp}`);
  await page.goto(`/p/${leafId}`);
  await addTextColumn(page, `Tag${stamp}`);
  await addTextColumn(page, `City${stamp}`);

  // Three rows: only the last matches tag=red and city=south.
  const seed = [
    { title: `A${stamp}`, tag: "red", city: "north" },
    { title: `B${stamp}`, tag: "blue", city: "south" },
    { title: `C${stamp}`, tag: "red", city: "south" },
  ];
  for (const r of seed) {
    const res = await page.request.post(`/api/v1/collections/${leafId}/rows`, {
      data: {
        title: r.title,
        properties: { [`tag${stamp}`]: r.tag, [`city${stamp}`]: r.city },
      },
    });
    expect(res.ok()).toBeTruthy();
  }
  await page.reload();

  const rowTitles = async () =>
    (await page.locator("[data-row-id] a").allTextContents()).map((t) =>
      t.trim(),
    );
  await expect.poll(rowTitles).toHaveLength(3);

  // Two conditions: tag EQ red and city EQ south, matched with AND.
  await page.getByTestId("filter-button").click();
  await page.getByTestId("add-condition").click();
  await page.getByTestId(`filter-property-title`).selectOption(`tag${stamp}`);
  await page.getByTestId(`filter-value-tag${stamp}`).fill("red");
  await page.getByTestId("add-condition").click();
  await page.getByTestId(`filter-property-title`).selectOption(`city${stamp}`);
  await page.getByTestId(`filter-value-city${stamp}`).fill("south");
  await page.keyboard.press("Escape");

  await expect.poll(rowTitles).toEqual([`C${stamp}`]);
  await expect(page.getByTestId("filter-button")).toHaveText(`Filter · 2`);
  await expect(page.getByTestId("unsaved-indicator")).toBeVisible();

  // Save to view: the filter survives a reload.
  await page.getByTestId("save-view-button").click();
  await expect(page.getByTestId("unsaved-indicator")).toHaveCount(0);
  await page.reload();
  await expect.poll(rowTitles).toEqual([`C${stamp}`]);
  await expect(page.getByTestId("filter-button")).toHaveText(`Filter · 2`);

  // An added condition without a value is pruned from the query:
  // it stays in the menu draft, but never hides rows.
  await page.getByTestId("filter-button").click();
  await page.getByTestId("add-condition").click(); // title EQ, no value yet.
  await expect(page.getByTestId("filter-button")).toHaveText(`Filter · 3`);
  await page.keyboard.press("Escape");
  await expect.poll(rowTitles).toEqual([`C${stamp}`]); // rows stay visible.
});

test("grouping shows sections with totals and saves to the view", async ({
  page,
}) => {
  const stamp = Date.now();
  const { leafId } = await newCollection(page, `Coll group ${stamp}`);
  await page.goto(`/p/${leafId}`);
  await page.getByTestId("new-column-button").click();
  await page.getByTestId("column-name").fill(`State${stamp}`);
  await page.getByTestId("column-type").selectOption("Status");
  await page.getByTestId("column-create").click();
  await expect(
    page.getByRole("columnheader", { name: `State${stamp}` }),
  ).toBeVisible();

  // Four rows: two Todo, one Doing, one without a value.
  const prop = `state${stamp}`;
  const seed = [
    { title: `A${stamp}`, status: "Todo" },
    { title: `B${stamp}`, status: "Doing" },
    { title: `C${stamp}`, status: "Todo" },
    { title: `D${stamp}`, status: null },
  ];
  for (const r of seed) {
    const res = await page.request.post(`/api/v1/collections/${leafId}/rows`, {
      data: {
        title: r.title,
        properties: r.status ? { [prop]: r.status } : {},
      },
    });
    expect(res.ok()).toBeTruthy();
  }
  await page.reload();
  await expect(page.locator("[data-row-id]")).toHaveCount(4);

  // Group by the status column: option order, then "No value" last.
  await page.getByTestId("group-button").click();
  await page.getByTestId(`group-${prop}`).click();
  await page.keyboard.press("Escape");

  const titlesIn = async (slug: string) =>
    (
      await page
        .getByTestId(`group-section-${slug}`)
        .locator("[data-row-id] a")
        .allTextContents()
    ).map((t) => t.trim());

  await expect(page.getByTestId(`group-total-Todo`)).toContainText("2 rows");
  await expect(page.getByTestId(`group-total-Doing`)).toContainText("1 row");
  await expect(page.getByTestId(`group-total-none`)).toContainText("1 row");
  await expect.poll(() => titlesIn("Todo")).toEqual([`A${stamp}`, `C${stamp}`]);
  await expect.poll(() => titlesIn("Doing")).toEqual([`B${stamp}`]);
  await expect.poll(() => titlesIn("none")).toEqual([`D${stamp}`]);
  // Sections follow the option order, "No value" last.
  await expect
    .poll(async () =>
      (
        await page
          .locator("[data-testid^='group-section-']")
          .evaluateAll((els) => els.map((el) => el.getAttribute("data-testid")))
      ).join(","),
    )
    .toEqual(`group-section-Todo,group-section-Doing,group-section-none`);

  // Save to view: the grouping survives a reload.
  await page.getByTestId("save-view-button").click();
  await expect(page.getByTestId("unsaved-indicator")).toHaveCount(0);
  await page.reload();
  await expect(page.getByTestId("group-total-Todo")).toContainText("2 rows");
  await expect.poll(() => titlesIn("none")).toEqual([`D${stamp}`]);

  // Choosing "No grouping" in the draft flattens even a saved view;
  // like every local change it is dropped on reload, so the groups return.
  await page.getByTestId("group-button").click();
  await page.getByTestId("group-none").click();
  await page.keyboard.press("Escape");
  await expect(page.locator("[data-testid^='group-section-']")).toHaveCount(0);
  await expect(page.locator("[data-row-id]")).toHaveCount(4); // flat: one table.
  await page.reload();
  await expect(page.getByTestId("group-total-Todo")).toContainText("2 rows");
});

test("filter, sort and group apply together with counts", async ({ page }) => {
  const stamp = Date.now();
  const { leafId } = await newCollection(page, `Coll combo ${stamp}`);
  await page.goto(`/p/${leafId}`);
  // A Status column to group by, a Text column to filter on.
  await page.getByTestId("new-column-button").click();
  await page.getByTestId("column-name").fill(`State${stamp}`);
  await page.getByTestId("column-type").selectOption("Status");
  await page.getByTestId("column-create").click();
  await addTextColumn(page, `Tag${stamp}`);

  // Four rows; only B misses the filter. Insertion order is C, A within Todo,
  // so title sorting must reorder them inside the group.
  const seed = [
    { title: `C${stamp}`, state: "Todo", tag: "red" },
    { title: `A${stamp}`, state: "Todo", tag: "red" },
    { title: `Z${stamp}`, state: "Doing", tag: "red" },
    { title: `B${stamp}`, state: "Doing", tag: "blue" },
  ];
  for (const r of seed) {
    const res = await page.request.post(`/api/v1/collections/${leafId}/rows`, {
      data: {
        title: r.title,
        properties: { [`state${stamp}`]: r.state, [`tag${stamp}`]: r.tag },
      },
    });
    expect(res.ok()).toBeTruthy();
  }
  await page.reload();

  // Filter keeps only tag = red, so B (Doing) is hidden.
  await page.getByTestId("filter-button").click();
  await page.getByTestId("add-condition").click();
  await page.getByTestId(`filter-property-title`).selectOption(`tag${stamp}`);
  await page.getByTestId(`filter-value-tag${stamp}`).fill("red");
  await page.keyboard.press("Escape");

  // Sort by title ASC inside every group.
  await page.getByTestId("sort-button").click();
  await page.getByTestId("add-sort").click();
  await page.getByTestId(`sort-property-0`).selectOption("title");
  await page.keyboard.press("Escape");

  // Group by the status column; sections carry their totals.
  await page.getByTestId("group-button").click();
  await page.getByTestId(`group-state${stamp}`).click();
  await page.keyboard.press("Escape");

  const titlesIn = async (slug: string) =>
    (
      await page
        .getByTestId(`group-section-${slug}`)
        .locator("[data-row-id] a")
        .allTextContents()
    ).map((t) => t.trim());

  // The filter hides one of the four rows, and the groups count what is left.
  await expect(page.locator("[data-row-id]")).toHaveCount(3);
  await expect(page.getByTestId(`group-total-Todo`)).toContainText("2 rows");
  await expect(page.getByTestId(`group-total-Doing`)).toContainText("1 row");
  // The sort orders rows inside each group (insertion was C, A).
  await expect.poll(() => titlesIn("Todo")).toEqual([`A${stamp}`, `C${stamp}`]);
  await expect.poll(() => titlesIn("Doing")).toEqual([`Z${stamp}`]);

  // Save: the combined view survives a reload.
  await page.getByTestId("save-view-button").click();
  await expect(page.getByTestId("unsaved-indicator")).toHaveCount(0);
  await page.reload();
  await expect(page.locator("[data-row-id]")).toHaveCount(3);
  await expect(page.getByTestId(`group-total-Todo`)).toContainText("2 rows");
  await expect.poll(() => titlesIn("Todo")).toEqual([`A${stamp}`, `C${stamp}`]);
});

test("new rows prefill from the filter and edited-out rows show the note", async ({
  page,
}) => {
  const stamp = Date.now();
  const { leafId } = await newCollection(page, `Coll prefill ${stamp}`);
  await page.goto(`/p/${leafId}`);
  await page.getByTestId("new-column-button").click();
  await page.getByTestId("column-name").fill(`State${stamp}`);
  await page.getByTestId("column-type").selectOption("Status");
  await page.getByTestId("column-create").click();
  await expect(
    page.getByRole("columnheader", { name: `State${stamp}` }),
  ).toBeVisible();
  const prop = `state${stamp}`;

  const seed = [
    { title: `A${stamp}`, status: "Todo" },
    { title: `B${stamp}`, status: "Doing" },
  ];
  for (const r of seed) {
    const res = await page.request.post(`/api/v1/collections/${leafId}/rows`, {
      data: { title: r.title, properties: { [prop]: r.status } },
    });
    expect(res.ok()).toBeTruthy();
  }
  await page.reload();

  const rowTitles = async () =>
    (await page.locator("[data-row-id] a").allTextContents()).map((t) =>
      t.trim(),
    );
  await expect.poll(rowTitles).toHaveLength(2);

  // Draft filter: state EQ Todo, so only A shows.
  await page.getByTestId("filter-button").click();
  await page.getByTestId("add-condition").click();
  await page.getByTestId("filter-property-title").selectOption(prop);
  await page.getByTestId(`filter-value-${prop}`).selectOption("Todo");
  await page.keyboard.press("Escape");
  await expect.poll(rowTitles).toEqual([`A${stamp}`]);

  // A new row takes the filter's clear value: it matches at once, with Todo.
  await page.getByTestId("new-row-button").click();
  await expect.poll(rowTitles).toHaveLength(2);
  const newRow = page.locator("[data-row-id]").filter({ hasText: "Untitled" });
  await expect(newRow.getByTestId(`option-chip-Todo`)).toHaveCount(1);

  // Editing that row to Doing puts it out of the filter: it stays, noted.
  await newRow.getByTestId(`cell-${prop}`).click();
  await page.getByTestId("option-Doing").click();
  await expect(page.getByTestId("row-filter-note")).toBeVisible();
  await expect(page.locator("[data-parked='true']")).toHaveCount(1);
  await expect
    .poll(() => page.locator("[data-row-id]:not([data-parked])").count())
    .toBe(1);

  // Reset drops the draft: nothing stays parked without a filter. A row
  // added in a group takes the group's value (COL§3.3).
  await page.getByTestId("reset-view-button").click();
  await expect(page.getByTestId("row-filter-note")).toHaveCount(0);
  await page.getByTestId("group-button").click();
  await page.getByTestId(`group-${prop}`).click();
  await page.keyboard.press("Escape");
  await expect(page.getByTestId(`group-total-Todo`)).toContainText("1 row");
  await page.getByTestId(`group-new-row-Todo`).click();
  await expect(page.getByTestId(`group-total-Todo`)).toContainText("2 rows");
  const groupRow = page
    .getByTestId("group-section-Todo")
    .locator("[data-row-id]")
    .filter({ hasText: "Untitled" });
  await expect(groupRow.getByTestId(`option-chip-Todo`)).toHaveCount(1);
});

// M5-T08b: views embedded in an ordinary page (COL§9). The embed's
// permissions come from the collection; the block's markdown is the
// thicket-view fence from markdown.md §3.5.

/** A collection with one row, ready to embed. Returns collection and view ids. */
async function embedFixture(
  page: Page,
  stamp: number,
): Promise<{
  space: { id: string; slug: string };
  colId: string;
  viewId: string;
}> {
  const space = await createSpace(page, `Coll embed ${stamp}`);
  const colId = await createDoc(page, space.id, `Tasks ${stamp}`);
  const viewId = await makeCollection(page, colId);
  const row = await page.request.post("/api/v1/pages", {
    data: { spaceId: space.id, parentId: colId, title: `First row ${stamp}` },
  });
  expect(row.ok()).toBeTruthy();
  return { space, colId, viewId };
}

test("the slash menu embeds a collection view with a link back", async ({
  page,
}) => {
  const stamp = Date.now();
  const { space, colId } = await embedFixture(page, stamp);

  const docId = await createDoc(page, space.id, `Embed doc ${stamp}`);
  await openPage(page, docId);
  await editorBody(page).click();
  await page.keyboard.type("/collection");
  await expect(page.getByTestId("slash-menu")).toBeVisible();
  await page.keyboard.press("Enter");

  // The picker: find the collection, then pick its view.
  await page.getByTestId("embed-pick-search").fill(`Tasks ${stamp}`);
  await page
    .getByTestId("embed-pick-collection")
    .filter({ hasText: `Tasks ${stamp}` })
    .click();
  await page.getByTestId("embed-pick-view").first().click();

  // The embedded view shows the row and links to the full collection.
  await expect(page.getByTestId("embed-collection-link")).toBeVisible();
  await expect(page.getByTestId(`row-title-First row ${stamp}`)).toBeVisible();
  await expectStored(page, docId, /```thicket-view/);
  await expectStored(page, docId, new RegExp(`collection: ${colId}`));
});

test("an embed of a deleted view shows the first view with a note", async ({
  page,
}) => {
  const stamp = Date.now();
  const { space, colId } = await embedFixture(page, stamp);
  const contentMd = [
    "Intro.",
    "",
    "```thicket-view",
    `collection: ${colId}`,
    "view: 00000000-0000-4000-8000-000000000001",
    "```",
    "",
  ].join("\n");
  const docId = await createDoc(page, space.id, `Embed gone ${stamp}`, {
    contentMd,
  });
  await openPage(page, docId);
  await expect(page.getByTestId("embed-view-note")).toBeVisible();
  // The fallback still embeds the collection's first view, with its row.
  await expect(page.getByTestId(`row-title-First row ${stamp}`)).toBeVisible();
});

test("an editor edits a cell inside an embed", async ({ page }) => {
  const stamp = Date.now();
  const { space, colId, viewId } = await embedFixture(page, stamp);

  // The column is added in the full collection: property management never
  // appears inside an embed (COL§9).
  await page.goto(`/p/${colId}`);
  await addTextColumn(page, `Note${stamp}`);

  // Open a page that embeds the collection's view.
  const contentMd = [
    "Intro.",
    "",
    "```thicket-view",
    `collection: ${colId}`,
    `view: ${viewId}`,
    "```",
    "",
  ].join("\n");
  const docId = await createDoc(page, space.id, `Embed edit ${stamp}`, {
    contentMd,
  });
  await openPage(page, docId);

  // The embedded grid shows the row with an editable cell (COL§9: permissions
  // come from the collection, not this page).
  await expect(page.getByTestId(`row-title-First row ${stamp}`)).toBeVisible();
  const cell = page.getByTestId(`cell-note${stamp}`);
  await expect(cell).toBeVisible();

  await cell.click();
  const editor = page.getByTestId(`cell-editor-note${stamp}`);
  await expect(editor).toBeVisible();
  await editor.fill(`Edited in embed ${stamp}`);
  await page.keyboard.press("Enter");

  await expect(cell).toContainText(`Edited in embed ${stamp}`);

  // The write lands on the collection's row, not inside this page.
  await expect
    .poll(async () => {
      const res = await page.request.post(
        `/api/v1/collections/${colId}/query`,
        {
          data: { definition: {} },
        },
      );
      if (!res.ok()) return null;
      const body = (await res.json()) as {
        items: { properties: Record<string, unknown> }[];
      };
      return body.items[0]?.properties[`note${stamp}`] ?? null;
    })
    .toBe(`Edited in embed ${stamp}`);

  // The holding page never gained the value; only its fence is stored.
  expect((await stored(page, docId)).contentMd).not.toContain(
    `Edited in embed ${stamp}`,
  );
});

test("export, edit, import and update a collection over CSV", async ({
  page,
}) => {
  const stamp = Date.now();
  const space = await createSpace(page, `Coll import ${stamp}`);
  const collId = await createDoc(page, space.id, `Import collection ${stamp}`);
  const viewId = await makeCollection(page, collId);

  // Two rows to match against.
  for (const title of ["Alpha", "Beta"]) {
    const res = await page.request.post(`/api/v1/collections/${collId}/rows`, {
      data: { title },
    });
    expect(res.ok()).toBeTruthy();
  }

  // Export the view, then edit the file: a Status column turns both rows
  // Done. The export matches by thicket_id, so the titles do not matter.
  const exported = await page.request.get(`/api/v1/views/${viewId}/export.csv`);
  expect(exported.ok()).toBeTruthy();
  const lines = (await exported.text()).trimEnd().split("\n");
  lines[0] = `${lines[0]},Status`;
  for (let i = 1; i < lines.length; i++) {
    lines[i] = `${lines[i]},Done`;
  }
  const csvPath = `/tmp/thicket-import-${stamp}.csv`;
  fs.writeFileSync(csvPath, `${lines.join("\n")}\n`);

  await page.goto(`/p/${collId}`);
  await expect(page.getByTestId("view-tabs")).toBeVisible();
  await page.getByTestId("import-csv-button").click();
  await page.getByTestId("import-file-input").setInputFiles(csvPath);
  await expect(page.getByTestId("import-preview")).toContainText(
    "2 lines: 2 match rows, 0 new.",
  );

  // The one per-file choice: update the matching rows.
  await page.getByTestId("import-update-matching").click();
  await expect
    .poll(
      async () => {
        const res = await page.request.post(
          `/api/v1/collections/${collId}/query`,
          {
            data: { definition: { columns: [{ key: "status" }] } },
          },
        );
        if (!res.ok()) return "pending";
        const body = (await res.json()) as {
          items: { properties: Record<string, unknown> }[];
        };
        return body.items
          .map((item) => item.properties["status"])
          .sort()
          .join(",");
      },
      { timeout: 20_000 },
    )
    .toBe("Done,Done");

  await expect(page.getByTestId("import-done")).toBeVisible({
    timeout: 20_000,
  });
  await expect(page.getByTestId("import-report")).toContainText(
    "Created 0 rows, updated 2.",
  );
  await page.getByTestId("import-done").click();
  fs.unlinkSync(csvPath);
});

test("an embed of a trashed collection reads unavailable", async ({ page }) => {
  const stamp = Date.now();
  const { space, colId, viewId } = await embedFixture(page, stamp);
  const contentMd = [
    "Intro.",
    "",
    "```thicket-view",
    `collection: ${colId}`,
    `view: ${viewId}`,
    "```",
    "",
  ].join("\n");
  const docId = await createDoc(page, space.id, `Embed dropped ${stamp}`, {
    contentMd,
  });

  // Trash the collection, then open the page holding the embed.
  const trashed = await page.request.delete(`/api/v1/pages/${colId}`);
  expect(trashed.ok()).toBeTruthy();
  await openPage(page, docId);
  await expect(page.getByTestId("embed-unavailable")).toHaveText(
    "This collection isn't available",
  );
});

test("a published collection lists rows without columns or values", async ({
  page,
}) => {
  const stamp = Date.now();
  const space = await createSpace(page, `Coll pub ${stamp}`);
  const colId = await createDoc(page, space.id, `Published ${stamp}`, {
    contentMd: "The body.",
  });
  await makeCollection(page, colId);

  // A column whose values must never reach the public page (COL§10).
  await page.goto(`/p/${colId}`);
  await addTextColumn(page, `Note${stamp}`);

  const seed = [
    { title: "Row one", note: "Hidden secret" },
    { title: "Row two", note: "Also hidden" },
  ];
  for (const r of seed) {
    const res = await page.request.post(`/api/v1/collections/${colId}/rows`, {
      data: { title: r.title, properties: { [`note${stamp}`]: r.note } },
    });
    expect(res.ok()).toBeTruthy();
  }

  // Publish, then read the page without any session (API§2.8).
  const shareRes = await page.request.post("/api/v1/shares", {
    data: { pageId: colId },
  });
  expect(shareRes.status()).toBe(201);
  const share = (await shareRes.json()) as { url: string };

  const anonContext = await page.context().browser().newContext();
  try {
    const anonPage = await anonContext.newPage();
    await anonPage.goto(new URL(share.url, page.url()).pathname);

    await expect(anonPage.getByText("The body.")).toBeVisible();
    // The rows sit in a plain link list, without columns or values.
    const rowsNav = anonPage.getByRole("navigation", { name: "Rows" });
    await expect(rowsNav.getByRole("link", { name: "Row one" })).toBeVisible();
    await expect(rowsNav.getByRole("link", { name: "Row two" })).toBeVisible();

    await expect(anonPage.getByText(`Note${stamp}`)).toHaveCount(0);
    await expect(anonPage.getByText("Hidden secret")).toHaveCount(0);
    await expect(anonPage.getByText("Also hidden")).toHaveCount(0);
  } finally {
    await anonContext.close();
  }
});
