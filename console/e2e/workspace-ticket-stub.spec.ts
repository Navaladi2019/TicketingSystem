// TICK-1385 (S48): the ticket page on the built console against the stub, in Chromium, Firefox and WebKit: the
// CI-C8 fulfiller journey, the 412 conflict dialog (a second session's save), the requester never seeing the work
// note, and keyboard-only resolve. Axe (CI-C7) at every state. The same flows on the real stack run in the S48 kit.
import { fileURLToPath } from "node:url"
import type { Locator } from "@playwright/test"

import { copyIdCheck, stubClipboard } from "./copy-id.ts"
import { expect, test, type Guard } from "./guards/fixture.ts"
import { startStub, TENANTS, type Stub } from "./stub-server.ts"
import { fulfillerJourney, ticketA11y } from "./workspace/journey.ts"
import { GROUP, GROUP2, ME, REQUESTER_OPS, workspaceApi } from "./workspace/api.ts"

const dist = fileURLToPath(new URL("../dist", import.meta.url))
const ID1 = "00000000-0000-4000-8000-000000000001"

let stub: Stub | undefined
test.afterEach(() => void stub?.server.close())

async function begin(guard: Guard) {
  const w = workspaceApi()
  stub = await startStub({
    dist,
    api: w.api,
    me: { groups: [GROUP, GROUP2], group_paths: [{ id: GROUP, path: "service-desk" }, { id: GROUP2, path: "network" }] },
  })
  guard.setOrigins(stub.url, `${stub.url}/realms/nava`)
  guard.forbid(TENANTS.acme.tenant_display_name)
  return { s: stub, w }
}

async function open(guard: Guard, s: Stub, id = ID1) {
  await guard.page.goto(`${s.url}/workspace/tickets/incident/${id}`)
  await expect(guard.page.getByTestId("ticket-view")).toBeVisible({ timeout: 15_000 })
}

test("CI-C8 fulfiller journey (stub): queue, ticket, assign to me, group, work note, resolve, queue; the requester never sees the work note", async ({ guard }) => {
  test.slow()
  const { s, w } = await begin(guard)
  w.ctl.records[0]!.state = "in_progress" // the incident model has no way from `new` straight to `resolved`
  const note = "Checked the switch, MAC on the deny list"
  await fulfillerJourney({
    guard,
    number: "INC0001",
    note,
    reply: "Thanks, looking into it",
    base: s.url,
    signIn: async (page) => {
      await page.goto(s.url + "/workspace")
      await expect(page.getByTestId("account-menu")).toBeVisible({ timeout: 15_000 })
    },
  })
  // The requester (S47 journey user) reads the same request: the public reply, never the work note.
  w.ctl.ops = REQUESTER_OPS
  const { page } = guard
  await page.goto(`${s.url}/portal/requests/incident/${ID1}`)
  await expect(page.getByTestId("request-view")).toBeVisible({ timeout: 15_000 })
  await expect(page.getByTestId("request-comments")).toContainText("Thanks, looking into it")
  expect(await page.locator("body").innerText()).not.toContain(note)
})

test("S48 conflict (stub): another field changed is saved again once (E6); the same field changed gives the merge dialog", async ({ guard }) => {
  test.slow()
  const { s, w } = await begin(guard)
  const { page } = guard
  await open(guard, s)

  // ADR-013-E6: their change to another field is no conflict. The refused save is sent again once, with the new version.
  w.ctl.otherSessionSaves(ID1, { priority: 2 })
  await page.getByLabel("Short description").fill("Mine")
  await page.getByLabel("Short description").blur()
  await expect.poll(() => w.ctl.records[0]!.data).toMatchObject({ short_description: "Mine", priority: 2 })
  await expect(page.getByTestId("conflict-dialog")).toHaveCount(0)
  expect(w.ctl.patches, "one PATCH refused, one sent again: never a third").toHaveLength(2)
  expect(w.ctl.patches[1]!.ifMatch).toBe(`W/"2"`)

  // Their change to the same field: I must choose; "Use theirs" saves nothing, "Keep mine" saves mine.
  w.ctl.otherSessionSaves(ID1, { short_description: "Theirs" })
  await page.getByLabel("Short description").fill("Mine again")
  await page.getByLabel("Short description").blur()
  await expect(page.getByTestId("conflict-dialog")).toBeVisible()
  await expect(page.getByRole("button", { name: "Save", exact: true })).toBeDisabled()
  await ticketA11y(guard, page, "ticket: conflict, a field to choose")
  await page.getByLabel("Use theirs: Theirs").check()
  await page.getByLabel("Keep mine: Mine again").check()
  await page.getByRole("button", { name: "Save", exact: true }).click()
  await expect(page.getByTestId("conflict-dialog")).toHaveCount(0)
  await expect.poll(() => w.ctl.records[0]!.data.short_description).toBe("Mine again")
  await guard.storage(page, "S48 conflict")
})

