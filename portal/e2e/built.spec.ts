// The built page served with the Content-Security-Policy nava-portal sends, read from its Go source so the two
// cannot drift. Every screen is walked, the bot puzzle's worker included: the browser must report no violation.
import { readFileSync } from "node:fs"
import { createServer, type Server } from "node:http"
import type { AddressInfo } from "node:net"
import { extname, join } from "node:path"
import { fileURLToPath } from "node:url"
import { expect, test } from "@playwright/test"

import { CONFIG, ME, problem, signedIn, ticket, type Answer } from "../test/component/fake"

const DIST = fileURLToPath(new URL("../dist/", import.meta.url))
const source = readFileSync(new URL("../../internal/portalbundle/portalbundle.go", import.meta.url), "utf8")
const CSP = [...source.slice(source.indexOf("const CSP = "), source.indexOf("//go:embed")).matchAll(/"([^"]*)"/g)].map((m) => m[1]).join("")
const TYPES: Record<string, string> = { ".html": "text/html; charset=utf-8", ".js": "text/javascript", ".css": "text/css", ".woff2": "font/woff2" }

let server: Server
let base = ""
let session = false

function api(method: string, path: string): Answer {
  if (path === "/portal/config") return { body: { ...CONFIG, consent: { version: "1", text: "We keep your tickets." }, banner: "Planned work tonight." } }
  if (path === "/portal/puzzle") return { body: { puzzle: "p", bits: 8 } }
  if (path === "/portal/code") return { status: 202, body: {} }
  if (path === "/portal/code/verify") {
    session = true
    return { body: { status: "signed_in" } }
  }
  if (path === "/portal/logout") {
    session = false
    return { status: 204 }
  }
  if (!session) return problem(401, "invalid_token")
  if (path === "/api/v1/me") return { body: ME }
  const route = signedIn()[`${method} ${path}`]
  return typeof route === "object" ? route : problem(404, "not_found")
}

test.beforeAll(async () => {
  server = createServer((req, res) => {
    const path = new URL(req.url!, "http://localhost").pathname
    const page = path.startsWith("/portal/") && !/^\/portal\/(config|puzzle|code|code\/verify|logout)$/.test(path)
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
  const heading = (name: string) => expect(page.getByRole("heading", { level: 1, name })).toBeVisible()

  await page.goto(`${base}/portal/`)
  await heading("Sign in to support")
  await page.getByLabel("Email address").fill("pat@customer.example")
  await page.getByRole("button", { name: "Send code" }).click()
  await heading("Enter your code")
  await page.getByLabel("Code").fill("ABCD2345")
  await page.getByRole("checkbox").check()
  await page.getByRole("button", { name: "Sign in" }).click()
  await heading("My tickets")
  await page.getByRole("link", { name: "Raise a ticket" }).click()
  await expect(page.getByRole("button", { name: "Submit ticket" })).toBeVisible()
  await page.goto(`${base}/portal/tickets/delivery/${ticket().id}`)
  await expect(page.getByLabel("Your reply")).toBeVisible()
  await page.getByRole("button", { name: "Sign out" }).click()
  await heading("Sign in to support")

  expect(violations).toEqual([])
  expect(elsewhere).toEqual([])
})
