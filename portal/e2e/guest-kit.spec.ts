// S72's acceptance kit (TICK-1507, TICK-1728): the story's four points on a running stack with tenants A and B, on
// the support page and in the staff console. Run by scripts/acceptance/s72.sh (docs/acceptance/S72/README.md).
//   npx playwright test --project s72-kit-chromium --project s72-kit-firefox
// Set-up goes through the public API. One run makes 7 code lookups from one network, and the limit is 10 an hour:
// the script restarts nava-portal before each run.
import { expect, test, type BrowserContext, type Page } from "@playwright/test"

import { A, adminToken, B, json, mails, newCode, site, supportAddress, unique, type Tenant } from "./company-kit"

const env = (name: string, fallback: string) => process.env[name] ?? fallback
const CORE = env("S72_CORE_URL", "http://127.0.0.1:18080")
/** The console's sign-in returns to the origin it registered: localhost, not 127.0.0.1. */
const CONSOLE = env("S72_CONSOLE_URL", "http://localhost:18080")
const SHOTS = env("S72_EVIDENCE", "test-results/evidence")
const STAFF = { username: "admin@tenant-a.test", password: "dev-only-admin-a" }
const SHOWN = /[0-9A-Z]{4}-[0-9A-Z]{4}-[0-9A-Z]{4}/
const WRONG = "We couldn't open a ticket with this code."
const ENDED = "Your session has ended. Enter your ticket code to open your ticket again."

async function guestsOn(t: Tenant) {
  const token = await adminToken(t)
  const url = `${CORE}/api/v1/tenant/settings/external-access`
  const { etag } = await json(url, { token })
  await json(url, {
    token,
    method: "PUT",
    headers: { "If-Match": etag, "Idempotency-Key": unique("s72-on") },
    data: {
      enabled: true,
      methods: { email: true, oidc: false, guest: true },
      registration: "invite_only",
      types: { incident: { read: ["short_description", "description", "state", "requester"], write: ["short_description", "description"] } },
      support: { name: "Support", contact: "help@tenant.example" },
    },
  })
}

const h1 = (page: Page, name: string) => expect(page.getByRole("heading", { level: 1, name })).toBeVisible({ timeout: 60_000 })
const storages = (page: Page) => page.evaluate(() => JSON.stringify([{ ...window.localStorage }, { ...window.sessionStorage }, window.location.href]))
const plain = (code: string) => code.replaceAll("-", "")

async function openWithCode(page: Page, t: Tenant, code: string) {
  await page.goto(`${site(t)}/portal/guest/open`)
  await page.getByLabel("Ticket code", { exact: true }).fill(code)
  await page.getByRole("button", { name: "Open ticket" }).click()
}

const refused = (page: Page) => expect(page.getByRole("alert").or(page.locator("#ticket-code-error"))).toContainText(WRONG, { timeout: 60_000 })

/** The status of a GET made by the support page's own session. */
// The browser holds the session cookie, so the request is the page's own.
// eslint-disable-next-line no-restricted-globals
const asGuest = (page: Page, path: string) => page.evaluate(async (p) => (await fetch(p, { credentials: "same-origin" })).status, path)

/** Opens a ticket in the console. A full load signs in again: Keycloak shows its form only while it has no session. */
async function openInConsole(page: Page, id: string) {
  await page.goto(`${CONSOLE}/workspace/tickets/incident/${id}`)
  const view = page.getByTestId("ticket-view")
  await expect(view.or(page.locator("#username"))).toBeVisible({ timeout: 60_000 })
  if (await view.isVisible()) return
  await page.locator("#username").fill(STAFF.username)
  if (!(await page.locator("#password").isVisible())) await page.locator("#kc-login").click()
  await page.locator("#password").fill(STAFF.password)
  await page.locator("#kc-login").click()
  await expect(view).toBeVisible({ timeout: 60_000 })
}

/** "Replace ticket code", then "Replace code". */
async function replaceCode(page: Page) {
  await page.getByRole("button", { name: "Replace ticket code" }).click()
  await page.getByRole("dialog").getByRole("button", { name: "Replace code" }).click()
}

