import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * Properties panel (implementation-plan M3-T03b done-when): add a property,
 * edit tags (comma text becomes a list) and remove a key; every edit goes
 * through PATCH /pages/{id}/properties and the panel and tag chips follow.
 *
 * auth.spec.ts consumes the one-shot setup, so this spec signs in via the
 * shared session helper (login rate limit is 5/min per IP).
 */
test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/** Creates a dedicated space + page through the API; returns the page id. */
async function createPage(page: Page): Promise<string> {
  const space = await page.request.post("/api/v1/spaces", {
    data: { name: "E2E properties" },
  });
  expect(space.ok()).toBeTruthy();
  const { id: spaceId } = (await space.json()) as { id: string };
  const created = await page.request.post("/api/v1/pages", {
    data: {
      spaceId,
      title: "Props page",
      frontmatterRaw: "status: draft",
      contentMd: "Body.\n",
    },
  });
  expect(created.ok()).toBeTruthy();
  return ((await created.json()) as { id: string }).id;
}

/** Fetches the stored properties of a page. */
async function storedProperties(
  page: Page,
  pageId: string,
): Promise<Record<string, unknown>> {
  const res = await page.request.get(`/api/v1/pages/${pageId}`);
  expect(res.ok()).toBeTruthy();
  const json = (await res.json()) as { properties: Record<string, unknown> };
  return json.properties;
}

test("add, edit tags and remove properties from the panel", async ({
  page,
}) => {
  const pageId = await createPage(page);
  await page.goto(`/p/${pageId}`);
  await expect(page.getByTestId("properties-panel")).toBeVisible();

  // The existing property shows as an open row.
  const statusRow = page.getByTestId("property-row").first();
  await expect(statusRow).toBeVisible();

  // Add a new property: key + value, committed with Enter.
  await page.getByTestId("property-add").click();
  const addRow = page.getByTestId("property-row").nth(1);
  await addRow.getByTestId("property-key-input").fill("assignee");
  await addRow.getByTestId("property-value-input").fill("ann");
  await addRow.getByTestId("property-value-input").press("Enter");

  await expect
    .poll(() => storedProperties(page, pageId), { timeout: 10_000 })
    .toMatchObject({ assignee: "ann" });

  // Add tags as comma text; the chips follow the saved properties.
  await page.getByTestId("property-add").click();
  const tagsRow = page.getByTestId("property-row").nth(2);
  await tagsRow.getByTestId("property-key-input").fill("tags");
  await tagsRow.getByTestId("property-value-input").fill("guides, quokkas");
  await tagsRow.getByTestId("property-value-input").press("Enter");

  await expect(page.getByTestId("tag-chip-guides")).toBeVisible({
    timeout: 10_000,
  });
  await expect(page.getByTestId("tag-chip-quokkas")).toBeVisible();
  await expect
    .poll(() => storedProperties(page, pageId), { timeout: 10_000 })
    .toMatchObject({ tags: ["guides", "quokkas"] });

  // Remove the status property.
  await page.getByTestId("property-remove-status").click();
  await expect
    .poll(() => storedProperties(page, pageId), { timeout: 10_000 })
    .not.toHaveProperty("status");
});

test("the panel is folded by default when there are no properties", async ({
  page,
}) => {
  const space = await page.request.post("/api/v1/spaces", {
    data: { name: "E2E properties" },
  });
  const { id: spaceId } = (await space.json()) as { id: string };
  const created = await page.request.post("/api/v1/pages", {
    data: { spaceId, title: "No props", contentMd: "Body.\n" },
  });
  const { id: pageId } = (await created.json()) as { id: string };
  await page.goto(`/p/${pageId}`);
  await expect(page.getByTestId("properties-panel")).toBeVisible();

  // Folded: no rows, and the count toggle is the only affordance.
  await expect(page.getByTestId("property-row")).toHaveCount(0);
  await page.getByTestId("properties-toggle").click();
  await page.getByTestId("property-add").click();
  const row = page.getByTestId("property-row").first();
  await row.getByTestId("property-key-input").fill("pinned");
  await row.getByTestId("property-value-input").fill("true");
  await row.getByTestId("property-value-input").press("Enter");

  await expect
    .poll(() => storedProperties(page, pageId), { timeout: 10_000 })
    .toMatchObject({ pinned: true });
});

test("editing a list or object property keeps its type", async ({ page }) => {
  const space = await page.request.post("/api/v1/spaces", {
    data: { name: "E2E property types" },
  });
  const { id: spaceId } = (await space.json()) as { id: string };
  const created = await page.request.post("/api/v1/pages", {
    data: {
      spaceId,
      title: "Typed props",
      frontmatterRaw: "aliases:\n  - a\nowner:\n  name: ann\n",
    },
  });
  const { id } = (await created.json()) as { id: string };
  const properties = async () =>
    (
      (await (await page.request.get(`/api/v1/pages/${id}`)).json()) as {
        properties: Record<string, unknown>;
      }
    ).properties;

  await page.goto(`/p/${id}`);
  const value = (name: string) =>
    page
      .getByTestId("property-row")
      .filter({ has: page.getByTestId(`property-remove-${name}`) })
      .getByTestId("property-value-input");
  await value("aliases").fill("a, b");
  await value("aliases").press("Enter");
  await expect.poll(properties).toMatchObject({ aliases: ["a", "b"] });
  await value("owner").fill('{"name":"bob"}');
  await value("owner").press("Enter");
  await expect.poll(properties).toMatchObject({ owner: { name: "bob" } });
});
