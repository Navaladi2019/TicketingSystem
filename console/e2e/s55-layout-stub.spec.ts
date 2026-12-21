// TICK-1428 (S55): the Layout tab journey by keyboard alone, then the portal journey on the layout just published,
// on the built console against a stub, in Chromium, Firefox and WebKit. Axe at every state; the guards stay on
// (HAR contract, storage). The same two journeys run against the real stack in the S55 acceptance kit.
import { fileURLToPath } from "node:url"

import { ADMINS } from "./admin/api.ts"
import { expect, test } from "./guards/fixture.ts"
import { startStub, TENANTS, type Stub } from "./stub-server.ts"

const dist = fileURLToPath(new URL("../dist", import.meta.url))
const GROUP = "11111111-1111-4111-8111-111111111111"
const at = "2026-12-01T10:00:00Z"
let stub: Stub | undefined
test.afterEach(() => void stub?.server.close())

const schema = {
  type: "object",
  required: ["full_name", "dob", "street"],
  properties: {
    full_name: { type: "string", title: "Full legal name" },
    dob: { type: "string", format: "date", title: "Date of birth" },
    street: { type: "string", title: "Street address" },
    notes: { type: "string", title: "Notes" },
  },
}
const KEYS = Object.keys(schema.properties)

function passportApi() {
  let layout: unknown = null
  let version = 1
  const published: any[] = []
  const created: any[] = []
  const type = () => ({ key: "passport", name: "Passport", number_prefix: "PSP", numbering_mode: "gaps", version, current: true, schema, schema_sha256: "x", fixed_columns: {}, states: { initial: "new", states: ["new"], transitions: [] }, compat: "compatible", layout, published_at: at })
  const api: NonNullable<Parameters<typeof startStub>[0]["api"]> = (path, _q, req) => {
    const ok = (body: unknown) => ({ status: 200, body })
    if (path === "/api/v1/entity-types") return ok({ items: [{ key: "passport", name: "Passport", number_prefix: "PSP", numbering_mode: "gaps", current_version: version, updated_at: at }] })
    if (path === "/api/v1/entity-types/passport" && req.method === "GET") return ok(type())
    if (path === "/api/v1/entity-types/passport/capabilities") return ok({ ops: ["read", "create", "write"], readable: KEYS, writable: KEYS })
    if (path === "/api/v1/entity-types/passport/access") return { status: 404, body: { type: "urn:nava:problem:not_found", title: "not found", status: 404, code: "not_found", detail: "", instance: "urn:x" } }
    if (path === "/api/v1/entity-types/passport/versions" && req.method === "POST") {
      const body = req.body as { definition: { layout: unknown } }
      published.push({ body, ifMatch: req.headers["if-match"] })
      layout = body.definition.layout
      version += 1
      return ok(type())
    }
    if (path === "/api/v1/records/passport" && req.method === "POST") {
      created.push(req.body)
      return { status: 201, body: { id: "00000000-0000-4000-8000-000000000001", type: "passport", number: "PSP-1", version: 1, state: "new", data: req.body, created_at: at, updated_at: at } }
    }
    return undefined
  }
  return { api, published, created }
}

test("S55 layout (stub): arrange by keyboard, publish, then raise in two portal steps", async ({ guard }) => {
  test.slow()
  const p = passportApi()
  stub = await startStub({ dist, api: p.api, me: { groups: [GROUP], group_paths: [{ id: GROUP, path: "service-desk" }, { id: ADMINS, path: "admins" }] } })
  guard.setOrigins(stub.url, `${stub.url}/realms/nava`)
  guard.forbid(TENANTS.acme.tenant_display_name)
  const { page } = guard
  const press = async (name: string | RegExp) => {
    await page.getByRole("button", { name }).focus()
    await page.keyboard.press("Enter")
  }

  await page.goto(`${stub.url}/admin/types/passport`)
  await page.getByRole("tab", { name: "Layout" }).focus()
  await page.keyboard.press("Enter")
  await expect(page.getByText("No layout yet (default order)")).toBeVisible({ timeout: 15_000 })
  await guard.a11y(page, "layout tab, no layout yet")

  await press("Pin full_name")
  await press("Add section")
  await page.getByRole("textbox", { name: "Section title" }).focus()
  await page.keyboard.type("Address")
  await page.keyboard.press("Enter")
  const move = page.getByRole("combobox", { name: "Move street to section" })
  await move.focus()
  await move.selectOption("address")
  await press("Move up: dob")
  await expect(page.getByTestId("section-address")).toContainText("street")
  await expect(page.getByTestId("preview")).toContainText("Full legal name")
  await guard.a11y(page, "layout tab, arranged")

  await press("Publish layout")
  await expect(page.getByTestId("layout-status")).toContainText("Layout published as version 2")
  expect(p.published).toHaveLength(1)
  expect(p.published[0].ifMatch).toBe('W/"1"')
  expect(p.published[0].body.definition.layout).toMatchObject({ pinned: ["full_name"], sections: [{ key: "details" }, { key: "address", fields: ["street"] }], portal: { steps: ["details", "address"] } })
  await guard.a11y(page, "layout tab, published")

  // The portal draws that layout: two steps, the pinned field first, the masked-or-off field not at all.
  await page.goto(`${stub.url}/portal/raise/passport`)
  await expect(page.getByTestId("step-of")).toContainText("Step 1 of 2", { timeout: 15_000 })
  await expect(page.getByLabel(/Full legal name/)).toBeVisible()
  await guard.a11y(page, "portal step 1")
  await page.getByRole("button", { name: /Next/ }).focus()
  await page.keyboard.press("Enter")
  await expect(page.getByText("Fix the 2 fields marked below.")).toBeVisible()
  await page.getByLabel(/Full legal name/).fill("Sam Kerr")
  await page.getByLabel(/Date of birth/).fill("1994-05-18")
  await page.getByRole("button", { name: /Next/ }).focus()
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("step-of")).toContainText("Step 2 of 2")
  await page.getByLabel(/Street address/).fill("42 Kingfisher Road")
  await guard.a11y(page, "portal step 2")
  await page.getByRole("button", { name: "Submit request" }).focus()
  await page.keyboard.press("Enter")
  await expect.poll(() => p.created.length).toBe(1)
  expect(p.created[0].data).toEqual({ full_name: "Sam Kerr", dob: "1994-05-18", street: "42 Kingfisher Road" })
  await guard.storage(page, "S55 layout")
})
