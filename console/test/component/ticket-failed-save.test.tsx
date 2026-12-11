import { afterEach, expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { focusManager } from "@tanstack/react-query"
import { NavaProblem } from "@nava/sdk"
import { fakeApi, rec, renderApp, type FakeOver } from "./harness"
vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))
const URL1 = "/workspace/tickets/incident/00000000-0000-4000-8000-000000000001"
afterEach(() => focusManager.setFocused(undefined))

for (const queued of [false, true])
it(`a failed first save is reported (second save queued behind it: ${queued})`, async () => {
  const records = [rec(1, { short_description: "A", description: "Old" })]
  let release = () => {}
  const gate = new Promise<void>((r) => (release = r))
  const { api, calls } = fakeApi({ records, update: async (patch) => {
    if (calls.update.length === 1) { await gate; throw new NavaProblem({ status: 422, code: "record_invalid", title: "invalid", detail: "" }) }
    return { ...records[0]!, version: 2, data: { ...records[0]!.data, ...patch } }
  } })
  await renderApp(api, URL1)
  const a = page.getByLabelText("Short description", { exact: true })
  await a.fill("A2"); a.element().blur()
  await expect.poll(() => calls.update.length).toBe(1)
  if (queued) { const d = page.getByLabelText("Description", { exact: true }); await d.fill("Second"); d.element().blur() }
  release()
  await new Promise((r) => setTimeout(r, 800))
  const kept = (a.element() as HTMLInputElement).value === "A2"
  expect({ calls: calls.update.length, keptOrTold: kept || /not saved|could not|couldn|failed|try again/i.test(document.body.innerText), text: document.querySelector('[role="alert"]')?.textContent, saved: /saved/i.test(document.body.innerText) }).toMatchObject({ keptOrTold: true })
})

it("typing and reverting leaves no stale base", async () => {
  const over: FakeOver = { records: [rec(1, { short_description: "A", description: "Old" })] }
  const { api, calls } = fakeApi(over)
  await renderApp(api, URL1)
  const f = page.getByLabelText("Description", { exact: true })
  await f.fill("x"); await f.fill("Old"); f.element().blur()
  over.records![0] = { ...over.records![0]!, version: 2, data: { short_description: "A", description: "Theirs" } }
  const n = calls.get
  focusManager.setFocused(false); focusManager.setFocused(true)
  await expect.poll(() => calls.get).toBeGreaterThan(n)
  await expect.element(f).toHaveValue("Theirs")
  await f.fill("Mine"); f.element().blur()
  await new Promise((r) => setTimeout(r, 500))
  expect(calls.update.length).toBe(1)
})
