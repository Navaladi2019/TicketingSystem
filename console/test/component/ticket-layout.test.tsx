// ADR-014 L4 (TICK-1428): the ticket page follows the layout; a masked field and an all-masked section never reach the DOM.
import { describe, expect, it, vi } from "vitest"
import { page } from "vitest/browser"

import { axeViolations, fakeApi, FULFILLER_TYPE, INCIDENT_SCHEMA, rec, renderApp, type FakeType } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const URL1 = "/workspace/tickets/incident/00000000-0000-4000-8000-000000000001"
const SCHEMA = {
  ...INCIDENT_SCHEMA,
  properties: { ...INCIDENT_SCHEMA.properties, city: { type: "string", title: "City" }, vault: { type: "string", title: "Vault code" }, extra: { type: "string", title: "Extra" } },
}
const layout = {
  format: 1,
  pinned: ["short_description"],
  sections: [
    { key: "where", title: "Where <i>x</i>", fields: ["city"] },
    { key: "hidden", title: "Locked", fields: ["vault"] },
  ],
}
const type: FakeType = { ...FULFILLER_TYPE, schema: SCHEMA, layout, readable: ["short_description", "state", "priority", "requester", "assignee", "assignment_group", "city", "extra"], writable: [] }

describe("ticket page with a layout", () => {
  // The API leaves a masked field out of the record, so the page has no value for `vault`.
  it("draws the pinned bar, sections and Other; drops the masked field and its all-masked section", async () => {
    const records = [{ ...rec(1, { short_description: "Printer", city: "Leeds", extra: "e" }), version: 1 }]
    await renderApp(fakeApi({ types: [type], records }).api, URL1)
    await expect.element(page.getByTestId("pinned-bar")).toBeVisible()
    await expect.poll(() => document.querySelector("[data-testid=pinned-bar]")?.textContent).toContain("Printer")
    await expect.poll(() => document.querySelector("[data-testid=section-where]")?.textContent).toContain("Leeds")
    await expect.poll(() => document.querySelector("[data-testid=section-other]")?.textContent).toContain("Extra")
    expect(document.body.textContent).not.toContain("Vault code")
    expect(document.querySelector('[data-testid="section-hidden"]')).toBeNull()
    expect(document.body.textContent).toContain("Where <i>x</i>")
    expect(document.querySelector("h3 i")).toBeNull()
    expect(await axeViolations()).toEqual([])
  })
})

describe("ticket page: a section whose fields the category hides", () => {
  const show = (v: string) => ({ "x-nava-rule": { effect: "SHOW", when: { field: "category", enum: [v] } } })
  const BASE = { ...INCIDENT_SCHEMA, required: ["short_description"], properties: { short_description: INCIDENT_SCHEMA.properties.short_description, category: { type: "string", title: "Category", enum: ["hardware", "software"] } } }
  const FORM = { ...BASE, properties: { ...BASE.properties, device_model: { type: "string", title: "Device model", ...show("hardware") }, app_name: { type: "string", title: "App name", ...show("software") } } }
  const CATEGORIES = { format: 1, field: "category", items: { hardware: { required: [] }, software: { required: [] } } }
  const ALL = ["short_description", "category", "device_model", "app_name"]
  const typed: FakeType = {
    ...FULFILLER_TYPE, schema: BASE, form_schema: FORM, categories: CATEGORIES, readable: ALL, writable: ALL,
    layout: { format: 1, pinned: [], sections: [{ key: "hw", title: "Hardware", fields: ["device_model"] }, { key: "sw", title: "Software", fields: ["app_name"] }] },
  }

  it("is not drawn, and comes back when the category changes", async () => {
    const records = [{ ...rec(1, { short_description: "Laptop", category: "hardware", device_model: "X1", app_name: "Word" }), version: 1 }]
    await renderApp(fakeApi({ types: [typed], records }).api, URL1)
    await expect.poll(() => document.querySelector("[data-testid=section-hw]")?.textContent).toContain("Device model")
    expect(document.querySelector("[data-testid=section-sw]")).toBeNull()
    await page.getByLabelText("Category", { exact: true }).selectOptions("software")
    await expect.poll(() => document.querySelector("[data-testid=section-sw]")?.textContent).toContain("App name")
    expect(document.querySelector("[data-testid=section-hw]")).toBeNull()
  })
})
