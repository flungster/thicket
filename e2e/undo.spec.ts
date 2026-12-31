import { expect, test, type Locator, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * Undo after delete and move (specs/frontend.md §8.5): the toast's Undo
 * restores a deleted page from the trash and moves a page back to its old
 * position, including after a drag in the tree.
 */
test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/** Creates a space with root pages titled `titles`, in order; returns the space. */
async function spaceWithPages(
  page: Page,
  name: string,
  titles: string[],
): Promise<Locator> {
  const space = (await (
    await page.request.post("/api/v1/spaces", {
      data: { name },
    })
  ).json()) as { id: string; slug: string };
  for (const title of titles) {
    const res = await page.request.post("/api/v1/pages", {
      data: { spaceId: space.id, title, contentMd: "" },
    });
    expect(res.ok()).toBeTruthy();
  }
  await page.goto(`/s/${space.slug}`);
  const row = page.locator("[data-space-id]", { hasText: name });
  await expect(row.locator("[data-page-id]")).toHaveCount(titles.length, {
    timeout: 10_000,
  });
  return row;
}

/** The visible page titles of one space, in order. */
async function titlesOf(space: Locator): Promise<string[]> {
  const rows = space.locator("[data-page-id]");
  const count = await rows.count();
  const titles: string[] = [];
  for (let i = 0; i < count; i++) {
    titles.push(((await rows.nth(i).locator("a").textContent()) ?? "").trim());
  }
  return titles;
}

/** Drag the row titled `from` to `fraction` of the row titled `to`. */
async function dragRow(
  page: Page,
  space: Locator,
  from: string,
  to: string,
  fraction: number,
) {
  const source = space.locator("[data-page-id]", { hasText: from });
  const target = space.locator("[data-page-id]", { hasText: to });
  // The sidebar lists every space and scrolls; in a full run this space sits
  // below the fold, where raw mouse coordinates miss clipped rows and dnd-kit
  // never receives pointerdown (R9-F05). Scroll both rows into view first.
  await source.scrollIntoViewIfNeeded();
  await target.scrollIntoViewIfNeeded();
  const fromBox = await source.boundingBox();
  const toBox = await target.boundingBox();
  expect(fromBox).not.toBeNull();
  expect(toBox).not.toBeNull();
  await page.mouse.move(
    fromBox!.x + fromBox!.width / 2,
    fromBox!.y + fromBox!.height / 2,
  );
  await page.mouse.down();
  await page.mouse.move(
    fromBox!.x + fromBox!.width / 2 + 10,
    fromBox!.y + fromBox!.height / 2,
    { steps: 3 },
  );
  await page.mouse.move(
    toBox!.x + toBox!.width / 2,
    toBox!.y + toBox!.height * fraction,
    { steps: 10 },
  );
  await page.mouse.up();
}

test("undo a delete restores the page", async ({ page }) => {
  const stamp = Date.now();
  const space = await spaceWithPages(page, `UndoDel ${stamp}`, [
    `Keep${stamp}`,
    `Doomed${stamp}`,
  ]);

  await space
    .locator("[data-page-id]", { hasText: `Doomed${stamp}` })
    .click({ button: "right" });
  await page.getByRole("menuitem", { name: "Delete" }).click();
  // The delete is server-confirmed and the tree refreshes on invalidate; under
  // full-suite load that round trip has taken just over the default 5 s, so
  // poll like the other updates in this file (R9-F05).
  await expect
    .poll(async () => (await titlesOf(space)).join(","), { timeout: 10_000 })
    .toBe(`Keep${stamp}`);

  const undo = page.getByRole("button", { name: "Undo", exact: true });
  await expect(undo).toBeVisible();
  await undo.click();
  await expect
    .poll(async () => (await titlesOf(space)).join(","), { timeout: 10_000 })
    .toBe(`Keep${stamp},Doomed${stamp}`);
});

test("undo a reparented move returns the page to its old parent (R9-F04)", async ({
  page,
}) => {
  const stamp = Date.now();
  const space = (await (
    await page.request.post("/api/v1/spaces", {
      data: { name: `UndoReparent ${stamp}` },
    })
  ).json()) as { id: string };
  const ids: Record<string, string> = {};
  for (const title of [`Target${stamp}`, `Mover${stamp}`]) {
    ids[title] = (
      await (
        await page.request.post("/api/v1/pages", {
          data: { spaceId: space.id, title, contentMd: "" },
        })
      ).json()
    ).id as string;
  }

  // Move to from the TopBar dropdown: a different parent, with no tree drag.
  const moverId = ids[`Mover${stamp}`];
  await page.goto(`/p/${moverId}`);
  await page.getByTestId("page-menu-button").click();
  await page.getByRole("menuitem", { name: "Move to", exact: true }).click();
  await page.getByLabel("Find a page").fill(`Target${stamp}`);
  await page
    .getByRole("dialog")
    .getByRole("button", { name: `Target${stamp}` })
    .first()
    .click();

  const parentOf = async () =>
    (await (await page.request.get(`/api/v1/pages/${moverId}`)).json())
      .parentId as string | null;
  await expect.poll(parentOf, { timeout: 10_000 }).not.toBeNull();

  const undo = page.getByRole("button", { name: "Undo", exact: true });
  await expect(undo).toBeVisible();
  await undo.click();
  // Back at the space root, beside its old place.
  await expect.poll(parentOf, { timeout: 10_000 }).toBeNull();
});

test("undo a dragged move puts the page back", async ({ page }) => {
  const stamp = Date.now();
  const space = await spaceWithPages(page, `UndoMove ${stamp}`, [
    `Alpha${stamp}`,
    `Beta${stamp}`,
    `Gamma${stamp}`,
  ]);

  // Drag the first page below the last: Beta, Gamma, Alpha.
  await dragRow(page, space, `Alpha${stamp}`, `Gamma${stamp}`, 0.9);
  await expect
    .poll(async () => (await titlesOf(space)).join(","), { timeout: 10_000 })
    .toBe(`Beta${stamp},Gamma${stamp},Alpha${stamp}`);

  const undo = page.getByRole("button", { name: "Undo", exact: true });
  await expect(undo).toBeVisible();
  await undo.click();
  await expect
    .poll(async () => (await titlesOf(space)).join(","), { timeout: 10_000 })
    .toBe(`Alpha${stamp},Beta${stamp},Gamma${stamp}`);
});
