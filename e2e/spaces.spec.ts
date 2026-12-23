import { expect, test } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * Sidebar spaces and the page tree (implementation-plan M1-T10a done-when):
 * create a space, nest pages, and keep them across a reload.
 *
 * Setup is one-shot per database, so this spec runs the wizard only when
 * needed and signs in otherwise (auth.spec.ts consumes it first).
 */
test("create space, nest pages, reload keeps the tree", async ({ page }) => {
  const status = await page.request.get("/api/v1/setup");
  const { required } = (await status.json()) as { required: boolean };

  if (required) {
    await page.goto("/setup");
    await page.getByLabel("Workspace name").fill("Homelab");
    await page.getByRole("button", { name: "Continue" }).click();
    await page.getByLabel("Email").fill("ann@example.com");
    await page.getByLabel("Username").fill("ann");
    await page.getByLabel("Display name").fill("Ann");
    await page.getByLabel("Password").fill("correct horse battery");
    await page.getByRole("button", { name: "Finish setup" }).click();
    await expect(page.getByTestId("user-menu")).toBeVisible();
  } else {
    await signIn(page);
  }
  await page.goto("/");

  // page.spec may have created spaces already: use the sidebar's create
  // button when the empty home state is gone.
  const firstSpace = page.getByTestId("first-space");
  if (await firstSpace.isVisible()) {
    await firstSpace.click();
  } else {
    await page.getByTestId("create-space").click();
  }
  await page.getByLabel("Name").fill("Homelab wiki");
  await page.getByRole("button", { name: "Create" }).click();

  // Lands on the space home; the sidebar lists the space.
  await expect(page).toHaveURL("/s/homelab-wiki");
  await expect(page.getByTestId("space-title")).toHaveText("Homelab wiki");

  // Create a root page with the space row's +. Rows are scoped to this
  // space: earlier specs may have left trees open in other spaces.
  await page.getByRole("button", { name: "New page in Homelab wiki" }).click();
  const space = page.locator("[data-space-id]", { hasText: "Homelab wiki" });
  let rows = space.locator("[data-page-id]");
  await expect(rows).toHaveCount(1);

  // Nest a child under it with the row's +; the parent expands.
  await rows.first().hover();
  await page.getByRole("button", { name: "New page under Untitled" }).click();
  await expect(rows).toHaveCount(2);

  // Rename the root page through the ⋯ menu.
  await rows.first().hover();
  await page
    .getByRole("button", { name: "Actions for Untitled" })
    .first()
    .click();
  await page.getByRole("menuitem", { name: "Rename" }).click();
  await page.getByTestId("rename-input").fill("Network");
  await page.getByTestId("rename-input").press("Enter");
  await expect(rows.first()).toContainText("Network");

  // Reload: structure and expansion survive (localStorage + server order).
  await page.reload();
  await expect(page.getByTestId("spaces-list")).toContainText("Homelab wiki");
  rows = space.locator("[data-page-id]");
  await expect(rows).toHaveCount(2);
  await expect(rows.first()).toContainText("Network");
});

/**
 * Tree drag and drop (M1-T10b done-when): drag to reorder and re-parent,
 * then reload and confirm the server kept the order.
 */
test("drag reorders and re-parents, reload keeps the order", async ({
  page,
}) => {
  await signIn(page);
  await page.goto("/");

  // A dedicated space so the tree is independent of the first test.
  await page.getByTestId("create-space").click();
  await page.getByLabel("Name").fill("Drag lab");
  await page.getByRole("button", { name: "Create" }).click();
  const space = page.locator("[data-space-id]", { hasText: "Drag lab" });

  // Three root pages: A, B, C.
  for (let i = 0; i < 3; i++) {
    await page.getByRole("button", { name: "New page in Drag lab" }).click();
  }
  await expect(space.locator("[data-page-id]")).toHaveCount(3);
  for (const [index, title] of ["A", "B", "C"].entries()) {
    const row = space.locator("[data-page-id]").nth(index);
    await row.hover();
    await row.getByRole("button", { name: /Actions for/ }).click();
    await page.getByRole("menuitem", { name: "Rename" }).click();
    await page.getByTestId("rename-input").fill(title);
    await page.getByTestId("rename-input").press("Enter");
    await expect(row).toContainText(title);
  }

  // A drop must not follow the dragged row's link: a page load would lose
  // this marker, and could cancel the move request.
  await page.evaluate(() => Object.assign(window, { sameDocument: true }));
  const url = page.url();

  // Drag C onto the top third of A: the order becomes C, A, B.
  await dragRow(page, space, "C", "A", 0.15);
  await expectRowOrder(page, space, ["C", "A", "B"]);

  // Drag B onto the middle third of A: B becomes a child of A.
  await dragRow(page, space, "B", "A", 0.5);
  await expect(space.locator("[data-page-id]")).toHaveCount(2);
  expect(await page.evaluate(() => "sameDocument" in window)).toBe(true);
  expect(page.url()).toBe(url);

  await page.reload();
  const reloaded = page.locator("[data-space-id]", { hasText: "Drag lab" });
  await expectRowOrder(page, reloaded, ["C", "A"]);

  // A now has a child: expand it and B sits underneath.
  await reloaded
    .locator("[data-page-id]", { hasText: "A" })
    .getByRole("button", { name: "Expand" })
    .click();
  await expect(reloaded.locator("[data-page-id]")).toHaveCount(3);
  await expect(reloaded.locator("[data-page-id]").nth(2)).toContainText("B");
});

/**
 * Drag the row titled `from` onto the row titled `to`, landing at `fraction`
 * of the target row's height (0 = top edge, 1 = bottom edge).
 */
async function dragRow(
  page: import("@playwright/test").Page,
  space: import("@playwright/test").Locator,
  from: string,
  to: string,
  fraction: number,
) {
  const source = space.locator("[data-page-id]", { hasText: from });
  const target = space.locator("[data-page-id]", { hasText: to });
  const fromBox = await source.boundingBox();
  const toBox = await target.boundingBox();
  if (!fromBox || !toBox) throw new Error(`row not found: ${from} -> ${to}`);

  await page.mouse.move(
    fromBox.x + fromBox.width / 2,
    fromBox.y + fromBox.height / 2,
  );
  await page.mouse.down();
  // Pass the sensor's activation distance, then travel to the target.
  await page.mouse.move(
    fromBox.x + fromBox.width / 2 + 10,
    fromBox.y + fromBox.height / 2,
    {
      steps: 3,
    },
  );
  await page.mouse.move(
    toBox.x + toBox.width / 2,
    toBox.y + toBox.height * fraction,
    { steps: 10 },
  );
  await page.mouse.up();
}

/** Asserts the tree's visible rows read exactly `titles`, in order. */
async function expectRowOrder(
  page: import("@playwright/test").Page,
  space: import("@playwright/test").Locator,
  titles: string[],
) {
  await expect
    .poll(async () => {
      const rows = space.locator("[data-page-id]");
      const count = await rows.count();
      if (count !== titles.length) return `count=${count}`;
      const texts: string[] = [];
      for (let i = 0; i < count; i++) {
        texts.push(
          ((await rows.nth(i).locator("a").textContent()) ?? "").trim(),
        );
      }
      return texts.join(",");
    })
    .toBe(titles.join(","));
}
