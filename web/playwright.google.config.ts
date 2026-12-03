import { defineConfig, devices } from "@playwright/test";

export default defineConfig({
  testDir: "./tests/e2e",
  testMatch: "google-access.spec.ts",
  workers: 1,
  retries: 0,
  reporter: "line",
  outputDir: process.env.GOOGLE_APPROVAL_ARTIFACTS ?? "/tmp/shelfmark-google-browser",
  use: { ...devices["Desktop Chrome"], baseURL: process.env.GOOGLE_APPROVAL_URL ?? "http://127.0.0.1:1" },
});
