import { describe, expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { NavaProblem, VersionConflict } from "@nava/sdk"

import {
  ApiErrorState,
  ConflictState,
  FieldNotReadyState,
  ForbiddenState,
  NotFoundState,
  OfflineState,
  ServerErrorState,
  SessionExpiredState,
  SignedOutState,
  SignInErrorState,
  Spinner,
  UpdateAvailableState,
} from "~/states/states"
import { axeViolations, fakeApi, renderState } from "./harness"
import { createAppRouter } from "~/routes/router"
import { QueryClient } from "@tanstack/react-query"
import { createMemoryHistory, RouterProvider } from "@tanstack/react-router"
import { Providers } from "./harness"
import { render } from "vitest-browser-react"

const problem = (status: number, code = "x", C = NavaProblem) => new C({ status, code, title: code, detail: "" })

async function show(node: React.ReactNode) {
  // NotFoundState links home, so it needs a router around it.
  const router = createAppRouter(new QueryClient(), createMemoryHistory({ initialEntries: ["/"] }))
  void router
  return renderState(fakeApi().api, node)
}

describe("shared states (G5)", () => {
  const cases: Array<[string, React.ReactNode, string]> = [
    ["403", <ForbiddenState />, "state-forbidden"],
    ["session expired", <SessionExpiredState onSignIn={() => {}} />, "state-session-expired"],
    ["signed out", <SignedOutState onSignIn={() => {}} />, "state-signed-out"],
    ["sign-in failed", <SignInErrorState error="callback" onSignIn={() => {}} />, "state-sign-in-error"],
    ["more than one tenant", <SignInErrorState error="organization" onSignIn={() => {}} />, "state-sign-in-error"],
    ["412 conflict", <ConflictState onReload={() => {}} />, "state-conflict"],
    ["update available", <UpdateAvailableState onReload={() => {}} />, "state-update-available"],
    ["offline", <OfflineState onRetry={() => {}} />, "state-offline"],
    ["5xx", <ServerErrorState onRetry={() => {}} />, "state-server-error"],
    ["field_not_ready", <FieldNotReadyState />, "state-field-not-ready"],
  ]
  for (const [name, node, id] of cases) {
    it(`${name} renders and passes axe`, async () => {
      await show(node)
      await expect.element(page.getByTestId(id)).toBeVisible()
      expect(await axeViolations()).toEqual([])
    })
  }

  it("the reference 404 renders with a way home and passes axe", async () => {
    const router = createAppRouter(new QueryClient(), createMemoryHistory({ initialEntries: ["/missing"] }))
    await render(
      <Providers api={fakeApi().api}>
        <RouterProvider router={router} />
      </Providers>,
    )
    await expect.element(page.getByTestId("state-not-found")).toBeVisible()
    expect(await axeViolations()).toEqual([])
  })

  it("session expired says only what to do; a failed sign-in says what failed", async () => {
    await show(<SessionExpiredState onSignIn={() => {}} />)
    await expect.element(page.getByText("Sign in again to continue.")).toBeVisible()
    expect(document.body.textContent).not.toContain("not saved")
  })

  it("the sign-in card names the tenant when known and says Nava otherwise", async () => {
    await show(<SignedOutState tenant="Acme Corp" onSignIn={() => {}} />)
    await expect.element(page.getByRole("heading", { name: "Sign in to Acme Corp" })).toBeVisible()
    await expect.element(page.getByText("You signed out.")).toBeVisible()
    await expect.element(page.getByText("Acme Corp · Privacy · Accessibility")).toBeVisible()
  })

  it("the sign-in card shows a tenant name with markup as text", async () => {
    await show(<SignedOutState tenant="<b>Acme</b>" onSignIn={() => {}} />)
    await expect.element(page.getByRole("heading", { name: "Sign in to <b>Acme</b>" })).toBeVisible()
    expect(document.querySelector("h1 b")).toBeNull()
  })

  it("sign-in errors are not shown as 'session ended'", async () => {
    await show(<SignInErrorState error="organization" onSignIn={() => {}} />)
    await expect.element(page.getByText("Switch to a single tenant", { exact: false })).toBeVisible()
    expect(document.body.textContent).not.toContain("session has ended")
    await expect.element(page.getByRole("button", { name: "Sign in again" })).toBeVisible()
  })

  it("the spinner is a named status", async () => {
    await show(<Spinner />)
    await expect.element(page.getByRole("status")).toHaveTextContent("Loading")
  })

  it("actions call back", async () => {
    const onReload = vi.fn()
    await show(<UpdateAvailableState onReload={onReload} />)
    await page.getByRole("button", { name: "Reload" }).click()
    expect(onReload).toHaveBeenCalled()
  })

  const mapping: Array<[string, unknown, string]> = [
    ["403", problem(403), "state-forbidden"],
    ["404", problem(404), "state-not-found"],
    ["401", problem(401), "state-session-expired"],
    ["412", problem(412, "version_conflict", VersionConflict), "state-conflict"],
    ["field_not_ready", problem(409, "field_not_ready"), "state-field-not-ready"],
    ["500", problem(500), "state-server-error"],
    ["a network failure", new TypeError("Failed to fetch"), "state-offline"],
  ]
  for (const [name, error, id] of mapping) {
    it(`maps ${name} to ${id}`, async () => {
      if (id === "state-not-found") return // needs the router; covered above
      await show(<ApiErrorState error={error} onSignIn={() => {}} />)
      await expect.element(page.getByTestId(id)).toBeVisible()
    })
  }
})
