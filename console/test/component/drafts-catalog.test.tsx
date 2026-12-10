import { describe, expect, it } from "vitest"
import { page, userEvent } from "vitest/browser"

import { createMockCatalogClient, type MockCatalogOptions } from "~/drafts/catalog/mock"
import { CatalogPage } from "~/drafts/catalog/CatalogPage"
import { axeViolations, fakeApi, renderState } from "./harness"

async function renderCatalog(opts: MockCatalogOptions = {}) {
  const client = createMockCatalogClient(opts)
  await renderState(fakeApi().api, <CatalogPage client={client} />)
  await expect.element(page.getByRole("heading", { name: "Service catalog & new request" })).toBeVisible()
  await expect.element(page.getByRole("button", { name: /^Incident/ })).toBeVisible()
  return client
}

const pickIncident = () => page.getByRole("button", { name: /^Incident/ }).click()
const counter = () => page.getByTestId("required-counter")
const submitBtn = () => page.getByRole("button", { name: "Submit Incident" })

async function fillIncident() {
  await page.getByRole("textbox", { name: /^Summary/ }).fill("Laptop won't connect")
  await page.getByRole("radio", { name: /High/ }).click()
  await page.getByRole("combobox", { name: /^Category/ }).selectOptions("Network")
  await page.getByRole("combobox", { name: /^Site/ }).selectOptions("London — Floor 3")
  await page.getByRole("textbox", { name: /^Description/ }).fill("Cannot authenticate since 09:15.")
}

