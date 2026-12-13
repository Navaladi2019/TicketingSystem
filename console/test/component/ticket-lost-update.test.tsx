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
  await expect.element(page.getByTestId("conflict-dialog")).toBeVisible()
  await new Promise((r) => setTimeout(r, 300))
  expect(calls.update.length).toBe(0)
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

it("a second edit of the same field during a save is sent after the first, with no false conflict", async () => {
  const records = [rec(1, { short_description: "A", description: "Old" })]
  let release = () => {}
  const gate = new Promise<void>((r) => (release = r))
  let v = 1
  const { api, calls } = fakeApi({ records, update: async (patch) => {
    if (calls.update.length === 1) await gate
    const next = { ...records[0]!, version: ++v, data: { ...records[0]!.data, ...patch } }
    records[0] = next
    return next
  } })
  await renderApp(api, URL1)
  const d = page.getByLabelText("Description", { exact: true })
  await d.fill("One")
  d.element().blur()
  await expect.poll(() => calls.update.length).toBe(1)
  await d.fill("Two")
  d.element().blur()
  release()
  await expect.poll(() => calls.update.length).toBe(2)
  expect(calls.update[1]!.patch.description).toBe("Two")
  await new Promise((r) => setTimeout(r, 300))
  expect(document.querySelector('[data-testid="conflict-dialog"]')).toBeNull()
})

it("Undo after someone else changed the field opens the dialog and sends nothing", async () => {
  const over: FakeOver = { records: [rec(1, { short_description: "A", description: "Old" })] }
  const { api, calls } = fakeApi(over)
  await renderApp(api, URL1)
  const f = page.getByLabelText("Description", { exact: true })
  await f.fill("Mine")
  f.element().blur()
  await expect.poll(() => calls.update.length).toBe(1)
  const saved = over.records![0]!
  over.records![0] = { ...saved, version: saved.version + 1, data: { ...saved.data, description: "Theirs" } }
  const n = calls.get
  focusManager.setFocused(false)
  focusManager.setFocused(true)
  await expect.poll(() => calls.get).toBeGreaterThan(n)
  await new Promise((r) => setTimeout(r, 200))
  await page.getByRole("button", { name: "Undo" }).click()
  await expect.element(page.getByTestId("conflict-dialog")).toBeVisible()
  expect(calls.update.length).toBe(1)
})

it("saving from the conflict dialog after a refresh behind it asks again", async () => {
  const over: FakeOver = { records: [rec(1, { short_description: "A", description: "Old" })] }
  const { api, calls } = fakeApi(over)
  await renderApp(api, URL1)
  const f = page.getByLabelText("Description", { exact: true })
  await f.fill("Mine")
  over.records![0] = { ...over.records![0]!, version: 2, data: { short_description: "A", description: "Theirs" } }
  f.element().blur()
  await expect.element(page.getByTestId("conflict-dialog")).toBeVisible()
  over.records![0] = { ...over.records![0]!, version: 3, data: { short_description: "A", description: "Theirs 2" } }
  const n = calls.get
  focusManager.setFocused(false)
  focusManager.setFocused(true)
  await expect.poll(() => calls.get).toBeGreaterThan(n)
  const sent = calls.update.length // the first save went out stale and got its 412
  await page.getByLabelText(/Mine/).click()
  await page.getByRole("button", { name: "Save" }).click()
  await new Promise((r) => setTimeout(r, 300))
  expect(calls.update.length).toBe(sent)
  await expect.element(page.getByTestId("conflict-dialog")).toBeVisible()
  expect(over.records![0]!.data.description).toBe("Theirs 2")
})

it("typing in a field while its own save runs, then leaving after it is saved, is no conflict", async () => {
  const records = [rec(1, { short_description: "A", description: "Old" })]
  let release = () => {}
  const gate = new Promise<void>((r) => (release = r))
  let v = 1
  const { api, calls } = fakeApi({ records, update: async (patch) => {
    if (calls.update.length === 1) await gate
    const next = { ...records[0]!, version: ++v, data: { ...records[0]!.data, ...patch } }
    records[0] = next
    return next
  } })
  await renderApp(api, URL1)
  const d = page.getByLabelText("Description", { exact: true })
  await d.fill("One")
  d.element().blur()
  await expect.poll(() => calls.update.length).toBe(1)
  await d.fill("Two")
  release()
  await expect.element(page.getByText("Saved")).toBeVisible()
  d.element().blur()
  await expect.poll(() => calls.update.length).toBe(2)
  expect(calls.update[1]!.patch.description).toBe("Two")
  await new Promise((r) => setTimeout(r, 300))
  expect(document.querySelector('[data-testid="conflict-dialog"]')).toBeNull()
})
