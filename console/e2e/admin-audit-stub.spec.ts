// TICK-1388 (S49): the audit log and the export on the built console against the stub, in Chromium, Firefox and WebKit:
// open the log, expand an entry, export 31 days (a file arrives, non-empty), a 32-day range is refused, a second export
// while one runs says "already running", and no request ever carries the token in its URL (the HAR check, besides the
// guard's CI-C1 contract check). Axe at every state.
import { readFileSync } from "node:fs"
import { fileURLToPath } from "node:url"

import type { Page } from "@playwright/test"

import { auditApi } from "./admin/audit-api.ts"
import { ADMINS } from "./admin/api.ts"
import { expect, test } from "./guards/fixture.ts"
import { startStub, TENANTS, type Stub } from "./stub-server.ts"

const dist = fileURLToPath(new URL("../dist", import.meta.url))
const GROUP = "11111111-1111-4111-8111-111111111111"

/** Focus a date input by its accessible name, select all and type. Firefox on Windows crashed on getByLabel() and fill() in this dialog after an axe run (a local browser fault, not the console). */
async function typeInto(page: Page, label: string, text: string) {
  await page.getByRole("textbox", { name: label }).focus()
  await page.keyboard.press("Control+A")
  await page.keyboard.type(text)
}

let stub: Stub | undefined
test.afterEach(() => void stub?.server.close())

test("S49 audit (stub): open, expand, export 31 days, refuse 32, already running; no token in a URL", async ({ guard }) => {
  test.slow()
  const api = auditApi()
  stub = await startStub({ dist, api: api.api, me: { groups: [GROUP], group_paths: [{ id: GROUP, path: "service-desk" }, { id: ADMINS, path: "admins" }] } })
  guard.setOrigins(stub.url, `${stub.url}/realms/nava`)
  guard.forbid(TENANTS.acme.tenant_display_name)
  const { page } = guard
  // Every request URL and every bearer value the browser used, to compare at the end.
  const urls: string[] = []
  const bearers = new Set<string>()
  page.on("request", (r) => {
    urls.push(r.url())
    const a = r.headers().authorization
    if (a?.startsWith("Bearer ")) bearers.add(a.slice(7))
  })

  await page.goto(stub.url + "/admin/audit")
  // TICK-1621: the table scrolls inside its own box; the page never scrolls sideways.
  await expect(page.getByTestId("audit-table")).toBeVisible({ timeout: 15_000 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
  // ... and at 1280px all six columns are in view (the design wraps the date and the actor).
  await page.setViewportSize({ width: 1280, height: 800 })
  expect(await page.getByTestId("audit-table").evaluate((el) => el.parentElement!.scrollWidth - el.parentElement!.clientWidth), "audit table").toBeLessThanOrEqual(0)
  await expect(page.getByRole("heading", { name: "Audit log" })).toBeVisible({ timeout: 15_000 })
  await expect(page.getByTestId("audit-table")).toContainText("record.update")
  await guard.a11y(page, "audit log")
  // A sequence number typed key by key stays as typed, with the focus in the box.
  const seq = page.getByLabel("After seq #")
  await seq.focus()
  await page.keyboard.type("10480")
  await expect(seq).toHaveValue("10480")
  await expect(seq).toBeFocused()
  await page.keyboard.press("Control+A")
  await page.keyboard.press("Backspace")
  await expect(seq).toHaveValue("")
  await expect(page.getByTestId("audit-table")).toContainText("record.update")

  await page.getByRole("button", { name: "Load more" }).click()
  await expect(page.getByTestId("audit-table")).toContainText("config.publish")
  await page.getByRole("button", { name: "Entry #2" }).click()
  await expect(page.getByTestId("audit-diff")).toContainText("hidden")
  await expect(page.getByTestId("audit-redacted")).toBeVisible()
  await guard.a11y(page, "audit entry expanded")

  await page.getByRole("button", { name: "Export", exact: true }).click()
  await expect(page.getByRole("dialog")).toBeVisible()
  await page.waitForTimeout(800) // let the open animation end before axe walks the page
  await guard.a11y(page, "export dialog open")
  await typeInto(page, "From", "2026-11-01")
  await typeInto(page, "To", "2026-12-02")
  await expect(page.getByTestId("export-range-error")).toContainText("at most 31 days")
  await expect(page.getByRole("button", { name: "Download export" })).toBeDisabled()
  expect(api.ctl.exports).toHaveLength(0)
  await guard.a11y(page, "export refused (32 days)")

  await typeInto(page, "To", "2026-12-01")
  const download = page.waitForEvent("download")
  await page.getByRole("button", { name: "Download export" }).click()
  const file = await download
  expect(file.suggestedFilename()).toBe("audit-2026-11-01_2026-12-01.jsonl")
  const path = await file.path()
  expect(readFileSync(path).byteLength).toBeGreaterThan(0)
  await expect(page.getByTestId("export-done")).toBeVisible()
  expect(api.ctl.exports).toHaveLength(1)
  expect(api.ctl.exports[0]!.authorization).toMatch(/^Bearer /)
  expect(api.ctl.exports[0]!.query.get("from")).toBe("2026-11-01T00:00:00Z")
  await guard.a11y(page, "export done")

  api.ctl.running = true
  await page.getByRole("button", { name: "Download export" }).click()
  await expect(page.getByTestId("export-running")).toContainText("already running")
  await guard.a11y(page, "export already running")

  // The HAR check: a token is never in a URL (query, path or fragment), and the export is an API call, not a link.
  expect(bearers.size).toBeGreaterThan(0)
  for (const u of urls) {
    for (const b of bearers) expect(u, "a bearer token in a URL").not.toContain(b)
    expect(u, "a token parameter").not.toMatch(/[?&#](access_)?token=/i)
  }
  const exportUrls = urls.filter((u) => new URL(u).pathname === "/api/v1/audit/entries:export")
  expect(exportUrls.length).toBe(2)
  await guard.storage(page, "S49 audit")
})
