import { defineConfig } from '@playwright/test'

/**
 * Playwright config for the app e2e suite (implementation-plan M1-T04):
 * the Vite dev server plus thicket-api on a throwaway Postgres via
 * scripts/e2e-api.sh, so every run starts from a fresh install.
 */
// A closed terminal or a cancelled job sends SIGHUP or SIGTERM, on which
// Playwright dies without stopping its web servers. Treat both as Ctrl-C, so
// the servers and the database container go with it (R9-F46). Workers load
// this file too and are left alone.
if (process.env.TEST_WORKER_INDEX === undefined) {
  for (const signal of ['SIGTERM', 'SIGHUP'] as const) {
    process.once(signal, () => process.kill(process.pid, 'SIGINT'))
  }
}

export default defineConfig({
  testDir: './e2e',
  timeout: 120_000,
  use: {
    baseURL: 'http://localhost:5173',
    headless: true,
    // Fail fast with a locator-level error instead of eating the test timeout.
    actionTimeout: 10_000,
  },
  // Specs share one throwaway database: setup is one-shot, so the suite
  // stays strictly serial.
  workers: 1,
  fullyParallel: false,
  webServer: [
    {
      command: 'pnpm --filter ./apps/web exec vite --port 5173 --strictPort',
      url: 'http://localhost:5173',
      reuseExistingServer: !process.env.CI,
      timeout: 60_000,
    },
    {
      // The API must own port 8080: the suite needs a fresh database.
      command: './scripts/e2e-api.sh',
      url: 'http://localhost:8080/healthz',
      reuseExistingServer: false,
      timeout: 300_000,
      // SIGTERM, not the default SIGKILL: the script removes its database
      // container when it exits (R9-F39).
      gracefulShutdown: { signal: 'SIGTERM', timeout: 30_000 },
    },
  ],
})