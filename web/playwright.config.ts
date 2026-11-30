import { fileURLToPath } from 'node:url'
import { defineConfig } from '@playwright/test'

const baseURL = 'http://127.0.0.1:8089'

export default defineConfig({
  testDir: './e2e',
  use: { baseURL, trace: 'retain-on-failure' },
  webServer: {
    command: 'go run ./cmd/seed && go run ./cmd/api',
    cwd: fileURLToPath(new URL('..', import.meta.url)),
    url: `${baseURL}/api/health`,
    timeout: 120_000,
    env: {
      DATABASE_URL: process.env.E2E_DATABASE_URL ?? 'postgres://physics:physics@127.0.0.1:5432/physics_test?sslmode=disable',
      HTTP_ADDR: new URL(baseURL).host,
      STATIC_DIR: 'web/dist',
      LLM_PROVIDER: 'stub',
    },
  },
})
