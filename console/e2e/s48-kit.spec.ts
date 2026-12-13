// S48 acceptance kit, browser part (TICK-1385, TICK-1371; docs/acceptance/S48/README.md). Run by scripts/acceptance/s48.sh
// against a fresh stack as the seeded fulfiller (admin@tenant-a.test holds `internal`) and the seeded requester, and
// for the @policy tests as alice@tenant-a.test under the access policy the script publishes. The script creates the
// incidents and passes their ids in S48_*. Screenshots go to S48_EVIDENCE (default docs/acceptance/S48/evidence).
import { mkdirSync } from "node:fs"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import type { Page, Response } from "@playwright/test"

import { expect, test } from "./guards/fixture.ts"
import { countCreates } from "./portal/journey.ts"
import { env, signInRequester } from "./portal/stack.ts"
import { countPatches, ticketA11y } from "./workspace/journey.ts"

const EVIDENCE = process.env.S48_EVIDENCE ?? fileURLToPath(new URL("../../docs/acceptance/S48/evidence", import.meta.url))
mkdirSync(EVIDENCE, { recursive: true })
const shot = (page: Page, name: string) => page.screenshot({ path: join(EVIDENCE, `${name}.png`), fullPage: true })
const FULFILLER = { username: env("NAVA_FULFILLER_USER", "admin@tenant-a.test"), password: env("NAVA_FULFILLER_PASSWORD", "dev-only-admin-a") }
const REQUESTER = { username: env("NAVA_REQUESTER_USER", "requester-emea@tenant-a.test"), password: env("NAVA_REQUESTER_PASSWORD", "dev-only-requester-emea") }
/** How long a new ticket may take to be routed and listed: the workflow takes seconds, the queue refetches every 30 s. */
const ROUTING = 60_000
const NOTE = process.env.S48_WORKNOTE ?? "S48 work note"
const REPLY = process.env.S48_REPLY ?? "S48 public reply"

/** The number of comments the browser posted. */
function countComments(page: Page): () => number {
  let n = 0
  page.on("request", (r) => {
    if (r.method() === "POST" && new URL(r.url()).pathname.endsWith("/comments")) n++
  })
  return () => n
}

async function origins(guard: Parameters<Parameters<typeof test>[2]>[0]["guard"]) {
  const res = await guard.page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
}

/** The ticket numbers in the queue, top to bottom. */
const rows = (page: Page) => page.getByTestId("queue-table").getByRole("link", { name: /^Open / }).allInnerTexts()

test("AC1 queue: pages forward and back, every ticket once, and the count is the API's", async ({ guard }) => {
  const { page } = guard
  await origins(guard)
  const total = Number(process.env.S48_QUEUE_TOTAL)
  expect(total, "S48_QUEUE_TOTAL is an exact count over one page").toBeGreaterThan(25)
  await signInRequester(page, FULFILLER)
  await page.goto("/workspace")
  await expect(page.getByTestId("queue-table")).toBeVisible()
  await expect(page.getByTestId("queue-table")).toContainText(`${total} tickets`)
  await expect(page.getByTestId("queue-table")).toHaveAttribute("data-total-state", "exact")
  const first = await rows(page)
  expect(first.length).toBe(25)
  await shot(page, "ac1-queue-page-1")
  await guard.a11y(page, "AC1 queue")
  const seen = [...first]
  while (seen.length < total) {
    const size = Math.min(25, total - seen.length)
    const before = (await rows(page)).join()
    await page.getByRole("button", { name: "Next" }).click()
    await expect.poll(async () => (await rows(page)).join()).not.toBe(before)
    const here = await rows(page)
    expect(here.length).toBe(size)
    seen.push(...here)
    await expect(page.getByTestId("queue-table")).toContainText(`${total} tickets`)
  }
  expect(new Set(seen).size, "no ticket is on two pages").toBe(total)
  await shot(page, "ac1-queue-last-page")
  await expect(page.getByRole("button", { name: "Next" })).toBeDisabled()
  for (let left = Math.ceil(total / 25) - 1; left > 0; left--) {
    const before = (await rows(page)).join()
    await page.getByRole("button", { name: "Previous" }).click()
    await expect.poll(async () => (await rows(page)).join()).not.toBe(before)
  }
  expect(await rows(page), "back on the first page").toEqual(first)
  await expect(page.getByRole("button", { name: "Previous" })).toBeDisabled()
})

