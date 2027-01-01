import { expect, test } from "@playwright/test";
import { signIn } from "./helpers";
import { createPage } from "./editor-helpers";

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/**
 * Loading states are skeletons, not "Loading…" text (V1.2-T10c): the blocks
 * pulse when motion is allowed and stand still under prefers-reduced-motion.
 * The page API is held back so the skeleton stays on screen.
 */
test("loading states show pulsing skeletons (V1.2-T10c)", async ({ page }) => {
  const pageId = await createPage(page, `Skeleton ${Date.now()}`);
  await page.route("**/api/v1/pages/*", async (route) => {
    await new Promise((resolve) => setTimeout(resolve, 1200));
    await route.continue();
  });

  await page.goto(`/p/${pageId}`);
  const status = page.getByRole("status");
  await expect(status.first()).toBeVisible();
  await expect(page.getByTestId("skeleton-block").first()).toHaveCSS(
    "animation-name",
    "pulse",
  );

  // The system asks for reduced motion: the same skeleton, no animation.
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.reload();
  await expect(page.getByTestId("skeleton-block").first()).toBeVisible();
  await expect(page.getByTestId("skeleton-block").first()).toHaveCSS(
    "animation-name",
    "none",
  );
});
