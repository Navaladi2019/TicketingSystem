// Playwright for the widget (TICK-836, PLAN-008 P8-31; RFC-017 CI-E9, CI-E8; D-8-14).
//
// Projects:
//   chromium, firefox, webkit   e2e/tests/ against the stub API, same-origin through the dev
//                               proxy (e2e/server.mjs), under "script-src 'self'; style-src 'self'".
//                               make widget-e2e (the ci workflow's widget job).
//   stack                       e2e/stack/ in Chromium against nava-core through the same proxy
//                               (UPSTREAM). make widget-e2e-stack, from the widget_e2e stack case.
//   cross-origin-chromium,      e2e/cross-origin/ (TICK-838, CI-E9 cross-origin, D-8-14): the sample
//   cross-origin-firefox,       host app examples/host-app/ on http://localhost:5174 and the platform on
//   cross-origin-webkit         http://127.0.0.1:4180 (e2e/server.mjs, CORS_ORIGIN set: the stub API
//                               with CORS, the bundle with its SRI manifest, a stub OIDC provider).
//                               Same make widget-e2e step.
//   kit-chromium, kit-firefox,  WIDGET_E2E=kit: the S26 acceptance kit (docs/acceptance/S26/) against a
//   kit-webkit                  fresh stack; e2e/kit/. Never in CI: docs/acceptance/S26/tools/run-kit.sh.
import { defineConfig, devices, type PlaywrightTestConfig } from "@playwright/test";

const STACK = process.env.WIDGET_E2E === "stack";
const KIT = process.env.WIDGET_E2E === "kit";
const PORT = Number(process.env.PORT || (STACK ? 4179 : 4178));
const HOST_PORT = 5174;
const HOST = `http://localhost:${HOST_PORT}`;
const PLATFORM_PORT = 4180;
const engines = { chromium: devices["Desktop Chrome"], firefox: devices["Desktop Firefox"], webkit: devices["Desktop Safari"] };
const crossOrigin = (prefix: string, testMatch: string) =>
  // 60 s: each test signs in through a redirect first, and a cold Firefox can take most of 30 s.
  Object.entries(engines).map(([name, device]) => ({ name: `${prefix}-${name}`, testMatch, timeout: KIT ? 180_000 : 60_000, use: { ...device, baseURL: HOST } }));

const sameOrigin: NonNullable<PlaywrightTestConfig["webServer"]> = {
  command: "node e2e/server.mjs",
  url: `http://127.0.0.1:${PORT}/csp-watch.js`,
  env: { PORT: String(PORT) },
  reuseExistingServer: false,
  stdout: "pipe",
  timeout: 30_000,
};
// The sample host app, against PLATFORM_URL with the CONFIG it is given.
const hostApp = (platformUrl: string, config: string) => ({
  command: "node ../examples/host-app/server.mjs",
  url: `http://127.0.0.1:${HOST_PORT}/host.js`,
  env: { PORT: String(HOST_PORT), PLATFORM_URL: platformUrl, CONFIG: config },
  reuseExistingServer: false,
  stdout: "pipe" as const,
  timeout: 30_000,
});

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
    : KIT
      ? crossOrigin("kit", "kit/**/*.spec.ts")
      : [
          { name: "chromium", testMatch: "tests/**/*.spec.ts", use: { ...devices["Desktop Chrome"] } },
          { name: "firefox", testMatch: "tests/**/*.spec.ts", use: { ...devices["Desktop Firefox"] } },
          { name: "webkit", testMatch: "tests/**/*.spec.ts", use: { ...devices["Desktop Safari"] } },
          ...crossOrigin("cross-origin", "cross-origin/**/*.spec.ts"),
        ],
  webServer: STACK
    ? sameOrigin
    : KIT
      ? // The kit's host config and platform come from run-kit.sh.
        [hostApp(process.env.PLATFORM_URL || "http://localhost:18080", process.env.HOST_CONFIG || "")]
      : [
          sameOrigin,
          {
            command: "node e2e/server.mjs",
            url: `http://127.0.0.1:${PLATFORM_PORT}/embed/v1/manifest.json`,
            env: { PORT: String(PLATFORM_PORT), CORS_ORIGIN: HOST, TOKEN_TTL: "5" },
            reuseExistingServer: false,
            stdout: "pipe",
            timeout: 30_000,
          },
          hostApp(`http://127.0.0.1:${PLATFORM_PORT}`, "e2e/cross-origin/host-config.json"),
        ],
});
