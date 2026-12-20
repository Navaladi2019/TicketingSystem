// TICK-1428 (S55): one screenshot per approved Stitch state, for the UX Design Lead's design check. Not part of CI:
// it runs only with S55_SHOTS=<output dir> (npx playwright test s55-screenshots-stub --project stub-chromium).
import { fileURLToPath } from "node:url"
import { join } from "node:path"

import { ADMINS } from "./admin/api.ts"
import { expect, test } from "./guards/fixture.ts"
import { startStub, TENANTS, type Stub } from "./stub-server.ts"

const out = process.env.S55_SHOTS
const dist = fileURLToPath(new URL("../dist", import.meta.url))
const GROUP = "11111111-1111-4111-8111-111111111111"
const at = "2026-12-01T10:00:00Z"
const RID = "00000000-0000-4000-8000-000000000104"
let stub: Stub | undefined
test.afterEach(() => void stub?.server.close())
test.skip(!out, "set S55_SHOTS to take the design-check screenshots")

const prop = (title: string, extra: Record<string, unknown> = {}) => ({ type: "string", title, ...extra })
const schema = {
  type: "object",
  required: ["full_name", "application_type", "date_of_birth", "nationality", "booklet_pages", "previous_passport_held", "street_address", "city", "postal_code"],
  properties: {
    full_name: prop("Full legal name"),
    application_type: prop("Application type", { enum: ["New", "Renewal", "Replacement"] }),
    date_of_birth: prop("Date of birth", { format: "date" }),
    nationality: prop("Nationality", { enum: ["United Kingdom", "Ireland", "Other"] }),
    booklet_pages: prop("Booklet pages", { enum: ["32 pages", "48 pages"] }),
    previous_passport_held: { type: "boolean", title: "Previous passport held" },
    expedited_service: { type: "boolean", title: "Expedited service" },
    preferred_appointment: prop("Preferred appointment", { format: "date-time" }),
    street_address: prop("Street address"),
    city: prop("City"),
    postal_code: prop("Postal code"),
    years_at_address: { type: "number", title: "Years at current address" },
    verification_notes: prop("Verification notes"),
  },
}
const KEYS = Object.keys(schema.properties)
const LAYOUT = {
  format: 1,
  pinned: ["full_name", "application_type"],
  sections: [
    { key: "applicant", title: "Applicant", fields: ["date_of_birth", "nationality"] },
    { key: "passport_details", title: "Passport details", fields: ["booklet_pages", "previous_passport_held", "expedited_service", "preferred_appointment"] },
    { key: "address", title: "Address", fields: ["street_address", "city", "postal_code", "years_at_address"] },
  ],
  portal: { fields: KEYS.filter((k) => k !== "verification_notes"), steps: ["applicant", "passport_details", "address"] },
}
const DATA = { full_name: "Sam Kerr", application_type: "Renewal", date_of_birth: "1994-05-18", nationality: "United Kingdom", booklet_pages: "32 pages", previous_passport_held: true, expedited_service: false, preferred_appointment: "2026-12-22T10:30:00Z", street_address: "42 Kingfisher Road", city: "London", postal_code: "SW1A 1AA", years_at_address: 4, verification_notes: "Pending automated identity check" }

const renewalOnly = { "x-nava-rule": { effect: "SHOW", when: { field: "application_type", enum: ["Renewal"] } } }
const CAT_FORM = { ...schema, properties: { ...schema.properties, previous_passport_number: prop("Previous passport number", renewalOnly), lost_report_number: prop("Police report number", { "x-nava-rule": { effect: "SHOW", when: { field: "application_type", enum: ["Replacement"] } } }) } }
const CATEGORIES = { format: 1, field: "application_type", items: { New: { required: [] }, Renewal: { required: ["previous_passport_number"] }, Replacement: { required: ["lost_report_number"] } } }

