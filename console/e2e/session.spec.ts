// TICK-1377: sign-in, reload without a prompt, and sign-out, in a real browser against the real stack
// (nava-core serving the embedded console, Keycloak realm nava), as tenant A's seeded users. The
// seed passwords are the realm's dev-only values (docs/acceptance/guide/bruno/environments/local.bru).
// Run by the console_e2e stack case: CONSOLE_URL=http://localhost:18080.
import { AxeBuilder } from "@axe-core/playwright"
import { expect, test, type Page } from "@playwright/test"

import { settled, SPINNER_ANIMATION } from "../../ui/e2e/settled.ts"

const ALICE = { username: process.env.NAVA_ALICE_USER ?? "alice@tenant-a.test", password: process.env.NAVA_ALICE_PASSWORD ?? "dev-only-alice" }
const ALLOWED_STORAGE_KEYS = ["nava.oidc.pending", "nava.reloaded-build"]
const JWT = /eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\./

async function watch(page: Page) {
  const problems: string[] = []
  await page.addInitScript(() => {
    ;(window as unknown as { __csp: string[] }).__csp = []
    document.addEventListener("securitypolicyviolation", (e) => (window as unknown as { __csp: string[] }).__csp.push(`${e.violatedDirective} ${e.blockedURI}`))
  })
  page.on("pageerror", (e) => problems.push(e.message))
  return {
    problems,
    csp: () => page.evaluate(() => (window as unknown as { __csp?: string[] }).__csp ?? []),
  }
}

async function signIn(page: Page) {
  await page.goto("/")
  await page.locator("#username").fill(ALICE.username)
  // Keycloak 26 with organizations enabled signs in identity-first: the username on one page, the
  // password on the next. A single-page form (both fields at once) is handled too.
  if (!(await page.locator("#password").isVisible())) await page.locator("#kc-login").click()
  await page.locator("#password").fill(ALICE.password)
  await page.locator("#kc-login").click()
  await expect(page.getByTestId("account-menu")).toBeVisible()
}

async function storageDump(page: Page) {
  return page.evaluate(async () => ({
    local: Object.entries(localStorage),
    session: Object.entries(sessionStorage),
    cookie: document.cookie,
    dbs: (await indexedDB.databases?.())?.map((d) => d.name) ?? [],
  }))
}

test("sign in, see the shell, reload with no prompt, sign out", async ({ page }) => {
  const w = await watch(page)

  await signIn(page)
  await expect(page).toHaveURL(/\/portal$/)
  // code and state are stripped from the address bar
  expect(page.url()).not.toMatch(/[?&](code|state)=/)

  // CI-C3 at the browser: no token anywhere, no key outside the allowlist.
  const dump = await storageDump(page)
  expect(JSON.stringify(dump)).not.toMatch(JWT)
  for (const [key] of [...dump.local, ...dump.session]) expect(ALLOWED_STORAGE_KEYS).toContain(key)
  expect(dump.dbs).toEqual([])
  expect(dump.session.find(([k]) => k === "nava.oidc.pending")).toBeUndefined() // single use, gone after the redirect

  // Accessible, with the spinner as the one allowed infinite animation.
  await page.emulateMedia({ reducedMotion: "reduce" })
  await settled(page, [SPINNER_ANIMATION])
  const { violations } = await new AxeBuilder({ page }).analyze()
  expect(violations.filter((v) => v.impact === "serious" || v.impact === "critical").map((v) => v.id)).toEqual([])

  // Reload: tokens are gone from memory, so the console goes to Keycloak and back with no prompt.
  await page.reload()
  await expect(page.getByTestId("account-menu")).toBeVisible()
  await expect(page.locator("#username")).toHaveCount(0)
  await expect(page).toHaveURL(/\/portal$/) // the deep link survived

  // Sign out: Keycloak's session ends, so the next visit asks for credentials again.
  await page.getByRole("button", { name: /account menu/ }).click()
  await page.getByRole("menuitem", { name: "Sign out" }).click()
  await expect(page.locator("#username")).toBeVisible()
  await page.goto("/")
  await expect(page.locator("#username")).toBeVisible()
  await expect(page.getByTestId("account-menu")).toHaveCount(0)

  expect(await w.csp()).toEqual([])
  expect(w.problems).toEqual([])
})

test("signing out in one tab signs out the other", async ({ page, context }) => {
  await signIn(page)
  const other = await context.newPage()
  await other.goto("/")
  await expect(other.getByTestId("account-menu")).toBeVisible() // SSO session: no prompt in the second tab

  await page.getByRole("button", { name: /account menu/ }).click()
  await page.getByRole("menuitem", { name: "Sign out" }).click()
  await expect(page.locator("#username")).toBeVisible()

  await expect(other.getByTestId("state-signed-out")).toBeVisible()
  await expect(other.getByTestId("account-menu")).toHaveCount(0)
})

test("an unknown path shows the reference 404 inside the signed-in shell", async ({ page }) => {
  await signIn(page)
  await page.goto("/no/such/page")
  await expect(page.getByTestId("state-not-found")).toBeVisible()
})
