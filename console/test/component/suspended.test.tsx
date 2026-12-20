// CI-15 (TICK-1496): a suspended organization (403 `tenant_suspended`) shows one full-screen notice in place of
// the shell, at sign-in and mid-session on a portal, workspace and admin screen. The suspend API does not exist
// yet (TICK-1495), so the 403 and the later 200 are faked here.
import * as React from "react"
import { afterEach, describe, expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"
import { QueryCache, QueryClient, MutationCache } from "@tanstack/react-query"
import { createMemoryHistory, RouterProvider } from "@tanstack/react-router"
import { NavaProblem, type NavaClient } from "@nava/sdk"
import { cleanup, render } from "vitest-browser-react"

import { clearSuspended, handleSuspension } from "~/auth/suspension"
import { createAppRouter } from "~/routes/router"
import { SuspensionGate } from "~/states/states"
import { axeViolations, fakeApi, Providers, ME } from "./harness"

const auth = vi.hoisted(() => ({ switchTenant: vi.fn(), signOut: vi.fn(), expireSession: vi.fn(), signIn: vi.fn() }))
vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), ...auth }))

// What api/errors.yaml defines for the code: the page must show this `detail`, not text of its own.
const DETAIL = "Your organization's access is suspended. Contact your administrator."
const suspendedProblem = (detail = DETAIL) => new NavaProblem({ status: 403, code: "tenant_suspended", title: "Organization suspended", detail })

afterEach(async () => {
  await cleanup() // unmount first: clearing the store under a mounted gate would remount the app and re-suspend
  clearSuspended()
  vi.clearAllMocks()
})

/** The fake API plus a switch: while `state.suspended`, every call answers 403 tenant_suspended. */
function suspendable(over: Parameters<typeof fakeApi>[0] = {}) {
  const { api: inner } = fakeApi({ types: [], ...over, me: { group_paths: [{ id: "g", path: "/admins" }], ...(over.me instanceof Error ? {} : over.me) } })
  const state = { suspended: false, other403: false, calls: 0, meCalls: 0, me: null as null | (() => Promise<never>) }
  const wrap = <T extends object>(o: T): T =>
    new Proxy(o, {
      get(target, key, receiver) {
        const v = Reflect.get(target, key, receiver)
        if (typeof v === "function") {
          return (...args: unknown[]) => {
            state.calls++
            if (key === "get" && target === (inner.me as object)) state.meCalls++
            if (key === "get" && target === (inner.me as object) && state.me) return state.me()
            if (state.suspended) return Promise.reject(suspendedProblem())
            if (state.other403) return Promise.reject(new NavaProblem({ status: 403, code: "forbidden", title: "Forbidden", detail: "no" }))
            return (v as (...a: unknown[]) => unknown).apply(target, args)
          }
        }
        return v && typeof v === "object" ? wrap(v as object) : v
      },
    })
  return { api: wrap(inner) as NavaClient, state }
}

function client() {
  const c: QueryClient = new QueryClient({
    queryCache: new QueryCache({ onError: (e) => handleSuspension(e, () => c.clear()) }),
    mutationCache: new MutationCache({ onError: (e) => handleSuspension(e, () => c.clear()) }),
    defaultOptions: { queries: { retry: false } },
  })
  return c
}

async function open(api: NavaClient, path: string) {
  const qc = client()
  const router = createAppRouter(qc, createMemoryHistory({ initialEntries: [path] }))
  await render(
    <Providers api={api} queryClient={qc}>
      <SuspensionGate onOtherAccount={() => void auth.switchTenant()}>
        <RouterProvider router={router} />
      </SuspensionGate>
    </Providers>,
  )
  return qc
}

