import { describe, expect, it } from "vitest"
import { page, userEvent } from "vitest/browser"

import { expectNoAxeViolations, fakeApi, ID_A, ID_B, ID_C, ID_D, mount, problem, tenant } from "./harness"

const rows = [
  tenant(),
  tenant({ id: ID_B, display_name: "Northwind Health", state: "provisioning", domains: ["northwind.example"], created_at: "2026-12-20T12:05:00Z" }),
  tenant({ id: ID_C, display_name: null, domains: ["globex.example"], created_at: "2026-12-18T09:42:00Z" }),
  tenant({ id: ID_D, display_name: "Fabrikam Legal", state: "suspended", domains: ["fabrikam.example"], created_at: "2026-12-12T16:20:00Z" }),
]

describe("Tenants list", () => {
  it("shows name, domains, state, created, copyable id and the right action per state", async () => {
    const fake = fakeApi({ listTenants: async () => ({ tenants: rows }) })
    await mount({ fake })
    await expect.element(page.getByRole("heading", { name: "Tenants", level: 1 })).toBeVisible()
    await expect.element(page.getByRole("link", { name: "Acme Logistics" })).toBeVisible()
    await expect.element(page.getByText("acme-ops.example")).toBeVisible()
    await expect.element(page.getByText("2026-12-20 14:10")).toBeVisible()
    await expect.element(page.getByText("Unnamed customer")).toBeVisible()
    await expect.element(page.getByText("Showing 4 customers")).toBeVisible()
    await expect.element(page.getByRole("button", { name: "Copy id of Acme Logistics" })).toBeVisible()
    await expect.element(page.getByRole("button", { name: "Suspend Acme Logistics" })).toBeEnabled()
    await expect.element(page.getByRole("button", { name: "Reactivate Fabrikam Legal" })).toBeVisible()
    // A provisioning row: its age, Suspend disabled, the reason in words.
    await expect.element(page.getByText("Age: 2h 05m")).toBeVisible()
    await expect.element(page.getByText("Finish onboarding first")).toBeVisible()
    const disabled = page.getByRole("button", { name: "Suspend", exact: true })
    await expect.element(disabled).toBeDisabled()
  })

  it("shows a cancelled setup as Cancelled, with Suspend disabled and why, and clean-up only when it is pending", async () => {
    const cancelled = [
      tenant({ id: ID_B, display_name: "Contoso Retail", state: "abandoned", domains: ["contoso.example"], cleanup_pending: true }),
      tenant({ id: ID_C, display_name: "Litware Energy", state: "abandoned", domains: [] }),
    ]
    await mount({ fake: fakeApi({ listTenants: async () => ({ tenants: cancelled }) }) })
    await expect.element(page.getByText("Showing 2 customers")).toBeVisible()
    const row = (name: string) => page.getByRole("row", { name: new RegExp(name) })
    for (const name of ["Contoso Retail", "Litware Energy"]) {
      await expect.element(row(name).getByText("Cancelled", { exact: true })).toBeVisible()
      const suspend = row(name).getByRole("button", { name: "Suspend", exact: true })
      await expect.element(suspend).toBeDisabled()
      await expect.element(suspend).toHaveAccessibleDescription("Setup was cancelled")
    }
    await expect.element(row("Contoso Retail").getByText("Clean-up pending")).toBeVisible()
    expect(row("Litware Energy").getByText("Clean-up pending").query()).toBeNull()
    await expect.element(row("Litware Energy").getByText("No domains")).toBeVisible()
    expect(page.getByText("Finish onboarding first").query()).toBeNull()
    await expectNoAxeViolations()
  })

  it("filters by Cancelled, the last option, and keeps the filter on a reload", async () => {
    const fake = fakeApi({ listTenants: async () => ({ tenants: rows }) })
    const first = await mount({ fake })
    await expect.element(page.getByText("Showing 4 customers")).toBeVisible()
    const select = page.getByLabelText("State").element() as HTMLSelectElement
    expect([...select.options].at(-1)).toMatchObject({ value: "abandoned", text: "Cancelled" })
    await page.getByLabelText("State").selectOptions("Cancelled")
    await page.getByRole("button", { name: "Filter" }).click()
    await expect.poll(() => fake.calls.at(-1)?.args[0]).toEqual({ state: "abandoned" })
    const { pathname, search } = first.history.location
    await first.unmount()
    // A reload: the app starts again from the same address.
    const again = fakeApi({ listTenants: async () => ({ tenants: rows }) })
    await mount({ fake: again, path: pathname + search })
    await expect.poll(() => again.calls.at(-1)?.args[0]).toEqual({ state: "abandoned" })
    expect((page.getByLabelText("State").element() as HTMLSelectElement).value).toBe("abandoned")
  })

  it("shows a name holding markup as text", async () => {
    const hostile = '<img src=x onerror="window.__pwned=1"><b>bold</b>'
    const fake = fakeApi({ listTenants: async () => ({ tenants: [tenant({ display_name: hostile })]}) })
    await mount({ fake })
    await expect.element(page.getByRole("link", { name: hostile })).toBeVisible()
    expect(document.querySelector("main img")).toBeNull()
    expect(document.querySelector("main b")).toBeNull()
    expect((window as unknown as { __pwned?: number }).__pwned).toBeUndefined()
  })

  it("filters by state and exact domain and asks the API for exactly that", async () => {
    const fake = fakeApi({ listTenants: async () => ({ tenants: rows }) })
    await mount({ fake })
    await expect.element(page.getByText("Showing 4 customers")).toBeVisible()
    await page.getByLabelText("State").selectOptions("suspended")
    await page.getByLabelText("Exact domain").fill("Fabrikam.Example")
    await page.getByRole("button", { name: "Filter" }).click()
    await expect.poll(() => fake.calls.at(-1)?.args[0]).toEqual({ state: "suspended", domain: "fabrikam.example" })
  })

  it("loads the next page with Show more, from the last cursor", async () => {
    const fake = fakeApi({
      listTenants: async (p) => (p?.after ? { tenants: [rows[3]!] } : { tenants: [rows[0]!], next_after: ID_A }),
    })
    await mount({ fake })
    await page.getByRole("button", { name: "Show more" }).click()
    await expect.element(page.getByText("Showing 2 customers")).toBeVisible()
    expect(fake.calls.at(-1)?.args[0]).toMatchObject({ after: ID_A })
    expect(page.getByRole("button", { name: "Show more" }).query()).toBeNull()
  })

  it("says so when there are no customers, and when a filter matches none", async () => {
    const fake = fakeApi({ listTenants: async () => ({ tenants: [] }) })
    const first = await mount({ fake })
    await expect.element(page.getByTestId("tenants-empty")).toBeVisible()
    await first.unmount()
    await mount({ fake, path: "/tenants?state=active&domain=nobody.example" })
    await expect.element(page.getByTestId("tenants-nomatch")).toBeVisible()
    await expect.element(page.getByRole("button", { name: "Clear filters" })).toBeVisible()
  })

  it("shows a loading state, then an error with Try again that asks again", async () => {
    let n = 0
    let release: () => void = () => {}
    const gate = new Promise<void>((r) => (release = r))
    const fake = fakeApi({
      listTenants: async () => {
        n++
        if (n === 1) {
          await gate
          throw problem(500)
        }
        return { tenants: rows }
      },
    })
    await mount({ fake })
    await expect.element(page.getByTestId("tenants-loading")).toBeVisible()
    release()
    await expect.element(page.getByTestId("tenants-error")).toBeVisible()
    await page.getByRole("button", { name: "Try again" }).click()
    await expect.element(page.getByText("Showing 4 customers")).toBeVisible()
  })

  it("shows the Not allowed card on a 403", async () => {
    const fake = fakeApi({ listTenants: async () => { throw problem(403) } })
    let signedOut = 0
    await mount({ fake, signOut: () => signedOut++ })
    // No fixed flag: the 403 from the list itself must switch the app to the Not allowed card (not an empty page).
    await expect.element(page.getByRole("heading", { name: "You don't have access to the operator console" })).toBeVisible()
    expect(page.getByRole("link", { name: "Onboard tenant" }).query()).toBeNull()
    await page.getByRole("button", { name: "Sign out" }).click()
    expect(signedOut).toBe(1)
  })

  it("shows the session-ended card with Sign in when the session has ended", async () => {
    let signedIn = 0
    await mount({ fake: fakeApi(), phase: "error", signInAgain: () => signedIn++ })
    await expect.element(page.getByText("Your session has ended.")).toBeVisible()
    await page.getByRole("button", { name: "Sign in" }).click()
    expect(signedIn).toBe(1)
  })

  it("opens a tenant's page with the Suspend dialog from a row", async () => {
    const fake = fakeApi({ listTenants: async () => ({ tenants: rows }), getTenant: async () => ({ tenant: rows[0]!, etag: '"3"' }) })
    await mount({ fake })
    await page.getByRole("button", { name: "Suspend Acme Logistics" }).click()
    await expect.element(page.getByRole("dialog", { name: "Suspend Acme Logistics" })).toBeVisible()
  })

  it("passes axe loaded and tabs in reading order", async () => {
    const fake = fakeApi({ listTenants: async () => ({ tenants: rows }) })
    await mount({ fake })
    await expect.element(page.getByText("Showing 4 customers")).toBeVisible()
    await expectNoAxeViolations()
    // Keyboard: the skip link first, then the navigation, the page's own controls after.
    await userEvent.tab()
    expect(document.activeElement?.textContent).toBe("Skip to content")
    await userEvent.tab()
    expect(document.activeElement?.textContent).toContain("Tenants")
  })
})
