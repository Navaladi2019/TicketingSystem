// S47 acceptance kit, browser part (TICK-1382; docs/acceptance/S47/README.md). Run by scripts/acceptance/s47.sh
// against a fresh stack as the seeded requester. S47_WORKNOTE is a work note the script added to the
// requester's incident as a fulfiller (S47_RECORD_ID): it must never be on the page. Screenshots go to
// S47_EVIDENCE (default docs/acceptance/S47/evidence).
import { mkdirSync } from "node:fs"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import type { Page } from "@playwright/test"

import { expect, test } from "./guards/fixture.ts"
import { countCreates } from "./portal/journey.ts"
import { signInRequester } from "./portal/stack.ts"

const EVIDENCE = process.env.S47_EVIDENCE ?? fileURLToPath(new URL("../../docs/acceptance/S47/evidence", import.meta.url))
mkdirSync(EVIDENCE, { recursive: true })
const shot = (page: Page, name: string) => page.screenshot({ path: join(EVIDENCE, `${name}.png`), fullPage: true })

test("AC1-AC3: the requester raises an incident, sees it listed, and reads public comments and named history only", async ({ guard }) => {
  const { page } = guard
  const res = await page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
  await signInRequester(page)

  // AC1: the picker offers what the requester may create, and the form is the published schema.
  await page.goto("/portal/raise")
  // A full page load signs in again (the session is in memory): allInnerTexts() does not wait, so wait for the picker.
  await expect(page.getByTestId("raise-picker").getByRole("link").first()).toBeVisible()
  const offered = await page.getByTestId("raise-picker").getByRole("link").allInnerTexts()
  expect(offered.length, "at least one type").toBeGreaterThan(0)
  // S47_RAISABLE: the names of the entity types the API says the requester holds `create` on (s47.sh).
  expect(offered.map((t) => t.trim()).sort()).toEqual(JSON.parse(process.env.S47_RAISABLE ?? "null") ?? [])
  await shot(page, "ac1-picker")
  await guard.a11y(page, "AC1 picker")
  await page.getByRole("link", { name: "Incident" }).click()
  await expect(page.getByTestId("raise-form")).toBeVisible()
  await shot(page, "ac1-form")
  await guard.a11y(page, "AC1 form")

  // AC2: a missing required field shows its error; a double click creates one record.
  const creates = countCreates(page, "incident")
  await page.getByRole("button", { name: "Submit request" }).click()
  await expect(page.getByText("This field is required.").first()).toBeVisible()
  await shot(page, "ac2-validation")
  await guard.a11y(page, "AC2 validation")
  await page.getByLabel(/Title|Short description/).first().fill(`S47 kit ${Date.now()}`)
  await page.getByRole("button", { name: "Submit request" }).dblclick()
  await expect(page.getByTestId("request-view")).toBeVisible()
  expect(creates()).toBe(1)
  const number = (await page.getByTestId("request-view").getByRole("heading", { level: 1 }).innerText()).trim()
  await shot(page, "ac2-created")

  // AC3: listed; public comments only; history with names.
  await page.getByTestId("request-view").getByRole("link", { name: "My requests" }).click()
  await expect(page.getByTestId("my-requests")).toContainText(number)
  await shot(page, "ac3-my-requests")
  const recordId = process.env.S47_RECORD_ID
  if (recordId) {
    await page.goto(`/portal/requests/incident/${recordId}`)
    await expect(page.getByTestId("request-view")).toBeVisible()
    await expect(page.getByTestId("request-comments")).toContainText(process.env.S47_PUBLIC_COMMENT ?? "S47 public reply")
    await expect(page.getByTestId("request-history")).not.toContainText("User 0")
    expect(await page.locator("body").innerText()).not.toContain(process.env.S47_WORKNOTE ?? "S47 work note")
    await shot(page, "ac3-request-public-only")
    await guard.a11y(page, "AC3 request view")
  }
  await guard.storage(page, "S47 AC1-AC3")
})

test("AC6: after the requester picks Europe/Berlin, portal times read in it and name it", async ({ guard }) => {
  const { page } = guard
  const res = await page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
  await signInRequester(page)
  await page.getByTestId("account-menu").click()
  await page.getByRole("menuitem", { name: "Time zone" }).click()
  await page.getByLabel("Time zone", { exact: true }).selectOption("Europe/Berlin")
  await page.getByRole("button", { name: "Save" }).click()
  await expect(page.getByRole("dialog")).toHaveCount(0)
  await page.goto("/portal")
  await expect(page.getByTestId("my-requests").locator("time").first()).toContainText("Europe/Berlin")
  await shot(page, "ac6-my-requests-berlin")
  await guard.a11y(page, "AC6 my requests in Europe/Berlin")
  // leave the requester as found
  await page.getByTestId("account-menu").click()
  await page.getByRole("menuitem", { name: "Time zone" }).click()
  await page.getByLabel("Time zone", { exact: true }).selectOption({ index: 0 })
  await page.getByRole("button", { name: "Save" }).click()
  await expect(page.getByRole("dialog")).toHaveCount(0)
})

test("isolation: tenant B's bob sees the not-found page at the requester's incident, and only their own in My requests", async ({ guard }) => {
  const { page } = guard
  const res = await page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
  const id = process.env.S47_RECORD_ID ?? ""
  const own = process.env.S47_B_RECORD_ID ?? ""
  expect(id && own, "S47_RECORD_ID and S47_B_RECORD_ID are set").toBeTruthy()
  await signInRequester(page, { username: "bob@tenant-b.test", password: "dev-only-bob" })

  await page.goto("/portal")
  await expect(page.getByTestId("my-requests")).toContainText(process.env.S47_B_TITLE ?? "")
  await expect(page.getByTestId("my-requests")).not.toContainText(process.env.S47_RECORD_TITLE ?? "S47 kit")
  await shot(page, "iso-b-my-requests")
  // Control: the same URL shape opens bob's own incident.
  await page.goto(`/portal/requests/incident/${own}`)
  await expect(page.getByTestId("request-view")).toBeVisible()

  const answered = page.waitForResponse((r) => new URL(r.url()).pathname === `/api/v1/records/incident/${id}`)
  await page.goto(`/portal/requests/incident/${id}`)
  expect((await answered).status()).toBe(404)
  await expect(page.getByTestId("state-not-found")).toBeVisible()
  await expect(page.getByTestId("request-view")).toHaveCount(0)
  await expect(page.getByLabel("Add a comment")).toHaveCount(0)
  expect(await page.locator("body").innerText()).not.toContain(process.env.S47_RECORD_TITLE ?? "S47 kit")
  await shot(page, "iso-b-not-found")
})
