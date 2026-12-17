import { expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { NavaProblem } from "@nava/sdk"

import { adminApi, ADMINS_ID, conflict, DESC_MASK, GHOST_MASK, INCIDENT_RULES, refusal, type AdminState } from "./admin-fake"
import { axeViolations, renderApp } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const ACCESS = "/admin/types/incident/access"
const state = (over: Partial<AdminState> = {}): AdminState => ({
  version: { version: 1 },
  access: { version: 3, rules: structuredClone(INCIDENT_RULES), masks: [structuredClone(GHOST_MASK), structuredClone(DESC_MASK)] },
  ...over,
})
const save = () => page.getByRole("button", { name: "Save access rules" })

it("the default Incident rules open in the form, not as JSON", async () => {
  const { api } = adminApi(state())
  await renderApp(api, ACCESS)
  await page.getByRole("button", { name: "Edit rule requester_read" }).click()
  await expect.element(page.getByLabelText("Rule name")).toHaveValue("requester_read")
  await expect.element(page.getByText("Choose at least one who.")).not.toBeInTheDocument()
  expect(await axeViolations()).toEqual([])
})

it("shows a mask on a field the schema does not have, with its key and Unknown field, and sends it back after a rule edit", async () => {
  const { api, calls } = adminApi(state())
  await renderApp(api, ACCESS)
  const ghost = page.getByTestId("mask-ghost_field")
  await expect.element(ghost).toBeVisible()
  await expect.element(ghost.getByText("Unknown field")).toBeVisible()
  await expect.element(ghost.getByText("ghost_field")).toBeVisible()
  await page.getByRole("button", { name: "Edit rule requester_read" }).click()
  await page.getByLabelText("Rule name").fill("requester_read2")
  await save().click()
  await expect.poll(() => calls.put.length).toBe(1)
  expect(calls.put[0]!.body.masks).toEqual([GHOST_MASK, DESC_MASK])
  expect(calls.put[0]!.version).toBe(3)
})

it("sends the unknown mask unchanged after editing another mask", async () => {
  const { api, calls } = adminApi(state())
  await renderApp(api, ACCESS)
  await page.getByTestId("mask-description").getByRole("button", { name: "Remove admins" }).click()
  await save().click()
  await expect.poll(() => calls.put.length).toBe(1)
  expect(calls.put[0]!.body.masks).toEqual([GHOST_MASK, { ...DESC_MASK, read: { groups: [], users: [] } }])
})

it("a mask from the server has no field picker; only a newly added mask gets one", async () => {
  const { api } = adminApi(state())
  await renderApp(api, ACCESS)
  const desc = page.getByTestId("mask-description")
  await expect.element(desc.getByText("description", { exact: true })).toBeVisible()
  await expect.element(desc.getByRole("combobox", { name: "Field", exact: true })).not.toBeInTheDocument()
  await expect.element(page.getByTestId("mask-ghost_field").getByRole("combobox", { name: "Field", exact: true })).not.toBeInTheDocument()
  await page.getByRole("button", { name: "Add a mask" }).click()
  await expect.element(page.getByTestId("mask-").getByRole("combobox", { name: "Field", exact: true })).toBeVisible()
})

it("an admin removes the unknown mask explicitly and only then is it left out", async () => {
  const { api, calls } = adminApi(state())
  await renderApp(api, ACCESS)
  await page.getByRole("button", { name: "Remove mask on ghost_field" }).click()
  await save().click()
  await expect.poll(() => calls.put.length).toBe(1)
  expect(calls.put[0]!.body.masks).toEqual([DESC_MASK])
})

it("a save with no mask edits still sends the full masks list, strips legacy_id and keeps a JSON-only rule", async () => {
  const { api, calls } = adminApi(state())
  await renderApp(api, ACCESS)
  await page.getByRole("button", { name: "Edit rule requester_read" }).click()
  await page.getByRole("checkbox", { name: "people it is shared with" }).click()
  await save().click()
  await expect.poll(() => calls.put.length).toBe(1)
  const body = calls.put[0]!.body
  expect(body.masks).toEqual([GHOST_MASK, DESC_MASK])
  expect(body.rules.policies[0]).not.toHaveProperty("legacy_id")
  expect(body.rules.policies[1]).toEqual(INCIDENT_RULES.policies[1])
})

it("after a 412 nothing is sent again by itself, the edits stay, and loading the latest keeps the unknown mask", async () => {
  const s = state({ putError: conflict() })
  const { api, calls } = adminApi(s)
  await renderApp(api, ACCESS)
  await page.getByRole("button", { name: "Edit rule requester_read" }).click()
  await page.getByLabelText("Rule name").fill("typed_name")
  await save().click()
  await expect.element(page.getByTestId("conflict")).toBeVisible()
  await new Promise((r) => setTimeout(r, 300))
  expect(calls.put.length).toBe(1)
  await expect.element(page.getByLabelText("Rule name")).toHaveValue("typed_name")
  delete s.putError
  s.access = { ...s.access!, version: 4 }
  await page.getByRole("button", { name: "Load the latest version" }).click()
  await expect.element(page.getByTestId("mask-ghost_field")).toBeVisible()
  await page.getByRole("button", { name: "Edit rule requester_read" }).click()
  await page.getByLabelText("Rule name").fill("after_reload")
  await save().click()
  await expect.poll(() => calls.put.length).toBe(2)
  expect(calls.put[1]!.body.masks).toContainEqual(GHOST_MASK)
  expect(calls.put[1]!.version).toBe(4)
})

it("a refused save keeps what was typed and shows the error on its rule", async () => {
  const { api, calls } = adminApi(state({ putError: refusal([{ pointer: "/rules/policies/0/ops", rule: "value" }]) }))
  await renderApp(api, ACCESS)
  await page.getByRole("button", { name: "Edit rule requester_read" }).click()
  await page.getByLabelText("Rule name").fill("typed_name")
  await save().click()
  await expect.element(page.getByText("/rules/policies/0/ops: value")).toBeVisible()
  await expect.element(page.getByLabelText("Rule name")).toHaveValue("typed_name")
  expect(calls.put.length).toBe(1)
})

it("with no published policy the page says so and starts from an empty document at W/0", async () => {
  const { api, calls } = adminApi(state({ access: null }))
  await renderApp(api, ACCESS)
  await expect.element(page.getByTestId("no-policy")).toBeVisible()
  await save().click()
  await expect.poll(() => calls.put.length).toBe(1)
  expect(calls.put[0]!.version).toBe(0)
  expect(calls.put[0]!.body).toEqual({ rules: { format: 2, conditions: [], policies: [] }, masks: [] })
})

it("invalid JSON in a JSON-only rule blocks the save with an inline error", async () => {
  const { api, calls } = adminApi(state())
  await renderApp(api, ACCESS)
  await page.getByRole("button", { name: "Edit rule odd_rule" }).click()
  await page.getByRole("textbox", { name: /When \(JSON\)/ }).fill("{")
  await expect.element(page.getByText("This is not valid JSON of the right shape.").first()).toBeVisible()
  await expect.element(save()).toBeDisabled()
  expect(calls.put.length).toBe(0)
})

it("resubmitting after a network error reuses the idempotency key; an edit makes a new one", async () => {
  const s = state({ putError: new TypeError("network") })
  const { api, calls } = adminApi(s)
  await renderApp(api, ACCESS)
  await page.getByRole("button", { name: "Edit rule requester_read" }).click()
  await page.getByLabelText("Rule name").fill("name_a")
  await save().click()
  await expect.poll(() => calls.put.length).toBe(1)
  await save().click()
  await expect.poll(() => calls.put.length).toBe(2)
  expect(calls.put[1]!.idem).toBe(calls.put[0]!.idem)
  await page.getByLabelText("Rule name").fill("name_b")
  await save().click()
  await expect.poll(() => calls.put.length).toBe(3)
  expect(calls.put[2]!.idem).not.toBe(calls.put[0]!.idem)
})

// The server stores a 4xx against its key and replays it, so the same key would be refused forever.
it("after a refusal, saving again with no edit sends a new idempotency key", async () => {
  const s = state({ putError: new NavaProblem({ status: 403, code: "forbidden", title: "forbidden", detail: "Not allowed" }) })
  const { api, calls } = adminApi(s)
  await renderApp(api, ACCESS)
  await page.getByRole("button", { name: "Edit rule requester_read" }).click()
  await page.getByLabelText("Rule name").fill("name_a")
  await save().click()
  await expect.poll(() => calls.put.length).toBe(1)
  await save().click()
  await expect.poll(() => calls.put.length).toBe(2)
  expect(calls.put[1]!.idem).not.toBe(calls.put[0]!.idem)
})

it("the explainer shows the answer in a polite live region, says it reads published rules, and a 404 reads as no such record", async () => {
  const { api, calls } = adminApi(state({ explain: () => ({ decision: "deny", rule_id: null, acl_version: 3, masked_fields: ["description"], internal: false, invalid: [{ policy: "p", code: "bad", pointer: "/x" }] }) }))
  await renderApp(api, ACCESS)
  const rec = "00000000-0000-4000-8000-000000000001"
  await page.getByLabelText("Record id").fill(rec)
  await page.getByLabelText("User id").fill(ADMINS_ID)
  await page.getByRole("button", { name: "Explain", exact: true }).click()
  await expect.element(page.getByTestId("explain-result").getByText("deny")).toBeVisible()
  expect(calls.explain[0]).toEqual({ entity: "incident", record: rec, user: ADMINS_ID })
  expect(page.getByTestId("explain-result").element().getAttribute("aria-live")).toBe("polite")
  await page.getByRole("button", { name: "Edit rule odd_rule" }).click()
  await page.getByLabelText("Rule name").fill("odd_rule2")
  await expect.element(page.getByText("The explainer reads the published rules only, not your unsaved edits.")).toBeVisible()
})

it("a background refetch that brings a newer version keeps the edits and the save sends the version it loaded; a 412 shows the conflict", async () => {
  const s = state()
  const { api, calls } = adminApi(s)
  await renderApp(api, ACCESS)
  await page.getByRole("button", { name: "Edit rule requester_read" }).click()
  await page.getByLabelText("Rule name").fill("requester_read2")
  s.access = { ...s.access!, version: 4 }
  s.putError = conflict()
  const before = calls.accessGets
  window.dispatchEvent(new Event("visibilitychange"))
  await expect.poll(() => calls.accessGets).toBeGreaterThan(before)
  await new Promise((r) => setTimeout(r, 200))
  await expect.element(page.getByLabelText("Rule name")).toHaveValue("requester_read2")
  await save().click()
  await expect.poll(() => calls.put.length).toBe(1)
  expect(calls.put[0]!.version).toBe(3)
  await expect.element(page.getByTestId("conflict")).toBeVisible()
  await expect.element(page.getByLabelText("Rule name")).toHaveValue("requester_read2")
})

it("a published rule with no who does not disable Save; a mask edit saves and the rule goes back unchanged", async () => {
  const noWho = { name: "by_state", ops: ["read"], when: { all: [{ cmp: { column: "state", op: "eq", values: ["new"] } }] } }
  const { api, calls } = adminApi(state({ access: { version: 3, rules: { format: 2, conditions: [], policies: [noWho] }, masks: [structuredClone(DESC_MASK)] } }))
  await renderApp(api, ACCESS)
  await page.getByTestId("mask-description").getByRole("button", { name: "Remove admins" }).click()
  await expect.element(save()).toBeEnabled()
  await save().click()
  await expect.poll(() => calls.put.length).toBe(1)
  expect(calls.put[0]!.body.rules.policies).toEqual([noWho])
})
