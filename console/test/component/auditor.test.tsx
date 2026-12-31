// TICK-1970 (S88), Build 7: auditors in the audit log (specs-auditor.md, acceptance criteria 1 to 6).
import { beforeEach, describe, expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"
import { NavaProblem, type NavaClient } from "@nava/sdk"

import { adminApi } from "./admin-fake"
import { axeViolations, ME, renderApp } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const ENTRY = {
  id: "10000000-0000-4000-8000-000000000001",
  occurred_at: "2026-12-08T10:04:00Z",
  domain: "record",
  action: "update",
  subject_type: "record",
  subject_id: "20000000-0000-4000-8000-000000000001",
  source: "api",
  causation_depth: 0,
  backfilled: false,
  diff_truncated: false,
  diff_nul_escaped: false,
  diff_redacted: false,
  actor_principal_id: ME.user_id,
  seq: 1,
  diff: [{ op: "replace", path: "/state", value: "resolved" }],
}

/** Every SDK call by name, so a test can say what a page did not ask for. */
function setup(groups: string[], opts: { listError?: Error } = {}) {
  const made: string[] = []
  const filters: unknown[] = []
  const exports: unknown[] = []
  const base = adminApi({ version: { version: 1 }, access: null }).api as unknown as Record<string, Record<string, unknown>>
  const all: Record<string, Record<string, unknown>> = {
    ...base,
    me: { ...base.me, get: async () => ({ ...ME, group_paths: groups.map((path, i) => ({ id: `g${i}`, path })) }) },
    principals: { list: async (ids: string[]) => ids.map((id) => ({ id, display_name: "Omar Farouk" })) },
    audit: {
      listPage: async (o: unknown) => {
        filters.push(o)
        if (opts.listError) throw opts.listError
        return { items: [ENTRY] }
      },
      export: async (o: unknown) => {
        exports.push(o)
        return { blob: new Blob(["{}\n"]), contentType: "application/x-ndjson" }
      },
    },
  }
  const api = Object.fromEntries(
    Object.entries(all).map(([space, methods]) => [
      space,
      Object.fromEntries(
        Object.entries(methods).map(([name, fn]) => [
          name,
          (...args: unknown[]) => {
            made.push(`${space}.${name}`)
            return (fn as (...a: unknown[]) => unknown)(...args)
          },
        ]),
      ),
    ]),
  ) as unknown as NavaClient
  return { api, made, filters, exports }
}

/** What the shell itself asks, on every page: who the caller is and which types they work. */
const SHELL = new Set(["me.get", "me.getTimeZone", "entityTypes.list", "entityTypes.capabilities"])

const nav = () => document.querySelector('nav[aria-label]')!
const navLinks = () => [...nav().querySelectorAll("a")].map((a) => [a.textContent, a.getAttribute("href")])
const role = () => document.querySelector('[data-testid="tenant-name"]')?.textContent ?? ""
const openMenu = async () => {
  await page.getByTestId("account-menu").click()
  await expect.element(page.getByRole("menuitem", { name: "Sign out" })).toBeVisible()
}

beforeEach(async () => {
  await page.viewport(1280, 800)
})

describe("an auditor", () => {
  it("opens the audit log from the account menu, opens an entry and exports", async () => {
    const { api, exports } = setup(["service-desk", "/auditors"])
    await renderApp(api, "/portal")
    await openMenu()
    await page.getByRole("menuitem", { name: "Admin" }).click()
    await expect.element(page.getByRole("heading", { name: "Audit log" })).toBeVisible()
    await page.getByRole("button", { name: "Entry #1" }).click()
    await expect.element(page.getByTestId("audit-diff")).toBeVisible()
    await page.getByRole("button", { name: "Export" }).click()
    await page.getByRole("dialog").getByRole("button", { name: "Download export" }).click()
    await expect.poll(() => exports.length).toBe(1)
  })

  it("has exactly two links in the side menu, reads as Auditor and counts no requests", async () => {
    const { api, made } = setup(["auditors", "service-desk"])
    await renderApp(api, "/admin/audit")
    await expect.element(page.getByRole("heading", { name: "Audit log" })).toBeVisible()
    expect(navLinks()).toEqual([["Workflows", "/admin/workflows"], ["Audit log", "/admin/audit"]])
    expect(nav().textContent).not.toContain("Embedding")
    expect(role()).toContain("Auditor")
    expect(made.filter((m) => m.startsWith("access"))).toEqual([])
    expect(await axeViolations()).toEqual([])
  })

  it.each([
    "/admin",
    "/admin/types/new",
    "/admin/types/incident",
    "/admin/types/nothing-here",
    "/admin/types/incident/edit",
    "/admin/types/incident/access",
    "/admin/workflows/incident-escalation",
    "/admin/access-change-requests",
    "/admin/access-change-requests/abc",
    "/admin/settings/two-person",
    "/admin/theme",
  ])("is refused on %s, and its data is not asked for", async (address) => {
    const { api, made } = setup(["auditors"])
    await renderApp(api, address)
    await expect.element(page.getByRole("alert").getByRole("heading", { name: "Only tenant admins can open this page" })).toBeVisible()
    await expect.element(page.getByText("As an auditor, you can open Workflows and the audit log.")).toBeVisible()
    await expect.element(page.getByRole("link", { name: "Open the audit log" })).toHaveAttribute("href", "/admin/audit")
    await new Promise((r) => setTimeout(r, 200))
    expect(made.filter((m) => !SHELL.has(m))).toEqual([])
  })

  it("reaches the button first after the header, and the refusal is accessible", async () => {
    const { api } = setup(["auditors"])
    await renderApp(api, "/admin/theme")
    const link = page.getByRole("link", { name: "Open the audit log" })
    await expect.element(link).toBeVisible()
    expect(document.querySelector("header + main :is(a, button)")).toBe(link.element())
    expect(link.element().getBoundingClientRect().height).toBeGreaterThanOrEqual(44)
    expect(await axeViolations()).toEqual([])
    link.element().focus()
    await userEvent.keyboard("{Enter}")
    await expect.element(page.getByRole("heading", { name: "Audit log" })).toBeVisible()
  })

  it("who is refused by the API gets the admin console refusal", async () => {
    const { api } = setup(["auditors"], { listError: new NavaProblem({ status: 403, code: "forbidden", title: "forbidden", detail: "" }) })
    await renderApp(api, "/admin/audit")
    await expect.element(page.getByText("You don't have access to the admin console")).toBeVisible()
  })

  it("can filter the log to workflow runs", async () => {
    const { api, filters } = setup(["auditors"])
    await renderApp(api, "/admin/audit")
    await page.getByRole("combobox", { name: "Subject" }).selectOptions("workflow_run")
    await expect.poll(() => filters.at(-1)).toMatchObject({ subject_type: "workflow_run" })
  })
})

describe("others", () => {
  it.each([[["service-desk"]], [["auditors/external"]], [["team/auditors"]]])("staff in %s get no Admin, and today's refusal on the audit log", async (groups) => {
    const { api, made } = setup(groups)
    await renderApp(api, "/admin/audit")
    await expect.element(page.getByText("You don't have access to the admin console")).toBeVisible()
    expect(made).not.toContain("audit.listPage")
    expect(role()).not.toContain("Auditor")
    await openMenu()
    expect(document.querySelector('[role="menuitem"][href^="/admin"]')).toBeNull()
  })

  it("someone in both groups sees what a tenant admin sees", async () => {
    const { api } = setup(["admins", "auditors"])
    await renderApp(api, "/admin/audit")
    await expect.element(page.getByRole("heading", { name: "Audit log" })).toBeVisible()
    expect(navLinks().map(([, href]) => href)).toEqual(["/admin", "/admin/workflows", "/admin/audit", "/admin/access-change-requests", "/admin/settings/two-person", "/admin/theme"])
    expect(role()).toContain("Admin")
    expect(role()).not.toContain("Auditor")
    await openMenu()
    expect(document.querySelectorAll('[role="menuitem"][href^="/admin"]')).toHaveLength(1)
    expect(document.querySelector('[role="menuitem"][href="/admin"]')).not.toBeNull()
  })
})
