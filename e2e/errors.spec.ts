import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";
import { createSpace } from "./editor-helpers";

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

async function refuse(page: Page, url: string) {
  await page.route(url, (route) =>
    route.request().method() === "POST"
      ? route.fulfill({
          status: 500,
          json: { error: { code: "INTERNAL", message: "no" } },
        })
      : route.fallback(),
  );
}

function toast(page: Page, text: string) {
  return page
    .getByRole("region", { name: /Notifications/ })
    .getByText(text, { exact: true });
}

test("a failed tree move says so", async ({ page }) => {
  const stamp = Date.now();
  const space = await createSpace(page, `Move fails ${stamp}`);
  for (const title of [`One ${stamp}`, `Two ${stamp}`]) {
    await page.request.post("/api/v1/pages", {
      data: { spaceId: space.id, title },
    });
  }
  await refuse(page, "**/api/v1/pages/*/move");
  await page.goto(`/s/${space.slug}`);
  const one = page.getByRole("treeitem", { name: `One ${stamp}` });
  const two = page.getByRole("treeitem", { name: `Two ${stamp}` });
  await two.scrollIntoViewIfNeeded();
  const from = (await two.boundingBox())!;
  const to = (await one.boundingBox())!;
  await page.mouse.move(from.x + 20, from.y + from.height / 2);
  await page.mouse.down();
  await page.mouse.move(to.x + 20, to.y + 3, { steps: 10 });
  await page.mouse.up();
  await expect(toast(page, "Could not move page")).toBeVisible();
});

test("a failed new page says so", async ({ page }) => {
  await refuse(page, "**/api/v1/pages");
  await page.goto("/search");
  await expect(page.getByTestId("spaces-list")).toBeVisible();
  await page.keyboard.press("Control+k");
  await page.getByTestId("quick-switcher").locator("input").fill("Nope");
  await page.getByRole("option", { name: "New page “Nope”" }).click();
  await expect(toast(page, "Could not create page")).toBeVisible();

  await page.reload();
  await expect(page.getByTestId("spaces-list")).toBeVisible();
  await page.keyboard.press("Control+n");
  await expect(toast(page, "Could not create page")).toBeVisible();
});