describe("a suspended organization", () => {
  it("at sign-in shows the notice with the server's detail, focus on the heading, and nothing else", async () => {
    const { api, state } = suspendable()
    state.suspended = true
    await open(api, "/portal")
    await expect.element(page.getByRole("heading", { name: "Organization suspended" })).toBeVisible()
    await expect.element(page.getByRole("alert")).toHaveTextContent(DETAIL)
    expect(document.activeElement).toBe(page.getByRole("heading", { name: "Organization suspended" }).element())
    expect(document.querySelector('[data-testid="state-no-access"], [data-testid="account-menu"]')).toBeNull()
    expect(await axeViolations()).toEqual([])
  })

  it("shows the problem's own detail, not a copy of it", async () => {
    const { api, state } = suspendable()
    state.me = () => Promise.reject(suspendedProblem("Custom words from the server."))
    await open(api, "/portal")
    await expect.element(page.getByRole("alert")).toHaveTextContent("Custom words from the server.")
  })

  for (const path of ["/portal", "/workspace", "/admin"]) {
    it(`mid-session on ${path}: no tenant data stays in the DOM or the cache, and nothing is requested`, async () => {
      const { api, state } = suspendable()
      const qc = await open(api, path)
      await expect.element(page.getByTestId("account-menu")).toBeVisible()
      expect(document.body.textContent).toContain("Acme Corp")
      state.suspended = true
      await qc.invalidateQueries()
      await expect.element(page.getByRole("heading", { name: "Organization suspended" })).toBeVisible()
      await vi.waitFor(() => expect(qc.getQueryCache().getAll()).toHaveLength(0))
      expect(document.body.textContent).not.toContain("Acme Corp")
      expect(document.body.textContent).not.toContain(ME.display_name!)
      const before = state.calls
      await new Promise((r) => setTimeout(r, 300))
      expect(state.calls).toBe(before)
      expect(location.pathname).not.toContain("sign")
    })
  }

  it("Retry: still suspended stays on the page, running shows Checking access, then reactivation returns to the app", async () => {
    const { api, state } = suspendable()
    state.suspended = true
    await open(api, "/portal")
    const retry = page.getByRole("button", { name: "Retry" })
    await retry.click()
    await expect.element(page.getByRole("heading", { name: "Organization suspended" })).toBeVisible()
    expect(state.meCalls).toBe(2) // the sign-in call and Retry's: no other request
    state.suspended = false
    await page.getByRole("button", { name: "Retry" }).click()
    await expect.element(page.getByTestId("account-menu")).toBeVisible()
    expect(document.querySelector('[data-testid="state-suspended"]')).toBeNull()
  })

  it("while Retry runs the button is disabled and busy, and the other button stays usable", async () => {
    const { api, state } = suspendable()
    state.suspended = true
    await open(api, "/portal")
    let release: () => void = () => {}
    const gate = new Promise<void>((r) => (release = r))
    state.me = async () => {
      await gate
      throw suspendedProblem()
    }
    await page.getByRole("button", { name: "Retry" }).click()
    const busy = page.getByRole("button", { name: "Checking access…" })
    await expect.element(busy).toBeDisabled()
    await expect.element(busy).toHaveAttribute("aria-busy", "true")
    await expect.element(page.getByRole("button", { name: "Sign in with another account" })).toBeEnabled()
    release()
    await expect.element(page.getByRole("button", { name: "Retry" })).toBeEnabled()
  })

  it("Retry failing another way shows that failure's usual state", async () => {
    const { api, state } = suspendable()
    state.suspended = true
    await open(api, "/portal")
    state.me = () => Promise.reject(new TypeError("Failed to fetch"))
    await page.getByRole("button", { name: "Retry" }).click()
    await expect.element(page.getByTestId("state-offline")).toBeVisible()
  })

  it("tab order is Retry, then Sign in with another account, which signs in again", async () => {
    const { api, state } = suspendable()
    state.suspended = true
    await open(api, "/portal")
    await userEvent.tab()
    expect(document.activeElement).toBe(page.getByRole("button", { name: "Retry" }).element())
    await userEvent.tab()
    expect(document.activeElement).toBe(page.getByRole("button", { name: "Sign in with another account" }).element())
    await userEvent.keyboard("{Enter}")
    expect(auth.switchTenant).toHaveBeenCalledTimes(1)
  })

  it("an ordinary 403 is unchanged: no suspended notice", async () => {
    const { api, state } = suspendable()
    state.other403 = true
    await open(api, "/portal")
    await expect.element(page.getByTestId("state-no-access")).toBeVisible()
    expect(document.querySelector('[data-testid="state-suspended"]')).toBeNull()
  })
})