function api() {
  const ctl = { hideAll: false, failGet: false, cat: false, layout: null as unknown, version: 4, failNext: false, writable: true }
  const type = () => ({ key: "passport", name: "Passport application", number_prefix: "PSP", numbering_mode: "gaps", version: ctl.version, current: true, schema, schema_sha256: "x", fixed_columns: {}, states: { initial: "new", states: ["new", "in_progress"], transitions: [{ from: "new", to: "in_progress" }] }, compat: "compatible", ...(ctl.cat ? { form_schema: CAT_FORM, categories: CATEGORIES } : {}), layout: ctl.layout, published_at: at })
  const record = { id: RID, number: "PSP-0104", version: 5, schema_version: 5, state: "new", data: DATA, created_at: at, updated_at: at }
  const handler: NonNullable<Parameters<typeof startStub>[0]["api"]> = (path, _q, req) => {
    const ok = (body: unknown, headers?: Record<string, string>) => ({ status: 200, body, ...(headers ? { headers } : {}) })
    if (path === "/api/v1/entity-types") return ok({ items: [{ key: "passport", name: "Passport application", number_prefix: "PSP", numbering_mode: "gaps", current_version: ctl.version, updated_at: at }] })
    if (path === "/api/v1/entity-types/passport" && req.method === "GET") return ctl.failGet ? { status: 500, body: { type: "urn:nava:problem:internal", title: "Internal error", status: 500, code: "internal", detail: "", instance: "urn:x" } } : ok(type())
    if (path === "/api/v1/entity-types/passport/capabilities") return ok({ ops: ["read", "create", "write", "internal"], readable: ctl.hideAll ? [] : KEYS, writable: ctl.writable ? KEYS : [] })
    if (path === "/api/v1/entity-types/passport/access") return { status: 404, body: { type: "urn:nava:problem:not_found", title: "not found", status: 404, code: "not_found", detail: "", instance: "urn:x" } }
    if (path === "/api/v1/entity-types/passport/versions" && req.method === "POST") {
      if (ctl.failNext) return { status: 422, body: { type: "urn:nava:problem:invalid_layout", title: "invalid layout", status: 422, code: "invalid_layout", detail: "The layout is not valid.", instance: "urn:x", errors: [{ pointer: "/definition/layout/sections/0/fields/0", rule: "date_of_birth is on the portal but in no portal step" }] } }
      ctl.layout = (req.body as { definition: { layout: unknown } }).definition.layout
      ctl.version += 1
      return ok(type())
    }
    if (path === "/api/v1/records/passport" && req.method === "POST") return { status: 201, body: record }
    if (path === `/api/v1/records/passport/${RID}/transitions`) return ok([])
    if (path === `/api/v1/records/passport/${RID}/comments`) return ok({ items: [{ id: "c1", record_id: RID, visibility: "public", body: "Hello, I am submitting my adult passport renewal application ahead of my upcoming travel.", author_id: "0b9f1c2e-aaaa-bbbb-cccc-ddddeeeeffff", created_at: at }] })
    if (path === `/api/v1/records/passport/${RID}/history`) return ok({ items: [{ at, actor_id: "0b9f1c2e-aaaa-bbbb-cccc-ddddeeeeffff", source: "api", action: "create", changed: [], after: {} }] })
    if (path === `/api/v1/records/passport/${RID}`) return ok(record, { etag: 'W/"5"' })
    if (path === "/api/v1/principals") return ok({ items: [{ id: "0b9f1c2e-aaaa-bbbb-cccc-ddddeeeeffff", kind: "user", display_name: "Sam Kerr" }] })
    return undefined
  }
  return { ctl, handler }
}

