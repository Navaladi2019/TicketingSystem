// S60 (TICK-1467, ADR-015 D11) on the real stack: the CI-C8 category journey and the story's acceptance steps 1 to 5
// (step 6, the widget, is the widget's tests). Run by the console_e2e stack case in three engines, and by the S60 kit
// (scripts/acceptance/s60.sh), which sets S60_EVIDENCE for the screenshots. Seeds itself: category/seed.ts.
import { mkdirSync } from "node:fs"
import { join } from "node:path"
import type { Page } from "@playwright/test"

import { call, seedCategoryType, TENANT_B_USER, token, TYPE, USERS, userId, type User } from "./category/seed.ts"
import { expect, test, type Guard } from "./guards/fixture.ts"
import { countCreates } from "./portal/journey.ts"
import { signInRequester } from "./portal/stack.ts"
import { countPatches, ticketA11y } from "./workspace/journey.ts"

const EVIDENCE = process.env.S60_EVIDENCE
const RECORDS = `/api/v1/records/${TYPE}`

test.beforeAll(async () => {
  await seedCategoryType()
})

async function shot(page: Page, name: string) {
  if (!EVIDENCE) return
  mkdirSync(EVIDENCE, { recursive: true })
  await page.screenshot({ path: join(EVIDENCE, `${name}.png`), fullPage: true })
}

async function signIn(guard: Guard, user: User) {
  const res = await guard.page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
  await signInRequester(guard.page, user)
  // Every test leaves the portal home next. WebKit reports a request cut short by that navigation as a page error
  // ("due to access control checks"), so let the home's own requests finish first.
  await guard.page.waitForLoadState("networkidle")
}

// "(required)" follows the label of a required field, so the names are matched from their start.
const category = (page: Page) => page.getByLabel(/^Category/)
const model = (page: Page) => page.getByLabel(/^Device model/)
const app = (page: Page) => page.getByLabel(/^App name/)
const live = (page: Page) => page.getByTestId("category-live")

test("CI-C8 categories (stack): Hardware, error, fill in, save, Software, save, Hardware, the value is back", async ({ guard }) => {
  test.setTimeout(180_000)
  const { page } = guard
  const creates = countCreates(page, TYPE)
  const patches = countPatches(page)
  const device = `X1-${Date.now()}`
  await signIn(guard, USERS.fulfiller)
  await page.goto(`/workspace/new?create=${TYPE}`)
  await expect(page.getByTestId("raise-form")).toBeVisible()
  await expect(model(page)).toHaveCount(0)
  await page.getByLabel(/^Short description/).fill(`S60 journey ${Date.now()}`)

  await category(page).focus()
  await category(page).selectOption("hardware")
  await expect(model(page)).toBeVisible()
  await expect(category(page)).toBeFocused()
  await expect(live(page)).toContainText("Device model")
  await page.getByRole("button", { name: "Submit request" }).click()
  await expect(page.getByText("This field is required.")).toBeVisible()
  await expect(model(page)).toHaveAttribute("aria-invalid", "true")
  expect(creates(), "nothing is sent without the required field").toBe(0)
  await guard.a11y(page, "S60 create, required category field missing")
  await shot(page, "journey-1-required")

  await model(page).fill(device)
  await page.getByRole("button", { name: "Submit request" }).click()
  await expect(page.getByTestId("ticket-view")).toBeVisible()
  await expect(model(page)).toHaveValue(device)
  await shot(page, "journey-2-saved-hardware")

  // App name is required for Software, so the server refuses the change until it is filled in (ADR-015 D4).
  await category(page).selectOption("software")
  await expect(app(page)).toHaveAttribute("aria-invalid", "true")
  await expect(model(page)).toHaveCount(0)
  await ticketA11y(guard, page, "S60 ticket, category change waiting for App name")
  await shot(page, "journey-3-software-required")
  await app(page).fill("Mail")
  await app(page).blur()
  await expect(page.getByTestId("ticket-toast")).toContainText("Saved")
  await expect(app(page)).toHaveValue("Mail")
  await expect(app(page)).not.toHaveAttribute("aria-invalid", "true")
  await shot(page, "journey-4-saved-software")

  const before = patches()
  await category(page).selectOption("hardware")
  await expect(model(page)).toHaveValue(device)
  await expect(app(page)).toHaveCount(0)
  expect(patches() - before, "one save: the server restores the value").toBe(1)
  await ticketA11y(guard, page, "S60 ticket, back to Hardware")
  await shot(page, "journey-5-hardware-again")
  await guard.storage(page, "S60 journey end")
})

test("AC1, AC3 portal: fields follow the category, by keyboard in Chromium; a hidden value is not sent", async ({ guard, browserName }) => {
  test.setTimeout(120_000)
  const { page } = guard
  await signIn(guard, USERS.requester)
  await page.goto(`/portal/raise/${TYPE}`)
  await page.getByLabel(/^Short description/).fill(`S60 portal ${Date.now()}`)
  await category(page).focus()
  // Type-ahead on a closed select is Chromium's; the other engines open the list.
  if (browserName === "chromium") await page.keyboard.type("h")
  else await category(page).selectOption("hardware")
  await expect(category(page)).toHaveValue("hardware")
  await expect(model(page)).toBeVisible()
  await expect(live(page)).toContainText("Device model")
  await shot(page, "ac1-portal-hardware")
  await model(page).fill("typed, then hidden")
  await category(page).selectOption("software")
  await expect(model(page)).toHaveCount(0)
  await expect(live(page)).toContainText("App name")
  await app(page).fill("Mail")
  await guard.a11y(page, "S60 portal raise, Software")
  await page.getByRole("button", { name: "Submit request" }).click()
  await expect(page.getByTestId("request-view")).toContainText("App name")
  // What the server stored is what was sent: Chromium does not always give a request's body back, so ask the API.
  const id = page.url().split("/").pop()!
  const stored = await call(await token(USERS.fulfiller), "GET", `${RECORDS}/${id}`)
  expect(stored.status, stored.text).toBe(200)
  expect((stored.body as { data: Record<string, unknown> }).data).toMatchObject({ category: "software", app_name: "Mail" })
  expect((stored.body as { data: Record<string, unknown> }).data).not.toHaveProperty("device_model")
  await shot(page, "ac3-portal-software-saved")
})

