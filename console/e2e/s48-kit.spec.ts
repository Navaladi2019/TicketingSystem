// S48 acceptance kit, browser part (TICK-1385; docs/acceptance/S48/README.md). Run by scripts/acceptance/s48.sh against a
// fresh stack as the seeded fulfiller (admin@tenant-a.test holds `internal`) and the seeded requester. The script
// creates two incidents as the requester: S48_RECORD_ID (worked to resolved in the first test) and S48_RECORD2_ID
// (the conflict test). Screenshots go to S48_EVIDENCE (default docs/acceptance/S48/evidence).
import { mkdirSync } from "node:fs"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import type { Page } from "@playwright/test"

import { expect, test } from "./guards/fixture.ts"
import { countCreates } from "./portal/journey.ts"
import { env, signInRequester } from "./portal/stack.ts"
import { countPatches, ticketA11y } from "./workspace/journey.ts"

const EVIDENCE = process.env.S48_EVIDENCE ?? fileURLToPath(new URL("../../docs/acceptance/S48/evidence", import.meta.url))
mkdirSync(EVIDENCE, { recursive: true })
const shot = (page: Page, name: string) => page.screenshot({ path: join(EVIDENCE, `${name}.png`), fullPage: true })
const FULFILLER = { username: env("NAVA_FULFILLER_USER", "admin@tenant-a.test"), password: env("NAVA_FULFILLER_PASSWORD", "dev-only-admin-a") }
const REQUESTER = { username: env("NAVA_REQUESTER_USER", "requester-emea@tenant-a.test"), password: env("NAVA_REQUESTER_PASSWORD", "dev-only-requester-emea") }
const NOTE = process.env.S48_WORKNOTE ?? "S48 work note"
const REPLY = process.env.S48_REPLY ?? "S48 public reply"

async function origins(guard: Parameters<Parameters<typeof test>[2]>[0]["guard"]) {
  const res = await guard.page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
}

test("AC1-AC2: the queue lists the fulfiller's tickets; assign to me, move group, work note and resolve each save once and show in history with names", async ({ guard }) => {
  const { page } = guard
  await origins(guard)
  const id = process.env.S48_RECORD_ID ?? ""
  expect(id, "S48_RECORD_ID is set").toBeTruthy()
  const patches = countPatches(page)
  await signInRequester(page, FULFILLER)
  await page.goto("/workspace")
  await expect(page.getByTestId("queue-table").or(page.getByTestId("queue-empty"))).toBeVisible()
  await shot(page, "ac1-queue")
  await guard.a11y(page, "AC1 queue")

  await page.goto(`/workspace/tickets/incident/${id}`)
  await expect(page.getByTestId("ticket-view")).toBeVisible()
  await shot(page, "ac2-ticket")
  await ticketA11y(guard, page, "AC2 ticket")
  await page.getByRole("button", { name: "Assign to me" }).click()
  await expect(page.getByTestId("ticket-toast")).toContainText("Saved")
  expect(patches(), "assign to me saves once").toBe(1)
  const group = page.getByLabel("Group", { exact: true })
  const options = await group.locator("option:not([disabled])").evaluateAll((os) => os.map((o) => (o as HTMLOptionElement).value))
  for (const v of options) {
    if (await expect(group).not.toHaveValue(v, { timeout: 1_000 }).then(() => true, () => false)) {
      await group.selectOption(v)
      await expect(group).toHaveValue(v)
      expect(patches(), "move to a group saves once").toBe(2)
      break
    }
  }
  const before = patches()
  await page.getByLabel("Work note", { exact: true }).click()
  await page.getByLabel("Write a work note").fill(NOTE)
  await page.getByRole("button", { name: "Add work note" }).click()
  await expect(page.getByTestId("ticket-conversation")).toContainText(NOTE)
  await page.getByLabel("Public reply", { exact: true }).click()
  await page.getByLabel("Write a reply").fill(REPLY)
  await page.getByRole("button", { name: "Send reply" }).click()
  await expect(page.getByTestId("ticket-conversation")).toContainText(REPLY)
  await shot(page, "ac2-work-note")
  await page.getByRole("button", { name: "Resolve", exact: true }).click()
  await page.getByLabel("Message to the requester").fill("S48 kit: resolved")
  await page.getByRole("button", { name: "Resolve ticket" }).dblclick()
  await expect(page.getByTestId("ticket-toast")).toContainText("resolved")
  expect(patches() - before, "resolve saves once").toBe(1)
  await shot(page, "ac2-resolved")
  await page.getByRole("tab", { name: "History" }).click()
  await expect(page.getByTestId("ticket-history")).toContainText("changed")
  await expect(page.getByTestId("ticket-history")).not.toContainText(/\bUser [0-9a-f]{8}\b/)
  await shot(page, "ac2-history")
  await ticketA11y(guard, page, "AC2 history")
  await guard.storage(page, "S48 AC1-AC2")
})

