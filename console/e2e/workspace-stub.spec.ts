// TICK-1384 (S48): the fulfiller's queue and New ticket on the built console against the stub, in Chromium,
// Firefox and WebKit: page forward and back, filter by state, raise a ticket from the queue (a double click
// creates one record), keyboard-only, and axe at every state. The same flows against the real stack run in the
// S48 acceptance kit.
import { fileURLToPath } from "node:url"

import { expect, test } from "./guards/fixture.ts"
import { countCreates } from "./portal/journey.ts"
import { startStub, TENANTS, type Stub } from "./stub-server.ts"

const dist = fileURLToPath(new URL("../dist", import.meta.url))
const ME = "0b9f1c2e-aaaa-bbbb-cccc-ddddeeeeffff"
const GROUP = "11111111-1111-4111-8111-111111111111"
const at = "2026-12-01T10:00:00Z"
const PAGE = 25

let stub: Stub | undefined
test.afterEach(() => void stub?.server.close())

function workspaceApi() {
  const states = ["new", "in_progress", "resolved", "closed"]
  const records: Record<string, unknown>[] = Array.from({ length: 30 }, (_, i) => ({
    id: `00000000-0000-4000-8000-${String(i + 1).padStart(12, "0")}`,
    number: `INC${String(i + 1).padStart(4, "0")}`,
    version: 1,
    schema_version: 1,
    state: i < 27 ? states[i % 2] : "resolved",
    data: { short_description: `Ticket ${i + 1}`, requester: ME },
    created_at: at,
    updated_at: at,
  }))
  const stored = new Map<string, unknown>()
  const schema = {
    type: "object",
    additionalProperties: false,
    required: ["short_description", "state"],
    properties: {
      short_description: { type: "string", title: "Short description" },
      state: { type: "string", title: "State", enum: states, default: "new" },
      requester: { type: "string", format: "uuid", title: "Requester" },
      assignment_group: { type: "string", format: "uuid", title: "Assignment group" },
    },
  }
  const api: NonNullable<Parameters<typeof startStub>[0]["api"]> = (path, q, req) => {
    const key = String(req.headers["idempotency-key"] ?? "")
    if (path === "/api/v1/entity-types/incident/capabilities") return { status: 200, body: { ops: ["read", "create", "write", "internal"], readable: Object.keys(schema.properties), writable: Object.keys(schema.properties) } }
    if (path === "/api/v1/entity-types/incident") return { status: 200, body: { key: "incident", name: "Incident", version: 1, current: true, schema } }
    if (path === "/api/v1/records/incident" && req.method === "POST") {
      const sent = (req.body as { data: Record<string, unknown> }).data
      if (!stored.has(key)) {
        const n = records.length + 1
        const made = { id: `00000000-0000-4000-8000-${String(n).padStart(12, "0")}`, number: `INC${String(n).padStart(4, "0")}`, version: 1, schema_version: 1, state: "new", data: { ...sent, requester: ME }, created_at: at, updated_at: at }
        records.push(made)
        stored.set(key, made)
      }
      return { status: 201, body: stored.get(key) }
    }
    if (path === "/api/v1/records/incident") {
      const wanted = q.get("filter[state][in]")?.split(",")
      const matching = records.filter((r) => !wanted || wanted.includes(String(r.state)))
      const from = Number(q.get("cursor") ?? 0)
      const items = matching.slice(from, from + PAGE)
      return { status: 200, body: { items, ...(from + PAGE < matching.length ? { next_cursor: String(from + PAGE) } : {}), total: matching.length, total_state: "exact" } }
    }
    if (path === "/api/v1/principals") return { status: 200, body: { items: [{ id: ME, kind: "user", display_name: "Ada Lovelace" }] } }
    return undefined
  }
  return api
}

async function begin(guard: import("./guards/fixture.ts").Guard) {
  stub = await startStub({ dist, api: workspaceApi(), me: { groups: [GROUP], group_paths: [{ id: GROUP, path: "service-desk" }] } })
  guard.setOrigins(stub.url, `${stub.url}/realms/nava`)
  guard.forbid(TENANTS.acme.tenant_display_name)
  return stub
}

