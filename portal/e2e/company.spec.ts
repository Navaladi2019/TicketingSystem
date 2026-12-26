// S71's kit on a fresh stack with seeded tenants A and B (scripts/acceptance/s71.sh): the story's three points
// through the API and in a browser, the whole path by button, typed address and direct link, and the browser parts
// of ADR-017-E3's tests. Not in WebKit, which drops our `Secure` cookies over the local stack's plain http; its
// whole path is company-path.spec.ts.
import { expect, test, type Browser, type BrowserContext, type Page } from "@playwright/test"

import * as kit from "./company-kit"
import { A, B, site } from "./company-kit"

test.beforeAll(async () => {
  test.setTimeout(180_000)
  for (const tenant of [A, B]) {
    await kit.supportAddress(tenant)
    await kit.settings(tenant)
  }
})

const FAILED = "We couldn't sign you in"
const SLOW = { timeout: 60_000 }
const heading = (page: Page, name: string) => expect(page.getByRole("heading", { level: 1, name, exact: true })).toBeVisible(SLOW)

/** A browser of its own, watched: content policy violations, and everything the support address sent it. */
async function person(browser: Browser) {
  const context: BrowserContext = await browser.newContext()
  const violations: string[] = []
  const received: string[] = []
  context.on("console", (m) => {
    if (/content security policy/i.test(m.text())) violations.push(m.text())
  })
  context.on("response", async (r) => {
    if (new URL(r.url()).port !== kit.PORT) return
    received.push(`${r.url()} ${r.headers()["location"] ?? ""}`)
    if (/json|html/.test(r.headers()["content-type"] ?? "")) received.push(await r.text().catch(() => ""))
  })
  const page = await context.newPage()
  return { context, page, violations, received }
}

