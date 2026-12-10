// S58 acceptance kit, browser part (TICK-1450, ADR-013-A1; docs/acceptance/S58/README.md). Run by
// scripts/acceptance/s58.sh, which set tenant A's zone to Asia/Kolkata and left alice with no zone.
// No console screen shows a time until S47/S48, so this reads the zone in force from the dialog, which
// uses the same hook as every time on screen; the times themselves are covered by the component tests.
import { mkdirSync } from "node:fs"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import type { Page } from "@playwright/test"

import { expect, test, type Guard } from "./guards/fixture.ts"

const EVIDENCE = fileURLToPath(new URL("../../docs/acceptance/S58/evidence", import.meta.url))
const ALICE = { username: "alice@tenant-a.test", password: "dev-only-alice" }
const REQUESTER = { username: "requester-emea@tenant-a.test", password: "dev-only-requester-emea" }

mkdirSync(EVIDENCE, { recursive: true })
const shot = (page: Page, name: string) => page.screenshot({ path: join(EVIDENCE, `${name}.png`), fullPage: true })

async function origins(guard: Guard) {
  const res = await guard.page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
}

async function signIn(page: Page, u: typeof ALICE) {
  await page.goto("/")
  await page.locator("#username").fill(u.username)
  if (!(await page.locator("#password").isVisible())) await page.locator("#kc-login").click()
  await page.locator("#password").fill(u.password)
  await page.locator("#kc-login").click()
  await expect(page.getByTestId("account-menu")).toBeVisible()
}

/** Opens the dialog from the user menu, and checks the zone in force and the saved choice. */
async function openDialog(page: Page, zone: string, choice: string) {
  await page.getByTestId("account-menu").click()
  await page.getByRole("menuitem", { name: "Time zone" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog).toContainText(`Times are shown in ${zone}.`)
  await expect(dialog.getByLabel("Time zone", { exact: true })).toHaveValue(choice)
  await expect(dialog.getByRole("button", { name: "Save" })).toBeEnabled()
  return dialog
}

test("AC1-AC3: the tenant's zone by default, Europe/Berlin for one person only, and back", async ({ guard, browser, baseURL }) => {
  const { page } = guard
  await origins(guard)
  await signIn(page, ALICE)

  let dialog = await openDialog(page, "Asia/Kolkata", "")
  await shot(page, "ac1-tenant-default")
  await guard.a11y(page, "AC1 dialog open")
  await dialog.getByLabel("Time zone", { exact: true }).selectOption("Europe/Berlin")
  await dialog.getByRole("button", { name: "Save" }).click()
  await expect(page.getByRole("dialog")).toHaveCount(0)

  await page.reload()
  await expect(page.getByTestId("account-menu")).toBeVisible()
  dialog = await openDialog(page, "Europe/Berlin", "Europe/Berlin")
  await shot(page, "ac2-own-zone-after-reload")
  await guard.storage(page, "AC2 own zone set")

  // A colleague, signed in at the same time in their own browser session.
  const other = await browser.newContext({ baseURL })
  try {
    const theirs = await other.newPage()
    await signIn(theirs, REQUESTER)
    await openDialog(theirs, "Asia/Kolkata", "")
    await shot(theirs, "ac2-colleague-unchanged")
  } finally {
    await other.close()
  }

  await dialog.getByLabel("Time zone", { exact: true }).selectOption({ label: "Use tenant default: Asia/Kolkata" })
  await dialog.getByRole("button", { name: "Save" }).click()
  await expect(page.getByRole("dialog")).toHaveCount(0)
  await openDialog(page, "Asia/Kolkata", "")
  await shot(page, "ac3-back-to-tenant-default")
})