test("AC2 API: Hardware without Device model is a 422 on that field and nothing is saved", async () => {
  const admin = await token(USERS.fulfiller)
  const title = `S60 refused ${Date.now()}`
  const refused = await call(admin, "POST", RECORDS, { data: { short_description: title, category: "hardware" } })
  expect(refused.status, refused.text).toBe(422)
  expect(refused.text).toContain("/data/device_model")
  const list = await call(admin, "GET", `${RECORDS}?limit=100`)
  expect(list.status, list.text).toBe(200)
  expect(list.text).not.toContain(title)
})

for (const [name, user, hidden, labels] of [
  ["Category", USERS.noCategory, ["category", "device_model", "app_name"], /Category|Device model|App name/],
  ["Device model", USERS.noDeviceModel, ["device_model"], /Device model/],
] as const) {
  test(`AC5: a user who may not read ${name} sees no such field, on the form, the ticket or the network`, async ({ guard }) => {
    test.setTimeout(120_000)
    const { page } = guard
    const admin = await token(USERS.fulfiller)
    const secret = `S60-SECRET-${Date.now()}`
    const made = await call(admin, "POST", RECORDS, { data: { short_description: `S60 masked ${Date.now()}`, category: "hardware", device_model: secret, requester: await userId(await token(user)) } })
    expect(made.status, made.text).toBe(201)
    // Read in the route handler, before the page can navigate away: a body read afterwards is gone.
    // The type's capabilities are read too. Its definition (`GET /entity-types/{key}`: schema, form_schema, categories) is
    // configuration, as `schema` is for every type, and is exempt: whether a masked user may get it is the security review's.
    const bodies: string[] = []
    const capabilities: string[] = []
    await page.route("**/api/v1/records/**", async (route) => {
      const res = await route.fetch()
      bodies.push(await res.text())
      await route.fulfill({ response: res })
    })
    await page.route(`**/api/v1/entity-types/${TYPE}/capabilities`, async (route) => {
      const res = await route.fetch()
      capabilities.push(await res.text())
      await route.fulfill({ response: res })
    })
    const check = async (where: string) => {
      await page.waitForLoadState("networkidle")
      const html = await page.locator("html").evaluate((e) => e.outerHTML)
      expect(html, `${where}: the value`).not.toContain(secret)
      expect(await page.locator("main main").innerText(), `${where}: the labels`).not.toMatch(labels)
      for (const body of bodies) {
        expect(body, `${where}: the value in a record response`).not.toContain(secret)
        for (const key of hidden) expect(body, `${where}: ${key} in a record response`).not.toMatch(new RegExp(`"${key}"|/data/${key}`))
      }
    }
    await signIn(guard, user)
    await page.goto(`/portal/raise/${TYPE}`)
    await expect(page.getByLabel(/^Short description/)).toBeVisible()
    if (name === "Device model") {
      await category(page).selectOption("hardware")
      await expect(category(page)).toHaveValue("hardware")
    }
    await check("raise form")
    expect(capabilities.length, "the capabilities were read").toBeGreaterThan(0)
    for (const body of capabilities) {
      for (const key of hidden) expect(body, `capabilities name ${key}`).not.toContain(`"${key}"`)
      expect(body, "the control: the shared fields are listed").toContain('"short_description"')
    }
    await page.goto(`/portal/requests/${TYPE}/${(made.body as { id: string }).id}`)
    await expect(page.getByTestId("request-details")).toContainText("S60 masked") // the control: the ticket loaded
    await expect(page.getByTestId("request-history")).toBeVisible()
    await page.waitForLoadState("networkidle")
    expect(bodies.length, "record responses were read").toBeGreaterThan(0)
    await check("request view")
    await shot(page, `ac5-no-${hidden[0]}`)
  })
}

test("isolation: tenant B's user gets no such type, no form and no category field", async ({ guard }) => {
  test.setTimeout(120_000)
  const { page } = guard
  const bob = await token(TENANT_B_USER)
  const own = await call(bob, "GET", "/api/v1/entity-types/incident")
  expect(own.status, "the control: tenant B has its own types").toBe(200)
  const other = await call(bob, "GET", `/api/v1/entity-types/${TYPE}`)
  expect(other.status, other.text).toBe(404)
  await signIn(guard, TENANT_B_USER)
  await page.goto(`/portal/raise/${TYPE}`)
  await expect(page.getByTestId("raise-no-type").or(page.getByTestId("state-not-found"))).toBeVisible()
  await expect(page.getByTestId("raise-form")).toHaveCount(0)
  await expect(page.getByLabel(/^Short description/)).toHaveCount(0)
  expect(await page.locator("main main").innerText()).not.toMatch(/Device model|App name|Category/)
  await shot(page, "isolation-tenant-b")
})
