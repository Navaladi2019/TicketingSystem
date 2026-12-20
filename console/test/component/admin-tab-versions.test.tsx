// TICK-1428: a tab with no unsaved edits follows the newest version by itself; a tab with edits keeps its whole version.
import { NavaProblem } from "@nava/sdk"
import { expect, it, vi } from "vitest"
import { page } from "vitest/browser"

import { adminApi, type AdminState } from "./admin-fake"
import { renderApp } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const PROPS = { short_description: { type: "string", title: "Short description" }, impact: { type: "string", title: "Impact" } }
const at = (version: number, title: string) => ({
  version,
  schema: { type: "object", required: [], properties: PROPS },
  layout: { format: 1, pinned: [], sections: [{ key: "details", title, fields: ["short_description", "impact"] }], portal: { fields: ["short_description", "impact"], steps: ["details"] } },
})
const open = async () => {
  const state = { version: at(4, "Details"), access: null } as unknown as AdminState
  const made = adminApi(state)
  await renderApp(made.api, "/admin/types/incident")
  await page.getByRole("tab", { name: "Layout" }).click()
  await expect.element(page.getByRole("button", { name: "Publish layout" })).toBeVisible()
  return { ...made, state }
}
const someoneElsePublishes = async (state: AdminState) => {
  ;(state as any).version = at(5, "By Bob")
  const now = Date.now
  Date.now = () => now() + 120_000
  document.dispatchEvent(new Event("visibilitychange"))
  window.dispatchEvent(new Event("visibilitychange"))
  await new Promise((r) => setTimeout(r, 800))
  Date.now = now
}
const sections = () => [...document.querySelectorAll("[data-testid^=section-]")].map((e) => e.getAttribute("data-testid"))

it("a Layout tab with no edits moves to the newest version by itself", async () => {
  const { state, calls } = await open()
  await someoneElsePublishes(state)
  expect(calls.typeGets).toBeGreaterThan(1)
  await expect.poll(() => document.querySelector("[data-testid=layout-tab]")?.textContent).toContain("Version 5")
})

it("a Layout tab with edits keeps its draft and its version, and the publish is refused as stale", async () => {
  const { calls, state } = await open()
  await page.getByRole("button", { name: "Pin short_description" }).click()
  await someoneElsePublishes(state)
  expect(calls.typeGets).toBeGreaterThan(1)
  expect(document.querySelector("[data-testid=layout-tab]")?.textContent).toContain("Version 4")
  expect(sections().length).toBeGreaterThan(0)
  ;(state as any).publishError = new NavaProblem({ status: 412, code: "version_conflict", title: "Conflict", detail: "" })
  await page.getByRole("button", { name: "Publish layout" }).click()
  await expect.poll(() => calls.publish.length).toBe(1)
  expect(calls.publish[0]!.version).toBe(4)
  await expect.element(page.getByRole("button", { name: "Unpin short_description" })).toBeVisible()
})

// Bug 3: the Layout tab is never drawn from a publish answer (it has no `form_schema`).
const SH = { short_description: { type: "string", title: "Short description" }, category: { type: "string", title: "Category", enum: ["Hardware", "Software", "Network"] } }
const full = () => ({
  version: 4,
  schema: { type: "object", required: [], properties: SH },
  form_schema: { type: "object", required: [], properties: { ...SH, device_model: { type: "string", title: "Device model", "x-nava-rule": { effect: "SHOW", when: { field: "category", enum: ["Hardware"] } } } } },
  categories: { format: 1, field: "category", items: { Hardware: { properties: {} }, Software: { properties: {} } } },
  layout: null,
})
const afterCategoriesPublish = async (read: "slow" | "fails") => {
  const state = { version: full(), access: null } as unknown as AdminState
  const made = adminApi(state)
  const get = made.api.entityTypes.get
  let gate = false
  made.api.entityTypes.get = async (...a: Parameters<typeof get>) => {
    if (gate) {
      await new Promise((r) => setTimeout(r, 2500))
      if (read === "fails") throw new TypeError("network")
    }
    return get(...a)
  }
  await renderApp(made.api, "/admin/types/incident")
  await page.getByRole("tab", { name: "Categories" }).click()
  await page.getByRole("button", { name: "Retire Hardware" }).click()
  gate = true
  await page.getByRole("button", { name: "Publish new version" }).click()
  await expect.poll(() => made.calls.publish.length).toBe(1)
  await page.getByRole("tab", { name: "Layout" }).click()
  return made
}

it("Layout opened while the read after a Categories publish is slow: no tab until the full read, then it holds the category field", async () => {
  await afterCategoriesPublish("slow")
  expect(document.querySelector("[data-testid=layout-tab]")).toBeNull()
  expect(document.querySelector("#panel-layout [role=status]")).not.toBeNull()
  await expect.poll(() => document.querySelector("[data-testid=row-device_model]"), { timeout: 10_000 }).not.toBeNull()
})

it("Layout opened after a Categories publish whose read fails: no tab and no Publish, an error with a retry", async () => {
  await afterCategoriesPublish("fails")
  await new Promise((r) => setTimeout(r, 3500))
  expect(document.querySelector("[data-testid=layout-tab]")).toBeNull()
  await expect.element(page.getByRole("button", { name: "Try again" })).toBeVisible()
  expect([...document.querySelectorAll("button")].some((b) => b.textContent === "Publish layout")).toBe(false)
})

it("after a Layout publish whose read fails, the published message stays and the tab is replaced by the error", async () => {
  const state = { version: full(), access: null } as unknown as AdminState
  const made = adminApi(state)
  const get = made.api.entityTypes.get
  let fail = false
  made.api.entityTypes.get = async (...a: Parameters<typeof get>) => {
    if (fail) throw new TypeError("network")
    return get(...a)
  }
  await renderApp(made.api, "/admin/types/incident")
  await page.getByRole("tab", { name: "Layout" }).click()
  await page.getByRole("button", { name: "Pin short_description" }).click()
  fail = true
  await page.getByRole("button", { name: "Publish layout" }).click()
  await expect.poll(() => document.querySelector("[data-testid=layout-status]")?.textContent).toContain("Layout published as version 5")
  await new Promise((r) => setTimeout(r, 800))
  expect(document.querySelector("[data-testid=layout-tab]")).toBeNull()
  expect(document.querySelector("[data-testid=layout-status]")?.textContent).toContain("Layout published as version 5")
  await expect.element(page.getByRole("button", { name: "Try again" })).toBeVisible()
})
