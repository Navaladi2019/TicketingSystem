// ADR-010-E5 E5-3 (TICK-1561): a 422 field_not_writable is shown on the named field, in the copy of the Stitch screens.
import { describe, expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { NavaProblem } from "@nava/sdk"

import { axeViolations, fakeApi, FULFILLER_TYPE, renderApp, REQUESTER_TYPE } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn(), signIn: vi.fn() }))

const G = "11111111-1111-4111-8111-111111111111"
const refuse = (fields?: { pointer: string; rule?: string }[]) => () => {
  throw new NavaProblem({ status: 422, code: "field_not_writable", title: "Not writable", detail: "", ...(fields ? { fields } : {}) })
}
const portal = { me: { group_paths: [{ id: "g", path: "/requesters" }] }, types: [REQUESTER_TYPE] }
const desk = { me: { groups: [G], group_paths: [{ id: G, path: "/service-desk" }] }, types: [FULFILLER_TYPE] }
const submit = () => page.getByRole("button", { name: "Submit request" }).click()

describe("field_not_writable in the portal", () => {
  it("sends no state or priority when untouched, and names the refused fields by their own copy", async () => {
    const { api, calls } = fakeApi({ ...portal, create: refuse([{ pointer: "/data/priority", rule: "mask" }, { pointer: "/data/state", rule: "mask" }]) })
    await renderApp(api, "/portal/raise/incident")
    await page.getByLabelText(/Short description/).fill("x")
    await submit()
    await expect.element(page.getByText("You cannot set this field on this request.")).toBeVisible()
    await expect.element(page.getByText("You cannot change this field on a new request. Reset it to its default value.")).toBeVisible()
    expect(calls.create[0]!.data).toEqual({ short_description: "x" })
    expect(document.body.textContent).not.toContain("mask")
    expect(document.body.textContent).not.toContain("The request could not be submitted")
    expect(await axeViolations()).toEqual([])
  })

  it.each([
    ["no errors are sent", undefined],
    ["no error names a visible field", [{ pointer: "/data/ghost", rule: "mask" }]],
  ])("shows the banner, not portal.raise.failed, when %s", async (_, fields) => {
    const { api } = fakeApi({ ...portal, create: refuse(fields) })
    await renderApp(api, "/portal/raise/incident")
    await page.getByLabelText(/Short description/).fill("x")
    await submit()
    const banner = page.getByRole("alert").filter({ hasText: "You cannot set one or more fields on this request." })
    await expect.element(banner).toHaveFocus()
    expect(document.body.textContent).not.toContain("could not be submitted")
    expect(document.querySelector("[aria-invalid]")).toBeNull()
  })

  it("moves focus to the error summary again on a second identical 422", async () => {
    const { api } = fakeApi({ ...portal, create: refuse([{ pointer: "/data/priority", rule: "mask" }]) })
    await renderApp(api, "/portal/raise/incident")
    await page.getByLabelText(/Short description/).fill("x")
    await submit()
    const summary = page.getByText("Fix the 1 field marked below.")
    await expect.element(summary).toHaveFocus()
    ;(document.activeElement as HTMLElement).blur()
    await submit()
    await expect.element(summary).toHaveFocus()
  })
})

describe("any other 422", () => {
  const invalid = (...pointers: string[]) => () => {
    throw new NavaProblem({ status: 422, code: "validation_failed", title: "Invalid", detail: "", fields: pointers.map((pointer) => ({ pointer, rule: "maximum" })) })
  }

  it("counts only the fields the form shows", async () => {
    const { api } = fakeApi({ ...portal, create: invalid("/data/priority", "/data/ghost") })
    await renderApp(api, "/portal/raise/incident")
    await page.getByLabelText(/Short description/).fill("x")
    await submit()
    await expect.element(page.getByText("Fix the 1 field marked below.")).toHaveFocus()
    expect(document.querySelectorAll("[aria-invalid]")).toHaveLength(1)
  })

  it("shows the page-level failure when no error names a shown field", async () => {
    const { api } = fakeApi({ ...portal, create: invalid("/data/ghost") })
    await renderApp(api, "/portal/raise/incident")
    await page.getByLabelText(/Short description/).fill("x")
    await submit()
    await expect.element(page.getByRole("alert").filter({ hasText: "The request could not be submitted." })).toHaveFocus()
    expect(document.body.textContent).not.toContain("marked below")
    expect(await axeViolations()).toEqual([])
  })

  it("still moves focus to the error summary when the server's answer arrives", async () => {
    const { api } = fakeApi({
      ...portal,
      create: () => {
        throw new NavaProblem({ status: 422, code: "validation_failed", title: "Invalid", detail: "", fields: [{ pointer: "/data/priority", rule: "maximum" }] })
      },
    })
    await renderApp(api, "/portal/raise/incident")
    await page.getByLabelText(/Short description/).fill("x")
    await submit()
    await expect.element(page.getByText("Fix the 1 field marked below.")).toHaveFocus()
  })
})

describe("field_not_writable in the workspace", () => {
  it("says ticket, and adds the group hint only when the group control is empty and the user has a group", async () => {
    const { api } = fakeApi({ ...desk, create: refuse([{ pointer: "/data/priority", rule: "mask" }, { pointer: "/data/state", rule: "mask" }]) })
    await renderApp(api, "/workspace/new")
    await page.getByLabelText(/Short description/).fill("x")
    await submit()
    await expect.element(page.getByText("You cannot set this field without an assignment group. Choose one of your groups, or leave this field unset for admins to triage.")).toBeVisible()
    await expect.element(page.getByText("You cannot change this field without an assignment group. Choose one of your groups, or reset this field to its default value for admins to triage.")).toBeVisible()
  })

  it("uses the plain ticket lines once a group is chosen, and no hint without a group of the user's own", async () => {
    const chosen = fakeApi({ ...desk, create: refuse([{ pointer: "/data/priority", rule: "mask" }, { pointer: "/data/state", rule: "mask" }]) })
    await renderApp(chosen.api, "/workspace/new")
    await page.getByLabelText("Assignment group").selectOptions(G)
    await page.getByLabelText(/Short description/).fill("x")
    await submit()
    await expect.element(page.getByText("You cannot set this field on this ticket.")).toBeVisible()
    await expect.element(page.getByText("You cannot change this field on a new ticket. Reset it to its default value.")).toBeVisible()
  })

  it("banner says ticket", async () => {
    const { api } = fakeApi({ ...desk, create: refuse() })
    await renderApp(api, "/workspace/new")
    await page.getByLabelText(/Short description/).fill("x")
    await submit()
    await expect.element(page.getByText("You cannot set one or more fields on this ticket.")).toBeVisible()
  })
})
