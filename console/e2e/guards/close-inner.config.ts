// The inner run of e2e/guards-close.spec.ts: it needs tests that really fail, so they are kept out of playwright.config.ts.
import { defineConfig, devices } from "@playwright/test"

export default defineConfig({
  testDir: ".",
  testMatch: "close-inner.ts",
  timeout: 60_000, // as the stack-* projects
  fullyParallel: true,
  workers: 3,
  reporter: "json",
  use: { ...devices["Desktop Chrome"] },
})
