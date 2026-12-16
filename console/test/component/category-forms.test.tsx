// TICK-1467, S60, ADR-015 D11: the Raise form and the ticket page follow the category.
import { afterEach, describe, expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { focusManager } from "@tanstack/react-query"
import { NavaProblem } from "@nava/sdk"

import { fakeApi, INCIDENT_SCHEMA, rec, renderApp, axeViolations, type FakeType } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))
afterEach(() => focusManager.setFocused(undefined))

const show = (v: string) => ({ "x-nava-rule": { effect: "SHOW", when: { field: "category", enum: [v] } } })
const BASE = {
  ...INCIDENT_SCHEMA,
  required: ["short_description"],
  properties: { short_description: INCIDENT_SCHEMA.properties.short_description, category: { type: "string", title: "Category", enum: ["hardware", "software", "legacy"] } },
}
const FORM = {
  ...BASE,
  properties: { ...BASE.properties, device_model: { type: "string", title: "Device model", ...show("hardware") }, app_name: { type: "string", title: "App name", ...show("software") } },
}
const CATEGORIES = { format: 1, field: "category", items: { hardware: { required: ["device_model"] }, software: {}, legacy: { retired: true } } }
const ALL = ["short_description", "category", "device_model", "app_name"]
const type = (o: Partial<FakeType> = {}): FakeType => ({ key: "incident", name: "Incident", ops: ["read", "create", "write"], writable: ALL, readable: ALL, schema: BASE, form_schema: FORM, categories: CATEGORIES, ...o })
const lab = (name: string) => page.getByLabelText(new RegExp(`^${name}`))
const labels = () => [...document.querySelectorAll("label")].map((l) => l.textContent ?? "")
const choose = async (label: string, value: string) => {
  const el = lab(label).element() as HTMLSelectElement
  await lab(label).selectOptions(value)
  return el
}

