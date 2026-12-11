// TICK-1528, ADR-013-E5: the ticket page draws a blank field the user may read and write, and checks capabilities, then the
// record, before any PATCH that sets a field missing from the latest record. One test per row of E5's Tests table
// (case 11, the canary walk, is the existing ticket-security tests and the canary e2e spec: they stay green).
import { afterEach, describe, expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { focusManager } from "@tanstack/react-query"
import { NavaProblem } from "@nava/sdk"

import { fakeApi, FULFILLER_TYPE, INCIDENT_SCHEMA, rec, renderApp, type FakeOver, type FakeType } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))
afterEach(() => focusManager.setFocused(undefined))

const G1 = "11111111-1111-4111-8111-111111111111"
const G2 = "22222222-2222-4222-8222-222222222222"
const URL1 = "/workspace/tickets/incident/00000000-0000-4000-8000-000000000001"
const settle = (ms = 600) => new Promise((r) => setTimeout(r, ms))
const dialog = () => document.querySelector('[data-testid="conflict-dialog"]')
const notice = () => document.querySelector('[data-testid="ticket-notice"]')?.textContent ?? ""
const me = { groups: [G1, G2], group_paths: [{ id: G1, path: "/service-desk" }, { id: G2, path: "/network" }] }

const SCHEMA = {
  ...INCIDENT_SCHEMA,
  properties: {
    ...INCIDENT_SCHEMA.properties,
    flag: { type: "boolean", title: "Flag" },
    secret: { type: "string", title: "Secret", "x-nava-secret": true },
    wo: { type: "string", title: "Write only", writeOnly: true },
    ruled: { type: "string", title: "Ruled", "x-nava-rule": { effect: "HIDE", when: { field: "priority", const: 3 } } },
  },
}
const ALL = ["short_description", "description", "state", "priority", "requester", "assignee", "assignment_group", "flag", "secret", "wo", "ruled"]
const type = (o: Partial<FakeType> = {}): FakeType => ({ ...FULFILLER_TYPE, schema: SCHEMA, writable: ALL, ...o })
const ticket = (data: Record<string, unknown> = {}, version = 1) => ({ ...rec(1, { short_description: "A", priority: 3, ...data }), version })
const fill = async (label: string, text: string) => {
  const f = page.getByLabelText(label, { exact: true })
  await f.fill(text)
  ;(f.element() as HTMLElement).blur()
}
/** The fetch of a record, counted from the moment the user starts to save. */
function watchGet(api: ReturnType<typeof fakeApi>["api"], on: (n: number) => void | Promise<void>) {
  const orig = api.records.get.bind(api.records)
  const state = { armed: false, n: 0 }
  api.records.get = async (t, i) => {
    const out = await orig(t, i)
    if (state.armed) await on(++state.n)
    return out
  }
  return state
}

