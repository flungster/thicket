import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { expect, test, type Page } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * The import dialog (implementation-plan M6-T04c done-when): a Thicket ZIP
 * exports through the API, imports through the space menu's dialog, and its
 * pages appear in the target space.
 */
test.beforeEach(async ({ page }) => {
  await signIn(page);
});

async function createSpace(
  page: Page,
  name: string,
): Promise<{ id: string; slug: string }> {
  const res = await page.request.post("/api/v1/spaces", { data: { name } });
  expect(res.ok()).toBeTruthy();
  return (await res.json()) as { id: string; slug: string };
}

/** Exports one page as a Markdown ZIP and returns the archive's path. */
async function exportZip(
  page: Page,
  pageId: string,
  name: string,
): Promise<string> {
  const res = await page.request.post("/api/v1/exports", {
    data: { scope: "PAGE", pageId, format: "MARKDOWN_ZIP" },
  });
  expect(res.ok()).toBeTruthy();
  const { jobId } = (await res.json()) as { jobId: string };

  let status = "";
  for (let i = 0; i < 60; i++) {
    const job = (await (
      await page.request.get(`/api/v1/jobs/${jobId}`)
    ).json()) as {
      status: string;
    };
    status = job.status;
    if (status === "SUCCEEDED" || status === "FAILED") break;
    await page.waitForTimeout(500);
  }
  expect(status).toBe("SUCCEEDED");

  const dl = await page.request.get(`/api/v1/exports/${jobId}/download`);
  expect(dl.ok()).toBeTruthy();
  const zipPath = path.join(os.tmpdir(), `thicket-import-${name}.zip`);
  fs.writeFileSync(zipPath, await dl.body());
  return zipPath;
}

test("a Thicket ZIP imports through the dialog and its pages appear", async ({
  page,
}) => {
  const stamp = Date.now();
  const src = await createSpace(page, `Imp src ${stamp}`);

  const pageRes = await page.request.post("/api/v1/pages", {
    data: {
      spaceId: src.id,
      title: "Imported Note",
      contentMd: "From the export.",
    },
  });
  expect(pageRes.ok()).toBeTruthy();
  const srcPage = (await pageRes.json()) as { id: string };

  const zipPath = await exportZip(page, srcPage.id, String(stamp));

  const dst = await createSpace(page, `Imp dst ${stamp}`);
  await page.goto(`/s/${dst.slug}`);
  await page.getByTestId("space-import-button").click();

  const dialog = page.getByTestId("import-dialog");
  await expect(dialog).toBeVisible();
  await dialog.getByTestId("import-file").setInputFiles(zipPath);
  await dialog.getByTestId("import-start").click();

  const report = dialog.getByTestId("import-report");
  await expect(report).toBeVisible({ timeout: 30_000 });
  await expect(report).toContainText("Imported 1 page");

  await dialog.getByTestId("import-close").click();
  // The page appears in the sidebar tree and in the space's root list; the
  // tree row is what this proves.
  await expect(
    page.getByTestId("page-tree").getByRole("link", { name: "Imported Note" }),
  ).toBeVisible();

  fs.rmSync(zipPath, { force: true });
});
