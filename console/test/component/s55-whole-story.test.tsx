import { expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { adminApi, type AdminState } from "./admin-fake"
import { fakeApi, renderApp, type FakeType } from "./harness"
vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))
const SHARED = { short_description: { type: "string", title: "Short description" }, category: { type: "string", title: "Category", enum: ["hardware", "software"] } }
const show = (v: string) => ({ "x-nava-rule": { effect: "SHOW", when: { field: "category", enum: [v] } } })
const lay0 = { format: 1, pinned: [], sections: [{ key: "details", title: "Details", fields: ["short_description", "category", "device_model"] }], portal: { fields: ["short_description", "category", "device_model"], steps: ["details"] } }
const ver = () => ({ version: 4, schema: { type: "object", required: ["short_description"], properties: SHARED },
  form_schema: { type: "object", required: ["short_description"], properties: { ...SHARED, device_model: { type: "string", title: "Device model", ...show("hardware") } } },
  categories: { format: 1, field: "category", items: { hardware: { title: "hardware", required: [], properties: { device_model: { type: "string", title: "Device model" } } }, software: { required: [] } } }, layout: lay0 })
const open = async () => {
  const state = { version: ver(), access: null } as unknown as AdminState
  const made = adminApi(state)
  const pub = (made.api as any).entityTypes.publish
  // like the server: stores the layout, the answer has no form_schema
  ;(made.api as any).entityTypes.publish = async (k: string, b: any, o: any) => { const r = await pub(k, b, o); if (b.definition.layout) (state.version as any).layout = b.definition.layout; const { form_schema: _f, ...rest } = { ...r, layout: (state.version as any).layout }; return rest }
  const get = (made.api as any).entityTypes.get
  ;(made.api as any).entityTypes.get = async (...a: any[]) => { await new Promise((r) => setTimeout(r, 150)); return get(...a) }
  await renderApp(made.api, "/admin/types/incident")
  await page.getByRole("tab", { name: "Layout" }).click()
  await expect.element(page.getByRole("button", { name: "Publish layout" })).toBeVisible()
  return { ...made, state }
}
it("A: after a publish the tab is clean and still holds the category field; a 2nd publish keeps it", async () => {
  const { calls } = await open()
  await page.getByRole("button", { name: "Pin short_description" }).click()
  await page.getByRole("button", { name: "Publish layout" }).click()
  await expect.poll(() => calls.publish.length).toBe(1)
  await new Promise((r) => setTimeout(r, 800))
  expect(document.querySelector("[data-testid=section-details] [data-testid=row-device_model]")).not.toBeNull()
  await page.getByRole("button", { name: "Pin category" }).click()
  await page.getByRole("button", { name: "Publish layout" }).click()
  await expect.poll(() => calls.publish.length).toBe(2)
  expect(calls.publish[1]!.body.definition.layout.portal.fields).toContain("device_model")
})
it("B: publishing the layout keeps an unsaved Categories draft", async () => {
  const CH = { ...SHARED, category: { ...SHARED.category, enum: ["Hardware", "Software", "Network"] } }
  const state = { version: { version: 8, schema: { type: "object", required: ["short_description"], properties: CH }, categories: { format: 1, field: "category", items: { Hardware: { properties: { device_model: { type: "string", title: "Device model" } } }, Software: { properties: { device_model: { type: "string", title: "Device model" } } } } } }, access: null } as unknown as AdminState
  const { api, calls } = adminApi(state)
  await renderApp(api, "/admin/types/incident")
  await page.getByRole("tab", { name: "Categories" }).click()
  await page.getByRole("button", { name: "Retire Hardware" }).click()
  await expect.element(page.getByRole("button", { name: "Bring back Hardware" })).toBeVisible()
  await page.getByRole("tab", { name: "Layout" }).click()
  await page.getByRole("button", { name: "Pin short_description" }).click()
  await page.getByRole("button", { name: "Publish layout" }).click()
  await expect.poll(() => calls.publish.length).toBe(1)
  await page.getByRole("tab", { name: "Categories" }).click()
  await new Promise((r) => setTimeout(r, 500))
  await expect.element(page.getByRole("button", { name: "Bring back Hardware" })).toBeVisible()
})
it("B2: publishing categories keeps an unsaved Layout draft", async () => {
  const CH = { ...SHARED, category: { ...SHARED.category, enum: ["Hardware", "Software", "Network"] } }
  const state = { version: { version: 8, schema: { type: "object", required: ["short_description"], properties: CH }, categories: { format: 1, field: "category", items: { Hardware: { properties: {} }, Software: { properties: {} } } } }, access: null } as unknown as AdminState
  const { api, calls } = adminApi(state)
  await renderApp(api, "/admin/types/incident")
  await page.getByRole("tab", { name: "Layout" }).click()
  await page.getByRole("button", { name: "Pin short_description" }).click()
  await expect.element(page.getByRole("button", { name: "Unpin short_description" })).toBeVisible()
  await page.getByRole("tab", { name: "Categories" }).click()
  await page.getByRole("button", { name: "Retire Hardware" }).click()
  await page.getByRole("button", { name: "Publish new version" }).click()
  await expect.poll(() => calls.publish.length).toBe(1)
  await page.getByRole("tab", { name: "Layout" }).click()
  await expect.element(page.getByRole("button", { name: "Unpin short_description" })).toBeVisible()
})
it("C: a draft made on v4 is not sent as If-Match v5 after a background refetch", async () => {
  const { calls, state } = await open()
  await page.getByRole("button", { name: "Pin short_description" }).click()
  ;(state as any).version = { ...ver(), version: 5, layout: { ...lay0, sections: [{ ...lay0.sections[0], title: "By Bob" }] } }
  const now = Date.now; Date.now = () => now() + 120_000
  window.dispatchEvent(new Event("visibilitychange")); document.dispatchEvent(new Event("visibilitychange"))
  await new Promise((r) => setTimeout(r, 1000))
  Date.now = now
  await page.getByRole("button", { name: "Publish layout" }).click()
  await expect.poll(() => calls.publish.length).toBe(1)
  expect(calls.publish[0]!.version).toBe(4)
})
const P = (over: Partial<FakeType>): FakeType => ({ key: "passport", name: "Passport", ops: ["read", "create"], writable: ["a", "flag", "notes"], readable: ["a", "flag", "notes"],
  schema: { type: "object", required: [], properties: { a: { type: "string", title: "Alpha" }, flag: { type: "boolean", title: "Flag" }, notes: { type: "string", title: "Notes" } } },
  layout: { format: 1, pinned: [], sections: [{ key: "s", title: "S", fields: ["a"] }], portal: { fields: ["a"], steps: ["s"] } }, ...over }) as FakeType
