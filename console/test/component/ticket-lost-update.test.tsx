import { focusManager } from "@tanstack/react-query"
import { afterEach, expect, it, vi } from "vitest"
import { page } from "vitest/browser"

import { fakeApi, rec, renderApp, type FakeOver } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))
const URL1 = "/workspace/tickets/incident/00000000-0000-4000-8000-000000000001"
afterEach(() => focusManager.setFocused(undefined))

it("control: a stale save of the same field opens the conflict dialog", async () => {
  const over: FakeOver = { records: [rec(1, { short_description: "A", description: "Old" })] }
  const { api } = fakeApi(over)
  await renderApp(api, URL1)
  const f = page.getByLabelText("Description", { exact: true })
  await f.fill("Mine")
  over.records![0] = { ...over.records![0]!, version: 2, data: { short_description: "A", description: "Theirs" } }
  f.element().blur()
  await expect.element(page.getByTestId("conflict-dialog")).toBeVisible()
})

it("a refetch while typing must not turn the save into a silent overwrite", async () => {
  const over: FakeOver = { records: [rec(1, { short_description: "A", description: "Old" })] }
  const { api, calls } = fakeApi(over)
  await renderApp(api, URL1)
  const f = page.getByLabelText("Description", { exact: true })
  await f.fill("Mine")
  over.records![0] = { ...over.records![0]!, version: 2, data: { short_description: "A", description: "Theirs" } }
  const n = calls.get
  focusManager.setFocused(false)
  focusManager.setFocused(true)
  await expect.poll(() => calls.get).toBeGreaterThan(n)
  await new Promise((r) => setTimeout(r, 200))
  f.element().blur()
  await expect.poll(() => calls.update.length).toBe(1)
  await new Promise((r) => setTimeout(r, 300))
  expect(over.records![0]!.data.description).toBe("Theirs")
})

it("an edit left while another save is in flight is not dropped", async () => {
  const records = [rec(1, { short_description: "A", description: "Old" })]
  let release = () => {}
  const gate = new Promise<void>((r) => (release = r))
  let v = 1
  const { api, calls } = fakeApi({ records, update: async (patch) => {
    if (calls.update.length === 1) await gate
    return { ...records[0]!, version: ++v, data: { ...records[0]!.data, ...patch } }
  } })
  await renderApp(api, URL1)
  const a = page.getByLabelText("Short description", { exact: true })
  await a.fill("A2")
  a.element().blur()
  await expect.poll(() => calls.update.length).toBe(1)
  const d = page.getByLabelText("Description", { exact: true })
  await d.fill("Typed during the save")
  d.element().blur()
  release()
  await new Promise((r) => setTimeout(r, 800))
  const kept = calls.update.some((u) => u.patch.description === "Typed during the save") || (d.element() as HTMLTextAreaElement).value === "Typed during the save"
  const told = document.querySelector('[role="alert"]') !== null
  expect(kept || told).toBe(true)
})
