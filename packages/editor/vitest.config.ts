import { defineConfig } from 'vitest/config'

// Round-trip harness (M0-T12): jsdom is enough for Milkdown headless tests.
export default defineConfig({
  test: {
    environment: 'jsdom',
    globals: false,
    testTimeout: 60_000,
    setupFiles: ['./src/test-setup.ts'],
  },
})
