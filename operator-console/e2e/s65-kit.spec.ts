// The S65 acceptance kit's browser part (scripts/acceptance/s65.sh): the operator app against the real stack, in Chromium.
// It signs in at the operators' realm in Keycloak (password and one-time code) and walks the story's four steps. Screenshots go
// to docs/acceptance/S65/evidence/. Environment: OPERATOR_URL (nava-onboard), S65_DOMAIN_A (tenant A's first domain), S65_NEW_DOMAIN,
// S65_TOTP (a fresh code per call is made here from S65_TOTP_SECRET), S65_CORE_URL (nava-core), S65_KC_URL (Keycloak).
import { createHmac } from "node:crypto"
import { fileURLToPath } from "node:url"
import { expect, test, type APIRequestContext, type Page } from "@playwright/test"

const EVIDENCE = fileURLToPath(new URL("../../docs/acceptance/S65/evidence/", import.meta.url))
const env = (k: string) => {
  const v = process.env[k]
  if (!v) throw new Error(`${k} is not set (run scripts/acceptance/s65.sh)`)
  return v
}

/** RFC 6238, as scripts/acceptance/operator-totp.mjs: the secret is used as its raw bytes. */
function totp(secret: string, at = Date.now()): string {
  const msg = Buffer.alloc(8)
  msg.writeBigUInt64BE(BigInt(Math.floor(at / 30000)))
  const h = createHmac("sha1", Buffer.from(secret, "utf8")).update(msg).digest()
  const o = h[h.length - 1]! & 0x0f
  const n = ((h[o]! & 0x7f) << 24) | (h[o + 1]! << 16) | (h[o + 2]! << 8) | h[o + 3]!
  return String(n % 1000000).padStart(6, "0")
}

/** Fills Keycloak's login form; the one-time code is asked on a second page when the realm requires it. */
async function keycloakSignIn(page: Page, user: string, password: string, code?: string) {
  await page.locator("#username").fill(user)
  await page.locator("#password").fill(password)
  await page.locator("#kc-login").click()
  if (code !== undefined) {
    await page.locator("#otp").fill(code)
    await page.locator("#kc-login").click()
  }
}

/** A tenant user's access token from realm nava (the seeded users, as scripts/acceptance/s67.sh does). */
async function tenantToken(request: APIRequestContext, username: string, password: string): Promise<string> {
  const res = await request.post(`${env("S65_KC_URL")}/realms/nava/protocol/openid-connect/token`, {
    form: { grant_type: "password", client_id: "nava-test", scope: "openid", username, password },
  })
  expect(res.status(), `token for ${username}`).toBe(200)
  return (await res.json()).access_token as string
}

/** GET /api/v1/me with a tenant user's token: the status and the body. */
async function me(request: APIRequestContext, token: string) {
  const res = await request.get(`${env("S65_CORE_URL")}/api/v1/me`, { headers: { Authorization: `Bearer ${token}` } })
  return { status: res.status(), body: await res.text() }
}

test.describe.configure({ mode: "serial" })

