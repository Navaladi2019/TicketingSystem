// S55 acceptance kit (TICK-1429; docs/acceptance/S55/README.md): the story's five steps, a category field and the two-person setting, as two
// admins and a requester of acme, and what the admin of tenant B can reach, in the real console on a fresh seeded stack
// (sh docs/acceptance/S55/run-seed.sh).
// Run: npx playwright test --project s55-kit. The tests run in order and share the one request Alice files.
// Every test forbids the canary salary (seeded on a ticket, masked from everyone but HR) in any /api/ response body and in the
// text of every page, as 424242 and 424,242 (guard.forbidValue; the guard reads the bodies itself, the HAR omits them), and runs axe on each state. Screenshots go to S55_EVIDENCE (default docs/acceptance/S55/evidence).
import { mkdirSync } from "node:fs"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import type { Page } from "@playwright/test"

import { call, token } from "./category/seed.ts"
import { expect, test } from "./guards/fixture.ts"
import { env, signInRequester } from "./portal/stack.ts"

const EVIDENCE = process.env.S55_EVIDENCE ?? fileURLToPath(new URL("../../docs/acceptance/S55/evidence", import.meta.url))
mkdirSync(EVIDENCE, { recursive: true })
const shot = (page: Page, name: string) => page.screenshot({ path: join(EVIDENCE, `${name}.png`), fullPage: true })
const ALICE = { username: env("NAVA_ADMIN_USER", "admin@tenant-a.test"), password: env("NAVA_ADMIN_PASSWORD", "dev-only-admin-a") }
const BOB = { username: env("NAVA_ADMIN2_USER", "admin2@tenant-a.test"), password: env("NAVA_ADMIN2_PASSWORD", "dev-only-admin2") }
/** Rita of the story is the seeded requester. */
const RITA = { username: env("NAVA_REQUESTER_USER", "requester-emea@tenant-a.test"), password: env("NAVA_REQUESTER_PASSWORD", "dev-only-requester-emea") }
const HANNA = { username: "hr@tenant-a.test", password: "dev-only-hr" }
const ADMIN_B = { username: "admin@tenant-b.test", password: "dev-only-admin-b" }
const CANARY = "424242"
const REQUESTS = "/api/v1/access-change-requests"
const INCIDENT = "/api/v1/entity-types/incident"
/** The type with categories (ADR-015) docs/acceptance/S55/tools/seed.mjs makes: Device model is Hardware's, App name Software's. */
const EQUIPMENT = "/api/v1/entity-types/equipment_request"
const TWO_PERSON = "/api/v1/tenant/settings/access-two-person"

test.describe.configure({ mode: "serial" })

/**
 * Opens a path once every /api/ response of the page before it has been read. Leaving earlier drops those bodies, and the
 * guard rightly fails a test that forbids a value when it could not check a body.
 */
const settle = new WeakMap<Page, () => Promise<void>>()
async function open(page: Page, path: string) {
  await settle.get(page)?.()
  await page.goto(path)
}
function trackApi(page: Page) {
  const pending = new Set<unknown>()
  const reads: Promise<unknown>[] = []
  const isApi = (url: string) => new URL(url).pathname.startsWith("/api/")
  page.on("request", (r) => void (isApi(r.url()) && pending.add(r)))
  page.on("requestfinished", (r) => void pending.delete(r))
  page.on("requestfailed", (r) => void pending.delete(r))
  page.on("response", (r) => void (isApi(r.url()) && reads.push(r.text().catch(() => undefined))))
  settle.set(page, async () => {
    await page.waitForLoadState("networkidle")
    await expect.poll(() => pending.size, { message: "/api/ calls still open before leaving the page" }).toBe(0)
    await Promise.all(reads)
  })
}

async function start(guard: Parameters<Parameters<typeof test>[2]>[0]["guard"], user: typeof ALICE, { forbidCanary = true } = {}) {
  const res = await guard.page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
  if (forbidCanary) guard.forbidValue(CANARY)
  trackApi(guard.page)
  await signInRequester(guard.page, user)
  return guard.page
}

/** Step 5: with AI off, the page says nothing about drafting. */
async function noDrafting(page: Page) {
  await expect(page.locator("body")).not.toContainText(/draft with ai|describe what/i)
  await expect(page.locator("body")).not.toContainText(/\bAI\b/)
}

