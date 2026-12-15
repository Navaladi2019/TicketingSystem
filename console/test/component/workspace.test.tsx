import { describe, expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"
import { NavaProblem } from "@nava/sdk"

import { axeViolations, fakeApi, FULFILLER_TYPE, ME, rec, renderApp, REQUESTER_TYPE, type FakeType } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const GROUP = "11111111-1111-4111-8111-111111111111"
const fulfiller = { me: { groups: [GROUP], group_paths: [{ id: GROUP, path: "/service-desk" }] } }
const rows = (n: number) => Array.from({ length: n }, (_, i) => rec(i + 1, { short_description: `Ticket ${i + 1}`, requester: ME.user_id }))
/** The first list call made for My groups: the No group tab's count asks too (S76). */
const mineCall = (list: { filter: unknown; sort: string | undefined; type: string }[]) => list.find((c) => Array.isArray((c.filter as { assignment_group?: unknown } | undefined)?.assignment_group))

describe("workspace queue", () => {
  it("lists the tickets of the caller's groups in the open states, with the count", async () => {
    const { api, calls } = fakeApi({ ...fulfiller, records: rows(3), principals: [{ id: ME.user_id, kind: "user", display_name: "Ada Lovelace" }] })
    await renderApp(api, "/workspace")
    await expect.element(page.getByRole("link", { name: "Open INC0001" })).toBeVisible()
    expect(mineCall(calls.list)).toMatchObject({ type: "incident", sort: "-updated_at", filter: { assignment_group: [GROUP], state: ["new", "in_progress"] } })
    await expect.element(page.getByText("3 tickets")).toBeVisible()
    await expect.element(page.getByText("Times are shown in Europe/Berlin")).toBeVisible()
    await expect.element(page.getByRole("cell", { name: "Ada Lovelace" }).first()).toBeVisible()
    expect(await axeViolations()).toEqual([])
  })

  it("shows the loading state while the first page is on its way", async () => {
    let release: (v: unknown) => void = () => {}
    const { api } = fakeApi({ ...fulfiller, list: () => new Promise((r) => (release = r)) })
    await renderApp(api, "/workspace")
    await expect.element(page.getByRole("status")).toBeVisible()
    release({ items: [], total: 0, total_state: "exact" })
    await expect.element(page.getByTestId("queue-empty")).toBeVisible()
  })

  it("shows the empty-filter state and clears to every state", async () => {
    const { api, calls } = fakeApi({ ...fulfiller, records: [] })
    await renderApp(api, "/workspace")
    await expect.element(page.getByTestId("queue-empty")).toBeVisible()
    expect(await axeViolations()).toEqual([])
    await page.getByRole("button", { name: "Show all states" }).click()
    await expect.poll(() => calls.list.at(-1)?.filter).toMatchObject({ state: ["new", "in_progress", "resolved", "closed"] })
  })

  it("asks nothing when every state is unticked, and says so", async () => {
    const { api, calls } = fakeApi({ ...fulfiller, records: rows(2) })
    await renderApp(api, "/workspace?states=")
    await expect.element(page.getByTestId("queue-empty")).toBeVisible()
    expect(calls.list).toHaveLength(0)
  })

  it("shows the error state with a retry", async () => {
    let fail = true
    const { api } = fakeApi({
      ...fulfiller,
      records: rows(1),
      list: () => {
        if (fail) throw new NavaProblem({ status: 500, code: "internal", title: "x", detail: "" })
        return { items: rows(1), total: 1, total_state: "exact" }
      },
    })
    await renderApp(api, "/workspace")
    await expect.element(page.getByRole("alert")).toBeVisible()
    fail = false
    await page.getByRole("button", { name: /try again|retry/i }).click()
    await expect.element(page.getByRole("link", { name: "Open INC0001" })).toBeVisible()
  })

  it("says 1,000+ when the count is capped", async () => {
    const { api } = fakeApi({ ...fulfiller, list: () => ({ items: rows(2), next_cursor: "2", total: 1000, total_state: "capped" }) })
    await renderApp(api, "/workspace")
    await expect.element(page.getByText("1,000+ tickets (count capped)")).toBeVisible()
  })

  it("never shows an unknown count as 0", async () => {
    const { api } = fakeApi({ ...fulfiller, list: () => ({ items: rows(2), next_cursor: "2", total: null, total_state: "unknown" }) })
    await renderApp(api, "/workspace")
    await expect.element(page.getByText("Count not available: 2+")).toBeVisible()
    expect(document.body.textContent).not.toMatch(/\b0 tickets/)
  })

  it("shows Still indexing, NN% on field_not_ready", async () => {
    const { api } = fakeApi({
      ...fulfiller,
      list: () => {
        throw new NavaProblem({ status: 422, code: "field_not_ready", title: "x", detail: "", indexProgress: 42 })
      },
    })
    await renderApp(api, "/workspace")
    await expect.element(page.getByText("Still indexing, 42%")).toBeVisible()
    expect(await axeViolations()).toEqual([])
  })

  it("pages forward and back with the cursor the server gave", async () => {
    const { api, calls } = fakeApi({ ...fulfiller, records: rows(30), pageSize: 25 })
    await renderApp(api, "/workspace")
    await expect.element(page.getByRole("link", { name: "Open INC0001" })).toBeVisible()
    await page.getByRole("button", { name: "Next" }).click()
    await expect.element(page.getByRole("link", { name: "Open INC0030" })).toBeVisible()
    expect(calls.list.at(-1)?.cursor).toBe("25")
    await page.getByRole("button", { name: "Previous" }).click()
    await expect.element(page.getByRole("link", { name: "Open INC0001" })).toBeVisible()
  })

  it("sorts on the server through the column header", async () => {
    const { api, calls } = fakeApi({ ...fulfiller, records: rows(2) })
    await renderApp(api, "/workspace")
    await page.getByRole("button", { name: "State" }).click()
    await expect.poll(() => calls.list.at(-1)?.sort).toMatch(/state$/)
  })

  it("is reachable by keyboard alone: Tab reaches the sort buttons and the ticket links", async () => {
    const { api } = fakeApi({ ...fulfiller, records: rows(2) })
    await renderApp(api, "/workspace")
    await expect.element(page.getByRole("link", { name: "Open INC0001" })).toBeVisible()
    const seen = new Set<string>()
    for (let i = 0; i < 25 && !seen.has("Open INC0001"); i++) {
      await userEvent.keyboard("{Tab}")
      seen.add(document.activeElement?.getAttribute("aria-label") ?? document.activeElement?.textContent ?? "")
    }
    expect(seen.has("Open INC0001")).toBe(true)
    await userEvent.keyboard("{Enter}")
    await expect.element(page.getByTestId("ticket-view")).toBeVisible()
  })

  describe("masked fields are absent, not shown as empty", () => {
    const all = ["short_description", "state", "priority", "requester", "assignee", "assignment_group"]
    const refuse = (field: string) => (_type: string, o: { filter?: unknown; sort?: string } | undefined) => {
      const f = (o?.filter ?? {}) as Record<string, unknown>
      if (field in f || o?.sort?.replace(/^-/, "") === field) throw new NavaProblem({ status: 400, code: "masked_field", title: "x", detail: "" })
      return { items: rows(2), total: 2, total_state: "exact" }
    }
    const typeWithout = (field: string): FakeType => ({ ...FULFILLER_TYPE, readable: all.filter((x) => x !== field) })

    it("state: no column, no filter, no sort on it, and the list loads", async () => {
      const { api, calls } = fakeApi({ ...fulfiller, types: [typeWithout("state")], list: refuse("state") })
      await renderApp(api, "/workspace")
      await expect.element(page.getByRole("link", { name: "Open INC0001" })).toBeVisible()
      expect(page.getByRole("columnheader", { name: "State" }).elements()).toHaveLength(0)
      expect(page.getByLabelText("new", { exact: true }).elements()).toHaveLength(0)
      expect(mineCall(calls.list)!.filter).toEqual({ assignment_group: [GROUP] })
    })

    it("state: a sort on it in the URL is dropped", async () => {
      const { api, calls } = fakeApi({ ...fulfiller, types: [typeWithout("state")], list: refuse("state") })
      await renderApp(api, "/workspace?sort=-state")
      await expect.element(page.getByRole("link", { name: "Open INC0001" })).toBeVisible()
      expect(mineCall(calls.list)!.sort).toBe("-updated_at")
    })

    it("assignee: no column, so no Unassigned", async () => {
      const { api } = fakeApi({ ...fulfiller, types: [typeWithout("assignee")], list: refuse("assignee") })
      await renderApp(api, "/workspace")
      await expect.element(page.getByRole("link", { name: "Open INC0001" })).toBeVisible()
      expect(page.getByRole("columnheader", { name: "Assignee" }).elements()).toHaveLength(0)
      expect(document.body.textContent).not.toContain("Unassigned")
    })

    it("requester: no column", async () => {
      const { api } = fakeApi({ ...fulfiller, types: [typeWithout("requester")], list: refuse("requester") })
      await renderApp(api, "/workspace")
      await expect.element(page.getByRole("link", { name: "Open INC0001" })).toBeVisible()
      expect(page.getByRole("columnheader", { name: "Requester" }).elements()).toHaveLength(0)
    })

    it("assignment group: says the queue is not available and asks nothing", async () => {
      const { api, calls } = fakeApi({ ...fulfiller, types: [typeWithout("assignment_group")], list: refuse("assignment_group") })
      await renderApp(api, "/workspace")
      await expect.element(page.getByTestId("queue-unavailable")).toBeVisible()
      await expect.element(page.getByTestId("area-workspace")).toBeVisible()
      await expect.element(page.getByRole("link", { name: "New" })).toBeVisible()
      expect(calls.list).toHaveLength(0)
      expect(await axeViolations()).toEqual([])
    })

    it("with the first type masked, the user can switch to the second type's queue", async () => {
      const second: FakeType = { ...FULFILLER_TYPE, key: "task", name: "Task" }
      const { api, calls } = fakeApi({ ...fulfiller, types: [typeWithout("assignment_group"), second], list: (type, o) => (type === "incident" ? refuse("assignment_group")(type, o) : { items: rows(2), total: 2, total_state: "exact" }) })
      await renderApp(api, "/workspace")
      await expect.element(page.getByTestId("queue-unavailable")).toBeVisible()
      await page.getByRole("combobox", { name: /Ticket type/ }).selectOptions("task")
      await expect.element(page.getByRole("link", { name: "Open INC0001" })).toBeVisible()
      expect(calls.list.at(-1)?.type).toBe("task")
    })
  })

  it("is a 403 for someone who cannot fulfil", async () => {
    const { api } = fakeApi({ types: [REQUESTER_TYPE] })
    await renderApp(api, "/workspace")
    await expect.element(page.getByTestId("state-forbidden")).toBeVisible()
  })
})

describe("workspace new ticket", () => {
  it("hides the New button when no type has create", async () => {
    const readOnly: FakeType = { ...FULFILLER_TYPE, ops: ["read", "internal"] }
    const { api } = fakeApi({ ...fulfiller, types: [readOnly], records: rows(1) })
    await renderApp(api, "/workspace")
    await expect.element(page.getByRole("link", { name: "Open INC0001" })).toBeVisible()
    expect(page.getByRole("link", { name: "New" }).elements()).toHaveLength(0)
  })

  it("asks for the type first when more than one has create", async () => {
    const other: FakeType = { ...FULFILLER_TYPE, key: "task", name: "Task" }
    const { api } = fakeApi({ ...fulfiller, types: [FULFILLER_TYPE, other] })
    await renderApp(api, "/workspace")
    await page.getByRole("link", { name: "New" }).click()
    await expect.element(page.getByTestId("new-picker")).toBeVisible()
    await page.getByRole("link", { name: "Task" }).click()
    await expect.element(page.getByRole("heading", { name: "New ticket: Task" })).toBeVisible()
  })

  it("validates, submits once with one Idempotency-Key, sends no requester, offers only own groups, and opens the ticket", async () => {
    const { api, calls } = fakeApi({ ...fulfiller })
    await renderApp(api, "/workspace/new")
    await expect.element(page.getByRole("heading", { name: "New ticket: Incident" })).toBeVisible()
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.element(page.getByText("This field is required.")).toBeVisible()
    expect(calls.create).toHaveLength(0)
    const group = page.getByLabelText("Assignment group")
    await expect.element(group).toBeVisible()
    expect([...document.querySelectorAll<HTMLOptionElement>("select option")].map((o) => o.textContent)).toContain("service-desk")
    await group.selectOptions(GROUP)
    await page.getByLabelText(/Short description/).fill("Router down")
    expect(await axeViolations()).toEqual([])
    await page.getByRole("button", { name: "Submit request" }).dblClick()
    await expect.poll(() => calls.create.length).toBe(1)
    expect(calls.create[0]!.data).toMatchObject({ short_description: "Router down", assignment_group: GROUP })
    expect(calls.create[0]!.data).not.toHaveProperty("requester")
    expect(calls.create[0]!.key).toMatch(/^[0-9a-f-]{36}$/)
    await expect.element(page.getByTestId("ticket-view")).toBeVisible()
  })

  it("shows a server error and keeps the form", async () => {
    const { api } = fakeApi({
      ...fulfiller,
      create: () => {
        throw new TypeError("Failed to fetch")
      },
    })
    await renderApp(api, "/workspace/new")
    await page.getByLabelText(/Short description/).fill("x")
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.element(page.getByText(/could not be submitted/)).toBeVisible()
    await expect.element(page.getByLabelText(/Short description/)).toHaveValue("x")
  })

  it("leaves a masked field out of the form", async () => {
    const t: FakeType = { ...FULFILLER_TYPE, writable: ["short_description", "state"] }
    const { api } = fakeApi({ ...fulfiller, types: [t] })
    await renderApp(api, "/workspace/new")
    await expect.element(page.getByLabelText(/Short description/)).toBeVisible()
    expect(page.getByLabelText("Description").elements()).toHaveLength(0)
    expect(page.getByLabelText("Assignment group").elements()).toHaveLength(0)
  })

  // ADR-010-A7 rule A7-9: "New ticket" offers what `/capabilities` lists as writable.
  it.each([
    ["a requester", ["short_description", "description"], ["Short description", "Description"]],
    // Requester and Assignee are never typed as ids; the assignment group is a choice of the caller's own groups.
    ["the service desk", ["short_description", "description", "state", "priority", "requester", "assignee", "assignment_group"], ["Short description", "Description", "State", "Priority", "Assignment group"]],
    ["a caller with no writable list", undefined, ["Short description", "Description", "State", "Priority"]],
  ])("shows %s the writable fields only", async (_who, writable, labels) => {
    const { api } = fakeApi({ ...fulfiller, types: [{ ...FULFILLER_TYPE, writable }] })
    await renderApp(api, "/workspace/new")
    await expect.element(page.getByTestId("raise-form")).toBeVisible()
    expect([...document.querySelectorAll('[data-testid="raise-form"] label')].map((l) => l.textContent!.replace(/\s*\(.*\)$/, ""))).toEqual(labels)
  })

  it("returns to the queue with its filters on cancel", async () => {
    const { api, calls } = fakeApi({ ...fulfiller, records: rows(1) })
    await renderApp(api, "/workspace?states=resolved")
    await page.getByRole("link", { name: "New" }).click()
    await page.getByRole("button", { name: "Cancel" }).click()
    await expect.element(page.getByTestId("area-workspace")).toBeVisible()
    await expect.poll(() => calls.list.at(-1)?.filter).toMatchObject({ state: ["resolved"] })
  })
})
