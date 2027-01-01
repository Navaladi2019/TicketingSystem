import { defineConfig, devices } from "@playwright/test"
const slowMo = 50
export default defineConfig({
  testDir: "e2e", testMatch: "nvda.spec.ts", workers: 1, reporter: [["list"]],
  projects: [
    { name: "chromium", use: { ...devices["Desktop Chrome"], channel: "chrome", headless: false, launchOptions: { slowMo, args: ["--force-renderer-accessibility"] } } },
    { name: "firefox", use: { ...devices["Desktop Firefox"], headless: false, launchOptions: { slowMo } } },
  ],
})
