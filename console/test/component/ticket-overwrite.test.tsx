// TICK-1520 review: text typed while a save of the same field runs must never overwrite a colleague's change unasked.
import { afterEach, expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"
import { focusManager } from "@tanstack/react-query"
import { VersionConflict } from "@nava/sdk"

import { fakeApi, rec, renderApp, FULFILLER_TYPE, INCIDENT_SCHEMA, type FakeOver } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))
afterEach(() => focusManager.setFocused(undefined))

const URL1 = "/workspace/tickets/incident/00000000-0000-4000-8000-000000000001"
const settle = () => new Promise((r) => setTimeout(r, 500))
const dialog = () => document.querySelector('[data-testid="conflict-dialog"]')
const ticket = (description: string, version: number) => ({ ...rec(1, { short_description: "A", description }), version })

/** Types "B", lets its save start and hang, then types "C" in the same field. */
async function typeDuringSave(first: () => ReturnType<typeof ticket>) {
  let go = () => {}
  const gate = new Promise<void>((r) => (go = r))
  const over: FakeOver = { types: [FULFILLER_TYPE], records: [ticket("A", 1)] }
  let n = 0
  over.update = async (p) => {
    if (++n > 1) return ticket(String(p.description), 9)
    await gate
    return first()
  }
  const { api, calls } = fakeApi(over)
  await renderApp(api, URL1)
  const d = page.getByLabelText("Description", { exact: true })
  await d.fill("B")
  ;(d.element() as HTMLElement).blur()
  await expect.poll(() => calls.update.length).toBe(1)
  await userEvent.click(d)
  await d.fill("C")
  return { over, calls, go, d }
}

it("the save conflicts and the user discards: the newer text asks again, it does not overwrite", async () => {
  const s = await typeDuringSave(() => {
    s.over.records![0] = ticket("THEIRS", 2)
    throw new VersionConflict({ status: 412, code: "version_conflict", title: "", detail: "" })
  })
  s.go()
  await expect.poll(() => dialog() !== null).toBe(true)
  await settle()
  await page.getByRole("button", { name: "Discard my change" }).click()
  await settle()
  ;(s.d.element() as HTMLElement).blur()
  await settle()
  expect(s.calls.update.map((u) => u.patch)).toEqual([{ description: "B" }])
})

it("the save lands, then a colleague changes the field: the newer text asks, it does not overwrite", async () => {
  const s = await typeDuringSave(() => (s.over.records![0] = ticket("B", 2)))
  s.go()
  await settle()
  s.over.records![0] = ticket("THEIRS", 3)
  const n = s.calls.get
  focusManager.setFocused(false)
  focusManager.setFocused(true)
  await expect.poll(() => s.calls.get).toBeGreaterThan(n)
  await settle()
  ;(s.d.element() as HTMLElement).blur()
  await settle()
  expect(s.calls.update.map((u) => u.patch)).toEqual([{ description: "B" }])
  expect(dialog()).not.toBeNull()
})

it("text typed while the kept value saves is not checked against the old base: the user's own save is no conflict", async () => {
  let go = () => {}
  const gate = new Promise<void>((r) => (go = r))
  const over: FakeOver = { types: [FULFILLER_TYPE], records: [ticket("A", 1)] }
  let n = 0
  over.update = async (p) => {
    n++
    if (n === 1) {
      over.records![0] = ticket("THEIRS", 2)
      throw new VersionConflict({ status: 412, code: "version_conflict", title: "", detail: "" })
    }
    if (n === 2) await gate
    return (over.records![0] = ticket(String(p.description), n + 1))
  }
  const { api, calls } = fakeApi(over)
  await renderApp(api, URL1)
  const d = page.getByLabelText("Description", { exact: true })
  await d.fill("B")
  ;(d.element() as HTMLElement).blur()
  await expect.poll(() => dialog() !== null).toBe(true)
  await page.getByLabelText("Keep mine: B").click()
  await page.getByTestId("conflict-dialog").getByRole("button", { name: "Save", exact: true }).click()
  await expect.poll(() => calls.update.length).toBe(2)
  await expect.poll(dialog).toBeNull()
  await d.fill("C")
  go()
  await settle()
  ;(d.element() as HTMLElement).blur()
  await settle()
  expect(dialog()?.textContent ?? "").toBe("")
  expect(calls.update.map((u) => u.patch)).toEqual([{ description: "B" }, { description: "B" }, { description: "C" }])
})

// The base must keep the stored value's type: a number held as text, or a cleared field held as "", never equals the record.
for (const [label, kept, next] of [["number", "2", "3"], ["cleared", "", "C"]] as const)
  it(`the user's own kept save is no conflict (${label} field)`, async () => {
    let go = () => {}
    const gate = new Promise<void>((r) => (go = r))
    const at = (v: unknown, version: number) => ({ ...rec(1, v === null ? { short_description: "A" } : { short_description: "A", n: v }), version })
    const num = label === "number"
    const schema = { ...INCIDENT_SCHEMA, properties: { ...INCIDENT_SCHEMA.properties, n: { type: num ? "integer" : "string", title: "N" } } }
    const over: FakeOver = { types: [{ ...FULFILLER_TYPE, schema, writable: [...FULFILLER_TYPE.writable!, "n"] }], records: [at(num ? 1 : "A", 1)] }
    let n = 0
    over.update = async (p) => {
      n++
      if (n === 1) {
        over.records![0] = at(num ? 9 : "THEIRS", 2)
        throw new VersionConflict({ status: 412, code: "version_conflict", title: "", detail: "" })
      }
      if (n === 2) await gate
      return (over.records![0] = at(p.n, n + 1))
    }
    const { api, calls } = fakeApi(over)
    await renderApp(api, URL1)
    const d = page.getByLabelText("N", { exact: true })
    await d.fill(kept)
    ;(d.element() as HTMLElement).blur()
    await expect.poll(() => dialog() !== null).toBe(true)
    await page.getByLabelText(/^Keep mine/).click()
    await page.getByTestId("conflict-dialog").getByRole("button", { name: "Save", exact: true }).click()
    await expect.poll(() => calls.update.length).toBe(2)
    await expect.poll(dialog).toBeNull()
    await d.fill(next)
    go()
    await settle()
    ;(d.element() as HTMLElement).blur()
    await settle()
    expect(dialog()?.textContent ?? "").toBe("")
    expect(calls.update.length).toBe(3)
  })
