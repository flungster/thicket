import { defineConfig } from '@playwright/test'

/**
 * Playwright config for the compose-stack e2e run (`make e2e-compose`,
 * Q-006=C): scripts/e2e-compose.sh builds the images and brings up
 * deploy/compose.yaml; Caddy serves the SPA and proxies /api on :8080, so
 * the specs' relative URLs work unchanged. Every run starts from a fresh
 * install via deploy/compose.e2e.yaml's throwaway data dirs.
 */
export default defineConfig({
  testDir: './e2e',
  timeout: 120_000,
  use: {
    baseURL: 'http://localhost:8080',
    headless: true,
    actionTimeout: 10_000,
    trace: 'retain-on-failure',
  },
  // Specs share one database: setup is one-shot, so the suite stays serial.
  workers: 1,
  fullyParallel: false,
})