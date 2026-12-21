// CI-15 (TICK-1496): a suspended organization (403 `tenant_suspended`) shows one full-screen notice in place of
// the shell, at sign-in and mid-session on a portal, workspace and admin screen, and after a direct API call.
// Real createApi() and createQueryClient(); only the network is faked: the suspend API is TICK-1495, so the 403
// and the later 200 are faked here.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"
import type { QueryClient } from "@tanstack/react-query"
import { createMemoryHistory, RouterProvider } from "@tanstack/react-router"
import { cleanup, render } from "vitest-browser-react"

import { createApi } from "~/api/client"
import { createQueryClient } from "~/api/query"
import { setCacheCleaner } from "~/auth/session"
import { clearSuspended } from "~/auth/suspension"
import { createAppRouter } from "~/routes/router"
import { SuspensionGate } from "~/states/states"
import { axeViolations, ME, Providers } from "./harness"

const auth = vi.hoisted(() => ({ switchTenant: vi.fn(), signOut: vi.fn(), expireSession: vi.fn(), signIn: vi.fn(), markApiAccepted: vi.fn(), getToken: vi.fn(async () => "token") }))
vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), ...auth }))

// What api/errors.yaml defines for the code: the page must show this `detail`, not text of its own.
const DETAIL = "Your organization's access is suspended. Contact your administrator."
const problem = (status: number, code: string, detail: string) =>
  new Response(JSON.stringify({ type: `urn:nava:problem:${code}`, title: code, status, code, detail, instance: "urn:x" }), { status, headers: { "content-type": "application/problem+json" } })
const json = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { "content-type": "application/json" } })

/** The network: while `suspended`, every API call answers 403 tenant_suspended. */
const net = { suspended: false, detail: DETAIL, other403: false, calls: [] as string[], me: null as null | (() => Response | Promise<Response>) }

function route(path: string): Response {
  if (path === "/api/v1/me") return json({ ...ME, group_paths: [{ id: "g", path: "/admins" }] })
  if (path === "/api/v1/entity-types") return json({ items: [{ key: "incident", name: "Incident", number_prefix: "INC", numbering_mode: "gaps", current_version: 1, updated_at: "2026-12-01T10:00:00Z" }] })
  if (path === "/api/v1/records/incident") return json({ items: [], total: 0, total_state: "exact" })
  if (path === "/api/v1/entity-types/incident/capabilities") return json({ ops: ["read", "create", "write", "internal"], readable: ["title"], writable: ["title"] })
  if (path === "/api/v1/tenant/settings/time-zone") return json({ time_zone: "Europe/Berlin" })
  if (path === "/api/v1/tenant/settings/theme") return json({ light: {} })
  return problem(404, "not_found", "")
}

beforeEach(() => {
  Object.assign(net, { suspended: false, detail: DETAIL, other403: false, calls: [], me: null })
  vi.stubGlobal("fetch", async (input: Request) => {
    const path = new URL(input.url).pathname
    net.calls.push(path)
    if (path === "/api/v1/me" && net.me) return net.me()
    if (net.suspended) return problem(403, "tenant_suspended", net.detail)
    if (net.other403) return problem(403, "forbidden", "no")
    return route(path)
  })
})

afterEach(async () => {
  await cleanup() // unmount first: clearing the store under a mounted gate would remount the app and re-suspend
  clearSuspended()
  vi.unstubAllGlobals()
  vi.clearAllMocks()
})

async function open(path: string) {
  const qc: QueryClient = createQueryClient()
  setCacheCleaner(() => qc.clear())
  const api = createApi("http://localhost")
  const router = createAppRouter(qc, createMemoryHistory({ initialEntries: [path] }))
  await render(
    <Providers api={api} queryClient={qc}>
      <SuspensionGate onOtherAccount={() => void auth.switchTenant()}>
        <RouterProvider router={router} />
      </SuspensionGate>
    </Providers>,
  )
  return { qc, api }
}

const heading = () => page.getByRole("heading", { name: "Organization suspended" })
const meCalls = () => net.calls.filter((p) => p === "/api/v1/me").length

