// TICK-1429 security re-review (ADR-012-A1 A1-8): widening requests that the full before/after still hides from the approver.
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

// Adding an unused condition is narrowing, so Alice publishes `hr_only` alone first; TestUnusedConditionPublishesWithoutApproval.
it("a rule that uses an already published named condition shows what that condition lets in", async () => {
  const conditions = [{ name: "hr_only", expr: member(CONTRACTORS) }]
  await open({ version: 3, rules: doc([hrRead], conditions) as never, masks: [] }, { document: doc([hrRead, { name: "hr_access", ops: ["read"], when: { ref: "hr_only" } }], conditions) as never })
  await expect.poll(diffText).toContain("/Contractors")
})

it("a rule with no who says it covers everyone", async () => {
  const rule = { name: "new_tickets", ops: ["read"], when: { all: [{ cmp: { column: "state", op: "in", values: ["new"] } }] } }
  await open({ version: 3, rules: doc([hrRead]) as never, masks: [] }, { document: doc([hrRead, rule]) as never })
  await expect.poll(diffText).toMatch(/everyone|anyone|all users/i)
})

it("a person whose display name is a group path does not read as that group", async () => {
  const mask = (users: string[]) => ({ field: "salary", read: { groups: users.length ? [] : [HR], users }, write: { groups: [], users: [] } })
  await open({ version: 3, rules: doc([hrRead]) as never, masks: [mask([])] }, { document: doc([hrRead]) as never, masks: [mask([MALLORY])] as never })
  await expect.poll(diffText).toContain("/HR")
  const [before, after] = [...document.querySelectorAll("[data-testid=diff] [data-testid=view-mask-salary]")].map((e) => e.textContent)
  expect(after).not.toBe(before)
})

it("an unchanged rule is not listed as changed because the published one carries legacy_id", async () => {
  const added = { name: "more", ops: ["read"], when: { all: [{ any: [member(CONTRACTORS)] }] } }
  await open({ version: 3, rules: doc([{ ...hrRead, legacy_id: "hr-read" }]) as never, masks: [] }, { document: doc([hrRead, added]) as never })
  await expect.poll(diffText).toContain("more")
  expect(diffText()).not.toContain("hr_read")
})
