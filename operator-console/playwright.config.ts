import { defineConfig, devices } from "@playwright/test"

// The operator app in Chromium, Firefox and WebKit (ADR-013 D7).
//   stub-*  the built app (operator-console/dist, `npm run build`) against e2e/stub-server.ts.
//   kit     the S65 acceptance kit's browser part (scripts/acceptance/s65.sh), against the real stack at OPERATOR_URL.
const ENGINES = [
  ["chromium", devices["Desktop Chrome"]],
  ["firefox", devices["Desktop Firefox"]],
  ["webkit", devices["Desktop Safari"]],
] as const

export default defineConfig({
  testDir: "e2e",
  forbidOnly: !!process.env.CI,
  reporter: [["list"], ["html", { open: "never" }]],
  use: { baseURL: process.env.OPERATOR_URL ?? "http://127.0.0.1:18082", trace: "retain-on-failure" },
  projects: [
    ...ENGINES.map(([name, device]) => ({ name: `stub-${name}`, testMatch: /operator-stub\.spec\.ts/, timeout: 120_000, use: { ...device } })),
    { name: "kit", testMatch: "s65-kit.spec.ts", timeout: 180_000, use: { ...devices["Desktop Chrome"], viewport: { width: 1440, height: 900 } } },
  ],
})
