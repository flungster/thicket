import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * Tag management (V1.2-T14, specs/polish.md story 34): the admin settings
 * page renames and merges tags; the TAG_CHANGE job rewrites the pages
 * behind the scenes and the table refreshes when it finishes.
 */
test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/** Creates a page carrying the front-matter tag; returns its page id. */
async function taggedPage(
  page: Page,
  tag: string,
  title: string,
): Promise<string> {
  const spaces = (await (await page.request.get("/api/v1/spaces")).json()) as {
    items: { id: string }[];
  };
  const res = await page.request.post("/api/v1/pages", {
    data: {
      spaceId: spaces.items[0].id,
      title,
      frontmatterRaw: `tags:\n  - ${tag}\n`,
      contentMd: "body",
    },
  });
  expect(res.ok()).toBeTruthy();
  return ((await res.json()) as { id: string }).id;
}

/** The raw Markdown of a page, front-matter included. */
async function rawOf(page: Page, id: string): Promise<string> {
  const res = await page.request.get(`/api/v1/pages/${id}/raw`);
  expect(res.ok()).toBeTruthy();
  return res.text();
}

test("the tag settings page renames a tag (V1.2-T14)", async ({ page }) => {
  const stamp = Date.now();
  const tag = `e2erename${stamp}`;
  const renamed = `e2erenameX${stamp}`;
  const pageId = await taggedPage(page, tag, `RenameSrc${stamp}`);

  await page.goto("/settings/tags");
  await expect(page.getByTestId("tags-settings")).toBeVisible();
  await expect(page.getByTestId(`tag-name-${tag}`)).toBeVisible({
    timeout: 10_000,
  });

  await page.getByTestId(`rename-button-${tag}`).click();
  const input = page.getByTestId("rename-input");
  await input.fill(renamed);
  await page.getByTestId("rename-save").click();

  // The job runs in the background; the table refreshes when it finishes.
  await expect(page.getByTestId(`tag-name-${renamed}`)).toBeVisible({
    timeout: 30_000,
  });
  await expect(page.getByTestId(`tag-name-${tag}`)).toHaveCount(0);

  // The rewrite reached the page's front-matter.
  await expect
    .poll(async () => rawOf(page, pageId), { timeout: 30_000 })
    .toContain(renamed);
  expect(await rawOf(page, pageId)).not.toContain(`- ${tag}\n`);
});

test("the tag settings page merges a tag into another (V1.2-T14)", async ({
  page,
}) => {
  const stamp = Date.now();
  const from = `e2emergeA${stamp}`;
  const into = `e2emergeB${stamp}`;
  const pageId = await taggedPage(page, from, `MergeSrc${stamp}`);
  await taggedPage(page, into, `MergeDst${stamp}`);

  await page.goto("/settings/tags");
  await expect(page.getByTestId("tags-settings")).toBeVisible();
  await expect(page.getByTestId(`tag-name-${from}`)).toBeVisible({
    timeout: 10_000,
  });

  await page.getByTestId(`merge-button-${from}`).click();
  await page.getByTestId("merge-select").selectOption(into);
  await page.getByTestId("merge-confirm").click();

  // The source tag is gone once the job finished; the target keeps its row.
  await expect(page.getByTestId(`tag-name-${from}`)).toHaveCount(0, {
    timeout: 30_000,
  });
  await expect(page.getByTestId(`tag-name-${into}`)).toBeVisible();

  await expect
    .poll(async () => rawOf(page, pageId), { timeout: 30_000 })
    .toContain(into);
});