test("S72: the four points of the story, on the support page and in the console", async ({ browser }, info) => {
  test.setTimeout(600_000)
  const run = `${info.project.name}-${Date.now()}`
  const shot = (page: Page, name: string) => page.screenshot({ path: `${SHOTS}/${info.project.name}-${name}.png`, fullPage: true })
  const addresses: string[] = []
  const violations: string[] = []
  const contexts: BrowserContext[] = []
  const newPage = async () => {
    const context = await browser.newContext()
    contexts.push(context)
    context.on("request", (r) => addresses.push(r.url()))
    context.on("console", (m) => {
      if (/content security policy/i.test(m.text())) violations.push(m.text())
    })
    return context.newPage()
  }

  await supportAddress(A)
  await supportAddress(B)
  await guestsOn(A)
  await guestsOn(B)
  const admin = await adminToken(A)
  const records = `${CORE}/api/v1/records/incident`
  const createdBy = async (requester: string, summary: string) =>
    (await json(records, { token: admin, method: "POST", headers: { "Idempotency-Key": unique("s72-second") }, data: { data: { short_description: summary, requester } } })).data as { id: string; number: string }

  const guest = await newPage()
  const summary = `S72 kit ${run}: parcel damaged`
  let code = ""
  /** Every code this run saw: none may reach an address. */
  const codes: string[] = []

  await test.step("point 2: a ticket that failed to save never shows a code", async () => {
    // The create fails in transit twice: once before it reaches the server, once after the server has saved it.
    let creates = 0
    await guest.route("**/api/v1/records/incident", async (route) => {
      if (route.request().method() !== "POST") return route.continue()
      creates++
      if (creates === 1) return route.abort("failed")
      if (creates === 2) {
        const saved = await route.fetch()
        expect(saved.status()).toBe(201)
        return route.abort("failed")
      }
      return route.continue()
    })
    await guest.goto(`${site(A)}/portal/`)
    await guest.getByRole("link", { name: "Continue without email" }).click()
    await h1(guest, "Raise a ticket")
    await guest.getByLabel(/short.?description/i).fill(summary)
    for (const attempt of [1, 2]) {
      await guest.getByRole("button", { name: "Submit ticket" }).click()
      await expect(guest.getByRole("alert")).toContainText("you don't have a ticket code yet", { timeout: 60_000 })
      await expect.poll(() => creates).toBe(attempt)
      expect(await guest.locator("body").innerText()).not.toMatch(SHOWN)
      expect(await storages(guest)).not.toMatch(SHOWN)
    }
    await shot(guest, "could-not-save")
    await guest.getByRole("button", { name: "Submit ticket" }).click()
    await h1(guest, "Keep your ticket code")
    await guest.unroute("**/api/v1/records/incident")
    code = (await guest.getByRole("img").textContent())!.trim()
    expect(code).toMatch(SHOWN)
    codes.push(code)
    expect(await storages(guest)).not.toContain(code)
    await guest.getByRole("button", { name: "I've kept it, open my ticket" }).click()
    await h1(guest, summary)
  })

  const ticketID = guest.url().split("/").pop()!
  const first = (await json(`${records}/${ticketID}`, { token: admin })).data as { number: string; data: { requester: string } }
  // One ticket, though the server saved it before the page heard back.
  const listed = (await json(`${records}?limit=100`, { token: admin })).data.items as { data: { short_description?: string } }[]
  const mine = listed.filter((r) => r.data.short_description === summary)
  expect(mine).toHaveLength(1)
  // Staff name the guest on a second ticket (E4).
  const second = await createdBy(first.data.requester, `S72 kit ${run}: second`)

  await test.step("point 1: the code opens that ticket and no other, and a wrong code is refused", async () => {
    await guest.getByRole("button", { name: "Sign out" }).click()
    await h1(guest, "Sign in to support")
    await openWithCode(guest, A, "0000-0000-0000")
    await refused(guest)
    // Tenant B knows nothing of it.
    const atB = await newPage()
    await openWithCode(atB, B, code)
    await refused(atB)
    await openWithCode(guest, A, code)
    await h1(guest, summary)
    await expect(guest.locator("body")).not.toContainText(second.number)
    expect(await asGuest(guest, `/api/v1/records/incident/${ticketID}`)).toBe(200)
    expect(await asGuest(guest, `/api/v1/records/incident/${second.id}`)).toBe(404)
    await shot(guest, "guest-ticket")
  })

  await test.step("point 3: staff replace a lost code, and the old one stops working", async () => {
    const staff = await newPage()
    // On the second ticket that names the guest there is no code to replace, and the first one's still works.
    await openInConsole(staff, second.id)
    await replaceCode(staff)
    await expect(staff.getByRole("dialog")).toContainText(`${second.number} has no ticket code`)
    await shot(staff, "not-a-guest")
    await staff.getByRole("dialog").getByRole("button", { name: "Close" }).click()
    expect(await asGuest(guest, `/api/v1/records/incident/${ticketID}`)).toBe(200)

    // Through the API: the new code is in the first answer only.
    const url = `${records}/${ticketID}/guest-code`
    const again = { token: admin, method: "POST", headers: { "Idempotency-Key": unique("s72-reissue") } }
    const byApi = (await json(url, { ...again, expect: [201] })).data.code as string
    expect((await json(url, { ...again, expect: [409] })).data.code).toBe("code_already_issued")

    // The guest's open session stopped with the old code.
    await guest.getByLabel("Your reply").fill("Any news?")
    await guest.getByRole("button", { name: "Send reply" }).click()
    await expect(guest.getByText(ENDED)).toBeVisible({ timeout: 60_000 })
    await shot(guest, "session-ended")

    // In the console.
    await openInConsole(staff, ticketID)
    await replaceCode(staff)
    const dialog = staff.getByRole("dialog")
    await expect(dialog).toContainText(`New ticket code for ${first.number}`)
    const fresh = (await dialog.getByRole("img").textContent())!.trim()
    expect(fresh).toMatch(SHOWN)
    expect([plain(code), byApi]).not.toContain(plain(fresh))
    codes.push(byApi, fresh)
    await shot(staff, "new-code")
    await staff.keyboard.press("Escape")
    await expect(dialog).toContainText(fresh)
    await dialog.getByRole("button", { name: "Done" }).click()
    await expect(staff.getByRole("dialog")).toHaveCount(0)
    const page = await staff.content()
    for (const form of [fresh, plain(fresh)]) {
      expect(page).not.toContain(form)
      expect(await storages(staff)).not.toContain(form)
    }

    // The guest's first code and the one the API gave are both dead.
    for (const old of [code, byApi]) {
      await openWithCode(guest, A, old)
      await refused(guest)
    }
    await openWithCode(guest, A, fresh)
    await h1(guest, summary)
    code = fresh
    await guest.getByRole("button", { name: "Sign out" }).click()
    await h1(guest, "Sign in to support")
  })

  await test.step("point 4: a signed-in person claims the ticket; it moves once and the code stops", async () => {
    const email = `claim-${run}@customer.example`
    await json(`${CORE}/api/v1/external-invitations`, { token: admin, method: "POST", headers: { "Idempotency-Key": unique("s72-invite") }, data: { email } })
    const customer = await newPage()
    await customer.goto(`${site(A)}/portal/`)
    await customer.getByLabel("Email address").fill(email)
    const before = (await mails(email)).length
    await customer.getByRole("button", { name: "Send code" }).click()
    await h1(customer, "Enter your code")
    await customer.getByLabel("Code").fill(await newCode(email, before))
    await customer.getByRole("button", { name: "Sign in" }).click()
    await h1(customer, "My tickets")
    const claim = async () => {
      await customer.goto(`${site(A)}/portal/`)
      await customer.getByRole("link", { name: "Add it with its ticket code" }).click()
      await customer.getByLabel("Ticket code", { exact: true }).fill(code)
      await customer.getByRole("button", { name: "Move to my account" }).click()
    }
    await claim()
    await h1(customer, "Ticket moved to your account")
    await shot(customer, "claimed")
    await customer.getByRole("link", { name: "Open ticket" }).click()
    await h1(customer, summary)
    await claim()
    await expect(customer.locator("body")).toContainText("We couldn't find a ticket with this code.", { timeout: 60_000 })
    await openWithCode(guest, A, code)
    await refused(guest)
  })

  expect(codes).toHaveLength(3)
  const forms = codes.flatMap((c) => [c, plain(c)])
  expect(addresses.filter((a) => forms.some((c) => a.includes(c)))).toEqual([])
  expect(violations).toEqual([])
  for (const context of contexts) await context.close()
})
