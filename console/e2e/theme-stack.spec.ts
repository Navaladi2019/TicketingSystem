/* eslint-disable no-restricted-syntax -- tenant colour values are the data under test, not styling. */
// S52 (TICK-1411) on the real stack: tenant A's admin changes the accent, A's requester signs in and sees it, and
// tenant B's portal is unaffected. The theme is put back afterwards. Chromium only (playwright.config.ts).
import type { Page } from "@playwright/test"

import { call, TENANT_B_USER, token, USERS } from "./category/seed.ts"
import { expect, test, type Guard } from "./guards/fixture.ts"
import { env, signInRequester } from "./portal/stack.ts"

// Tenant A's seeded requester of the two-tenant journeys.
const ALICE = { username: "alice@tenant-a.test", password: env("NAVA_ALICE_PASSWORD", "dev-only-alice") }
const ACCENT = "#0f766e"
const DEFAULT_ACCENT = "#1f5fbf"

const rootAccent = (page: Page) => page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue("--nava-color-accent").trim())

async function signIn(guard: Guard, user: { username: string; password: string }) {
  const res = await guard.page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
  await signInRequester(guard.page, user)
  await guard.page.waitForLoadState("networkidle")
}

async function signOut(page: Page) {
  await page.getByTestId("account-menu").click()
  await page.getByRole("menuitem", { name: "Sign out" }).click()
  await page.context().clearCookies()
}

/** Puts tenant A's theme back to unset, through the public API. */
async function reset() {
  const admin = await token(USERS.fulfiller)
  const got = await call(admin, "GET", "/api/v1/tenant/settings/theme")
  const put = await call(admin, "PUT", "/api/v1/tenant/settings/theme", { light: {} }, { "if-match": got.etag ?? "" })
  expect(put.status, put.text).toBe(200)
}

test.afterEach(reset)

test("S52: the saved accent is on tenant A's portal after sign-in and not on tenant B's", async ({ guard }) => {
  test.slow()
  const { page } = guard
  await reset()
  await signIn(guard, USERS.fulfiller)
  await page.goto("/admin/theme")
  await page.getByRole("textbox", { name: "color-accent", exact: true }).fill(ACCENT)
  await page.getByRole("button", { name: "Save theme" }).click()
  await expect(page.getByRole("link", { name: "Open portal →" })).toBeVisible()
  await guard.a11y(page, "theme saved")

  await signOut(page)
  await signInRequester(page, ALICE)
  await expect.poll(() => rootAccent(page)).toBe(ACCENT)
  await guard.a11y(page, "branded portal")

  await signOut(page)
  await signInRequester(page, TENANT_B_USER)
  await page.waitForLoadState("networkidle")
  expect(await rootAccent(page)).toBe(DEFAULT_ACCENT)
})
