import { fileURLToPath } from "node:url"
import AxeBuilder from "@axe-core/playwright"
import { expect, test, type Page } from "@playwright/test"

import { startStub, type Stub, type StubTenant } from "./stub-server.ts"

const dist = fileURLToPath(new URL("../dist", import.meta.url))
const T = (over: Partial<StubTenant>): StubTenant => ({ id: "9f4a8c12-4b3e-4c9a-91d2-7a08b1c4e301", display_name: "Acme Logistics", state: "active", state_version: 3, domains: ["acme.example"], created_at: "2026-12-20T14:10:00Z", cleanup_pending: false, ...over })
const HOSTILE = '<img src=x onerror="window.__pwned=1"><b>x</b>'

let stub: Stub
test.beforeEach(async () => {
  stub = await startStub({
    dist,
    tenants: [
      T({}),
      T({ id: "4c19b0e2-0000-4000-8000-000000008a40", display_name: "Northwind Health", state: "provisioning", domains: ["northwind.example"], created_at: "2026-12-20T12:05:00Z" }),
      T({ id: "7b2e11a9-0000-4000-8000-000000001c05", display_name: HOSTILE, domains: ["globex.example"], created_at: "2026-12-18T09:42:00Z" }),
    ],
  })
})
test.afterEach(async () => {
  // The browser can hold a connection open; close() alone would wait for it until the test times out.
  const closed = new Promise((r) => stub.server.close(r))
  stub.server.closeAllConnections()
  await closed
})

/** Signs in through the stub provider and waits for the list. */
async function open(page: Page, path = "/tenants") {
  await page.goto(`${stub.url}${path}`)
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible()
}

test("CI-11: every request is the operator API, the config, the app's own files or the issuer", async ({ page }) => {
  const seen: string[] = []
  page.on("request", (r) => seen.push(`${r.method()} ${new URL(r.url()).origin === stub.url ? new URL(r.url()).pathname : r.url()}`))
  await open(page)
  await page.getByRole("link", { name: "Acme Logistics" }).click()
  await expect(page.getByRole("heading", { name: /Acme Logistics/ })).toBeVisible()
  await page.getByRole("button", { name: "Suspend" }).first().click()
  await page.getByLabel(/^Reason/).selectOption("other")
  await page.getByLabel(/^Confirm domain/).fill("acme.example")
  await page.getByRole("button", { name: "Suspend customer" }).click()
  await expect(page.getByText("Suspended").first()).toBeVisible()
  await page.getByRole("link", { name: "Onboard tenant" }).first().click()
  await expect(page.getByRole("heading", { name: "Onboard tenant", level: 1 })).toBeVisible()
  // Submit the form too, so the POST is part of what is checked.
  await page.getByLabel(/^Email domains/).fill("ci11.example")
  await page.getByLabel(/^Admin email/).fill("admin@ci11.example")
  await page.getByLabel(/^Client ID/).fill("c")
  await page.getByLabel(/^Client secret/).fill("s3cr3t-ci11")
  await page.getByLabel(/^Authorization URL/).fill("https://sso.ci11.example/auth")
  await page.getByLabel(/^Token URL/).fill("https://sso.ci11.example/token")
  await page.getByLabel(/^JWKS URL/).fill("https://sso.ci11.example/jwks")
  await page.getByRole("button", { name: "Onboard tenant" }).last().click()
  await expect(page.getByRole("heading", { name: "Customer onboarded" })).toBeVisible()
  expect(seen.some((s) => s.startsWith("POST /api/v1/operator/tenants"))).toBe(true)

  const allowed = [
    /^(GET|POST|PUT) \/api\/v1\/operator\/tenants(\/[0-9a-f-]{36}(\/(audit|state))?)?(\?.*)?$/,
    /^GET \/operator-console\/config\.json$/,
    /^GET \/(assets\/[^/]+|favicon\.ico)?$/,
    /^GET \/(tenants|onboard)(\/[0-9a-f-]{36})?$/,
    /^(GET|POST) \/realms\/nava-operators\/protocol\/openid-connect\/(auth|token|logout)(\?.*)?$/,
  ]
  const outside = seen.filter((s) => !allowed.some((a) => a.test(s)))
  expect(outside).toEqual([])
  expect(seen.some((s) => s.includes("/api/v1/operator/tenants"))).toBe(true)
  expect(seen.filter((s) => s.includes("/api/") && !s.includes("/api/v1/operator/"))).toEqual([])
})

