import { defineConfig, devices } from '@playwright/test';
export default defineConfig({
  testDir: './tests/e2e',
  testMatch: 'catalog-sync.spec.ts',
  workers: 1,
  retries: 0,
  reporter: 'line',
  use: { ...devices['Desktop Chrome'], baseURL: process.env.PUBLIC_CATALOG_E2E_URL, trace: 'retain-on-failure', screenshot: 'only-on-failure' },
});
