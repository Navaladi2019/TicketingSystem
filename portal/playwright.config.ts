// `built`: the production build under nava-portal's own content policy, over a fake API (no stack needed).
// `stack`: the story's five acceptance steps in a real browser, on a running stack (scripts/acceptance/s70.sh).
import { defineConfig, devices } from "@playwright/test"

export default defineConfig({
  testDir: "e2e",
  fullyParallel: false,
  workers: 1,
  forbidOnly: !!process.env.CI,
  reporter: [["list"]],
  projects: [
    { name: "built", testMatch: ["built.spec.ts", "hostile.spec.ts"], use: { ...devices["Desktop Chrome"] } },
    { name: "stack", testMatch: "stack.spec.ts", use: { ...devices["Desktop Chrome"] } },
  ],
})
