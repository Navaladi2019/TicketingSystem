// ADR-014 L2/L4 (TICK-1428): the portal raise form draws the layout's portal fields in steps.
import { describe, expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { NavaProblem } from "@nava/sdk"

import { axeViolations, fakeApi, renderApp, type FakeType } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn(), signIn: vi.fn() }))

const schema = {
  type: "object",
  required: ["full_name", "dob", "street"],
  properties: {
    full_name: { type: "string", title: "Full legal name" },
    dob: { type: "string", format: "date", title: "Date of birth" },
    street: { type: "string", title: "Street address" },
    secret_note: { type: "string", title: "Secret note" },
    notes: { type: "string", title: "Internal notes" },
  },
}
const layout = {
  format: 1,
  pinned: ["full_name"],
  sections: [
    { key: "applicant", title: "Applicant", fields: ["dob", "secret_note"] },
    { key: "address", title: "<b>Address</b>", fields: ["street"] },
  ],
  portal: { fields: ["full_name", "dob", "street", "secret_note"], steps: ["applicant", "address"] },
}
const type: FakeType = { key: "passport", name: "Passport", ops: ["read", "create"], writable: ["full_name", "dob", "street", "secret_note", "notes"], readable: ["full_name", "dob", "street", "notes"], schema, layout }
const open = async (over = {}) => {
  const made = fakeApi({ me: { group_paths: [] }, types: [type], ...over })
  await renderApp(made.api, "/portal/raise/passport")
  return made
}
const noRequired = () => expect(document.body.textContent).not.toContain("This field is required.")

describe("portal raise form with a layout", () => {
  it("draws step 1 with the pinned field first, no masked field, and the title as plain text", async () => {
    await open()
    await expect.element(page.getByTestId("step-of")).toHaveTextContent("Step 1 of 2")
    await expect.element(page.getByLabelText(/Full legal name/)).toBeVisible()
    await expect.element(page.getByLabelText(/Date of birth/)).toBeVisible()
    expect(document.body.textContent).not.toContain("Secret note")
    expect(document.body.textContent).not.toContain("Internal notes")
    expect(document.body.textContent).toContain("<b>Address</b>")
    expect(document.querySelector("nav b")).toBeNull()
    expect(await axeViolations()).toEqual([])
  })

  it("blocks Next on a missing required field, then moves on; Back keeps values; Next never submits", async () => {
    const { calls } = await open()
    await page.getByRole("button", { name: /Next/ }).click()
    await expect.element(page.getByText("Fix the 2 fields marked below.")).toBeVisible()
    await page.getByLabelText(/Full legal name/).fill("Sam")
    await page.getByLabelText(/Date of birth/).fill("1994-05-18")
    await page.getByRole("button", { name: /Next/ }).click()
    await expect.element(page.getByTestId("step-of")).toHaveTextContent("Step 2 of 2")
    expect(calls.create).toHaveLength(0)
    noRequired()
    await page.getByRole("button", { name: "Back" }).click()
    await expect.element(page.getByLabelText(/Full legal name/)).toHaveValue("Sam")
  })

  it("a 422 on an earlier step reopens it, marks the field, keeps values and focuses the summary", async () => {
    const create = () => {
      throw new NavaProblem({ status: 422, code: "validation_failed", title: "Invalid", detail: "", fields: [{ pointer: "/data/dob", rule: "format" }] })
    }
    const { api, calls } = fakeApi({ me: { group_paths: [] }, types: [type], create })
    await renderApp(api, "/portal/raise/passport")
    await page.getByLabelText(/Full legal name/).fill("Sam")
    await page.getByLabelText(/Date of birth/).fill("1994-05-18")
    await page.getByRole("button", { name: /Next/ }).click()
    await page.getByLabelText(/Street address/).fill("1 High St")
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.element(page.getByTestId("step-of")).toHaveTextContent("Step 1 of 2")
    await expect.element(page.getByText("Fix the 1 field marked below.")).toHaveFocus()
    expect(document.querySelector("[aria-invalid]")).not.toBeNull()
    await expect.element(page.getByLabelText(/Date of birth/)).toHaveValue("1994-05-18")
    expect(calls.create[0]!.data).toEqual({ full_name: "Sam", dob: "1994-05-18", street: "1 High St" })
  })
})

describe("portal steps follow the category rules", () => {
  const show = (v: string) => ({ "x-nava-rule": { effect: "SHOW", when: { field: "category", enum: [v] } } })
  const sch = {
    type: "object",
    required: ["category"],
    properties: {
      category: { type: "string", title: "Category", enum: ["hardware", "software"] },
      device_model: { type: "string", title: "Device model", ...show("hardware") },
      street: { type: "string", title: "Street address" },
    },
  }
  const lay = {
    format: 1,
    pinned: [],
    sections: [
      { key: "one", title: "First", fields: ["category"] },
      { key: "two", title: "Second", fields: ["device_model"] },
      { key: "three", title: "Third", fields: ["street"] },
    ],
    portal: { fields: ["category", "device_model", "street"], steps: ["one", "two", "three"] },
  }
  const ty: FakeType = { key: "passport", name: "Passport", ops: ["read", "create"], writable: ["category", "device_model", "street"], readable: ["category", "device_model", "street"], schema: sch, layout: lay }

  it("a step whose fields are all hidden leaves the count; the last remaining step has Submit", async () => {
    const made = fakeApi({ me: { group_paths: [] }, types: [ty] })
    await renderApp(made.api, "/portal/raise/passport")
    await expect.element(page.getByTestId("step-of")).toHaveTextContent("Step 1 of 2")
    await page.getByLabelText(/Category/).selectOptions("software")
    await page.getByRole("button", { name: /Next/ }).click()
    await expect.element(page.getByTestId("step-of")).toHaveTextContent("Step 2 of 2")
    // Next on the step before the last must not submit, and the step reached shows no required error.
    expect(made.calls.create).toHaveLength(0)
    noRequired()
    expect(document.body.textContent).toContain("Street address")
    expect(document.body.textContent).not.toContain("Device model")
    await expect.element(page.getByRole("button", { name: "Submit request" })).toBeVisible()
    await page.getByRole("button", { name: "Back" }).click()
    await page.getByLabelText(/Category/).selectOptions("hardware")
    await expect.element(page.getByTestId("step-of")).toHaveTextContent("Step 1 of 3")
  })
})
