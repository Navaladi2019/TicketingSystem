// S61 (TICK-1472) on the real stack: the story's steps 1 to 4, 6 and 7 through the admin Categories tab, operated with the
// keyboard, and step 5 when the stack runs with categories off (S61_CATEGORIES_OFF=1, scripts/acceptance/s61.sh). Run by
// the console_e2e stack case in three engines and by the S61 kit, which sets S61_EVIDENCE for the screenshots. Each test
// creates its own ticket type through the API, so it runs again and beside the other engines.
import { execFileSync } from "node:child_process"
import { randomUUID } from "node:crypto"
import { mkdirSync } from "node:fs"
import { join } from "node:path"
import type { Locator, Page } from "@playwright/test"

import { call, token, userId, USERS } from "./category/seed.ts"
import { expect, test, type Guard } from "./guards/fixture.ts"
import { signInRequester } from "./portal/stack.ts"
import { ticketA11y } from "./workspace/journey.ts"

const EVIDENCE = process.env.S61_EVIDENCE
const OFF = process.env.S61_CATEGORIES_OFF === "1"
// Declared skipped, not skipped from inside: the guard fixture fails a test that starts and never signs in.
const whenOn = OFF ? test.skip : test
const whenOff = OFF ? test : test.skip
// Tenant B's administrator is not a realm seed: scripts/acceptance/s61.sh makes one (as S49's kit does) and says so here.
const whenTenantB = !OFF && process.env.S61_TENANT_B_ADMIN === "1" ? test : test.skip
const TENANT_B_ADMIN = { username: "admin@tenant-b.test", password: "dev-only-admin-b" }

const DEFINITION = {
  schema: {
    $schema: "https://json-schema.org/draft/2020-12/schema",
    type: "object",
    additionalProperties: false,
    required: ["short_description", "state"],
    properties: {
      short_description: { type: "string", title: "Short description", minLength: 1, maxLength: 160 },
      state: { type: "string", title: "State", enum: ["new", "closed"], default: "new" },
      requester: { type: "string", format: "uuid", title: "Requester" },
      category: { type: "string", title: "Category", enum: ["hardware", "software"] },
    },
  },
  fixed_columns: { state: "state", requester: "requester_id" },
  states: { initial: "new", states: ["new", "closed"], transitions: [{ from: "new", to: "closed" }] },
}

async function shot(page: Page, name: string) {
  if (!EVIDENCE) return
  mkdirSync(EVIDENCE, { recursive: true })
  await page.screenshot({ path: join(EVIDENCE, `${name}.png`), fullPage: true })
}

const letters = (n: number) => Array.from({ length: n }, () => String.fromCharCode(65 + Math.floor(Math.random() * 26))).join("")

/** A fresh type the admin reads and writes, made through the public API. */
async function makeType() {
  const admin = await token(USERS.fulfiller)
  const key = `s61_${randomUUID().slice(0, 8)}`
  let made = await call(admin, "POST", "/api/v1/entity-types", { key, name: `S61 ${key}`, number_prefix: letters(6), definition: DEFINITION })
  expect(made.status, made.text).toBe(201)
  const adminId = await userId(admin)
  made = await call(
    admin,
    "PUT",
    `/api/v1/entity-types/${key}/access`,
    { rules: { format: 2, conditions: [], policies: [{ name: "s61_fulfiller", ops: ["read", "write", "internal"], when: { member_of: { users: [adminId] } } }] }, masks: [] },
    { "if-match": 'W/"0"' },
  )
  expect(made.status, made.text).toBe(200)
  return { key, admin }
}

async function signIn(guard: Guard, user: { username: string; password: string }) {
  const res = await guard.page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
  await signInRequester(guard.page, user)
  // As category-stack.spec.ts: let the portal home finish before leaving it.
  await guard.page.waitForLoadState("networkidle")
}

// Keyboard alone on the screens under test: focus, then a key. No pointer events.
async function press(target: Locator, key = "Enter") {
  await expect(target).toBeEnabled()
  await target.focus()
  await expect(target).toBeFocused()
  await target.press(key)
}
async function type(page: Page, target: Locator, text: string) {
  await target.focus()
  await expect(target).toBeFocused()
  await page.keyboard.press("ControlOrMeta+A")
  await page.keyboard.type(text)
}
/** A closed select's type-ahead is Chromium's; the other engines can only choose through the list. */
async function choose(target: Locator, value: string, typed: string, browserName: string) {
  await target.focus()
  await expect(target).toBeFocused()
  if (browserName === "chromium") await target.page().keyboard.type(typed)
  else await target.selectOption(value)
  await expect(target).toHaveValue(value)
}

