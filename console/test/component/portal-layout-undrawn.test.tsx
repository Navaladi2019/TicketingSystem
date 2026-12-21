// ADR-014 L4 (TICK-1428): a field the portal does not draw (masked, or off the portal) is not named, and does not change what is sent.
import { expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { NavaProblem } from "@nava/sdk"

import { fakeApi, renderApp, type FakeType } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn(), signIn: vi.fn() }))

const text = (title: string, extra = {}) => ({ type: "string", title, ...extra })
const when = (field: string, values: unknown[]) => ({ "x-nava-rule": { effect: "SHOW", when: { field, enum: values } } })
const layoutOf = (placed: string[], portal: string[]) => ({ format: 1, pinned: [], sections: [{ key: "main", title: "Main", fields: placed }], portal: { fields: portal, steps: ["main"] } })
const open = async (over: Partial<FakeType>, extra = {}) => {
  const type = { key: "passport", name: "Passport", ops: ["read", "create"], ...over } as FakeType
  const made = fakeApi({ me: { group_paths: [] }, types: [type], ...extra })
  await renderApp(made.api, "/portal/raise/passport")
  return made
}

for (const [why, readable, portal] of [
  ["off the portal", ["title", "flag", "reason"], ["title", "reason"]],
  ["masked", ["title", "reason"], ["title", "flag", "reason"]],
] as const) {
  it(`a drawn field whose rule reads a Yes/No that is ${why} is still sent`, async () => {
    const keys = ["title", "flag", "reason"]
    const { calls } = await open({
      writable: keys,
      readable: [...readable],
      schema: { type: "object", required: ["title"], properties: { title: text("Title"), flag: { type: "boolean", title: "Fraud flag" }, reason: text("Reason", when("flag", [false])) } },
      layout: layoutOf(keys, [...portal]),
    })
    await page.getByLabelText(/Title/).fill("x")
    await page.getByLabelText(/Reason/).fill("typed")
    await page.getByRole("button", { name: "Submit request" }).click()
    await vi.waitFor(() => expect(calls.create).toHaveLength(1))
    expect(calls.create[0]!.data).toEqual({ title: "x", reason: "typed" })
  })
}

const CAT = { type: "string", title: "Category", enum: ["hardware", "software"] }
it("changing the category does not announce a category field that is off the portal", async () => {
  const keys = ["title", "category", "device_model", "serial"]
  const shared = { title: text("Title"), category: CAT }
  await open({
    writable: keys,
    readable: keys,
    schema: { type: "object", required: ["title"], properties: shared },
    form_schema: { type: "object", required: ["title"], properties: { ...shared, device_model: text("Device model", when("category", ["hardware"])), serial: text("Serial number", when("category", ["hardware"])) } },
    categories: { format: 1, field: "category", items: { hardware: { required: [] }, software: { required: [] } } },
    layout: layoutOf(keys, ["title", "category", "serial"]),
  } as Partial<FakeType>)
  await page.getByLabelText(/Category/).selectOptions("hardware")
  await expect.poll(() => document.querySelector("[data-testid=category-live]")?.textContent).toContain("Serial number")
  expect(document.body.textContent).not.toContain("Device model")
})

for (const code of ["validation_failed", "field_not_writable"]) {
  it(`a ${code} on a masked field shows a general message that does not name it`, async () => {
    const create = () => { throw new NavaProblem({ status: 422, code, title: "Invalid", detail: "", fields: [{ pointer: "/data/secret", rule: "x" }] }) }
    await open({
      writable: ["title", "secret"],
      readable: ["title"],
      schema: { type: "object", required: ["title"], properties: { title: text("Title"), secret: text("Secret note") } },
      layout: layoutOf(["title", "secret"], ["title", "secret"]),
    }, { create })
    await page.getByLabelText(/Title/).fill("x")
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.element(page.getByRole("alert")).toBeVisible()
    expect(document.body.textContent).not.toMatch(/Secret note|secret|marked below/)
    expect(document.querySelector("[aria-invalid=true]")).toBeNull()
  })
}
