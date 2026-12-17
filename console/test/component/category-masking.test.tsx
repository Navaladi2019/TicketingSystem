// TICK-1456, S60: adversarial masking tests for the forms of a type with categories. The form's starting values cover
// every category's fields, the ones the caller may not read included: none may be sent, shown, announced or named.
import { afterEach, describe, expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { focusManager } from "@tanstack/react-query"
import { NavaProblem } from "@nava/sdk"

import { fakeApi, INCIDENT_SCHEMA, rec, renderApp, type FakeType } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))
afterEach(() => focusManager.setFocused(undefined))

const show = (v: string) => ({ "x-nava-rule": { effect: "SHOW", when: { field: "category", enum: [v] } } })
const BASE = {
  ...INCIDENT_SCHEMA,
  required: ["short_description"],
  properties: {
    short_description: INCIDENT_SCHEMA.properties.short_description,
    cost_centre: { type: "string", title: "Hidden shared", default: "SECRET-SHARED" },
    category: { type: "string", title: "Category", enum: ["hardware", "software"] },
  },
}
// The server refuses a default on a category field (ADR-015 D3); the form must hold without that.
const FORM = {
  ...BASE,
  properties: {
    ...BASE.properties,
    device_model: { type: "string", title: "Device model", ...show("hardware") },
    vault_code: { type: "string", title: "Hidden category field", default: "SECRET-CAT", ...show("hardware") },
    app_name: { type: "string", title: "App name", ...show("software") },
  },
}
const CATEGORIES = { format: 1, field: "category", items: { hardware: { required: ["vault_code"] }, software: {} } }
// A required field the person may not read disables Submit (TICK-1472, the next test): these submit, so none is.
const OPTIONAL = { format: 1, field: "category", items: { hardware: {}, software: {} } }
const READABLE = ["short_description", "category", "device_model", "app_name"]
const OPS = ["read", "create", "write", "internal"] as const
const type = (o: Partial<FakeType> = {}): FakeType => ({ key: "incident", name: "Incident", ops: [...OPS], writable: READABLE, readable: READABLE, schema: BASE, form_schema: FORM, categories: CATEGORIES, ...o }) as FakeType
const lab = (name: string) => page.getByLabelText(new RegExp(`^${name}`))
const LEAK = /SECRET|Hidden shared|Hidden category field|vault_code|cost_centre/
const noLeak = () => {
  const html = document.documentElement.outerHTML
  expect(html).not.toMatch(LEAK)
  for (const c of document.querySelectorAll<HTMLInputElement>("input, textarea, select")) expect(c.value).not.toMatch(LEAK)
}

