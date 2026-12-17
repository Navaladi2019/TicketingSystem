// TICK-1520: the ticket page must not lose a fulfiller's edits (leave guard, refresh, failed save, Resolve, paging, blank numbers).
import { afterEach, expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"
import { focusManager } from "@tanstack/react-query"
import { NavaProblem, VersionConflict } from "@nava/sdk"
import { axeViolations, fakeApi, rec, renderApp, FULFILLER_TYPE, INCIDENT_SCHEMA, type FakeOver } from "./harness"
vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))
const U = "/workspace/tickets/incident/00000000-0000-4000-8000-000000000001"
const G1 = "11111111-1111-4111-8111-111111111111"
const me = { groups: [G1], group_paths: [{ id: G1, path: "/sd" }] }
afterEach(() => focusManager.setFocused(undefined))
const wait = (n: number) => new Promise((r) => setTimeout(r, n))
const base = () => [rec(1, { short_description: "A", description: "Old" })]
const back = () => document.querySelector<HTMLElement>('nav[aria-label] a[href="/workspace"].underline')!
const onQueue = () => !!document.querySelector('[data-testid="area-workspace"]')
const prompt = () => document.querySelector('[data-testid="leave-dialog"]')
const fail = (kind: "412" | "500") => () => {
  throw kind === "412" ? new VersionConflict({ status: 412, code: "version_conflict", title: "", detail: "" }) : new NavaProblem({ status: 500, code: "internal", title: "", detail: "" })
}
const unloadBlocked = () => {
  const e = new Event("beforeunload", { cancelable: true })
  window.dispatchEvent(e)
  return e.defaultPrevented
}

for (const kind of ["412", "500"] as const)
  it(`Back after an edit whose save fails (${kind}): the user is asked, stays, and the text is kept`, async () => {
    const { api } = fakeApi({ me, records: base(), update: fail(kind) })
    await renderApp(api, U)
    const d = page.getByLabelText("Description", { exact: true })
    await d.fill("Mine")
    await userEvent.click(back())
    await expect.poll(() => !!prompt() || kind === "412" && !!document.querySelector('[data-testid="conflict-dialog"]')).toBe(true)
    expect(onQueue()).toBe(false)
    if (kind === "500") {
      await wait(500) // the dialog's open animation
      expect(await axeViolations()).toEqual([])
      await userEvent.keyboard("{Escape}")
      await expect.poll(() => prompt()).toBeNull()
      expect((d.element() as HTMLTextAreaElement).value).toBe("Mine")
    }
  })

it("two saves queued, the first 412: leaving is blocked and the second is not lost", async () => {
  let go = () => {}
  const gate = new Promise<void>((r) => (go = r))
  const { api, calls } = fakeApi({ me, records: base(), update: async () => { await gate; throw new VersionConflict({ status: 412, code: "version_conflict", title: "", detail: "" }) } })
  await renderApp(api, U)
  const s = page.getByLabelText("Short description", { exact: true })
  await s.fill("A2"); s.element().blur()
  await expect.poll(() => calls.update.length).toBe(1)
  await page.getByLabelText("Description", { exact: true }).fill("Mine")
  await userEvent.click(back())
  await wait(200)
  expect(onQueue()).toBe(false)
  go()
  await expect.poll(() => !!document.querySelector('[data-testid="conflict-dialog"]')).toBe(true)
  expect(onQueue()).toBe(false)
})

it("an unsent reply is guarded on in-app Back, and Leave goes ahead", async () => {
  const { api } = fakeApi({ me, records: base() })
  await renderApp(api, U)
  await page.getByLabelText("Write a reply").fill("long reply")
  await userEvent.click(back())
  await expect.poll(() => !!prompt()).toBe(true)
  expect(onQueue()).toBe(false)
  await page.getByRole("button", { name: /^stay/i }).click()
  await expect.poll(() => prompt()).toBeNull()
  expect((document.querySelector("#ticket-composer") as HTMLTextAreaElement).value).toBe("long reply")
  await userEvent.click(back())
  await page.getByRole("button", { name: /^leave/i }).click()
  await expect.poll(onQueue).toBe(true)
})

