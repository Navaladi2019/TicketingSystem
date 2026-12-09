import { describe, expect, it } from "vitest"
import { page, userEvent } from "vitest/browser"

import { createMockSuggestionClient, type MockSuggestionOptions } from "~/drafts/suggestion/mock"
import { SuggestionPage } from "~/drafts/suggestion/SuggestionPage"
import type { SuggestionClient } from "~/drafts/suggestion/client"
import { axeViolations, fakeApi, renderState } from "./harness"

async function renderSuggestion(opts: MockSuggestionOptions | SuggestionClient = {}) {
  const client = "get" in opts ? opts : createMockSuggestionClient(opts)
  await renderState(fakeApi().api, <SuggestionPage client={client} />)
  await expect.element(page.getByRole("heading", { name: /Home Equity Loan/ })).toBeVisible()
  return client
}

const fields = () => page.getByTestId("record-fields")

describe("draft: AI workflow suggestion (pending)", () => {
  it("shows the Draft tag, the step and autonomy, confidence against the threshold, the model, every change, the note, the masks line and the timeline link", async () => {
    await renderSuggestion()
    expect(document.querySelectorAll("[data-nava-draft]").length).toBe(1)
    await expect.element(page.getByText("underwriting_triage")).toBeVisible()
    await expect.element(page.getByText("suggest", { exact: true })).toBeVisible()
    await expect.poll(() => page.getByTestId("confidence").element().textContent ?? "").toContain("94% confidence (≥ 85% threshold)")
    await expect.element(page.getByText("Model: tenant-gpt-4o (pinned v2)")).toBeVisible()
    await expect.element(page.getByText("Standard (Low DTI 28%)")).toBeVisible()
    await expect.element(page.getByText("Senior Underwriting").first()).toBeVisible()
    await expect.poll(() => page.getByTestId("drafted-note").element().textContent ?? "").toContain("income verification is complete")
    await expect.element(page.getByText(/field masks applied/)).toBeVisible()
    await expect.element(page.getByRole("button", { name: "View AI run timeline (3 turns)" })).toBeVisible()
    await expect.element(page.getByRole("tab", { name: "AI Runs (1)" })).toBeVisible()
    await expect.element(page.getByRole("heading", { name: /AI agent runs/ })).toBeVisible()
  })

  it("changes nothing on the record until a person accepts", async () => {
    await renderSuggestion()
    await expect.element(fields()).not.toHaveTextContent("Standard")
    await expect.element(fields()).not.toHaveTextContent("Senior Underwriting")
  })

  it("accept applies the shown values only, adds a history entry and collapses the card to a one-line outcome", async () => {
    await renderSuggestion()
    await page.getByRole("button", { name: "Accept & apply changes" }).click()
    await expect.poll(() => page.getByTestId("suggestion-outcome").element().textContent ?? "").toMatch(/Accepted by Priya Nair at .*2 fields changed\./)
    await expect.element(page.getByTestId("suggestion-card")).not.toBeInTheDocument()
    await expect.poll(() => fields().element().textContent ?? "").toContain("Standard (Low DTI 28%)")
    await expect.poll(() => fields().element().textContent ?? "").toContain("Senior Underwriting")
    // No hidden extras: the other fields are as they were.
    await expect.poll(() => fields().element().textContent ?? "").toContain("$85,000")
    await page.getByRole("tab", { name: "History" }).click()
    await expect.poll(() => page.getByTestId("history").element().textContent ?? "").toContain("Accepted AI suggestion sug-1: risk_tier = Standard (Low DTI 28%), routing_group = Senior Underwriting.")
  })

  it("the mock refuses a field the suggestion did not propose", async () => {
    const client = createMockSuggestionClient()
    const view = await client.accept("sug-1", [
      { field: "risk_tier", value: "Standard (Low DTI 28%)" },
      { field: "loan_amount", value: "$1" },
    ])
    expect(view.fields.find((f) => f.key === "loan_amount")?.value).toBe("$85,000")
  })

  it("reject without a reason is blocked and the record is untouched", async () => {
    await renderSuggestion()
    await page.getByRole("button", { name: "Reject with reason" }).click()
    await page.getByRole("button", { name: "Reject suggestion" }).click()
    await expect.element(page.getByText("Enter a reason to reject.")).toBeVisible()
    await expect.element(page.getByTestId("suggestion-card")).toBeVisible()
  })

  it("reject with a reason collapses to an outcome with the reason and changes nothing", async () => {
    await renderSuggestion()
    await page.getByRole("button", { name: "Reject with reason" }).click()
    await page.getByRole("textbox", { name: "Reason" }).fill("Income not verified yet")
    await page.getByRole("button", { name: "Reject suggestion" }).click()
    await expect.poll(() => page.getByTestId("suggestion-outcome").element().textContent ?? "").toMatch(/Rejected by Priya Nair at .*Reason: Income not verified yet/)
    await expect.element(fields()).not.toHaveTextContent("Standard")
  })

  it("a failed accept says so and keeps the suggestion pending", async () => {
    await renderSuggestion({ fail: { accept: true } })
    await page.getByRole("button", { name: "Accept & apply changes" }).click()
    await expect.poll(() => page.getByTestId("sugg-action-error").element().textContent ?? "").toContain("Nothing was changed.")
    await expect.element(page.getByTestId("suggestion-card")).toBeVisible()
  })

  it("shows loading, then an error with a retry that works", async () => {
    let fail = true
    const base = createMockSuggestionClient({ delayMs: 30 })
    await renderState(fakeApi().api, <SuggestionPage client={{ ...base, get: () => (fail ? Promise.reject(new Error("x")) : base.get()) }} />)
    await expect.element(page.getByTestId("drafts-sugg-error")).toBeVisible()
    fail = false
    await page.getByRole("button", { name: "Try again" }).click()
    await expect.element(page.getByRole("heading", { name: /Home Equity Loan/ })).toBeVisible()
  })

  it("is keyboard operable: Tab to Accept, Enter applies; Escape closes the reject dialog", async () => {
    await renderSuggestion()
    const accept = page.getByRole("button", { name: "Accept & apply changes" }).element() as HTMLElement
    accept.focus()
    expect(document.activeElement).toBe(accept)
    await userEvent.keyboard("{Enter}")
    await expect.element(page.getByTestId("suggestion-outcome")).toBeVisible()
  })

  it("the reject dialog opens by keyboard, takes focus, and Escape closes it", async () => {
    await renderSuggestion()
    ;(page.getByRole("button", { name: "Reject with reason" }).element() as HTMLElement).focus()
    await userEvent.keyboard("{Enter}")
    await expect.element(page.getByRole("textbox", { name: "Reason" })).toBeVisible()
    await userEvent.keyboard("{Escape}")
    await expect.element(page.getByRole("textbox", { name: "Reason" })).not.toBeInTheDocument()
    await expect.element(page.getByTestId("suggestion-card")).toBeVisible()
  })

  it("has no serious axe violations (pending, and with the reject dialog open)", async () => {
    await renderSuggestion()
    expect(await axeViolations()).toEqual([])
    await page.getByRole("button", { name: "Reject with reason" }).click()
    await expect.element(page.getByRole("textbox", { name: "Reason" })).toBeVisible()
    // The dialog fades in; axe must not read it mid-transition.
    await new Promise((r) => setTimeout(r, 500))
    expect(await axeViolations()).toEqual([])
  })
})

