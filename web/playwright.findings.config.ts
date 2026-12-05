import { defineConfig, devices } from "@playwright/test";
export default defineConfig({
  testDir: "./tests/e2e", timeout: 60_000, testMatch: "finding-reviews.spec.ts", workers: 1, retries: 0, reporter: "line",
  outputDir: `${process.env.FINDING_REVIEW_ARTIFACTS ?? "/tmp/shelfmark-finding-browser"}/test-results`,
  use: { ...devices["Desktop Chrome"], baseURL: process.env.FINDING_REVIEW_URL ?? "http://127.0.0.1:1" },
});
