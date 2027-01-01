// TICK-1947 (S89), PR 2b: the run page at /admin/workflow-runs/$id of the release build.
import { describe, expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { NavaProblem } from "@nava/sdk"

import { createMockRunClient } from "~/drafts/runs/mock"
import { axeViolations, fakeApi, FULFILLER_TYPE, ME, renderApp, REQUESTER_TYPE, type FakeOver } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const runs = createMockRunClient()
const TENANT_ADMIN = { group_paths: [{ id: "g0", path: "admins" }] }
const AUDITOR = { group_paths: [{ id: "g2", path: "auditors" }] }

async function open(me: FakeOver["me"], over: FakeOver = {}) {
  const { api } = fakeApi({ me: me ?? ME, getRun: (id) => runs.getRun(id), ...over })
  await renderApp(api, "/admin/workflow-runs/waiting")
}
const heading = () => page.getByRole("heading", { level: 1 })
const breadcrumb = () => page.getByRole("navigation", { name: "Breadcrumb" })
const hrefs = () => [...breadcrumb().element().querySelectorAll("a")].map((a) => a.getAttribute("href"))

describe("run page route", () => {
  it("shows a tenant admin the run, with links to the workflow list, the builder and the audit log", async () => {
    await open(TENANT_ADMIN)
    await expect.element(heading()).toHaveTextContent("Network incident escalation")
    await expect.poll(hrefs).toEqual(["/admin/workflows", "/admin/workflows/network_incident_escalation"])
    await expect.element(page.getByRole("link", { name: "Open the audit log" })).toHaveAttribute("href", "/admin/audit")
    expect(document.querySelector("[data-nava-draft]")).toBe(null)
    expect(await axeViolations()).toEqual([])
  })

  it("opens for an auditor, with the audit log and no link into the builder", async () => {
    await open(AUDITOR)
    await expect.element(heading()).toHaveTextContent("Network incident escalation")
    await expect.poll(() => breadcrumb().element().textContent).toContain("Network incident escalation")
    await expect.poll(hrefs).toEqual(["/admin/workflows"])
    await expect.element(page.getByRole("main").getByRole("main").getByRole("link", { name: "Open the audit log" })).toHaveAttribute("href", "/admin/audit")
    expect(document.querySelector('a[href^="/admin/workflows/"]')).toBe(null)
  })

  it("shows Not found for the API's 404, with the way back to the workflow list", async () => {
    await open(TENANT_ADMIN, { getRun: () => Promise.reject(new NavaProblem({ status: 404, code: "not_found", title: "not found", detail: "" })) })
    await expect.element(page.getByRole("heading", { name: "We can't find this run" })).toBeVisible()
    await expect.element(page.getByRole("button", { name: "Back to workflows" }).or(page.getByRole("link", { name: "Back to workflows" }))).toHaveAttribute("href", "/admin/workflows")
  })

  /** The record number, under the heading and in Details, as [text, address or null]. */
  const numbers = () => [...document.querySelectorAll("a, span, dd")].filter((e) => e.textContent === "INC-0412" && !e.firstElementChild).map((e) => [e.tagName === "A" ? "link" : "text", e.getAttribute("href")])
  const ticketLink = ["link", expect.stringMatching(/^\/workspace\/tickets\/incident\//)]
  const plain = ["text", null]

  it("links the record number to the ticket, in both places, for an auditor who can open the workspace", async () => {
    await open(AUDITOR, { types: [FULFILLER_TYPE] })
    await expect.element(heading()).toBeVisible()
    await expect.poll(numbers).toEqual([ticketLink, ticketLink])
  })

  it.each([
    ["an auditor", AUDITOR],
    ["a tenant admin", TENANT_ADMIN],
  ])("shows %s without workspace access the record number as plain text, the title after it", async (_, me) => {
    const { api, calls } = fakeApi({ me, types: [REQUESTER_TYPE], getRun: (id) => runs.getRun(id) })
    await renderApp(api, "/admin/workflow-runs/waiting")
    await expect.element(heading()).toBeVisible()
    await expect.poll(() => calls.capabilities).toBeGreaterThan(0)
    await new Promise((r) => setTimeout(r, 200))
    expect(numbers()).toEqual([plain, plain])
    expect(document.querySelector('a[href^="/workspace/tickets/"]')).toBe(null)
    expect(document.body.textContent).toContain("INC-0412, Laptop won't connect to office Wi-Fi")
  })

  it.each([
    ["while they load", () => new Promise<never>(() => {})],
    ["when they can't be read", () => Promise.reject(new TypeError("Failed to fetch"))],
  ])("shows the record number as plain text %s", async (_, capabilities) => {
    const { api } = fakeApi({ me: AUDITOR, getRun: (id) => runs.getRun(id) })
    api.entityTypes.capabilities = capabilities
    await renderApp(api, "/admin/workflow-runs/waiting")
    await expect.element(heading()).toBeVisible()
    await new Promise((r) => setTimeout(r, 200))
    expect(numbers()).toEqual([plain, plain])
  })
})