it("a clean page leaves without a prompt", async () => {
  const { api } = fakeApi({ me, records: base() })
  await renderApp(api, U)
  await expect.element(page.getByLabelText("Write a reply")).toBeVisible()
  await userEvent.click(back())
  await expect.poll(onQueue).toBe(true)
})

it("a save in flight warns on reload; one that succeeds lets Back through without a prompt", async () => {
  let go = () => {}
  const gate = new Promise<void>((r) => (go = r))
  const { api } = fakeApi({ me, records: base(), update: async (p) => { await gate; return { ...base()[0]!, version: 2, data: { ...base()[0]!.data, ...p } } } })
  await renderApp(api, U)
  const d = page.getByLabelText("Description", { exact: true })
  await d.fill("Mine"); d.element().blur()
  await wait(200)
  expect(unloadBlocked()).toBe(true)
  await userEvent.click(back())
  await wait(200)
  expect(prompt()).toBeNull()
  expect(onQueue()).toBe(false)
  go()
  await expect.poll(onQueue).toBe(true)
  expect(prompt()).toBeNull()
})

it("a background refresh keeps a field with unsaved text, and its save reaches the conflict check", async () => {
  const over: FakeOver = { me, records: base() }
  const { api, calls } = fakeApi(over)
  await renderApp(api, U)
  const d = page.getByLabelText("Description", { exact: true })
  await d.fill("Long text I am typing")
  over.records![0] = { ...over.records![0]!, version: 2, data: { short_description: "A" } }
  const n = calls.get
  focusManager.setFocused(false); focusManager.setFocused(true)
  await expect.poll(() => calls.get).toBeGreaterThan(n)
  await wait(300)
  expect((d.element() as HTMLTextAreaElement).value).toBe("Long text I am typing")
  d.element().blur()
  await expect.poll(() => !!document.querySelector('[data-testid="conflict-dialog"]')).toBe(true)
  expect(calls.update.length).toBe(0)
})

it("a field that stops being readable is removed with a notice, never showing its stored value", async () => {
  const over: FakeOver = { me, records: base(), types: [FULFILLER_TYPE] }
  const { api, calls } = fakeApi(over)
  await renderApp(api, U)
  await page.getByLabelText("Description", { exact: true }).fill("typed")
  over.types![0] = { ...FULFILLER_TYPE, readable: ["short_description", "state", "priority", "requester", "assignee", "assignment_group"] }
  over.records![0] = { ...over.records![0]!, version: 2, data: { short_description: "A" } }
  const n = calls.get
  // The capabilities are fresh for a minute: move the clock so the refresh asks for them again.
  const real = Date.now.bind(Date)
  vi.spyOn(Date, "now").mockImplementation(() => real() + 120_000)
  focusManager.setFocused(false); focusManager.setFocused(true)
  await expect.poll(() => calls.get).toBeGreaterThan(n)
  await expect.poll(() => document.querySelector("#field-description")).toBeNull()
  expect(document.querySelector('[data-testid="ticket-notice"]')?.textContent).toMatch(/no longer available/)
  vi.restoreAllMocks()
  expect(document.body.innerText).not.toContain("typed")
})

it("a failed save keeps the typed text; a later retry sends it", async () => {
  let n = 0
  const { api, calls } = fakeApi({ me, records: base(), update: async (p) => { if (++n === 1) throw new NavaProblem({ status: 500, code: "internal", title: "", detail: "" }); return { ...base()[0]!, version: 2, data: { ...base()[0]!.data, ...p } } } })
  await renderApp(api, U)
  const d = page.getByLabelText("Description", { exact: true })
  await d.fill("Mine"); d.element().blur()
  await expect.poll(() => document.querySelector('[role="alert"]')?.textContent ?? "").toMatch(/not saved/)
  expect((d.element() as HTMLTextAreaElement).value).toBe("Mine")
  ;(d.element() as HTMLTextAreaElement).focus(); d.element().blur()
  await expect.poll(() => calls.update.length).toBe(2)
  expect(calls.update[1]!.patch).toEqual({ description: "Mine" })
})

