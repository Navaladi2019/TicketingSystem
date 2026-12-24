// S70's five acceptance steps in a real browser, on a fresh stack with the portal overlay and seeded tenants A and
// B (scripts/acceptance/s70.sh). Set up goes through the public API; everything Pat does goes through the page.
import { createHmac } from "node:crypto"
import { expect, request, test, type BrowserContext, type Page } from "@playwright/test"

const env = (name: string, fallback: string) => process.env[name] ?? fallback
const CORE = env("S70_CORE_URL", "http://127.0.0.1:18080")
const KEYCLOAK = env("S70_KEYCLOAK_URL", "http://127.0.0.1:18081")
const ONBOARD = env("S70_ONBOARD_URL", "http://127.0.0.1:18082")
const MAIL = env("S70_MAIL_URL", "http://127.0.0.1:18084")
const PORT = env("S70_PORTAL_PORT", "18083")
const SHOTS = env("S70_EVIDENCE", "test-results/evidence")
const site = (slug: string) => `http://${slug}.portal.localhost:${PORT}`
const A = { id: "00000000-0000-4000-8000-0000000000a1", url: site("tenant-a") }
const B = { id: "00000000-0000-4000-8000-0000000000b1", url: site("tenant-b") }

const run = Date.now()
// No +tag: a tenant sends an address one code a minute, and the +tag does not count (bruno/ has just used pat@).
const PAT = `pat-${run}@customer.example`
const STRANGER = `stranger-${run}@elsewhere.example`

type Call = { method?: string; token?: string; headers?: Record<string, string>; data?: unknown; form?: Record<string, string>; expect?: number[] }

// Playwright's own HTTP client: this is the test's setup, not the page (which may only use @nava/sdk).
async function json(url: string, { token, headers, expect: statuses, ...options }: Call = {}) {
  const api = await request.newContext()
  const response = await api.fetch(url, { ...options, headers: { ...headers, ...(token ? { Authorization: `Bearer ${token}` } : {}) } })
  expect(statuses ?? [200, 201, 204], `${options.method ?? "GET"} ${url}`).toContain(response.status())
  const text = await response.text()
  const etag = response.headers()["etag"] ?? ""
  await api.dispose()
  return { data: text ? JSON.parse(text) : undefined, etag }
}

function totp(secret: string) {
  const counter = Buffer.alloc(8)
  counter.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000)))
  const h = createHmac("sha1", secret).update(counter).digest()
  return String((h.readUInt32BE(h[h.length - 1]! & 15) & 0x7fffffff) % 1_000_000).padStart(6, "0")
}

async function token(username: string, password: string, operator = false) {
  const form: Record<string, string> = { grant_type: "password", client_id: operator ? "nava-operator-cli" : "nava-test", scope: "openid", username, password }
  if (operator) form.totp = totp(env("NAVA_DEV_OPERATOR_TOTP_SECRET", "NavaDevOperatorTotp1"))
  const realm = operator ? "nava-operators" : "nava"
  return (await json(`${KEYCLOAK}/realms/${realm}/protocol/openid-connect/token`, { method: "POST", form })).data.access_token as string
}

async function outsideAccess(admin: string, enabled: boolean) {
  const url = `${CORE}/api/v1/tenant/settings/external-access`
  const { etag } = await json(url, { token: admin })
  await json(url, {
    token: admin,
    method: "PUT",
    headers: { "If-Match": etag, "Idempotency-Key": `s70-e2e-${Date.now()}` },
    data: {
      enabled,
      methods: { email: true, oidc: false, guest: false },
      registration: "invite_only",
      types: { incident: { read: ["short_description", "description", "state", "requester"], write: ["short_description", "description"] } },
      support: { name: "Support", contact: "help@tenant.example" },
    },
  })
}

const mails = async (to: string) => ((await json(`${MAIL}/messages`)).data as { to: string; body: string }[]).filter((m) => m.to.includes(to))

const heading = (page: Page, name: string | RegExp) => expect(page.getByRole("heading", { level: 1, name })).toBeVisible()

