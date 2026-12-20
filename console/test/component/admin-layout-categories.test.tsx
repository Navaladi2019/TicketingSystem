// TICK-1428 (added from TICK-1457): on a type with categories the Layout tab lists shared and category fields.
import { expect, it, vi } from "vitest"
import { page } from "vitest/browser"

import { adminApi, type AdminState } from "./admin-fake"
import { renderApp } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const SHARED = { short_description: { type: "string", title: "Short description" }, category: { type: "string", title: "Category", enum: ["hardware", "software"] } }
const show = (v: string) => ({ "x-nava-rule": { effect: "SHOW", when: { field: "category", enum: [v] } } })
const version = (layout: unknown) => ({
  version: 4,
  schema: { type: "object", required: ["short_description"], properties: SHARED },
  form_schema: { type: "object", required: ["short_description"], properties: { ...SHARED, device_model: { type: "string", title: "Device model", ...show("hardware") } } },
  categories: { format: 1, field: "category", items: { hardware: { required: ["device_model"] }, software: { required: [] } } },
  layout,
})
const open = async (layout: unknown) => {
  const made = adminApi({ version: version(layout), access: null } as unknown as AdminState)
  await renderApp(made.api, "/admin/types/incident")
  await page.getByRole("tab", { name: "Layout" }).click()
  await expect.element(page.getByRole("button", { name: "Publish layout" })).toBeVisible()
  return made
}

it("lists a category field, so an admin can place it and put it on the portal", async () => {
  await open(null)
  expect(document.querySelector("[data-testid=row-short_description]")).not.toBeNull()
  expect(document.querySelector("[data-testid=row-device_model]")).not.toBeNull()
})

it("an unrelated edit keeps a category field that the published layout places", async () => {
  const { calls } = await open({ format: 1, pinned: [], sections: [{ key: "details", title: "Details", fields: ["short_description", "category", "device_model"] }], portal: { fields: ["short_description", "category", "device_model"], steps: ["details"] } })
  await page.getByRole("button", { name: "Pin short_description" }).click()
  await page.getByRole("button", { name: "Publish layout" }).click()
  await expect.poll(() => calls.publish.length).toBe(1)
  const layout = calls.publish[0]!.body.definition.layout
  expect(layout.sections[0].fields).toContain("device_model")
  expect(layout.portal.fields).toContain("device_model")
})

const openType = async (extra: Record<string, unknown>, layout: unknown = null) => {
  const v = { ...version(layout), ...extra }
  const made = adminApi({ version: v, access: null } as unknown as AdminState)
  await renderApp(made.api, "/admin/types/incident")
  await page.getByRole("tab", { name: "Layout" }).click()
  await expect.element(page.getByRole("button", { name: "Publish layout" })).toBeVisible()
  return made
}
const unplacedLayout = { format: 1, pinned: [], sections: [{ key: "details", title: "Details", fields: ["short_description", "category"] }], portal: { fields: ["short_description", "category"], steps: ["details"] } }

it("tags category rows and says where a field is required", async () => {
  await open(null)
  const row = document.querySelector("[data-testid=row-device_model]")!
  expect(row.textContent).toContain("Category field")
  expect(row.textContent).toContain("Required in hardware")
})

it("a required category field under Other is flagged before publish, and its On portal switch is disabled", async () => {
  await open(unplacedLayout)
  await expect.poll(() => document.querySelector("[data-testid=category-blocked]")?.textContent).toContain("1 field required by a category")
  const row = document.querySelector("[data-testid=row-device_model]") as HTMLElement
  expect(row.className).toContain("border-destructive")
  expect(document.querySelector("[data-testid=row-error-device_model]")?.textContent).toContain("Pin it or move it to a section")
  expect((row.querySelector("[role=switch]") as HTMLButtonElement).disabled).toBe(true)
  expect((document.querySelector("[data-testid=row-short_description] [role=switch]") as HTMLButtonElement).disabled).toBe(false)
  await expect.element(page.getByRole("button", { name: "Publish layout" })).toBeDisabled()
})

it("the preview follows its own category choice without changing the layout or the publish", async () => {
  const { calls } = await open(null)
  const hint = () => document.querySelector("[data-testid=preview-category-hint]")?.textContent ?? ""
  await expect.poll(hint).toContain("hardware")
  expect(document.querySelector("#preview-control-device_model")).not.toBeNull()
  await page.elementLocator(document.querySelector("#preview-control-category")!).selectOptions("software")
  await expect.poll(hint).toContain("software")
  expect(document.querySelector("#preview-control-device_model")).toBeNull()
  await expect.element(page.getByRole("button", { name: "Publish layout" })).toBeDisabled()
  expect(calls.publish.length).toBe(0)
})