it("the 'not saved' notice goes when Resolve later saves the same field", async () => {
  let n = 0
  const { api } = fakeApi({ me, records: base(), update: async (_p, o) => { if (++n === 1) throw new NavaProblem({ status: 500, code: "internal", title: "", detail: "" }); return { ...base()[0]!, version: 2, state: o.state ?? "new" } } })
  await renderApp(api, U)
  await page.getByLabelText("State").selectOptions("in_progress")
  await expect.poll(() => document.querySelector('[role="alert"]')?.textContent ?? "").toMatch(/not saved/)
  await page.getByRole("button", { name: "Resolve", exact: true }).click()
  await page.getByLabelText("Message to the requester", { exact: false }).fill("done")
  await page.getByRole("button", { name: "Resolve ticket" }).click()
  await expect.poll(() => document.querySelector('[data-testid="resolve-dialog"]')).toBeNull()
  expect(document.body.innerText).not.toMatch(/was not saved/)
})

it("one click on Resolve straight from an edited field opens the dialog, and the edit is saved once", async () => {
  const { api, calls } = fakeApi({ me, records: base(), update: async (p) => { await wait(800); return { ...base()[0]!, version: 2, data: { ...base()[0]!.data, ...p } } } })
  await renderApp(api, U)
  await page.getByLabelText("Description", { exact: true }).fill("Mine")
  await userEvent.click(page.getByRole("button", { name: "Resolve", exact: true }).element())
  await expect.poll(() => !!document.querySelector('[data-testid="resolve-dialog"]')).toBe(true)
  await wait(1000)
  expect(calls.update.length).toBe(1)
})

it("Next clicked twice quickly moves one page", async () => {
  const all = Array.from({ length: 80 }, (_, i) => rec(i + 1))
  // Page 2 is held until both clicks are done: on a timer, a slow host landed it between them, and the second moved on.
  let release!: () => void
  const held = new Promise<void>((r) => (release = r))
  let slow = false
  const { api } = fakeApi({ me, list: async (_t, o) => { if (slow) await held; const f = Number(o?.cursor ?? 0); return { items: all.slice(f, f + 25), next_cursor: f + 25 < 80 ? String(f + 25) : null, total: null, total_state: "unknown" } } })
  await renderApp(api, "/workspace")
  const nx = page.getByRole("button", { name: /next/i })
  await expect.element(nx).toBeVisible(); slow = true
  await nx.click(); await nx.click(); release(); await wait(1500)
  const first = () => document.querySelector('[data-testid="queue-table"]')?.textContent?.match(/INC\d+/)?.[0]
  expect(first()).toBe("INC0026")
  slow = false
  await page.getByRole("button", { name: /prev/i }).click()
  await expect.poll(first).toBe("INC0001")
})

it("blank text in a number field never becomes 0", async () => {
  const schema = { ...INCIDENT_SCHEMA, properties: { ...INCIDENT_SCHEMA.properties, n: { type: "integer", title: "N" } } }
  const { api, calls } = fakeApi({ me, types: [{ ...FULFILLER_TYPE, schema, writable: [...FULFILLER_TYPE.writable!, "n"] }], records: [rec(1, { short_description: "A", n: 5 })] })
  await renderApp(api, U)
  const f = page.getByLabelText("N", { exact: true })
  await f.fill(" "); f.element().blur(); await wait(300)
  expect(calls.update).toEqual([])
})

it("a draft on the hidden Conversation tab still guards leaving", async () => {
  const { api } = fakeApi({ me, records: base() })
  await renderApp(api, U)
  await page.getByLabelText("Write a reply").fill("half a thought")
  await page.getByRole("tab", { name: "History" }).click()
  expect(unloadBlocked()).toBe(true)
  await userEvent.click(back())
  await expect.poll(() => !!prompt()).toBe(true)
  expect(onQueue()).toBe(false)
})

// Review of PR #1260 (Principal Software Engineer, Security).
const V = () => new VersionConflict({ status: 412, code: "version_conflict", title: "", detail: "" })
const leaveOpen = () => !!prompt()
const conflictOpen = () => !!document.querySelector('[data-testid="conflict-dialog"]')

