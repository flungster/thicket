import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";
import { createPage, editorBody, openPage, stored } from "./editor-helpers";

test.beforeEach(async ({ page }) => {
  await signIn(page);
});

/**
 * Members of a space arrive with M4, so the roles are faked in the browser:
 * what the server answers is rewritten on the way in.
 */
async function actAs(page: Page, role: "ADMIN" | "MEMBER") {
  await page.route("**/api/v1/me", async (route) => {
    const response = await route.fetch();
    await route.fulfill({ json: { ...(await response.json()), role } });
  });
  await page.route("**/api/v1/spaces", async (route) => {
    const response = await route.fetch();
    const { items } = (await response.json()) as { items: object[] };
    await route.fulfill({
      json: { items: items.map((item) => ({ ...item, myRole: "VIEWER" })) },
    });
  });
}

test("a viewer cannot change the page", async ({ page }) => {
  const pageId = await createPage(page, "Viewer only", {
    contentMd: "Read me.\n\n- [ ] task\n",
    frontmatterRaw: "status: draft\n",
  });
  await actAs(page, "MEMBER");
  await openPage(page, pageId);

  await editorBody(page).getByText("Read me.").click();
  await page.keyboard.type("typed");
  await editorBody(page).getByRole("checkbox").click();
  await expect(editorBody(page)).not.toContainText("typed");
  await expect(editorBody(page).getByRole("checkbox")).not.toBeChecked();
  await expect(page.getByTestId("page-title")).not.toBeEditable();
  await expect(page.getByTestId("page-icon-button")).toBeDisabled();
  await expect(page.getByTestId("property-value-input")).not.toBeEditable();
  await expect(page.getByTestId("property-add")).toBeHidden();

  await page.keyboard.press("Control+/");
  await page.locator(".cm-content").click();
  await page.keyboard.type("typed");
  await expect(page.locator(".cm-content")).not.toContainText("typed");

  await page.getByTestId("history-button").click();
  await expect(page.getByTestId("history-list")).toBeVisible();
  await expect(page.getByTestId("history-restore")).toBeHidden();
  expect((await stored(page, pageId)).version).toBe(1);
});

test("an admin who is not a member can still edit", async ({ page }) => {
  const pageId = await createPage(page, "Admin edits", { contentMd: "Text.\n" });
  await actAs(page, "ADMIN");
  await openPage(page, pageId);
  await expect(page.getByTestId("page-title")).toBeEditable();
  await editorBody(page).getByText("Text.").click();
  await page.keyboard.press("End");
  await page.keyboard.type(" more");
  await expect.poll(async () => (await stored(page, pageId)).version).toBe(2);
});
