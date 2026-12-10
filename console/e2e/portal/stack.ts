// Signing in as the seeded requester on the real stack (Keycloak's form).
import { expect, type Page } from "@playwright/test"

export const env = (k: string, d: string) => process.env[k] ?? d
const REQUESTER = { username: env("NAVA_REQUESTER_USER", "requester-emea@tenant-a.test"), password: env("NAVA_REQUESTER_PASSWORD", "dev-only-requester-emea") }

export async function signInRequester(page: Page, user = REQUESTER) {
  await page.goto("/portal")
  await page.locator("#username").fill(user.username)
  if (!(await page.locator("#password").isVisible())) await page.locator("#kc-login").click()
  await page.locator("#password").fill(user.password)
  await page.locator("#kc-login").click()
  await expect(page.getByTestId("account-menu")).toBeVisible()
}

