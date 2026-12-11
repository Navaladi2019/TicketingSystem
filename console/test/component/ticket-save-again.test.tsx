// TICK-1528, ADR-013-E6: after a 412 the page runs the E5 check and, if no field is in conflict, saves again once.
// One test per row of E6's Tests table. Cases 3, 7 (partly), 8 and 10 describe what the old code did already; the PR says which.
import { afterEach, describe, expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { focusManager } from "@tanstack/react-query"
import { NavaProblem, VersionConflict } from "@nava/sdk"

import { fakeApi, FULFILLER_TYPE, rec, renderApp, type FakeOver } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))
afterEach(() => focusManager.setFocused(undefined))

const URL1 = "/workspace/tickets/incident/00000000-0000-4000-8000-000000000001"
const settle = (ms = 700) => new Promise((r) => setTimeout(r, ms))
const dialog = () => document.querySelector('[data-testid="conflict-dialog"]')
const notice = () => document.querySelector('[data-testid="ticket-notice"]')?.textContent ?? ""
const ticket = (data: Record<string, unknown> = {}, version = 1, state = "new") => ({ ...rec(1, { short_description: "A", description: "Smoke", priority: 3, ...data }), version, state })
const fill = async (label: string, text: string) => {
  const f = page.getByLabelText(label, { exact: true })
  await f.fill(text)
  ;(f.element() as HTMLElement).blur()
}
const stale = () => new VersionConflict({ status: 412, code: "version_conflict", title: "stale", detail: "" })
const poll = async (calls: { get: number }) => {
  const n = calls.get
  focusManager.setFocused(false)
  focusManager.setFocused(true)
  await expect.poll(() => calls.get).toBeGreaterThan(n)
}
function watchGet(api: ReturnType<typeof fakeApi>["api"], on: (n: number) => void | Promise<void>) {
  const orig = api.records.get.bind(api.records)
  const state = { armed: false, n: 0 }
  api.records.get = async (t, i) => {
    if (!state.armed) return orig(t, i)
    const n = ++state.n
    const out = await orig(t, i) // the answer is read first; `on` may then change the record for the next request
    await on(n)
    return out
  }
  return state
}

