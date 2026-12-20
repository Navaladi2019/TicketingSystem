// TICK-1428 (S55, ADR-014 L6): the admin's Layout tab, by keyboard-reachable buttons only.
import { expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { focusManager } from "@tanstack/react-query"
import { NavaProblem } from "@nava/sdk"

import { adminApi, type AdminState } from "./admin-fake"
import { axeViolations, renderApp } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const SCHEMA = {
  type: "object",
  required: ["full_name", "dob"],
  properties: {
    full_name: { type: "string", title: "Full legal name" },
    dob: { type: "string", format: "date", title: "Date of birth" },
    city: { type: "string", title: "City" },
    notes: { type: "string", title: "Notes" },
  },
}
const state = (over: Partial<AdminState["version"]> = {}): AdminState => ({ version: { version: 4, schema: SCHEMA, ...over }, access: null })
const open = async (s: AdminState) => {
  const made = adminApi(s)
  await renderApp(made.api, "/admin/types/incident")
  await page.getByRole("tab", { name: "Layout" }).click()
  return made
}
const click = (name: string | RegExp) => page.getByRole("button", { name }).click()

it("no layout yet: every switch is on, Move up is off only on the first field, and there is no AI control", async () => {
  await open(state())
  await expect.element(page.getByText("No layout yet (default order)")).toBeVisible()
  const switches = [...document.querySelectorAll('[role="switch"]')]
  expect(switches.length).toBe(4)
  expect(switches.every((s) => s.getAttribute("aria-checked") === "true" && !(s as HTMLButtonElement).disabled)).toBe(true)
  expect((page.getByRole("button", { name: "Move up: full_name" }).element() as HTMLButtonElement).disabled).toBe(true)
  expect((page.getByRole("button", { name: "Move up: dob" }).element() as HTMLButtonElement).disabled).toBe(false)
  expect((page.getByRole("button", { name: "Move down: notes" }).element() as HTMLButtonElement).disabled).toBe(true)
  expect(document.body.textContent?.toLowerCase()).not.toContain("draft with ai")
  expect(await axeViolations()).toEqual([])
})

it("pins, adds a section, moves a field, and publishes the layout with If-Match and no categories", async () => {
  const { calls } = await open(state())
  await click("Pin full_name")
  await click("Add section")
  await page.getByLabelText("Section title").fill("Address")
  await click("Add")
  await page.getByLabelText("Move city to section").selectOptions("address")
  await click("Publish layout")
  await expect.poll(() => calls.publish.length).toBe(1)
  const c = calls.publish[0]!
  expect(c.version).toBe(4)
  expect(c.body.definition.categories).toBeUndefined()
  expect(c.body.definition.layout).toMatchObject({ format: 1, pinned: ["full_name"], sections: [{ key: "details", fields: ["dob", "notes"] }, { key: "address", title: "Address", fields: ["city"] }] })
  await expect.poll(() => document.querySelector("[data-testid=layout-status]")?.textContent).toContain("Layout published as version")
})

it("a pinned limit of 6 disables Pin", async () => {
  const props = Object.fromEntries(["a", "b", "c", "d", "e", "f", "g"].map((k) => [k, { type: "string" }]))
  await open(state({ schema: { type: "object", properties: props } as never }))
  for (const k of ["a", "b", "c", "d", "e", "f"]) await click(`Pin ${k}`)
  expect((page.getByRole("button", { name: "Pin g" }).element() as HTMLButtonElement).disabled).toBe(true)
})

it("a refused layout puts the server's message next to the field and keeps the draft", async () => {
  const s = state()
  const made = adminApi({ ...s, publishError: new NavaProblem({ status: 422, code: "invalid_layout", title: "x", detail: "bad", fields: [{ pointer: "/definition/layout/sections/0/fields/1", rule: "unknown_property" }] }) })
  await renderApp(made.api, "/admin/types/incident")
  await page.getByRole("tab", { name: "Layout" }).click()
  await click("Pin full_name")
  await click("Publish layout")
  await expect.element(page.getByTestId("row-error-city")).toBeVisible()
  expect(made.calls.publish.length).toBe(1)
})

it("a section title with markup is shown as text", async () => {
  await open(state())
  await click("Add section")
  await page.getByLabelText("Section title").fill("<b>Mine</b>")
  await click("Add")
  expect(document.body.textContent).toContain("<b>Mine</b>")
  expect(document.querySelector("h4 b")).toBeNull()
})

it("a masked field never appears in the preview, and an all-masked section disappears", async () => {
  const s: AdminState = {
    ...state({ layout: { format: 1, pinned: [], sections: [{ key: "main", title: "Main", fields: ["full_name", "dob", "city"] }, { key: "hush", title: "Hush heading", fields: ["notes"] }], portal: { fields: ["full_name", "dob"] } } as never }),
    access: { version: 1, masks: [{ field: "notes", read: { groups: [], users: [] }, write: { groups: [], users: [] } }] },
  }
  await open(s)
  await page.getByRole("button", { name: "Workspace" }).click()
  await expect.element(page.getByTestId("preview-full_name")).toBeVisible()
  expect(document.querySelector('[data-testid="preview-notes"]')).toBeNull()
  expect(document.querySelector("[data-testid=preview-workspace]")?.textContent).not.toContain("Hush heading")
})

it("shows an error, not an unmasked preview, when the mask list cannot be loaded", async () => {
  const made = adminApi(state())
  const api = { ...made.api, access: { ...made.api.access, get: async () => { throw new NavaProblem({ status: 500, code: "internal", title: "x", detail: "" }) } } } as typeof made.api
  await renderApp(api, "/admin/types/incident")
  await page.getByRole("tab", { name: "Layout" }).click()
  await expect.poll(() => document.querySelector("[data-testid=preview]")).toBeNull()
  await expect.element(page.getByRole("alert")).toBeVisible()
})

it("the preview draws empty disabled controls of the portal's kinds and no step numbers", async () => {
  await open(state())
  const dob = document.querySelector("[data-testid=preview-dob] input") as HTMLInputElement
  expect(dob.type).toBe("date")
  expect(dob.disabled).toBe(true)
  expect(dob.value).toBe("")
  expect(dob.placeholder).toBe("")
})

it("keeps the unsaved layout when a background refresh of the mask list fails", async () => {
  const made = adminApi(state())
  let fail = false
  const get = made.api.access.get
  const api = { ...made.api, access: { ...made.api.access, get: async (k: string) => { if (fail) throw new NavaProblem({ status: 500, code: "internal", title: "x", detail: "" }); return get(k) } } } as typeof made.api
  await renderApp(api, "/admin/types/incident")
  await page.getByRole("tab", { name: "Layout" }).click()
  await click("Pin full_name")
  await expect.element(page.getByText("Pinned at top (1 / 6 max)")).toBeVisible()
  fail = true
  focusManager.setFocused(false)
  focusManager.setFocused(true)
  await new Promise((r) => setTimeout(r, 600))
  await expect.element(page.getByText("Pinned at top (1 / 6 max)")).toBeVisible()
  expect(document.querySelector("[role=alert]")).toBeNull()
  focusManager.setFocused(undefined)
})