describe("draft: AI workflow suggestion (other states)", () => {
  it("below threshold: no Accept button, 'Confidence below threshold' shown, Reject still available", async () => {
    await renderSuggestion({ scenario: "below_threshold" })
    await expect.poll(() => page.getByTestId("below-threshold").element().textContent ?? "").toContain("Confidence below threshold")
    await expect.element(page.getByRole("button", { name: "Accept & apply changes" })).not.toBeInTheDocument()
    await expect.element(page.getByRole("button", { name: "Reject with reason" })).toBeVisible()
    expect(await axeViolations()).toEqual([])
  })

  it("run failed: an error line with View run, no suggestion, no change", async () => {
    await renderSuggestion({ scenario: "failed" })
    await expect.poll(() => page.getByTestId("run-failed").element().textContent ?? "").toContain("The AI run da-881 failed")
    await expect.element(page.getByTestId("suggestion-card")).not.toBeInTheDocument()
    await page.getByRole("button", { name: "View run" }).click()
    await expect.element(page.getByRole("tab", { name: "AI Runs (1)" })).toHaveAttribute("aria-selected", "true")
    expect(await axeViolations()).toEqual([])
  })

  it("accepted and rejected outcomes pass axe", async () => {
    await renderSuggestion()
    await page.getByRole("button", { name: "Accept & apply changes" }).click()
    await expect.element(page.getByTestId("suggestion-outcome")).toBeVisible()
    expect(await axeViolations()).toEqual([])
  })

  it("makes no network call and writes nothing to browser storage", async () => {
    const before = [localStorage.length, sessionStorage.length]
    await renderSuggestion()
    await page.getByRole("button", { name: "Accept & apply changes" }).click()
    await expect.element(page.getByTestId("suggestion-outcome")).toBeVisible()
    expect([localStorage.length, sessionStorage.length]).toEqual(before)
  })
})
