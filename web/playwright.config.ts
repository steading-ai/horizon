import { defineConfig, devices } from "@playwright/test";

// The browser specs run inside the container web/e2e/Containerfile
// builds, against a server tests/browser starts on the host; that suite
// passes its addresses in the environment. One worker, since every spec
// resets the one instance it shares.
const baseURL = process.env.HORIZON_BASE_URL;

export default defineConfig({
  testDir: "e2e",
  workers: 1,
  fullyParallel: false,
  forbidOnly: true,
  retries: 0,
  timeout: 30_000,
  expect: { timeout: 10_000 },
  reporter: [["list"]],
  // Each run writes its own results, so two runs in one checkout do not
  // clear each other's.
  outputDir: process.env.HORIZON_RESULTS ?? "test-results",
  use: {
    ...(baseURL ? { baseURL } : {}),
    trace: "retain-on-failure",
    timezoneId: "UTC",
  },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"], viewport: { width: 1360, height: 860 } } }],
});
