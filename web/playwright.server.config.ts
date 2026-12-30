import { defineConfig, devices } from "@playwright/test";

declare const process: { env: Record<string, string | undefined> }; // avoids @types/node for one variable

// Drives the client a running server serves; scripts/docker_smoke.sh sets PARTY2_BASE_URL.
const origin = new URL(process.env.PARTY2_BASE_URL ?? "http://127.0.0.1:8080").origin;

export default defineConfig({
  testDir: "server-tests",
  forbidOnly: !!process.env.CI,
  reporter: process.env.CI ? "github" : "list",
  timeout: 180_000, // the server paces every move by its action wait and run interval
  expect: { timeout: 15_000 },
  use: {
    baseURL: process.env.PARTY2_BASE_URL,
    locale: "en-US",
    storageState: { cookies: [], origins: [{ origin, localStorage: [{ name: "party2.language.next", value: "en" }] }] }, // see playwright.config.ts
    trace: "retain-on-failure",
    ...devices["Desktop Chrome"],
  },
});