async function askForCode(page: Page, base: string, email: string) {
  await page.goto(`${base}/portal/`)
  await page.getByLabel("Email address").fill(email)
  await page.getByRole("button", { name: "Send code" }).click()
  // The page solves the bot puzzle first, which takes a random number of tries: often one second, sometimes ten.
  await expect(page.getByRole("heading", { level: 1, name: "Enter your code" })).toBeVisible({ timeout: 60_000 })
}

async function enterMailedCode(page: Page, email: string) {
  await expect.poll(async () => (await mails(email)).length, { timeout: 15_000 }).toBeGreaterThan(0)
  const code = /:\r?\n\r?\n(\S+)\r?\n/.exec((await mails(email))[0]!.body)![1]!
  await page.getByLabel("Code").fill(code)
  await page.getByRole("button", { name: "Sign in" }).click()
}

test("S70: an invited customer signs in, raises a ticket and follows it; nobody else gets in", async ({ browser }) => {
  test.setTimeout(240_000)
  const admin = await token("admin@tenant-a.test", "dev-only-admin-a")
  const adminB = await token("admin@tenant-b.test", "dev-only-admin-b")
  const operator = await token("operator@nava.test", "dev-only-operator", true)

  // 1. Addresses; A on and Pat invited; B's page says it is not available.
  for (const [tenant, slug] of [[A.id, "tenant-a"], [B.id, "tenant-b"]]) {
    await json(`${ONBOARD}/api/v1/operator/portal-addresses`, { token: operator, method: "POST", data: { tenant_id: tenant, slug } })
  }
  await outsideAccess(adminB, false)
  await outsideAccess(admin, true)
  await json(`${CORE}/api/v1/external-invitations`, { token: admin, method: "POST", headers: { "Idempotency-Key": `invite-${run}` }, data: { email: PAT } })

  const pat: BrowserContext = await browser.newContext()
  const violations: string[] = []
  const answers: string[] = []
  pat.on("console", (m) => {
    if (/content security policy/i.test(m.text())) violations.push(m.text())
  })
  pat.on("response", async (r) => {
    if (r.url().includes("/api/v1/")) answers.push(await r.text().catch(() => ""))
  })
  const page = await pat.newPage()
  await page.goto(`${B.url}/portal/`)
  await heading(page, "This page isn't available")
  await page.screenshot({ path: `${SHOTS}/1-b-not-available.png`, fullPage: true })

  // 2. Pat signs in with the emailed code, raises a ticket, gets a staff reply.
  await askForCode(page, A.url, PAT)
  const patSaw = await page.getByRole("main").innerText()
  await enterMailedCode(page, PAT)
  await heading(page, "My tickets")
  await page.getByRole("link", { name: "Raise a ticket" }).first().click()
  await page.getByLabel(/short.?description/i).fill(`S70 ${run}: my invoice is wrong`)
  await page.getByRole("button", { name: "Submit ticket" }).click()
  await expect(page.getByLabel("Your reply")).toBeVisible()
  const ticketURL = page.url()
  const ticketID = ticketURL.split("/").pop()!
  const comment = (visibility: string, body: string) =>
    json(`${CORE}/api/v1/records/incident/${ticketID}/comments`, { token: admin, method: "POST", headers: { "Idempotency-Key": `${visibility}-${run}` }, data: { visibility, body } })
  const staff = (await comment("public", "We are looking at it.")).data
  await comment("internal", "S70 INTERNAL: do not show this.")
  // Staff set a field that isn't open to customers.
  const recordURL = `${CORE}/api/v1/records/incident/${ticketID}`
  const stored = await json(recordURL, { token: admin })
  await json(recordURL, {
    token: admin,
    method: "PATCH",
    headers: { "If-Match": stored.etag, "Idempotency-Key": `priority-${run}`, "Content-Type": "application/merge-patch+json" },
    data: { data: { priority: 1 } },
  })
  expect((await json(recordURL, { token: admin })).data.data.priority).toBe(1)
  await page.reload()
  await expect(page.getByText("We are looking at it.")).toBeVisible()
  await expect(page.locator("body")).not.toContainText("S70 INTERNAL")
  await page.screenshot({ path: `${SHOTS}/2-pat-ticket.png`, fullPage: true })
  await page.getByRole("link", { name: "Back to my tickets" }).click()
  // Only this ticket: the header row and one more. Its link is the ticket number.
  const ticketLink = page.getByRole("link", { name: stored.data.number, exact: true })
  await expect(ticketLink).toBeVisible()
  await expect(page.getByRole("row")).toHaveCount(2)
  // Soft: a blank summary fails the kit, but the steps after it still run.
  await expect.soft(page.getByRole("cell", { name: `S70 ${run}: my invoice is wrong` })).toBeVisible()
  await page.screenshot({ path: `${SHOTS}/2-pat-tickets.png`, fullPage: true })

  // 3. A stranger sees the same screen and gets no mail.
  const stranger = await browser.newContext()
  const other = await stranger.newPage()
  await askForCode(other, A.url, STRANGER)
  expect((await other.getByRole("main").innerText()).replace(STRANGER, PAT)).toBe(patSaw)
  await other.waitForTimeout(5_000)
  expect(await mails(STRANGER)).toEqual([])
  await other.screenshot({ path: `${SHOTS}/3-stranger.png`, fullPage: true })
  await stranger.close()

  // 5 (before 4, while Pat's session lives). B is on, and Pat's session from A is nothing there.
  await outsideAccess(adminB, true)
  const cookies = await pat.cookies(A.url)
  const second = await pat.newPage()
  await second.goto(`${B.url}/portal/`)
  await heading(second, "Sign in to support")
  const replay = await browser.newContext()
  await replay.addCookies(cookies.map((c) => ({ ...c, domain: new URL(B.url).hostname })))
  const replayed = await replay.newPage()
  await replayed.goto(`${B.url}/portal/tickets/incident/${ticketID}`)
  await heading(replayed, "Sign in to support")
  await replayed.screenshot({ path: `${SHOTS}/5-pat-on-b.png`, fullPage: true })
  await replay.close()
  await second.close()
  await page.reload()
  await heading(page, "My tickets")

  // 4. Disabled: the next click is refused.
  const users = (await json(`${CORE}/api/v1/external-users?limit=200`, { token: admin })).data.items as { id: string; email: string }[]
  const patID = users.find((u) => u.email === PAT)!.id
  await json(`${CORE}/api/v1/external-users/${patID}:disable`, { token: admin, method: "POST", headers: { "Idempotency-Key": `disable-${run}` } })
  await ticketLink.click()
  await expect(page.getByText("Your session has ended. Sign in again to continue.")).toBeVisible()
  await page.screenshot({ path: `${SHOTS}/4-disabled.png`, fullPage: true })

  // 4. Off: every session ends and the page is not available.
  await outsideAccess(admin, false)
  await page.goto(ticketURL)
  await heading(page, "This page isn't available")

  // Nothing Pat's browser received names a member of staff or carries a hidden field.
  const received = answers.join("\n")
  expect(received).toContain("We are looking at it.")
  expect(received).not.toContain('"priority"')
  expect(received).not.toContain(staff.author_id)
  expect(received).not.toContain("admin@tenant-a.test")
  expect(received).not.toContain("S70 INTERNAL")
  expect(violations).toEqual([])
  await pat.close()
})

test("two tenants in two tabs: signing out of one leaves the other", async ({ browser }) => {
  test.setTimeout(240_000)
  const admins = [await token("admin@tenant-a.test", "dev-only-admin-a"), await token("admin@tenant-b.test", "dev-only-admin-b")]
  const email = `two-${run}@customer.example`
  const context = await browser.newContext()
  const tabs: Page[] = []
  for (const [i, tenant] of [A, B].entries()) {
    await outsideAccess(admins[i]!, true)
    await json(`${CORE}/api/v1/external-invitations`, { token: admins[i], method: "POST", headers: { "Idempotency-Key": `two-${i}-${run}` }, data: { email } })
    const page = await context.newPage()
    const before = (await mails(email)).length
    await askForCode(page, tenant.url, email)
    await expect.poll(async () => (await mails(email)).length).toBeGreaterThan(before)
    await enterMailedCode(page, email)
    await heading(page, "My tickets")
    tabs.push(page)
  }
  await tabs[0]!.getByRole("button", { name: "Sign out" }).click()
  await heading(tabs[0]!, "Sign in to support")
  await tabs[1]!.reload()
  await heading(tabs[1]!, "My tickets")
  await context.close()
})