const rail = (page: Page, name: string) => page.getByRole("button", { name: new RegExp(`^${name}\\b`) })
const category = (page: Page) => page.getByTestId("raise-form").getByLabel(/^Category/)
const ticketCategory = (page: Page) => page.getByTestId("ticket-view").getByLabel(/^Category/)
const publishButton = (page: Page) => page.getByTestId("categories-tab").getByRole("button", { name: "Publish new version" })

async function openTab(page: Page, key: string) {
  await page.goto(`/admin/types/${key}`)
  await press(page.getByRole("tab", { name: "Categories" }))
  await expect(page.getByTestId("categories-tab")).toBeVisible()
}

async function publish(page: Page, admin: string, key: string) {
  const version = async () => ((await call(admin, "GET", `/api/v1/entity-types/${key}`)).body as { version: number }).version
  const before = await version()
  const done = page.waitForResponse((r) => r.request().method() === "POST" && r.url().endsWith(`/entity-types/${key}/versions`))
  await press(publishButton(page))
  expect((await done).status()).toBe(201)
  expect(await version()).toBe(before + 1)
  // The tab reloads from the new version.
  await expect(publishButton(page)).toBeEnabled()
  await expect(page.getByTestId("categories-tab")).toBeVisible()
}

/** The operator's side of step 5: nava-core recreated with categories on. Only the kit gets here, never CI. */
function turnCategoriesOn() {
  execFileSync("docker", ["compose", "up", "-d", "--wait", "--no-build", "nava-core"], {
    cwd: join(import.meta.dirname, "../.."),
    env: { ...process.env, NAVA_CATEGORIES_ENABLED: "true" },
    stdio: "pipe",
    timeout: 180_000,
  })
}

async function addField(page: Page, key: string) {
  await type(page, page.getByLabel("Field key"), key)
  await press(page.getByRole("button", { name: "Add field", exact: true }))
}

async function makeRequired(page: Page, field: string) {
  await press(page.getByRole("button", { name: `Edit ${field}` }))
  const box = page.getByTestId(`field-${field}`).getByRole("checkbox", { name: "Required" })
  await press(box, "Space")
  await expect(box).toBeChecked()
}

async function openNew(page: Page, key: string) {
  await page.goto(`/workspace/new?create=${key}`)
  await expect(category(page)).toBeVisible()
}

async function openTicket(page: Page, key: string, id: string) {
  await page.goto(`/workspace/tickets/${key}/${id}`)
  await expect(page.getByTestId("ticket-view")).toBeVisible()
}

async function raise(page: Page, key: string, fill: () => Promise<void>) {
  await openNew(page, key)
  await type(page, page.getByLabel(/^Short description/), `S61 ${Date.now()}`)
  await fill()
  await press(page.getByRole("button", { name: "Submit request" }))
  await expect(page.getByTestId("ticket-view")).toBeVisible()
  return (await page.getByTestId("ticket-view").getAttribute("data-ticket-id"))!
}

