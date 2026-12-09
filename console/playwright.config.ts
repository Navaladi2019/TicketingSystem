import { defineConfig, devices } from "@playwright/test"

// Runs against the real compose stack (real Keycloak, nava-core serving the embedded console).
// CONSOLE_URL defaults to the compose nava-core port; the three-engine matrix is P14-06.
export default defineConfig({
  testDir: "e2e",
  forbidOnly: !!process.env.CI,
  reporter: [["list"], ["html", { open: "never" }]],
  use: { baseURL: process.env.CONSOLE_URL ?? "http://localhost:18080" },
  projects: [
    // The real stack: needs CONSOLE_URL and the seeded users (the console_e2e stack case).
    { name: "stack", testMatch: "session.spec.ts", use: { ...devices["Desktop Chrome"] } },
    // The built console against a stub provider: needs only `npm run build`.
    { name: "stub", testMatch: "stub.spec.ts", use: { ...devices["Desktop Chrome"] } },
    // CI-C5 (ADR-013 D5): the canary build (dist-canary) against the stub stack; e2e/canary/README.md.
    { name: "canary", testMatch: "canary/*.spec.ts", use: { ...devices["Desktop Chrome"] } },
  ],
})
