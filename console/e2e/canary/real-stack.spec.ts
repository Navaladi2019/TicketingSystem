// CI-C5 on the real stack (TICK-1470, TICK-1389, ADR-013 D5): every registered screen, against the canary type seeded
// through the public API (real-stack.ts), signed in through Keycloak. The portal screens are walked as the seeded
// requester; the workspace and admin screens as tenant A's admin, whom the mask hides the field from too. Run by the
// console_e2e stack case in Chromium, Firefox and WebKit (projects canary-stack-* for the green walk, canary-stack-red-*
// for the red path, which wait for every green walk: playwright.config.ts), each engine on its own type.
// internal/tenancy/isolation registers these titles as Browser paths.
import { expect, test, type Browser, type Page } from "@playwright/test"

import { env, signInRequester } from "../portal/stack.ts"
import { seedCanary, registeredScreens, walk, type Canary } from "./harness.ts"
import { realCanaryStack, realType, type RealCanaryStack } from "./real-stack.ts"
import "./screens.ts"

const ADMIN = { username: env("NAVA_ADMIN_USER", "admin@tenant-a.test"), password: env("NAVA_ADMIN_PASSWORD", "dev-only-admin-a") }

/** Who walks a screen: the requester has no workspace, so the portal is theirs; the admin holds `internal` and the admin area. */
const portal = () => registeredScreens().filter((s) => s.name.startsWith("portal:"))
// The "approvals:" screens (S55) need a filed request, which only the stub stack has (README.md).
// The "categories:" screens (S60) need a type with categories, which only the stub stack seeds (README.md).
const staff = () => registeredScreens().filter((s) => !s.name.startsWith("portal:") && !s.name.startsWith("categories:") && !s.name.startsWith("approvals:"))

let stack: RealCanaryStack

/** The walk as both users, each in its own browser context (its own session). */
async function walkAll(browser: Browser, page: Page, c: Canary): Promise<string[]> {
  await signInRequester(page)
  const out = await walk(page, c, portal())
  const ctx = await browser.newContext()
  try {
    const admin = await ctx.newPage()
    await signInRequester(admin, ADMIN)
    out.push(...(await walk(admin, c, staff())))
  } finally {
    await ctx.close()
  }
  return out
}

// The mask goes back after every test, so a red test that timed out cannot leave it off (TICK-1470 review).
test.afterEach(async () => {
  await stack?.putMask()
})

test("CI-C5 canary (real stack): the walk of every screen, as the requester and the masked admin, is green", async ({ browser, page, browserName }) => {
  test.setTimeout(300_000)
  stack = realCanaryStack()
  const c = await seedCanary(stack, realType(browserName))
  expect(portal().map((s) => s.name)).toEqual(["portal: my requests (S47)", "portal: raise a request (S47)", "portal: request view (S47)"])
  expect(staff().length).toBeGreaterThanOrEqual(6)
  expect(await walkAll(browser, page, c)).toEqual([])
})

test("CI-C5 canary red path (real stack): removing the mask through the access API turns the walk red", async ({ browser, page, browserName }) => {
  test.setTimeout(300_000)
  stack = realCanaryStack()
  const c = await seedCanary(stack, realType(browserName))
  await stack.removeMask()
  const violations = await walkAll(browser, page, c)
  expect(violations.some((v) => v.includes("CANARY-M") && v.includes("response body"))).toBe(true)
  expect(violations.some((v) => v.includes("key secret") && v.includes("record response"))).toBe(true)
  // Each user's half turns red on its own, and the export body is read.
  expect(violations.some((v) => v.includes("screen portal:") && v.includes("CANARY-M"))).toBe(true)
  expect(violations.some((v) => v.includes("screen workspace:") && v.includes("CANARY-M"))).toBe(true)
  expect(violations.some((v) => v.includes("screen admin: audit log and export (S49)") && v.includes("CANARY-M in the download"))).toBe(true)
})
