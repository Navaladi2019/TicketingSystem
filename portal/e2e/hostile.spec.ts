// Adversarial (Security review of TICK-1538): the built page under nava-portal's own policy, with a hostile tenant,
// a hostile staff reply, a theme, every kind of form control and the error screens that built.spec.ts does not walk.
import { readFileSync } from "node:fs"
import { createServer, type Server } from "node:http"
import type { AddressInfo } from "node:net"
import { extname, join } from "node:path"
import { fileURLToPath } from "node:url"
import { expect, test, type Page } from "@playwright/test"

import { CONFIG, ME, problem, signedIn, ticket, type Answer } from "../test/component/fake"

const DIST = fileURLToPath(new URL("../dist/", import.meta.url))
const source = readFileSync(new URL("../../internal/portalbundle/portalbundle.go", import.meta.url), "utf8")
const CSP = [...source.slice(source.indexOf("const CSP = "), source.indexOf("//go:embed")).matchAll(/"([^"]*)"/g)].map((m) => m[1]).join("")
const TYPES: Record<string, string> = { ".html": "text/html; charset=utf-8", ".js": "text/javascript", ".css": "text/css", ".woff2": "font/woff2" }

const HTML = `<img src="https://evil.example/x" onerror="window.pwned=1"><script>window.pwned=1</script>`
const STAFF = "99999999-9999-4999-8999-999999999999"
const T = `/api/v1/records/delivery/${ticket().id}`
const PROPS = {
  summary: { type: "string", title: "Summary" },
  kind: { type: "string", title: "Kind", enum: ["a", "b"] },
  urgent: { type: "boolean", title: "Urgent" },
  amount: { type: "number", title: "Amount" },
  day: { type: "string", format: "date", title: "Day" },
  at: { type: "string", format: "date-time", title: "At" },
  mail: { type: "string", format: "email", title: "Mail" },
  notes: { type: "string", title: HTML, "x-nava-widget": "textarea" },
  place: { type: "object", title: "Place", properties: { room: { type: "string", title: "Room" } } },
}
const config = { ...CONFIG, tenant_name: HTML, banner: HTML, support_contact: "javascript:window.pwned=1", terms_url: "javascript:window.pwned=1", privacy_url: "data:text/html,x", consent: { version: "1", text: HTML } }
const HOSTILE: Record<string, Answer> = {
  ...(signedIn() as Record<string, Answer>),
  "GET /api/v1/tenant/settings/theme": { body: { light: { "radius-md": "4px", "font-family-sans": "system-serif", "color-bg": "url(https://evil.example)" } } },
  "GET /api/v1/entity-types/delivery": { body: { key: "delivery", version: 1, schema: { type: "object", properties: PROPS, required: ["summary"] } } },
  "GET /api/v1/entity-types/delivery/capabilities": { body: { ops: ["read", "create"], readable: Object.keys(PROPS), writable: Object.keys(PROPS) } },
  "POST /api/v1/records/delivery": problem(422, "validation_failed", [{ pointer: "/data/kind" }]),
  // The server must never send these; if it did, the page still shows none of them.
  [`GET ${T}`]: { body: ticket({ data: { summary: HTML, notes: HTML, margin_secret: "HIDDEN-VALUE", assignee: STAFF } }) },
  [`GET ${T}/comments`]: { body: { items: [{ id: "1", record_id: ticket().id, visibility: "public", author_id: null, author_label: HTML, created_at: ticket().created_at, body: HTML }] } },
}

let server: Server
let base = ""
let session = false
let verify: Answer = {}
/** With a number, the tenant has that many ticket types and nava-core's limit per session applies (portalsession: 10 a second, burst 20). */
let manyTypes = 0
let tokens = 20
let last = 0

function limited(): boolean {
  const now = Date.now()
  tokens = Math.min(20, tokens + (now - last) / 100)
  last = now
  if (tokens < 1) return true
  tokens--
  return false
}

function typeAnswer(path: string): Answer | undefined {
  if (path === "/api/v1/entity-types") return { body: { items: Array.from({ length: manyTypes }, (_, i) => ({ key: `t${i}`, name: `Type ${i}` })) } }
  if (/^\/api\/v1\/entity-types\/t\d+\/capabilities$/.test(path)) return HOSTILE["GET /api/v1/entity-types/delivery/capabilities"]
  if (/^\/api\/v1\/entity-types\/t\d+$/.test(path)) return HOSTILE["GET /api/v1/entity-types/delivery"]
  if (/^\/api\/v1\/records\/t\d+$/.test(path)) return { body: { items: [] } }
  return undefined
}

function api(method: string, path: string): Answer {
  if (path === "/portal/config") return { body: config }
  if (path === "/portal/puzzle") return { body: { puzzle: "p", bits: 4 } }
  if (path === "/portal/code") return { status: 202, body: {} }
  if (path === "/portal/code/verify") return verify
  if (path === "/portal/logout") return problem(500, "internal_error")
  if (!session) return problem(401, "invalid_token")
  if (manyTypes > 0 && limited()) return problem(429, "rate_limited")
  if (path === "/api/v1/me") return { body: ME }
  if (manyTypes > 0) return typeAnswer(path) ?? { body: { light: {} } }
  return HOSTILE[`${method} ${path}`] ?? problem(404, "not_found")
}

