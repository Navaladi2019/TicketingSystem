import { describe, expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { NavaProblem } from "@nava/sdk"

import { TenantDateTime } from "~/i18n/TenantDateTime"
import { TimeZoneDialog } from "~/profile/TimeZoneDialog"
import { fakeApi, renderApp, renderState } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signOut: vi.fn(), switchTenant: vi.fn() }))

const problem = (status: number, code: string) => new NavaProblem({ status, code, title: code, detail: "" })

async function openDialog() {
  await page.getByTestId("account-menu").click()
  await page.getByRole("menuitem", { name: "Time zone" }).click()
}

describe("the time-zone profile control (ADR-013-A1)", () => {
  it("opens from the user menu, with no route, and offers the tenant default", async () => {
    const { api } = fakeApi({ me: { tenant_time_zone: "Europe/Berlin" } })
    await renderApp(api)
    await openDialog()
    await expect.element(page.getByRole("dialog")).toBeVisible()
    await expect.element(page.getByRole("option", { name: "Use tenant default: Europe/Berlin" })).toBeInTheDocument()
    expect(window.location.pathname).not.toContain("time-zone")
  })

  it("a save sends the ETag and one Idempotency-Key, and refreshes Me", async () => {
    const { api, calls } = fakeApi({ me: { time_zone: null } })
    const meGet = vi.spyOn(api.me, "get")
    await renderApp(api)
    await openDialog()
    await page.getByLabelText("Time zone").selectOptions("Asia/Tokyo")
    await page.getByRole("button", { name: "Save" }).click()
    await vi.waitFor(() => expect(calls.put).toHaveLength(1))
    expect(calls.put[0]).toMatchObject({ zone: "Asia/Tokyo", etag: '"e0"' })
    expect(calls.put[0]!.key).toMatch(/^[0-9a-f-]{36}$/)
    await vi.waitFor(() => expect(meGet.mock.calls.length).toBeGreaterThan(1)) // ME_KEY invalidated
  })

  it("clearing sends null", async () => {
    const { api, calls } = fakeApi({ me: { time_zone: "Asia/Tokyo" } })
    await renderApp(api)
    await openDialog()
    await page.getByLabelText("Time zone").selectOptions("Use tenant default: Europe/Berlin")
    await page.getByRole("button", { name: "Save" }).click()
    await vi.waitFor(() => expect(calls.put).toHaveLength(1))
    expect(calls.put[0]!.zone).toBeNull()
  })

  it("shows a 422 next to the field", async () => {
    const { api } = fakeApi({ setError: problem(422, "invalid_time_zone") })
    await renderApp(api)
    await openDialog()
    await page.getByLabelText("Time zone").selectOptions("Asia/Tokyo")
    await page.getByRole("button", { name: "Save" }).click()
    await expect.element(page.getByText("That time zone is not recognised.")).toBeVisible()
    expect(document.getElementById("profile-time-zone")!.getAttribute("aria-describedby")).toBe("profile-time-zone-error")
  })

  it("a retry after a server error reuses the Idempotency-Key", async () => {
    const { api, calls } = fakeApi({ setError: problem(503, "unavailable") })
    await renderApp(api)
    await openDialog()
    await page.getByLabelText("Time zone").selectOptions("Asia/Tokyo")
    await page.getByRole("button", { name: "Save" }).click()
    await vi.waitFor(() => expect(calls.put).toHaveLength(1))
    await page.getByRole("button", { name: "Save" }).click()
    await vi.waitFor(() => expect(calls.put).toHaveLength(2))
    expect(calls.put[1]!.key).toBe(calls.put[0]!.key)
  })

  it("picking another zone after a failure sends a new Idempotency-Key", async () => {
    const { api, calls } = fakeApi({ setError: problem(503, "unavailable") })
    await renderApp(api)
    await openDialog()
    await page.getByLabelText("Time zone").selectOptions("Asia/Tokyo")
    await page.getByRole("button", { name: "Save" }).click()
    await vi.waitFor(() => expect(calls.put).toHaveLength(1))
    await page.getByLabelText("Time zone").selectOptions("Europe/Paris")
    await page.getByRole("button", { name: "Save" }).click()
    await vi.waitFor(() => expect(calls.put).toHaveLength(2))
    expect(calls.put[1]!.zone).toBe("Europe/Paris")
    expect(calls.put[1]!.key).not.toBe(calls.put[0]!.key)
  })

  it("names a saved zone the browser rejects and shows the tenant default", async () => {
    const { api } = fakeApi({ me: { time_zone: "Mars/Olympus", tenant_time_zone: "Europe/Berlin" } })
    await renderState(api, <><TenantDateTime value="2026-12-09T09:30:00Z" /><TimeZoneDialog open onOpenChange={() => {}} /></>)
    await expect.element(page.getByTestId("time-zone-rejected")).toHaveTextContent(
      "Your saved zone Mars/Olympus is not recognised by this browser; showing the tenant default",
    )
  })

  it("names the zone in full after the time, not CET or GMT+x", async () => {
    const { api } = fakeApi({ me: { time_zone: "Asia/Kolkata" } })
    await renderState(api, <TenantDateTime value="2026-12-09T09:30:00Z" />)
    await expect.element(page.getByText("3:00 PM Asia/Kolkata", { exact: false })).toBeVisible()
    expect(document.body.textContent).not.toMatch(/GMT\+5:30/)
  })

  it("shows an error when the saved zone cannot be loaded, and Save stays off", async () => {
    const { api } = fakeApi({ myTimeZone: problem(500, "internal") })
    await renderApp(api)
    await openDialog()
    await expect.element(page.getByTestId("time-zone-load-failed")).toBeVisible()
    await expect.element(page.getByRole("button", { name: "Save" })).toBeDisabled()
  })

  it("clears the old error and the old Idempotency-Key when the dialog is opened again", async () => {
    const { api, calls } = fakeApi({ setError: problem(503, "unavailable") })
    await renderApp(api)
    await openDialog()
    await page.getByLabelText("Time zone").selectOptions("Asia/Tokyo")
    await page.getByRole("button", { name: "Save" }).click()
    await expect.element(page.getByText("We couldn't save your time zone. Try again.")).toBeVisible()
    await page.getByRole("button", { name: "Cancel" }).click()
    await openDialog()
    expect(document.body.textContent).not.toContain("We couldn't save your time zone")
    await page.getByLabelText("Time zone").selectOptions("Asia/Tokyo")
    await page.getByRole("button", { name: "Save" }).click()
    await vi.waitFor(() => expect(calls.put).toHaveLength(2))
    expect(calls.put[1]!.key).not.toBe(calls.put[0]!.key)
  })
})
