// TICK-1528: the S48 acceptance and TICK-1520 review fixes that ride with ADR-013-E5/E6.
import { afterEach, expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { focusManager } from "@tanstack/react-query"
import { NavaProblem } from "@nava/sdk"

import { fakeApi, FULFILLER_TYPE, rec, renderApp, type FakeOver } from "./harness"
import { resolveTarget, type StateModel } from "../../src/workspace/ticket/data"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))
afterEach(() => focusManager.setFocused(undefined))

const URL1 = "/workspace/tickets/incident/00000000-0000-4000-8000-000000000001"
const settle = (ms = 700) => new Promise((r) => setTimeout(r, ms))
const dialog = () => document.querySelector('[data-testid="conflict-dialog"]')
const notice = () => document.querySelector('[data-testid="ticket-notice"]')?.textContent ?? ""
const ticket = (data: Record<string, unknown> = {}, version = 1, state = "new") => ({ ...rec(1, { short_description: "A", description: "Smoke", ...data }), version, state })

it("Resolve is not offered once the ticket is resolved or closed", async () => {
  const m: StateModel = { states: ["new", "resolved", "closed"], transitions: [{ from: "new", to: "resolved" }, { from: "resolved", to: "closed" }, { from: "closed", to: "resolved" }] }
  expect(resolveTarget(m, "new")).toBe("resolved")
  expect(resolveTarget(m, "resolved")).toBeUndefined()
  expect(resolveTarget(m, "closed")).toBeUndefined()
  const { api } = fakeApi({ records: [ticket({}, 1, "resolved")] })
  await renderApp(api, URL1)
  await expect.element(page.getByRole("heading", { level: 1, name: "A" })).toBeVisible()
  await expect.element(page.getByRole("button", { name: "Resolve", exact: true })).not.toBeInTheDocument()
})

it("a failed save with a second edit of the same field queued behind it opens no conflict dialog", async () => {
  const over: FakeOver = { records: [ticket()] }
  let release = () => {}
  const gate = new Promise<void>((r) => (release = r))
  let n = 0
  over.update = async (patch) => {
    if (++n === 1) {
      await gate
      throw new NavaProblem({ status: 500, code: "internal", title: "boom", detail: "" })
    }
    return (over.records![0] = { ...over.records![0]!, version: 2, data: { ...over.records![0]!.data, ...patch } })
  }
  const { api, calls } = fakeApi(over)
  await renderApp(api, URL1)
  const d = page.getByLabelText("Description", { exact: true })
  await d.fill("B")
  ;(d.element() as HTMLElement).blur()
  await expect.poll(() => calls.update.length).toBe(1)
  await d.fill("C")
  ;(d.element() as HTMLElement).blur()
  release()
  await expect.poll(() => calls.update.length).toBe(2)
  await settle()
  expect(dialog()).toBeNull()
  expect(over.records![0]!.data.description).toBe("C")
})

it("write access lost while typing: the user is told, not left with vanished text", async () => {
  const t = { ...FULFILLER_TYPE }
  const over: FakeOver = { types: [t], records: [ticket()] }
  const { api, calls } = fakeApi(over)
  await renderApp(api, URL1)
  const d = page.getByLabelText("Description", { exact: true })
  await d.fill("typing")
  t.writable = t.writable!.filter((k) => k !== "description")
  over.records![0] = ticket({}, 2)
  const g = calls.get
  focusManager.setFocused(false)
  focusManager.setFocused(true)
  await expect.poll(() => calls.get).toBeGreaterThan(g)
  await expect.poll(notice).toContain("Description")
})

it("a save that hangs: leaving says that a save is still running", async () => {
  const over: FakeOver = { records: [ticket()] }
  const never = new Promise<never>(() => {})
  over.update = () => never
  const { api, calls } = fakeApi(over)
  await renderApp(api, URL1)
  const d = page.getByLabelText("Description", { exact: true })
  await d.fill("B")
  ;(d.element() as HTMLElement).blur()
  await expect.poll(() => calls.update.length).toBe(1)
  await page.getByRole("link", { name: /Back|queue/i }).first().click()
  await expect.element(page.getByTestId("ticket-still-saving")).toBeVisible()
})

