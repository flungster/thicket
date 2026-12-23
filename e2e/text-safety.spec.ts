import { expect, test } from "@playwright/test";
import { signIn } from "./helpers";
import { openConflict, stored } from "./editor-helpers";

/** Review R4: cases where typed or stored text used to be lost. */
test.beforeEach(async ({ page }) => {
  await signIn(page);
});

test("reloading during a conflict does not overwrite theirs", async ({
  page,
  browser,
}) => {
  const { pageId, other } = await openConflict(page, browser, "Reload conflict");

  await other.reload();
  await expect(other.getByTestId("conflict-keep-mine")).toBeVisible({
    timeout: 10_000,
  });
  // Longer than the autosave debounce.
  await other.waitForTimeout(2_500);
  expect((await stored(page, pageId)).contentMd).toContain("A first");
  expect((await stored(page, pageId)).contentMd).not.toContain("B second");
});
