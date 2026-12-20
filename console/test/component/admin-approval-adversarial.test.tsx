// TICK-1429 security review (ADR-012-A1 A1-8): a second admin must be able to see what they approve.
// Alice files a widening request; each test hides it in a place the detail page has to show to Bob.
import { expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import type { AccessChangeRequest } from "@nava/sdk"

import { adminApi, INCIDENT_RULES, REQ, type AdminState } from "./admin-fake"
import { renderApp } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const ALICE = "a11ce000-0000-4000-8000-000000000000"
const CONTRACTORS = "99999999-9999-4999-8999-999999999999"
const HR = "88888888-8888-4888-8888-888888888888"
const member = (id: string) => ({ member_of: { groups: [id], users: [] } })
const groups = { items: [{ id: CONTRACTORS, name: "Contractors", path: "/Contractors" }, { id: HR, name: "HR", path: "/HR" }], truncated: false }

async function open(access: AdminState["access"], over: Partial<AccessChangeRequest>) {
  const made = adminApi({ version: { version: 1 }, access, requests: [{ ...REQ, id: "adv1", requested_by: ALICE, ...over }] })
  const api = { ...made.api, groups: { list: async () => groups } } as typeof made.api
  await renderApp(api, "/admin/access-change-requests/adv1")
  await expect.element(page.getByRole("button", { name: "Approve" })).toBeVisible()
  await expect.element(page.getByTestId("impact")).toBeVisible()
  return made
}
const body = () => document.body.textContent ?? ""

it("names the group a rule newly lets in", async () => {
  const document = structuredClone(INCIDENT_RULES)
  document.policies.push({ name: "helpful_rule", ops: ["read"], when: member(CONTRACTORS) })
  await open({ version: 3, rules: structuredClone(INCIDENT_RULES), masks: [] }, { document: document as never })
  await expect.poll(body).toContain("/Contractors")
})

it("names the group a mask newly lets see the field", async () => {
  const mask = (...g: string[]) => ({ field: "salary", read: { groups: g, users: [] }, write: { groups: [HR], users: [] } })
  await open({ version: 3, rules: structuredClone(INCIDENT_RULES), masks: [mask(HR)] }, { masks: [mask(HR, CONTRACTORS)] as never })
  await expect.poll(body).toContain("/Contractors")
})

it("a change only in a named condition is not shown as no difference", async () => {
  const doc = (g: string) => ({ format: 2 as const, conditions: [{ name: "staff", expr: member(g) }], policies: [{ name: "staff_read", ops: ["read"], when: { ref: "staff" } }] })
  await open({ version: 3, rules: doc(HR) as never, masks: [] }, { document: doc(CONTRACTORS) as never })
  await new Promise((r) => setTimeout(r, 300))
  expect(body()).not.toContain("No rule or mask differs from what is published.")
})

it("removing one of two masks on a field is not shown as no difference", async () => {
  const hr = { field: "salary", read: { groups: [HR], users: [] }, write: { groups: [], users: [] } }
  const wide = { field: "salary", read: { groups: [HR, CONTRACTORS], users: [] }, write: { groups: [], users: [] } }
  await open({ version: 3, rules: structuredClone(INCIDENT_RULES), masks: [hr, wide] }, { masks: [wide] as never })
  await new Promise((r) => setTimeout(r, 300))
  expect(body()).not.toContain("No rule or mask differs from what is published.")
})