const tk = (d: string, version = 1) => ({ ...rec(1, { short_description: "A", description: d }), version, state: "new" })
it("Keep mine saves after an earlier failed save and a colleague's change", async () => {
  const over: FakeOver = { records: [tk("Smoke")] }
  let n = 0
  over.update = async (patch) => {
    if (++n === 1) throw new NavaProblem({ status: 500, code: "internal", title: "boom", detail: "" })
    return (over.records![0] = { ...over.records![0]!, version: 3, data: { ...over.records![0]!.data, ...patch } })
  }
  const { api, calls } = fakeApi(over)
  await renderApp(api, URL1)
  const d = page.getByLabelText("Description", { exact: true })
  await d.fill("Mine"); (d.element() as HTMLElement).blur()
  await expect.poll(() => calls.update.length).toBe(1)
  await new Promise((r) => setTimeout(r, 300))
  over.records![0] = tk("Theirs", 2)
  const g = calls.get
  focusManager.setFocused(false); focusManager.setFocused(true)
  await expect.poll(() => calls.get).toBeGreaterThan(g)
  await new Promise((r) => setTimeout(r, 300))
  ;(d.element() as HTMLElement).focus(); (d.element() as HTMLElement).blur()
  await expect.poll(dialog).not.toBeNull()
  for (let i = 0; i < 3; i++) {
    if (!dialog()) break
    await page.getByLabelText("Keep mine: Mine").click()
    await page.getByRole("button", { name: "Save", exact: true }).click()
    await new Promise((r) => setTimeout(r, 500))
  }
  expect({ patches: calls.update.length, dialog: dialog() !== null }).toEqual({ patches: 2, dialog: false })
})

const tk2 = (data: Record<string, unknown> = {}, version = 1) => ({ ...rec(1, { short_description: "A", description: "A0", ...data }), version })
const blurBase = (l: any) => (l.element() as HTMLElement).blur()
async function failOnceBase() {
  const over: FakeOver = { records: [tk2()] }
  over.update = async () => { throw new NavaProblem({ status: 500, code: "internal", title: "boom", detail: "" }) }
  const { api, calls } = fakeApi(over)
  await renderApp(api, URL1)
  const d = page.getByLabelText("Description", { exact: true })
  await d.fill("B"); blurBase(d)
  await expect.poll(() => calls.update.length).toBe(1)
  await settle(300)
  delete over.update
  return { over, calls, d }
}
async function refocusBase(calls: { get: number }) {
  const n = calls.get
  focusManager.setFocused(false); focusManager.setFocused(true)
  await expect.poll(() => calls.get).toBeGreaterThan(n)
  await settle(200)
}
it("keep mine after an earlier failed save saves", async () => {
  const { over, calls, d } = await failOnceBase()
  over.records![0] = tk2({ description: "Theirs" }, 2)
  await refocusBase(calls)
  await d.fill("B2"); blurBase(d)
  await expect.poll(dialog).not.toBeNull()
  await page.getByRole("radio", { name: /Keep mine/ }).click()
  await page.getByRole("button", { name: "Save", exact: true }).click()
  await settle()
  expect(dialog()).toBeNull()
  expect(over.records![0]!.data.description).toBe("B2")
})
it("after abandoning the failed text, an ordinary later edit opens no dialog", async () => {
  const { over, calls, d } = await failOnceBase()
  await d.fill("A0"); blurBase(d)
  await settle(200)
  over.records![0] = tk2({ description: "X" }, 2)
  await refocusBase(calls)
  await d.fill("Y"); blurBase(d)
  await settle()
  expect(dialog()).toBeNull()
  expect(over.records![0]!.data.description).toBe("Y")
})

it("Resolve dialog open while the ticket becomes resolved: the user is told, nothing is sent", async () => {
  const over: FakeOver = { records: [ticket({}, 1, "in_progress")] }
  const { api, calls } = fakeApi(over)
  await renderApp(api, URL1)
  await page.getByRole("button", { name: "Resolve", exact: true }).click()
  await page.getByLabelText("Message to the requester").fill("Fixed")
  over.records![0] = ticket({}, 2, "resolved")
  const g = calls.get
  focusManager.setFocused(false)
  focusManager.setFocused(true)
  await expect.poll(() => calls.get).toBeGreaterThan(g)
  await settle(300)
  await page.getByRole("button", { name: "Resolve ticket" }).click()
  await expect.poll(notice).toContain("no longer be resolved")
  expect(calls.comments).toHaveLength(0)
  expect(calls.update).toHaveLength(0)
})