/** At the company's page: its people register themselves. */
async function atTheCompany(page: Page, email: string) {
  await page.waitForURL(/\/realms\/standin-company\//, SLOW)
  // Short: a refusal on the company's page has no such link, and should fail here, not at the test's own limit.
  await page.getByRole("link", { name: "Register" }).click({ timeout: 15_000 })
  await page.locator("#email").fill(email)
  await page.locator("#firstName").fill("Kit")
  await page.locator("#lastName").fill("Person")
  await page.locator("#password").fill(kit.PASSWORD)
  await page.locator("#password-confirm").fill(kit.PASSWORD)
  await page.locator('input[type="submit"], button[type="submit"]').click()
}

async function typeAddress(page: Page, tenant: kit.Tenant, email: string, button = "Send code") {
  await page.goto(`${site(tenant)}/portal/`)
  await page.getByLabel("Email address").fill(email)
  await page.getByRole("button", { name: button }).click()
}

async function raiseTicket(page: Page, summary: string) {
  await page.getByRole("link", { name: "Raise a ticket" }).first().click()
  await page.getByLabel(/short.?description/i).fill(summary)
  await page.getByRole("button", { name: "Submit ticket" }).click()
  await expect(page.getByLabel("Your reply")).toBeVisible()
}

/** The code screen is already up: enter the code from the mail. */
async function enterCode(page: Page, email: string, before: number) {
  await heading(page, "Enter your code")
  await page.getByLabel("Code", { exact: true }).fill(await kit.newCode(email, before))
  await page.getByRole("button", { name: "Sign in" }).click()
}

test("S71 through the API: connect, sign in and raise; refuse an outside address; company sign-in only", async ({ browserName }) => {
  test.skip(browserName !== "chromium", "no browser in it")
  test.setTimeout(240_000)
  const company = await kit.customer(A)
  const sam = `sam@${company.domain}`

  // Before the connection: Sam signs in at A with an emailed code.
  await kit.invite(A, sam)
  const samA: kit.Jar = {}
  const before = (await kit.mails(sam)).length
  expect((await kit.askForCode(A, sam, samA)).status).toBe(202)
  expect((await kit.visit(A, "/portal/code/verify", samA, { method: "POST", json: { email: sam, code: await kit.newCode(sam, before) } })).status).toBe(200)
  expect((await kit.visit(A, "/api/v1/me", samA)).status).toBe(200)

  // 1. The operator connects the company; one of its people signs in and raises a ticket.
  const connection = await kit.connect(A, { customer_id: company.id })
  const pat: kit.Jar = {}
  expect(await kit.companySignIn(A, connection.id, `pat@${company.domain}`, pat)).toBe("/portal/company/done")
  expect((await kit.visit(A, "/api/v1/me", pat)).status).toBe(200)
  const raised = await kit.visit(A, "/api/v1/records/incident", pat, {
    method: "POST",
    json: { data: { short_description: kit.unique("S71 API: my invoice is wrong"), description: "In our own words." } },
    headers: { "Idempotency-Key": kit.unique("pat-ticket") },
  })
  expect(raised.status, raised.text).toBe(201)

  // 2. An address outside the accepted domains: refused with no reason, and nothing of theirs is written.
  const outsider = `${kit.unique("mallory")}@outside.example`
  const rows = kit.rows(A)
  const mallory: kit.Jar = {}
  expect(await kit.companySignIn(A, connection.id, outsider, mallory)).toBe("/portal/company/failed")
  expect((await kit.visit(A, "/api/v1/me", mallory)).status).toBe(401)
  expect(kit.rows(A)).toBe(rows)
  expect((await kit.externalUsers(A)).map((u) => u.email)).not.toContain(outsider)

  // 3. Company sign-in only: Sam is out at the next request, gets no new code, and B is as it was.
  await connection.change({ sso_only: true })
  expect((await kit.visit(A, "/api/v1/me", samA)).status).toBe(401)
  const mailed = (await kit.mails(sam)).length
  const again = await kit.askForCode(A, sam, {})
  expect(again.status).toBe(200)
  expect(JSON.parse(again.text)).toEqual({ connection: connection.id })
  expect((await kit.mails(sam)).length).toBe(mailed)
  await kit.invite(B, sam)
  const samB: kit.Jar = {}
  expect((await kit.askForCode(B, sam, samB)).status).toBe(202)
  expect((await kit.visit(B, "/portal/code/verify", samB, { method: "POST", json: { email: sam, code: await kit.newCode(sam, mailed) } })).status).toBe(200)
  expect((await kit.visit(B, "/api/v1/me", samB)).status).toBe(200)
})

test("S71 in a browser: the same three points", async ({ browser, browserName }) => {
  test.skip(browserName !== "chromium", "the story once; the whole path runs in each browser below")
  test.setTimeout(300_000)
  await kit.settings(A)
  await kit.settings(B)
  const company = await kit.customer(A)
  const sam = `sam@${company.domain}`
  await kit.invite(A, sam)

  // Sam, before the connection, with an emailed code.
  const samA = await person(browser)
  let before = (await kit.mails(sam)).length
  await typeAddress(samA.page, A, sam)
  await enterCode(samA.page, sam, before)
  await heading(samA.page, "My tickets")
  await raiseTicket(samA.page, kit.unique("S71: from Sam"))
  await samA.page.getByRole("link", { name: "Back to my tickets" }).click()
  await heading(samA.page, "My tickets")

  // 1.
  const connection = await kit.connect(A, { customer_id: company.id })
  const pat = await person(browser)
  await typeAddress(pat.page, A, `pat@${company.domain}`)
  await atTheCompany(pat.page, `pat@${company.domain}`)
  await heading(pat.page, "My tickets")
  await raiseTicket(pat.page, kit.unique("S71: from Pat"))
  await pat.page.screenshot({ path: `${kit.SHOTS}/1-company-ticket.png`, fullPage: true })

  // 2.
  const outsider = `${kit.unique("mallory")}@outside.example`
  const rows = kit.rows(A)
  const mallory = await person(browser)
  await mallory.page.goto(`${site(A)}/portal/sso/start?connection=${connection.id}`)
  await atTheCompany(mallory.page, outsider)
  await heading(mallory.page, FAILED)
  expect(mallory.page.url()).toBe(`${site(A)}/portal/company/failed`)
  await expect(mallory.page.getByRole("main")).not.toContainText(/domain|company/i)
  await mallory.page.screenshot({ path: `${kit.SHOTS}/2-refused.png`, fullPage: true })
  expect(kit.rows(A)).toBe(rows)

  // 3. Sam's next click, and no new code.
  await connection.change({ sso_only: true })
  await samA.page.getByRole("table").getByRole("link").first().click()
  await expect(samA.page.getByText("Your session has ended. Sign in again to continue.")).toBeVisible()
  await samA.page.screenshot({ path: `${kit.SHOTS}/3-signed-out.png`, fullPage: true })
  before = (await kit.mails(sam)).length
  await samA.page.getByLabel("Email address").fill(sam)
  await samA.page.getByRole("button", { name: "Send code" }).click()
  await samA.page.waitForURL(/\/realms\/standin-company\//, SLOW)
  expect((await kit.mails(sam)).length).toBe(before)
  await kit.invite(B, sam)
  const samB = await person(browser)
  await typeAddress(samB.page, B, sam)
  await enterCode(samB.page, sam, before)
  await heading(samB.page, "My tickets")

  for (const who of [samA, pat, mallory, samB]) {
    expect(who.violations).toEqual([])
    const received = who.received.join("\n")
    expect(received).not.toContain(company.name)
    expect(received).not.toContain("admin@tenant-a.test")
    // The refused person only: Sam and Pat have addresses at the accepted domain.
    if (who === mallory) expect(received).not.toContain(company.domain)
    await who.context.close()
  }
})

for (const consent of [undefined, "Acme keeps your tickets for two years."]) {
  test(`whole path by button, typed address and direct link, ${consent ? "with" : "without"} a consent text`, async ({ browser }) => {
    test.setTimeout(300_000)
    await kit.settings(A, { consent })
    const company = await kit.customer(A)
    const typed = await kit.connect(A, { customer_id: company.id })
    const own = await kit.connect(A, { listed: true, admits_new_people: true })

    const ways = {
      button: async (page: Page) => {
        await page.goto(`${site(A)}/portal/`)
        await page.getByRole("link", { name: `Sign in with ${own.label}` }).click()
        return `${kit.unique("button")}@people.example`
      },
      typed: async (page: Page) => {
        const email = `${kit.unique("typed")}@${company.domain}`
        await typeAddress(page, A, email)
        return email
      },
      link: async (page: Page) => {
        await page.goto(`${site(A)}/portal/sso/start?connection=${typed.id}&agreed=1&consent_version=1`)
        return `${kit.unique("link")}@${company.domain}`
      },
    }
    const agree = async (page: Page) => {
      if (!consent) return
      await heading(page, "Before you sign in")
      await expect(page.getByLabel("I agree")).not.toBeChecked()
      await page.getByLabel("I agree").check()
      await page.getByRole("button", { name: "Continue" }).click()
    }

    for (const [way, go] of Object.entries(ways)) {
      const who = await person(browser)
      const email = await go(who.page)
      await agree(who.page)
      await atTheCompany(who.page, email)
      await heading(who.page, "My tickets")
      expect(new URL(who.page.url()).pathname, way).toBe("/portal/")
      expect(who.violations, way).toEqual([])
      expect(who.received.join("\n"), way).not.toContain(company.name)
      await who.context.close()
    }

    // Back from the company's page shows the page that was left, never a frozen Sending you.
    const who = await person(browser)
    await ways.button(who.page)
    await agree(who.page)
    await who.page.waitForURL(/\/realms\/standin-company\//, SLOW)
    await who.page.goBack()
    await heading(who.page, consent ? "Before you sign in" : "Sign in to support")
    await who.context.close()
    await own.change({ enabled: false })
  })
}

test("every outcome shows its own page, and no connection that can't be used says why (CI-X27, CI-X20)", async ({ browser, browserName }) => {
  test.skip(browserName !== "chromium", "browser parts of the E3 tests")
  test.setTimeout(240_000)
  await kit.settings(A, { registration: "approval" })
  await kit.settings(B)
  const disabled = await kit.connect(A, { customer_id: (await kit.customer(A)).id, enabled: false })
  const elsewhere = await kit.connect(B, { customer_id: (await kit.customer(B)).id })
  const unreachable = await kit.connect(A, { customer_id: (await kit.customer(A)).id })
  await unreachable.change({ issuer: `${kit.ISSUER}/nope` })
  const approval = await kit.connect(A, { admits_new_people: false })

  const who = await person(browser)
  const start = (query: string) => who.page.goto(`${site(A)}/portal/sso/start${query}`)
  for (const query of ["", "?connection=nonsense", "?connection=00000000-0000-4000-8000-00000000dead", `?connection=${disabled.id}`, `?connection=${elsewhere.id}`]) {
    await start(query)
    await heading(who.page, FAILED)
    expect(who.page.url(), query).toBe(`${site(A)}/portal/company/failed`)
  }
  await start(`?connection=${unreachable.id}`)
  await heading(who.page, "We can't reach your sign-in page")
  expect(who.page.url()).toBe(`${site(A)}/portal/company/unreachable?connection=${unreachable.id}`)
  await who.page.screenshot({ path: `${kit.SHOTS}/unreachable.png`, fullPage: true })

  await start(`?connection=${approval.id}`)
  await atTheCompany(who.page, `${kit.unique("pending")}@people.example`)
  await heading(who.page, "Waiting for approval")
  expect(who.page.url()).toBe(`${site(A)}/portal/company/pending`)
  expect((await who.context.cookies()).map((c) => c.name)).not.toContain("__Host-nava_portal")
  await who.page.screenshot({ path: `${kit.SHOTS}/pending.png`, fullPage: true })
  expect(who.violations).toEqual([])
  await who.context.close()
})

test("each row of E3-3's table; with emailed code off every address with no connection looks alike (CI-X26)", async ({ browser, browserName }) => {
  test.skip(browserName !== "chromium", "browser parts of the E3 tests")
  test.setTimeout(240_000)
  const who = await person(browser)
  const open = () => who.page.goto(`${site(A)}/portal/`)
  const button = (name: string) => expect(who.page.getByRole("button", { name })).toBeVisible()

  await kit.settings(A, { oidc: false })
  await open()
  await button("Send code")
  await kit.settings(A)
  await open()
  await button("Send code")

  // An unlisted connection changes neither the settings the page reads nor the page.
  const config = async () => (await kit.visit(A, "/portal/config", {})).text
  const [settingsBefore, pageBefore] = [await config(), await who.page.getByRole("main").innerText()]
  const company = await kit.customer(A)
  await kit.connect(A, { customer_id: company.id })
  expect(await config()).toBe(settingsBefore)
  await open()
  await button("Send code")
  expect(await who.page.getByRole("main").innerText()).toBe(pageBefore)
  expect(settingsBefore).not.toContain(company.domain)

  const known = `${kit.unique("known")}@customer.example`
  const blocked = `${kit.unique("blocked")}@blocked.example`
  await kit.invite(A, known)
  await kit.settings(A, { email: false, blocked: ["blocked.example"] })
  const screens: string[] = []
  for (const email of [known, `${kit.unique("unknown")}@customer.example`, blocked]) {
    await typeAddress(who.page, A, email, "Continue")
    await expect(who.page.getByRole("alert")).toHaveText("This address can't be used to sign in here. Check it, or contact support.", SLOW)
    await expect(who.page.getByRole("main")).not.toContainText(/code/i)
    screens.push(await who.page.getByRole("main").innerText())
    expect(await kit.mails(email)).toEqual([])
  }
  expect(new Set(screens).size).toBe(1)

  await kit.settings(A, { email: false, oidc: false })
  await open()
  await heading(who.page, "This page isn't available")
  expect(who.violations).toEqual([])
  await kit.settings(A)
  await who.context.close()
})