describe("Raise form with categories", () => {
  it("picking Hardware shows a required Device model after the shared fields; focus and live region", async () => {
    const { api } = fakeApi({ types: [type()] })
    await renderApp(api, "/portal/raise/incident")
    await expect.element(lab("Category")).toBeVisible()
    expect(labels().join("|")).not.toContain("Device model")
    const sel = lab("Category")
    ;(sel.element() as HTMLElement).focus()
    await sel.selectOptions("hardware")
    await expect.element(lab("Device model")).toBeVisible()
    expect(document.activeElement).toBe(sel.element())
    expect(document.querySelector('[data-testid="category-live"]')?.textContent).toContain("Device model")
    // retired categories are not offered on create
    expect([...(sel.element() as HTMLSelectElement).options].map((o) => o.value)).not.toContain("legacy")
    expect(await axeViolations()).toEqual([])
  })

  it("Hardware without Device model blocks the save; Software sends no device_model", async () => {
    const { api, calls } = fakeApi({ types: [type()] })
    await renderApp(api, "/portal/raise/incident")
    await lab("Short description").fill("Laptop")
    await choose("Category", "hardware")
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.element(page.getByText("Fix the 1 field marked below.")).toBeVisible()
    expect(calls.create).toHaveLength(0)
    await lab("Device model").fill("X1")
    await choose("Category", "software")
    expect(labels().join("|")).not.toContain("Device model")
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.poll(() => calls.create).toHaveLength(1)
    expect(calls.create[0]?.data).toEqual({ short_description: "Laptop", category: "software" })
  })

  it("a field readable but not writable is drawn disabled and never blocks; an unreadable one is absent", async () => {
    const { api, calls } = fakeApi({ types: [type({ writable: ["short_description", "category"], readable: ["short_description", "category", "device_model"] })] })
    await renderApp(api, "/portal/raise/incident")
    await lab("Short description").fill("Laptop")
    await choose("Category", "hardware")
    await expect.element(lab("Device model")).toBeDisabled()
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.poll(() => calls.create).toHaveLength(1)
    expect(calls.create[0]?.data).toEqual({ short_description: "Laptop", category: "hardware" })
  })

  it("a masked Category hides the selector and every category field", async () => {
    const { api } = fakeApi({ types: [type({ readable: ["short_description", "device_model", "app_name"] })] })
    await renderApp(api, "/portal/raise/incident")
    await expect.element(lab("Short description")).toBeVisible()
    expect(labels().join("|")).not.toMatch(/Category|Device model|App name/)
  })

  it("a 422 on a field not drawn shows one general message without its name", async () => {
    const { api } = fakeApi({ types: [type()] })
    api.records.create = async () => {
      throw new NavaProblem({ status: 422, code: "validation_failed", title: "x", detail: "", fields: [{ pointer: "/data/secret_thing", message: "no" }] } as never)
    }
    await renderApp(api, "/portal/raise/incident")
    await lab("Short description").fill("Laptop")
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.element(page.getByRole("alert")).toHaveTextContent("The request could not be submitted. Check your connection and submit again.")
    expect(document.querySelectorAll('[role="alert"]')).toHaveLength(1)
    expect(document.body.textContent).not.toContain("marked below")
    expect(document.body.textContent).not.toContain("secret_thing")
  })

  // E5-1 for a category field that appears after the form opened: its default is in the seed, so it is sent only when changed.
  it.each([
    ["untouched", undefined, {}],
    ["changed", "X2", { device_model: "X2" }],
  ])("a category field with a default, %s, is sent only when changed", async (_, typed, extra) => {
    const form_schema = { ...FORM, properties: { ...FORM.properties, device_model: { ...FORM.properties.device_model, default: "Standard" } } }
    const { api, calls } = fakeApi({ types: [type({ form_schema })] })
    await renderApp(api, "/portal/raise/incident")
    await lab("Short description").fill("Laptop")
    await choose("Category", "hardware")
    await expect.element(lab("Device model")).toHaveValue("Standard")
    if (typed) await lab("Device model").fill(typed)
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.poll(() => calls.create).toHaveLength(1)
    expect(calls.create[0]?.data).toEqual({ short_description: "Laptop", category: "hardware", ...extra })
  })

  it.each([
    ["not drawn for this category", "/data/app_name"],
    ["masked from the caller", "/data/secret_thing"],
  ])("a field_not_writable on a field %s shows the banner once, without its name", async (_, pointer) => {
    const { api } = fakeApi({
      types: [type()],
      create: () => {
        throw new NavaProblem({ status: 422, code: "field_not_writable", title: "x", detail: "", fields: [{ pointer, rule: "mask" }] })
      },
    })
    await renderApp(api, "/portal/raise/incident")
    await lab("Short description").fill("Laptop")
    await choose("Category", "hardware")
    await lab("Device model").fill("X1")
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.element(page.getByRole("alert")).toHaveTextContent("You cannot set one or more fields on this request.")
    expect(document.querySelectorAll('[role="alert"]')).toHaveLength(1)
    expect(document.querySelector("[aria-invalid]")).toBeNull()
    expect(document.body.textContent).not.toMatch(/app_name|App name|secret_thing|could not be submitted/)
  })

  it("the workspace offers the caller's own groups on a type with categories too", async () => {
    const group = { type: "string", format: "uuid", title: "Assignment group" }
    const fields = [...ALL, "assignment_group"]
    const { api } = fakeApi({
      me: { group_paths: [{ id: "11111111-1111-4111-8111-111111111111", path: "/service-desk" }] },
      types: [type({ ops: ["read", "create", "write", "internal"], writable: fields, readable: fields, schema: { ...BASE, properties: { ...BASE.properties, assignment_group: group } }, form_schema: { ...FORM, properties: { ...FORM.properties, assignment_group: group } } })],
    })
    await renderApp(api, "/workspace/new")
    await expect.element(lab("Assignment group")).toBeVisible()
    expect([...(lab("Assignment group").element() as HTMLSelectElement).options].map((o) => o.textContent)).toContain("service-desk")
  })

  it("a type without form_schema draws as before", async () => {
    const { api } = fakeApi({ types: [type({ form_schema: undefined as never, categories: undefined as never })] })
    await renderApp(api, "/portal/raise/incident")
    await expect.element(lab("Short description")).toBeVisible()
    expect(labels().join("|")).not.toContain("Device model")
  })
})

