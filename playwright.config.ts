import { defineConfig } from '@playwright/test'

/**
 * Playwright config for the M0-T12 editor latency spike. Runs the real web
 * app (Vite dev server) with the big.md sample loaded into the editor test
 * route; no compose stack needed yet (M0-T09 deferred that to later milestones).
 */
export default defineConfig({
  testDir: './spikes/latency',
  timeout: 120_000,
  use: {
    baseURL: 'http://localhost:5199',
    headless: true,
  },
  webServer: {
    command: 'pnpm --filter ./apps/web exec vite --port 5199 --strictPort',
    url: 'http://localhost:5199',
    reuseExistingServer: true,
    timeout: 60_000,
  },
})