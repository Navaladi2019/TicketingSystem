// TICK-1429 round 2 (own attacks): what a chain of named conditions, an unknown id and a missing fields limit look like to the approver.
import { expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import type { AccessChangeRequest } from "@nava/sdk"

import { adminApi, REQ, type AdminState } from "./admin-fake"
import { renderApp } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const ALICE = "a11ce000-0000-4000-8000-000000000000"
const CONTRACTORS = "99999999-9999-4999-8999-999999999999"
const HR = "88888888-8888-4888-8888-888888888888"
const MALLORY = "77777777-7777-4777-8777-777777777777"
const member = (id: string) => ({ member_of: { groups: [id], users: [] } })
const groups = { items: [{ id: CONTRACTORS, name: "Contractors", path: "/Contractors" }, { id: HR, name: "HR", path: "/HR" }], truncated: false }
const hrRead = { name: "hr_read", ops: ["read"], when: { all: [{ any: [member(HR)] }] } }
const doc = (policies: unknown[], conditions: unknown[] = []) => ({ format: 2 as const, conditions, policies })

async function open(access: AdminState["access"], over: Partial<AccessChangeRequest>) {
  const made = adminApi({ version: { version: 1 }, access, requests: [{ ...REQ, id: "adv2", requested_by: ALICE, ...over }] })
  const api = {
    ...made.api,
    groups: { list: async () => groups },
    principals: { ...made.api.principals, list: async (ids: string[]) => ids.map((id) => ({ id, display_name: id === MALLORY ? "/HR" : "Someone" })) },
  } as unknown as typeof made.api
  await renderApp(api, "/admin/access-change-requests/adv2")
  await expect.element(page.getByRole("button", { name: "Approve" })).toBeEnabled()
}
const diffText = () => document.querySelector("[data-testid=diff]")?.textContent ?? ""

const dtext = diffText

it("a condition used by a condition that a rule uses is shown too", async () => {
  const conditions = [{ name: "outer", expr: { all: [{ ref: "inner" }] } }, { name: "inner", expr: member(CONTRACTORS) }]
  await open({ version: 3, rules: doc([hrRead], conditions) as never, masks: [] }, { document: doc([hrRead, { name: "chain", ops: ["read"], when: { ref: "outer" } }], conditions) as never })
  await expect.poll(dtext).toContain("/Contractors")
  expect(document.querySelector("[data-testid=diff] [data-testid=view-used-inner]")).not.toBeNull()
})

it("a rule that uses a condition the document does not define says so", async () => {
  await open({ version: 3, rules: doc([hrRead]) as never, masks: [] }, { document: doc([hrRead, { name: "ghost", ops: ["read"], when: { ref: "nope" } }]) as never })
  await expect.poll(dtext).toContain("nope")
  expect(dtext()).toMatch(/not defined/)
})

it("a group id nothing resolves reads as an unknown id with the full id, and a rule with no fields limit says all fields", async () => {
  const org = "66666666-6666-4666-8666-666666666666"
  await open({ version: 3, rules: doc([hrRead]) as never, masks: [] }, { document: doc([hrRead, { name: "org_only", ops: ["read"], when: { all: [{ any: [{ member_of: { groups: [org], users: [] } }] }] } }]) as never })
  await expect.poll(dtext).toContain(`Unknown id ${org}`)
  expect(dtext()).toContain("All fields")
})