describe("Ticket page with categories", () => {
  const URL1 = "/workspace/tickets/incident/00000000-0000-4000-8000-000000000001"
  it("shows the saved category's fields only, with the set-aside note and the label from form_schema", async () => {
    const { api } = fakeApi({ types: [type({ ops: ["read", "create", "write", "internal"] })], records: [rec(1, { short_description: "A", category: "hardware", device_model: "X1", app_name: "Old" })] })
    await renderApp(api, URL1)
    await expect.element(lab("Device model")).toHaveValue("X1")
    expect(labels().join("|")).not.toContain("App name")
    expect(document.querySelector('[data-testid="category-help"]')?.textContent).toContain("puts this category's fields aside")
  })

  it("a retired saved category stays editable and is offered; with x-nava-immutable the category is locked", async () => {
    const t = type({ ops: ["read", "create", "write", "internal"] })
    const r = rec(1, { short_description: "A", category: "legacy" })
    const open = fakeApi({ types: [t], records: [r] })
    await renderApp(open.api, URL1)
    const sel = lab("Category")
    await expect.element(sel).toBeEnabled()
    expect([...(sel.element() as HTMLSelectElement).options].map((o) => o.textContent)).toContain("legacy (Retired)")
  })

  it("x-nava-immutable on a saved ticket with a category disables it, with the reason and no set-aside note", async () => {
    const base = { ...BASE, properties: { ...BASE.properties, category: { ...BASE.properties.category, "x-nava-immutable": true } } }
    const { api } = fakeApi({ types: [type({ schema: base, form_schema: { ...FORM, properties: { ...FORM.properties, category: base.properties.category } }, ops: ["read", "create", "write", "internal"] })], records: [rec(1, { short_description: "A", category: "hardware" })] })
    await renderApp(api, URL1)
    await expect.element(lab("Category")).toBeDisabled()
    expect(document.querySelector('[data-testid="category-help"]')?.textContent).toBe("The category can't be changed after it is set.")
  })

  it("changing the category sends only the category", async () => {
    const { api, calls } = fakeApi({ types: [type({ ops: ["read", "create", "write", "internal"] })], records: [rec(1, { short_description: "A", category: "hardware", device_model: "X1" })] })
    await renderApp(api, URL1)
    await choose("Category", "software")
    await expect.poll(() => calls.update).toHaveLength(1)
    expect(calls.update[0]?.patch).toEqual({ category: "software" })
  })
})