describe.each([
  ["portal", "/portal/raise/incident"],
  ["workspace", "/workspace/new"],
])("%s create form: a starting value the caller may not read", (_, url) => {
  // "writable": the server's contradictory answer (writable, not readable) must not draw or send the field either.
  it.each([
    ["not writable", READABLE],
    ["writable but not readable", [...READABLE, "cost_centre", "vault_code"]],
  ])("is not sent, shown or announced (%s)", async (_w, writable) => {
    const { api, calls } = fakeApi({ types: [type({ writable, categories: OPTIONAL })] })
    await renderApp(api, url)
    await lab("Short description").fill("Laptop")
    noLeak()
    await lab("Category").selectOptions("hardware")
    await expect.element(lab("Device model")).toBeVisible()
    expect(document.querySelector('[data-testid="category-live"]')?.textContent).toBe("Now shown: Device model.")
    noLeak()
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.poll(() => calls.create).toHaveLength(1)
    expect(calls.create[0]?.data).toEqual({ short_description: "Laptop", category: "hardware" })
  })

  it("a required one blocks Submit with the message that names nothing", async () => {
    const { api, calls } = fakeApi({ types: [type()] })
    await renderApp(api, url)
    await lab("Short description").fill("Laptop")
    await lab("Category").selectOptions("hardware")
    await expect.element(page.getByRole("alert")).toHaveTextContent("Can't submit hardware: this category needs a field that can't be filled in here. Choose another category or ask a tenant admin.")
    await expect.element(page.getByRole("button", { name: "Submit request" })).toBeDisabled()
    expect(calls.create).toHaveLength(0)
    noLeak()
  })

  it.each([
    ["validation_failed", "required"],
    ["field_not_writable", "mask"],
  ])("is not named by a 422 %s", async (code, rule) => {
    const { api } = fakeApi({
      types: [type({ categories: OPTIONAL })],
      create: () => {
        throw new NavaProblem({ status: 422, code, title: "vault_code", detail: "vault_code SECRET", fields: [{ pointer: "/data/vault_code", rule }, { pointer: "/data/cost_centre", rule }] })
      },
    })
    await renderApp(api, url)
    await lab("Short description").fill("Laptop")
    await lab("Category").selectOptions("hardware")
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.element(page.getByRole("alert")).toBeVisible()
    expect(document.querySelector("[aria-invalid]")).toBeNull()
    expect(document.querySelectorAll('[role="alert"]')).toHaveLength(1)
    expect(document.body.textContent, "the refused hidden fields are not counted").not.toContain("marked below")
    noLeak()
  })

  it("a hidden Category with a default neither draws nor sends any category field", async () => {
    const form_schema = { ...FORM, properties: { ...FORM.properties, category: { ...FORM.properties.category, default: "hardware" } } }
    const shared = ["short_description"]
    const { api, calls } = fakeApi({ types: [type({ form_schema, readable: shared, writable: shared })] })
    await renderApp(api, url)
    await lab("Short description").fill("Laptop")
    noLeak()
    expect(document.querySelectorAll("form label")).toHaveLength(1)
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.poll(() => calls.create).toHaveLength(1)
    expect(calls.create[0]?.data).toEqual({ short_description: "Laptop" })
  })
})

describe("ticket page: a category field the caller may not read", () => {
  it("is not drawn, announced or named when the server refuses the move for it", async () => {
    const { api } = fakeApi({
      types: [type()],
      records: [rec(1, { short_description: "A", category: "software", app_name: "Mail" })],
      update: async () => {
        throw new NavaProblem({ status: 422, code: "validation_failed", title: "vault_code", detail: "vault_code", fields: [{ pointer: "/data/vault_code", rule: "required" }, { pointer: "/data/device_model", rule: "required" }] })
      },
    })
    await renderApp(api, "/workspace/tickets/incident/00000000-0000-4000-8000-000000000001")
    await expect.element(lab("App name")).toHaveValue("Mail")
    await lab("Category").selectOptions("hardware")
    // TICK-1472: the person can't fill it in, so the whole change is dropped, without naming it.
    await expect.element(page.getByRole("alert")).toHaveTextContent("Can't switch to hardware: this category needs a field that can't be filled in here. Switched back to software.")
    await expect.element(lab("Category")).toHaveValue("software")
    noLeak()
  })

  it("is not announced while a category change waits for a field the caller may read", async () => {
    const { api } = fakeApi({
      types: [type({ categories: { format: 1, field: "category", items: { hardware: { required: ["device_model"] }, software: {} } } })],
      records: [rec(1, { short_description: "A", category: "software", app_name: "Mail" })],
      update: async () => {
        throw new NavaProblem({ status: 422, code: "validation_failed", title: "refused", detail: "", fields: [{ pointer: "/data/device_model", rule: "required" }] })
      },
    })
    await renderApp(api, "/workspace/tickets/incident/00000000-0000-4000-8000-000000000001")
    await expect.element(lab("App name")).toHaveValue("Mail")
    await lab("Category").selectOptions("hardware")
    await expect.element(lab("Device model")).toHaveAttribute("aria-invalid", "true")
    await expect.poll(() => document.querySelector('[data-testid="category-live"]')?.textContent).toContain("Device model")
    noLeak()
  })
})
