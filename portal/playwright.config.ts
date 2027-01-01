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
    { name: "built", testMatch: ["built.spec.ts", "hostile.spec.ts", "guest-path.spec.ts"], use: { ...devices["Desktop Chrome"] } },
    { name: "stack", testMatch: "stack.spec.ts", use: { ...devices["Desktop Chrome"] } },
    // S71 (scripts/acceptance/s71.sh). WebKit drops our Secure cookies over plain http, so it runs on the built page.
    { name: "s71-chromium", testMatch: "company.spec.ts", use: { ...devices["Desktop Chrome"] } },
    { name: "s71-firefox", testMatch: "company.spec.ts", use: { ...devices["Desktop Firefox"] } },
    { name: "s71-screens", testMatch: "company-screens.spec.ts", use: { ...devices["Desktop Chrome"] } },
    { name: "built-webkit", testMatch: ["company-path.spec.ts", "guest-path.spec.ts"], use: { ...devices["Desktop Safari"] } },
    // S72's guest path (TICK-1727), on a running stack.
    { name: "s72-chromium", testMatch: "guest.spec.ts", use: { ...devices["Desktop Chrome"] } },
    { name: "s72-firefox", testMatch: "guest.spec.ts", use: { ...devices["Desktop Firefox"] } },
    // S72's acceptance kit (scripts/acceptance/s72.sh): the story's four points, support page and console.
    { name: "s72-kit-chromium", testMatch: "guest-kit.spec.ts", use: { ...devices["Desktop Chrome"] } },
    { name: "s72-kit-firefox", testMatch: "guest-kit.spec.ts", use: { ...devices["Desktop Firefox"] } },
  ],
})
