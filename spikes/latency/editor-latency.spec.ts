import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { test, expect, type Page } from '@playwright/test'

/**
 * Typing-latency spike (M0-T12): measure keystroke → editor-render latency
 * on the 500 KB corpus document, plus load time of the editor test route.
 * Reported in docs/spikes/editor.md.
 */

const TYPED = 'latency probe sentence for the spike. '

async function typeChars(page: Page, text: string): Promise<number[]> {
  const latencies: number[] = []
  for (const ch of text) {
    const t0 = Date.now()
    await page.keyboard.type(ch, { delay: 0 })
    // Next paint after the input event: wait a frame, then measure.
    await page.evaluate(
      () =>
        new Promise<void>((resolve) => requestAnimationFrame(() => resolve())),
    )
    latencies.push(Date.now() - t0)
  }
  return latencies
}

function stats(values: number[]) {
  const sorted = [...values].sort((a, b) => a - b)
  const pct = (p: number) => sorted[Math.floor((p / 100) * sorted.length)] ?? NaN
  return {
    n: values.length,
    mean: +(values.reduce((a, b) => a + b, 0) / values.length).toFixed(1),
    p50: pct(50),
    p95: pct(95),
    max: sorted[sorted.length - 1],
  }
}

test('typing latency on the 500 KB document', async ({ page }) => {
  test.setTimeout(120_000)

  const big = readFileSync(join(__dirname, '../../testdata/markdown/big.md'), 'utf8')
  await page.addInitScript((md) => {
    ;(window as unknown as { __thicketEditorTestMarkdown: string }).__thicketEditorTestMarkdown = md
  }, big)

  const t0 = Date.now()
  await page.goto('/__editor-test')
  await page.waitForSelector('[data-testid="thicket-editor"] .ProseMirror')
  const loadMs = Date.now() - t0

  // Click into the editor and jump to the end so edits are cheap and stable.
  await page.click('[data-testid="thicket-editor"] .ProseMirror')
  await page.keyboard.press('ControlOrMeta+End')

  // Warm-up burst excluded from stats (first keystrokes include lazy work).
  await page.keyboard.type('warm-up ', { delay: 0 })

  const latencies = await typeChars(page, TYPED.repeat(5))
  const s = stats(latencies)

  console.log(`RESULT load=${loadMs}ms typing=${JSON.stringify(s)}`)

  // The spike has no hard pass/fail, but a pathological regression does:
  expect(s.p95).toBeLessThan(2000)
  console.log(`report: load ${loadMs}ms; keystroke p50=${s.p50}ms p95=${s.p95}ms mean=${s.mean}ms max=${s.max}ms (n=${s.n})`)
})

test('small document latency baseline', async ({ page }) => {
  await page.goto('/__editor-test')
  await page.waitForSelector('[data-testid="thicket-editor"] .ProseMirror')
  await page.click('[data-testid="thicket-editor"] .ProseMirror')

  const latencies = await typeChars(page, TYPED)
  const s = stats(latencies)
  console.log(`RESULT-BASELINE typing=${JSON.stringify(s)}`)
  expect(s.p95).toBeLessThan(2000)
})