test("1. the operator signs in with the one-time code and sees the tenant list; without the code, or as a customer's admin, nobody does", async ({ browser }) => {
  const url = env("OPERATOR_URL")
  const secret = env("S65_TOTP_SECRET")

  // Without the code: refused at Keycloak, no list.
  const noCode = await (await browser.newContext()).newPage()
  await noCode.goto(url)
  await keycloakSignIn(noCode, "operator@nava.test", "dev-only-operator", "000000")
  // Keycloak shows its form again: still on the realm's page, not in the app.
  await expect(noCode.locator("#kc-login")).toBeVisible()
  await expect(noCode).toHaveURL(/\/realms\/nava-operators\//)
  await expect(noCode.getByRole("heading", { name: "Tenants", level: 1 })).toHaveCount(0)
  await noCode.context().close()

  // A customer's admin: the operators' realm has no such user.
  const admin = await (await browser.newContext()).newPage()
  await admin.goto(url)
  await keycloakSignIn(admin, "admin@tenant-a.test", "dev-only-admin-a")
  await expect(admin.locator("#kc-login")).toBeVisible()
  await expect(admin).toHaveURL(/\/realms\/nava-operators\//)
  await expect(admin.getByRole("heading", { name: "Tenants", level: 1 })).toHaveCount(0)
  await admin.context().close()

  // The operator, with the right code.
  const context = await browser.newContext()
  const page = await context.newPage()
  await page.goto(url)
  await keycloakSignIn(page, "operator@nava.test", "dev-only-operator", totp(secret))
  await expect(page.getByRole("heading", { name: "Tenants", level: 1 })).toBeVisible({ timeout: 30_000 })
  await expect(page.getByText(env("S65_DOMAIN_A"), { exact: true }).first()).toBeVisible()
  await page.screenshot({ path: `${EVIDENCE}step1-tenant-list.png`, fullPage: true })
  // Nothing is kept in the browser's storage but the PKCE record, which is gone after sign-in.
  const stored = await page.evaluate(() => ({ local: Object.keys(localStorage), session: Object.keys(sessionStorage), cookie: document.cookie }))
  expect(stored).toEqual({ local: [], session: [], cookie: "" })
  await context.storageState({ path: test.info().outputPath("operator-state.json") })
  await context.close()
})

test("2-4. onboard from the form, see domain_claimed at the domain field, suspend and reactivate A, and read the history", async ({ browser, request }) => {
  const url = env("OPERATOR_URL")
  const secret = env("S65_TOTP_SECRET")
  const domainA = env("S65_DOMAIN_A")
  const newDomain = env("S65_NEW_DOMAIN")
  const context = await browser.newContext()
  const page = await context.newPage()
  await page.goto(`${url}/onboard`)
  await keycloakSignIn(page, "operator@nava.test", "dev-only-operator", totp(secret, Date.now() + 30_000))
  await expect(page.getByRole("heading", { name: "Onboard tenant", level: 1 })).toBeVisible({ timeout: 30_000 })

  // 2. Onboard a tenant.
  const fill = async (domain: string) => {
    await page.getByLabel(/^Display name/).fill(`S65 ${domain}`)
    await page.getByLabel(/^Email domains/).fill(domain)
    await page.getByLabel(/^Admin email/).fill(`admin@${domain}`)
    await page.getByLabel(/^Client ID/).fill("s65")
    await page.getByLabel(/^Authorization URL/).fill("https://93.184.216.34/auth")
    await page.getByLabel(/^Token URL/).fill("https://93.184.216.34/token")
    await page.getByLabel(/^JWKS URL/).fill("https://93.184.216.34/jwks")
  }
  await fill(newDomain)
  await page.screenshot({ path: `${EVIDENCE}step2-form.png`, fullPage: true })
  await page.getByRole("button", { name: "Onboard tenant" }).last().click()
  await expect(page.getByRole("heading", { name: "Customer onboarded" })).toBeVisible({ timeout: 60_000 })
  await page.screenshot({ path: `${EVIDENCE}step2-done.png`, fullPage: true })

  // The same email domain again: the error is at the domain field.
  await page.getByRole("button", { name: "Onboard another" }).click()
  await fill(newDomain)
  await page.getByRole("button", { name: "Onboard tenant" }).last().click()
  const domains = page.getByLabel(/^Email domains/)
  await expect(domains).toHaveAttribute("aria-invalid", "true", { timeout: 30_000 })
  await expect(page.getByText(/already owns one of these domains|is already claimed by another customer/)).toBeVisible()
  await page.screenshot({ path: `${EVIDENCE}step2-domain-claimed.png`, fullPage: true })

  // 3. Suspend A: the dialog asks for the domain, then Reactivate warns.
  // In-app navigation: the tokens live in memory only, so a full page load would sign in again.
  await page.getByRole("link", { name: "Tenants", exact: true }).first().click()
  await page.getByLabel("Exact domain").fill(domainA)
  await page.getByRole("button", { name: "Filter", exact: true }).click()
  await expect(page.getByRole("button", { name: /^Suspend / })).toBeVisible({ timeout: 30_000 })
  // Open sessions of both customers, taken before the suspension: A's must be refused while A is suspended, B's must not.
  const aliceA = await tenantToken(request, "alice@tenant-a.test", "dev-only-alice")
  const bobB = await tenantToken(request, "bob@tenant-b.test", "dev-only-bob")
  expect((await me(request, aliceA)).status, "A's user before the suspension").toBe(200)
  expect((await me(request, bobB)).status, "B's user before the suspension").toBe(200)
  await page.getByRole("button", { name: /^Suspend / }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByText(`Type ${domainA} to confirm`, { exact: false })).toBeVisible()
  await dialog.getByLabel(/^Reason/).selectOption("nonpayment")
  await dialog.getByLabel(/^Reference/).fill("S65-1")
  await dialog.getByLabel(/^Confirm domain/).fill("not-this-one.example")
  await dialog.getByRole("button", { name: "Suspend customer" }).click()
  await expect(dialog.getByText(/does not match/)).toBeVisible()
  await page.waitForTimeout(700)
  await page.screenshot({ path: `${EVIDENCE}step3-suspend-dialog.png`, fullPage: true })
  await dialog.getByLabel(/^Confirm domain/).fill(domainA)
  await dialog.getByRole("button", { name: "Suspend customer" }).click()
  await expect(page.getByText("Suspended", { exact: true }).first()).toBeVisible({ timeout: 30_000 })
  // Isolation while A is suspended from the browser: A's open session is refused, B's keeps working.
  const a = await me(request, aliceA)
  expect(a.status, `A's user while A is suspended: ${a.body}`).toBe(403)
  expect(a.body).toContain("tenant_suspended")
  const b = await me(request, bobB)
  expect(b.status, `B's user while A is suspended: ${b.body}`).toBe(200)
  await page.getByRole("button", { name: "Reactivate" }).click()
  await expect(page.getByText("Timers and deadlines kept running.")).toBeVisible()
  await expect(page.getByText("Overdue steps will all fire now.", { exact: true })).toBeVisible()
  await page.waitForTimeout(700)
  await page.screenshot({ path: `${EVIDENCE}step3-reactivate-dialog.png`, fullPage: true })
  const reactivate = page.getByRole("dialog")
  await reactivate.getByLabel(/^Reason/).selectOption("payment_received")
  await reactivate.getByLabel(/^Reference/).fill("S65-2")
  await reactivate.getByRole("button", { name: "Reactivate customer" }).click()
  await expect(page.getByText("Active", { exact: true }).first()).toBeVisible({ timeout: 30_000 })
  expect((await me(request, aliceA)).status, "A's user after the reactivation").toBe(200)

  // 4. A's page shows who did both, when and why.
  const history = page.getByRole("region", { name: "History" })
  await expect(history.getByText("S65-1")).toBeVisible()
  await expect(history.getByText("S65-2")).toBeVisible()
  await expect(history.getByText("Non-payment")).toBeVisible()
  await expect(history.getByText("Payment received")).toBeVisible()
  await expect(history.getByText(/^operator:/).first()).toBeVisible()
  await page.screenshot({ path: `${EVIDENCE}step4-history.png`, fullPage: true })
  await context.close()
})