test.describe("S61", () => {
  whenOn("story steps 1 to 4 and 7: set up, add, retire, refusals, lock", async ({ guard, browserName }) => {
    test.setTimeout(360_000)
    const { page } = guard
    const { key, admin } = await makeType()
    await signIn(guard, USERS.fulfiller)

    // Step 1: choose the selector, give two values their own fields, one required, publish.
    await openTab(page, key)
    await guard.a11y(page, "S61 no selector chosen")
    await choose(page.getByLabel("Category selector"), "category", "Category", browserName)
    await addField(page, "device_model")
    await makeRequired(page, "device_model")
    await press(rail(page, "software"))
    await addField(page, "app_name")
    // Once a field was typed into, Firefox crashes in axe on this tab as it does on the ticket page: ticketA11y.
    await ticketA11y(guard, page, "S61 first setup")
    await shot(page, "step1-setup")
    await publish(page, admin, key)
    await ticketA11y(guard, page, "S61 published")
    await shot(page, "step1-published")

    await openNew(page, key)
    await choose(category(page), "hardware", "h", browserName)
    await expect(page.getByLabel(/^device_model/)).toBeVisible()
    await type(page, page.getByLabel(/^Short description/), `S61 ${Date.now()}`)
    await press(page.getByRole("button", { name: "Submit request" }))
    await expect(page.getByText("This field is required.")).toBeVisible()
    await shot(page, "step1-new-form-asks")
    await type(page, page.getByLabel(/^device_model/), "X1")
    await press(page.getByRole("button", { name: "Submit request" }))
    await expect(page.getByTestId("ticket-view")).toBeVisible()
    const hardware = (await page.getByTestId("ticket-view").getAttribute("data-ticket-id"))!
    const uncategorised = await raise(page, key, async () => {})

    // Step 2: a third category is a new drop-down value and its fields in one publish.
    await openTab(page, key)
    await type(page, page.getByRole("textbox", { name: "Add category" }), "network")
    await page.keyboard.press("Enter")
    await addField(page, "vlan")
    await shot(page, "step2-add-network")
    await publish(page, admin, key)
    await openNew(page, key)
    await choose(category(page), "network", "n", browserName)
    await expect(page.getByLabel(/^vlan/)).toBeVisible()

    // Step 3: retire and publish; New no longer offers it, a ticket already in it can still be edited.
    await openTab(page, key)
    await press(rail(page, "hardware"))
    await press(page.getByRole("button", { name: "Retire hardware" }))
    await shot(page, "step3-retired")
    await ticketA11y(guard, page, "S61 retired category")
    await publish(page, admin, key)
    await openNew(page, key)
    await expect(category(page).locator("option", { hasText: "hardware" })).toHaveCount(0)
    await openTicket(page, key, hardware)
    const model = page.getByTestId("ticket-view").getByLabel(/^device_model/)
    await type(page, model, "X2")
    await page.keyboard.press("Tab")
    await expect(page.getByTestId("ticket-toast")).toContainText("Saved")
    await shot(page, "step3-retired-ticket-edited")
    await openTab(page, key)
    await press(rail(page, "hardware"))
    await press(page.getByRole("button", { name: "Bring back hardware" }))
    await publish(page, admin, key)
    await openNew(page, key)
    await expect(category(page).locator("option", { hasText: "hardware" })).toHaveCount(1)

    // Step 4: refusals. A shared field's name is refused on the field, and nothing is saved.
    await openTab(page, key)
    await press(rail(page, "software"))
    await type(page, page.getByLabel("Field key"), "short_description")
    await expect(page.getByText('"short_description" is already a shared field on this ticket type.')).toBeVisible()
    await expect(page.getByRole("button", { name: "Add field", exact: true })).toBeDisabled()
    await shot(page, "step4-shared-name")
    await ticketA11y(guard, page, "S61 refusal on a field")
    // A published category offers no delete of it or its fields, and no type change, and says why.
    await press(page.getByRole("button", { name: "Edit app_name" }))
    const field = page.getByTestId("field-app_name")
    await expect(page.getByRole("button", { name: /^Remove / })).toHaveCount(0)
    await expect(field.getByRole("combobox")).toHaveCount(0)
    await expect(field).toContainText("Published fields can't be retired or deleted.")
    await expect(page.getByText("Published categories and fields can't be deleted")).toBeVisible()
    await shot(page, "step4-published-locked")
    // Another admin publishes meanwhile: the screen says so, keeps what was typed, and offers the newer version.
    await type(page, page.getByRole("textbox", { name: "Add category" }), "printers")
    await page.keyboard.press("Enter")
    // Leaving with unpublished edits asks first.
    await press(page.getByTestId("categories-tab").getByRole("link", { name: "Access rules" }))
    await expect(page.getByTestId("leave-dialog")).toContainText("Leave without publishing?")
    await shot(page, "step4-leave-prompt")
    await ticketA11y(guard, page, "S61 leave prompt")
    await press(page.getByRole("button", { name: "Stay and keep editing" }))
    await expect(rail(page, "printers")).toBeVisible()
    const current = await call(admin, "GET", `/api/v1/entity-types/${key}`)
    const v = current.body as { schema: unknown; fixed_columns: unknown; states: unknown; categories: unknown }
    const other = await call(
      admin,
      "POST",
      `/api/v1/entity-types/${key}/versions`,
      { definition: { schema: v.schema, fixed_columns: v.fixed_columns, states: v.states, categories: v.categories } },
      { "if-match": current.etag! },
    )
    expect(other.status, other.text).toBe(201)
    await press(publishButton(page))
    await expect(page.getByTestId("conflict")).toBeVisible()
    await expect(rail(page, "printers")).toBeVisible()
    await shot(page, "step4-conflict")
    await ticketA11y(guard, page, "S61 conflict")
    await press(page.getByRole("button", { name: "Load the latest version" }))
    await expect(page.getByTestId("conflict")).toHaveCount(0)
    await expect(rail(page, "printers")).toHaveCount(0)

    // Step 7: lock switch off, publish: a ticket with a category shows it read-only, one without can still be given one.
    const lock = page.getByRole("switch")
    await press(lock, "Space")
    await expect(lock).toHaveAttribute("aria-checked", "false")
    await shot(page, "step7-lock-off")
    await publish(page, admin, key)
    await openTicket(page, key, hardware)
    await expect(ticketCategory(page)).toBeDisabled()
    await expect(page.getByText("The category can't be changed after it is set.")).toBeVisible()
    await ticketA11y(guard, page, "S61 ticket, category locked")
    await shot(page, "step7-ticket-locked")
    await openTicket(page, key, uncategorised)
    await choose(ticketCategory(page), "software", "s", browserName)
    await expect(page.getByTestId("ticket-toast")).toContainText("Saved")
    await openTab(page, key)
    await press(page.getByRole("switch"), "Space")
    await expect(page.getByRole("switch")).toHaveAttribute("aria-checked", "true")
    await publish(page, admin, key)
    await openTicket(page, key, hardware)
    await expect(ticketCategory(page)).toBeEnabled()
    await choose(ticketCategory(page), "network", "n", browserName)
    await expect(page.getByTestId("ticket-toast")).toContainText("Saved")
    await guard.storage(page, "S61 journey end")
  })

  whenOff("story step 5: with categories off, publishing says they are not turned on; once they are, the same Publish works", async ({ guard, browserName }) => {
    test.setTimeout(300_000)
    const { page } = guard
    const { key, admin } = await makeType()
    await signIn(guard, USERS.fulfiller)
    await openTab(page, key)
    await choose(page.getByLabel("Category selector"), "category", "Category", browserName)
    await addField(page, "device_model")
    const sent = page.waitForRequest((r) => r.method() === "POST" && r.url().endsWith(`/entity-types/${key}/versions`))
    await press(publishButton(page))
    const refusedKey = (await sent).headers()["idempotency-key"]
    expect(refusedKey).toBeTruthy()
    await expect(page.getByTestId("publish-errors")).toContainText("Categories are not turned on for this installation")
    await expect(page.getByTestId("field-device_model")).toBeVisible()
    await guard.a11y(page, "S61 categories not enabled")
    await shot(page, "step5-not-enabled")
    expect(((await call(admin, "GET", `/api/v1/entity-types/${key}`)).body as { version: number }).version).toBe(1)

    // TICK-1473: the server replays a stored refusal for its Idempotency-Key, so pressing Publish again, with no edit and
    // no reload, must send a new one.
    turnCategoriesOn()
    const again = page.waitForRequest((r) => r.method() === "POST" && r.url().endsWith(`/entity-types/${key}/versions`))
    await publish(page, admin, key)
    expect((await again).headers()["idempotency-key"]).not.toBe(refusedKey)
    await expect(page.getByTestId("publish-errors")).toHaveCount(0)
    await expect(page.getByTestId("field-device_model").or(page.getByRole("button", { name: "Edit device_model" })).first()).toBeVisible()
    await shot(page, "step5-published-after-on")
  })

  whenTenantB("isolation: tenant B's administrator gets no tenant A type and cannot publish to it", async ({ guard }) => {
    test.setTimeout(120_000)
    const { page } = guard
    const { key, admin } = await makeType()
    const b = await token(TENANT_B_ADMIN)
    expect((await call(b, "GET", "/api/v1/entity-types/incident")).status, "the control: tenant B has its own types").toBe(200)
    const before = await call(admin, "GET", `/api/v1/entity-types/${key}`)
    const read = await call(b, "GET", `/api/v1/entity-types/${key}`)
    expect(read.status, read.text).toBe(404)
    const publish = await call(b, "POST", `/api/v1/entity-types/${key}/versions`, { definition: DEFINITION }, { "if-match": before.etag! })
    expect(publish.status, publish.text).toBe(404)
    const after = await call(admin, "GET", `/api/v1/entity-types/${key}`)
    expect(after.etag).toBe(before.etag)
    expect((after.body as { version: number }).version).toBe(1)
    await signIn(guard, TENANT_B_ADMIN)
    await page.goto(`/admin/types/${key}`)
    await expect(page.getByTestId("state-not-found")).toBeVisible()
    await expect(page.getByRole("tab", { name: "Categories" })).toHaveCount(0)
    await guard.a11y(page, "S61 tenant B")
    await shot(page, "isolation-tenant-b")
  })

  whenOn("story step 6: a non-admin gets permission-denied", async ({ guard }) => {
    test.setTimeout(120_000)
    const { page } = guard
    const { key } = await makeType()
    await signIn(guard, USERS.requester)
    await page.goto(`/admin/types/${key}`)
    await expect(page.getByTestId("state-forbidden")).toBeVisible()
    await expect(page.getByRole("tab", { name: "Categories" })).toHaveCount(0)
    await guard.a11y(page, "S61 non-admin")
    await shot(page, "step6-forbidden")
  })
})
