// TICK-1947 (S89): the Workflows card on the ticket page, under Dates.
import { describe, expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"
import { NavaProblem, type RecordRunList } from "@nava/sdk"

import { axeViolations, fakeApi, ME, rec, renderApp } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const URL1 = "/workspace/tickets/incident/00000000-0000-4000-8000-000000000001"
const ticket = (requester = "5c5c5c5c-aaaa-4bbb-8ccc-dddd00000001") => rec(1, { short_description: "Printer on fire", requester })
const RUNS: RecordRunList = {
  items: [
    { id: "a", workflow: { key: "escalation", name: "Network incident escalation" }, state: "running", result: null, can_open: true, retry_of: null, started_at: null },
    { id: "b", workflow: { key: "purchase_approval", name: null }, state: "failed", result: null, can_open: false, retry_of: null, started_at: null },
  ],
}
const heading = () => page.getByRole("heading", { level: 1, name: "Printer on fire" })
const region = () => page.getByRole("region", { name: "Workflows" })
const refused = (status: number, code: string) => new NavaProblem({ status, code, title: code, detail: "" })

/** Everything that was ever on the page: a card that only flashes is caught too. */
function watch() {
  const seen: string[] = []
  const observer = new MutationObserver(() => seen.push(document.body.textContent ?? ""))
  observer.observe(document.body, { subtree: true, childList: true, characterData: true })
  return () => (observer.disconnect(), seen.join(" "))
}

describe("workspace ticket page: Workflows card", () => {
  it("is under Dates, asks for this record's runs, and View run leads to the run page only where the reader can open it", async () => {
    const { api, calls } = fakeApi({ records: [ticket()], runs: async () => RUNS })
    await renderApp(api, URL1)
    await expect.element(region()).toBeVisible()
    expect([...region().element().querySelectorAll("li")].map((li) => li.textContent)).toEqual(["Network incident escalationRunningView run", "purchase_approvalFailedA tenant admin can see why."])
    const dates = page.getByTestId("ticket-dates").element()
    expect(dates.compareDocumentPosition(region().element()) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(region().element().getBoundingClientRect().top).toBeGreaterThanOrEqual(dates.getBoundingClientRect().bottom)
    expect([...region().element().querySelectorAll("a")].map((a) => [a.textContent, a.getAttribute("aria-label"), a.getAttribute("href")])).toEqual([["View run", "View run: Network incident escalation", "/admin/workflow-runs/a"]])
    expect(calls.runs).toEqual([{ type: "incident", id: ticket().id, cursor: undefined }])
    expect(await axeViolations()).toEqual([])
  })

  it("shows nothing, not even a loading state, until the first answer", async () => {
    let answer = () => {}
    const held = new Promise<RecordRunList>((done) => (answer = () => done(RUNS)))
    const { api, calls } = fakeApi({ records: [ticket()], runs: () => held })
    await renderApp(api, URL1)
    await expect.element(heading()).toBeVisible()
    await expect.poll(() => calls.runs).toHaveLength(1)
    expect(document.body.textContent).not.toContain("Workflows")
    expect(document.querySelector('[aria-label="Loading the workflows"]')).toBe(null)
    answer()
    await expect.element(region()).toBeVisible()
  })

  it.each([
    [403, "forbidden"],
    [404, "not_found"],
  ])("a %s gives no card at any moment", async (status, code) => {
    const seen = watch()
    const { api, calls } = fakeApi({ records: [ticket(ME.user_id)], runs: () => Promise.reject(refused(status, code)) })
    await renderApp(api, URL1)
    await expect.element(heading()).toBeVisible()
    await expect.poll(() => calls.runs).toHaveLength(1)
    await new Promise((r) => setTimeout(r, 200))
    const all = seen()
    expect(all).toContain("Printer on fire")
    expect(all).not.toContain("Workflows")
  })

  it("is asked for on the caller's own ticket too: a tenant admin who raised it gets an answer", async () => {
    const { api } = fakeApi({ records: [ticket(ME.user_id)], runs: async () => RUNS })
    await renderApp(api, URL1)
    await expect.element(region()).toBeVisible()
  })

  it("could not load offers Try again, and the card stays while it tries", async () => {
    let answer = () => {}
    let asked = 0
    const { api } = fakeApi({
      records: [ticket()],
      runs: () => (asked++ ? new Promise((done) => (answer = () => done(RUNS))) : Promise.reject(refused(500, "internal_error"))),
    })
    await renderApp(api, URL1)
    await expect.element(page.getByText("We couldn't load the workflows.")).toBeVisible()
    await page.getByRole("button", { name: "Try again" }).click()
    await expect.element(page.getByRole("status", { name: "Loading the workflows" })).toBeVisible()
    answer()
    await expect.element(page.getByText("Network incident escalation")).toBeVisible()
  })

  it.each([
    ["a 500", () => refused(500, "internal_error")],
    ["a lost connection", () => new TypeError("Failed to fetch")],
  ])("whoever raised the ticket gets no card at any moment when the first request fails with %s", async (_, error) => {
    const seen = watch()
    const { api, calls } = fakeApi({ records: [ticket(ME.user_id)], runs: () => Promise.reject(error()) })
    await renderApp(api, URL1)
    await expect.element(heading()).toBeVisible()
    await expect.poll(() => calls.runs).toHaveLength(1)
    await new Promise((r) => setTimeout(r, 200))
    const all = seen()
    expect(all).toContain("Printer on fire")
    expect(all).not.toContain("Workflows")
  })

  it("Try again moves the keyboard focus to the card's heading, and it stays there", async () => {
    let answer = () => {}
    let asked = 0
    const { api } = fakeApi({
      records: [ticket()],
      runs: () => (asked++ ? new Promise((done) => (answer = () => done(RUNS))) : Promise.reject(refused(500, "internal_error"))),
    })
    await renderApp(api, URL1)
    const title = page.getByRole("heading", { level: 2, name: "Workflows" })
    await expect.element(page.getByRole("button", { name: "Try again" })).toBeVisible()
    ;(page.getByRole("button", { name: "Try again" }).element() as HTMLElement).focus()
    await userEvent.keyboard("{Enter}")
    await expect.element(page.getByRole("status", { name: "Loading the workflows" })).toBeVisible()
    await expect.element(title).toHaveFocus()
    answer()
    await expect.element(page.getByText("Network incident escalation")).toBeVisible()
    await expect.element(title).toHaveFocus()
  })
})