/** GET as `bearer`, which must answer 200. */
async function read<T>(bearer: string, path: string): Promise<T> {
  const r = await call(bearer, "GET", path)
  expect(r.status, `GET ${path}: ${r.text.slice(0, 300)}`).toBe(200)
  return r.body as T
}

/** Tenant B's own access rules and two-person setting, which no change of acme's may touch. */
async function tenantBOwn(b: string) {
  return { access: await read(b, `${INCIDENT}/access`), setting: await read<{ enabled: boolean }>(b, TWO_PERSON) }
}

/** The value shown beside a label of the request's details. */
const beside = (page: Page, label: string) => page.getByText(label, { exact: true }).locator("xpath=following-sibling::dd[1]")

/** The id of a ticket docs/acceptance/S55/tools/seed.mjs made, by its short description. */
async function seededTicket(short: string): Promise<string> {
  const { items } = await read<{ items: { id: string; data: { short_description?: string } }[] }>(await token(ALICE), "/api/v1/records/incident?limit=100")
  const found = items.find((i) => i.data.short_description === short)
  expect(found, `the seeded ticket "${short}"`).toBeDefined()
  return found!.id
}

test("step 1: Alice edits Incident access so Contractors can read it; the impact shows the gain; Publish files a request", async ({ guard }) => {
  const page = await start(guard, ALICE)
  await open(page, "/admin/types/incident/access")
  await expect(page.getByRole("heading", { name: "Rules", exact: true })).toBeVisible()
  await guard.a11y(page, "access tab")
  // S55 step 5: nothing here mentions AI drafting (S56 adds it).
  await noDrafting(page)

  await page.getByRole("button", { name: "Add a rule" }).click()
  await page.getByLabel("Rule name").fill("contractors_read")
  await page.getByRole("checkbox", { name: "read", exact: true }).check()
  // The group picker searches GET /groups?q=; by keyboard: type, ArrowDown, Enter.
  const picker = page.getByRole("combobox", { name: /Search groups: Members of/ })
  await picker.fill("Contr")
  await expect(page.getByRole("option", { name: "/Contractors" })).toBeVisible()
  await picker.press("ArrowDown")
  await picker.press("Enter")
  await expect(page.getByTestId("rule-contractors_read").getByText("Contractors").first()).toBeVisible()

  const impact = page.getByTestId("impact")
  await expect(page.getByTestId("classification")).toContainText("Widening", { timeout: 15_000 })
  await expect(page.getByTestId("reasons")).toContainText("contractors_read")
  // The gain: more people read every Incident after the change than before it. A count of zero is not written.
  const all = async (cell: number) => Number(/(\d+) all/.exec(await impact.getByTestId("impact-read").getByRole("cell").nth(cell).innerText())?.[1] ?? 0)
  await expect.poll(async () => (await all(1)) - (await all(0)), { message: "Read: the After count of 'all' minus the Before count" }).toBeGreaterThan(0)
  await expect(impact.getByTestId("impact-mask-salary")).toContainText("salary")
  await shot(page, "step1-impact-widening")
  await guard.a11y(page, "impact: widening")

  // Publish says a second approval is needed (409), and offers the request.
  const publish = page.getByRole("button", { name: "Publish access" })
  await publish.focus()
  await page.keyboard.press("Enter")
  const needs = page.getByTestId("needs-approval")
  await expect(needs).toBeVisible()
  await expect(needs).toBeFocused()
  await shot(page, "step1-needs-second-approval")
  await guard.a11y(page, "needs second approval")
  await page.getByRole("button", { name: "Request approval" }).focus()
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("request-filed")).toContainText("Request filed")
  await noDrafting(page)
  await shot(page, "step1-request-filed")
  await guard.a11y(page, "request filed")
})

