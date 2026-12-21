// TICK-1532 (S76, ADR-013-A2): the No group view of the workspace queue and the tenant admin's group picker.
import { describe, expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"
import { QueryClient } from "@tanstack/react-query"
import { NavaProblem } from "@nava/sdk"

import { axeViolations, fakeApi, FULFILLER_TYPE, ME, rec, renderApp } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const G1 = "11111111-1111-4111-8111-111111111111"
const G2 = "22222222-2222-4222-8222-222222222222"
const G3 = "33333333-3333-4333-8333-333333333333"
const fulfiller = { me: { groups: [G1], group_paths: [{ id: G1, path: "/service-desk" }] } }
const admin = { me: { groups: [G1], group_paths: [{ id: G1, path: "/admins" }] } }
const rows = (n: number) => Array.from({ length: n }, (_, i) => rec(i + 1, { short_description: `Ticket ${i + 1}`, requester: ME.user_id }))
const isNone = (f: unknown) => typeof f === "object" && f !== null && (f as { assignment_group?: unknown }).assignment_group !== undefined && !Array.isArray((f as { assignment_group: unknown }).assignment_group)
const page_ = (n: number, state = "exact", total: number | null = n) => ({ items: rows(Math.min(n, 2)), total, total_state: state })
/** A list answer by view: mine or none. */
const byView = (mine: unknown, none: unknown) => (_t: string, o: { filter?: unknown } | undefined) => (isNone(o?.filter) ? none : mine)

describe("No group view", () => {
  it("lists the empty-group filter with the same states, sort and paging, and keeps the view in the URL", async () => {
    const { api, calls } = fakeApi({ ...fulfiller, list: byView(page_(3), page_(12)) })
    await renderApp(api, "/workspace?view=none&sort=state")
    await expect.element(page.getByRole("tab", { name: "No group (12)" })).toHaveAttribute("aria-selected", "true")
    const last = calls.list.at(-1)!
    expect(last).toMatchObject({ sort: "state", filter: { assignment_group: { empty: true }, state: ["new", "in_progress"] } })
    expect(await axeViolations()).toEqual([])
  })

  it("starts on My groups, shows the count on the other tab, and switching is a click", async () => {
    const { api, calls } = fakeApi({ ...fulfiller, list: byView(page_(3), page_(12)) })
    await renderApp(api, "/workspace")
    await expect.element(page.getByRole("tab", { name: "My groups" })).toHaveAttribute("aria-selected", "true")
    await expect.element(page.getByRole("tab", { name: "No group (12)" })).toBeVisible()
    expect(calls.list.some((c) => isNone(c.filter))).toBe(true)
    await page.getByRole("tab", { name: "No group (12)" }).click()
    await expect.element(page.getByRole("tab", { name: "No group (12)" })).toHaveAttribute("aria-selected", "true")
    expect(await axeViolations()).toEqual([])
  })

  it("moves between tabs with the arrow keys", async () => {
    const { api } = fakeApi({ ...fulfiller, list: byView(page_(3), page_(12)) })
    await renderApp(api, "/workspace")
    await expect.element(page.getByRole("tab", { name: "No group (12)" })).toBeVisible()
    ;(document.getElementById("queue-tab-mine") as HTMLElement).focus()
    await userEvent.keyboard("{ArrowRight}")
    await expect.element(page.getByRole("tab", { name: /^No group/ })).toHaveAttribute("aria-selected", "true")
    await userEvent.keyboard("{ArrowLeft}")
    await expect.element(page.getByRole("tab", { name: "My groups" })).toHaveAttribute("aria-selected", "true")
  })

  it("says 1,000+ when capped, and no number when unknown or on an error", async () => {
    const capped = fakeApi({ ...fulfiller, list: byView(page_(3), page_(1000, "capped", 1000)) })
    await renderApp(capped.api, "/workspace")
    await expect.element(page.getByRole("tab", { name: "No group (1,000+)" })).toBeVisible()
  })

  it("shows no number when the count is unknown", async () => {
    const { api, calls } = fakeApi({ ...fulfiller, list: byView(page_(3), page_(2, "unknown", null)) })
    await renderApp(api, "/workspace")
    await expect.element(page.getByRole("link", { name: "Open INC0001" })).toBeVisible()
    await expect.poll(() => calls.list.some((c) => isNone(c.filter))).toBe(true)
    await expect.element(page.getByRole("tab", { name: "No group", exact: true })).toBeVisible()
  })

  it("shows no number when the count fails", async () => {
    const { api, calls } = fakeApi({
      ...fulfiller,
      list: (t: string, o: { filter?: unknown } | undefined) => {
        if (isNone(o?.filter)) throw new NavaProblem({ status: 500, code: "internal", title: "x", detail: "" })
        return page_(3)
      },
    })
    await renderApp(api, "/workspace")
    await expect.poll(() => calls.list.some((c) => isNone(c.filter))).toBe(true)
    await expect.element(page.getByRole("tab", { name: "No group", exact: true })).toBeVisible()
  })

  it("opens for a user in no group, and the 'in no group' panel shows under My groups only", async () => {
    const { api } = fakeApi({ me: { groups: [], group_paths: [] }, list: byView(page_(0), page_(2)) })
    await renderApp(api, "/workspace")
    await expect.element(page.getByTestId("queue-no-groups")).toBeVisible()
    await page.getByRole("tab", { name: /^No group/ }).click()
    await expect.element(page.getByRole("link", { name: "Open INC0001" })).toBeVisible()
    expect(document.querySelector('[data-testid="queue-no-groups"]')).toBeNull()
  })

  it("has no tabs and no count request when the assignment group is masked, with or without view=none", async () => {
    const masked = { ...FULFILLER_TYPE, readable: ["short_description", "state", "requester", "assignee"] }
    for (const path of ["/workspace", "/workspace?view=none"]) {
      const { api, calls } = fakeApi({ ...fulfiller, types: [masked], list: byView(page_(3), page_(12)) })
      const screen = await renderApp(api, path)
      await expect.element(page.getByTestId("queue-unavailable")).toBeVisible()
      expect(document.querySelector('[role="tab"]')).toBeNull()
      expect(calls.list).toHaveLength(0)
      await screen.unmount()
    }
  })

  it("keeps the view when the states or the sort change, and when filters are cleared", async () => {
    const { api, calls } = fakeApi({ ...fulfiller, list: byView(page_(3), page_(0)) })
    await renderApp(api, "/workspace?view=none")
    await expect.element(page.getByTestId("queue-empty")).toBeVisible()
    await expect.element(page.getByText("No tickets without a group")).toBeVisible()
    await expect.element(page.getByText("Every ticket in these states has been given to a group")).toBeVisible()
    await page.getByRole("checkbox", { name: "resolved" }).click()
    await expect.poll(() => calls.list.at(-1)?.filter).toMatchObject({ assignment_group: { empty: true }, state: ["new", "in_progress", "resolved"] })
    await page.getByRole("button", { name: "Show all states" }).click()
    await expect.poll(() => calls.list.at(-1)?.filter).toMatchObject({ assignment_group: { empty: true }, state: ["new", "in_progress", "resolved", "closed"] })
    await expect.element(page.getByRole("tab", { name: /^No group/ })).toHaveAttribute("aria-selected", "true")
  })

  it("keeps the view when the sort or the type changes", async () => {
    const other = { ...FULFILLER_TYPE, key: "request", name: "Request" }
    const { api, calls } = fakeApi({ ...fulfiller, types: [FULFILLER_TYPE, other], list: byView(page_(3), page_(5)) })
    await renderApp(api, "/workspace?view=none")
    await expect.element(page.getByRole("tab", { name: "No group (5)" })).toHaveAttribute("aria-selected", "true")
    await page.getByRole("button", { name: "State" }).click()
    await expect.poll(() => calls.list.at(-1)).toMatchObject({ sort: expect.stringMatching(/state$/), filter: { assignment_group: { empty: true } } })
    await expect.element(page.getByRole("tab", { name: /^No group/ })).toHaveAttribute("aria-selected", "true")
    await page.getByRole("combobox").first().selectOptions("request")
    await expect.poll(() => calls.list.at(-1)).toMatchObject({ type: "request", filter: { assignment_group: { empty: true } } })
    await expect.element(page.getByRole("tab", { name: /^No group/ })).toHaveAttribute("aria-selected", "true")
  })

  it("keeps view=none when the type changes from a type that masks the assignment group", async () => {
    const masked = { ...FULFILLER_TYPE, key: "request", name: "Request", readable: ["short_description", "state"] }
    const { api, calls } = fakeApi({ ...fulfiller, types: [masked, FULFILLER_TYPE], list: byView(page_(3), page_(5)) })
    await renderApp(api, "/workspace?type=request&view=none")
    await expect.element(page.getByTestId("queue-unavailable")).toBeVisible()
    await page.getByRole("combobox").first().selectOptions("incident")
    await expect.poll(() => calls.list.at(-1)).toMatchObject({ type: "incident", filter: { assignment_group: { empty: true } } })
    await expect.element(page.getByRole("tab", { name: /^No group/ })).toHaveAttribute("aria-selected", "true")
  })

  it("sends no request and shows no number when no state is ticked", async () => {
    const { api, calls } = fakeApi({ ...fulfiller, list: byView(page_(3), page_(12)) })
    await renderApp(api, "/workspace?view=none&states=")
    await expect.element(page.getByTestId("queue-empty")).toBeVisible()
    expect(calls.list).toHaveLength(0)
    await expect.element(page.getByRole("tab", { name: "No group", exact: true })).toBeVisible()
  })
})

const T1 = { ...rec(1, { short_description: "Printer on fire", requester: ME.user_id }), assignment_group: { id: G3, removed: false } }
const URL1 = "/workspace/tickets/incident/00000000-0000-4000-8000-000000000001"
const options = () => Array.from(document.querySelectorAll<HTMLOptionElement>("#ticket-group option")).map((o) => o.value)

describe("group picker", () => {
  it("lists every tenant group, in the order returned, for a tenant admin whose own list is empty", async () => {
    const { api } = fakeApi({ me: { groups: [], group_paths: [{ id: "adm", path: "/admins" }] }, records: [T1], groups: { items: [{ id: G2, name: "network", path: "/network" }, { id: G3, name: "billing", path: "/billing" }], truncated: false } })
    await renderApp(api, URL1)
    await expect.poll(options).toEqual([G2, G3])
    await expect.element(page.getByLabelText("Group", { exact: true })).toHaveValue(G3)
  })

  it("sends no /groups request for a non-admin, and keeps their own groups", async () => {
    const { api, calls } = fakeApi({ ...fulfiller, records: [T1] })
    await renderApp(api, URL1)
    await expect.poll(options).toEqual([G3, G1])
    expect(calls.groups).toBe(0)
  })

  it("falls back to the admin's own groups, with no error panel, when /groups fails", async () => {
    const { api, calls } = fakeApi({ ...admin, records: [T1], groups: new NavaProblem({ status: 403, code: "forbidden", title: "x", detail: "" }) })
    await renderApp(api, URL1)
    await expect.poll(() => calls.groups).toBe(1)
    await expect.poll(options).toContain(G1)
    expect(document.querySelector('[role="alert"]')).toBeNull()
  })

  it("says so when the list is truncated", async () => {
    const { api } = fakeApi({ ...admin, records: [T1], groups: { items: [{ id: G2, name: "network", path: "/network" }], truncated: true } })
    await renderApp(api, URL1)
    await expect.element(page.getByText("Showing the first 1,000 groups")).toBeVisible()
  })

  it("saves with one PATCH and then refetches both queue lists", async () => {
    const spy = vi.spyOn(QueryClient.prototype, "invalidateQueries")
    const { api, calls } = fakeApi({ ...admin, records: [T1], groups: { items: [{ id: G2, name: "network", path: "/network" }, { id: G3, name: "billing", path: "/billing" }], truncated: false } })
    await renderApp(api, URL1)
    await expect.poll(options).toEqual([G2, G3])
    await page.getByLabelText("Group", { exact: true }).selectOptions(G2)
    await expect.poll(() => calls.update).toHaveLength(1)
    expect(calls.update[0]!.patch).toEqual({ assignment_group: G2 })
    // The queue's two lists (My groups, No group) share the ["workspace-queue", tenant] key: it must be invalidated after the save.
    // Without the invalidateQueries line in Ticket.tsx this stays empty and the test fails.
    await expect.poll(() => spy.mock.calls.map((c) => (c[0] as { queryKey?: unknown[] } | undefined)?.queryKey)).toContainEqual(["workspace-queue", ME.tenant_id])
    spy.mockRestore()
  })
})
