import { defineConfig, devices } from '@playwright/test';

export default defineConfig({
  testDir: './tests/e2e',
  testMatch: 'portfolio-signals.spec.ts',
  workers: 1,
  retries: 0,
  reporter: 'line',
  use: { ...devices['Desktop Chrome'], baseURL: process.env.SOURCE_STUDY_E2E_URL, trace: 'retain-on-failure', screenshot: 'only-on-failure' },
});
