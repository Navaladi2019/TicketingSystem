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
