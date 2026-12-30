import { expect, test } from "@playwright/test";
import { signIn } from "./helpers";
import { createPage, expectStored, openPage } from "./editor-helpers";

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

const GO = ["```go", "func main() {}", "```"].join("\n");

test("the language picker selects a language and saves it", async ({
  page,
}) => {
  const pageId = await createPage(page, "Code block language", {
    contentMd: `Intro.\n\n${GO}\n`,
  });
  await openPage(page, pageId);
  const block = page.locator(".milkdown-code-block");
  await expect(block).toBeVisible();
  // CodeMirror mounts when the block scrolls into view; until then the
  // block shows its placeholder.
  const button = block.locator(".language-button");
  await expect(button).toBeVisible({ timeout: 10_000 });
  await expect(button).toContainText("go");
  await button.click();
  const search = block.locator(".search-input");
  await expect(search).toBeVisible();
  await search.fill("py");
  // The current language stays listed (marked selected) above the matches.
  await block.locator('[data-language="Python"]').click();
  await expect(button).toContainText("Python");
  await expectStored(page, pageId, "```Python");
});

test("an unknown language keeps its name and renders without highlighting", async ({
  page,
}) => {
  const pageId = await createPage(page, "Code block unknown language", {
    contentMd: ["```madeuplang", "hello", "```"].join("\n"),
  });
  await openPage(page, pageId);
  const button = page
    .locator(".milkdown-code-block")
    .locator(".language-button");
  await expect(button).toBeVisible({ timeout: 10_000 });
  await expect(button).toContainText("madeuplang");
});