// The built page served with the Content-Security-Policy nava-portal sends, read from its Go source so the two
// cannot drift. Every screen is walked, the bot puzzle's worker included: the browser must report no violation.
import { readFileSync } from "node:fs"
import { createServer, type Server } from "node:http"
import type { AddressInfo } from "node:net"
import { extname, join } from "node:path"
import { fileURLToPath } from "node:url"
import { expect, test } from "@playwright/test"

import { CONFIG, ME, problem, SCHEMA, signedIn, ticket, type Answer } from "../test/component/fake"

const DIST = fileURLToPath(new URL("../dist/", import.meta.url))
const source = readFileSync(new URL("../../internal/portalbundle/portalbundle.go", import.meta.url), "utf8")
const CSP = [...source.slice(source.indexOf("const CSP = "), source.indexOf("//go:embed")).matchAll(/"([^"]*)"/g)].map((m) => m[1]).join("")
const TYPES: Record<string, string> = { ".html": "text/html; charset=utf-8", ".js": "text/javascript", ".css": "text/css", ".woff2": "font/woff2" }

let server: Server
let base = ""
let session = false
/** What the next answers are like, so every screen and state can be reached. */
let is: { gone?: boolean; pending?: boolean; twoTypes?: boolean; unavailable?: boolean; empty?: boolean; broken?: boolean; refusesLogout?: boolean; refusesStart?: boolean } = {}

function api(method: string, path: string): Answer {
  if (path === "/portal/config" && is.gone) return problem(404, "not_found")
  if (path === "/portal/config") return { body: { ...CONFIG, consent: { version: "1", text: "We keep your tickets." }, banner: "Planned work tonight." } }
  if (path === "/portal/puzzle") return { body: { puzzle: "p", bits: 8 } }
  if (path === "/portal/code") return { status: 202, body: {} }
  if (path === "/portal/sso/start") return is.refusesStart ? problem(500, "internal_error") : { body: { location: "/portal/company/failed" } }
  if (path === "/portal/code/verify") {
    if (is.pending) return { body: { status: "pending" } }
    session = true
    return { body: { status: "signed_in" } }
  }
  if (path === "/portal/logout") {
    if (is.refusesLogout) return problem(500, "internal_error")
    session = false
    return { status: 204 }
  }
  if (!session) return problem(401, "invalid_token")
  if (path === "/api/v1/me") return { body: ME }
  if (is.broken && path.startsWith("/api/v1/records/")) return problem(500, "internal_error")
  if (is.empty && path === "/api/v1/records/delivery") return { body: { items: [] } }
  if (is.twoTypes) {
    if (path === "/api/v1/entity-types") return { body: { items: [{ key: "delivery", name: "Delivery problem" }, { key: "billing", name: "Billing question" }] } }
    if (path === "/api/v1/entity-types/billing") return { body: { key: "billing", version: 1, schema: SCHEMA } }
    if (path === "/api/v1/entity-types/billing/capabilities") return { body: { ops: ["read", "create"], readable: [], writable: [] } }
    if (path === "/api/v1/records/billing") return { body: { items: [] } }
  }
  if (is.unavailable && path === "/api/v1/entity-types/delivery/capabilities") return { body: { ops: ["read", "create"], readable: ["summary"], writable: [] } }
  const route = signedIn()[`${method} ${path}`]
  return typeof route === "object" ? route : problem(404, "not_found")
}

test.beforeAll(async () => {
  server = createServer((req, res) => {
    const path = new URL(req.url!, "http://localhost").pathname
    const page = path.startsWith("/portal/") && !/^\/portal\/(config|puzzle|code|code\/verify|logout|sso\/start|guest|guest\/lookup)$/.test(path)
    if (!page) {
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

test("no screen breaks the content policy, and nothing is loaded from elsewhere", async ({ page }) => {
  expect(CSP).toContain("default-src 'none'")
  const violations: string[] = []
  const elsewhere: string[] = []
  page.on("console", (m) => {
    if (/content security policy/i.test(m.text())) violations.push(m.text())
  })
  page.on("request", (r) => {
    if (!r.url().startsWith(base)) elsewhere.push(r.url())
  })
  await page.addInitScript(() => {
    document.addEventListener("securitypolicyviolation", (e) => console.error(`content security policy: ${e.violatedDirective} ${e.blockedURI}`))
  })
  const heading = (name: string) => expect(page.getByRole("heading", { name })).toBeVisible()
  const open = async (path: string, state: typeof is = {}) => {
    is = state
    await page.goto(`${base}/portal/${path}`)
  }
  const askForCode = async () => {
    await heading("Sign in to support")
    await page.getByLabel("Email address").fill("pat@customer.example")
    await page.getByRole("button", { name: "Send code" }).click()
    await heading("Enter your code")
    await page.getByLabel("Code").fill("ABCD2345")
    await page.getByRole("checkbox").check()
    await page.getByRole("button", { name: "Sign in" }).click()
  }

  await open("", { gone: true })
  await heading("This page isn't available")
  await open("", { pending: true })
  await askForCode()
  await heading("Waiting for approval")
  await open("")
  await askForCode()
  await heading("My tickets")
  await page.getByRole("link", { name: "Raise a ticket" }).click()
  await page.getByRole("button", { name: "Submit ticket" }).click()
  await expect(page.getByTestId("error-summary")).toBeVisible()
  await open("", { empty: true })
  await heading("You haven't raised a ticket yet")
  await open("", { broken: true })
  await heading("We couldn't load your tickets")
  await open("raise", { twoTypes: true })
  await expect(page.getByRole("link", { name: "Delivery problem" })).toBeVisible()
  await open("raise/delivery", { unavailable: true })
  await heading("This form isn't available")
  await open(`tickets/delivery/${ticket().id}`, { broken: true })
  await heading("We couldn't load this ticket")
  await open("tickets/delivery/55555555-5555-4555-8555-555555555555")
  await heading("We couldn't find this ticket")
  await open(`tickets/delivery/${ticket().id}`, { refusesLogout: true })
  await expect(page.getByLabel("Your reply")).toBeVisible()
  await page.getByRole("button", { name: "Sign out" }).click()
  await expect(page.getByRole("alert")).toContainText("We couldn't sign you out.")
  is = {}
  await page.getByRole("button", { name: "Sign out" }).click()
  await heading("Sign in to support")

  // Company sign-in's pages (ADR-017-E3).
  await open("company/consent?connection=c", { refusesStart: true })
  await page.getByRole("checkbox").check()
  await page.getByRole("button", { name: "Continue" }).click()
  await expect(page.getByRole("alert")).toContainText("We can't sign you in right now.")
  is = {}
  await page.getByRole("button", { name: "Continue" }).click()
  await heading("We couldn't sign you in")
  await open("company/pending")
  await heading("Waiting for approval")
  await open("company/unreachable?connection=c")
  await heading("We can't reach your sign-in page")
  session = true
  await open("company/done")
  await heading("My tickets")

  expect(violations).toEqual([])
  expect(elsewhere).toEqual([])
})