test("S48 resolve by keyboard alone", async ({ guard }) => {
  test.slow()
  const { s, w } = await begin(guard)
  w.ctl.records[0]!.state = "in_progress" // the incident model has no way from `new` straight to `resolved`
  const { page } = guard
  await open(guard, s)
  const reach = async (target: Locator) => {
    for (let i = 0; i < 80; i++) {
      if (await target.evaluate((el) => el === document.activeElement)) return
      await page.keyboard.press("Tab")
    }
    throw new Error("keyboard: the control never got focus")
  }
  await reach(page.getByRole("button", { name: "Resolve", exact: true }))
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("resolve-dialog")).toBeVisible()
  await reach(page.getByLabel("Message to the requester"))
  await page.keyboard.type("Done")
  await reach(page.getByRole("button", { name: "Resolve ticket" }))
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("ticket-toast")).toContainText("resolved")
  expect(w.ctl.records[0]!.state).toBe("resolved")
})

test("S89 Workflows card (stub): under Dates, View run opens the run page, and no card on a 403", async ({ guard }) => {
  test.slow()
  const { s, w } = await begin(guard)
  const { page } = guard
  await open(guard, s)
  const card = page.getByRole("region", { name: "Workflows" })
  await expect(card.getByRole("listitem")).toHaveText("Network incident escalationRunningView run")
  const dates = (await page.getByTestId("ticket-dates").boundingBox())!
  expect((await card.boundingBox())!.y).toBeGreaterThan(dates.y + dates.height)
  await ticketA11y(guard, page, "ticket: workflows card")

  // The run page of the release build, for a reader who is no admin: no link to the builder or the audit log.
  const ticketUrl = page.url()
  await card.getByRole("link", { name: "View run: Network incident escalation" }).click()
  await expect(page).toHaveURL(/\/admin\/workflow-runs\/99999999-/)
  await expect(page.getByRole("heading", { level: 1, name: "Network incident escalation" })).toBeVisible({ timeout: 15_000 })
  await expect(page.getByRole("listitem").filter({ hasText: "Wait two days" })).toBeVisible()
  await expect(page.getByRole("link", { name: "Open the audit log" })).toHaveCount(0)
  await guard.a11y(page, "run page")
  await page.goBack()
  await expect(page).toHaveURL(ticketUrl)
  await expect(card.getByRole("listitem")).toBeVisible({ timeout: 15_000 })

  w.ctl.runsRefused = true
  const refused = page.waitForResponse((r) => r.url().endsWith("/runs") && r.status() === 403)
  await page.reload()
  await refused
  await expect(page.getByTestId("ticket-view")).toBeVisible({ timeout: 15_000 })
  await expect(card).toHaveCount(0)
})

