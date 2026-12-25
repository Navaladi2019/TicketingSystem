// TICK-1385 security review: adversarial tests of the ticket page. A work note never becomes a public reply, and a
// masked field is in neither the edit form, the conflict dialog nor the history.
import { focusManager } from "@tanstack/react-query"
import { afterEach, describe, expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { VersionConflict } from "@nava/sdk"

import { fakeApi, FULFILLER_TYPE, INCIDENT_SCHEMA, rec, renderApp, type FakeType } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const URL1 = "/workspace/tickets/incident/00000000-0000-4000-8000-000000000001"
const NOTE = "Suspected insider: do not tell the requester"

afterEach(() => {
  vi.useRealTimers()
  focusManager.setFocused(undefined)
})

describe("ticket page security", () => {
  it("a work note being written is never sent as a public reply when the caller loses `internal` on the type", async () => {
    const incident: FakeType = { ...FULFILLER_TYPE, ops: [...FULFILLER_TYPE.ops] }
    // A second type keeps the workspace open (AreaGate), so the page and the draft stay mounted.
    const { api, calls } = fakeApi({ types: [incident, { ...FULFILLER_TYPE, key: "problem", name: "Problem" }], records: [rec(1)] })
    await renderApp(api, URL1)
    await page.getByLabelText("Work note", { exact: true }).click()
    await page.getByLabelText("Write a work note").fill(NOTE)

    // The policy changes; the capabilities are read again when the window gets focus (stale after 60 s).
    incident.ops = ["read", "create", "write"]
    const before = calls.capabilities
    vi.useFakeTimers({ toFake: ["Date"], now: Date.now() + 120_000 })
    focusManager.setFocused(false)
    focusManager.setFocused(true)
    await expect.poll(() => calls.capabilities).toBeGreaterThan(before)
    await expect.element(page.getByLabelText("Work note", { exact: true })).not.toBeInTheDocument()

    const box = document.querySelector<HTMLTextAreaElement>("#ticket-composer")
    box?.focus()
    box?.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", ctrlKey: true, bubbles: true, cancelable: true }))
    await new Promise((r) => setTimeout(r, 500))
    expect(calls.comments.filter((c) => c.visibility !== "internal" && c.body === NOTE)).toEqual([])
  })

  it("a masked field is in neither the edit form, the conflict dialog nor the history", async () => {
    const type: FakeType = {
      ...FULFILLER_TYPE,
      schema: { ...INCIDENT_SCHEMA, properties: { ...INCIDENT_SCHEMA.properties, salary: { type: "string", title: "Salary" } } },
      readable: Object.keys(INCIDENT_SCHEMA.properties),
      writable: [...Object.keys(INCIDENT_SCHEMA.properties), "salary"], // write-only: the mask hides it on read
    }
    const records = [rec(1, { short_description: "Printer on fire", description: "Smoke" })]
    let first = true
    const { api, calls } = fakeApi({
      types: [type],
      records,
      history: [{ at: "2026-12-01T10:00:00Z", actor_id: null, actor_label: null, source: "api", action: "update", changed: ["/data/priority"], before: { priority: 3 }, after: { priority: 1 } }],
      update: (patch) => {
        if (first) {
          first = false
          records[0] = { ...records[0]!, version: 2, data: { short_description: "Printer on fire", description: "Theirs" } }
          throw new VersionConflict({ status: 412, code: "version_conflict", title: "stale", detail: "" })
        }
        return { ...records[0]!, version: 3, data: { ...records[0]!.data, ...patch } }
      },
    })
    await renderApp(api, URL1)
    const field = page.getByLabelText("Description", { exact: true })
    await expect.element(field).toBeVisible()
    expect(document.body.innerText).not.toMatch(/salary/i)
    await field.fill("Mine")
    await field.element().blur()
    await expect.element(page.getByTestId("conflict-dialog")).toBeVisible()
    expect(document.body.innerText).not.toMatch(/salary/i)
    await page.getByLabelText("Keep mine: Mine").click()
    await page.getByRole("button", { name: "Save", exact: true }).click()
    await expect.poll(() => calls.update).toHaveLength(2)
    expect(calls.update[1]!.patch).toEqual({ description: "Mine" }) // the merge sends no key the caller cannot read
    await page.getByRole("tab", { name: "History" }).click()
    await expect.element(page.getByText(/changed Priority/)).toBeVisible()
    expect(document.body.innerText).not.toMatch(/salary/i)
  })

  it("a conflict sends no ticket text to GET /principals: its ids travel in the URL, which proxies log", async () => {
    const secret = "Suspected insider: J. Doe, case 4711"
    const records = [rec(1, { short_description: "Printer on fire", description: "Old confidential text" })]
    const { api, calls } = fakeApi({
      records,
      update: () => {
        records[0] = { ...records[0]!, version: 2, data: { ...records[0]!.data, description: "Theirs" } }
        throw new VersionConflict({ status: 412, code: "version_conflict", title: "stale", detail: "" })
      },
    })
    await renderApp(api, URL1)
    const field = page.getByLabelText("Description", { exact: true })
    await field.fill(secret)
    await field.element().blur()
    await expect.element(page.getByTestId("conflict-dialog")).toBeVisible()
    await new Promise((r) => setTimeout(r, 300))
    expect(calls.principals.flat().filter((id) => !/^[0-9a-f-]{36}$/i.test(id))).toEqual([])
  })
})
