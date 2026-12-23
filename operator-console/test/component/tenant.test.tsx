import { describe, expect, it } from "vitest"
import { page } from "vitest/browser"

import { L, audit, expectNoAxeViolations, fakeApi, ID_A, mount, problem, tenant } from "./harness"

const history = [
  audit(),
  audit({ id: "e2", occurred_at: "2026-12-20T15:15:00Z", before_state: "active", after_state: "suspended", reason_code: "nonpayment", reference: "FIN-2040" }),
  audit({ id: "e3", occurred_at: "2026-12-20T14:10:00Z", action: "update", actor: "onboarding", before_state: "provisioning", after_state: "active", reason_code: undefined, reference: undefined }),
]
const path = `/tenants/${ID_A}`

describe("Tenant", () => {
  it("shows state, id, domains, history with the stored actor, and dashes for what an entry lacks", async () => {
    const fake = fakeApi({ listAudit: async () => ({ entries: history }) })
    await mount({ fake, path })
    await expect.element(page.getByRole("heading", { name: /Acme Logistics/, level: 1 })).toBeVisible()
    await expect.element(page.getByText(ID_A)).toBeVisible()
    await expect.element(page.getByText("v3")).toBeVisible()
    await expect.element(page.getByText("operator:op-0142").first()).toBeVisible()
    await expect.element(page.getByText("onboarding", { exact: true })).toBeVisible()
    await expect.element(page.getByText("Payment received")).toBeVisible()
    await expect.element(page.getByText("FIN-2040")).toBeVisible()
    // An operator actor has a copy button, the onboarding one does not.
    expect(page.getByRole("button", { name: "Copy actor operator:op-0142" }).elements()).toHaveLength(2)
    expect(page.getByRole("button", { name: "Copy actor onboarding" }).query()).toBeNull()
    expect(document.querySelectorAll("tbody tr:last-child td")[3]!.textContent).toBe("—")
  })

  it("says an empty history is empty, and why", async () => {
    await mount({ fake: fakeApi(), path })
    await expect.element(page.getByTestId("history-empty")).toBeVisible()
    await expect.element(page.getByText(/from before this log was kept do not exist/)).toBeVisible()
  })

  it("shows loading, then 404 and error states", async () => {
    const f404 = fakeApi({ getTenant: async () => { throw problem(404) } })
    const a = await mount({ fake: f404, path })
    await expect.element(page.getByTestId("tenant-notfound")).toBeVisible()
    await a.unmount()
    const f500 = fakeApi({ getTenant: async () => { throw problem(500) } })
    await mount({ fake: f500, path })
    await expect.element(page.getByTestId("tenant-error")).toBeVisible()
    await expect.element(page.getByRole("button", { name: "Try again" })).toBeVisible()
  })

  it("disables Suspend with the reason on a provisioning customer", async () => {
    const fake = fakeApi({ getTenant: async () => ({ tenant: tenant({ state: "provisioning" }), etag: '"1"' }) })
    await mount({ fake, path })
    await expect.element(page.getByRole("button", { name: "Suspend" })).toBeDisabled()
    await expect.element(page.getByText("Finish onboarding first")).toBeVisible()
  })

  it("offers no action on a cancelled setup, says it is final, and shows the cancel in its history", async () => {
    const fake = fakeApi({
      getTenant: async () => ({ tenant: tenant({ state: "abandoned", state_version: 2, domains: [] }), etag: '"2"' }),
      listAudit: async () => ({
        entries: (["wrong_details", "customer_withdrew", "duplicate"] as const).map((reason_code, i) =>
          audit({ id: `c${i}`, before_state: "provisioning", after_state: "abandoned", reason_code, reference: `OPS-${i}` })),
      }),
    })
    await mount({ fake, path })
    const note = page.getByRole("status").filter({ hasText: "Setup was cancelled" })
    await expect.element(note).toBeVisible()
    await expect.element(note.getByText("This can't be undone. To set this customer up again, use Onboard tenant.", { exact: true })).toBeVisible()
    expect(note.element().querySelector("svg.lucide-info")?.getAttribute("aria-hidden")).toBe("true")
    expect(page.getByText("Clean-up pending").query()).toBeNull()
    expect(page.getByRole("button", { name: /Suspend|Reactivate/ }).query()).toBeNull()
    expect(page.getByText("Finish onboarding first").query()).toBeNull()
    await expect.element(page.getByText("Provisioning → Cancelled").first()).toBeVisible()
    // The heading's badge and one in each of the three history rows.
    expect(page.getByText("Cancelled", { exact: true }).elements()).toHaveLength(4)
    for (const reason of ["Wrong details", "Customer withdrew", "Duplicate"]) await expect.element(page.getByText(reason, { exact: true })).toBeVisible()
    await expectNoAxeViolations()
  })

  it("names the command that finishes a cancel whose clean-up is pending", async () => {
    const fake = fakeApi({ getTenant: async () => ({ tenant: tenant({ state: "abandoned", cleanup_pending: true }), etag: '"2"' }) })
    await mount({ fake, path })
    const note = page.getByRole("status").filter({ hasText: "Clean-up pending" })
    await expect.element(note).toBeVisible()
    await expect.element(note.getByText("Setup was cancelled, but its domains are still reserved. To finish, run the cancel command again:", { exact: true })).toBeVisible()
    await expect.element(note.getByText(`nava-operator tenant abandon ${ID_A} --reason other`, { exact: true })).toBeVisible()
    expect(page.getByText(/This can't be undone/).query()).toBeNull()
    expect(page.getByRole("button", { name: /Suspend|Reactivate/ }).query()).toBeNull()
    await expectNoAxeViolations()
  })

  it("suspends: effects in words, domain to type shown, paste allowed, sends If-Match and confirm_domain", async () => {
    const fake = fakeApi()
    await mount({ fake, path })
    await page.getByRole("button", { name: "Suspend" }).first().click()
    const dialog = page.getByRole("dialog", { name: "Suspend Acme Logistics" })
    await expect.element(dialog).toBeVisible()
    await expect.element(page.getByText("Users are refused at their next request.")).toBeVisible()
    await expect.element(page.getByText("No other customer is affected.")).toBeVisible()
    await expect.element(page.getByText(/Type acme.example to confirm. Pasting is allowed./)).toBeVisible()
    await L("Reason").selectOptions("nonpayment")
    await L("Reference (optional)").fill("FIN-2040")
    // A wrong domain is refused in the dialog; nothing is sent.
    await L("Confirm domain").fill("other.example")
    await page.getByRole("button", { name: "Suspend customer" }).click()
    await expect.element(page.getByText("This does not match acme.example.")).toBeVisible()
    expect(fake.calls.filter((c) => c.op === "setState")).toHaveLength(0)
    // A paste works.
    const input = L("Confirm domain").element() as HTMLInputElement
    input.focus()
    input.select()
    const paste = new ClipboardEvent("paste", { clipboardData: new DataTransfer(), bubbles: true, cancelable: true })
    paste.clipboardData!.setData("text", "ACME.example")
    expect(input.dispatchEvent(paste)).toBe(true) // not cancelled: the page does not block paste
    await L("Confirm domain").fill("ACME.example")
    await page.getByRole("button", { name: "Suspend customer" }).click()
    await expect.poll(() => fake.calls.filter((c) => c.op === "setState").length).toBe(1)
    expect(fake.calls.find((c) => c.op === "setState")!.args).toEqual([ID_A, { state: "suspended", reason_code: "nonpayment", reference: "FIN-2040", confirm_domain: "ACME.example" }, '"3"'])
  })

  it("asks for the id to type when the customer has no domain", async () => {
    const fake = fakeApi({ getTenant: async () => ({ tenant: tenant({ domains: [] }), etag: '"3"' }) })
    await mount({ fake, path })
    await page.getByRole("button", { name: "Suspend" }).first().click()
    await expect.element(page.getByText(new RegExp(`Type its id ${ID_A}`))).toBeVisible()
  })

  it("keeps what was typed on a 412, offers Reload latest state, and sends the new ETag afterwards", async () => {
    let etag = '"3"'
    let n = 0
    const fake = fakeApi({
      getTenant: async () => ({ tenant: tenant({ state_version: etag === '"3"' ? 3 : 5 }), etag }),
      setState: async (id) => {
        if (n++ === 0) throw problem(412, "version_conflict", [], '"5"')
        return { id, state: "suspended" as const, state_version: 6 }
      },
    })
    await mount({ fake, path })
    await page.getByRole("button", { name: "Suspend" }).first().click()
    await L("Reason").selectOptions("security")
    await L("Reference (optional)").fill("SEC-1")
    await L("Confirm domain").fill("acme.example")
    await page.getByRole("button", { name: "Suspend customer" }).click()
    await expect.element(page.getByText("Someone else changed this customer")).toBeVisible()
    await expect.element(page.getByRole("button", { name: "Suspend customer" })).toBeDisabled()
    expect((L("Reference (optional)").element() as HTMLInputElement).value).toBe("SEC-1")
    etag = '"5"'
    await page.getByRole("button", { name: "Reload latest state" }).click()
    await expect.poll(() => page.getByText("Someone else changed this customer").query()).toBeNull()
    expect((L("Reference (optional)").element() as HTMLInputElement).value).toBe("SEC-1")
    await page.getByRole("button", { name: "Suspend customer" }).click()
    await expect.poll(() => fake.calls.filter((c) => c.op === "setState").length).toBe(2)
    expect(fake.calls.filter((c) => c.op === "setState")[1]!.args[2]).toBe('"5"')
  })

  it("reactivates: the warning, reason and reference, nothing to type", async () => {
    const fake = fakeApi({ getTenant: async () => ({ tenant: tenant({ state: "suspended", display_name: "Fabrikam Legal" }), etag: '"4"' }) })
    await mount({ fake, path })
    await page.getByRole("button", { name: "Reactivate" }).first().click()
    await expect.element(page.getByText("Timers and deadlines kept running.")).toBeVisible()
    await expect.element(page.getByText("Overdue steps will all fire now.", { exact: true })).toBeVisible()
    expect(L("Confirm domain").query()).toBeNull()
    await L("Reason").selectOptions("payment_received")
    await page.getByRole("button", { name: "Reactivate customer" }).click()
    await expect.poll(() => fake.calls.filter((c) => c.op === "setState").length).toBe(1)
    expect(fake.calls.find((c) => c.op === "setState")!.args).toEqual([ID_A, { state: "active", reason_code: "payment_received" }, '"4"'])
  })

  it("shows the Sending state and blocks a second send", async () => {
    let release: () => void = () => {}
    const gate = new Promise<void>((r) => (release = r))
    const fake = fakeApi({ setState: async (id) => { await gate; return { id, state: "suspended" as const, state_version: 4 } } })
    await mount({ fake, path })
    await page.getByRole("button", { name: "Suspend" }).first().click()
    await L("Reason").selectOptions("other")
    await L("Confirm domain").fill("acme.example")
    await page.getByRole("button", { name: "Suspend customer" }).click()
    await expect.element(page.getByRole("button", { name: "Suspending…" })).toBeDisabled()
    release()
  })

  it("passes axe with the dialog open", async () => {
    const fake = fakeApi({ listAudit: async () => ({ entries: history }) })
    await mount({ fake, path })
    await expect.element(page.getByText("FIN-2040")).toBeVisible()
    await expectNoAxeViolations()
    await page.getByRole("button", { name: "Suspend" }).first().click()
    await expect.element(page.getByRole("dialog")).toBeVisible()
    // The dialog fades in; axe must not measure a half-transparent title.
    await new Promise((r) => setTimeout(r, 700))
    await expectNoAxeViolations()
  })
})
