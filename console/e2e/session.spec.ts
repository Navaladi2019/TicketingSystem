// TICK-1377, TICK-1378: the console in a real browser against the real stack (nava-core serving the
// embedded console, Keycloak realm nava), as tenant A's seeded user, in Chromium, Firefox and WebKit.
// Every journey runs through the guarded fixture (e2e/guards/fixture.ts): the HAR contract (CI-C1),
// storage at each state (CI-C3), axe at each console state (CI-C7), CSP and page errors. The seed
// passwords are the realm's dev-only values (docs/acceptance/guide/bruno/environments/local.bru).
// Run by the console_e2e stack case: CONSOLE_URL=http://localhost:18080.
import type { Page } from "@playwright/test"

import { expect, test, type Guard } from "./guards/fixture.ts"
import { arrowTo, secondTabDropped, tabTo } from "./guards/session.ts"
import { openSignIn } from "./guards/stall.ts"
import { dumpStorage, pendingIn } from "./guards/storage.ts"

const ALICE = { username: process.env.NAVA_ALICE_USER ?? "alice@tenant-a.test", password: process.env.NAVA_ALICE_PASSWORD ?? "dev-only-alice" }

/** Reads the issuer from the console's runtime config, then points the guard at both origins. */
async function guarded(guard: Guard) {
  const res = await guard.page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
}

/** Forbids the tenant display name the header shows (ADR-013-E1: never in a URL or a log line). */
async function forbidTenantName(guard: Guard, page: Page) {
  if ((await page.getByTestId("tenant-name").count()) === 0) return
  const label = (await page.getByTestId("tenant-name").innerText()).split(" · ")[0]!.trim()
  if (label) guard.forbid(label)
}

async function signIn(page: Page) {
  await openSignIn(page, "/")
  await page.locator("#username").fill(ALICE.username)
  // Keycloak 26 with organizations enabled signs in identity-first: the username on one page, the
  // password on the next. A single-page form (both fields at once) is handled too.
  if (!(await page.locator("#password").isVisible())) await page.locator("#kc-login").click()
  await page.locator("#password").fill(ALICE.password)
  await page.locator("#kc-login").click()
  await expect(page.getByTestId("account-menu")).toBeVisible()
}

test("sign in, see the shell, reload with no prompt, sign out", async ({ guard }) => {
  const { page } = guard
  await guarded(guard)

  await signIn(page)
  await expect(page).toHaveURL(/\/portal$/)
  expect(page.url()).not.toMatch(/[?&](code|state)=/) // code and state are stripped from the address bar
  await forbidTenantName(guard, page)
  // The tenant label is the display name or nothing: never the org alias or an email (ADR-013-E1 E1-10).
  if ((await page.getByTestId("tenant-name").count()) > 0) await expect(page.getByTestId("tenant-name")).not.toContainText("@")
  expect(pendingIn(await dumpStorage(page))).toEqual([]) // single use, gone after the redirect
  await guard.storage(page, "signed in")
  await guard.a11y(page, "signed in: portal")
  await page.getByRole("button", { name: /account menu/ }).click()
  await guard.a11y(page, "account menu open")
  await page.keyboard.press("Escape")

  // Reload: tokens are gone from memory, so the console goes to Keycloak and back with no prompt.
  await page.reload()
  await expect(page.getByTestId("account-menu")).toBeVisible()
  await expect(page.locator("#username")).toHaveCount(0)
  await expect(page).toHaveURL(/\/portal$/) // the deep link survived
  await guard.storage(page, "after reload")

  // Sign out: Keycloak's session ends, so the next visit asks for credentials again.
  await page.getByRole("button", { name: /account menu/ }).click()
  await page.getByRole("menuitem", { name: "Sign out" }).click()
  await expect(page.locator("#username")).toBeVisible()
  await openSignIn(page, "/")
  await expect(page.locator("#username")).toBeVisible()
  await expect(page.getByTestId("account-menu")).toHaveCount(0)
})

test("signing out in one tab signs out the other", async ({ guard }) => {
  const { page, context } = guard
  await guarded(guard)
  await signIn(page)
  await forbidTenantName(guard, page)
  const other = await context.newPage()
  await guard.watch(other)
  await openSignIn(other, "/")
  await expect(other.getByTestId("account-menu")).toBeVisible() // SSO session: no prompt in the second tab

  await page.getByRole("button", { name: /account menu/ }).click()
  await page.getByRole("menuitem", { name: "Sign out" }).click()
  await expect(page.locator("#username")).toBeVisible()

  expect(await secondTabDropped(other)).toEqual([])
  await guard.storage(other, "second tab after the first signed out")
  await guard.a11y(other, "signed out by another tab")
})

test("an unknown path shows the reference 404 inside the signed-in shell", async ({ guard }) => {
  const { page } = guard
  await guarded(guard)
  await signIn(page)
  await forbidTenantName(guard, page)
  await openSignIn(page, "/no/such/page")
  await expect(page.getByTestId("state-not-found")).toBeVisible()
  await guard.a11y(page, "reference 404")
})

test("keyboard only: sign in with the Keycloak form, then move between areas", async ({ guard }) => {
  const { page } = guard
  await guarded(guard)
  await openSignIn(page, "/")
  await expect(page.locator("#username")).toBeVisible()
  await page.locator("#username").focus() // Keycloak autofocuses it; this only makes the start deterministic
  await page.keyboard.type(ALICE.username)
  await page.keyboard.press("Enter")
  await expect(page.locator("#password")).toBeVisible()
  await expect(page.locator("#password")).toBeFocused()
  await page.keyboard.type(ALICE.password)
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("account-menu")).toBeVisible()
  await forbidTenantName(guard, page)

  await tabTo(page, (el) => el.testid === "account-menu")
  await page.keyboard.press("Enter")
  await expect(page.getByRole("menu")).toBeVisible()
  const here = new URL(page.url()).pathname
  const items = await page.getByRole("menuitem").evaluateAll((els) => els.map((e) => ({ text: (e as HTMLElement).innerText.trim(), href: e.getAttribute("href") })))
  const target = items.find((i) => i.href && i.href !== here)
  if (target) {
    await arrowTo(page, target.text)
    await page.keyboard.press("Enter")
    await expect(page).toHaveURL(new RegExp(`${target.href}$`))
    await guard.a11y(page, `${target.text}, reached by keyboard`)
  } else {
    test.info().annotations.push({ type: "note", description: "the seeded user has one area: no area to move to" })
    await page.keyboard.press("Escape")
  }
})
