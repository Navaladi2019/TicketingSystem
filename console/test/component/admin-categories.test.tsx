// TICK-1472 (S61, ADR-015): the admin's Categories tab, the mask picker, and the two "can't be filled in" messages.
import { expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"
import { NavaProblem } from "@nava/sdk"

import { adminApi, ADMINS_ID, conflict, GHOST_MASK, INCIDENT_RULES, type AdminState } from "./admin-fake"
import { axeViolations, fakeApi, INCIDENT_SCHEMA, rec, renderApp, type FakeType } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const SHARED = {
  ...INCIDENT_SCHEMA,
  required: ["short_description"],
  properties: { short_description: INCIDENT_SCHEMA.properties.short_description, category: { type: "string", title: "Category", enum: ["Hardware", "Software", "Network"] } },
}
const ITEMS = {
  Hardware: { properties: { device_model: { type: "string", title: "Device model" }, warranty_end: { type: "string", format: "date-time", title: "Warranty end" } }, required: ["device_model"] },
  Software: { properties: { device_model: { type: "string", title: "Device model" } } },
}
const CATS = { format: 1, field: "category", items: ITEMS }

const state = (over: Partial<AdminState["version"]> = {}, more: Partial<AdminState> = {}): AdminState => ({ version: { version: 8, schema: SHARED, categories: CATS, ...over }, access: null, ...more })
const problem = (code: string, fields: { pointer: string; rule?: string }[] = [], detail = "Refused by the server") => new NavaProblem({ status: 422, code, title: "refused", detail, fields })

async function open(s: AdminState) {
  const made = adminApi(s)
  await renderApp(made.api, "/admin/types/incident")
  await page.getByRole("tab", { name: "Categories" }).click()
  return made
}
const publish = () => page.getByRole("button", { name: "Publish new version" })
const rail = (name: string) => page.getByRole("button", { name: new RegExp(`^${name}`) })
const sent = (calls: ReturnType<typeof adminApi>["calls"]) => calls.publish.at(-1)!.body.definition

async function addField(key: string) {
  await page.getByLabelText("Field key").fill(key)
  await page.getByRole("button", { name: "Add field" }).click()
}

it("no usable selector: says why and links to Edit fields", async () => {
  await open(state({ schema: INCIDENT_SCHEMA, categories: undefined }))
  await expect.element(page.getByText("No drop-down field is ready to hold categories")).toBeVisible()
  await expect.element(page.getByRole("link", { name: "Go to Edit fields" }).or(page.getByRole("button", { name: "Go to Edit fields" }))).toBeVisible()
  await expect.poll(() => axeViolations()).toEqual([])
})

it("first setup: publish is off with the reason until one category has an item, then sends one request with If-Match and no layout", async () => {
  const { calls } = await open(state({ categories: undefined }))
  await expect.element(page.getByText("Choose a selector field and set up at least one category before publishing.")).toBeVisible()
  await expect.element(publish()).toBeDisabled()
  await page.getByLabelText(/^Category selector/).selectOptions("category")
  await expect.element(page.getByText("Set up at least one category before publishing.")).toBeVisible()
  await expect.element(page.getByTestId("category-count")).toHaveTextContent("0 of 50 set up")
  await addField("serial")
  await expect.element(page.getByTestId("category-count")).toHaveTextContent("1 of 50 set up")
  await expect.poll(() => axeViolations()).toEqual([])
  await publish().click()
  await expect.poll(() => calls.publish.length).toBe(1)
  expect(calls.publish[0]!.version).toBe(8)
  expect(sent(calls)).toEqual({ schema: SHARED, fixed_columns: {}, states: expect.anything(), categories: { format: 1, field: "category", items: { Hardware: { properties: { serial: { type: "string" } } } } } })
  // back on the tab with the new version loaded
  await expect.element(page.getByText("Version 9")).toBeVisible()
  await expect.element(page.getByRole("tab", { name: "Categories" })).toHaveAttribute("aria-selected", "true")
})

it("published: fixed selector, no delete, retire and bring back by keyboard, unsaved edits survive another tab", async () => {
  const { calls } = await open(state())
  await expect.element(page.getByText("Locked after first publish. Add new values below.")).toBeVisible()
  await expect.element(page.getByTestId("category-count")).toHaveTextContent("2 of 50")
  expect(page.getByRole("button", { name: /^Remove/ }).elements()).toHaveLength(0)
  const retire = page.getByRole("button", { name: "Retire Hardware" })
  ;(retire.element() as HTMLElement).focus()
  await userEvent.keyboard("{Enter}")
  await expect.element(page.getByText(/Hardware is retired/)).toBeVisible()
  await page.getByRole("tab", { name: "Fields" }).click()
  await page.getByRole("tab", { name: "Categories" }).click()
  await expect.element(page.getByRole("button", { name: "Bring back Hardware" })).toBeVisible()
  await rail("Network").click()
  await page.getByRole("button", { name: "Retire Network" }).click()
  await publish().click()
  await expect.poll(() => calls.publish.length).toBe(1)
  expect(sent(calls).categories.items.Hardware.retired).toBe(true)
  expect(sent(calls).categories.items.Network).toEqual({ properties: {}, retired: true })
  await expect.poll(() => axeViolations()).toEqual([])
})

it("adds a category, refuses a taken name, and can remove the unpublished one", async () => {
  await open(state())
  const name = page.getByRole("textbox", { name: "Add category" })
  await name.fill("Network")
  await expect.element(page.getByText('The drop-down already has "Network".')).toBeVisible()
  await name.fill(" ")
  await page.getByRole("button", { name: "Add category" }).click()
  await expect.element(page.getByText("Enter a category name.")).toBeVisible()
  await name.fill("Facilities")
  await page.getByRole("button", { name: "Add category" }).click()
  await expect.element(page.getByText("No category fields yet. Tickets in Facilities show shared fields only until you add one.")).toBeVisible()
  await page.getByRole("button", { name: "Remove Facilities" }).click()
  expect(page.getByRole("button", { name: /^Facilities/ }).elements()).toHaveLength(0)
})

it("at 50 categories, Add is off and says why", async () => {
  const values = Array.from({ length: 50 }, (_, i) => `c${i}`)
  const schema = { ...SHARED, properties: { ...SHARED.properties, category: { type: "string", enum: values } } }
  await open(state({ schema, categories: { format: 1, field: "category", items: Object.fromEntries(values.map((v) => [v, { properties: {} }])) } }))
  await expect.element(page.getByRole("button", { name: "Add category" })).toBeDisabled()
  await expect.element(page.getByText("Limit reached: a ticket type can have at most 50 categories.")).toBeVisible()
})

it("the lock switch publishes x-nava-immutable and explains itself", async () => {
  const { calls } = await open(state())
  const lock = page.getByRole("switch", { name: "Allow the category to be changed on a saved ticket" })
  await expect.element(lock).toHaveAttribute("aria-checked", "true")
  await lock.click()
  await expect.element(page.getByText(/Once a ticket has a category, no one can change or clear it/)).toBeVisible()
  await publish().click()
  await expect.poll(() => calls.publish.length).toBe(1)
  expect(sent(calls).schema.properties.category["x-nava-immutable"]).toBe(true)
})

it("Required: a note when turned on for a published field, off for a date-time with the reason, shared notice, no D3 boxes", async () => {
  await open(state())
  await page.getByRole("button", { name: "Edit warranty_end" }).click()
  await expect.element(page.getByRole("checkbox", { name: "Required" })).toBeDisabled()
  await expect.element(page.getByText("Required isn't available for Date and time fields because the ticket page can't edit them yet.")).toBeVisible()
  for (const d3 of ["Unique", "Immutable", "Secret"]) expect(page.getByRole("checkbox", { name: d3 }).elements()).toHaveLength(0)
  await page.getByRole("button", { name: "Edit warranty_end" }).click()
  await page.getByRole("button", { name: "Edit device_model" }).click()
  await expect.element(page.getByText("Also used in Software. Changes here apply to both.")).toBeVisible()
  const note = "Tickets already in this category are not changed. They can still be edited without it."
  expect(page.getByText(note).elements()).toHaveLength(0)
  await rail("Software").click()
  await page.getByRole("button", { name: "Edit device_model" }).click()
  await page.getByRole("checkbox", { name: "Required" }).click()
  await expect.element(page.getByText(note)).toBeVisible()
  await expect.poll(() => axeViolations()).toEqual([])
})

it.each([
  ["an unsupported kind", { type: "array" }],
  ["a uuid", { type: "string", format: "uuid" }],
  ["a read-only field", { type: "string", readOnly: true }],
])("Required is not offered for %s, and can be turned off where the API set it", async (_name, p) => {
  const items = (required: string[]) => ({ format: 1, field: "category", items: { Hardware: { properties: { x_field: p }, required } } })
  const made = adminApi(state({ categories: items([]) }))
  const view = await renderApp(made.api, "/admin/types/incident")
  await page.getByRole("tab", { name: "Categories" }).click()
  await page.getByRole("button", { name: "Edit x_field" }).click()
  await expect.element(page.getByRole("checkbox", { name: "Required" })).toBeDisabled()
  await expect.element(page.getByText("Required isn't available for this field type because staff can't fill it in on every form.")).toBeVisible()
  await view.unmount()
  const { calls } = await open(state({ categories: items(["x_field"]) }))
  await page.getByRole("button", { name: "Edit x_field" }).click()
  await expect.element(page.getByText(/This field is required, but staff can't fill it in/)).toBeVisible()
  await page.getByRole("checkbox", { name: "Required" }).click()
  await publish().click()
  await expect.poll(() => calls.publish.length).toBe(1)
  expect(sent(calls).categories.items.Hardware.required).toEqual([])
})

it("a shared field's name is refused on the input; another category's name reuses its definition", async () => {
  await open(state())
  await page.getByLabelText("Field key").fill("short_description")
  await expect.element(page.getByText('"short_description" is already a shared field on this ticket type.')).toBeVisible()
  await expect.element(page.getByRole("button", { name: "Add field" })).toBeDisabled()
  await rail("Network").click()
  await page.getByLabelText("Field key").fill("device_model")
  await expect.element(page.getByText("Exists in Hardware (Text). Adding it reuses that definition.")).toBeVisible()
  await expect.element(page.getByLabelText(/^Kind/)).toBeDisabled()
})

const AT = "/definition/categories/items/Software/properties/device_model"

it.each([
  ["another category's definition", problem("invalid_definition", [{ pointer: AT, rule: "category_field_conflict" }]), 'Another category defines "device_model" differently. All categories using the same field key must match in type and options.'],
  ["the filterable quota", problem("index_quota_exceeded", [{ pointer: AT, rule: "index_quota_exceeded" }]), "Too many filterable fields on this ticket type. Turn off Filterable on a field before publishing."],
  ["a breaking change", problem("schema_breaking_change", [{ pointer: AT, rule: "breaking" }]), "This change would break existing tickets and can't be published. Keep published categories and field types intact."],
  ["a pointer on nothing", problem("invalid_definition", [{ pointer: "/definition/categories/items", rule: "invalid" }]), "/definition/categories/items: invalid"],
  ["categories off", problem("categories_not_enabled", [{ pointer: "/definition/categories", rule: "not_enabled" }]), "Categories are not turned on for this installation"],
  ["another layout rule", problem("invalid_layout", [{ pointer: "/definition/layout/portal/fields", rule: "duplicate" }]), "Refused by the server"],
  ["a server error", new NavaProblem({ status: 500, code: "internal", title: "boom", detail: "Try again later" }), "Try again later"],
])("refusal: %s keeps what was typed", async (_name, error, text) => {
  await open(state({}, { publishError: error }))
  await page.getByRole("textbox", { name: "Add category" }).fill("Facilities")
  await page.getByRole("button", { name: "Add category" }).click()
  await publish().click()
  await expect.element(page.getByText(text)).toBeVisible()
  await expect.element(rail("Facilities")).toBeVisible()
})

it("the layout refusal shows the three steps", async () => {
  await open(state({}, { publishError: problem("invalid_layout", [{ pointer: "/definition/layout/portal/fields", rule: "required:device_model" }]) }))
  await publish().click()
  await expect.element(page.getByText("Device model is required, but it is missing from the portal form layout:")).toBeVisible()
  await expect.element(page.getByText("Publish the field as optional.")).toBeVisible()
  await expect.element(page.getByText(/Place it on the portal form in the Layout tab/)).toBeVisible()
  await expect.element(page.getByText("Make it required here.")).toBeVisible()
  await expect.poll(() => axeViolations()).toEqual([])
})

it("412 keeps the draft and offers the latest version", async () => {
  await open(state({}, { publishError: conflict() }))
  await page.getByRole("button", { name: "Retire Hardware" }).click()
  await publish().click()
  await expect.element(page.getByText("Someone else published a newer version. Your edits are still here and have not been sent.")).toBeVisible()
  await expect.element(page.getByText(/Hardware is retired/)).toBeVisible()
  await page.getByRole("button", { name: "Load the latest version" }).click()
  await expect.element(page.getByRole("button", { name: "Retire Hardware" })).toBeVisible()
})

const serverError = new NavaProblem({ status: 500, code: "internal", title: "boom", detail: "Try again later" })
const inFlight = new NavaProblem({ status: 409, code: "idempotency_in_flight", title: "in flight", detail: "Still working" })

/** Publishes once more and returns the Idempotency-Key it was sent with. */
async function send(calls: ReturnType<typeof adminApi>["calls"]) {
  const n = calls.publish.length + 1
  await publish().click()
  await expect.poll(() => calls.publish.length).toBe(n)
  await expect.element(publish()).toBeEnabled()
  return calls.publish.at(-1)!.idem
}

it.each([
  ["a lost connection", new TypeError("network")],
  ["a server error", serverError],
  ["finding the first request still running", inFlight],
])("after %s a retry reuses the Idempotency-Key, and an edit renews it", async (_name, publishError) => {
  const { calls } = await open(state({}, { publishError }))
  const a = await send(calls)
  expect(a).toBeTruthy()
  expect(await send(calls)).toBe(a)
  await rail("Hardware").click()
  await page.getByRole("button", { name: "Retire Hardware" }).click()
  expect(await send(calls)).not.toBe(a)
})

// The server stores a 4xx against its key and replays it, so the same key would be refused forever.
it("after a refusal, publishing again with no edit sends a new Idempotency-Key", async () => {
  const { calls } = await open(state({}, { publishError: problem("categories_not_enabled") }))
  const a = await send(calls)
  expect(await send(calls)).not.toBe(a)
})

it("the mask picker offers category fields, and masks on a category and an unknown field survive a save", async () => {
  const set = { groups: [ADMINS_ID], users: [] }
  const mask = { field: "device_model", read: set, write: set }
  const formSchema = { ...SHARED, properties: { ...SHARED.properties, device_model: { type: "string", title: "Device model" } } }
  const made = adminApi(state({ form_schema: formSchema }, { access: { version: 1, rules: structuredClone(INCIDENT_RULES), masks: [mask, structuredClone(GHOST_MASK)] } }))
  await renderApp(made.api, "/admin/types/incident/access")
  const row = page.getByTestId("mask-device_model")
  await expect.element(row.getByText("Category field")).toBeVisible()
  await expect.element(row.getByText("Device model")).toBeVisible()
  expect(row.getByText("Unknown field").elements()).toHaveLength(0)
  await expect.element(page.getByTestId("mask-ghost_field").getByText("Unknown field")).toBeVisible()
  await page.getByRole("button", { name: "Add a mask" }).click()
  const options = [...document.querySelectorAll("option")].map((o) => o.textContent)
  expect(options).toContain("Device model (device_model) — Category field")
  expect(options).toContain("Category (category)")
  await page.getByRole("button", { name: "Remove mask on ?" }).click()
  await page.getByRole("button", { name: "Save access rules" }).click()
  await expect.poll(() => made.calls.put.length).toBe(1)
  expect(made.calls.put[0]!.body.masks).toEqual([mask, GHOST_MASK])
  await expect.poll(() => axeViolations()).toEqual([])
})

// ---------------------------------------------------------------- review of PR #1333

it("a published field added to another category can be removed before publishing, and is not sent", async () => {
  const { calls } = await open(state())
  await rail("Network").click()
  await addField("device_model")
  await page.getByRole("button", { name: "Edit device_model" }).click()
  expect(page.getByText(/Published fields can't be retired or deleted/).elements()).toHaveLength(0)
  await page.getByRole("checkbox", { name: "Required" }).click()
  expect(page.getByText("Tickets already in this category are not changed. They can still be edited without it.").elements()).toHaveLength(0)
  await page.getByRole("button", { name: "Remove device_model" }).click()
  await publish().click()
  await expect.poll(() => calls.publish.length).toBe(1)
  expect(sent(calls).categories).toEqual(CATS)
})

it("a new category offers Remove and no Retire", async () => {
  await open(state())
  await page.getByRole("textbox", { name: "Add category" }).fill("Facilities")
  await page.getByRole("button", { name: "Add category" }).click()
  await expect.element(page.getByRole("button", { name: "Remove Facilities" })).toBeVisible()
  expect(page.getByRole("button", { name: /^Retire/ }).elements()).toHaveLength(0)
})

it("where Required is not available, the footer does not say to turn it off", async () => {
  await open(state())
  await page.getByRole("button", { name: "Edit warranty_end" }).click()
  await expect.element(page.getByText("Published fields can't be retired or deleted.", { exact: true })).toBeVisible()
  expect(page.getByText(/Turn Required off to make this field optional/).elements()).toHaveLength(0)
})

const leaveTitle = () => page.getByText("Leave without publishing?")
const accessLink = () => page.getByTestId("categories-tab").getByRole("link", { name: "Access rules" })

it("leaving with unpublished edits asks first: stay keeps them, leave discards them", async () => {
  await open(state())
  await page.getByRole("button", { name: "Retire Hardware" }).click()
  await accessLink().click()
  await expect.element(leaveTitle()).toBeVisible()
  await expect.element(page.getByText("Your unpublished category changes will be lost if you leave this page.")).toBeVisible()
  await expect.poll(() => axeViolations()).toEqual([])
  await page.getByRole("button", { name: "Stay and keep editing" }).click()
  await expect.element(page.getByText(/Hardware is retired/)).toBeVisible()
  await accessLink().click()
  await page.getByRole("button", { name: "Leave and discard" }).click()
  await expect.element(page.getByRole("button", { name: "Save access rules" })).toBeVisible()
})

it("leaving without edits, or after a publish, asks nothing", async () => {
  const { calls } = await open(state())
  await accessLink().click()
  await expect.element(page.getByRole("button", { name: "Save access rules" })).toBeVisible()
  await page.getByRole("link", { name: "Back to the entity type" }).click()
  await page.getByRole("tab", { name: "Categories" }).click()
  await page.getByRole("button", { name: "Retire Hardware" }).click()
  await publish().click()
  await expect.poll(() => calls.publish.length).toBe(1)
  await expect.element(page.getByText("Version 9")).toBeVisible()
  await accessLink().click()
  await expect.element(page.getByRole("button", { name: "Save access rules" })).toBeVisible()
  expect(leaveTitle().elements()).toHaveLength(0)
})

it("a server refusal of a category field with a shared field's name says it is shared", async () => {
  const clash = { format: 1, field: "category", items: { ...ITEMS, Software: { properties: { short_description: { type: "string" } } } } }
  const at = "/definition/categories/items/Software/properties/short_description"
  await open(state({ categories: clash }, { publishError: problem("invalid_definition", [{ pointer: at, rule: "category_field_conflict" }]) }))
  await publish().click()
  await expect.element(page.getByText('"short_description" is already a shared field on this ticket type.')).toBeVisible()
  expect(page.getByText(/Another category defines/).elements()).toHaveLength(0)
})

// ---------------------------------------------------------------- Build 9: the New form and the ticket page

const show = (v: string) => ({ "x-nava-rule": { effect: "SHOW", when: { field: "category", enum: [v] } } })
const BASE = { ...SHARED, properties: { ...SHARED.properties, category: { type: "string", title: "Category", enum: ["hardware", "software"] } } }
const form = (stuck: Record<string, unknown>) => ({ ...BASE, properties: { ...BASE.properties, warranty: { title: "Warranty end", ...stuck, ...show("hardware") }, app_name: { type: "string", title: "App name", ...show("software") } } })
const ALL = ["short_description", "category", "warranty", "app_name"]
const ticketType = (stuck: Record<string, unknown>, over: Partial<FakeType> = {}): FakeType => ({
  key: "incident", name: "Incident", ops: ["read", "create", "write", "internal"], writable: ALL, readable: ALL, schema: BASE, form_schema: form(stuck),
  categories: { format: 1, field: "category", items: { hardware: { required: ["warranty"] }, software: {} } }, ...over,
})

it("New form: a category requiring a field the form can't show says so and blocks; another still submits", async () => {
  const { api, calls } = fakeApi({ types: [ticketType({ type: "array" })] })
  await renderApp(api, "/portal/raise/incident")
  await page.getByLabelText(/^Short description/).fill("Laptop")
  await page.getByLabelText(/^Category/).selectOptions("hardware")
  await expect.element(page.getByRole("alert")).toHaveTextContent('Can\'t submit hardware: "Warranty end" is required, but this form can\'t show it. Choose another category or ask a tenant admin.')
  await expect.element(page.getByRole("button", { name: "Submit request" })).toBeDisabled()
  await expect.poll(() => axeViolations()).toEqual([])
  await page.getByLabelText(/^Category/).selectOptions("software")
  expect(page.getByRole("alert").elements()).toHaveLength(0)
  await page.getByRole("button", { name: "Submit request" }).click()
  await expect.poll(() => calls.create.length).toBe(1)
})

it("New form: an unreadable field is never named", async () => {
  const { api } = fakeApi({ types: [ticketType({ type: "string", format: "uuid" }, { readable: ["short_description", "category", "app_name"], writable: ["short_description", "category", "app_name"] })] })
  await renderApp(api, "/portal/raise/incident")
  await page.getByLabelText(/^Category/).selectOptions("hardware")
  await expect.element(page.getByRole("alert")).toHaveTextContent("Can't submit hardware: this category needs a field that can't be filled in here. Choose another category or ask a tenant admin.")
  expect(document.body.textContent).not.toMatch(/warranty/i)
})

const refused = () => new NavaProblem({ status: 422, code: "validation_failed", title: "refused", detail: "", fields: [{ pointer: "/data/warranty", rule: "required" }] })

async function ticket(over: Partial<FakeType>, data: Record<string, unknown>, ok: boolean) {
  const made = fakeApi({
    types: [ticketType({ type: "string", format: "date-time" }, over)],
    records: [rec(1, data)],
    update: (patch) => {
      if (!ok) throw refused()
      return { ...rec(1, { ...data, ...patch }), version: 2 }
    },
  })
  await renderApp(made.api, `/workspace/tickets/incident/${rec(1).id}`)
  await expect.element(page.getByLabelText(/^Category/)).toBeVisible()
  return made
}

it("ticket page: a refused switch says why, puts the selector back and leaves other fields editable", async () => {
  const { calls } = await ticket({}, { short_description: "Crash", category: "software", app_name: "Books" }, false)
  await page.getByLabelText(/^Category/).selectOptions("hardware")
  await expect.element(page.getByRole("alert")).toHaveTextContent('Can\'t switch to hardware: "Warranty end" is required, and it can\'t be filled in here. Switched back to software.')
  await expect.element(page.getByLabelText(/^Category/)).toHaveValue("software")
  await expect.element(page.getByLabelText(/^App name/)).toBeEnabled()
  expect(calls.update).toHaveLength(1)
  await expect.poll(() => axeViolations()).toEqual([])
})

it("ticket page: with no saved category and an unreadable field, it names neither", async () => {
  await ticket({ readable: ["short_description", "category", "app_name"], writable: ["short_description", "category", "app_name"] }, { short_description: "Crash" }, false)
  await page.getByLabelText(/^Category/).selectOptions("hardware")
  await expect.element(page.getByRole("alert")).toHaveTextContent("Can't switch to hardware: this category needs a field that can't be filled in here. Category left unset.")
  expect(document.body.textContent).not.toMatch(/warranty/i)
})

it("ticket page: returning to a category whose date-time was set aside still saves", async () => {
  const { calls } = await ticket({}, { short_description: "Crash", category: "software" }, true)
  await page.getByLabelText(/^Category/).selectOptions("hardware")
  await expect.element(page.getByLabelText(/^Category/)).toHaveValue("hardware")
  expect(calls.update[0]?.patch).toEqual({ category: "hardware" })
  expect(page.getByRole("alert").elements()).toHaveLength(0)
})

it("New form: a category requiring a read-only field says so and blocks", async () => {
  const { api } = fakeApi({ types: [ticketType({ type: "string", readOnly: true })] })
  await renderApp(api, "/portal/raise/incident")
  await page.getByLabelText(/^Category/).selectOptions("hardware")
  await expect.element(page.getByRole("alert")).toHaveTextContent('Can\'t submit hardware: "Warranty end" is required, but this form can\'t show it. Choose another category or ask a tenant admin.')
  await expect.element(page.getByRole("button", { name: "Submit request" })).toBeDisabled()
})

it("New form: a required uuid the person may read but not write adds no message and does not block", async () => {
  const { api, calls } = fakeApi({ types: [ticketType({ type: "string", format: "uuid" }, { writable: ["short_description", "category", "app_name"] })] })
  await renderApp(api, "/portal/raise/incident")
  await page.getByLabelText(/^Short description/).fill("Laptop")
  await page.getByLabelText(/^Category/).selectOptions("hardware")
  expect(page.getByRole("alert").elements()).toHaveLength(0)
  await expect.element(page.getByRole("button", { name: "Submit request" })).toBeEnabled()
  await page.getByRole("button", { name: "Submit request" }).click()
  await expect.poll(() => calls.create.length).toBe(1)
})

it.each([
  ["may not write", { writable: ["short_description", "category", "app_name"] }, 'Can\'t switch to hardware: "Warranty end" is required, and it can\'t be filled in here. Switched back to software.'],
  ["may not read", { readable: ["short_description", "category", "app_name"], writable: ["short_description", "category", "app_name"] }, "Can't switch to hardware: this category needs a field that can't be filled in here. Switched back to software."],
])("ticket page: a required text field the person %s cannot be filled in here", async (_name, over, text) => {
  const made = fakeApi({ types: [ticketType({ type: "string" }, over)], records: [rec(1, { short_description: "Crash", category: "software" })], update: () => { throw refused() } })
  await renderApp(made.api, `/workspace/tickets/incident/${rec(1).id}`)
  await page.getByLabelText(/^Category/).selectOptions("hardware")
  await expect.element(page.getByRole("alert")).toHaveTextContent(text)
  await expect.element(page.getByLabelText(/^Category/)).toHaveValue("software")
})

it("ticket page: a refused switch drops the category change already waiting for its fields", async () => {
  const two = {
    ...BASE,
    properties: { ...BASE.properties, category: { type: "string", title: "Category", enum: ["hardware", "software", "network"] } },
  }
  const full = {
    ...two,
    properties: { ...two.properties, app_name: { type: "string", title: "App name", ...show("software") }, warranty: { type: "string", format: "date-time", title: "Warranty end", ...show("network") } },
  }
  const made = fakeApi({
    types: [ticketType({}, { schema: two, form_schema: full, categories: { format: 1, field: "category", items: { hardware: {}, software: { required: ["app_name"] }, network: { required: ["warranty"] } } } })],
    records: [rec(1, { short_description: "Crash", category: "hardware" })],
    update: (patch) => {
      throw new NavaProblem({ status: 422, code: "validation_failed", title: "refused", detail: "", fields: [{ pointer: patch.category === "software" ? "/data/app_name" : "/data/warranty", rule: "required" }] })
    },
  })
  await renderApp(made.api, `/workspace/tickets/incident/${rec(1).id}`)
  await page.getByLabelText(/^Category/).selectOptions("software")
  await expect.element(page.getByLabelText(/^App name/)).toHaveAttribute("aria-invalid", "true")
  await page.getByLabelText(/^Category/).selectOptions("network")
  await expect.element(page.getByRole("alert")).toHaveTextContent('Can\'t switch to network: "Warranty end" is required, and it can\'t be filled in here. Switched back to hardware.')
  await expect.element(page.getByLabelText(/^Category/)).toHaveValue("hardware")
  expect(page.getByLabelText(/^App name/).elements()).toHaveLength(0)
  expect(page.getByText("This field is required.").elements()).toHaveLength(0)
  expect(made.calls.update).toHaveLength(2)
})

it("ticket page: completing a waiting category change that is then refused for a field it can't fill drops the whole change", async () => {
  const full = {
    ...BASE,
    properties: { ...BASE.properties, app_name: { type: "string", title: "App name", ...show("software") }, warranty: { type: "string", format: "date-time", title: "Warranty end", ...show("software") } },
  }
  const made = fakeApi({
    types: [ticketType({}, { form_schema: full, categories: { format: 1, field: "category", items: { hardware: {}, software: { required: ["app_name", "warranty"] } } } })],
    records: [rec(1, { short_description: "Crash", category: "hardware" })],
    update: (patch) => {
      // The first refusal names only the field this page can fill, so the change waits for it.
      throw new NavaProblem({ status: 422, code: "validation_failed", title: "refused", detail: "", fields: [{ pointer: "app_name" in patch ? "/data/warranty" : "/data/app_name", rule: "required" }] })
    },
  })
  await renderApp(made.api, `/workspace/tickets/incident/${rec(1).id}`)
  await page.getByLabelText(/^Category/).selectOptions("software")
  await expect.element(page.getByLabelText(/^App name/)).toHaveAttribute("aria-invalid", "true")
  await page.getByLabelText(/^App name/).fill("Books")
  await userEvent.tab()
  await expect.element(page.getByRole("alert")).toHaveTextContent('Can\'t switch to software: "Warranty end" is required, and it can\'t be filled in here. Switched back to hardware.')
  await expect.element(page.getByLabelText(/^Category/)).toHaveValue("hardware")
  expect(page.getByLabelText(/^App name/).elements()).toHaveLength(0)
  expect(made.calls.update).toHaveLength(2)
})

it("after a 412, a failed read keeps the edits, and a second press loads the newer version", async () => {
  const s = state({}, { publishError: conflict() })
  const { calls } = await open(s)
  await page.getByRole("button", { name: "Retire Hardware" }).click()
  await publish().click()
  s.getError = new TypeError("network")
  const load = page.getByRole("button", { name: "Load the latest version" })
  const before = calls.typeGets
  await load.click()
  await expect.poll(() => calls.typeGets).toBeGreaterThan(before)
  await new Promise((r) => setTimeout(r, 200))
  await expect.element(page.getByText(/Hardware is retired/)).toBeVisible()
  await expect.element(load).toBeVisible()
  s.getError = undefined
  s.version = { ...s.version, version: 9 }
  await load.click()
  await expect.element(page.getByText("Version 9")).toBeVisible()
  await expect.element(page.getByRole("button", { name: "Retire Hardware" })).toBeVisible()
  await expect.element(load).not.toBeInTheDocument()
})

it("when the read after a publish fails, the new version and the new category are still shown", async () => {
  const s = state()
  const made = adminApi(s)
  const send = made.api.entityTypes.publish
  made.api.entityTypes.publish = async (key, body, o) => {
    await send(key, body, o)
    s.version = { ...s.version, ...(body.definition as Partial<AdminState["version"]>) }
    const out = await made.api.entityTypes.get(key)
    s.getError = new TypeError("network")
    return out
  }
  await renderApp(made.api, "/admin/types/incident")
  await page.getByRole("tab", { name: "Categories" }).click()
  await page.getByRole("textbox", { name: "Add category" }).fill("Facilities")
  await page.getByRole("button", { name: "Add category" }).click()
  await addField("floor")
  await publish().click()
  await expect.element(page.getByText("Version 9")).toBeVisible()
  await expect.element(rail("Facilities")).toBeVisible()
  await new Promise((r) => setTimeout(r, 200))
  await expect.element(page.getByText("Version 9")).toBeVisible()
  await expect.element(rail("Facilities")).toBeVisible()
  await expect.element(publish()).toBeEnabled()
})

// "constructor" is an allowed category name, and also a member of every plain JavaScript object.
it("a category named constructor can be added", async () => {
  await open(state())
  await page.getByRole("textbox", { name: "Add category" }).fill("constructor")
  await page.getByRole("button", { name: "Add category" }).click()
  await expect.element(page.getByRole("heading", { name: "constructor" })).toBeVisible()
})

it("a type that already has a category named constructor opens", async () => {
  const schema = { ...SHARED, properties: { ...SHARED.properties, category: { type: "string", title: "Category", enum: ["constructor"] } } }
  await open(state({ schema, categories: { format: 1, field: "category", items: { constructor: { properties: { serial: { type: "string" } } } } } }))
  await expect.element(page.getByRole("heading", { name: "constructor" })).toBeVisible()
})