test("S48 queue (stub): page forward and back, filter by state, axe at every state", async ({ guard }) => {
  test.slow()
  const s = await begin(guard)
  const { page } = guard
  await page.goto(s.url + "/workspace")
  const table = page.getByTestId("queue-table")
  await expect(page.getByTestId("account-menu")).toBeVisible({ timeout: 15_000 })
  await expect(table).toBeVisible({ timeout: 15_000 })
  // Open states only by default: the three resolved tickets are not in the 27 listed.
  await expect(table).toContainText("INC0001")
  await expect(page.getByRole("status").filter({ hasText: "27 tickets" })).toBeVisible()
  await guard.a11y(page, "workspace queue")
  await page.getByRole("button", { name: "Next" }).click()
  await expect(table).toContainText("INC0026")
  await expect(table).not.toContainText("INC0001")
  await page.getByRole("button", { name: "Previous" }).click()
  await expect(table).toContainText("INC0001")
  await page.getByLabel("resolved").check()
  await expect(page.getByRole("status").filter({ hasText: "30 tickets" })).toBeVisible()
  await page.getByLabel("new", { exact: true }).uncheck()
  await page.getByLabel("in_progress").uncheck()
  await expect(table).toContainText("INC0028")
  await expect(table).not.toContainText("INC0001")
  await guard.a11y(page, "workspace queue, filtered by state")
  await page.getByLabel("resolved").uncheck()
  await expect(page.getByTestId("queue-empty")).toBeVisible()
  await guard.a11y(page, "workspace queue, empty filter")
  await guard.storage(page, "S48 queue")
})

test("S48 New ticket (stub): raised from the queue, a double click creates one record, then the ticket opens; cancel keeps the filters", async ({ guard }) => {
  test.slow()
  const s = await begin(guard)
  const { page } = guard
  const creates = countCreates(page, "incident")
  await page.goto(s.url + "/workspace?states=resolved")
  await expect(page.getByTestId("account-menu")).toBeVisible({ timeout: 15_000 })
  await expect(page.getByTestId("queue-table")).toBeVisible({ timeout: 15_000 })
  await page.getByRole("link", { name: "New" }).click()
  await expect(page.getByTestId("raise-form")).toBeVisible()
  await guard.a11y(page, "new ticket form")
  await page.getByRole("button", { name: "Cancel" }).click()
  await expect(page).toHaveURL(/\/workspace\?states=resolved$/)
  await expect(page.getByLabel("resolved")).toBeChecked()
  await page.getByRole("link", { name: "New" }).click()
  await page.getByRole("button", { name: "Submit request" }).click()
  await expect(page.getByText("This field is required.").first()).toBeVisible()
  await page.getByLabel(/Short description/).fill("Raised from the queue")
  await page.getByLabel("Assignment group").selectOption(GROUP)
  await page.getByRole("button", { name: "Submit request" }).dblclick()
  await expect(page.getByTestId("ticket-stub")).toBeVisible()
  expect(creates()).toBe(1)
  await guard.a11y(page, "new ticket opened")
})

test("S48 queue and New ticket: keyboard only", async ({ guard }) => {
  test.slow()
  const s = await begin(guard)
  const { page } = guard
  await page.goto(s.url + "/workspace")
  await expect(page.getByTestId("account-menu")).toBeVisible({ timeout: 15_000 })
  await expect(page.getByTestId("queue-table")).toBeVisible({ timeout: 15_000 })
  // Tab until the control has focus. WebKit leaves links out of the Tab order (Safari's default): focus the link
  // there; buttons and fields are tabbable everywhere, so the form itself stays keyboard-only.
  const reach = async (target: import("@playwright/test").Locator) => {
    for (let i = 0; i < 60; i++) {
      if (await target.evaluate((el) => el === document.activeElement)) return
      await page.keyboard.press("Tab")
    }
    if (page.context().browser()?.browserType().name() !== "webkit" || (await target.getAttribute("href")) === null) throw new Error("keyboard: the control never got focus")
    await target.focus()
  }
  await reach(page.getByRole("link", { name: "New" }))
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("raise-form")).toBeVisible()
  await reach(page.getByLabel(/Short description/))
  await page.keyboard.type("By keyboard")
  await reach(page.getByRole("button", { name: "Submit request" }))
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("ticket-stub")).toBeVisible()
  await reach(page.getByRole("link", { name: "Back to the queue" }))
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("queue-table")).toBeVisible()
  await reach(page.getByRole("link", { name: "Open INC0001" }))
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("ticket-stub")).toBeVisible()
})