const noFields = async () => {
  await expect.poll(() => document.querySelector("[data-testid=raise-no-fields]")?.textContent).toContain("This request type cannot be raised here")
  expect(document.querySelector("[data-testid=raise-no-fields]")!.textContent).toContain("Ask a tenant admin to make it available for you.")
  expect(document.querySelector("form")).toBeNull()
  expect(document.body.textContent).not.toContain("Submit request")
  expect(document.body.textContent).not.toContain("Alpha")
}
it("D: every portal field masked shows the no-fields panel, no form and no Submit", async () => {
  const made = fakeApi({ me: { group_paths: [] }, types: [P({ readable: ["notes"] })] })
  await renderApp(made.api, "/portal/raise/passport")
  await noFields()
})
it("D2: a layout with no portal field shows the no-fields panel", async () => {
  const made = fakeApi({ me: { group_paths: [] }, types: [P({ layout: { format: 1, pinned: [], sections: [{ key: "s", title: "S", fields: ["a"] }], portal: { fields: [] } } })] })
  await renderApp(made.api, "/portal/raise/passport")
  await noFields()
})
it("E: a Yes/No field that is not on the portal is not sent", async () => {
  const made = fakeApi({ me: { group_paths: [] }, types: [P({})] })
  await renderApp(made.api, "/portal/raise/passport")
  await page.getByLabelText(/Alpha/).fill("x")
  await page.getByRole("button", { name: "Submit request" }).click()
  await expect.poll(() => made.calls.create.length).toBe(1)
  expect(made.calls.create[0]!.data).toEqual({ a: "x" })
})

import { NavaProblem } from "@nava/sdk"
it("F: a server error on a field not drawn does not say a field is marked below", async () => {
  const create = () => { throw new NavaProblem({ status: 422, code: "validation_failed", title: "Invalid", detail: "", fields: [{ pointer: "/data/notes", rule: "required" }] }) }
  const made = fakeApi({ me: { group_paths: [] }, types: [P({})], create })
  await renderApp(made.api, "/portal/raise/passport")
  await page.getByLabelText(/Alpha/).fill("x")
  await page.getByRole("button", { name: "Submit request" }).click()
  await new Promise((r) => setTimeout(r, 500))
  expect(document.body.textContent).not.toContain("marked below")
})
it("G: an optional group that is not on the portal is not sent", async () => {
  const made = fakeApi({ me: { group_paths: [] }, types: [P({ writable: ["a", "site"], readable: ["a", "site"], schema: { type: "object", required: [], properties: { a: { type: "string", title: "Alpha" }, site: { type: "object", title: "Site", required: ["street"], properties: { street: { type: "string", title: "Street" }, gated: { type: "boolean", title: "Gated" } } } } } })] })
  await renderApp(made.api, "/portal/raise/passport")
  await page.getByLabelText(/Alpha/).fill("x")
  await page.getByRole("button", { name: "Submit request" }).click()
  await expect.poll(() => made.calls.create.length).toBe(1)
  expect(made.calls.create[0]!.data).toEqual({ a: "x" })
})