// Story acceptance needs two tenants. While acme's request is pending, the admin of tenant B holds its id.
test("tenant B: the admin cannot read, list, approve, reject or withdraw acme's request, which stays pending", async ({ guard }) => {
  type Request = { id: string; state: string }
  const [alice, b] = [await token(ALICE), await token(ADMIN_B)]
  const pending = (await read<{ items: Request[] }>(alice, `${REQUESTS}?state=pending`)).items
  expect(pending, "Alice's one pending request").toHaveLength(1)
  const id = pending[0]!.id
  const before = { request: await read<Request>(alice, `${REQUESTS}/${id}`), access: await read<{ version: number }>(alice, `${INCIDENT}/access`) }
  expect(before.request.state).toBe("pending")

  // Every call answers 404, the same as an id that exists nowhere. The list answering 200 shows B passes the admin check,
  // so only the tenant boundary can be refusing.
  const nowhere = "00000000-0000-7000-8000-000000000000"
  for (const [method, op] of [["GET", ""], ["POST", ":approve"], ["POST", ":reject"], ["POST", ":withdraw"]] as const) {
    const theirs = await call(b, method, `${REQUESTS}/${id}${op}`)
    const unknown = await call(b, method, `${REQUESTS}/${nowhere}${op}`)
    expect.soft(theirs.status, `tenant B: ${method} ${op || "read"}`).toBe(404)
    expect.soft(unknown.status, `an unknown id: ${method} ${op || "read"}`).toBe(404)
    expect.soft((theirs.body as { code?: string }).code).toBe((unknown.body as { code?: string }).code)
    expect.soft(theirs.text, "the refusal says nothing of the request").not.toContain("contractors_read")
  }
  for (const query of ["", "?state=pending", "?state=approved", "?state=rejected", "?state=withdrawn"]) {
    const list = await read<{ items: Request[] }>(b, `${REQUESTS}${query}`)
    expect.soft(list.items.map((r) => r.id), `tenant B's list${query}`).not.toContain(id)
  }
  expect(await read(alice, `${REQUESTS}/${id}`), "acme's request after tenant B's calls").toEqual(before.request)
  expect((await read<{ version: number }>(alice, `${INCIDENT}/access`)).version, "acme's access version").toBe(before.access.version)

  const page = await start(guard, ADMIN_B)
  await open(page, "/admin/access-change-requests")
  await expect(page.getByTestId("requests-empty")).toBeVisible()
  await shot(page, "tenant-b-requests")
  await guard.a11y(page, "tenant B: no requests")
  await open(page, `/admin/access-change-requests/${id}`)
  await expect(page.getByTestId("request-missing")).toBeVisible()
  await expect(page.getByRole("button", { name: /^(Approve|Reject|Withdraw request)$/ })).toHaveCount(0)
  await expect(page.locator("body")).not.toContainText("contractors_read")
  await shot(page, "tenant-b-request-missing")
  await guard.a11y(page, "tenant B: acme's request is not found")
})

test("step 2: Alice cannot approve her own request; Bob sees who asked and the impact, and approves", async ({ guard }) => {
  const alice = await start(guard, ALICE)
  await open(alice, "/admin/access-change-requests")
  await expect(alice.getByTestId("requests-list")).toBeVisible()
  await guard.a11y(alice, "list as Alice")
  await alice.getByRole("link", { name: /^Review: incident/ }).first().click()
  await expect(alice.getByRole("button", { name: "Withdraw request" })).toBeVisible()
  await expect(alice.getByRole("button", { name: "Approve" })).toHaveCount(0)
  await expect(alice.getByRole("button", { name: "Reject" })).toHaveCount(0)
  await shot(alice, "step2-requester-view")
  await guard.a11y(alice, "detail as the requester")

  // The API refuses her too, and the request still waits for Bob.
  const bearer = await token(ALICE)
  const request = `${REQUESTS}/${new URL(alice.url()).pathname.split("/").pop()}`
  const before = await read<{ state: string }>(bearer, request)
  expect(before.state).toBe("pending")
  const refused = await call(bearer, "POST", `${request}:approve`)
  expect(refused.status, "Alice approves her own request through the API").toBe(403)
  expect((refused.body as { code?: string }).code).toBe("approver_is_requester")
  expect(await read(bearer, request), "the request after the refusal").toEqual(before)
})