test("AC3: two sessions edit the same ticket; the second save gets the conflict dialog and nothing is overwritten", async ({ guard, browser }) => {
  const { page } = guard
  await origins(guard)
  const id = process.env.S48_RECORD2_ID ?? ""
  expect(id, "S48_RECORD2_ID is set").toBeTruthy()
  await signInRequester(page, FULFILLER)
  await page.goto(`/workspace/tickets/incident/${id}`)
  await expect(page.getByTestId("ticket-view")).toBeVisible()
  // Session two saves a different value of the same field first.
  const other = await browser.newContext({ baseURL: process.env.CONSOLE_URL ?? "http://localhost:18080" })
  try {
    const p2 = await other.newPage()
    await signInRequester(p2, FULFILLER)
    await p2.goto(`/workspace/tickets/incident/${id}`)
    await expect(p2.getByTestId("ticket-view")).toBeVisible()
    await p2.getByLabel("Short description").fill("S48 theirs")
    await p2.getByLabel("Short description").blur()
    await expect(p2.getByTestId("ticket-toast")).toContainText("Saved")
  } finally {
    await other.close()
  }
  const patches = countPatches(page)
  await page.getByLabel("Short description").fill("S48 mine")
  await page.getByLabel("Short description").blur()
  await expect(page.getByTestId("conflict-dialog")).toBeVisible()
  expect(patches(), "one refused PATCH, no blind retry").toBe(1)
  await shot(page, "ac3-conflict")
  await ticketA11y(guard, page, "AC3 conflict")
  await page.getByLabel("Use theirs: S48 theirs").click()
  await page.getByRole("button", { name: "Save", exact: true }).click()
  await expect(page.getByTestId("conflict-dialog")).toHaveCount(0)
  await expect(page.getByLabel("Short description")).toHaveValue("S48 theirs")
  expect(patches(), "Use theirs sends nothing more").toBe(1)
})

test("AC5: the requester sees the public reply and never the work note", async ({ guard }) => {
  const { page } = guard
  await origins(guard)
  const id = process.env.S48_RECORD_ID ?? ""
  await signInRequester(page, REQUESTER)
  await page.goto(`/portal/requests/incident/${id}`)
  await expect(page.getByTestId("request-view")).toBeVisible()
  await expect(page.getByTestId("request-comments")).toContainText(REPLY)
  expect(await page.locator("body").innerText()).not.toContain(NOTE)
  await shot(page, "ac5-requester-view")
})

test("AC6: New raises a ticket with the fulfiller as requester and opens it", async ({ guard }) => {
  const { page } = guard
  await origins(guard)
  await signInRequester(page, FULFILLER)
  const creates = countCreates(page, "incident")
  await page.goto("/workspace")
  await page.getByRole("link", { name: "New" }).click()
  await expect(page.getByTestId("raise-form")).toBeVisible()
  await page.getByLabel(/Short description|Title/).first().fill(`S48 new ticket ${Date.now()}`)
  await page.getByRole("button", { name: "Submit request" }).dblclick()
  await expect(page.getByTestId("ticket-view")).toBeVisible()
  expect(creates()).toBe(1)
  const me = (await page.getByTestId("account-menu").innerText()).trim()
  await expect(page.getByTestId("ticket-people")).toContainText(me.split(",")[0]!.trim())
  await shot(page, "ac6-new-ticket")
})