test("AC1 portal: a ticket raised in the portal is in the fulfiller's queue @routing", async ({ guard, browser }) => {
  const { page } = guard
  await origins(guard)
  const portal = await browser.newContext({ baseURL: process.env.CONSOLE_URL ?? "http://localhost:18080" })
  let number: string
  try {
    const p = await portal.newPage()
    await signInRequester(p, REQUESTER)
    await p.goto("/portal/raise/incident")
    await expect(p.getByTestId("raise-form")).toBeVisible()
    await p.getByLabel(/Short description|Title/).first().fill(`S48 from the portal ${Date.now()}`)
    await p.getByRole("button", { name: "Submit request" }).click()
    await expect(p.getByTestId("request-view")).toBeVisible()
    number = (await p.getByTestId("request-view").getByRole("heading", { level: 1 }).innerText()).trim()
  } finally {
    await portal.close()
  }
  await signInRequester(page, FULFILLER)
  await page.goto("/workspace") // newest first, so a listed ticket is on the first page
  await expect(page.getByRole("link", { name: `Open ${number}` })).toBeVisible({ timeout: ROUTING })
  await shot(page, "ac1-portal-ticket")
  await page.getByRole("link", { name: `Open ${number}` }).click()
  await expect(page.getByLabel("Group", { exact: true }).locator("option:checked")).toHaveText(/(^|\/)service-desk$/)
})

test("AC1 New: a ticket with no group is routed to the queue, and one with a chosen group keeps it @routing", async ({ guard }) => {
  const { page } = guard
  await origins(guard)
  await signInRequester(page, FULFILLER)
  const raise = async (title: string, group?: string) => {
    await page.goto("/workspace/new")
    await expect(page.getByTestId("raise-form")).toBeVisible()
    await page.getByLabel("Short description").fill(title)
    if (group) await page.getByLabel("Assignment group").selectOption({ label: group })
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect(page.getByTestId("ticket-view")).toBeVisible()
    return { url: page.url(), number: (await page.getByRole("navigation", { name: "Breadcrumb" }).locator("span").innerText()).trim() }
  }
  const groupShown = page.getByLabel("Group", { exact: true }).locator("option:checked")
  // The chosen one first: once the later one is routed, the workflow has also been started for this one.
  const chosen = await raise(`S48 New, chosen group ${Date.now()}`, "admins")
  await expect(groupShown).toHaveText("admins")
  const none = await raise(`S48 New, no group ${Date.now()}`)

  await page.goto("/workspace")
  await expect(page.getByRole("link", { name: `Open ${none.number}` })).toBeVisible({ timeout: ROUTING })
  await expect(page.getByRole("link", { name: `Open ${chosen.number}` })).toBeVisible()
  await shot(page, "ac1-new-tickets")
  await page.goto(none.url)
  await expect(groupShown).toHaveText("service-desk")
  await page.waitForTimeout(10_000) // longer than a run takes: nothing may still be about to move the chosen one
  await page.goto(chosen.url)
  await expect(groupShown).toHaveText("admins")
  await page.getByRole("tab", { name: "History" }).click()
  await expect(page.getByTestId("ticket-history")).toContainText("raised this request")
  await expect(page.getByTestId("ticket-history")).not.toContainText("changed")
})

