// TICK-1378 (PLAN-014 P14-06): the console's cross-cutting browser guards, in Chromium, Firefox and
// WebKit, on the built console against the stub provider (no stack needed). Each journey runs through
// the guarded fixture: a HAR of the whole context checked against api/openapi.bundled.yaml (CI-C1),
// storage scanned at every state (CI-C3), axe at every state (CI-C7), CSP and page errors.
// guards-negative.spec.ts shows each guard turning red.
import { fileURLToPath } from "node:url"

import { expect, test, type Guard } from "./guards/fixture.ts"
import { arrowTo, secondTabDropped, tabTo } from "./guards/session.ts"
import { dumpStorage, pendingIn } from "./guards/storage.ts"
import { startStub, TENANTS, type Stub } from "./stub-server.ts"

const dist = fileURLToPath(new URL("../dist", import.meta.url))
const AUTHORIZE = "**/realms/nava/protocol/openid-connect/auth**"

// Holds the browser at the provider's authorize page instead of signing in. The stub's issuer is on the
// console's origin, so the held page reads the same sessionStorage the console wrote the PKCE record to.
const holdAtProvider = (r: import("@playwright/test").Route) =>
  r.fulfill({ status: 200, contentType: "text/html", body: "<!doctype html><title>provider</title><p>held</p>" })

let stub: Stub | undefined
test.afterEach(() => void stub?.server.close())

async function begin(guard: Guard, opts: Parameters<typeof startStub>[0] = { dist }) {
  stub = await startStub(opts)
  guard.setOrigins(stub.url, `${stub.url}/realms/nava`)
  guard.forbid(TENANTS.acme.tenant_display_name, TENANTS.globex.tenant_display_name)
  return stub
}

async function openMenu(page: import("@playwright/test").Page) {
  await page.getByRole("button", { name: /account menu/ }).click()
}

test("sign-in, refresh, tenant switch, sign-out: HAR contract, storage and axe at every state", async ({ guard }) => {
  test.slow() // the longest journey: two sign-ins, a switch and a sign-out, with axe at each state
  const s = await begin(guard, { dist, expiresIn: 30 }) // under 60 s left: every getToken() refreshes
  const { page } = guard

  // Redirecting to the provider: the PKCE record exists, only in sessionStorage, exactly {state, verifier, nonce, expires}.
  await page.route(AUTHORIZE, holdAtProvider)
  await page.goto(s.url + "/portal")
  await page.waitForURL(/openid-connect\/auth/)
  expect(pendingIn(await dumpStorage(page))).toEqual(["sessionStorage"])
  await guard.storage(page, "redirecting to the provider")
  await page.unroute(AUTHORIZE)

  // Signed in.
  await page.goto(s.url + "/portal")
  await expect(page.getByTestId("tenant-name")).toContainText("Acme Corp")
  expect(page.url()).not.toMatch(/[?&](code|state)=/)
  expect(pendingIn(await dumpStorage(page))).toEqual([]) // used up by the redirect back
  await guard.storage(page, "signed in")
  await guard.a11y(page, "signed in: portal")
  await openMenu(page)
  await guard.a11y(page, "account menu open")
  await page.keyboard.press("Escape")

  // Refresh: rotated at least once, still nothing in storage.
  await expect.poll(() => s.stats.refreshes).toBeGreaterThanOrEqual(1)
  expect(s.stats.reusedRefreshTokens).toBe(0)
  await guard.storage(page, "after a token refresh")

  // Tenant switch (CI-C4): every call after it is fresh and carries only the new tenant's token.
  const acmeTokens = new Set(s.stats.calls.map((c) => c.token))
  const switchedAt = Date.now()
  await openMenu(page)
  await page.getByRole("menuitem", { name: "Switch tenant" }).click()
  await expect(page.getByTestId("tenant-name")).toContainText("Globex Ltd")
  await expect(page.getByTestId("tenant-name")).not.toContainText("Acme Corp")
  const afterSwitch = s.stats.calls.filter((c) => c.at >= switchedAt)
  expect(afterSwitch.map((c) => c.path)).toContain("/api/v1/me") // refetched, not served from the old cache
  expect(afterSwitch.filter((c) => acmeTokens.has(c.token) || c.tenant !== "globex")).toEqual([])
  await guard.storage(page, "after tenant switch")
  await guard.a11y(page, "after tenant switch")

  // The old tenant's record URL is the reference 404 inside the new tenant's shell.
  await page.goto(`${s.url}/workspace/records/tickets/${TENANTS.acme.tenant_id}`)
  await expect(page.getByTestId("state-not-found")).toBeVisible()
  await guard.a11y(page, "reference 404")

  // Sign out (CI-C4): the next calls carry a new token, never one from before.
  const before = new Set(s.stats.calls.map((c) => c.token))
  const signedOutAt = Date.now()
  await openMenu(page)
  await page.getByRole("menuitem", { name: "Sign out" }).click()
  await expect(page).toHaveURL(s.url + "/portal", { timeout: 15_000 }) // the stub's SSO session is alive: straight back in
  await expect(page.getByTestId("account-menu")).toBeVisible()
  await expect.poll(() => s.stats.calls.filter((c) => c.at >= signedOutAt).length).toBeGreaterThan(0)
  expect(s.stats.calls.filter((c) => c.at >= signedOutAt && before.has(c.token))).toEqual([])
  await guard.storage(page, "after sign-out")
})