test("step 2 (Bob): the impact is fresh, Approve publishes, the version shows Bob as publisher", async ({ guard }) => {
  const b = await token(ADMIN_B)
  const tenantB = await tenantBOwn(b)
  const page = await start(guard, BOB)
  await open(page, "/admin/access-change-requests")
  await expect(page.getByTestId("pending-count")).toBeVisible()
  await noDrafting(page)
  await shot(page, "step2-list-as-bob")
  await guard.a11y(page, "list as Bob")
  await page.getByRole("link", { name: /^Review: incident/ }).first().click()
  await expect(beside(page, "Requested by")).toHaveText("Admin A")
  await expect(page.getByTestId("impact")).toBeVisible()
  await expect(page.getByTestId("classification")).toContainText("Widening", { timeout: 15_000 })
  // What Bob approves is shown in full: the new rule, with its operation and the group it lets in.
  await expect(page.getByTestId("diff-rule-contractors_read")).toContainText("/Contractors")
  await expect(page.getByTestId("diff-rule-contractors_read")).toContainText("read")
  await noDrafting(page)
  await shot(page, "step2-detail-as-bob")
  await guard.a11y(page, "detail as another admin")
  const approve = page.getByRole("button", { name: "Approve" })
  await approve.focus()
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("approved-banner")).toContainText("Applied as access version")
  await expect(beside(page, "Requested by")).toHaveText("Admin A")
  await expect(beside(page, "Published by (approver)")).toHaveText("Bob Acme")
  expect(await tenantBOwn(b), "tenant B's own rules and setting after acme's access change").toEqual(tenantB)
  await shot(page, "step2-approved")
  await guard.a11y(page, "approved")
})

test("setting: turning the two-person rule off files a request; it stays on until Bob approves", async ({ guard }) => {
  const alice = await start(guard, ALICE)
  await open(alice, "/admin/settings/two-person")
  const sw = alice.getByRole("switch", { name: "Require a second admin for widening access changes" })
  await expect(sw).toHaveAttribute("aria-checked", "true")
  await noDrafting(alice)
  await guard.a11y(alice, "setting on")
  await sw.focus()
  await alice.keyboard.press("Space")
  await expect(alice.getByTestId("setting-pending")).toBeVisible()
  await expect(sw).toHaveAttribute("aria-checked", "true")
  await expect(sw).toBeDisabled()
  await shot(alice, "setting-pending")
  await guard.a11y(alice, "setting pending")
})

test("setting (Bob): approves the request; the rule is off", async ({ guard }) => {
  // The seed leaves tenant B's rule off, which is also where acme's ends. Tenant B turns its own on (that needs no second
  // admin), so a change of acme's that reached tenant B would show.
  const b = await token(ADMIN_B)
  const on = await call(b, "PUT", TWO_PERSON, { enabled: true }, { "if-match": (await call(b, "GET", TWO_PERSON)).etag ?? "" })
  expect(on.status, `tenant B turns its own rule on: ${on.text.slice(0, 300)}`).toBe(200)
  const tenantB = await tenantBOwn(b)
  expect(tenantB.setting.enabled).toBe(true)

  const page = await start(guard, BOB)
  await open(page, "/admin/access-change-requests")
  await page.getByRole("link", { name: /^Review: Two-person approval/ }).first().click()
  await expect(page.getByRole("button", { name: "Approve" })).toBeVisible()
  await page.getByRole("button", { name: "Approve" }).click()
  await expect(page.getByTestId("approved-banner")).toBeVisible()
  await open(page, "/admin/settings/two-person")
  await expect(page.getByRole("switch")).toHaveAttribute("aria-checked", "false")
  expect(await tenantBOwn(b), "tenant B's own rules and setting after acme turned its rule off").toEqual(tenantB)
  await shot(page, "setting-off")
  await guard.a11y(page, "setting off")
})

