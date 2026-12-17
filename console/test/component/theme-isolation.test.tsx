/* eslint-disable no-restricted-syntax -- tenant colour values are the data under test, not styling. */
// TICK-1411 security review: tenant A's theme must leave the page with tenant A's session. A sign-out in another tab
// does not reload this one, so nothing but the unmount takes the sheet away.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { createMemoryHistory, RouterProvider } from "@tanstack/react-router"
import type { TenantTheme } from "@nava/sdk"
import { afterEach, expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { render } from "vitest-browser-react"

import { App } from "~/App"
import { CHANNEL_NAME, initSession, PENDING_KEY, setCacheCleaner } from "~/auth/session"
import { encodeState } from "~/auth/pkce"
import { ME_KEY } from "~/hooks/useMe"
import { createAppRouter } from "~/routes/router"
import { fakeApi, ME, Providers } from "./harness"

const A: TenantTheme = { light: { "color-accent": "#0f766e" } }
const B: TenantTheme = { light: { "color-accent": "#7c2d12" } }
const DEFAULT = "#1f5fbf"
const accent = () => getComputedStyle(document.documentElement).getPropertyValue("--nava-color-accent").trim()
const b64 = (o: unknown) => btoa(JSON.stringify(o)).replace(/=+$/, "")

const home = window.location.href
afterEach(() => {
  vi.unstubAllGlobals()
  setCacheCleaner(() => {})
  window.history.replaceState(null, "", home)
})

it("a sign-out in another tab removes the theme without a reload, and drops it from the cache", async () => {
  const state = encodeState("s", "/portal")
  window.sessionStorage.setItem(PENDING_KEY, JSON.stringify({ state, verifier: "v", nonce: "n", expires: Date.now() + 60_000 }))
  window.history.replaceState(null, "", `/portal?code=c&state=${encodeURIComponent(state)}`)
  const jwt = `${b64({ alg: "none" })}.${b64({ nonce: "n", organization: ["acme"] })}.x`
  vi.stubGlobal("fetch", async (url: string) => {
    if (!url.endsWith("/protocol/openid-connect/token")) throw new Error(`unexpected call: ${url}`)
    return Response.json({ access_token: jwt, refresh_token: "r", id_token: jwt, expires_in: 3600, token_type: "Bearer" })
  })
  const { session } = await initSession({ issuer: `${window.location.origin}/realms/nava`, client_id: "console", build_id: "t" } as never)
  await session.start()
  const { api } = fakeApi()
  api.tenantSettings.getTheme = async () => ({ ...A, etag: '"a"' })
  const queryClient = new QueryClient()
  setCacheCleaner(() => queryClient.clear())
  await render(<App queryClient={queryClient} api={api} session={session} updateAvailable={false} />)
  await expect.poll(accent).toBe("#0f766e")

  const other = new BroadcastChannel(CHANNEL_NAME)
  other.postMessage({ type: "logout" })
  await expect.poll(() => session.getSnapshot().phase).toBe("signed-out")
  await expect.poll(accent).toBe(DEFAULT)
  expect(queryClient.getQueryCache().getAll()).toEqual([])
  other.close()
})

it("a tenant change drops A's theme at once, and A's late answer never paints B's portal", async () => {
  const { api } = fakeApi()
  const answers: Array<(t: TenantTheme) => void> = []
  api.tenantSettings.getTheme = () => new Promise((r) => void answers.push((t) => r({ ...t, etag: '"x"' })))
  const qc = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } })
  const router = createAppRouter(qc, createMemoryHistory({ initialEntries: ["/portal"] }))
  await render(
    <Providers api={api}>
      <QueryClientProvider client={qc}><RouterProvider router={router} /></QueryClientProvider>
    </Providers>,
  )
  const be = (id: string) => qc.setQueryData(ME_KEY, { ...ME, tenant_id: id })
  await expect.poll(() => answers.length).toBe(1)

  // Tenant B is on screen while A's read is still out.
  be("tenant-b")
  await expect.poll(() => answers.length).toBe(2)
  answers[0]!(A)
  await new Promise((r) => setTimeout(r, 100))
  expect(accent()).toBe(DEFAULT)
  answers[1]!(B)
  await expect.poll(accent).toBe("#7c2d12")

  // From a painted tenant to one whose read has not answered: the defaults, not the last tenant's colours.
  be("tenant-c")
  await expect.poll(() => answers.length).toBe(3)
  expect(accent()).toBe(DEFAULT)
})

it("leaving the portal for another area removes the theme", async () => {
  const { api } = fakeApi({ me: { group_paths: [{ id: "g0", path: "admins" }] } })
  api.tenantSettings.getTheme = async () => ({ ...A, etag: '"a"' })
  const qc = new QueryClient()
  const router = createAppRouter(qc, createMemoryHistory({ initialEntries: ["/portal"] }))
  await render(
    <Providers api={api}>
      <QueryClientProvider client={qc}><RouterProvider router={router} /></QueryClientProvider>
    </Providers>,
  )
  await expect.poll(accent).toBe("#0f766e")
  await router.navigate({ to: "/admin" })
  await expect.element(page.getByRole("link", { name: "Portal theme" })).toBeVisible()
  expect(accent()).toBe(DEFAULT)
})
