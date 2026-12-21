import { defineConfig, devices } from "@playwright/test";

declare const process: { env: Record<string, string | undefined> }; // avoids @types/node for one variable

// Drives the client a running server serves; scripts/docker_smoke.sh sets PARTY2_BASE_URL.
export default defineConfig({
  testDir: "server-tests",
  forbidOnly: !!process.env.CI,
  reporter: process.env.CI ? "github" : "list",
  timeout: 180_000, // the server paces every move by its action wait and run interval
  expect: { timeout: 15_000 },
  use: { baseURL: process.env.PARTY2_BASE_URL, locale: "en-US", trace: "retain-on-failure", ...devices["Desktop Chrome"] },
});