test("S55 design-check screenshots", async ({ guard }) => {
  test.setTimeout(240_000)
  const s = api()
  stub = await startStub({ dist, api: s.handler, me: { groups: [GROUP], group_paths: [{ id: GROUP, path: "service-desk" }, { id: ADMINS, path: "admins" }] } })
  guard.setOrigins(stub.url, `${stub.url}/realms/nava`)
  guard.forbid(TENANTS.acme.tenant_display_name)
  const { page } = guard
  await page.setViewportSize({ width: 1280, height: 900 })
  const shot = (name: string) => page.screenshot({ path: join(out!, `${name.replace(/ \/ /g, " - ").replace(/[^A-Za-z0-9 ,-]/g, "")}.png`), fullPage: true })
  const layoutTab = async () => {
    await page.goto(`${stub!.url}/admin/types/passport`)
    await page.getByRole("tab", { name: "Layout" }).click()
    await expect(page.getByTestId("layout-tab")).toBeVisible({ timeout: 15_000 })
  }

  await layoutTab()
  await shot("Admin / Entity type, Layout tab / No layout yet")

  s.ctl.layout = LAYOUT
  await layoutTab()
  await shot("Admin / Entity type, Layout tab / Passport arranged")

  // A refusal: change something, the server refuses it.
  s.ctl.failNext = true
  await page.getByRole("button", { name: "Move down: date_of_birth" }).click()
  await page.getByRole("button", { name: "Publish layout" }).click()
  await expect(page.getByTestId("layout-refused").or(page.getByTestId("row-error-date_of_birth"))).toBeVisible()
  await shot("Admin / Entity type, Layout tab / Invalid layout")

  s.ctl.failNext = false
  await page.getByRole("button", { name: "Publish layout" }).click()
  await expect(page.getByTestId("layout-status")).toContainText("Layout published as version")
  await shot("Admin / Entity type, Layout tab / Published")

  s.ctl.layout = LAYOUT // the portal and the ticket page show the arranged passport layout, not the admin's edit
  await page.goto(`${stub.url}/portal/raise/passport`)
  await expect(page.getByTestId("step-of")).toContainText("Step 1 of 3", { timeout: 15_000 })
  await page.getByRole("button", { name: /Next/ }).click()
  await expect(page.getByText(/Fix the \d fields? marked below/)).toBeVisible()
  await shot("Portal / Raise Passport application / Missing required field")
  await page.reload()
  await expect(page.getByTestId("step-of")).toContainText("Step 1 of 3")
  await shot("Portal / Raise Passport application / Step 1 Applicant")
  await page.getByLabel(/Full legal name/).fill("Sam Kerr")
  await page.getByLabel(/Application type/).selectOption("Renewal")
  await page.getByLabel(/Date of birth/).fill("1994-05-18")
  await page.getByLabel(/Nationality/).selectOption("United Kingdom")
  await page.getByRole("button", { name: /Next/ }).click()
  await expect(page.getByTestId("step-of")).toContainText("Step 2 of 3")
  await shot("Portal / Raise Passport application / Step 2 Passport details")
  await page.setViewportSize({ width: 390, height: 844 })
  await shot("Portal / Raise Passport application / Phone width")
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.getByLabel(/Booklet pages/).selectOption("32 pages")
  await page.getByRole("button", { name: /Next/ }).click()
  await expect(page.getByTestId("step-of")).toContainText("Step 3 of 3")
  await shot("Portal / Raise Passport application / Step 3 Address")

  s.ctl.writable = false
  await page.goto(`${stub.url}/workspace/tickets/passport/${RID}`)
  await expect(page.getByTestId("pinned-bar")).toBeVisible({ timeout: 15_000 })
  await shot("Workspace / Ticket, Passport application / Pinned sections and Other")
})

