// S72's guest path in a real browser, on a fresh stack with the portal overlay and seeded tenants (TICK-1727):
// start, raise, keep the code, sign out, open with the code, reply; then sign in as a customer and claim it.
// Set up goes through the public API; everything the guest and the customer do goes through the page.
//   npx playwright test --project s72-chromium --project s72-firefox
import { createHmac } from "node:crypto"
import { expect, request, test, type Page } from "@playwright/test"

const env = (name: string, fallback: string) => process.env[name] ?? fallback
const CORE = env("S70_CORE_URL", "http://127.0.0.1:18080")
const KEYCLOAK = env("S70_KEYCLOAK_URL", "http://127.0.0.1:18081")
const ONBOARD = env("S70_ONBOARD_URL", "http://127.0.0.1:18082")
const MAIL = env("S70_MAIL_URL", "http://127.0.0.1:18084")
const PORT = env("S70_PORTAL_PORT", "18083")
const SHOTS = env("S72_EVIDENCE", "test-results/evidence")
const A = { id: "00000000-0000-4000-8000-0000000000a1", url: `http://tenant-a.portal.localhost:${PORT}` }

type Call = { method?: string; token?: string; headers?: Record<string, string>; data?: unknown; form?: Record<string, string>; expect?: number[] }

async function json(url: string, { token, headers, expect: statuses, ...options }: Call = {}) {
  const api = await request.newContext()
  const response = await api.fetch(url, { ...options, headers: { ...headers, ...(token ? { Authorization: `Bearer ${token}` } : {}) } })
  const text = await response.text()
  expect(statuses ?? [200, 201, 204], `${options.method ?? "GET"} ${url} ${text}`).toContain(response.status())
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

const mails = async (to: string) => ((await json(`${MAIL}/messages`)).data as { to: string; body: string }[]).filter((m) => m.to.includes(to))
const h1 = (page: Page, name: string | RegExp) => expect(page.getByRole("heading", { level: 1, name })).toBeVisible({ timeout: 60_000 })
const storages = (page: Page) => page.evaluate(() => JSON.stringify([{ ...window.localStorage }, { ...window.sessionStorage }, window.location.href]))

async function openWithCode(page: Page, code: string) {
  await page.goto(`${A.url}/portal/guest/open`)
  await page.getByLabel("Ticket code", { exact: true }).fill(code)
  await page.getByRole("button", { name: "Open ticket" }).click()
}

test("S72: a guest raises a ticket, comes back with its code, and a customer claims it", async ({ browser }, info) => {
  test.setTimeout(420_000)
  const run = `${info.project.name}-${Date.now()}`
  const shot = (page: Page, name: string) => page.screenshot({ path: `${SHOTS}/${info.project.name}-${name}.png`, fullPage: true })
  const admin = await token("admin@tenant-a.test", "dev-only-admin-a")
  const operator = await token("operator@nava.test", "dev-only-operator", true)
  await json(`${ONBOARD}/api/v1/operator/portal-addresses`, { token: operator, method: "POST", data: { tenant_id: A.id, slug: "tenant-a" }, expect: [200, 201, 409] })
  const settings = `${CORE}/api/v1/tenant/settings/external-access`
  await json(settings, {
    token: admin,
    method: "PUT",
    headers: { "If-Match": (await json(settings, { token: admin })).etag, "Idempotency-Key": `on-${run}` },
    data: {
      enabled: true,
      methods: { email: true, oidc: false, guest: true },
      registration: "invite_only",
      types: { incident: { read: ["short_description", "description", "state", "requester"], write: ["short_description", "description"] } },
      support: { name: "Support", contact: "help@tenant.example" },
    },
  })

  const context = await browser.newContext()
  const violations: string[] = []
  context.on("console", (m) => {
    if (/content security policy/i.test(m.text())) violations.push(m.text())
  })
  const addresses: string[] = []
  context.on("request", (r) => addresses.push(r.url()))
  const page = await context.newPage()

  // Start, raise, keep the code.
  await page.goto(`${A.url}/portal/`)
  await page.getByRole("link", { name: "Continue without email" }).click()
  await h1(page, "Raise a ticket")
  const summary = `S72 ${run}: parcel damaged`
  await page.getByLabel(/short.?description/i).fill(summary)
  await page.getByRole("button", { name: "Submit ticket" }).click()
  await h1(page, "Keep your ticket code")
  await shot(page, "your-code")
  const code = (await page.getByRole("img").textContent())!.trim()
  expect(code).toMatch(/^\w{4}-\w{4}-\w{4}$/)
  expect(await storages(page)).not.toContain(code)
  await page.getByRole("button", { name: "I've kept it, open my ticket" }).click()
  await h1(page, summary)
  expect(await page.locator("body").innerText()).not.toContain(code)
  expect(await storages(page)).not.toContain(code)
  const ticketURL = page.url()
  const ticketID = ticketURL.split("/").pop()!

  // Sign out, and open with the code typed another way.
  await page.getByRole("button", { name: "Sign out" }).click()
  await h1(page, "Sign in to support")

  // E4: staff name the guest as requester of a second ticket. The code still opens the first.
  const first = (await json(`${CORE}/api/v1/records/incident/${ticketID}`, { token: admin })).data as { number: string; data: { requester: string } }
  const second = (
    await json(`${CORE}/api/v1/records/incident`, { token: admin, method: "POST", headers: { "Idempotency-Key": `second-${run}` }, data: { data: { short_description: `S72 ${run}: second`, requester: first.data.requester } } })
  ).data as { number: string }

  await openWithCode(page, code.toLowerCase().replaceAll("-", " "))
  await h1(page, summary)
  await expect(page.getByText(first.number).first()).toBeVisible()
  await expect(page.locator("body")).not.toContainText(second.number)
  await page.getByLabel("Your reply").fill("Any news?")
  await page.getByRole("button", { name: "Send reply" }).click()
  await expect(page.getByRole("listitem").filter({ hasText: "Any news?" })).toBeVisible()
  await shot(page, "guest-ticket")
  await page.getByRole("button", { name: "Sign out" }).click()
  await h1(page, "Sign in to support")

  // A customer claims it.
  const email = `claim-${run}@customer.example`
  await json(`${CORE}/api/v1/external-invitations`, { token: admin, method: "POST", headers: { "Idempotency-Key": `invite-${run}` }, data: { email } })
  await page.getByLabel("Email address").fill(email)
  await page.getByRole("button", { name: "Send code" }).click()
  await h1(page, "Enter your code")
  await expect.poll(async () => (await mails(email)).length, { timeout: 15_000 }).toBeGreaterThan(0)
  await page.getByLabel("Code").fill(/:\r?\n\r?\n(\S+)\r?\n/.exec((await mails(email))[0]!.body)![1]!)
  await page.getByRole("button", { name: "Sign in" }).click()
  await h1(page, "My tickets")
  await page.getByRole("link", { name: "Add it with its ticket code" }).click()
  await page.getByLabel("Ticket code", { exact: true }).fill(code)
  await page.getByRole("button", { name: "Move to my account" }).click()
  await h1(page, "Ticket moved to your account")
  await shot(page, "claimed")
  await page.getByRole("link", { name: "Open ticket" }).click()
  await h1(page, summary)

  // The old code opens nothing now.
  await openWithCode(page, code)
  await expect(page.getByRole("alert")).toContainText("We couldn't open a ticket with this code.", { timeout: 60_000 })

  expect(addresses.filter((a) => a.includes(code) || a.includes(code.replaceAll("-", "")))).toEqual([])
  expect(violations).toEqual([])
  await context.close()
})
