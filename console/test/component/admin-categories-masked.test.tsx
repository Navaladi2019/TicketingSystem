// TICK-1472 (S61, ADR-015 D7/D8), adversarial: a person who may not read a category field must not learn its key or title
// from the two "can't be filled in" messages, in text, attributes or the live region. The capabilities here are ones the
// server can return: a mask's `write` is inside its `read`, so an unreadable field is never writable.
import { expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { NavaProblem } from "@nava/sdk"

import { fakeApi, INCIDENT_SCHEMA, rec, renderApp, type FakeType } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const show = (v: string) => ({ "x-nava-rule": { effect: "SHOW", when: { field: "category", enum: [v] } } })
const BASE = {
  ...INCIDENT_SCHEMA,
  required: ["short_description"],
  properties: { short_description: INCIDENT_SCHEMA.properties.short_description, category: { type: "string", title: "Category", enum: ["hardware", "software"] } },
}
const SEEN = ["short_description", "category", "asset_ref", "app_name"]

/** `zz_hidden` ("Severance case") is masked; `asset_ref` ("Asset") is readable, and no form can fill it in. */
const type = (hidden: Record<string, unknown>, required: string[], over: Partial<FakeType> = {}): FakeType => ({
  key: "incident", name: "Incident", ops: ["read", "create", "write", "internal"], readable: SEEN, writable: SEEN, schema: BASE,
  form_schema: {
    ...BASE,
    properties: {
      ...BASE.properties,
      zz_hidden: { title: "Severance case", ...hidden, ...show("hardware") },
      asset_ref: { title: "Asset", type: "string", format: "uuid", ...show("hardware") },
      app_name: { type: "string", title: "App name", ...show("software") },
    },
  },
  categories: { format: 1, field: "category", items: { hardware: { required }, software: {} } },
  ...over,
})
const missing = (...keys: string[]) => new NavaProblem({ status: 422, code: "validation_failed", title: "refused", detail: "", fields: keys.map((k) => ({ pointer: `/data/${k}`, rule: "required" })) })
const leaks = () => document.documentElement.outerHTML.match(/zz_hidden|severance/gi) ?? []

const KINDS: [string, Record<string, unknown>][] = [
  ["uuid", { type: "string", format: "uuid" }],
  ["date-time", { type: "string", format: "date-time" }],
  ["array", { type: "array" }],
  ["read-only", { type: "string", readOnly: true }],
  ["text", { type: "string" }],
]

for (const [kind, schema] of KINDS) {
  it(`New form: a masked required ${kind} next to a readable one, only the readable one is named`, async () => {
    const { api } = fakeApi({ types: [type(schema, ["zz_hidden", "asset_ref"])] })
    await renderApp(api, "/portal/raise/incident")
    await page.getByLabelText(/^Category/).selectOptions("hardware")
    await expect.element(page.getByRole("alert")).toHaveTextContent('Can\'t submit hardware: "Asset" is required, but this form can\'t show it. Choose another category or ask a tenant admin.')
    expect(leaks()).toEqual([])
  })

  it(`ticket page: a refused switch over a masked required ${kind} and a readable field names only the readable one`, async () => {
    const { api } = fakeApi({ types: [type(schema, ["zz_hidden", "asset_ref"])], records: [rec(1, { short_description: "Crash", category: "software" })], update: () => { throw missing("zz_hidden", "asset_ref") } })
    await renderApp(api, `/workspace/tickets/incident/${rec(1).id}`)
    await page.getByLabelText(/^Category/).selectOptions("hardware")
    await expect.element(page.getByRole("alert")).toHaveTextContent('Can\'t switch to hardware: "Asset" is required, and it can\'t be filled in here. Switched back to software.')
    await expect.element(page.getByLabelText(/^Category/)).toHaveValue("software")
    expect(leaks()).toEqual([])
  })

  it(`ticket page: a refused switch over only a masked required ${kind} names nothing`, async () => {
    const { api } = fakeApi({ types: [type(schema, ["zz_hidden"])], records: [rec(1, { short_description: "Crash", category: "software" })], update: () => { throw missing("zz_hidden") } })
    await renderApp(api, `/workspace/tickets/incident/${rec(1).id}`)
    await page.getByLabelText(/^Category/).selectOptions("hardware")
    await expect.element(page.getByRole("alert")).toBeVisible()
    await expect.element(page.getByRole("alert")).toHaveTextContent("Can't switch to hardware: this category needs a field that can't be filled in here. Switched back to software.")
    await expect.element(page.getByLabelText(/^Category/)).toHaveValue("software")
    expect(leaks()).toEqual([])
  })

  it(`New form: a masked required ${kind} blocks Submit and names nothing`, async () => {
    const { api, calls } = fakeApi({ types: [type(schema, ["zz_hidden"])], create: () => { throw missing("zz_hidden") } })
    await renderApp(api, "/portal/raise/incident")
    await page.getByLabelText(/^Short description/).fill("Laptop")
    await page.getByLabelText(/^Category/).selectOptions("hardware")
    await expect.element(page.getByRole("alert")).toHaveTextContent("Can't submit hardware: this category needs a field that can't be filled in here. Choose another category or ask a tenant admin.")
    await expect.element(page.getByRole("button", { name: "Submit request" })).toBeDisabled()
    expect(calls.create).toHaveLength(0)
    expect(leaks()).toEqual([])
  })
}

it("missing capabilities name nothing (fails closed)", async () => {
  const { api } = fakeApi({ types: [type({ type: "string", format: "uuid" }, ["zz_hidden"], { readable: [], writable: [] })] })
  await renderApp(api, "/portal/raise/incident")
  await expect.element(page.getByTestId("raise-form").or(page.getByTestId("raise-unsupported")).or(page.getByTestId("raise-no-type"))).toBeVisible()
  expect(leaks()).toEqual([])
})
