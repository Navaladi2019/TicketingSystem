// TICK-1594: a comment the server refused (4xx) is sent again with a new Idempotency-Key, because the server replays
// a stored 4xx for its key. A lost connection, a 5xx and `idempotency_in_flight` keep the key (the first may have written).
import { expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { NavaProblem } from "@nava/sdk"

import { fakeApi, rec, renderApp, REQUESTER_TYPE } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const G1 = "11111111-1111-4111-8111-111111111111"
const fulfiller = { me: { groups: [G1], group_paths: [{ id: G1, path: "/service-desk" }] } }
const requester = { me: { group_paths: [{ id: "g", path: "/requesters" }] }, types: [REQUESTER_TYPE] }
const TICKET = { ...rec(1, { short_description: "Printer on fire" }), assignment_group: { id: G1, removed: false } }
const WORKSPACE = "/workspace/tickets/incident/00000000-0000-4000-8000-000000000001"
const PORTAL = `/portal/requests/incident/${TICKET.id}`

const problem = (status: number, code: string) => new NavaProblem({ status, code, title: code, detail: code })
const refused = problem(403, "forbidden")

/** The first call fails with `first`; the second fails with `second`; the next one works. Returns the keys it saw. */
function failing(first: unknown, second: unknown = first) {
  const queue = [first, second]
  return (_body: string, _key?: string) => {
    const e = queue.shift()
    if (e) throw e
    return { id: "c-new", record_id: "r", visibility: "public", body: "x", author_id: "a", author_label: null, created_at: "2026-12-01T11:00:00Z" } as never
  }
}

const flows = {
  "a work note": {
    path: WORKSPACE,
    base: fulfiller,
    open: async () => {
      await page.getByLabelText("Work note", { exact: true }).click()
      await page.getByLabelText("Write a work note").fill("Checking the switch")
    },
    send: () => page.getByRole("button", { name: "Add work note" }).click(),
  },
  "a requester's comment": {
    path: PORTAL,
    base: requester,
    open: async () => {
      await page.getByLabelText("Add a comment").fill("Thanks")
    },
    send: () => page.getByRole("button", { name: "Send comment" }).click(),
  },
  "the reply sent while resolving": {
    path: WORKSPACE,
    base: fulfiller,
    open: async () => {
      await page.getByRole("button", { name: "Resolve", exact: true }).click()
      await page.getByLabelText("Message to the requester").fill("Replaced the toner")
    },
    send: () => page.getByRole("button", { name: "Resolve ticket" }).click(),
  },
}

async function attempts(flow: (typeof flows)[keyof typeof flows], first: unknown, second: unknown) {
  const { api, calls } = fakeApi({ ...flow.base, records: [TICKET], addComment: failing(first, second) })
  await renderApp(api, flow.path)
  await flow.open()
  for (let n = 1; n <= 2; n++) {
    await flow.send()
    await expect.poll(() => calls.comments.length).toBe(n)
    await new Promise((r) => setTimeout(r, 150))
  }
  return calls.comments.map((c) => c.key)
}

for (const [name, flow] of Object.entries(flows)) {
  it(`${name}: after a refusal, sending again unchanged uses a new Idempotency-Key`, async () => {
    const [a, b] = await attempts(flow, refused, refused)
    expect(a).toBeTruthy()
    expect(b).toBeTruthy()
    expect(b).not.toBe(a)
  })

  it.each([
    ["a lost connection", new TypeError("network")],
    ["a server error", problem(500, "internal")],
    ["finding the first request still running", problem(409, "idempotency_in_flight")],
  ])(`${name}: after %s, sending again keeps the Idempotency-Key`, async (_why, error) => {
    const [a, b] = await attempts(flow, error, error)
    expect(a).toBeTruthy()
    expect(b).toBe(a)
  })
}