test("AC2: assign to me, move group, work note and resolve each save once and show in history with names", async ({ guard }) => {
  const { page } = guard
  await origins(guard)
  const id = process.env.S48_RECORD_ID ?? ""
  const name = process.env.S48_FULFILLER_NAME ?? ""
  expect(id && name, "S48_RECORD_ID and S48_FULFILLER_NAME are set").toBeTruthy()
  const patches = countPatches(page)
  await signInRequester(page, FULFILLER)
  await page.goto(`/workspace/tickets/incident/${id}`)
  await expect(page.getByTestId("ticket-view")).toBeVisible()
  await shot(page, "ac2-ticket")
  await ticketA11y(guard, page, "AC2 ticket")
  await page.getByRole("button", { name: "Assign to me" }).click()
  await expect(page.getByTestId("ticket-toast")).toContainText("Saved")
  await expect(page.getByTestId("ticket-people")).toContainText(name)
  expect(patches(), "assign to me saves once").toBe(1)

  // The kit puts the fulfiller in a second group: never skipped.
  const group = page.getByLabel("Group", { exact: true })
  const mine = await group.locator("option:not([disabled])").evaluateAll((os) => os.map((o) => ({ value: (o as HTMLOptionElement).value, text: o.textContent ?? "" })))
  const target = mine.find((o) => o.text.trim().split("/").at(-1) === "service-desk")
  expect(target, "service-desk is one of the fulfiller's groups").toBeTruthy()
  expect(mine.length, "the fulfiller has a second group").toBeGreaterThan(1)
  await group.selectOption(target!.value)
  await expect(group).toHaveValue(target!.value)
  await expect(group).toBeEnabled()
  expect(patches(), "move to a group saves once").toBe(2)

  const notes = countComments(page)
  await page.getByLabel("Work note", { exact: true }).click()
  await page.getByLabel("Write a work note").fill(NOTE)
  await page.getByRole("button", { name: "Add work note" }).dblclick()
  await expect(page.getByTestId("ticket-conversation")).toContainText(NOTE)
  expect(notes(), "the work note saves once").toBe(1)
  await page.getByLabel("Public reply", { exact: true }).click()
  await page.getByLabel("Write a reply").fill(REPLY)
  await page.getByRole("button", { name: "Send reply" }).click()
  await expect(page.getByTestId("ticket-conversation")).toContainText(REPLY)
  await shot(page, "ac2-work-note")

  // The incident's model is new -> in_progress -> resolved: a new ticket is started before it can be resolved.
  await page.locator("#ticket-state").selectOption("in_progress")
  await expect(page.locator("#ticket-state")).toHaveValue("in_progress")
  await expect(page.getByRole("button", { name: "Resolve", exact: true })).toBeEnabled()
  const before = patches()
  const sent = notes()
  await page.getByRole("button", { name: "Resolve", exact: true }).click()
  await page.getByLabel("Message to the requester").fill("S48 kit: resolved")
  await page.getByRole("button", { name: "Resolve ticket" }).dblclick()
  await expect(page.getByTestId("ticket-toast")).toContainText("resolved")
  expect(patches() - before, "resolve saves once").toBe(1)
  expect(notes() - sent, "resolve sends one message").toBe(1)
  await shot(page, "ac2-resolved")

  await page.getByRole("tab", { name: "History" }).click()
  const history = page.getByTestId("ticket-history")
  for (const line of [
    `${name} changed Assignee: \u2014 \u2192 ${name}`,
    `${name} changed Assignment group: \u2014 \u2192 ${target!.text.trim()}`,
    `${name} added a work note`,
    `${name} changed State: in_progress \u2192 resolved`,
  ]) {
    await expect(history.getByText(line, { exact: true }), `history has "${line}" once`).toHaveCount(1)
  }
  await expect(history).not.toContainText(/\bUser [0-9a-f]{8}\b/)
  await shot(page, "ac2-history")
  await ticketA11y(guard, page, "AC2 history")
  await guard.storage(page, "S48 AC2")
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

const ALICE = { username: "alice@tenant-a.test", password: "dev-only-alice" }

test("AC4: a field masked for the fulfiller is on neither the queue nor the ticket page @policy", async ({ guard }) => {
  const { page } = guard
  await origins(guard)
  const id = process.env.S48_MASKED_ID ?? ""
  const secret = process.env.S48_MASKED_VALUE ?? ""
  const title = process.env.S48_MASKED_TITLE ?? ""
  expect(id && secret && title, "S48_MASKED_* are set").toBeTruthy()
  const bodies: Promise<{ url: string; text: string }>[] = []
  page.on("response", (r: Response) => {
    if (new URL(r.url()).pathname.startsWith("/api/v1/records/")) bodies.push(r.text().then((text) => ({ url: r.url(), text })))
  })
  const check = async (where: string) => {
    expect(await page.locator("html").evaluate((e) => e.outerHTML), `${where}: the masked value`).not.toContain(secret)
    const read = await Promise.all(bodies) // an unreadable body fails the test
    expect(read.length, `${where}: record responses were read`).toBeGreaterThan(0)
    for (const b of read) {
      expect(b.text, `${where}: ${b.url}`).not.toContain(secret)
      expect(b.text, `${where}: ${b.url}`).not.toMatch(/"(description|assignee)"|\/data\/(description|assignee)/)
    }
  }
  await signInRequester(page, ALICE)
  await page.goto("/workspace")
  await expect(page.getByTestId("queue-table")).toContainText(title) // the control: the ticket is on the screen
  await expect(page.getByRole("columnheader", { name: "State" })).toBeVisible()
  await expect(page.getByRole("columnheader", { name: "Assignee" })).toHaveCount(0)
  await page.waitForLoadState("networkidle")
  await check("queue")
  await shot(page, "ac4-queue-masked")

  await page.getByTestId("queue-table").getByRole("row").filter({ hasText: title }).getByRole("link").click()
  await expect(page.getByTestId("ticket-view")).toContainText(title)
  await expect(page.getByTestId("field-short_description")).toBeVisible()
  await expect(page.getByTestId("field-description")).toHaveCount(0)
  await expect(page.getByTestId("ticket-people")).not.toContainText("Assignee")
  await expect(page.getByRole("button", { name: "Assign to me" })).toHaveCount(0)
  await page.getByRole("tab", { name: "History" }).click()
  await expect(page.getByTestId("ticket-history").getByRole("listitem").first()).toBeVisible()
  await expect(page.getByTestId("ticket-history")).not.toContainText(/Description|Assignee/)
  await page.waitForLoadState("networkidle")
  await check("ticket")
  await shot(page, "ac4-ticket-masked")
})

test("AC6: a fulfiller who may not create sees no New button @policy", async ({ guard }) => {
  const { page } = guard
  await origins(guard)
  await signInRequester(page, ALICE)
  await page.goto("/workspace")
  await expect(page.getByTestId("queue-table")).toBeVisible() // the control: the queue has loaded
  await expect(page.getByRole("link", { name: "New", exact: true }).or(page.getByRole("button", { name: "New", exact: true }))).toHaveCount(0)
  await shot(page, "ac6-no-new-button")
  await page.goto("/workspace/new")
  await expect(page.getByTestId("state-forbidden")).toBeVisible()
  await expect(page.getByTestId("raise-form")).toHaveCount(0)
})

test("isolation: tenant B's bob has only tenant B's tickets in the queue, and the not-found page at tenant A's", async ({ guard }) => {
  const { page } = guard
  await origins(guard)
  const id = process.env.S48_RECORD2_ID ?? ""
  const own = process.env.S48_B_RECORD_ID ?? ""
  const title = process.env.S48_B_TITLE ?? ""
  expect(id && own && title, "S48_RECORD2_ID and S48_B_* are set").toBeTruthy()
  await signInRequester(page, { username: "bob@tenant-b.test", password: "dev-only-bob" })
  await page.goto("/workspace")
  await expect(page.getByTestId("queue-table")).toContainText(title)
  await expect(page.getByTestId("queue-table")).not.toContainText(/S48 (queue|conflict|kit|theirs)/)
  await shot(page, "iso-b-queue")
  // Control: the same URL shape opens bob's own ticket.
  await page.goto(`/workspace/tickets/incident/${own}`)
  await expect(page.getByTestId("ticket-view")).toBeVisible()

  const answered = page.waitForResponse((r) => new URL(r.url()).pathname === `/api/v1/records/incident/${id}`)
  await page.goto(`/workspace/tickets/incident/${id}`)
  expect((await answered).status()).toBe(404)
  await expect(page.getByTestId("state-not-found")).toBeVisible()
  await expect(page.getByTestId("ticket-view")).toHaveCount(0)
  await expect(page.getByLabel("Write a reply")).toHaveCount(0)
  await shot(page, "iso-b-not-found")
})
