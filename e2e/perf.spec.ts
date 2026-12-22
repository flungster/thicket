import { expect, test } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * Large-page performance check (implementation-plan M3-T10, prd.md §6):
 * input latency and save time on a 500 KB page. Gated behind
 * THICKET_E2E_PERF=1 so the regular suite stays fast; run with
 * `make perf-e2e`. Results are recorded in docs/perf.md.
 */
test.skip(!process.env.THICKET_E2E_PERF, "perf suite: set THICKET_E2E_PERF=1");

/** Builds a Markdown corpus of at least `bytes` bytes. */
function buildCorpus(bytes: number): string {
  const paragraph =
    "The quick brown fox jumps over the lazy dog while the homelab hums quietly " +
    "in the background. Every page in Thicket is plain Markdown on disk, portable " +
    "and diffable, with links that survive any tool. 0123456789 repeated for bulk. \n\n";
  let out = "";
  while (Buffer.byteLength(out) < bytes) {
    out += paragraph;
  }
  return out;
}

test("500 KB page: input latency and save time", async ({ page }) => {
  await signIn(page);

  // A throwaway space with one large page.
  const space = await page.request.post("/api/v1/spaces", {
    data: { name: "Perf" },
  });
  expect(space.ok()).toBeTruthy();
  const { id: spaceId } = (await space.json()) as { id: string };
  const contentMd = buildCorpus(500_000);
  const created = await page.request.post("/api/v1/pages", {
    data: { spaceId, title: "Corpus", contentMd },
  });
  expect(created.ok()).toBeTruthy();
  const { id: pageId } = (await created.json()) as { id: string };

  // Page open: navigation to the editor's first paint.
  const openStart = Date.now();
  await page.goto(`/p/${pageId}`);
  const editor = page.locator('[data-testid="thicket-editor"] .ProseMirror');
  await expect(editor).toBeVisible({ timeout: 60_000 });
  const openMs = Date.now() - openStart;

  // Input latency measured inside the page (prd.md §6): from the keydown
  // event to the editor DOM update for that keystroke. This excludes the
  // CDP round trip, so unlike a wall-clock loop around keyboard.type it is
  // the input latency itself, not an upper bound on it.
  await editor.click();
  await page.keyboard.press("End");
  await page.evaluate(() => {
    const w = window as unknown as { __thicketLatency: number[] };
    w.__thicketLatency = [];
    const editorEl = document.querySelector(
      '[data-testid="thicket-editor"] .ProseMirror',
    )!;
    editorEl.addEventListener("keydown", (event) => {
      if (event.key !== "x") return;
      const start = performance.now();
      const observer = new MutationObserver(() => {
        observer.disconnect();
        w.__thicketLatency.push(performance.now() - start);
      });
      observer.observe(editorEl, { childList: true, subtree: true, characterData: true });
    });
  });
  for (let i = 0; i < 100; i++) {
    await page.keyboard.type("x");
  }
  const latencies: number[] = await page.evaluate(
    () => (window as unknown as { __thicketLatency: number[] }).__thicketLatency,
  );
  expect(latencies.length).toBe(100);
  latencies.sort((a, b) => a - b);
  const p50 = Math.round(latencies[Math.floor(latencies.length * 0.5)]);
  const p95 = Math.round(latencies[Math.floor(latencies.length * 0.95)]);

  // Save time: the debounced autosave's PUT round trip, wall-clocked from
  // the request going out to the response landing.
  let requestStartedAt = 0;
  const onRequest = (req: import("@playwright/test").Request) => {
    if (
      req.method() === "PUT" &&
      req.url().includes(`/api/v1/pages/${pageId}`)
    ) {
      requestStartedAt = Date.now();
    }
  };
  page.on("request", onRequest);
  const putPromise = page.waitForResponse(
    (res) =>
      res.url().includes(`/api/v1/pages/${pageId}`) &&
      res.request().method() === "PUT",
    { timeout: 30_000 },
  );
  await page.keyboard.type(" saved");
  const put = await putPromise;
  page.off("request", onRequest);
  expect(put.ok()).toBeTruthy();
  const saveMs = Date.now() - requestStartedAt;

  const result = {
    corpusBytes: Buffer.byteLength(contentMd),
    openMs,
    inputLatencyP50Ms: p50,
    inputLatencyP95Ms: p95,
    saveMs,
  };
  console.log(`PERF RESULT ${JSON.stringify(result)}`);

  // Target (prd.md §6): usable input latency on a 500 KB page.
  expect(p95, `input latency p95 = ${p95} ms`).toBeLessThan(50);
});
