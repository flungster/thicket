import { expect, test, type Locator, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * Duplicate (specs/frontend.md §8.3 Page and Row, §8.5): the copy appears
 * directly after the original in the tree, with "(copy)" in its title.
 */

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

interface Space {
  id: string;
  slug: string;
}

/** Creates a space; returns the space and its sidebar row on /s/{slug}. */
async function newSpace(page: Page, name: string): Promise<{
  space: Space;
  row: Locator;
}> {
  const space = (await (
    await page.request.post("/api/v1/spaces", {
      data: { name },
    })
  ).json()) as Space;
  await page.goto(`/s/${space.slug}`);
  return { space, row: page.locator("[data-space-id]", { hasText: name }) };
}

/** Creates one page in a space through the API. */
async function createPage(
  page: Page,
  spaceId: string,
  data: Record<string, unknown>,
) {
  const res = await page.request.post("/api/v1/pages", {
    data: { spaceId, contentMd: "", ...data },
  });
  expect(res.ok()).toBeTruthy();
  return (await res.json()) as { id: string; title: string };
}

/** The visible page titles under one tree node, in order. */
async function childTitles(node: Locator): Promise<string[]> {
  const rows = node.locator("[data-page-id]");
  const count = await rows.count();
  const titles: string[] = [];
  for (let i = 0; i < count; i++) {
    titles.push(((await rows.nth(i).locator("a").textContent()) ?? "").trim());
  }
  return titles;
}

test("the tree menu duplicates a page with its subtree", async ({ page }) => {
  const stamp = Date.now();
  const { space, row } = await newSpace(page, `DupTree ${stamp}`);
  const alpha = await createPage(page, space.id, { title: "Alpha" });
  await createPage(page, space.id, { title: "Beta" });
  await createPage(page, space.id, {
    title: "Alpha child",
    parentId: alpha.id,
  });

  await page.reload();
  const alphaRow = row.locator("[data-page-id]", { hasText: "Alpha" }).first();
  await expect(alphaRow).toBeVisible({ timeout: 10_000 });

  // Open the row's context menu and duplicate.
  await alphaRow.click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await menu.getByRole("menuitem", { name: "Duplicate" }).click();

  // The copy appears directly after the original.
  await expect
    .poll(async () => (await childTitles(row)).join(","), { timeout: 10_000 })
    .toBe("Alpha,Alpha (copy),Beta");

  // The subtree comes along: expand the copy and check the child, then the
  // original keeps its own.
  const copyRow = row.locator("[data-page-id]", {
    hasText: "Alpha (copy)",
  });
  await copyRow.locator('button[aria-label="Expand"]').click();
  await expect(
    row.getByRole("link", { name: "Alpha child", exact: true }),
  ).toHaveCount(1, { timeout: 10_000 });
  await alphaRow.locator('button[aria-label="Expand"]').click();
  await expect(
    row.getByRole("link", { name: "Alpha child", exact: true }),
  ).toHaveCount(2, { timeout: 10_000 });
});

/**
 * The quick switcher's current-page actions (FE§8.5): on a page route the
 * palette offers Move to, Duplicate, Export, History and Publish, and each
 * one runs.
 */
test("palette offers the current page's actions and each one runs", async ({
  page,
}) => {
  const stamp = Date.now();
  const { space } = await newSpace(page, `Palette ${stamp}`);
  const doc = await createPage(page, space.id, {
    title: `Palette doc ${stamp}`,
  });

  await page.goto(`/p/${doc.id}`);
  await expect(page.getByTestId("page-screen")).toBeVisible({
    timeout: 10_000,
  });

  const openPalette = async () => {
    await page.keyboard.press("Control+k");
    const switcher = page.getByTestId("quick-switcher");
    await expect(switcher).toBeVisible();
    return switcher;
  };

  // Move to opens the move dialog; Escape closes it.
  let switcher = await openPalette();
  await switcher.getByText("Move to", { exact: true }).click();
  await expect(page.getByRole("dialog")).toContainText(`Move “Palette doc ${stamp}”`);
  await page.keyboard.press("Escape");

  // Duplicate runs: a toast confirms and the copy shows in the sidebar tree.
  switcher = await openPalette();
  await switcher.getByText("Duplicate", { exact: true }).click();
  await expect(
    page.getByRole("link", { name: `Palette doc ${stamp} (copy)` }),
  ).toBeVisible({ timeout: 10_000 });

  // Export opens the export dialog; its Cancel closes it.
  switcher = await openPalette();
  await switcher.getByText("Export", { exact: true }).click();
  await expect(page.getByTestId("export-dialog")).toBeVisible();
  await page.getByTestId("export-close").click();

  // History opens the history drawer.
  switcher = await openPalette();
  await switcher.getByText("History", { exact: true }).click();
  await expect(page.getByText("Page history")).toBeVisible();
  await page.keyboard.press("Escape");

  // Publish opens the publish dialog.
  switcher = await openPalette();
  await switcher.getByText("Publish", { exact: true }).click();
  await expect(page.getByTestId("publish-dialog")).toBeVisible();
});

test("the row menu duplicates a collection row", async ({ page }) => {
  const stamp = Date.now();
  const { space } = await newSpace(page, `DupRow ${stamp}`);
  const collection = await createPage(page, space.id, {
    title: `Tasks ${stamp}`,
  });
  const converted = await page.request.post(
    `/api/v1/pages/${collection.id}/collection`,
  );
  expect(converted.ok()).toBeTruthy();
  const row = await createPage(page, space.id, {
    title: `Row ${stamp}`,
    parentId: collection.id,
  });

  await page.goto(`/p/${collection.id}`);
  const tr = page.locator(`[data-row-id="${row.id}"]`);
  await expect(tr).toBeVisible({ timeout: 10_000 });

  await tr.click({ button: "right" });
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await menu.getByRole("menuitem", { name: "Duplicate" }).click();

  // The copy shows up in the row list next to the original.
  await expect
    .poll(
      async () =>
        page
          .locator("[data-row-id]")
          .filter({ hasText: `Row ${stamp} (copy)` })
          .count(),
      { timeout: 10_000 },
    )
    .toBe(1);
  await expect(
    page.locator(`[data-row-id]`).filter({ hasText: `Row ${stamp}` }),
  ).toHaveCount(2);
});