describe("E5: blank fields on the ticket page", () => {
  it("1: a blank Description the user may read and write is an empty box; filling it sends one PATCH", async () => {
    const { api, calls } = fakeApi({ me, types: [type()], records: [ticket()] })
    await renderApp(api, URL1)
    await expect.element(page.getByLabelText("Description", { exact: true })).toHaveValue("")
    await fill("Description", "Smoke")
    await expect.poll(() => calls.update).toHaveLength(1)
    expect(calls.update[0]).toMatchObject({ patch: { description: "Smoke" }, version: 1 })
  })

  it("2: clear the Description, then refill it: both save", async () => {
    const { api, calls } = fakeApi({ me, types: [type()], records: [ticket({ description: "Smoke" })] })
    await renderApp(api, URL1)
    await fill("Description", "")
    await expect.poll(() => calls.update).toHaveLength(1)
    expect(calls.update[0]!.patch).toEqual({ description: null })
    await expect.poll(() => calls.update.length).toBe(1)
    await settle()
    await fill("Description", "Again")
    await expect.poll(() => calls.update).toHaveLength(2)
    expect(calls.update[1]!.patch).toEqual({ description: "Again" })
    expect(calls.update[1]!.version).toBe(2)
  })

  const NOT_DRAWN: Array<[string, string, Partial<FakeType>]> = [
    ["not readable", "Description", { readable: ALL.filter((k) => k !== "description") }],
    ["not writable", "Description", { writable: ALL.filter((k) => k !== "description") }],
    ["no write op", "Description", { ops: ["read", "internal"], writable: [] }],
    ["x-nava-secret", "Secret", {}],
    ["writeOnly", "Write only", {}],
    ["hidden by x-nava-rule", "Ruled", {}],
  ]
  for (const [why, label, over] of NOT_DRAWN)
    it(`3: a blank field is not drawn: ${why}`, async () => {
      const { api } = fakeApi({ me, types: [type(over)], records: [ticket()] })
      await renderApp(api, URL1)
      await expect.element(page.getByRole("heading", { level: 1, name: "A" })).toBeVisible()
      await expect.element(page.getByTestId("ticket-details")).toBeVisible()
      expect(document.querySelector(`[data-testid="field-${{ Description: "description", Secret: "secret", "Write only": "wo", Ruled: "ruled" }[label]}"]`)).toBeNull()
    })

  it("3b: the same blank field IS drawn when the x-nava-rule does not hide it", async () => {
    const { api } = fakeApi({ me, types: [type()], records: [ticket({ priority: 1 })] })
    await renderApp(api, URL1)
    await expect.element(page.getByLabelText("Ruled", { exact: true })).toBeVisible()
  })

  it("4: a blank yes/no field is blank, not No; choosing No saves false", async () => {
    const { api, calls } = fakeApi({ me, types: [type()], records: [ticket()] })
    await renderApp(api, URL1)
    const flag = page.getByLabelText("Flag", { exact: true })
    await expect.element(flag).toHaveValue("")
    expect(Array.from(document.querySelectorAll<HTMLOptionElement>("#field-flag option")).map((o) => o.textContent)).toEqual(["", "Yes", "No"])
    await flag.selectOptions("No")
    await expect.poll(() => calls.update).toHaveLength(1)
    expect(calls.update[0]!.patch).toEqual({ flag: false })
  })

  it("5: the policy masks the field while the capabilities are still fresh: no PATCH, field removed, user told", async () => {
    const t = type()
    const { api, calls } = fakeApi({ me, types: [t], records: [ticket()] })
    await renderApp(api, URL1)
    const field = page.getByLabelText("Description", { exact: true })
    await expect.element(field).toBeVisible()
    t.readable = ALL.filter((k) => k !== "description")
    t.writable = ALL.filter((k) => k !== "description")
    await fill("Description", "Smoke")
    await expect.poll(notice).toContain("Description")
    expect(calls.update).toHaveLength(0)
    expect(document.querySelector('[data-testid="field-description"]')).toBeNull()
  })

  it("6a: the same for Assign to me", async () => {
    const t = type()
    const { api, calls } = fakeApi({ me, types: [t], records: [ticket()] })
    await renderApp(api, URL1)
    const button = page.getByRole("button", { name: "Assign to me" })
    await expect.element(button).toBeVisible()
    t.readable = ALL.filter((k) => k !== "assignee")
    t.writable = ALL.filter((k) => k !== "assignee")
    await button.click()
    await expect.poll(notice).not.toBe("")
    expect(calls.update).toHaveLength(0)
  })

  it("6b: the same for the group picker", async () => {
    const t = type()
    const { api, calls } = fakeApi({ me, types: [t], records: [ticket()] })
    await renderApp(api, URL1)
    const select = page.getByLabelText("Group", { exact: true })
    await expect.element(select).toBeVisible()
    t.readable = ALL.filter((k) => k !== "assignment_group")
    t.writable = ALL.filter((k) => k !== "assignment_group")
    await select.selectOptions(G2)
    await expect.poll(notice).not.toBe("")
    expect(calls.update).toHaveLength(0)
  })

  it("7: the same for Keep mine, on a field masked while the user was typing", async () => {
    const t = type()
    const over: FakeOver = { me, types: [t], records: [ticket({ description: "Smoke" })] }
    const { api, calls } = fakeApi(over)
    await renderApp(api, URL1)
    await expect.element(page.getByLabelText("Description", { exact: true })).toBeVisible()
    // Someone saves their own value first, so the user's save (version 1) gets a 412 and the dialog opens.
    over.records![0] = ticket({ description: "Theirs" }, 2)
    await fill("Description", "Mine")
    await expect.poll(dialog).not.toBeNull()
    // The policy masks the field: the record loses it, the capabilities lose it, a poll brings both in.
    t.readable = ALL.filter((k) => k !== "description")
    t.writable = ALL.filter((k) => k !== "description")
    over.records![0] = ticket({}, 3)
    const n = calls.get
    focusManager.setFocused(false)
    focusManager.setFocused(true)
    await expect.poll(() => calls.get).toBeGreaterThan(n)
    await page.getByLabelText("Keep mine: Mine").click()
    const before = calls.update.length
    await page.getByRole("button", { name: "Save", exact: true }).click()
    await expect.poll(notice).not.toBe("")
    expect(calls.update).toHaveLength(before)
  })

  it("8: the field has a value by the time of the check: the conflict dialog, and no PATCH before the user chooses", async () => {
    const over: FakeOver = { me, types: [type()], records: [ticket()] }
    const { api, calls } = fakeApi(over)
    await renderApp(api, URL1)
    await expect.element(page.getByLabelText("Description", { exact: true })).toBeVisible()
    over.records![0] = ticket({ description: "Theirs" }, 2)
    await fill("Description", "Mine")
    await expect.poll(dialog).not.toBeNull()
    expect(calls.update).toHaveLength(0)
  })

  it("9: a poll brings a newer version during the check: the PATCH carries the checked version, gets 412, and the dialog opens", async () => {
    const over: FakeOver = { me, types: [type()], records: [ticket()] }
    const { api, calls } = fakeApi(over)
    // The check's record answer is held; meanwhile a 30 s poll brings in a newer version that changed the same field.
    let release = () => {}
    const gate = new Promise<void>((r) => (release = r))
    const hold = { armed: false, held: false }
    const orig = api.records.get.bind(api.records)
    api.records.get = async (t, i) => {
      const out = await orig(t, i)
      if (hold.armed && !hold.held) {
        hold.held = true
        await gate
      }
      return out
    }
    await renderApp(api, URL1)
    await expect.element(page.getByLabelText("Description", { exact: true })).toBeVisible()
    over.records![0] = ticket({}, 2)
    hold.armed = true
    await fill("Description", "Mine")
    await expect.poll(() => hold.held).toBe(true)
    over.records![0] = ticket({ description: "Theirs" }, 3)
    const n = calls.get
    focusManager.setFocused(false)
    focusManager.setFocused(true)
    await expect.poll(() => calls.get).toBeGreaterThan(n)
    await settle(300)
    release()
    await expect.poll(dialog).not.toBeNull()
    expect(calls.update).toHaveLength(1)
    expect(calls.update[0]).toMatchObject({ patch: { description: "Mine" }, version: 2 })
  })

  it("10: a check request fails: no PATCH, and the typed text is kept", async () => {
    const { api, calls } = fakeApi({ me, types: [type()], records: [ticket()] })
    await renderApp(api, URL1)
    const field = page.getByLabelText("Description", { exact: true })
    await expect.element(field).toBeVisible()
    api.entityTypes.capabilities = async () => {
      throw new NavaProblem({ status: 500, code: "internal", title: "boom", detail: "" })
    }
    await fill("Description", "Smoke")
    await settle()
    expect(calls.update).toHaveLength(0)
    await expect.element(field).toHaveValue("Smoke")
  })

  it("the check's two reads are new requests, one after the other", async () => {
    const order: string[] = []
    const { api, calls } = fakeApi({ me, types: [type()], records: [ticket()] })
    const caps = api.entityTypes.capabilities.bind(api.entityTypes)
    const get = api.records.get.bind(api.records)
    await renderApp(api, URL1)
    await expect.element(page.getByLabelText("Description", { exact: true })).toBeVisible()
    api.entityTypes.capabilities = async (k) => (order.push("caps"), caps(k))
    api.records.get = async (t, i) => (order.push("get"), get(t, i))
    await fill("Description", "Smoke")
    await expect.poll(() => calls.update).toHaveLength(1)
    expect(order.slice(0, 2)).toEqual(["caps", "get"])
  })
})