test("a second tab drops its token when the first signs out (BroadcastChannel)", async ({ guard }) => {
  const s = await begin(guard)
  const { page, context } = guard
  await page.goto(s.url + "/")
  await expect(page.getByTestId("account-menu")).toBeVisible()
  const other = await context.newPage()
  await guard.watch(other)
  // Not "load": WebKit can leave it pending on a held subresource, and the next line waits for the shell anyway.
  await other.goto(s.url + "/", { waitUntil: "domcontentloaded" })
  await expect(other.getByTestId("account-menu")).toBeVisible()
  // The portal home loads its types and requests after /me: let both tabs finish, or those calls land after the sign-out time.
  await page.waitForLoadState("networkidle")
  await other.waitForLoadState("networkidle")
  const held = new Set(s.stats.calls.map((c) => c.token))

  await openMenu(page)
  await page.getByRole("menuitem", { name: "Sign out" }).click()
  expect(await secondTabDropped(other)).toEqual([])
  // From here both tabs have dropped their tokens. A background refetch that the tabs sent just before (opening the
  // menu moves focus, which refetches) reaches the stub after the click; it was legitimate, so it is not counted.
  const signedOutAt = Date.now()
  await guard.storage(other, "second tab after the first signed out")
  await guard.a11y(other, "signed out by another tab")
  // The first tab signs straight back in (stub SSO); the second never calls with what it held.
  await expect(page.getByTestId("account-menu")).toBeVisible()
  expect(s.stats.calls.filter((c) => c.at >= signedOutAt && held.has(c.token))).toEqual([])
})

test("a failed callback leaves no PKCE record: state mismatch and ?error=", async ({ guard }) => {
  const s = await begin(guard)
  const { page } = guard
  for (const [label, search] of [
    ["state mismatch", "?code=forged&state=not-ours.Lw"],
    ["provider error", "?error=access_denied"],
  ] as const) {
    await page.route(AUTHORIZE, holdAtProvider)
    await page.goto(s.url + "/")
    await page.waitForURL(/openid-connect\/auth/)
    expect(pendingIn(await dumpStorage(page))).toEqual(["sessionStorage"])
    await page.unroute(AUTHORIZE)
    await page.goto(s.url + "/" + search)
    await expect(page.getByTestId("state-sign-in-error")).toBeVisible()
    expect(pendingIn(await dumpStorage(page)), label).toEqual([])
    expect(page.url()).not.toMatch(/[?&](code|error)=/)
    await guard.storage(page, `failed callback: ${label}`)
    await guard.a11y(page, `sign-in error: ${label}`)
  }
  expect(s.stats.badVerifiers).toBe(0) // the forged code was never exchanged
})

test("keyboard only: sign in, reach the account menu, move between areas", async ({ guard }) => {
  const s = await begin(guard)
  const { page } = guard
  await page.goto(s.url + "/") // the stub signs in with no form; the stack spec types the Keycloak form
  await expect(page.getByTestId("account-menu")).toBeVisible()
  await tabTo(page, (el) => el.testid === "account-menu")
  await page.keyboard.press("Enter")
  await expect(page.getByRole("menu")).toBeVisible()
  await guard.a11y(page, "account menu opened by keyboard")
  await arrowTo(page, "Workspace")
  await page.keyboard.press("Enter")
  await expect(page).toHaveURL(/\/workspace$/)
  await expect(page.getByTestId("area-workspace")).toBeVisible()
  await guard.a11y(page, "workspace, reached by keyboard")
  await tabTo(page, (el) => el.testid === "account-menu")
  await page.keyboard.press("Enter")
  await arrowTo(page, "Portal")
  await page.keyboard.press("Enter")
  await expect(page).toHaveURL(/\/portal$/)
})

// Found by this suite (TICK-1378), fixed in the same PR: the menu items ran their action on onClick,
// which the menu primitive does not fire for Enter/Space; they use onSelect (pointer and keyboard).
for (const [item, done] of [
  ["Sign out", (s: Stub, before: number) => s.stats.authorizes > before],
  ["Switch tenant", (s: Stub, before: number) => s.stats.scopes.length > before],
] as const) {
  test(`keyboard only: Enter on "${item}" activates it`, async ({ guard }) => {
    const s = await begin(guard)
    const { page } = guard
    await page.goto(s.url + "/")
    await expect(page.getByTestId("account-menu")).toBeVisible()
    await tabTo(page, (el) => el.testid === "account-menu")
    await page.keyboard.press("Enter")
    await expect(page.getByRole("menu")).toBeVisible()
    await arrowTo(page, item)
    const before = item === "Sign out" ? s.stats.authorizes : s.stats.scopes.length
    await page.keyboard.press("Enter")
    await expect.poll(() => done(s, before), { timeout: 3_000 }).toBe(true)
  })
}