test("step 3: Alice arranges and publishes the Layout tab with the keyboard alone", async ({ guard }) => {
  const b = await token(ADMIN_B)
  const tenantB = await read<{ version: number; layout: unknown }>(b, INCIDENT)
  expect(tenantB.layout, "tenant B's Incident has no layout to begin with").toBeNull()

  const page = await start(guard, ALICE)
  const press = async (name: string, key = "Enter") => {
    await page.getByRole("button", { name, exact: true }).focus()
    await page.keyboard.press(key)
  }
  const offPortal = async (field: string) => {
    const sw = page.getByRole("switch", { name: `${field} on portal`, exact: true })
    await sw.focus()
    await page.keyboard.press("Space")
    await expect(sw).toHaveAttribute("aria-checked", "false")
  }
  const addSection = async (title: string) => {
    await press("Add section")
    const name = page.getByRole("textbox", { name: "Section title" })
    await expect(name).toBeFocused()
    await page.keyboard.type(title)
    await page.keyboard.press("Enter")
    await expect(name).toHaveCount(0)
  }
  /** A closed drop-down picks the option that starts with the typed letter. */
  const moveTo = async (field: string, section: string) => {
    await page.getByRole("combobox", { name: `Move ${field} to section`, exact: true }).focus()
    await page.keyboard.press(section[0]!)
    await expect(page.getByTestId(`section-${section.toLowerCase()}`).getByTestId(`row-${field}`)).toBeVisible()
  }

  await open(page, "/admin/types/incident")
  await page.getByRole("tab", { name: "Layout" }).focus()
  await page.keyboard.press("Enter")
  await expect(page.getByText("No layout yet (default order)")).toBeVisible()
  await expect(page.getByTestId("row-salary")).toContainText("Masked for you")
  await noDrafting(page)
  await guard.a11y(page, "layout tab, no layout yet")

  await press("Pin priority")
  await expect(page.getByTestId("pinned").getByTestId("row-priority")).toBeVisible()
  await offPortal("priority")
  await offPortal("salary")
  await addSection("Device")
  await moveTo("device_name", "Device")
  await moveTo("device_type", "Device")
  await press("Move up: device_type")
  // A section of its own for the masked field: step 4 checks that it disappears.
  await addSection("Pay")
  await moveTo("salary", "Pay")

  // The preview follows: the four portal fields in two steps, then the ticket page without the field masked from Alice.
  const portal = page.getByTestId("preview-portal")
  await expect(portal.getByRole("listitem")).toHaveText(["Details", "Device"])
  await expect(portal.locator("input, select, textarea")).toHaveCount(2)
  await expect(portal.getByTestId("preview-short_description")).toBeVisible()
  await expect(portal.getByTestId("preview-description")).toBeVisible()
  await portal.getByRole("button", { name: "Next" }).focus()
  await page.keyboard.press("Enter")
  await expect(portal.locator("input, select, textarea")).toHaveCount(2)
  await expect(portal.getByTestId("preview-device_type")).toBeVisible()
  await expect(portal.getByTestId("preview-device_name")).toBeVisible()
  await shot(page, "step3-layout-portal-preview")
  await guard.a11y(page, "layout tab, portal preview")
  await press("Workspace")
  const workspace = page.getByTestId("preview-workspace")
  await expect(workspace).toContainText("Priority")
  await expect(workspace.getByRole("heading", { name: "Device" })).toBeVisible()
  await expect(workspace).not.toContainText(/Pay|Salary/)
  await shot(page, "step3-layout-workspace-preview")

  await press("Publish layout")
  await expect(page.getByTestId("layout-status")).toContainText(/Layout published as version \d+/)
  await noDrafting(page)
  await shot(page, "step3-layout-published")
  await guard.a11y(page, "layout tab, published")

  const saved = await read<{ layout: unknown }>(await token(ALICE), INCIDENT)
  expect(saved.layout).toMatchObject({
    pinned: ["priority"],
    sections: [
      { key: "details", fields: ["short_description", "description"] },
      { key: "device", title: "Device", fields: ["device_type", "device_name"] },
      { key: "pay", title: "Pay", fields: ["salary"] },
    ],
    portal: { steps: ["details", "device"] },
  })
  const asked = (saved.layout as { portal: { fields: string[] } }).portal.fields
  expect([...asked].sort()).toEqual(["description", "device_name", "device_type", "short_description"])
  expect(await read(b, INCIDENT), "tenant B's Incident after acme's publish").toEqual(tenantB)
})