test.beforeAll(async () => {
  server = createServer((req, res) => {
    const path = new URL(req.url!, "http://localhost").pathname
    if (!path.startsWith("/portal/") || /^\/portal\/(config|puzzle|code|code\/verify|logout)$/.test(path)) {
      const answer = api(req.method!, path)
      res.writeHead(answer.status ?? 200, { "Content-Type": "application/json" })
      res.end(answer.status === 204 ? undefined : JSON.stringify(answer.body ?? {}))
      return
    }
    const rest = path.slice("/portal/".length)
    const name = extname(rest) ? rest : "index.html"
    res.writeHead(200, { "Content-Type": TYPES[extname(name)] ?? "application/octet-stream", "Content-Security-Policy": CSP })
    res.end(readFileSync(join(DIST, name)))
  })
  await new Promise<void>((done) => server.listen(0, "127.0.0.1", done))
  base = `http://localhost:${(server.address() as AddressInfo).port}`
})
test.afterAll(() => server.close())

async function watch(page: Page) {
  const bad: string[] = []
  page.on("console", (m) => void (/content security policy/i.test(m.text()) && bad.push(m.text())))
  page.on("request", (r) => void (r.url().startsWith(base) || bad.push(r.url())))
  await page.addInitScript(() => document.addEventListener("securitypolicyviolation", (e) => console.error(`content security policy: ${e.violatedDirective} ${e.blockedURI}`)))
  return bad
}
/** Nothing ran, nothing was drawn as markup, no script link. */
async function inert(page: Page) {
  expect(await page.evaluate(() => (window as { pwned?: number }).pwned)).toBeUndefined()
  await expect(page.locator("#root img, #root script")).toHaveCount(0)
  expect(await page.locator("a").evaluateAll((as) => as.map((a) => a.getAttribute("href")).filter((h) => /^\s*(javascript|data):/i.test(h ?? "")))).toEqual([])
}

test("a hostile tenant's texts and links are inert before sign-in, on every signed-out screen", async ({ page }) => {
  session = false
  const bad = await watch(page)
  await page.goto(`${base}/portal/`)
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Sign in to support")
  await inert(page)
  for (const [answer, title] of [[problem(401, "code_refused"), "Enter your code"], [{ body: { status: "pending" } }, "Waiting for approval"]] as const) {
    verify = answer
    await page.goto(`${base}/portal/`)
    await page.getByLabel("Email address").fill("pat@customer.example")
    await page.getByRole("button", { name: "Send code" }).click()
    await page.getByLabel("Code", { exact: true }).fill("ABCD2345")
    await page.getByRole("checkbox").check()
    await page.getByRole("button", { name: "Sign in" }).click()
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(title)
    if (title === "Enter your code") await expect(page.getByRole("alert")).toBeVisible()
    await inert(page)
  }
  expect(bad).toEqual([])
})

test("theme, every control, a refused submit, a hostile reply and the error screens keep the policy", async ({ page }) => {
  session = true
  const bad = await watch(page)
  await page.goto(`${base}/portal/raise/delivery`)
  await expect(page.getByLabel(/^Summary/)).toBeVisible()
  await expect.poll(() => page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue("--nava-radius-md"))).toBe("4px")
  await page.getByRole("button", { name: "Submit ticket" }).click()
  await expect(page.getByTestId("error-summary")).toBeVisible()
  await page.getByLabel(/^Summary/).fill("x")
  await page.getByRole("button", { name: "Submit ticket" }).click()
  await expect(page.getByTestId("error-summary")).toContainText("Kind")
  await inert(page)

  await page.goto(`${base}/portal/tickets/delivery/${ticket().id}`)
  await expect(page.getByLabel("Your reply")).toBeVisible()
  await inert(page)
  const html = await page.content()
  for (const leak of ["HIDDEN-VALUE", "margin_secret", STAFF]) expect(html).not.toContain(leak)

  await page.goto(`${base}/portal/tickets/delivery/55555555-5555-4555-8555-555555555555`)
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("We couldn't find this ticket")
  // The session dies while the page is open: nothing of the ticket stays.
  await page.goto(`${base}/portal/tickets/delivery/${ticket().id}`)
  await expect(page.getByLabel("Your reply")).toBeVisible()
  session = false
  await page.getByLabel("Your reply").fill("hello")
  await page.getByRole("button", { name: "Send reply" }).click()
  await expect(page.getByText("Your session has ended")).toBeVisible()
  await expect(page.locator("body")).not.toContainText("CASE-0412")
  expect(bad).toEqual([])
})

test("a sign-out the server refused is announced, because the session is still open", async ({ page }) => {
  session = true
  await page.goto(`${base}/portal/`)
  await page.getByRole("button", { name: "Sign out" }).click()
  await expect(page.getByRole("alert")).toBeVisible()
})

test("My tickets loads within the session's own rate limit when ten ticket types are open", async ({ page }) => {
  session = true
  manyTypes = 10
  last = Date.now()
  try {
    await page.goto(`${base}/portal/`)
    await expect(page.getByRole("heading", { name: "You haven't raised a ticket yet" })).toBeVisible({ timeout: 15_000 })
  } finally {
    manyTypes = 0
  }
})