// ADR-015 D4: a category's required field is enforced on a category change, so the change is refused until it is filled in.
describe("Ticket page: a category change the server refuses", () => {
  const URL1 = "/workspace/tickets/incident/00000000-0000-4000-8000-000000000001"
  const NEEDS_APP = { ...CATEGORIES, items: { ...CATEGORIES.items, software: { required: ["app_name"] } } }
  const problem = (pointer: string, rule: string, code = "validation_failed") => new NavaProblem({ status: 422, code, title: "x", detail: "", fields: [{ pointer, rule }] })
  const setup = async (refuse: (patch: Record<string, unknown>) => NavaProblem | undefined, t = type({ ops: ["read", "create", "write", "internal"], categories: NEEDS_APP })) => {
    const saved = rec(1, { short_description: "A", category: "hardware", device_model: "X1" })
    const { api, calls } = fakeApi({
      types: [t],
      records: [saved],
      update: async (patch) => {
        const refused = refuse(patch)
        if (refused) throw refused
        return { ...saved, version: 2, data: { short_description: "A", ...patch } }
      },
    })
    await renderApp(api, URL1)
    await expect.element(lab("Category")).toBeEnabled()
    return { calls }
  }
  const needsApp = (patch: Record<string, unknown>) => (patch.category === "software" && !patch.app_name ? problem("/data/app_name", "required") : undefined)

  it("draws the new category's fields with the error on the field, then saves category and field together", async () => {
    const { calls } = await setup(needsApp)
    const sel = lab("Category")
    ;(sel.element() as HTMLElement).focus()
    await sel.selectOptions("software")
    await expect.element(lab("App name")).toHaveAttribute("aria-invalid", "true")
    await expect.element(page.getByText("This field is required.")).toBeVisible()
    await expect.element(sel).toHaveValue("software")
    expect(labels().join("|")).not.toContain("Device model")
    expect(document.activeElement).toBe(sel.element())
    await expect.poll(() => document.querySelector('[data-testid="category-live"]')?.textContent).toContain("App name")
    expect(document.body.textContent).not.toContain("The change was not saved")
    await lab("App name").fill("Mail")
    ;(lab("App name").element() as HTMLElement).blur()
    await expect.poll(() => calls.update).toHaveLength(2)
    expect(calls.update[1]?.patch).toEqual({ category: "software", app_name: "Mail" })
    await expect.poll(() => document.querySelector('[data-testid="ticket-toast"]')?.textContent).toContain("Saved")
    await expect.element(lab("App name")).not.toHaveAttribute("aria-invalid")
  })

  it("choosing the saved category again drops the refused change and sends nothing", async () => {
    const { calls } = await setup(needsApp)
    await choose("Category", "software")
    await expect.element(lab("App name")).toBeVisible()
    await choose("Category", "hardware")
    await expect.element(lab("Device model")).toHaveValue("X1")
    expect(labels().join("|")).not.toContain("App name")
    expect(calls.update).toHaveLength(1)
    expect(document.body.textContent).not.toContain("This field is required.")
  })

  it("an error on a field not drawn goes to the summary without its name", async () => {
    await setup(() => problem("/data/secret_thing", "required"))
    await choose("Category", "software")
    await expect.element(page.getByRole("alert")).toHaveTextContent("The change was not saved. Try again.")
    expect(document.body.textContent).not.toContain("secret_thing")
    await expect.element(lab("Category")).toHaveValue("hardware")
  })

  it("a 422 field_immutable shows on the category field", async () => {
    await setup(() => problem("/data/category", "immutable", "field_immutable"))
    await choose("Category", "software")
    await expect.element(lab("Category")).toHaveAttribute("aria-invalid", "true")
    await expect.element(page.getByText("The category can't be changed after it is set.")).toBeVisible()
    await expect.element(lab("Category")).toHaveValue("hardware")
  })
})