test("S55 category-field screenshots", async ({ guard }) => {
  test.setTimeout(120_000)
  const s = api()
  s.ctl.cat = true
  stub = await startStub({ dist, api: s.handler, me: { groups: [GROUP], group_paths: [{ id: GROUP, path: "service-desk" }, { id: ADMINS, path: "admins" }] } })
  guard.setOrigins(stub.url, `${stub.url}/realms/nava`)
  guard.forbid(TENANTS.acme.tenant_display_name)
  const { page } = guard
  await page.setViewportSize({ width: 1280, height: 1000 })
  const shot = (name: string) => page.screenshot({ path: join(out!, `${name.replace(/ \/ /g, " - ").replace(/[^A-Za-z0-9 ,-]/g, "")}.png`), fullPage: true })
  const open = async () => {
    await page.goto(`${stub!.url}/admin/types/passport`)
    await page.getByRole("tab", { name: "Layout" }).click()
    await expect(page.getByTestId("layout-tab")).toBeVisible({ timeout: 15_000 })
  }
  await open()
  await expect(page.getByTestId("row-previous_passport_number")).toBeVisible()
  await shot("Admin / Entity type, Layout tab / Category fields")
  // Preview Renewal: its category field is drawn.
  await page.locator("#preview-control-application_type").selectOption("Renewal")
  await expect(page.locator("#preview-control-previous_passport_number")).toBeVisible()
  await shot("Admin / Entity type, Layout tab / Live preview by category")

  const offPortal = LAYOUT.portal.fields.filter((k) => k !== "previous_passport_number")
  // In a section but off the portal: the switch is enabled and the fix is to turn it on.
  s.ctl.layout = { ...LAYOUT, sections: LAYOUT.sections.map((x, i) => (i === 0 ? { ...x, fields: [...x.fields, "previous_passport_number"] } : x)), portal: { ...LAYOUT.portal, fields: offPortal } }
  await open()
  await expect(page.getByTestId("category-blocked")).toBeVisible()
  await shot("Admin / Entity type, Layout tab / Required category field not on portal")

  // Left out of every section ("Other"): the switch is disabled and the fix is to pin it or move it.
  s.ctl.layout = { ...LAYOUT, portal: { ...LAYOUT.portal, fields: offPortal } }
  await open()
  await expect(page.getByTestId("category-blocked")).toBeVisible()
  await shot("Admin / Entity type, Layout tab / Required category field under Other")
})

test("S55 whole-story screenshots", async ({ guard }) => {
  test.setTimeout(120_000)
  const s = api()
  s.ctl.layout = LAYOUT
  stub = await startStub({ dist, api: s.handler, me: { groups: [GROUP], group_paths: [{ id: GROUP, path: "service-desk" }, { id: ADMINS, path: "admins" }] } })
  guard.setOrigins(stub.url, `${stub.url}/realms/nava`)
  guard.forbid(TENANTS.acme.tenant_display_name)
  const { page } = guard
  await page.setViewportSize({ width: 1280, height: 800 })
  const shot = (name: string) => page.screenshot({ path: join(out!, `${name.replace(/ \/ /g, " - ").replace(/[^A-Za-z0-9 ,-]/g, "")}.png`), fullPage: true })

  s.ctl.hideAll = true
  await page.goto(`${stub.url}/portal/raise/passport`)
  await expect(page.getByTestId("raise-no-fields")).toBeVisible({ timeout: 15_000 })
  await shot("Portal / Raise / No fields to show")
  s.ctl.writable = false // the workspace form follows what the caller may write, not the portal layout
  await page.goto(`${stub.url}/workspace/new?create=passport`)
  await expect(page.getByTestId("raise-no-fields")).toContainText("This ticket type cannot be created here", { timeout: 15_000 })
  await shot("Workspace / New ticket / No fields to show")

  s.ctl.hideAll = false
  s.ctl.writable = true
  await page.goto(`${stub.url}/admin/types/passport`)
  await page.getByRole("tab", { name: "Layout" }).click()
  await expect(page.getByTestId("layout-tab")).toBeVisible({ timeout: 15_000 })
  await page.getByRole("button", { name: "Move down: date_of_birth" }).click()
  s.ctl.failGet = true
  await page.getByRole("button", { name: "Publish layout" }).click()
  await expect(page.getByTestId("layout-status")).toContainText("Layout published as version", { timeout: 15_000 })
  await expect(page.getByTestId("layout-tab")).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Try again" })).toBeVisible({ timeout: 30_000 })
  await shot("Admin / Entity type, Layout tab / Published, read failed")
})
