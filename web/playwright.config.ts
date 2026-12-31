import { defineConfig, devices } from "@playwright/test";

declare const process: { env: Record<string, string | undefined> }; // avoids @types/node for one variable

// Serves the built dist/ (run `npm run build` first); tests stub the API per case.
// The English view is out of players' sight; tests start in it unless they clear the saved choice (japanese in tests/support.ts).
const english = (origin: string) => ({ cookies: [], origins: [{ origin, localStorage: [{ name: "party2.language.next", value: "en" }] }] });

export default defineConfig({
  testDir: "tests",
  fullyParallel: true,
  workers: process.env.CI ? 4 : undefined,
  forbidOnly: !!process.env.CI,
  reporter: process.env.CI ? "github" : "list",
  use: { baseURL: "http://127.0.0.1:4173", storageState: english("http://127.0.0.1:4173") },
  webServer: {
    command: "npx esbuild --servedir=dist --serve=127.0.0.1:4173 --log-level=warning",
    url: "http://127.0.0.1:4173/",
    reuseExistingServer: !process.env.CI,
  },
  projects: [
    { name: "desktop", use: { ...devices["Desktop Chrome"] } },
    { name: "mobile", use: { ...devices["Pixel 7"] } },
  ],
});