// The three cases of the whole-story review: what happens to a category change while it waits for a required field.
describe("Ticket page: while a category change waits", () => {
  const URL1 = "/workspace/tickets/incident/00000000-0000-4000-8000-000000000001"
  const items = { hardware: {}, software: { required: ["app_version"] }, network: {} }
  const fields = [...ALL, "app_version"]
  const select = { type: "string", title: "Category", enum: ["hardware", "software", "network"] }
  const release = { type: "string", title: "Release", ...show("software") }
  const waitingType = type({
    ops: ["read", "create", "write", "internal"],
    writable: fields,
    readable: fields,
    schema: { ...BASE, properties: { ...BASE.properties, category: select } },
    form_schema: { ...FORM, properties: { ...FORM.properties, category: select, app_version: release } },
    categories: { ...CATEGORIES, items },
  })
  const blur = (name: string) => (lab(name).element() as HTMLElement).blur()
  const category = () => (lab("Category").element() as HTMLSelectElement).value
  const open = async () => {
    const records = [rec(1, { short_description: "A", category: "hardware", device_model: "X1" })]
    const { api, calls } = fakeApi({
      types: [waitingType],
      records,
      update: async (patch) => {
        const data: Record<string, unknown> = { ...records[0]!.data, ...patch }
        if (patch.category === "software" && !data.app_version) throw new NavaProblem({ status: 422, code: "validation_failed", title: "x", detail: "", fields: [{ pointer: "/data/app_version", rule: "required" }] })
        if (data.category !== "software" && patch.app_version) throw new NavaProblem({ status: 422, code: "validation_failed", title: "x", detail: "", fields: [{ pointer: "/data/app_version", rule: "not_allowed" }] })
        if (patch.category === "software") delete data.device_model
        records[0] = { ...records[0]!, version: records[0]!.version + 1, data }
        return records[0]!
      },
    })
    await renderApp(api, URL1)
    await expect.element(lab("Category")).toBeEnabled()
    await lab("Category").selectOptions("software")
    await expect.element(lab("Release")).toHaveAttribute("aria-invalid", "true")
    return { records, calls }
  }
  const colleagueChooses = (records: Awaited<ReturnType<typeof open>>["records"]) => {
    records[0] = { ...records[0]!, version: 5, data: { short_description: "A", category: "network" } }
    focusManager.setFocused(false)
    focusManager.setFocused(true)
  }
  const fillRelease = async () => {
    await lab("Release").fill("1")
    blur("Release")
  }

  it("saving another field keeps the waiting category, its typed value and its errors", async () => {
    const { calls } = await open()
    await lab("App name").fill("Mail")
    blur("App name")
    await expect.poll(() => calls.update).toHaveLength(2)
    await lab("Short description").fill("B")
    blur("Short description")
    await expect.poll(() => document.querySelector('[data-testid="ticket-toast"]')?.textContent).toContain("Saved")
    expect(category()).toBe("software")
    await expect.element(lab("App name")).toHaveValue("Mail")
    await expect.element(lab("Release")).toHaveAttribute("aria-invalid", "true")
    await fillRelease()
    await expect.poll(() => calls.update).toHaveLength(4)
    expect(calls.update[3]?.patch).toEqual({ category: "software", app_name: "Mail", app_version: "1" })
  })

  it("a waiting value the user cleared is not sent", async () => {
    const { calls } = await open()
    await lab("App name").fill("Mail")
    blur("App name")
    await expect.poll(() => calls.update).toHaveLength(2)
    await lab("App name").fill("")
    blur("App name")
    await expect.element(lab("App name")).toHaveValue("")
    await fillRelease()
    await expect.poll(() => calls.update).toHaveLength(3)
    expect(calls.update[2]?.patch).toEqual({ category: "software", app_version: "1" })
  })

  const conflict = async () => {
    const opened = await open()
    colleagueChooses(opened.records)
    await expect.poll(() => document.querySelector("h1")?.textContent).toBe("A")
    await new Promise((r) => setTimeout(r, 300))
    await fillRelease()
    await expect.element(page.getByTestId("conflict-dialog")).toBeVisible()
    expect(opened.records[0]!.data.category).toBe("network")
    return opened
  }

  it("a colleague's category change meanwhile is a conflict; choosing theirs drops the whole waiting change", async () => {
    const { calls, records } = await conflict()
    const sent = calls.update.length
    await page.getByRole("radio", { name: /network/ }).click()
    await page.getByRole("button", { name: "Save", exact: true }).click()
    await expect.poll(() => document.querySelector('[role="dialog"]')).toBeNull()
    await expect.element(lab("Category")).toHaveValue("network")
    expect(labels().join("|")).not.toMatch(/Release|App name/)
    expect(calls.update).toHaveLength(sent)
    expect(records[0]!.data).toEqual({ short_description: "A", category: "network" })
    expect(document.querySelectorAll('[role="alert"]')).toHaveLength(0)
    expect(document.querySelector('[data-testid="ticket-notice"]')).toBeNull()
  })

  it("choosing mine in that conflict saves the waiting category with its fields", async () => {
    const { calls, records } = await conflict()
    await page.getByRole("radio", { name: /software/ }).click()
    await page.getByRole("button", { name: "Save", exact: true }).click()
    await expect.poll(() => records[0]!.data.category).toBe("software")
    expect(calls.update.at(-1)?.patch).toEqual({ category: "software", app_version: "1" })
  })
})
