import { expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { NavaProblem } from "@nava/sdk"

import { adminApi, conflict, DESC_MASK, INCIDENT_RULES, refusal, type AdminState } from "./admin-fake"
import { axeViolations, fakeApi, INCIDENT_SCHEMA, renderApp } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const state = (over: Partial<AdminState> = {}): AdminState => ({
  version: { version: 3 },
  access: { version: 1, rules: structuredClone(INCIDENT_RULES), masks: [structuredClone(DESC_MASK)] },
  ...over,
})

it("a non-admin gets permission denied on every admin route", async () => {
  for (const path of ["/admin", "/admin/types/new", "/admin/types/incident", "/admin/types/incident/edit", "/admin/types/incident/access"]) {
    const { api } = fakeApi({ me: { group_paths: [{ id: "g", path: "service-desk" }] } })
    const view = await renderApp(api, path)
    await expect.element(page.getByText("You don't have access to the admin console")).toBeVisible()
    await view.unmount()
  }
})

it("lists the types with a link to each and offers New entity type", async () => {
  const { api } = adminApi(state())
  await renderApp(api, "/admin")
  await expect.element(page.getByRole("link", { name: "Incident" })).toBeVisible()
  await expect.element(page.getByRole("link", { name: "New entity type" })).toBeVisible()
  expect(await axeViolations()).toEqual([])
})

it("shows the empty state when there are no types", async () => {
  const { api } = adminApi(state(), [])
  await renderApp(api, "/admin")
  await expect.element(page.getByTestId("types-empty")).toBeVisible()
})

it("New entity type checks the key, name and prefix as typed, then creates with the starting definition", async () => {
  const { api, calls } = adminApi(state())
  await renderApp(api, "/admin/types/new")
  const go = page.getByRole("button", { name: "Continue to fields" })
  await page.getByLabelText("Key").fill("Bad Key")
  await expect.element(page.getByText(/lower-case letter first/)).toBeVisible()
  await expect.element(go).toBeDisabled()
  await page.getByLabelText("Key").fill("change_req")
  await page.getByLabelText("Name").fill("Change request")
  await page.getByLabelText("Number prefix").fill("chg")
  await expect.element(page.getByText("Use 2 to 6 capital letters.")).toBeVisible()
  await page.getByLabelText("Number prefix").fill("CHG")
  await go.click()
  await expect.element(page.getByTestId("field-short_description")).toBeVisible()
  expect(page.getByTestId("field-priority").elements()).toHaveLength(0)
  await page.getByRole("button", { name: "Create entity type" }).click()
  await expect.poll(() => calls.create.length).toBe(1)
  const body = calls.create[0]!.body
  expect(body).toMatchObject({ key: "change_req", name: "Change request", number_prefix: "CHG" })
  expect(body.definition.states.initial).toBe("new")
  expect(Object.keys(body.definition)).toEqual(["schema", "fixed_columns", "states"])
})

it("a refused create shows the error and keeps what was typed", async () => {
  const { api } = adminApi(state({ createError: refusal([], "That key is taken") }))
  await renderApp(api, "/admin/types/new")
  await page.getByLabelText("Key").fill("incident")
  await page.getByLabelText("Name").fill("Dup")
  await page.getByLabelText("Number prefix").fill("DUP")
  await page.getByRole("button", { name: "Continue to fields" }).click()
  await page.getByRole("button", { name: "Create entity type" }).click()
  await expect.element(page.getByText("That key is taken")).toBeVisible()
  await expect.element(page.getByLabelText("Key")).toHaveValue("incident")
})

it("the Fields tab shows tags, including Masked from the access policy, and the States and Versions tabs", async () => {
  const schema = { ...INCIDENT_SCHEMA, properties: { ...INCIDENT_SCHEMA.properties, priority: { ...INCIDENT_SCHEMA.properties.priority, "x-nava-filterable": true } } }
  const { api, calls } = adminApi(state({ version: { version: 2, schema } }))
  await renderApp(api, "/admin/types/incident")
  await expect.element(page.getByText("Filterable")).toBeVisible()
  await expect.element(page.getByText("Masked")).toBeVisible()
  await page.getByRole("tab", { name: "States" }).click()
  await expect.element(page.getByText("Initial state: new")).toBeVisible()
  await page.getByRole("tab", { name: "Versions" }).click()
  const rows = page.getByRole("button", { name: /^Version \d/ }).elements()
  expect(rows.map((r) => r.textContent)).toEqual(["Version 2", "Version 1"].map((x) => x))
  expect(calls.versionReads).toEqual([])
  await page.getByRole("button", { name: "Version 1" }).click()
  await expect.poll(() => calls.versionReads).toEqual([1])
})

it("the backfill banner shows progress and 'more than 1,000' for 1001", async () => {
  const backfill = { state: "running" as const, target_version: 2, rewritten: 40, skipped: 0, failed: 0, remaining: 1001, started_at: null, finished_at: null }
  const { api } = adminApi(state({ version: { version: 2, backfill } }))
  await renderApp(api, "/admin/types/incident")
  await expect.poll(() => page.getByTestId("backfill-banner").element().textContent).toMatch(/40 records rewritten, more than 1,000 remaining/)
})

it("failed_records lists the failures with Load more; done shows no banner", async () => {
  const backfill = { state: "failed_records" as const, target_version: 2, rewritten: 5, skipped: 0, failed: 3, remaining: 3, started_at: null, finished_at: null }
  const failures = [1, 2, 3].map((n) => ({ record_id: `00000000-0000-4000-8000-00000000000${n}`, code: "type_mismatch" }))
  const { api } = adminApi(state({ version: { version: 2, backfill }, failures }))
  const view = await renderApp(api, "/admin/types/incident")
  await expect.element(page.getByText("00000000-0000-4000-8000-000000000002")).toBeVisible()
  await page.getByRole("button", { name: "Load more" }).click()
  await expect.element(page.getByText("00000000-0000-4000-8000-000000000003")).toBeVisible()
  await view.unmount()
  const done = adminApi(state({ version: { version: 2, backfill: { ...backfill, state: "done" } } }))
  await renderApp(done.api, "/admin/types/incident")
  await expect.element(page.getByText("Incident").first()).toBeVisible()
  expect(page.getByTestId("backfill-banner").elements()).toHaveLength(0)
})

const edited = async () => {
  await page.getByRole("button", { name: "Edit description" }).click()
  await page.getByLabelText("Title").fill("Details")
}

it("a publish sends what was read with only the edits changed, and an unknown schema keyword survives", async () => {
  const schema = { ...INCIDENT_SCHEMA, "x-future": { keep: true }, $defs: { a: { type: "string" } } }
  const { api, calls } = adminApi(state({ version: { version: 3, schema, layout: { format: 1 } as never, fixed_columns: { state: "state" } } }))
  await renderApp(api, "/admin/types/incident/edit")
  await edited()
  await expect.poll(() => page.getByTestId("compat").element().textContent).toMatch(/safe to publish/)
  await page.getByRole("button", { name: "Publish new version" }).click()
  await expect.poll(() => calls.publish.length).toBe(1)
  const sent = calls.publish[0]!
  expect(sent.version).toBe(3)
  expect(Object.keys(sent.body)).toEqual(["definition"])
  expect(Object.keys(sent.body.definition)).toEqual(["schema", "fixed_columns", "states"])
  expect(sent.body.definition.schema["x-future"]).toEqual({ keep: true })
  expect(sent.body.definition.schema.$defs).toEqual(schema.$defs)
  expect(sent.body.definition.schema.properties.description.title).toBe("Details")
  expect(sent.body.definition.fixed_columns).toEqual({ state: "state" })
})

it("adds a field, predicts, and a refused publish puts the message on the field and keeps what was typed", async () => {
  const { api, calls } = adminApi(state({ publishError: refusal([{ pointer: "/definition/schema/properties/site/default", rule: "bad_default" }], "Refused") }))
  await renderApp(api, "/admin/types/incident/edit")
  await page.getByLabelText("Field key").fill("Site")
  await expect.element(page.getByText(/lower-case letter first/).first()).toBeVisible()
  await page.getByLabelText("Field key").fill("description")
  await expect.element(page.getByText("A field with this key exists.")).toBeVisible()
  await page.getByLabelText("Field key").fill("site")
  await page.getByRole("button", { name: "Add field" }).click()
  await expect.element(page.getByTestId("field-site")).toBeVisible()
  await page.getByRole("button", { name: "Publish new version" }).click()
  await expect.poll(() => page.getByTestId("field-site-errors").element().textContent).toMatch(/bad_default/)
  await expect.element(page.getByTestId("field-site")).toBeVisible()
  expect(calls.publish.length).toBe(1)
})

it("a 412 on publish keeps the edits, sends nothing again, and offers the latest version", async () => {
  const s = state({ publishError: conflict() })
  const { api, calls } = adminApi(s)
  await renderApp(api, "/admin/types/incident/edit")
  await edited()
  await page.getByRole("button", { name: "Publish new version" }).click()
  await expect.element(page.getByTestId("conflict")).toBeVisible()
  await new Promise((r) => setTimeout(r, 300))
  expect(calls.publish.length).toBe(1)
  await expect.element(page.getByLabelText("Title")).toHaveValue("Details")
  await page.getByRole("button", { name: "Load the latest version" }).click()
  await expect.element(page.getByTestId("conflict")).not.toBeInTheDocument()
})

it("a publish retried after a network error reuses its idempotency key; an edit gets a new one", async () => {
  const s = state({ publishError: new TypeError("network") })
  const { api, calls } = adminApi(s)
  await renderApp(api, "/admin/types/incident/edit")
  await edited()
  const publish = page.getByRole("button", { name: "Publish new version" })
  await publish.click()
  await expect.poll(() => calls.publish.length).toBe(1)
  await publish.click()
  await expect.poll(() => calls.publish.length).toBe(2)
  expect(calls.publish[1]!.idem).toBe(calls.publish[0]!.idem)
  await page.getByLabelText("Title").fill("Other")
  await publish.click()
  await expect.poll(() => calls.publish.length).toBe(3)
  expect(calls.publish[2]!.idem).not.toBe(calls.publish[0]!.idem)
})

// The server stores a 4xx against its key and replays it, so the same key would be refused forever.
it("after a refusal, publishing again with no edit sends a new idempotency key", async () => {
  const s = state({ publishError: new NavaProblem({ status: 422, code: "index_quota_exceeded", title: "quota", detail: "Too many filterable fields" }) })
  const { api, calls } = adminApi(s)
  await renderApp(api, "/admin/types/incident/edit")
  await edited()
  const publish = page.getByRole("button", { name: "Publish new version" })
  await publish.click()
  await expect.poll(() => calls.publish.length).toBe(1)
  await publish.click()
  await expect.poll(() => calls.publish.length).toBe(2)
  expect(calls.publish[1]!.idem).not.toBe(calls.publish[0]!.idem)
})

it("a background refetch that brings a newer version keeps the edits, publishes with the version it loaded and shows the conflict", async () => {
  const s = state({ version: { version: 4 } })
  const { api, calls } = adminApi(s)
  await renderApp(api, "/admin/types/incident/edit")
  await edited()
  // Someone else publishes; the window regains focus and the query refetches version 5.
  s.version = { ...s.version, version: 5 }
  s.publishError = conflict()
  const before = calls.typeGets
  window.dispatchEvent(new Event("visibilitychange"))
  await expect.poll(() => calls.typeGets).toBeGreaterThan(before)
  await new Promise((r) => setTimeout(r, 200))
  await expect.element(page.getByLabelText("Title")).toHaveValue("Details")
  await page.getByRole("button", { name: "Publish new version" }).click()
  await expect.poll(() => calls.publish.length).toBe(1)
  expect(calls.publish[0]!.version).toBe(4)
  await expect.element(page.getByTestId("conflict")).toBeVisible()
  await expect.element(page.getByLabelText("Title")).toHaveValue("Details")
})

it("after a 412, a failed read keeps the edits, and a second press loads the newer version", async () => {
  const s = state({ publishError: conflict() })
  const { api, calls } = adminApi(s)
  await renderApp(api, "/admin/types/incident/edit")
  await edited()
  await page.getByRole("button", { name: "Publish new version" }).click()
  s.getError = new TypeError("network")
  const load = page.getByRole("button", { name: "Load the latest version" })
  const before = calls.typeGets
  await load.click()
  await expect.poll(() => calls.typeGets).toBeGreaterThan(before)
  await new Promise((r) => setTimeout(r, 200))
  await expect.element(page.getByLabelText("Title")).toHaveValue("Details")
  await expect.element(load).toBeVisible()
  s.getError = undefined
  await load.click()
  await expect.element(page.getByTestId("conflict")).not.toBeInTheDocument()
  await expect.element(page.getByLabelText("Title")).not.toBeInTheDocument()
})
