import { expect, test } from "@playwright/test";
import { signIn } from "./helpers";
import { createSpace, openPage } from "./editor-helpers";

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

test("the page screen shows where the page is", async ({ page }) => {
  const space = await createSpace(page, `Crumbs ${Date.now()}`);
  const create = async (title: string, parentId?: string) => {
    const res = await page.request.post("/api/v1/pages", {
      data: { spaceId: space.id, title, parentId },
    });
    return ((await res.json()) as { id: string }).id;
  };
  const parent = await create("Parent");
  const child = await create("Child", parent);
  await openPage(page, child);

  const trail = page.getByTestId("breadcrumb");
  await expect(trail).toContainText(
    new RegExp(`${space.name}.*Parent.*Child`),
  );
  await expect(trail.getByRole("link", { name: space.name })).toHaveAttribute(
    "href",
    `/s/${space.slug}`,
  );
  await trail.getByRole("link", { name: "Parent" }).click();
  await expect(page).toHaveURL(`/p/${parent}`);
});

test("the sidebar can be resized within its limits", async ({ page }) => {
  await page.goto("/");
  const sidebar = page.getByTestId("sidebar");
  const handle = page.getByRole("separator", { name: "Resize sidebar" });
  const width = async () => (await sidebar.boundingBox())?.width;
  expect(await width()).toBe(260);

  const box = (await handle.boundingBox())!;
  await page.mouse.move(box.x + box.width / 2, box.y + 100);
  await page.mouse.down();
  await page.mouse.move(340, box.y + 100);
  await page.mouse.up();
  expect(await width()).toBeGreaterThan(320);
  await page.reload();
  expect(await width()).toBeGreaterThan(320);

  await handle.focus();
  await page.keyboard.press("End");
  expect(await width()).toBe(420);
  await page.keyboard.press("Home");
  expect(await width()).toBe(200);
  await page.keyboard.press("ArrowRight");
  expect(await width()).toBe(210);
});
