import { defineConfig } from 'vitest/config'
import react from '@vitejs/plugin-react'

// Dev proxy per specs/frontend.md §1: /api, /share, /healthz → the API.
export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    // The editor spike route reads testdata/markdown/big.md?raw.
    fs: { allow: ['../../..'] },
    proxy: {
      '/api': 'http://localhost:8080',
      '/share': 'http://localhost:8080',
      '/healthz': 'http://localhost:8080',
      '/readyz': 'http://localhost:8080',
    },
  },
  test: {
    environment: 'jsdom',
    globals: false,
    setupFiles: ['./src/test/setup.ts'],
  },
})