test("step 4 (Rita): the portal asks for the four fields in two steps, and her request never shows Salary", async ({ guard }) => {
  const page = await start(guard, RITA)
  await open(page, "/portal/raise/incident")
  const form = page.getByTestId("raise-form")
  const controls = form.locator("input, select, textarea")
  await expect(page.getByTestId("step-of")).toContainText("Step 1 of 2")
  await expect(controls).toHaveCount(2)
  await expect(form).not.toContainText(/Priority|Pay|Salary/)
  await form.getByLabel(/^Short description/).fill("S55 Rita's laptop")
  await form.getByLabel(/^Description/).fill("The screen stays black.")
  await shot(page, "step4-portal-step-1")
  await guard.a11y(page, "portal step 1")
  await form.getByRole("button", { name: "Next: Device" }).focus()
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("step-of")).toContainText("Step 2 of 2")
  await expect(controls).toHaveCount(2)
  await expect(form).not.toContainText(/Priority|Pay|Salary/)
  await form.getByLabel(/^Device type/).selectOption("laptop")
  await form.getByLabel(/^Device name/).fill("LT-0417")
  await shot(page, "step4-portal-step-2")
  await guard.a11y(page, "portal step 2")
  await form.getByRole("button", { name: "Submit request" }).focus()
  await page.keyboard.press("Enter")
  const view = page.getByTestId("request-view")
  await expect(view).toContainText("LT-0417")
  await expect(view).not.toContainText("Salary")
  const raised = await read<{ data: unknown }>(await token(ALICE), `/api/v1/records/incident/${new URL(page.url()).pathname.split("/").pop()}`)
  expect(raised.data, "the stored ticket").toMatchObject({ short_description: "S55 Rita's laptop", description: "The screen stays black.", device_type: "laptop", device_name: "LT-0417" })
  await shot(page, "step4-request-raised")

  // A request of hers that does carry a salary: the portal leaves the field out.
  await open(page, `/portal/requests/incident/${await seededTicket("S55 canary ticket (Rita)")}`)
  await expect(page.getByTestId("request-details")).toContainText("S55 canary ticket (Rita)")
  await expect(view).not.toContainText("Salary")
  await shot(page, "step4-request-with-masked-salary")
  await guard.a11y(page, "request with a masked field")
  await guard.storage(page, "step 4 portal")
})

test("step 4 (ticket page): it follows the layout, without the masked Salary or its section", async ({ guard }) => {
  const id = await seededTicket("S55 canary ticket (Rita)")
  const page = await start(guard, ALICE)
  await open(page, `/workspace/tickets/incident/${id}`)
  const ticket = page.getByTestId("ticket-view")
  await expect(ticket.getByTestId("pinned-bar").getByTestId("field-priority")).toBeVisible()
  await expect(ticket.getByTestId("section-device").getByTestId("field-device_name")).toBeVisible()
  await expect(ticket.getByTestId("section-pay")).toHaveCount(0)
  await expect(ticket.getByTestId("field-salary")).toHaveCount(0)
  await expect(ticket).not.toContainText("Salary")
  await shot(page, "step4-ticket-page")
  await guard.a11y(page, "ticket page with the layout")
})

// The control for the canary: the number is stored and is served to HR, so its absence above is the mask at work.
test("step 4 (control): Hanna, in HR, does see the Salary of her own request", async ({ guard }) => {
  const page = await start(guard, HANNA, { forbidCanary: false })
  await open(page, `/portal/requests/incident/${await seededTicket("S55 canary ticket (Hanna)")}`)
  await expect(page.getByTestId("request-details")).toContainText("Salary")
  await expect(page.getByTestId("request-details")).toContainText(CANARY)
  // No screenshot: the evidence holds the canary nowhere.
})

test("tenant B: its Incident still has no layout on the Layout tab", async ({ guard }) => {
  const page = await start(guard, ADMIN_B)
  await open(page, "/admin/types/incident")
  await page.getByRole("tab", { name: "Layout" }).click()
  await expect(page.getByText("No layout yet (default order)")).toBeVisible()
  await expect(page.getByTestId("layout-tab")).not.toContainText(/device_name|device_type|salary/)
  await shot(page, "tenant-b-layout")
  await guard.a11y(page, "tenant B: layout tab")
})

