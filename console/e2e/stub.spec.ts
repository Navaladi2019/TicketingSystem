// The built console in a real browser under the D4 CSP, against a stub OIDC provider (no stack needed).
// It proves what the unit tests cannot: the redirect round trip, PKCE with a real SubtleCrypto, the
// refresh-token rotation against a provider that refuses reuse, the CSP, and what is in storage.
import { fileURLToPath } from "node:url"
import { AxeBuilder } from "@axe-core/playwright"
import { expect, test, type Page } from "@playwright/test"

import { settled, SPINNER_ANIMATION } from "../../ui/e2e/settled.ts"
import { startStub, type Stub } from "./stub-server.ts"

const dist = fileURLToPath(new URL("../dist", import.meta.url))
const JWT = /(eyJ|acc-|ref-)[A-Za-z0-9_.-]{8,}/

async function csp(page: Page) {
  await page.addInitScript(() => {
    ;(window as unknown as { __v: string[] }).__v = []
    document.addEventListener("securitypolicyviolation", (e) => (window as unknown as { __v: string[] }).__v.push(`${e.violatedDirective} ${e.blockedURI}`))
  })
  return () => page.evaluate(() => (window as unknown as { __v: string[] }).__v)
}

let stub: Stub | undefined
test.afterEach(() => void stub?.server.close())

test("sign in through the redirect, reload, sign out; no token in storage; CSP clean; axe clean", async ({ page }) => {
  stub = await startStub({ dist })
  const violations = await csp(page)
  const pageErrors: string[] = []
  page.on("pageerror", (e) => pageErrors.push(e.message))

  await page.goto(stub.url + "/")
  // The account button is a 44px hit area (UX), in an unscaled viewport.
  const box = await page.getByTestId("account-menu").boundingBox()
  expect(box!.width).toBeGreaterThanOrEqual(44)
  expect(box!.height).toBeGreaterThanOrEqual(44)
  await page.getByTestId("account-menu").click()
  await expect(page.getByTestId("user-name")).toHaveText("Ada Lovelace")
  await page.keyboard.press("Escape")
  await expect(page.getByTestId("tenant-name")).toHaveText("Acme Corp · Fulfiller")
  await expect(page).toHaveURL(/\/portal$/)
  expect(page.url()).not.toMatch(/code=|state=/)
  expect(stub.stats.scopes).toEqual(["openid organization"])

  const dump = await page.evaluate(() => ({ l: Object.entries(localStorage), s: Object.entries(sessionStorage), c: document.cookie }))
  expect(JSON.stringify(dump)).not.toMatch(JWT)
  expect(dump.s).toEqual([]) // the PKCE record was used up by the redirect back
  expect(dump.l).toEqual([])

  await page.emulateMedia({ reducedMotion: "reduce" })
  await settled(page, [SPINNER_ANIMATION])
  const { violations: axe } = await new AxeBuilder({ page }).analyze()
  expect(axe.filter((v) => v.impact === "serious" || v.impact === "critical").map((v) => v.id)).toEqual([])

  const before = stub.stats.authorizes
  await page.reload()
  await expect(page.getByTestId("account-menu")).toBeVisible()
  expect(stub.stats.authorizes).toBe(before + 1) // a top-level redirect, answered with no prompt

  await page.getByRole("button", { name: /account menu/ }).click()
  const beforeSignOut = stub.stats.authorizes
  await page.getByRole("menuitem", { name: "Sign out" }).click()
  // The end-session POST lands on "/", and the stub's SSO session (always alive) signs straight back in,
  // so "/" may already be gone by the time it is asserted (TICK-1378: a race in three engines). The
  // round trip is the new authorize request.
  await expect.poll(() => stub!.stats.authorizes).toBeGreaterThan(beforeSignOut)
  await expect(page.getByTestId("account-menu")).toBeVisible()

  expect(await violations()).toEqual([])
  expect(pageErrors).toEqual([])
})

test("refresh rotation: every call refreshes once, a rotated token is never reused", async ({ page }) => {
  stub = await startStub({ dist, expiresIn: 30 }) // under 60 s left, so every getToken() refreshes
  await page.goto(stub.url + "/")
  await expect(page.getByTestId("account-menu")).toBeVisible()
  // The token has under 60 s left, so the first API call refreshes before it is sent.
  await expect.poll(() => stub!.stats.apiCalls.length).toBeGreaterThanOrEqual(1)
  expect(stub.stats.reusedRefreshTokens).toBe(0)
  expect(stub.stats.refreshes).toBeGreaterThanOrEqual(1)
  expect(stub.stats.badVerifiers).toBe(0)
})

test("a display name with markup is text, not elements", async ({ page }) => {
  stub = await startStub({ dist, me: { display_name: '<img src=x onerror="window.__pwned=1">', tenant_display_name: "<b>Acme</b>" } })
  await page.goto(stub.url + "/")
  await page.getByTestId("account-menu").click()
  await expect(page.getByTestId("user-name")).toHaveText('<img src=x onerror="window.__pwned=1">')
  await expect(page.getByTestId("tenant-name")).toHaveText("<b>Acme</b> · Fulfiller")
  expect(await page.locator("header img, header b, aside b, [role=menu] img").count()).toBe(0)
  expect(await page.evaluate(() => (window as unknown as { __pwned?: number }).__pwned)).toBeUndefined()
})

test("no tenant label when tenant_display_name is null", async ({ page }) => {
  stub = await startStub({ dist, me: { tenant_display_name: null } })
  await page.goto(stub.url + "/")
  await expect(page.getByTestId("account-menu")).toBeVisible()
  await expect(page.getByTestId("tenant-name")).toHaveCount(0)
  expect(await page.locator("body").innerText()).not.toContain("acme")
})

test("the API refuses a fresh sign-in with 401: an error screen, no redirect loop (TICK-1453)", async ({ page }) => {
  stub = await startStub({ dist, refuseApi: true })
  await page.goto(stub.url + "/")
  await expect(page.getByTestId("state-sign-in-error")).toBeVisible()
  const seen = stub.stats.authorizes
  await page.waitForTimeout(1500)
  expect(stub.stats.authorizes).toBe(seen) // nothing redirects on its own
  expect(seen).toBe(1)
  await page.getByRole("button", { name: "Sign in again" }).click()
  await expect(page.getByTestId("state-sign-in-error")).toBeVisible()
  expect(stub.stats.authorizes).toBe(2) // only the user's click went back to Keycloak
})
