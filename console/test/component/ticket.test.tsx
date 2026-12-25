// TICK-1385 (S48): the workspace ticket page, one test per state of the UX spec: Default, Work note, History, Edit
// conflict, View only, Resolve dialog, Resolved toast; plus assign, move group, undo, masking and the leave warning.
import { describe, expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { NavaProblem, VersionConflict } from "@nava/sdk"

import { axeViolations, fakeApi, FULFILLER_TYPE, ME, rec, renderApp, type FakeType } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const G1 = "11111111-1111-4111-8111-111111111111"
const G2 = "22222222-2222-4222-8222-222222222222"
const OTHER = "5c5c5c5c-aaaa-4bbb-8ccc-dddd00000001"
const fulfiller = { me: { groups: [G1, G2], group_paths: [{ id: G1, path: "/service-desk" }, { id: G2, path: "/network" }] } }
const people = [
  { id: ME.user_id, kind: "user" as const, display_name: "Ada Lovelace" },
  { id: OTHER, kind: "user" as const, display_name: "Grace Hopper" },
]
const ticket = (data: Record<string, unknown> = {}) => ({ ...rec(1, { short_description: "Printer on fire", requester: OTHER, ...data }), assignment_group: { id: G1, removed: false } })
const URL1 = "/workspace/tickets/incident/00000000-0000-4000-8000-000000000001"
const noWrite: FakeType = { ...FULFILLER_TYPE, ops: ["read", "internal"], writable: [] }

/** Dialogs and buttons animate in: axe reads colours mid-transition, so let them settle first. */
const settle = () => new Promise((r) => setTimeout(r, 400))
const expectToast = (text: string) => expect.poll(() => document.querySelector('[data-testid="ticket-toast"]')?.textContent ?? "").toContain(text)

describe("workspace ticket page", () => {
  it("Default: shows the ticket, offers only the legal next states, and has no accessibility violations", async () => {
    const { api } = fakeApi({ ...fulfiller, records: [ticket()], principals: people })
    await renderApp(api, URL1)
    await expect.element(page.getByRole("heading", { level: 1, name: "Printer on fire" })).toBeVisible()
    await expect.element(page.getByText("Grace Hopper")).toBeVisible()
    await expect.element(page.getByText(/Times are shown in Europe\/Berlin/)).toBeVisible()
    const options = Array.from(document.querySelectorAll<HTMLOptionElement>("#ticket-state option")).map((o) => o.value)
    expect(options).toEqual(["new", "in_progress", "resolved"]) // from `new`: the current state and its published transitions
    expect(await axeViolations()).toEqual([])
  })

  it("Assign to me saves once, with If-Match, and then the button is gone", async () => {
    const { api, calls } = fakeApi({ ...fulfiller, records: [ticket()], principals: people })
    await renderApp(api, URL1)
    await page.getByRole("button", { name: "Assign to me" }).click()
    await expect.poll(() => calls.update).toHaveLength(1)
    expect(calls.update[0]).toMatchObject({ patch: { assignee: ME.user_id }, version: 1 })
    await expectToast("Saved")
    await expect.element(page.getByRole("button", { name: "Assign to me" })).not.toBeInTheDocument()
    await expect.element(page.getByText("Ada Lovelace").first()).toBeVisible()
  })

  it("Move to one of my groups offers only the caller's groups and sends assignment_group", async () => {
    const { api, calls } = fakeApi({ ...fulfiller, records: [ticket()] })
    await renderApp(api, URL1)
    const select = page.getByLabelText("Group", { exact: true })
    await expect.element(select).toBeVisible()
    expect(Array.from(document.querySelectorAll<HTMLOptionElement>("#ticket-group option")).map((o) => o.value)).toEqual([G1, G2])
    await select.selectOptions(G2)
    await expect.poll(() => calls.update).toHaveLength(1)
    expect(calls.update[0]!.patch).toEqual({ assignment_group: G2 })
  })

  it("saves a field on blur, and Undo sends the reverse PATCH", async () => {
    const { api, calls } = fakeApi({ ...fulfiller, records: [ticket({ description: "Smoke" })] })
    await renderApp(api, URL1)
    const field = page.getByLabelText("Description")
    await field.fill("Flames")
    await field.element().blur()
    await expect.poll(() => calls.update).toHaveLength(1)
    expect(calls.update[0]).toMatchObject({ patch: { description: "Flames" }, version: 1 })
    await page.getByRole("button", { name: "Undo" }).click()
    await expect.poll(() => calls.update).toHaveLength(2)
    expect(calls.update[1]).toMatchObject({ patch: { description: "Smoke" }, version: 2 })
  })

  it("offers no Undo for an immutable field", async () => {
    const type: FakeType = { ...FULFILLER_TYPE, schema: { ...(FULFILLER_TYPE.schema as object), properties: { ...((FULFILLER_TYPE.schema as { properties: object }).properties), description: { type: "string", title: "Description", "x-nava-immutable": true } } } }
    const { api, calls } = fakeApi({ ...fulfiller, types: [type], records: [ticket({ description: "Smoke" })] })
    await renderApp(api, URL1)
    const field = page.getByLabelText("Description")
    await field.fill("Flames")
    await field.element().blur()
    await expect.poll(() => calls.update).toHaveLength(1)
    await expectToast("Saved")
    await expect.element(page.getByRole("button", { name: "Undo" })).not.toBeInTheDocument()
  })

  it("Edit conflict: a 412 reloads the ticket and opens the dialog, with no retry; a choice then saves with the new version", async () => {
    let first = true
    const records = [ticket({ description: "Smoke" })]
    const { api, calls } = fakeApi({
      ...fulfiller,
      records,
      update: (patch, o) => {
        if (first) {
          first = false
          // The other session saved: the record moves to version 2 with their description.
          records[0] = { ...records[0]!, version: 2, data: { ...records[0]!.data, description: "Theirs" } }
          throw new VersionConflict({ status: 412, code: "version_conflict", title: "stale", detail: "" })
        }
        expect(o.version).toBe(2)
        return { ...records[0]!, version: 3, data: { ...records[0]!.data, ...patch } }
      },
    })
    await renderApp(api, URL1)
    const field = page.getByLabelText("Description")
    await field.fill("Mine")
    await field.element().blur()
    await expect.element(page.getByTestId("conflict-dialog")).toBeVisible()
    expect(calls.update).toHaveLength(1) // never a blind retry
    await settle()
    expect(await axeViolations()).toEqual([])
    await expect.element(page.getByRole("button", { name: "Save", exact: true })).toBeDisabled()
    await page.getByLabelText("Keep mine: Mine").click()
    await page.getByRole("button", { name: "Save", exact: true }).click()
    await expect.poll(() => calls.update).toHaveLength(2)
    expect(calls.update[1]).toMatchObject({ patch: { description: "Mine" }, version: 2 })
  })

  it("Edit conflict: choosing their value drops my change and sends nothing", async () => {
    let first = true
    const records = [ticket({ description: "Smoke" })]
    const { api, calls } = fakeApi({
      ...fulfiller,
      records,
      update: () => {
        if (first) {
          first = false
          records[0] = { ...records[0]!, version: 2, data: { ...records[0]!.data, description: "Theirs" } }
        }
        throw new VersionConflict({ status: 412, code: "version_conflict", title: "stale", detail: "" })
      },
    })
    await renderApp(api, URL1)
    const field = page.getByLabelText("Description")
    await field.fill("Mine")
    await field.element().blur()
    await page.getByLabelText("Use theirs: Theirs").click()
    await page.getByRole("button", { name: "Save", exact: true }).click()
    await expect.element(page.getByTestId("conflict-dialog")).not.toBeInTheDocument()
    expect(calls.update).toHaveLength(1)
    await expect.element(page.getByLabelText("Description")).toHaveValue("Theirs")
  })

  it("Resolve dialog: the message is sent first, then the state; the toast offers Undo for a legal way back", async () => {
    const { api, calls } = fakeApi({ ...fulfiller, records: [ticket()] })
    await renderApp(api, URL1)
    await page.getByRole("button", { name: "Resolve", exact: true }).click()
    await expect.element(page.getByTestId("resolve-dialog")).toBeVisible()
    await settle()
    expect(await axeViolations()).toEqual([])
    await expect.element(page.getByRole("button", { name: "Resolve ticket" })).toBeDisabled() // a message is required
    await page.getByLabelText("Message to the requester").fill("Replaced the toner")
    await page.getByRole("button", { name: "Resolve ticket" }).click()
    await expect.poll(() => calls.update).toHaveLength(1)
    expect(calls.comments).toEqual([expect.objectContaining({ body: "Replaced the toner", visibility: "public" })])
    expect(calls.update[0]).toMatchObject({ state: "resolved", patch: {}, version: 1 })
    await expectToast("INC0001 resolved")
  })

  it("Resolved toast: no Undo when the way back is not a published transition", async () => {
    const { api } = fakeApi({ ...fulfiller, records: [ticket()] })
    await renderApp(api, URL1)
    await page.getByRole("button", { name: "Resolve", exact: true }).click()
    await page.getByLabelText("Message to the requester").fill("Done")
    await page.getByRole("button", { name: "Resolve ticket" }).click()
    await expect.element(page.getByTestId("ticket-toast")).toBeVisible()
    await expect.element(page.getByRole("button", { name: "Undo" })).not.toBeInTheDocument()
  })

  it("Resolve: if the state PATCH fails after the reply, say so and Retry does not post the reply again", async () => {
    let fail = true
    const { api, calls } = fakeApi({
      ...fulfiller,
      records: [ticket()],
      update: (_p, o) => {
        if (fail) {
          fail = false
          throw new NavaProblem({ status: 500, code: "internal", title: "x", detail: "" })
        }
        return { ...rec(1), version: 2, state: o.state ?? "new" }
      },
    })
    await renderApp(api, URL1)
    await page.getByRole("button", { name: "Resolve", exact: true }).click()
    await page.getByLabelText("Message to the requester").fill("Done")
    await page.getByRole("button", { name: "Resolve ticket" }).click()
    await expect.element(page.getByText("Reply sent; ticket not resolved. Retry.")).toBeVisible()
    await page.getByRole("button", { name: "Retry" }).click()
    await expect.poll(() => calls.update).toHaveLength(2)
    expect(calls.comments).toHaveLength(1)
  })

  it("Resolve is hidden when the state is masked, and the state is not drawn", async () => {
    const masked = { ...ticket(), state: "" }
    const type: FakeType = { ...FULFILLER_TYPE, readable: ["short_description", "requester", "assignee", "assignment_group"] }
    const { api } = fakeApi({ ...fulfiller, types: [type], records: [masked] })
    await renderApp(api, URL1)
    await expect.element(page.getByRole("heading", { level: 1 })).toBeVisible()
    await expect.element(page.getByRole("button", { name: "Resolve", exact: true })).not.toBeInTheDocument()
    await expect.element(page.getByTestId("field-state")).not.toBeInTheDocument()
  })

  it("Work note: the composer offers a work note only with `internal`, shown as team only; a public reply is separate", async () => {
    const { api, calls } = fakeApi({
      ...fulfiller,
      records: [ticket()],
      comments: [
        { id: "c1", record_id: "r", visibility: "public", body: "Public hello", author_id: OTHER, author_label: null, created_at: "2026-12-01T10:00:00Z" },
        { id: "c2", record_id: "r", visibility: "internal", body: "Secret plan", author_id: ME.user_id, author_label: null, created_at: "2026-12-01T10:05:00Z" },
      ],
      principals: people,
    })
    await renderApp(api, URL1)
    await expect.element(page.getByText("Secret plan")).toBeVisible()
    await expect.element(page.getByText("Work note · team only")).toBeVisible()
    await page.getByLabelText("Work note", { exact: true }).click()
    await page.getByLabelText("Write a work note").fill("Checking the switch")
    await expect.element(page.getByRole("button", { name: "Add work note" })).toBeEnabled()
    await settle()
    expect(await axeViolations()).toEqual([])
    await page.getByRole("button", { name: "Add work note" }).click()
    await expect.poll(() => calls.comments).toHaveLength(1)
    expect(calls.comments[0]).toMatchObject({ body: "Checking the switch", visibility: "internal" })
  })

  it("a caller without `internal` has no work-note control and sees no internal comment, whatever the response holds", async () => {
    // The workspace needs `internal` on some type; the ticket's own type has none.
    const type: FakeType = { ...FULFILLER_TYPE, ops: ["read", "create", "write"] }
    const { api } = fakeApi({
      ...fulfiller,
      types: [type, { ...FULFILLER_TYPE, key: "problem", name: "Problem" }],
      records: [ticket()],
      comments: [{ id: "c2", record_id: "r", visibility: "internal", body: "Secret plan", author_id: ME.user_id, author_label: null, created_at: "2026-12-01T10:05:00Z" }],
    })
    await renderApp(api, URL1)
    await expect.element(page.getByLabelText("Write a reply")).toBeVisible()
    await expect.element(page.getByLabelText("Work note", { exact: true })).not.toBeInTheDocument()
    expect(document.body.innerText).not.toContain("Secret plan")
  })

  it("History: names the people and shows before and after; a field the API dropped is not there", async () => {
    const { api } = fakeApi({
      ...fulfiller,
      records: [ticket()],
      principals: people,
      history: [
        { at: "2026-12-01T10:00:00Z", actor_id: ME.user_id, actor_label: null, source: "api", action: "update", changed: ["/data/priority"], before: { priority: 3 }, after: { priority: 1 } },
        { at: "2026-12-01T09:00:00Z", actor_id: OTHER, actor_label: null, source: "api", action: "create", changed: [], after: {} },
      ],
    })
    await renderApp(api, URL1)
    await page.getByRole("tab", { name: "History" }).click()
    await expect.element(page.getByText(/Ada Lovelace changed Priority: 3 → 1/)).toBeVisible()
    await expect.element(page.getByText(/Grace Hopper raised this/)).toBeVisible()
    expect(await axeViolations()).toEqual([])
  })

  it("View only: no write rights means read-only fields and no Assign or Resolve", async () => {
    const { api } = fakeApi({ ...fulfiller, types: [noWrite], records: [ticket()] })
    await renderApp(api, URL1)
    await expect.element(page.getByTestId("ticket-view-only")).toBeVisible()
    await expect.element(page.getByRole("button", { name: "Assign to me" })).not.toBeInTheDocument()
    await expect.element(page.getByRole("button", { name: "Resolve", exact: true })).not.toBeInTheDocument()
    expect(document.querySelectorAll("#field-short_description")).toHaveLength(0)
    expect(await axeViolations()).toEqual([])
  })

  it("warns on leave while an edit or a reply is unsaved, and not otherwise", async () => {
    const { api } = fakeApi({ ...fulfiller, records: [ticket()] })
    await renderApp(api, URL1)
    await expect.element(page.getByLabelText("Write a reply")).toBeVisible()
    const leave = () => {
      const e = new Event("beforeunload", { cancelable: true })
      window.dispatchEvent(e)
      return e.defaultPrevented
    }
    expect(leave()).toBe(false)
    await page.getByLabelText("Write a reply").fill("half a thought")
    await expect.poll(leave).toBe(true)
  })

  it("shows the not-found state for another tenant's or a missing ticket", async () => {
    const { api } = fakeApi({ ...fulfiller, records: [] })
    await renderApp(api, URL1)
    await expect.element(page.getByTestId("state-not-found")).toBeVisible()
  })
})
