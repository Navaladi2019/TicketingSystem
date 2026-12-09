// S46 acceptance kit, browser part (TICK-1378; docs/acceptance/S46/README.md). Run by
// scripts/acceptance/s46.sh against a fresh stack after it seeded tenant A's display name and created
// one tenant A incident (S46_RECORD_ID). Screenshots go to S46_EVIDENCE (default
// docs/acceptance/S46/evidence). Every test runs through the guarded fixture, so the HAR contract,
// storage and axe guards hold on the real stack too.
import { mkdirSync } from "node:fs"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import type { Page } from "@playwright/test"

import { expect, test, type Guard } from "./guards/fixture.ts"
import { secondTabDropped } from "./guards/session.ts"

const EVIDENCE = process.env.S46_EVIDENCE ?? fileURLToPath(new URL("../../docs/acceptance/S46/evidence", import.meta.url))
const TENANT_A_NAME = process.env.S46_TENANT_A_NAME ?? "Acme Corp"
const env = (k: string, d: string) => process.env[k] ?? d
// The realm's dev-only users (docs/acceptance/guide/bruno/environments/local.bru).
const USERS = {
  fulfiller: { username: env("NAVA_ALICE_USER", "alice@tenant-a.test"), password: env("NAVA_ALICE_PASSWORD", "dev-only-alice") },
  requester: { username: env("NAVA_REQUESTER_USER", "requester-emea@tenant-a.test"), password: env("NAVA_REQUESTER_PASSWORD", "dev-only-requester-emea") },
  "tenant admin": { username: env("NAVA_ADMIN_A_USER", "admin@tenant-a.test"), password: env("NAVA_ADMIN_A_PASSWORD", "dev-only-admin-a") },
  "tenant B": { username: env("NAVA_BOB_USER", "bob@tenant-b.test"), password: env("NAVA_BOB_PASSWORD", "dev-only-bob") },
}
type Who = keyof typeof USERS

mkdirSync(EVIDENCE, { recursive: true })
const shot = (page: Page, name: string) => page.screenshot({ path: join(EVIDENCE, `${name}.png`), fullPage: true })

async function guarded(guard: Guard) {
  const res = await guard.page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
  guard.forbid(TENANT_A_NAME)
}

async function signIn(page: Page, who: Who) {
  const u = USERS[who]
  await page.goto("/")
  await page.locator("#username").fill(u.username)
  if (!(await page.locator("#password").isVisible())) await page.locator("#kc-login").click()
  await page.locator("#password").fill(u.password)
  await page.locator("#kc-login").click()
  await expect(page.getByTestId("account-menu")).toBeVisible()
}

async function signOut(page: Page) {
  await page.getByRole("button", { name: /account menu/ }).click()
  await page.getByRole("menuitem", { name: "Sign out" }).click()
  await expect(page.locator("#username")).toBeVisible()
}

test("AC1: each tenant A user sees their name and the tenant's display name, never an email; tenant B shows no tenant label", async ({ guard }) => {
  const { page } = guard
  await guarded(guard)
  for (const who of ["fulfiller", "requester", "tenant admin"] as const) {
    await page.goto("/") // Keycloak sign-in page: the console sent the browser there
    await expect(page.locator("#username")).toBeVisible()
    await signIn(page, who)
    await expect(page.getByTestId("tenant-name")).toContainText(TENANT_A_NAME)
    await page.getByRole("button", { name: /account menu/ }).click()
    const name = await page.getByTestId("user-name").innerText()
    expect(name, who).not.toContain("@")
    expect(name.trim(), who).not.toBe("")
    await shot(page, `ac1-${who.replace(" ", "-")}`)
    await guard.a11y(page, `AC1 ${who}: account menu open`)
    await page.keyboard.press("Escape")
    await guard.storage(page, `AC1 ${who}: signed in`)
    await signOut(page)
  }
  await signIn(page, "tenant B")
  await expect(page.getByTestId("tenant-name")).toHaveCount(0) // ADR-013-E1 E1-10: no name, no label
  const text = await page.locator("body").innerText()
  for (const leak of ["tenant-b", "@tenant-b.test", "00000000-0000-4000-8000-0000000000b1"]) expect(text).not.toContain(leak)
  await shot(page, "ac1-tenant-b-no-label")
})

test("AC2: reload and a second tab need no sign-in prompt while the Keycloak session lives", async ({ guard }) => {
  const { page, context } = guard
  await guarded(guard)
  await signIn(page, "fulfiller")
  await page.reload()
  await expect(page.getByTestId("account-menu")).toBeVisible()
  await expect(page.locator("#username")).toHaveCount(0)
  await guard.storage(page, "AC2 after reload")
  const other = await context.newPage()
  await guard.watch(other)
  await other.goto("/")
  await expect(other.getByTestId("account-menu")).toBeVisible()
  await expect(other.locator("#username")).toHaveCount(0)
  await shot(other, "ac2-second-tab-no-prompt")
})

test("AC3: signing out in one tab signs out the other; tenant A's record id is the reference 404 for tenant B", async ({ guard }) => {
  const { page, context } = guard
  await guarded(guard)
  await signIn(page, "fulfiller")
  const other = await context.newPage()
  await guard.watch(other)
  await other.goto("/")
  await expect(other.getByTestId("account-menu")).toBeVisible()
  await signOut(page)
  expect(await secondTabDropped(other)).toEqual([])
  await shot(other, "ac3-second-tab-signed-out")
  await guard.a11y(other, "AC3 signed out by another tab")
  await guard.storage(other, "AC3 second tab signed out")
  await other.close()

  const recordId = process.env.S46_RECORD_ID ?? "00000000-0000-4000-8000-00000000dead"
  await signIn(page, "tenant B")
  await page.goto(`/workspace/records/incident/${recordId}`)
  await expect(page.getByTestId("state-not-found")).toBeVisible()
  await shot(page, "ac3-tenant-b-reference-404")
  await guard.a11y(page, "AC3 reference 404")
})