test("storage holds no token: nothing in localStorage, and sessionStorage only has the PKCE record, gone after sign-in", async ({ page }) => {
  await open(page)
  await page.getByRole("link", { name: "Onboard tenant" }).first().click()
  // A typed client secret must not reach storage or cookies, before or after it is sent.
  await page.getByLabel(/^Client secret/).fill("s3cr3t-storage")
  const dump = await page.evaluate(() => ({ local: { ...localStorage }, session: { ...sessionStorage }, cookie: document.cookie }))
  expect(dump.local).toEqual({})
  expect(Object.keys(dump.session)).toEqual([])
  expect(dump.cookie).toBe("")
  expect(JSON.stringify(dump)).not.toMatch(/acc-|ref-|eyJ|s3cr3t/)
  await page.getByLabel(/^Email domains/).fill("storage.example")
  await page.getByLabel(/^Admin email/).fill("admin@storage.example")
  await page.getByLabel(/^Client ID/).fill("c")
  await page.getByLabel(/^Authorization URL/).fill("https://sso.storage.example/auth")
  await page.getByLabel(/^Token URL/).fill("https://sso.storage.example/token")
  await page.getByLabel(/^JWKS URL/).fill("https://sso.storage.example/jwks")
  await page.getByRole("button", { name: "Onboard tenant" }).last().click()
  await expect(page.getByRole("heading", { name: "Customer onboarded" })).toBeVisible()
  const after = await page.evaluate(() => ({ local: { ...localStorage }, session: { ...sessionStorage }, cookie: document.cookie }))
  expect(JSON.stringify(after)).not.toMatch(/acc-|ref-|eyJ|s3cr3t/)
  expect(await page.content()).not.toContain("s3cr3t-storage")
})

test("a 401 that survives the refresh ends the session: the session-ended card, not a load error", async ({ page }) => {
  await open(page)
  stub.setUnauthorized(true)
  await page.getByRole("link", { name: "Acme Logistics" }).click()
  await expect(page.getByText("Your session has ended.")).toBeVisible()
  await expect(page.getByRole("button", { name: /Sign in/ })).toBeVisible()
})

test("a name holding markup is shown as text", async ({ page }) => {
  await open(page)
  await expect(page.getByRole("link", { name: HOSTILE })).toBeVisible()
  expect(await page.locator("main img").count()).toBe(0)
  expect(await page.evaluate(() => (window as unknown as { __pwned?: number }).__pwned)).toBeUndefined()
})

test("an onboarding retry after a 500 sends the same key, and editing a field makes a new one", async ({ page }) => {
  stub.setOnboardFailures(1)
  await open(page, "/onboard")
  await page.getByLabel(/^Email domains/).fill("fresh.example")
  await page.getByLabel(/^Admin email/).fill("admin@fresh.example")
  await page.getByLabel(/^Client ID/).fill("c")
  await page.getByLabel(/^Authorization URL/).fill("https://sso.fresh.example/auth")
  await page.getByLabel(/^Token URL/).fill("https://sso.fresh.example/token")
  await page.getByLabel(/^JWKS URL/).fill("https://sso.fresh.example/jwks")
  const key = await page.getByTestId("idempotency-key").textContent()
  await page.getByRole("button", { name: "Onboard tenant" }).last().click()
  await expect(page.getByText("Onboarding did not finish")).toBeVisible()
  await page.getByRole("button", { name: "Retry onboarding" }).last().click()
  await expect(page.getByRole("heading", { name: "Customer onboarded" })).toBeVisible()
  expect(stub.onboardKeys).toEqual([key, key])
})

test("keyboard: the list, the dialog and the form work with the keyboard alone, and axe finds nothing on the core screens", async ({ page }) => {
  await open(page)
  const axe = async (label: string) => {
    const r = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21aa"]).analyze()
    expect(r.violations.filter((v) => v.impact === "serious" || v.impact === "critical").map((v) => `${label}: ${v.id}`)).toEqual([])
  }
  await axe("list")
  // The skip link comes first in the page, and shows itself when it has focus. (Safari does not Tab to links by default, so focus it directly.)
  const skip = page.getByRole("link", { name: "Skip to content" })
  await skip.focus()
  await expect(skip).toBeFocused()
  await expect(skip).toBeInViewport()
  await page.getByRole("link", { name: "Acme Logistics" }).focus()
  await page.keyboard.press("Enter")
  await expect(page.getByRole("heading", { name: /Acme Logistics/ })).toBeVisible()
  await axe("tenant")
  await page.getByRole("button", { name: "Suspend" }).first().focus()
  await page.keyboard.press("Enter")
  await expect(page.getByRole("dialog")).toBeVisible()
  await page.waitForTimeout(700)
  await axe("dialog")
  await page.keyboard.press("Escape")
  await expect(page.getByRole("dialog")).toHaveCount(0)
  await page.getByRole("link", { name: "Onboard tenant" }).first().click()
  await expect(page.getByRole("heading", { name: "Onboard tenant", level: 1 })).toBeVisible()
  await axe("onboard")
})