describe("a suspended organization", () => {
  it("at sign-in shows the notice with the server's detail, focus on the heading, 44px buttons, and nothing else", async () => {
    net.suspended = true
    await open("/portal")
    await expect.element(heading()).toBeVisible()
    await expect.element(page.getByRole("alert")).toHaveTextContent(DETAIL)
    expect(document.activeElement).toBe(heading().element())
    expect(document.querySelector('[data-testid="state-no-access"], [data-testid="account-menu"]')).toBeNull()
    for (const name of ["Retry", "Sign in with another account"]) expect(page.getByRole("button", { name }).element().getBoundingClientRect().height).toBe(44)
    expect(await axeViolations()).toEqual([])
  })

  it("shows the problem's own detail, not a copy of it", async () => {
    net.suspended = true
    net.detail = "Custom words from the server."
    await open("/portal")
    await expect.element(page.getByRole("alert")).toHaveTextContent("Custom words from the server.")
  })

  for (const path of ["/portal", "/workspace", "/admin"]) {
    it(`mid-session on ${path}: no tenant data stays in the DOM or the cache, and nothing is requested`, async () => {
      const { qc } = await open(path)
      await expect.element(page.getByTestId("account-menu")).toBeVisible()
      expect(document.body.textContent).toContain("Acme Corp")
      net.suspended = true
      await qc.invalidateQueries()
      await expect.element(heading()).toBeVisible()
      await vi.waitFor(() => expect(qc.getQueryCache().getAll()).toHaveLength(0))
      expect(document.body.textContent).not.toContain("Acme Corp")
      expect(document.body.textContent).not.toContain(ME.display_name!)
      const before = net.calls.length
      await new Promise((r) => setTimeout(r, 300))
      expect(net.calls.length).toBe(before)
      expect(auth.expireSession).not.toHaveBeenCalled()
    })
  }

  it("a direct API call (a ticket save, outside the query client) shows the notice too", async () => {
    const { qc, api } = await open("/portal")
    await expect.element(page.getByTestId("account-menu")).toBeVisible()
    net.suspended = true
    await expect(api.records.update("incident", "00000000-0000-4000-8000-000000000001", { title: "x" }, { version: 1 })).rejects.toMatchObject({ code: "tenant_suspended" })
    await expect.element(heading()).toBeVisible()
    await vi.waitFor(() => expect(qc.getQueryCache().getAll()).toHaveLength(0))
    expect(document.body.textContent).not.toContain("Acme Corp")
  })

  it("Retry: still suspended stays on the page with focus still on Retry; after reactivation it returns to the app", async () => {
    net.suspended = true
    await open("/portal")
    await expect.element(heading()).toBeVisible()
    await userEvent.tab()
    const retry = page.getByRole("button", { name: "Retry" })
    expect(document.activeElement).toBe(retry.element())
    await userEvent.keyboard("{Enter}")
    await vi.waitFor(() => expect(meCalls()).toBe(2))
    await expect.element(retry).toBeEnabled()
    expect(document.activeElement).toBe(retry.element()) // not the heading, not the body
    const before = net.calls.length
    expect(net.calls.slice(before - 1)).toEqual(["/api/v1/me"]) // the sign-in call, then Retry's alone
    net.suspended = false
    await retry.click()
    await expect.element(page.getByTestId("account-menu")).toBeVisible()
    expect(document.querySelector('[data-testid="state-suspended"]')).toBeNull()
  })

  it("Retry success clears the cache again before storing /me: a late answer leaves nothing behind", async () => {
    net.suspended = true
    const { qc } = await open("/portal")
    await expect.element(heading()).toBeVisible()
    qc.setQueryData(["late-save-answer"], { secret: "old tenant data" }) // a write that landed after the clear
    net.suspended = false
    await page.getByRole("button", { name: "Retry" }).click()
    await expect.element(page.getByTestId("account-menu")).toBeVisible()
    expect(qc.getQueryData(["late-save-answer"])).toBeUndefined()
  })

  it("while Retry runs the button is aria-disabled and busy, keeps focus, ignores a second press; the other button stays usable", async () => {
    net.suspended = true
    await open("/portal")
    await expect.element(heading()).toBeVisible()
    let release: () => void = () => {}
    const gate = new Promise<void>((r) => (release = r))
    net.me = async () => {
      await gate
      return problem(403, "tenant_suspended", DETAIL)
    }
    await userEvent.tab()
    await userEvent.keyboard("{Enter}")
    const busy = page.getByRole("button", { name: "Checking access…" })
    await expect.element(busy).toHaveAttribute("aria-disabled", "true")
    await expect.element(busy).toHaveAttribute("aria-busy", "true")
    expect(busy.element().hasAttribute("disabled")).toBe(false)
    expect(document.activeElement).toBe(busy.element())
    await userEvent.keyboard("{Enter}")
    await expect.element(page.getByRole("button", { name: "Sign in with another account" })).toBeEnabled()
    release()
    await expect.element(page.getByRole("button", { name: "Retry" })).toHaveAttribute("aria-disabled", "false")
    expect(meCalls()).toBe(2) // sign-in and one Retry
  })

  it("Retry failing another way shows that failure's state, and its Retry asks /me in the same press and refocuses the heading", async () => {
    net.suspended = true
    await open("/portal")
    await expect.element(heading()).toBeVisible()
    net.me = () => Promise.reject(new TypeError("Failed to fetch"))
    await page.getByRole("button", { name: "Retry" }).click()
    await expect.element(page.getByTestId("state-offline")).toBeVisible()
    const before = meCalls()
    net.me = null // still suspended
    await page.getByRole("button", { name: "Try again" }).click()
    await expect.element(heading()).toBeVisible()
    expect(meCalls()).toBe(before + 1)
    await vi.waitFor(() => expect(document.activeElement).toBe(heading().element()))
  })

  it("a 401 on Retry takes the usual sign-in path (the session ends), not a state of its own", async () => {
    net.suspended = true
    await open("/portal")
    await expect.element(heading()).toBeVisible()
    net.me = async () => problem(401, "unauthorized", "")
    await page.getByRole("button", { name: "Retry" }).click()
    await vi.waitFor(() => expect(auth.expireSession).toHaveBeenCalled())
    expect(document.querySelector('[data-testid="state-session-expired"]')).toBeNull()
  })

  it("tab order is Retry, then Sign in with another account, which signs in again", async () => {
    net.suspended = true
    await open("/portal")
    await expect.element(heading()).toBeVisible()
    await userEvent.tab()
    expect(document.activeElement).toBe(page.getByRole("button", { name: "Retry" }).element())
    await userEvent.tab()
    expect(document.activeElement).toBe(page.getByRole("button", { name: "Sign in with another account" }).element())
    await userEvent.keyboard("{Enter}")
    expect(auth.switchTenant).toHaveBeenCalledTimes(1)
  })

  it("an ordinary 403 is unchanged: no suspended notice", async () => {
    net.other403 = true
    await open("/portal")
    await expect.element(page.getByTestId("state-no-access")).toBeVisible()
    expect(document.querySelector('[data-testid="state-suspended"]')).toBeNull()
  })
})
