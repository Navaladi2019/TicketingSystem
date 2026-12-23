// S48 whole-story security review (TICK-1371): gaps between the queue, the ticket page and its history.
import { afterEach, describe, expect, it, vi } from "vitest"
import { page } from "vitest/browser"

import { fakeApi, FULFILLER_TYPE, INCIDENT_SCHEMA, rec, renderApp, type FakeType } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))
afterEach(() => vi.useRealTimers())

const URL1 = "/workspace/tickets/incident/00000000-0000-4000-8000-000000000001"
const TEXT = "Jane Doe (ward 4, case 4711)"
const settle = () => new Promise((r) => setTimeout(r, 400))
const bad = (calls: { principals: string[][] }) => calls.principals.flat().filter((id) => !/^[0-9a-f-]{36}$/i.test(id))

describe("S48 story security", () => {
  it("the composer stays a work note after a look at the history: the next note is never sent publicly", async () => {
    const { api, calls } = fakeApi({ types: [FULFILLER_TYPE], records: [rec(1)] })
    await renderApp(api, URL1)
    await page.getByLabelText("Work note", { exact: true }).click()
    await page.getByLabelText("Write a work note").fill("Suspected")
    await page.getByRole("tab", { name: "History" }).click()
    await settle()
    await page.getByRole("tab", { name: "Conversation" }).click()
    await settle()
    const box = document.querySelector<HTMLTextAreaElement>("#ticket-composer")!
    await page.elementLocator(box).fill("Suspected insider")
    box.focus()
    box.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", ctrlKey: true, bubbles: true, cancelable: true }))
    await settle()
    expect(calls.comments.filter((c) => c.visibility !== "internal")).toEqual([])
  })

  it("the work note draft survives a look at the history", async () => {
    const { api } = fakeApi({ types: [FULFILLER_TYPE], records: [rec(1)] })
    await renderApp(api, URL1)
    await page.getByLabelText("Work note", { exact: true }).click()
    await page.getByLabelText("Write a work note").fill("Suspected")
    await page.getByRole("tab", { name: "History" }).click()
    await settle()
    await page.getByRole("tab", { name: "Conversation" }).click()
    expect(document.querySelector<HTMLTextAreaElement>("#ticket-composer")!.value).toBe("Suspected")
  })

  // A tenant's own type may hold free text in a property called requester or assignee (only fixed_columns are uuids).
  const type: FakeType = { ...FULFILLER_TYPE, schema: { ...INCIDENT_SCHEMA, properties: { ...INCIDENT_SCHEMA.properties, requester: { type: "string" }, assignee: { type: "string" }, assignment_group: { type: "string" } } } }
  it("ticket page: free text in a person field is never put in the /principals URL", async () => {
    const { api, calls } = fakeApi({ types: [type], records: [rec(1, { short_description: "A", requester: TEXT })] })
    await renderApp(api, URL1)
    await expect.element(page.getByTestId("ticket-view")).toBeVisible()
    await settle()
    expect(bad(calls)).toEqual([])
  })
  it("history: free text in a person field is never put in the /principals URL", async () => {
    const { api, calls } = fakeApi({ types: [type], records: [rec(1)], history: [{ at: "2026-12-01T10:00:00Z", actor_id: null, actor_label: null, source: "api", action: "update", changed: ["/data/assignee"], before: { assignee: TEXT }, after: {} }] })
    await renderApp(api, URL1)
    await page.getByRole("tab", { name: "History" }).click()
    await settle()
    expect(bad(calls)).toEqual([])
  })
  it("queue: free text in a person field is never put in the /principals URL", async () => {
    const { api, calls } = fakeApi({ types: [type], me: { groups: ["11111111-1111-4111-8111-111111111111"] } as never, records: [rec(1, { short_description: "A", requester: TEXT })] })
    await renderApp(api, "/workspace")
    await expect.element(page.getByTestId("queue-table")).toBeVisible()
    await settle()
    expect(bad(calls)).toEqual([])
  })
})