describe("E6: save again after a 412 when only other fields changed", () => {
  it("1: another field changed since the page loaded: two PATCHes, the second with the new version, no dialog, both changes kept", async () => {
    const over: FakeOver = { records: [ticket()] }
    const { api, calls } = fakeApi(over)
    await renderApp(api, URL1)
    await expect.element(page.getByLabelText("Description", { exact: true })).toBeVisible()
    over.records![0] = ticket({ priority: 1 }, 2)
    await fill("Description", "Mine")
    await expect.poll(() => calls.update).toHaveLength(2)
    expect(calls.update.map((u) => u.version)).toEqual([1, 2])
    expect(calls.update[1]!.patch).toEqual({ description: "Mine" })
    await settle()
    expect(dialog()).toBeNull()
    expect(over.records![0]!.data).toMatchObject({ description: "Mine", priority: 1 })
  })

  it("2: the same field changed to another value: one PATCH, then the dialog", async () => {
    const over: FakeOver = { records: [ticket()] }
    const { api, calls } = fakeApi(over)
    await renderApp(api, URL1)
    await expect.element(page.getByLabelText("Description", { exact: true })).toBeVisible()
    over.records![0] = ticket({ description: "Theirs" }, 2)
    await fill("Description", "Mine")
    await expect.poll(dialog).not.toBeNull()
    expect(calls.update).toHaveLength(1)
  })

  it("3: the same field changed to the value being saved: no dialog", async () => {
    const over: FakeOver = { records: [ticket()] }
    const { api, calls } = fakeApi(over)
    await renderApp(api, URL1)
    await expect.element(page.getByLabelText("Description", { exact: true })).toBeVisible()
    over.records![0] = ticket({ description: "Mine" }, 2)
    await fill("Description", "Mine")
    await settle()
    expect(dialog()).toBeNull()
    expect(calls.update.length).toBeLessThanOrEqual(2)
  })

  it("4: the ticket changes again between the check and the second save: two PATCHes, then the dialog showing it as it is now", async () => {
    const over: FakeOver = { records: [ticket()] }
    const { api, calls } = fakeApi(over)
    const w = watchGet(api, (n) => {
      if (n === 1) over.records![0] = ticket({ priority: 2 }, 3) // after the check's fetch, before its save
    })
    await renderApp(api, URL1)
    await expect.element(page.getByLabelText("Description", { exact: true })).toBeVisible()
    over.records![0] = ticket({ priority: 1 }, 2)
    w.armed = true
    await fill("Description", "Mine")
    // First get: the check after the first 412 (returns version 2). Then version 3 appears, the second PATCH gets a 412.
    await expect.poll(dialog).not.toBeNull()
    await settle()
    expect(calls.update).toHaveLength(2)
    expect(document.querySelector('[data-testid="conflict-dialog"]')?.textContent).toContain("3")
  })

  it("5a: the field is masked while the user edits it (it was blank): nothing saved, field removed, user told", async () => {
    const t = { ...FULFILLER_TYPE }
    const over: FakeOver = { types: [t], records: [ticket({ description: undefined })] }
    delete over.records![0]!.data.description
    const { api, calls } = fakeApi(over)
    await renderApp(api, URL1)
    await expect.element(page.getByLabelText("Description", { exact: true })).toBeVisible()
    t.readable = Object.keys((FULFILLER_TYPE.schema as { properties: object }).properties).filter((k) => k !== "description")
    t.writable = t.writable!.filter((k) => k !== "description")
    over.records![0] = { ...over.records![0]!, version: 2 }
    await fill("Description", "Mine")
    await expect.poll(notice).toContain("Description")
    expect(calls.update.length).toBeLessThanOrEqual(1)
    expect(calls.update.every((u) => u.version === 1)).toBe(true)
    expect(over.records![0]!.data.description).toBeUndefined()
    expect(document.querySelector('[data-testid="field-description"]')).toBeNull()
  })

  it("5b: the field is masked while the user edits it (it had a value): one PATCH, no dialog, nothing saved, user told", async () => {
    const t = { ...FULFILLER_TYPE }
    const over: FakeOver = { types: [t], records: [ticket()] }
    const { api, calls } = fakeApi(over)
    await renderApp(api, URL1)
    await expect.element(page.getByLabelText("Description", { exact: true })).toBeVisible()
    t.readable = Object.keys((FULFILLER_TYPE.schema as { properties: object }).properties).filter((k) => k !== "description")
    t.writable = t.writable!.filter((k) => k !== "description")
    const gone = ticket({}, 2)
    delete gone.data.description
    over.records![0] = gone
    await fill("Description", "Mine")
    await expect.poll(notice).toContain("Description")
    expect(calls.update).toHaveLength(1)
    expect(dialog()).toBeNull()
    expect(over.records![0]!.data.description).toBeUndefined()
  })

  it("6: the check's fetch fails (404): one PATCH, nothing saved, the typed text is kept", async () => {
    const over: FakeOver = { records: [ticket()] }
    const { api, calls } = fakeApi(over)
    const w = watchGet(api, () => {
      throw new NavaProblem({ status: 404, code: "not_found", title: "gone", detail: "" })
    })
    await renderApp(api, URL1)
    const field = page.getByLabelText("Description", { exact: true })
    await expect.element(field).toBeVisible()
    over.records![0] = ticket({ priority: 1 }, 2)
    w.armed = true
    await fill("Description", "Mine")
    await settle()
    expect(calls.update).toHaveLength(1)
    await expect.element(field).toHaveValue("Mine")
  })

  it("7: Resolve gets a 412 from another field: the reply is posted once and the state saved once", async () => {
    const over: FakeOver = { records: [ticket()] }
    const { api, calls } = fakeApi(over)
    await renderApp(api, URL1)
    await page.getByRole("button", { name: "Resolve", exact: true }).click()
    await page.getByLabelText("Message to the requester").fill("Fixed")
    over.records![0] = ticket({ priority: 1 }, 2)
    await page.getByRole("button", { name: "Resolve ticket" }).click()
    await expect.poll(() => calls.update).toHaveLength(2)
    expect(calls.comments).toHaveLength(1)
    expect(calls.update.filter((u) => u.state === "resolved")).toHaveLength(2) // the refused one and the one that landed
    expect(over.records![0]!.state).toBe("resolved")
    expect(dialog()).toBeNull()
  })

  it("8: two queued saves, the first gets a 412 from another field: both saved, in order", async () => {
    const over: FakeOver = { records: [ticket()] }
    let release = () => {}
    const gate = new Promise<void>((r) => (release = r))
    const log: Array<{ patch: Record<string, unknown>; version: number }> = []
    over.update = async (patch, o) => {
      log.push({ patch, version: o.version })
      const cur = over.records![0]!
      if (log.length === 1) {
        await gate
        over.records![0] = ticket({ priority: 1 }, 2)
        throw stale()
      }
      if (cur.version !== o.version) throw stale()
      return (over.records![0] = { ...cur, version: cur.version + 1, data: { ...cur.data, ...patch } })
    }
    const { api, calls } = fakeApi(over)
    await renderApp(api, URL1)
    await fill("Description", "First")
    await expect.poll(() => calls.update).toHaveLength(1)
    await fill("Short description", "Second")
    release()
    await expect.poll(() => over.records![0]!.data.short_description).toBe("Second")
    expect(over.records![0]!.data).toMatchObject({ description: "First", short_description: "Second", priority: 1 })
    expect(dialog()).toBeNull()
    expect(log.map((l) => Object.keys(l.patch)[0])).toEqual(["description", "description", "short_description"])
  })

  it("9: the state is masked while the dialog is open on a state change; Keep mine sends nothing and tells the user", async () => {
    const t = { ...FULFILLER_TYPE }
    const over: FakeOver = { types: [t], records: [ticket()] }
    const { api, calls } = fakeApi(over)
    await renderApp(api, URL1)
    await expect.element(page.getByLabelText("State", { exact: true })).toBeVisible()
    over.records![0] = ticket({}, 2, "resolved") // someone else resolved it first
    await page.getByLabelText("State", { exact: true }).selectOptions("in_progress")
    await expect.poll(dialog).not.toBeNull()
    t.readable = Object.keys((FULFILLER_TYPE.schema as { properties: object }).properties).filter((k) => k !== "state")
    t.writable = t.writable!.filter((k) => k !== "state")
    over.records![0] = ticket({}, 3, "")
    await poll(calls)
    await page.getByRole("radio", { name: /Keep mine/ }).click()
    const before = calls.update.length
    await page.getByRole("button", { name: "Save", exact: true }).click()
    await expect.poll(notice).not.toBe("")
    expect(calls.update).toHaveLength(before)
  })

  it("10: Undo after another field changed: saved, no dialog", async () => {
    const over: FakeOver = { records: [ticket()] }
    const { api, calls } = fakeApi(over)
    await renderApp(api, URL1)
    await fill("Description", "Flames")
    await expect.poll(() => calls.update).toHaveLength(1)
    await expect.element(page.getByRole("button", { name: "Undo" })).toBeVisible()
    over.records![0] = { ...over.records![0]!, version: 3, data: { ...over.records![0]!.data, priority: 1 } }
    await page.getByRole("button", { name: "Undo" }).click()
    await expect.poll(() => over.records![0]!.data.description).toBe("Smoke")
    expect(dialog()).toBeNull()
    expect(calls.update.map((u) => u.version)).toEqual([1, 2, 3])
  })

  it("11: Undo after the same field changed: the dialog", async () => {
    const over: FakeOver = { records: [ticket()] }
    const { api, calls } = fakeApi(over)
    await renderApp(api, URL1)
    await fill("Description", "Flames")
    await expect.poll(() => calls.update).toHaveLength(1)
    await expect.element(page.getByRole("button", { name: "Undo" })).toBeVisible()
    over.records![0] = { ...over.records![0]!, version: 3, data: { ...over.records![0]!.data, description: "Other" } }
    await page.getByRole("button", { name: "Undo" }).click()
    await expect.poll(dialog).not.toBeNull()
    expect(calls.update).toHaveLength(2)
  })
})