test("S48 view only (stub): without `write` the fields are read-only and there is no Resolve or Assign", async ({ guard }) => {
  test.slow()
  const { s, w } = await begin(guard)
  w.ctl.ops = ["read", "create", "internal"]
  const { page } = guard
  await open(guard, s)
  await expect(page.getByTestId("ticket-view-only")).toBeVisible()
  await expect(page.getByRole("button", { name: "Assign to me" })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Resolve", exact: true })).toHaveCount(0)
  await expect(page.getByLabel("Short description")).toHaveCount(0)
  await ticketA11y(guard, page, "ticket: view only")
})

test("TICK-1520 leave (stub): Back with a failing save, or an unsent reply, asks first and loses nothing", async ({ guard }) => {
  test.slow()
  const { s, w } = await begin(guard)
  const { page } = guard
  await open(guard, s)
  const back = page.getByRole("navigation").getByRole("link").first()

  // An edit whose save fails: Back opens the prompt, Escape stays, the text is still there and the failure is told.
  w.ctl.failPatches = true
  const field = page.getByLabel("Short description")
  await field.fill("Mine")
  await back.click()
  const leave = page.getByTestId("leave-dialog")
  await expect(leave).toBeVisible()
  await ticketA11y(guard, page, "ticket: leave prompt")
  await page.keyboard.press("Escape")
  await expect(leave).toHaveCount(0)
  await expect(page.getByTestId("ticket-view")).toBeVisible()
  await expect(field).toHaveValue("Mine")
  await expect(page.getByRole("alert").first()).toContainText("not saved")

  // An unsent reply: the same prompt; Leave goes to the queue.
  w.ctl.failPatches = false
  await field.fill("Ticket 1")
  await field.blur()
  await page.getByLabel("Write a reply").fill("half a thought")
  await back.click()
  await expect(leave).toBeVisible()
  await page.getByRole("button", { name: "Stay on the ticket" }).click()
  await expect(page.getByLabel("Write a reply")).toHaveValue("half a thought")
  await back.click()
  await page.getByRole("button", { name: "Leave and discard" }).click()
  await expect(page.getByTestId("ticket-view")).toHaveCount(0)
})

test("ADR-013-E5 blank fields (stub): a blank Description is filled, cleared and refilled; the page checks before saving into it", async ({ guard }) => {
  test.slow()
  const { s, w } = await begin(guard)
  const { page } = guard
  await open(guard, s)
  const d = page.getByLabel("Description", { exact: true })
  await expect(d).toHaveValue("") // case 1: an empty box, though the record has no description
  await d.fill("Smoke")
  await d.blur()
  await expect.poll(() => w.ctl.records[0]!.data.description).toBe("Smoke")
  await d.fill("")
  await d.blur()
  await expect.poll(() => w.ctl.records[0]!.data.description).toBeUndefined()
  await d.fill("Again") // case 2: clear, then refill
  await d.blur()
  await expect.poll(() => w.ctl.records[0]!.data.description).toBe("Again")
  expect(w.ctl.patches).toHaveLength(3)
})

test("ADR-013-E5 masked meanwhile (stub): no PATCH for a field or for Assign to me, and the user is told", async ({ guard }) => {
  test.slow()
  const { s, w } = await begin(guard)
  const { page } = guard
  await open(guard, s)
  await expect(page.getByLabel("Description", { exact: true })).toBeVisible()
  await expect(page.getByRole("button", { name: "Assign to me" })).toBeVisible()
  w.ctl.masked = ["description"] // published after the page read its capabilities
  await page.getByLabel("Description", { exact: true }).fill("Smoke") // case 5
  await page.getByLabel("Description", { exact: true }).blur()
  await expect(page.getByTestId("ticket-notice")).toContainText("Description")
  await expect(page.getByTestId("field-description")).toHaveCount(0)
  w.ctl.masked = ["description", "assignee"] // the first check refreshed the capabilities; this one is newer again
  await page.getByRole("button", { name: "Assign to me" }).click() // case 6
  await expect(page.getByTestId("ticket-notice")).toContainText("Assignee")
  expect(w.ctl.patches, "nothing was saved").toHaveLength(0)
})

test("TICK-1387 Copy id (stub): the history actor's full id is copied by mouse and keyboard, and axe passes", async ({ guard }) => {
  test.slow()
  const { s } = await begin(guard)
  await stubClipboard(guard.page)
  await open(guard, s)
  await guard.page.getByRole("tab", { name: "History" }).click()
  await copyIdCheck(guard, guard.page, "ticket-history", "Ada Lovelace", ME, "ticket: copy id (history)")
})

// TICK-1621: with the 16px root the header buttons must wrap below the title, not squeeze it.
test("ticket header (stub): the title and date line keep their width at 390px", async ({ guard }) => {
  test.slow()
  const { s } = await begin(guard)
  await guard.page.setViewportSize({ width: 390, height: 844 })
  await open(guard, s)
  const width = await guard.page.locator("header p").filter({ hasText: "Raised" }).evaluate((el) => el.getBoundingClientRect().width)
  expect(width).toBeGreaterThan(250)
})
