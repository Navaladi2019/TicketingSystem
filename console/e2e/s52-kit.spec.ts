/* eslint-disable no-restricted-syntax -- tenant colour values are the data under test, not styling. */
// S52 acceptance kit, browser part (TICK-1412; docs/acceptance/S52/README.md): the story's four lines on a fresh
// stack. scripts/acceptance/s52.sh runs it; screenshots go to S52_EVIDENCE (default docs/acceptance/S52/evidence).
import { mkdirSync } from "node:fs"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import AxeBuilder from "@axe-core/playwright"
import type { Page } from "@playwright/test"

import { call, TENANT_B_USER, token, USERS } from "./category/seed.ts"
import { expect, test, type Guard } from "./guards/fixture.ts"
import { countPosts, incident, state } from "./portal/actions.ts"
import { env, signInRequester } from "./portal/stack.ts"

const EVIDENCE = process.env.S52_EVIDENCE ?? fileURLToPath(new URL("../../docs/acceptance/S52/evidence", import.meta.url))
mkdirSync(EVIDENCE, { recursive: true })
const shot = (page: Page, name: string) => page.screenshot({ path: join(EVIDENCE, `${name}.png`), fullPage: true })

const ALICE = { username: "alice@tenant-a.test", password: env("NAVA_ALICE_PASSWORD", "dev-only-alice") }
const ACCENT = "#0f766e"
const DARK_ACCENT = "#2dd4bf"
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
  await expect(page.locator("#username")).toBeVisible()
  await page.context().clearCookies()
}

/** Puts tenant A's theme back to unset, through the public API. */
async function resetTheme() {
  const admin = await token(USERS.fulfiller)
  const got = await call(admin, "GET", "/api/v1/tenant/settings/theme")
  const put = await call(admin, "PUT", "/api/v1/tenant/settings/theme", { light: {} }, { "if-match": got.etag ?? "" })
  expect(put.status, put.text).toBe(200)
}

test.describe.configure({ mode: "serial" })
test.beforeAll(resetTheme)
test.afterAll(resetTheme)

test("lines 1 and 2: the admin saves a brand; an unreadable accent names the pair and cannot be saved", async ({ guard }) => {
  test.slow()
  const { page } = guard
  await signIn(guard, USERS.fulfiller)
  await page.goto("/admin/theme")
  const accent = page.getByRole("textbox", { name: "color-accent", exact: true })
  await accent.fill(ACCENT)
  await shot(page, "line1-preview")
  await guard.a11y(page, "theme preview")
  await page.getByRole("tab", { name: "Dark" }).click()
  await accent.fill(DARK_ACCENT)
  await page.getByRole("button", { name: "Save theme" }).click()
  await expect(page.getByRole("link", { name: "Open portal →" })).toBeVisible()
  await shot(page, "line1-saved")

  await page.getByRole("tab", { name: "Light" }).click()
  await accent.fill("#ffd400")
  await expect(page.locator("body")).toContainText("on-accent/accent")
  await expect(page.locator("body")).toContainText("1.43:1")
  await expect(page.getByRole("button", { name: "Save theme" })).toBeDisabled()
  await shot(page, "line2-contrast")
  // The preview paints what was typed, so here it is unreadable on purpose (it is aria-hidden, and Save is off).
  // Axe checks everything else on the screen.
  const axe = await new AxeBuilder({ page }).exclude("[data-theme-preview]").analyze()
  expect(axe.violations.filter((v) => v.impact === "serious" || v.impact === "critical").map((v) => v.id)).toEqual([])
})

test("line 3: Alice's portal carries the brand, light and dark; sign-in and tenant B keep the standard look", async ({ guard }) => {
  test.slow()
  const { page } = guard
  await page.emulateMedia({ colorScheme: "light" })
  await signIn(guard, ALICE)
  await expect.poll(() => rootAccent(page)).toBe(ACCENT)
  await shot(page, "line3-alice-light")
  await page.emulateMedia({ colorScheme: "dark" })
  await expect.poll(() => rootAccent(page)).toBe(DARK_ACCENT)
  await shot(page, "line3-alice-dark")
  await page.emulateMedia({ colorScheme: "light" })

  await signOut(page)
  expect(await rootAccent(page)).not.toBe(ACCENT)
  await shot(page, "line3-sign-in")

  await signInRequester(page, TENANT_B_USER)
  await page.waitForLoadState("networkidle")
  expect(await rootAccent(page)).toBe(DEFAULT_ACCENT)
  await shot(page, "line3-bob")
})

test("line 4: Alice reopens and cancels; only the listed buttons show; a changed request is reloaded", async ({ guard }) => {
  test.slow()
  const { page } = guard
  const resolved = await incident(`S52 resolved ${Date.now()}`, ["in_progress", "resolved"], ALICE)
  const fresh = await incident(`S52 new ${Date.now()}`, [], ALICE)
  await signIn(guard, ALICE)
  const actions = page.getByTestId("request-actions").getByRole("button")
  const view = page.getByTestId("request-view")

  await page.goto(`/portal/requests/incident/${resolved}`)
  await expect(actions).toHaveText(["Reopen"])
  await shot(page, "line4-resolved")
  await page.getByRole("button", { name: "Reopen" }).click()
  await page.getByLabel("Comment (optional)").fill("Still broken")
  await shot(page, "line4-reopen-dialog")
  await page.getByRole("dialog").getByRole("button", { name: "Reopen" }).click()
  await expect(view).toContainText("State: in_progress")
  await expect(page.getByTestId("request-comments")).toContainText("Still broken")
  await expect(actions).toHaveText(["Cancel request"])
  await shot(page, "line4-reopened")
  expect(await state(resolved)).toBe("in_progress")

  await page.goto(`/portal/requests/incident/${fresh}`)
  await expect(actions).toHaveText(["Cancel request"])
  await page.getByRole("button", { name: "Cancel request" }).click()
  await shot(page, "line4-cancel-dialog")
  const posts = countPosts(page, fresh)
  await page.getByRole("button", { name: "Keep request" }).click()
  expect(posts()).toBe(0)

  // Changed in the meantime: the support team takes it while Alice's dialog is open.
  await page.getByRole("button", { name: "Cancel request" }).click()
  const admin = await token(USERS.fulfiller)
  const got = await call(admin, "GET", `/api/v1/records/incident/${fresh}`)
  const { version } = got.body as { version: number }
  const moved = await call(admin, "POST", `/api/v1/records/incident/${fresh}/transitions`, { to: "in_progress" }, { "if-match": `W/"${version}"` })
  expect(moved.status, moved.text).toBe(200)
  await page.getByRole("dialog").getByRole("button", { name: "Cancel request" }).click()
  await expect(page.getByRole("alert")).toContainText("This request changed since you opened it.")
  await expect(view).toContainText("State: in_progress")
  await shot(page, "line4-changed")
  await guard.a11y(page, "action refused")

  await page.getByRole("button", { name: "Cancel request" }).click()
  await page.getByRole("dialog").getByRole("button", { name: "Cancel request" }).click()
  await expect(view).toContainText("State: cancelled")
  await expect(page.getByTestId("request-actions")).toHaveCount(0)
  await shot(page, "line4-cancelled")
  expect(await state(fresh)).toBe("cancelled")

  await signOut(page)
  await signInRequester(page, TENANT_B_USER)
  await page.waitForLoadState("networkidle")
  await page.goto(`/portal/requests/incident/${resolved}`)
  await expect(page.getByTestId("state-not-found")).toBeVisible()
  await expect(page.getByTestId("request-actions")).toHaveCount(0)
  await shot(page, "line4-bob-not-found")
})