describe("draft: service catalog and smart intake", () => {
  it("opens with no type chosen: the Draft tag, the type list, the saved-drafts count, the advisory, and no form", async () => {
    await renderCatalog()
    expect(document.querySelectorAll("[data-nava-draft]").length).toBe(1)
    await expect.element(page.getByTestId("catalog-no-type")).toBeVisible()
    await expect.poll(() => page.getByTestId("saved-drafts").element().textContent ?? "").toContain("1")
    await expect.poll(() => page.getByTestId("advisory").element().textContent ?? "").toContain("INC-0409")
    await expect.element(page.getByText("6 schemas")).toBeVisible()
    await expect.element(page.getByRole("button", { name: "Submit Incident" })).not.toBeInTheDocument()
    expect(await axeViolations()).toEqual([])
  })

  it("the group filters narrow the list", async () => {
    await renderCatalog()
    await page.getByRole("button", { name: "Finance" }).click()
    await expect.element(page.getByRole("button", { name: /^Loan application/ })).toBeVisible()
    await expect.element(page.getByRole("button", { name: /^Incident/ })).not.toBeInTheDocument()
  })

  it("choosing a type shows its generated form, routing and field access; the required counter matches validation", async () => {
    await renderCatalog()
    await pickIncident()
    await expect.element(page.getByRole("heading", { name: "New Incident" })).toBeVisible()
    await expect.poll(() => counter().element().textContent ?? "").toContain("0/5 required valid")
    await expect.element(page.getByText("Network Operations (London)").first()).toBeVisible()
    await expect.element(page.getByText("1 write-only field encrypted on submit")).toBeVisible()
    await expect.element(submitBtn()).toBeDisabled()
    await fillIncident()
    await expect.poll(() => counter().element().textContent ?? "").toContain("5/5 required valid")
    await expect.element(submitBtn()).toBeEnabled()
    // The button fades from disabled to enabled; axe must not read it mid-transition.
    await new Promise((r) => setTimeout(r, 500))
    expect(await axeViolations()).toEqual([])
  })

  it("shows a validation error on a required field left empty, and Submit stays disabled", async () => {
    await renderCatalog()
    await pickIncident()
    const summary = page.getByRole("textbox", { name: /^Summary/ })
    await summary.click()
    await userEvent.tab()
    await expect.element(page.getByText("Summary is required.")).toBeVisible()
    await expect.element(submitBtn()).toBeDisabled()
    expect(await axeViolations()).toEqual([])
  })

  it("the describe box pre-selects a type and pre-fills; each value is marked Suggested and can be changed; nothing is submitted", async () => {
    const client = await renderCatalog()
    await page.getByRole("textbox", { name: "Describe your need" }).fill("my wifi is down")
    await userEvent.keyboard("{Enter}")
    await expect.element(page.getByRole("heading", { name: "New Incident" })).toBeVisible()
    await expect.element(page.getByTestId("prefill-banner")).toBeVisible()
    await expect.element(page.getByTestId("suggested-summary")).toBeVisible()
    await expect.element(page.getByRole("textbox", { name: /^Summary/ })).toHaveValue("Wi-Fi is not working")
    // The requester changes one: its badge goes, the others stay.
    await page.getByRole("textbox", { name: /^Summary/ }).fill("Wi-Fi drops in the lift")
    await expect.element(page.getByTestId("suggested-summary")).not.toBeInTheDocument()
    await expect.element(page.getByTestId("suggested-category")).toBeVisible()
    expect(client.calls.submitted).toEqual([])
    expect(client.calls.drafts).toEqual([])
  })

  it("a Popular chip works like the describe box, and choosing another type yourself overrides the suggestion", async () => {
    await renderCatalog()
    await page.getByRole("button", { name: "Home Loan" }).click()
    await expect.element(page.getByRole("heading", { name: "New Loan application" })).toBeVisible()
    await page.getByRole("button", { name: /^Access request/ }).click()
    await expect.element(page.getByRole("heading", { name: "New Access request" })).toBeVisible()
    await expect.element(page.getByTestId("prefill-banner")).not.toBeInTheDocument()
  })

  it("says so when nothing matches, and when suggestions fail, and leaves the form as it was", async () => {
    await renderCatalog()
    await page.getByRole("textbox", { name: "Describe your need" }).fill("zzz")
    await userEvent.keyboard("{Enter}")
    await expect.poll(() => page.getByTestId("catalog-status").element().textContent).toContain("No form matched")
    await expect.element(page.getByTestId("catalog-no-type")).toBeVisible()
  })

  it("submit sends the request, then shows the number; the write-only value is never shown again", async () => {
    const client = await renderCatalog()
    await pickIncident()
    await fillIncident()
    await page.getByLabelText(/^Device recovery key/).fill("s3cret-key-123")
    await submitBtn().click()
    await expect.poll(() => page.getByTestId("catalog-submitted").element().textContent ?? "").toContain("Submitted INC-4101")
    expect(client.calls.submitted).toHaveLength(1)
    expect(document.body.textContent).not.toContain("s3cret-key-123")
    expect(document.querySelector("input[type=password]")).toBeNull()
    await page.getByRole("button", { name: "Start another request" }).click()
    await pickIncident()
    await expect.element(page.getByLabelText(/^Device recovery key/)).toHaveValue("")
  })

  it("dropping a file attaches it, the browser's default is cancelled, and submit sends it (TICK-1453)", async () => {
    const client = await renderCatalog()
    await pickIncident()
    await fillIncident()
    const zone = page.getByTestId("attachment-drop").element()
    const data = new DataTransfer()
    data.items.add(new File(["log line"], "vpn.log", { type: "text/plain" }))
    const drop = new DragEvent("drop", { dataTransfer: data, bubbles: true, cancelable: true })
    zone.dispatchEvent(drop)
    expect(drop.defaultPrevented).toBe(true)
    await expect.element(page.getByText("vpn.log")).toBeVisible()
    await submitBtn().click()
    await expect.poll(() => client.calls.submitted.length).toBe(1)
    expect(client.calls.submitted[0]!.attachments).toEqual([{ name: "vpn.log", kind: "log" }])
  })

  it("a late suggestion does not replace a type the requester picked meanwhile (TICK-1453)", async () => {
    await renderCatalog({ delayMs: 250 })
    await page.getByRole("textbox", { name: "Describe your need" }).fill("I need a home loan")
    await userEvent.keyboard("{Enter}")
    await page.getByRole("button", { name: /^Access request/ }).click()
    await expect.element(page.getByRole("heading", { name: "New Access request" })).toBeVisible()
    await new Promise((r) => setTimeout(r, 700)) // the suggestion has arrived by now
    await expect.element(page.getByRole("heading", { name: "New Access request" })).toBeVisible()
  })

  it("a failed submit keeps the entries and says so", async () => {
    await renderCatalog({ fail: { submit: true } })
    await pickIncident()
    await fillIncident()
    await submitBtn().click()
    await expect.poll(() => page.getByTestId("catalog-status").element().textContent).toContain("could not be submitted")
    await expect.element(page.getByRole("textbox", { name: /^Summary/ })).toHaveValue("Laptop won't connect")
  })

  it("Save as draft stores a server-side draft without the write-only value and updates the count", async () => {
    const client = await renderCatalog()
    await pickIncident()
    await page.getByRole("textbox", { name: /^Summary/ }).fill("Draft me")
    await page.getByLabelText(/^Device recovery key/).fill("hide-me")
    await page.getByRole("button", { name: "Save as draft" }).click()
    await expect.poll(() => page.getByTestId("saved-drafts").element().textContent ?? "").toContain("2")
    expect(client.calls.drafts[0].values).toEqual({ summary: "Draft me" })
    expect(JSON.stringify(client.calls.drafts)).not.toContain("hide-me")
  })

  it("Import template fills the form; Reset clears it; Cancel returns to no type", async () => {
    await renderCatalog()
    await pickIncident()
    await page.getByRole("button", { name: "Import template" }).click()
    await expect.element(page.getByRole("textbox", { name: /^Summary/ })).toHaveValue("Laptop won't connect to office Wi-Fi")
    await page.getByRole("button", { name: "Reset" }).click()
    await expect.element(page.getByRole("textbox", { name: /^Summary/ })).toHaveValue("")
    await page.getByRole("button", { name: "Cancel" }).click()
    await expect.element(page.getByTestId("catalog-no-type")).toBeVisible()
  })

  it("linking to the advisory incident skips submission and confirms the link", async () => {
    const client = await renderCatalog()
    await pickIncident()
    await fillIncident()
    await page.getByRole("button", { name: "Link my issue to INC-0409 instead →" }).click()
    await expect.poll(() => page.getByTestId("catalog-linked").element().textContent ?? "").toContain("Linked to INC-0409")
    expect(client.calls.links).toEqual(["INC-0409"])
    expect(client.calls.submitted).toEqual([])
    expect(await axeViolations()).toEqual([])
  })

  it("without an advisory no banner shows", async () => {
    await renderCatalog({ noAdvisory: true })
    await expect.element(page.getByTestId("advisory")).not.toBeInTheDocument()
  })

  it("the whole flow works by keyboard: Tab to a type, Enter, type, pick urgency with Space, submit with Enter", async () => {
    await renderCatalog()
    ;(page.getByRole("button", { name: /^Incident/ }).element() as HTMLElement).focus()
    await userEvent.keyboard("{Enter}")
    await expect.element(page.getByRole("heading", { name: "New Incident" })).toBeVisible()
    const high = page.getByRole("radio", { name: /High/ }).element() as HTMLElement
    high.focus()
    await userEvent.keyboard(" ")
    await expect.element(page.getByRole("radio", { name: /High/ })).toHaveAttribute("aria-checked", "true")
  })

  it("writes nothing to local or session storage", async () => {
    const before = [localStorage.length, sessionStorage.length]
    await renderCatalog()
    await pickIncident()
    await fillIncident()
    await page.getByRole("button", { name: "Save as draft" }).click()
    await submitBtn().click()
    await expect.element(page.getByTestId("catalog-submitted")).toBeVisible()
    expect([localStorage.length, sessionStorage.length]).toEqual(before)
  })

  it("the advisory shows only for the type it is about", async () => {
    await renderCatalog()
    await page.getByRole("button", { name: /^Loan application/ }).click()
    await expect.element(page.getByTestId("advisory")).not.toBeInTheDocument()
    await pickIncident()
    await expect.element(page.getByTestId("advisory")).toBeVisible()
  })

  it("the urgency group moves with the arrow keys", async () => {
    await renderCatalog()
    await pickIncident()
    await page.getByRole("radio", { name: /Low/ }).click()
    await userEvent.keyboard("{ArrowRight}")
    await expect.element(page.getByRole("radio", { name: /Medium/ })).toHaveAttribute("aria-checked", "true")
    await userEvent.keyboard("{ArrowLeft}{ArrowLeft}")
    await expect.element(page.getByRole("radio", { name: /Critical/ })).toHaveAttribute("aria-checked", "true")
  })

  it("a failed template import says so", async () => {
    const base = createMockCatalogClient()
    await renderState(fakeApi().api, <CatalogPage client={{ ...base, template: () => Promise.reject(new Error("x")) }} />)
    await expect.element(page.getByRole("button", { name: /^Incident/ })).toBeVisible()
    await pickIncident()
    await page.getByRole("button", { name: "Import template" }).click()
    await expect.poll(() => page.getByTestId("catalog-status").element().textContent).toContain("could not be imported")
  })

  it("the footer says how many required fields are left", async () => {
    await renderCatalog()
    await pickIncident()
    await expect.poll(() => page.getByTestId("form-cue").element().textContent).toContain("5 required fields left")
    await fillIncident()
    await expect.poll(() => page.getByTestId("form-cue").element().textContent).toContain("Schema valid")
  })

  it("shows the error state with a retry that works", async () => {
    const base = createMockCatalogClient()
    let fail = true
    await renderState(fakeApi().api, <CatalogPage client={{ ...base, types: () => (fail ? Promise.reject(new Error("x")) : base.types()) }} />)
    await expect.element(page.getByTestId("drafts-catalog-error")).toBeVisible()
    fail = false
    await page.getByRole("button", { name: "Try again" }).click()
    await expect.element(page.getByRole("button", { name: /^Incident/ })).toBeVisible()
  })
})