it("Back with a 412: only the conflict dialog shows, and Escape closes the conflict as a discard, and the page stays", async () => {
  const over: FakeOver = { me, records: base(), update: async () => { await wait(300); over.records![0] = { ...base()[0]!, version: 5, data: { short_description: "A", description: "COLLEAGUE" } }; throw V() } }
  const { api } = fakeApi(over)
  await renderApp(api, U)
  await page.getByLabelText("Description", { exact: true }).fill("Mine")
  await userEvent.click(back())
  await expect.poll(conflictOpen).toBe(true)
  await wait(400)
  expect(leaveOpen()).toBe(false)
  await userEvent.keyboard("{Escape}")
  await wait(500)
  expect(onQueue()).toBe(false)
  expect(leaveOpen()).toBe(false)
})

it("a ticket that becomes unavailable does not trap the links", async () => {
  const over: FakeOver = { me, records: base() }
  const { api } = fakeApi(over)
  await renderApp(api, U)
  await page.getByLabelText("Write a reply").fill("x")
  over.getRecord = new NavaProblem({ status: 404, code: "not_found", title: "", detail: "" })
  focusManager.setFocused(false); focusManager.setFocused(true)
  await expect.poll(() => !!document.querySelector('[data-testid="state-not-found"]')).toBe(true)
  const l = document.querySelector<HTMLElement>('a[href="/workspace"]') ?? document.querySelector<HTMLElement>('a[href="/portal"]')
  l!.click()
  await wait(500)
  expect(leaveOpen()).toBe(false)
  expect(document.querySelector('[data-testid="ticket-view"]')).toBeNull()
})

it("after a 412 the user keeps their own value and that save fails: the text stays and Back asks", async () => {
  let n = 0
  const over: FakeOver = { me, records: base(), update: () => { if (++n === 1) { over.records![0] = { ...base()[0]!, version: 5, data: { short_description: "A", description: "COLLEAGUE" } }; throw V() } throw new NavaProblem({ status: 500, code: "internal", title: "", detail: "" }) } }
  const { api } = fakeApi(over)
  await renderApp(api, U)
  const d = page.getByLabelText("Description", { exact: true })
  await d.fill("Mine"); d.element().blur()
  await expect.poll(conflictOpen).toBe(true)
  ;(document.querySelectorAll('[data-testid="conflict-dialog"] input[type=radio]')[1] as HTMLElement).click()
  await page.getByRole("button", { name: /save/i }).click()
  await expect.poll(() => document.querySelector('[role="alert"]')?.textContent ?? "").toMatch(/not saved/)
  expect((d.element() as HTMLTextAreaElement).value).toBe("Mine")
  await userEvent.click(back())
  await expect.poll(leaveOpen).toBe(true)
})

it("after a 412 the user takes the colleague's value: the field is clean and Back goes", async () => {
  const over: FakeOver = { me, records: base(), update: () => { over.records![0] = { ...base()[0]!, version: 5, data: { short_description: "A", description: "COLLEAGUE" } }; throw V() } }
  const { api } = fakeApi(over)
  await renderApp(api, U)
  const d = page.getByLabelText("Description", { exact: true })
  await d.fill("Mine"); d.element().blur()
  await expect.poll(conflictOpen).toBe(true)
  await page.getByRole("button", { name: "Discard my change" }).click()
  await expect.poll(() => (d.element() as HTMLTextAreaElement).value).toBe("COLLEAGUE")
  await userEvent.click(back())
  await expect.poll(onQueue).toBe(true)
})

it("the leave prompt never flashes when the running save succeeds", async () => {
  let go = () => {}
  const gate = new Promise<void>((r) => (go = r))
  const { api } = fakeApi({ me, records: base(), update: async (p) => { await gate; return { ...base()[0]!, version: 2, data: { ...base()[0]!.data, ...p } } } })
  await renderApp(api, U)
  let seen = 0
  new MutationObserver(() => { if (prompt()) seen++ }).observe(document.body, { childList: true, subtree: true })
  await page.getByLabelText("Description", { exact: true }).fill("Mine")
  await userEvent.click(back())
  await wait(200)
  go()
  await expect.poll(onQueue).toBe(true)
  expect(seen).toBe(0)
})
