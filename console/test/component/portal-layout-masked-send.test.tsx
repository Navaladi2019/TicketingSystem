// TICK-1427 (ADR-014 L4): the portal never sends a value for a field masked from the caller, which it does not draw.
import { expect, it, vi } from "vitest"
import { page } from "vitest/browser"

import { fakeApi, renderApp, type FakeType } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn(), signIn: vi.fn() }))

const type: FakeType = {
  key: "passport",
  name: "Passport",
  ops: ["read", "create"],
  writable: ["title", "fraud_flag"],
  readable: ["title"],
  schema: { type: "object", required: ["title"], properties: { title: { type: "string", title: "Title" }, fraud_flag: { type: "boolean", title: "Fraud flag" } } },
  layout: { format: 1, pinned: [], sections: [{ key: "main", title: "Main", fields: ["title", "fraud_flag"] }], portal: { fields: ["title", "fraud_flag"], steps: ["main"] } },
}

it("a Yes/No field the caller can write but not read is neither drawn nor sent", async () => {
  const { api, calls } = fakeApi({ me: { group_paths: [] }, types: [type] })
  await renderApp(api, "/portal/raise/passport")
  await page.getByLabelText(/Title/).fill("x")
  expect(document.body.textContent).not.toContain("Fraud flag")
  await page.getByRole("button", { name: "Submit request" }).click()
  await vi.waitFor(() => expect(calls.create).toHaveLength(1))
  expect(JSON.stringify(calls.create[0])).toContain('"title":"x"')
  expect(JSON.stringify(calls.create[0])).not.toContain("fraud_flag")
})