test("category field: Alice places Hardware's Device model in a section of its own and publishes", async ({ guard }) => {
  type Version = { version: number; layout: unknown; schema: unknown; categories: unknown }
  const alice = await token(ALICE)
  const before = await read<Version>(alice, EQUIPMENT)
  expect(before.layout, "the equipment type has no layout to begin with").toBeNull()

  const page = await start(guard, ALICE)
  await open(page, "/admin/types/equipment_request")
  await page.getByRole("tab", { name: "Layout" }).focus()
  await page.keyboard.press("Enter")
  await expect(page.getByText("No layout yet (default order)")).toBeVisible()
  await expect(page.getByTestId("row-device_model")).toContainText("Category field")
  await page.getByRole("button", { name: "Add section", exact: true }).focus()
  await page.keyboard.press("Enter")
  await expect(page.getByRole("textbox", { name: "Section title" })).toBeFocused()
  await page.keyboard.type("Device")
  await page.keyboard.press("Enter")
  await page.getByRole("combobox", { name: "Move device_model to section", exact: true }).focus()
  await page.keyboard.press("D")
  await expect(page.getByTestId("section-device").getByTestId("row-device_model")).toBeVisible()

  // The preview follows its own category choice: the Device step is Hardware's alone.
  const portal = page.getByTestId("preview-portal")
  const choice = portal.getByTestId("preview-category").locator("select")
  await expect(choice).toHaveValue("hardware")
  await expect(portal.getByRole("listitem")).toHaveText(["Details", "Device"])
  await expect(portal.getByTestId("preview-app_name")).toHaveCount(0)
  await shot(page, "category-layout-preview-hardware")
  await choice.selectOption("software")
  await expect(portal.getByTestId("preview-app_name")).toBeVisible()
  await expect(portal.getByRole("listitem")).toHaveCount(0)
  await expect(portal.getByTestId("preview-device_model")).toHaveCount(0)
  await noDrafting(page)
  await guard.a11y(page, "layout tab, category fields")

  await page.getByRole("button", { name: "Publish layout" }).focus()
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("layout-status")).toContainText(/Layout published as version \d+/)
  // The tab starts over on what was saved: each category field is still in its section, and nothing is left to publish.
  await expect(page.getByTestId("section-device").getByTestId("row-device_model")).toBeVisible()
  await expect(page.getByTestId("section-details").getByTestId("row-app_name")).toBeVisible()
  await expect(page.getByTestId("category-blocked")).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Publish layout" })).toBeDisabled()
  await shot(page, "category-layout-published")
  await guard.a11y(page, "layout tab, category fields published")

  const saved = await read<Version>(alice, EQUIPMENT)
  expect(saved.version).toBe(before.version + 1)
  expect(saved.layout).toMatchObject({
    sections: [
      { key: "details", fields: ["short_description", "category", "app_name"] },
      { key: "device", title: "Device", fields: ["device_model"] },
    ],
    portal: { steps: ["details", "device"] },
  })
  expect({ schema: saved.schema, categories: saved.categories }, "publishing a layout changes neither the schema nor the categories").toEqual({ schema: before.schema, categories: before.categories })
  expect((await call(await token(ADMIN_B), "GET", EQUIPMENT)).status, "tenant B has no such type").toBe(404)
})

test("category field (Rita): the portal asks for Device model with Hardware, and not with Software", async ({ guard }) => {
  const page = await start(guard, RITA)
  await open(page, "/portal/raise/equipment_request")
  const form = page.getByTestId("raise-form")
  const category = form.getByLabel(/^Category/)
  const model = form.getByLabel(/^Device model/)
  const app = form.getByLabel(/^App name/)
  const toDevice = form.getByRole("button", { name: "Next: Device" })
  await form.getByLabel(/^Short description/).fill("S55 Rita's new laptop")

  // Another category first: its own field is asked for, and neither the Device step nor its field exists.
  await category.selectOption("software")
  await expect(app).toBeVisible()
  await expect(page.getByTestId("step-of")).toContainText("Step 1 of 1")
  await expect(toDevice).toHaveCount(0)
  await expect(model).toHaveCount(0)
  await expect(form).not.toContainText("Device")
  await shot(page, "category-portal-software")
  await guard.a11y(page, "portal, category Software")

  await category.selectOption("hardware")
  await expect(app).toHaveCount(0)
  await expect(page.getByTestId("step-of")).toContainText("Step 1 of 2")
  await toDevice.focus()
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("step-of")).toContainText("Step 2 of 2")
  await expect(model).toBeVisible()
  await model.fill("X1-0417")
  await shot(page, "category-portal-hardware")
  await guard.a11y(page, "portal, category Hardware")

  await form.getByRole("button", { name: "Submit request" }).focus()
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("request-view")).toContainText("X1-0417")
  const raised = await read<{ data: Record<string, unknown> }>(await token(ALICE), `/api/v1/records/equipment_request/${new URL(page.url()).pathname.split("/").pop()}`)
  expect(raised.data, "the stored ticket").toMatchObject({ category: "hardware", device_model: "X1-0417" })
  expect(raised.data, "Software's field is not stored").not.toHaveProperty("app_name")
  await shot(page, "category-request-raised")
})
