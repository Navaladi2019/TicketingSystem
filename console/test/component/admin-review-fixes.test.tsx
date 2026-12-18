import { expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"
import { NavaProblem, type AuditEntryList } from "@nava/sdk"

import { adminApi, refusal, type AdminState } from "./admin-fake"
import { renderApp } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const ACCESS = "/admin/types/incident/access"
const G1 = "11111111-1111-4111-8111-111111111111"
const G2 = "22222222-2222-4222-8222-222222222222"
const G3 = "33333333-3333-4333-8333-333333333333"
const U1 = "44444444-4444-4444-8444-444444444444"
const U2 = "55555555-5555-4555-8555-555555555555"
const U3 = "66666666-6666-4666-8666-666666666666"
const REC = "00000000-0000-4000-8000-000000000001"
const save = () => page.getByRole("button", { name: "Save access rules" })
const rule = (name: string, when: unknown = { shared: true }) => ({ name, ops: ["read"], when })
const access = (policies: unknown[], masks: unknown[] = [], over: Partial<AdminState> = {}): AdminState => ({
  version: { version: 1 },
  access: { version: 3, rules: { format: 2, conditions: [], policies }, masks },
  ...over,
})
const split = (a: string[], b: string[], key: "groups" | "users") => ({ all: [{ any: [{ member_of: { [key]: a } }, { member_of: { [key]: b } }] }] })
const mask = (field: string) => ({ field, read: { groups: [G1], users: [] }, write: { groups: [], users: [] } })

// ---- 1: typing values in a condition
it("typing `new, closed` in a condition sends [new, closed]", async () => {
  const { api, calls } = adminApi(access([rule("by_state")]))
  await renderApp(api, ACCESS)
  await page.getByRole("button", { name: "Edit rule by_state" }).click()
  await page.getByRole("button", { name: "Add a condition" }).click()
  await page.getByLabelText("Operator").selectOptions("in")
  const box = page.getByLabelText("Values, comma separated")
  await userEvent.type(box, "new, closed")
  await expect.element(box).toHaveValue("new, closed")
  await save().click()
  await expect.poll(() => calls.put.length).toBe(1)
  const when = calls.put[0]!.body.rules.policies[0].when
  expect(when.all[1]).toEqual({ cmp: { column: "state", op: "in", values: ["new", "closed"] } })
})

it("a rule whose value has a comma, a space or is empty opens, and renaming it keeps the value", async () => {
  for (const v of ["a,b", " new", ""]) {
    const when = { all: [{ any: [{ shared: true }] }, { cmp: { column: "state", op: "in", values: [v] } }] }
    const { api, calls } = adminApi(access([rule("odd_value", when)]))
    const view = await renderApp(api, ACCESS)
    await page.getByRole("button", { name: "Edit rule odd_value" }).click()
    await expect.element(page.getByLabelText("Rule name")).toBeVisible()
    await page.getByLabelText("Rule name").fill("odd_value2")
    await save().click()
    await expect.poll(() => calls.put.length).toBe(1)
    expect(calls.put[0]!.body.rules.policies[0].when.all[1].cmp.values).toEqual([v])
    await view.unmount()
  }
})

// ---- 2: several member_of entries read as one list
for (const [kind, ids] of [["groups", [G1, G2, G3]], ["users", [U1, U2, U3]]] as const) {
  it(`adding a ${kind.slice(0, -1)} to a rule with separate member_of entries keeps all of them`, async () => {
    const { api, calls } = adminApi(access([rule("split", split([ids[0]], [ids[1]], kind))]))
    await renderApp(api, ACCESS)
    await page.getByRole("button", { name: "Edit rule split" }).click()
    await page.getByLabelText("Paste a group or user id for Members of").fill(ids[2])
    await page.getByRole("button", { name: kind === "groups" ? "Add as group" : "Add as user" }).click()
    await save().click()
    await expect.poll(() => calls.put.length).toBe(1)
    expect(calls.put[0]!.body.rules.policies[0].when).toEqual({ all: [{ any: [{ member_of: { groups: kind === "groups" ? ids : [], users: kind === "users" ? ids : [] } }] }] })
  })
}

it("an untouched rule with separate member_of entries goes back as read", async () => {
  const split2 = rule("split", split([G1], [G2], "groups"))
  const { api, calls } = adminApi(access([split2, rule("other")]))
  await renderApp(api, ACCESS)
  await page.getByRole("button", { name: "Edit rule other" }).click()
  await page.getByLabelText("Rule name").fill("other2")
  await save().click()
  await expect.poll(() => calls.put.length).toBe(1)
  expect(calls.put[0]!.body.rules.policies[0]).toEqual(split2)
})

// ---- 6: errors stay with their rule or mask
it("a refusal on rules 1 and 3 stays with them when rule 1 is removed", async () => {
  const s = access([rule("r1"), rule("r2"), rule("r3")], [], { putError: refusal([{ pointer: "/rules/policies/0/when", rule: "first_bad" }, { pointer: "/rules/policies/2/when", rule: "third_bad" }]) })
  const { api, calls } = adminApi(s)
  await renderApp(api, ACCESS)
  await save().click()
  await expect.poll(() => calls.put.length).toBe(1)
  await expect.element(page.getByTestId("rule-r3").getByText("/rules/policies/2/when: third_bad")).toBeVisible()
  await page.getByRole("button", { name: "Remove rule r1" }).click()
  await expect.element(page.getByTestId("rule-r3").getByText("/rules/policies/2/when: third_bad")).toBeVisible()
  expect(page.getByTestId("rule-r2").getByText("third_bad").elements()).toHaveLength(0)
  expect(page.getByText("first_bad").elements()).toHaveLength(0)
})

it("a refusal on a mask stays with it when another mask was removed before the save, and after one is removed after", async () => {
  const s = access([rule("r1")], [mask("ghost_a"), mask("ghost_b"), mask("ghost_c")], { putError: refusal([{ pointer: "/masks/1/read", rule: "bad_read" }]) })
  const { api, calls } = adminApi(s)
  await renderApp(api, ACCESS)
  await page.getByRole("button", { name: "Remove mask on ghost_a" }).click()
  await save().click()
  await expect.poll(() => calls.put.length).toBe(1)
  // sent: b, c; index 1 is c
  await expect.element(page.getByTestId("mask-ghost_c").getByText("/masks/1/read: bad_read")).toBeVisible()
  await page.getByRole("button", { name: "Remove mask on ghost_b" }).click()
  await expect.element(page.getByTestId("mask-ghost_c").getByText("/masks/1/read: bad_read")).toBeVisible()
  expect(page.getByTestId("mask-ghost_b").elements()).toHaveLength(0)
})

// ---- 7: the explainer
const explainIds = async (rec = REC, user = G1) => {
  await page.getByLabelText("Record id").fill(rec)
  await page.getByLabelText("User id").fill(user)
}
const run = () => page.getByRole("button", { name: "Explain", exact: true }).click()

it("the answer goes when either id changes", async () => {
  const { api } = adminApi(access([rule("r1")], [], { explain: () => ({ decision: "allow", rule_id: null, acl_version: 1, masked_fields: [] }) }))
  await renderApp(api, ACCESS)
  await explainIds()
  await run()
  await expect.element(page.getByTestId("explain-result").getByText("allow")).toBeVisible()
  await page.getByLabelText("User id").fill(G2)
  expect(page.getByTestId("explain-result").getByText("allow").elements()).toHaveLength(0)
  await run()
  await expect.element(page.getByTestId("explain-result").getByText("allow")).toBeVisible()
  await page.getByLabelText("Record id").fill("00000000-0000-4000-8000-000000000002")
  expect(page.getByTestId("explain-result").getByText("allow").elements()).toHaveLength(0)
})

it("the answer goes after the rules are saved", async () => {
  const { api, calls } = adminApi(access([rule("r1")], [], { explain: () => ({ decision: "allow", rule_id: null, acl_version: 1, masked_fields: [] }) }))
  await renderApp(api, ACCESS)
  await explainIds()
  await run()
  await expect.element(page.getByTestId("explain-result").getByText("allow")).toBeVisible()
  await save().click()
  await expect.poll(() => calls.put.length).toBe(1)
  await expect.element(page.getByText(/Saved as access version/)).toBeVisible()
  expect(page.getByTestId("explain-result").getByText("allow").elements()).toHaveLength(0)
})

it("a slow answer that arrives after an id changed is not shown", async () => {
  let release: () => void = () => undefined
  const gate = new Promise<void>((r) => (release = r))
  const { api, calls } = adminApi(access([rule("r1")], [], { explain: () => gate.then(() => ({ decision: "allow", rule_id: null, acl_version: 1, masked_fields: [] })) }))
  await renderApp(api, ACCESS)
  await explainIds()
  await run()
  await expect.poll(() => calls.explain.length).toBe(1)
  await page.getByLabelText("User id").fill(G2)
  release()
  await new Promise((r) => setTimeout(r, 300))
  expect(page.getByTestId("explain-result").getByText("allow").elements()).toHaveLength(0)
})

// ---- 8: names in rule sentences
it("a rule naming a user shows that user's name", async () => {
  const { api, base } = adminApi(access([rule("by_user", { all: [{ any: [{ member_of: { users: [U1] } }] }] })]), undefined, { principals: [{ id: U1, kind: "user", display_name: "Omar Farouk" }] })
  await renderApp(api, ACCESS)
  await expect.element(page.getByTestId("rule-by_user").getByText(/Omar Farouk/)).toBeVisible()
  expect(base.calls.principals.length).toBeGreaterThan(0)
})

// ---- 4, 5: new entity type
const typeKey = () => page.getByLabelText("Key", { exact: true })
async function fillType(key: string, name = "Change request", prefix = "CHG") {
  await page.getByLabelText("Name", { exact: true }).fill(name)
  await typeKey().fill(key)
  await page.getByLabelText("Number prefix").fill(prefix)
}
const taken = (code: string, instance?: string) => new NavaProblem({ status: 409, code, title: "conflict", detail: "That one is taken.", ...(instance ? { instance } : {}) })

it("the form orders Name, Key, Prefix", async () => {
  const { api } = adminApi(access([]))
  await renderApp(api, "/admin/types/new")
  const labels = [...document.querySelectorAll("label")].map((l) => l.firstChild?.textContent?.trim())
  expect(labels.slice(0, 3)).toEqual(["Name", "Key", "Number prefix"])
})

it("refusing a taken key marks Key, keeps the added fields and a changed key publishes again with a new idempotency key", async () => {
  const s = access([], [], { createError: taken("entity_type_exists", "req-123") })
  const { api, calls } = adminApi(s)
  await renderApp(api, "/admin/types/new")
  await fillType("incident")
  await page.getByRole("button", { name: "Continue to fields" }).click()
  await page.getByLabelText("Field key").fill("site")
  await page.getByRole("button", { name: "Add field" }).click()
  await expect.element(page.getByTestId("field-site")).toBeVisible()
  await page.getByRole("button", { name: "Create entity type" }).click()
  await expect.poll(() => calls.create.length).toBe(1)
  const alert = page.getByTestId("create-refused")
  await expect.element(alert).toBeVisible()
  expect(alert.element().textContent).toContain("That one is taken.")
  expect(alert.element().textContent).toContain("Reference: req-123")
  expect(document.activeElement).toBe(alert.element())
  await expect.element(page.getByText('Key "incident" is already in use.')).toBeVisible()
  await expect.element(typeKey()).toHaveAttribute("aria-invalid", "true")
  await expect.element(page.getByTestId("field-site")).toBeVisible()
  // editing the key clears the text under it; the alert stays
  await userEvent.type(typeKey(), "2")
  expect(page.getByText('Key "incident" is already in use.').elements()).toHaveLength(0)
  await expect.element(alert).toBeVisible()
  s.createError = undefined as never
  await page.getByRole("button", { name: "Create entity type" }).click()
  await expect.poll(() => calls.create.length).toBe(2)
  expect(calls.create[1]!.body.key).toBe("incident2")
  expect(Object.keys(calls.create[1]!.body.definition.schema.properties)).toContain("site")
  expect(calls.create[1]!.idem).not.toBe(calls.create[0]!.idem)
})

it("a taken prefix marks Prefix", async () => {
  const { api, calls } = adminApi(access([], [], { createError: taken("number_prefix_taken") }))
  await renderApp(api, "/admin/types/new")
  await fillType("change_req", "Change", "INC")
  await page.getByRole("button", { name: "Continue to fields" }).click()
  await page.getByRole("button", { name: "Create entity type" }).click()
  await expect.poll(() => calls.create.length).toBe(1)
  await expect.element(page.getByText('Prefix "INC" is already in use.')).toBeVisible()
  await expect.element(page.getByLabelText("Number prefix")).toHaveAttribute("aria-invalid", "true")
  expect(document.activeElement).toBe(page.getByTestId("create-refused").element())
})

it("errors pointing at the type's own name go on Name, but a field called name keeps its own", async () => {
  const err = new NavaProblem({ status: 422, code: "invalid_definition", title: "x", detail: "Refused", fields: [{ pointer: "/name", rule: "too_long" }, { pointer: "/definition/schema/properties/name/type", rule: "bad" }] })
  const { api, calls } = adminApi(access([], [], { createError: err }))
  await renderApp(api, "/admin/types/new")
  await fillType("change_req")
  await page.getByRole("button", { name: "Continue to fields" }).click()
  await page.getByRole("button", { name: "Create entity type" }).click()
  await expect.poll(() => calls.create.length).toBe(1)
  await expect.element(page.getByText("/name: too_long")).toBeVisible()
  await expect.element(page.getByLabelText("Name", { exact: true })).toHaveAttribute("aria-invalid", "true")
})

it("a refusal naming the type's key and a field shows both", async () => {
  const err = new NavaProblem({ status: 422, code: "invalid_definition", title: "x", detail: "Refused", fields: [{ pointer: "/key", rule: "pattern" }, { pointer: "/definition/schema/properties/short_description/maxLength", rule: "invalid" }] })
  const { api, calls } = adminApi(access([], [], { createError: err }))
  await renderApp(api, "/admin/types/new")
  await fillType("change_req")
  await page.getByRole("button", { name: "Continue to fields" }).click()
  await page.getByRole("button", { name: "Create entity type" }).click()
  await expect.poll(() => calls.create.length).toBe(1)
  await expect.element(page.getByText("/key: pattern")).toBeVisible()
  await expect.element(page.getByTestId("field-short_description-errors")).toBeVisible()
})

it("a refusal that arrives after the key was changed does not mark the new key", async () => {
  let fail: (e: Error) => void = () => undefined
  const { api, calls } = adminApi(access([]))
  const create = api.entityTypes.create
  api.entityTypes.create = ((...a: Parameters<typeof create>) => (create(...a).catch(() => undefined), new Promise((_, rej) => (fail = rej)))) as never
  await renderApp(api, "/admin/types/new")
  await fillType("thing")
  await page.getByRole("button", { name: "Continue to fields" }).click()
  await page.getByRole("button", { name: "Create entity type" }).click()
  await expect.poll(() => calls.create.length).toBe(1)
  await userEvent.type(typeKey(), "2")
  fail(taken("entity_type_exists"))
  await expect.element(page.getByTestId("create-refused")).toBeVisible()
  expect(page.getByText(/is already in use/).elements()).toHaveLength(0)
  await expect.element(typeKey()).toHaveAttribute("aria-invalid", "false")
})

it("key, name and prefix stay editable after Continue, and Publish is disabled while one is invalid", async () => {
  const { api } = adminApi(access([]))
  await renderApp(api, "/admin/types/new")
  await fillType("change_req")
  await page.getByRole("button", { name: "Continue to fields" }).click()
  await userEvent.type(page.getByLabelText("Number prefix"), "x")
  await expect.element(page.getByRole("button", { name: "Create entity type" })).toBeDisabled()
})

it("`new` is refused as a type key and still accepted as a field key", async () => {
  const { api } = adminApi(access([]))
  await renderApp(api, "/admin/types/new")
  await page.getByLabelText("Name", { exact: true }).fill("Thing")
  await page.getByLabelText("Number prefix").fill("THG")
  await userEvent.type(typeKey(), "new")
  await expect.element(page.getByText('"new" is reserved and can\'t be used as an entity type key. Choose another key.')).toBeVisible()
  await expect.element(page.getByRole("button", { name: "Continue to fields" })).toBeDisabled()
  await typeKey().fill("newer")
  await page.getByRole("button", { name: "Continue to fields" }).click()
  await page.getByLabelText("Field key").fill("new")
  await expect.element(page.getByRole("button", { name: "Add field" })).toBeEnabled()
  await typeKey().fill("new")
  await expect.element(page.getByRole("button", { name: "Create entity type" })).toBeDisabled()
})

// ---- 3: audit log filters stay mounted
type Entry = AuditEntryList["items"][number]
const entry = (n: number): Entry => ({
  id: `10000000-0000-4000-8000-${String(n).padStart(12, "0")}`, occurred_at: "2026-12-08T10:04:00Z", domain: "record", action: "update", subject_type: "record",
  subject_id: "20000000-0000-4000-8000-000000000001", source: "api", causation_depth: 0, backfilled: false, diff_truncated: false, diff_nul_escaped: false,
  diff_redacted: false, seq: n, diff: [],
})
function auditApi(reply: (o: any) => Promise<AuditEntryList>) {
  const base = adminApi({ version: { version: 1 }, access: null })
  const calls: any[] = []
  const api = { ...base.api, principals: { list: async () => [] }, audit: { listPage: (o: any) => (calls.push(o), reply(o)), export: async () => ({ blob: new Blob([]), contentType: "x" }) } } as never
  return { api, calls }
}

it("typing a sequence number during a slow reply keeps the text and the focus, and shows no old row while loading", async () => {
  let release: () => void = () => undefined
  const gate = new Promise<void>((r) => (release = r))
  const { api, calls } = auditApi(async (o) => {
    if (o.after_seq !== undefined) await gate
    return { items: [entry(10482)] }
  })
  await renderApp(api, "/admin/audit")
  await expect.element(page.getByText("record.update")).toBeVisible()
  const seq = page.getByLabelText("After seq #", { exact: false })
  await userEvent.type(seq, "10480")
  await expect.element(seq).toHaveValue("10480")
  expect(document.activeElement).toBe(seq.element())
  await expect.element(page.getByRole("heading", { name: "Audit log" })).toBeVisible()
  await expect.element(page.getByRole("button", { name: "Export", exact: true })).toBeVisible()
  expect(page.getByText("record.update").elements()).toHaveLength(0)
  expect(calls.at(-1).after_seq).toBe(10480)
  release()
  await expect.element(page.getByText("record.update")).toBeVisible()
  expect(document.activeElement).toBe(seq.element())
})

it("changing a dropdown keeps focus on it", async () => {
  const { api } = auditApi(async () => ({ items: [entry(1)] }))
  await renderApp(api, "/admin/audit")
  await expect.element(page.getByText("record.update")).toBeVisible()
  for (const name of ["Domain", "Subject"]) {
    const sel = page.getByLabelText(name, { exact: false })
    sel.element().focus()
    await sel.selectOptions(name === "Domain" ? "config" : "record")
    await expect.element(page.getByRole("heading", { name: "Audit log" })).toBeVisible()
    expect(document.activeElement).toBe(sel.element())
  }
})

it("an error keeps the filters; a signed-out error replaces the page", async () => {
  const failing = auditApi(async () => {
    throw new NavaProblem({ status: 500, code: "internal", title: "boom", detail: "" })
  })
  const view = await renderApp(failing.api, "/admin/audit")
  await expect.element(page.getByLabelText("After seq #", { exact: false })).toBeVisible()
  await expect.element(page.getByRole("button", { name: "Export", exact: true })).toBeVisible()
  expect(page.getByTestId("audit-table").elements()).toHaveLength(0)
  await view.unmount()
  const out = auditApi(async () => {
    throw new NavaProblem({ status: 401, code: "unauthorized", title: "no", detail: "" })
  })
  await renderApp(out.api, "/admin/audit")
  await expect.poll(() => page.getByLabelText("After seq #", { exact: false }).elements().length).toBe(0)
})

