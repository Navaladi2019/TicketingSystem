// Playwright for the widget (TICK-836, PLAN-008 P8-31; RFC-017 CI-E9, CI-E8; D-8-14).
//
// Projects:
//   chromium, firefox, webkit   e2e/tests/ against the stub API, same-origin through the dev
//                               proxy (e2e/server.mjs), under "script-src 'self'; style-src 'self'".
//                               make widget-e2e (the ci workflow's widget job).
//   stack                       e2e/stack/ in Chromium against nava-core through the same proxy
//                               (UPSTREAM). make widget-e2e-stack, from the widget_e2e stack case.
// TICK-838 adds the cross-origin page as one more project here, with its own server entry.
import { defineConfig, devices } from "@playwright/test";

const STACK = process.env.WIDGET_E2E === "stack";
const PORT = Number(process.env.PORT || (STACK ? 4179 : 4178));

export default defineConfig({
  testDir: "e2e",
  // The stub keeps one in-memory store: one worker, so no test sees another's records.
  workers: 1,
  fullyParallel: false,
  forbidOnly: !!process.env.CI,
  retries: 0,
  timeout: 30_000,
  expect: { timeout: 10_000 },
  reporter: process.env.CI ? [["list"], ["html", { open: "never", outputFolder: "playwright-report" }]] : "list",
  outputDir: "test-results",
  use: { baseURL: `http://127.0.0.1:${PORT}`, trace: "retain-on-failure" },
  projects: STACK
    ? [{ name: "stack", testMatch: "stack/**/*.spec.ts", use: { ...devices["Desktop Chrome"] } }]
    : [
        { name: "chromium", testMatch: "tests/**/*.spec.ts", use: { ...devices["Desktop Chrome"] } },
        { name: "firefox", testMatch: "tests/**/*.spec.ts", use: { ...devices["Desktop Firefox"] } },
        { name: "webkit", testMatch: "tests/**/*.spec.ts", use: { ...devices["Desktop Safari"] } },
      ],
  webServer: {
    command: "node e2e/server.mjs",
    url: `http://127.0.0.1:${PORT}/csp-watch.js`,
    env: { PORT: String(PORT) },
    reuseExistingServer: false,
    stdout: "pipe",
    timeout: 30_000,
  },
});
