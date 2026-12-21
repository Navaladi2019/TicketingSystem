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

// ADR-014 L4: the masks of a type with categories, in both previews.
const PLACED = {
  format: 1,
  pinned: [],
  sections: [
    { key: "main", title: "Main", fields: ["short_description", "category"] },
    { key: "device", title: "Device heading", fields: ["device_model"] },
  ],
  portal: { fields: ["short_description", "category", "device_model"], steps: ["main", "device"] },
}
const openMasked = async (field: string | null, layout: unknown = PLACED) => {
  const masks = field ? [{ field, read: { groups: [], users: [] }, write: { groups: [], users: [] } }] : []
  const made = adminApi({ version: version(layout), access: { version: 1, masks } } as unknown as AdminState)
  await renderApp(made.api, "/admin/types/incident")
  await page.getByRole("tab", { name: "Layout" }).click()
  await expect.element(page.getByTestId("preview-short_description")).toBeVisible()
}
const previewText = () => document.querySelector("[data-testid=preview]")!.textContent ?? ""
const inPreview = (k: string) => document.querySelector(`[data-testid=preview-${k}]`) !== null
const workspace = async () => {
  await page.getByRole("button", { name: "Workspace" }).click()
  await expect.element(page.getByTestId("preview-workspace")).toBeVisible()
}

it("with no mask, both previews draw the category field's section (control for the mask tests)", async () => {
  await openMasked(null)
  expect(previewText()).toContain("Device heading")
  await workspace()
  expect(inPreview("device_model")).toBe(true)
  expect(previewText()).toContain("Device heading")
})

it("a masked category field and its section are in neither preview, whichever category is chosen", async () => {
  await openMasked("device_model")
  for (const mode of ["portal", "workspace"]) {
    if (mode === "workspace") await workspace()
    for (const c of ["software", "hardware"]) {
      await page.elementLocator(document.querySelector("#preview-control-category")!).selectOptions(c)
      await expect.poll(() => document.querySelector("[data-testid=preview-category-hint]")?.textContent, { message: mode }).toContain(c)
      expect(inPreview("device_model"), `${mode} ${c}`).toBe(false)
      expect(previewText(), `${mode} ${c}`).not.toContain("Device")
    }
  }
})

it("a masked category selector: neither preview draws it, its category's fields, or the hint that names a category", async () => {
  await openMasked("category")
  for (const mode of ["portal", "workspace"]) {
    if (mode === "workspace") await workspace()
    expect(inPreview("short_description"), mode).toBe(true)
    expect(inPreview("category"), mode).toBe(false)
    expect(inPreview("device_model"), mode).toBe(false)
    expect(previewText(), mode).not.toMatch(/Device|hardware|software|Previewing category/)
  }
})

it("a selector that is off the portal: the portal preview has no category field and no hint", async () => {
  await openMasked(null, { ...PLACED, portal: { ...PLACED.portal, fields: ["short_description", "device_model"] } })
  expect(inPreview("category")).toBe(false)
  expect(previewText()).not.toMatch(/Device|Previewing category/)
  await workspace()
  expect(inPreview("device_model")).toBe(true)
})

const IMPACT = { impact: { type: "string", title: "Impact", enum: ["low", "high"] }, escalation: { type: "string", title: "Escalation note", "x-nava-rule": { effect: "SHOW", when: { field: "impact", enum: ["high"] } } } }

it("a type without categories: a field with a show rule on another field is always drawn in the preview", async () => {
  const schema = { type: "object", required: [], properties: { short_description: SHARED.short_description, ...IMPACT } }
  const made = adminApi({ version: { version: 4, schema, form_schema: schema, layout: null }, access: null } as unknown as AdminState)
  await renderApp(made.api, "/admin/types/incident")
  await page.getByRole("tab", { name: "Layout" }).click()
  await expect.element(page.getByRole("button", { name: "Publish layout" })).toBeVisible()
  expect(document.querySelector("#preview-control-escalation")).not.toBeNull()
})

it("a type with categories: only category-dependent fields follow the preview category; other rules never hide a field", async () => {
  const props = { ...version(null).form_schema.properties, ...IMPACT }
  await openType({ form_schema: { type: "object", required: ["short_description"], properties: props } })
  expect(document.querySelector("#preview-control-escalation")).not.toBeNull()
  expect(document.querySelector("#preview-control-device_model")).not.toBeNull()
  await page.elementLocator(document.querySelector("#preview-control-category")!).selectOptions("software")
  await expect.poll(() => document.querySelector("#preview-control-device_model")).toBeNull()
  expect(document.querySelector("#preview-control-escalation")).not.toBeNull()
})

it("a field required by a retired category still has to be on the portal", async () => {
  await openType({ categories: { format: 1, field: "category", items: { hardware: { required: [] }, software: { required: ["device_model"], retired: true } } } }, unplacedLayout)
  await expect.poll(() => document.querySelector("[data-testid=row-error-device_model]")?.textContent).toContain("is required in software")
  await expect.element(page.getByRole("button", { name: "Publish layout" })).toBeDisabled()
})

it.each([false, true])("every category retired: the Portal preview draws no category field (selector masked: %s)", async (masked) => {
  const retired = { format: 1, field: "category", items: { hardware: { required: [], retired: true }, software: { required: [], retired: true } } }
  const masks = masked ? [{ field: "category", read: { groups: [], users: [] }, write: { groups: [], users: [] } }] : []
  const made = adminApi({ version: { ...version(PLACED), categories: retired }, access: { version: 1, masks } } as unknown as AdminState)
  await renderApp(made.api, "/admin/types/incident")
  await page.getByRole("tab", { name: "Layout" }).click()
  await expect.element(page.getByTestId("preview-short_description")).toBeVisible()
  expect(inPreview("device_model")).toBe(false)
  expect(previewText()).not.toContain("Device")
})
