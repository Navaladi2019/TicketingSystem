// WebKit's whole path (ADR-017-E3). WebKit drops a `__Host-` `Secure` cookie over plain http, so the local stack
// can't sign it in; here the built page runs under nava-portal's own content policy against a fake company, on
// another origin. Button, typed address and direct link, with and without a consent text.
import { readFileSync } from "node:fs"
import { createServer, type Server } from "node:http"
import type { AddressInfo } from "node:net"
import { extname, join } from "node:path"
import { fileURLToPath } from "node:url"
import { expect, test } from "@playwright/test"

import { CONFIG, ME, signedIn } from "../test/component/fake"

const DIST = fileURLToPath(new URL("../dist/", import.meta.url))
const source = readFileSync(new URL("../../internal/portalbundle/portalbundle.go", import.meta.url), "utf8")
const CSP = [...source.slice(source.indexOf("const CSP = "), source.indexOf("//go:embed")).matchAll(/"([^"]*)"/g)].map((m) => m[1]).join("")
const TYPES: Record<string, string> = { ".html": "text/html; charset=utf-8", ".js": "text/javascript", ".css": "text/css", ".woff2": "font/woff2" }
const ID = "44444444-4444-4444-8444-444444444444"

let server: Server
let base = ""
let company = ""
let consent = ""
let session = false

test.beforeAll(async () => {
  server = createServer((req, res) => {
    const path = new URL(req.url!, "http://localhost").pathname
    const reply = (status: number, body: unknown) => {
      res.writeHead(status, { "Content-Type": "application/json" })
      res.end(JSON.stringify(body))
    }
    const go = (to: string) => {
      res.writeHead(302, { Location: to })
      res.end()
    }
    if (path === "/company") {
      res.writeHead(200, { "Content-Type": TYPES[".html"]! })
      return res.end(`<!doctype html><title>Company</title><h1>The company's page</h1><a href="${base}/portal/sso/callback/${ID}">Sign in</a>`)
    }
    if (path === "/portal/config") return reply(200, { ...CONFIG, company_sign_in: true, sign_in_buttons: [{ id: ID, label: "Acme account" }], consent: consent ? { version: "1", text: consent } : { version: "", text: "" } })
    if (path === "/portal/puzzle") return reply(200, { puzzle: "p", bits: 8 })
    if (path === "/portal/code") return reply(200, { connection: ID })
    if (path === "/portal/sso/start") {
      if (req.method === "POST") return reply(200, { location: company })
      return go(consent ? `/portal/company/consent?connection=${ID}` : company)
    }
    if (path === `/portal/sso/callback/${ID}`) {
      session = true
      return go("/portal/company/done")
    }
    if (path.startsWith("/api/")) {
      if (!session) return reply(401, { code: "invalid_token", status: 401 })
      if (path === "/api/v1/me") return reply(200, ME)
      const route = signedIn()[`${req.method} ${path}`]
      return typeof route === "object" ? reply(200, route.body) : reply(404, { status: 404 })
    }
    const rest = path.slice("/portal/".length)
    const name = extname(rest) ? rest : "index.html"
    res.writeHead(200, { "Content-Type": TYPES[extname(name)] ?? "application/octet-stream", "Content-Security-Policy": CSP })
    res.end(readFileSync(join(DIST, name)))
  })
  await new Promise<void>((done) => server.listen(0, "127.0.0.1", done))
  const { port } = server.address() as AddressInfo
  base = `http://localhost:${port}`
  company = `http://127.0.0.1:${port}/company`
})

test.afterAll(() => server.close())

for (const text of ["", "Acme keeps your tickets."]) {
  test(`button, typed address and direct link, ${text ? "with" : "without"} a consent text`, async ({ page }) => {
    consent = text
    const violations: string[] = []
    page.on("console", (m) => {
      if (/content security policy/i.test(m.text())) violations.push(m.text())
    })
    // The bot puzzle takes a random number of tries, so a typed address can take some seconds.
    const heading = (name: string) => expect(page.getByRole("heading", { level: 1, name })).toBeVisible({ timeout: 60_000 })
    const agree = async () => {
      if (!text) return
      await heading("Before you sign in")
      await expect(page.getByLabel("I agree")).not.toBeChecked()
      await page.getByLabel("I agree").check()
      await page.getByRole("button", { name: "Continue" }).click()
    }
    const atTheCompany = async () => {
      await heading("The company's page")
      await page.getByRole("link", { name: "Sign in" }).click()
      await heading("My tickets")
      expect(new URL(page.url()).pathname).toBe("/portal/")
    }
    const ways = [
      async () => {
        await page.goto(`${base}/portal/`)
        await page.getByRole("link", { name: "Sign in with Acme account" }).click()
      },
      async () => {
        await page.goto(`${base}/portal/`)
        await page.getByLabel("Email address").fill("pat@customer.example")
        await page.getByRole("button", { name: "Send code" }).click()
      },
      async () => {
        await page.goto(`${base}/portal/sso/start?connection=${ID}&agreed=1`)
      },
    ]
    for (const way of ways) {
      session = false
      await way()
      await agree()
      await atTheCompany()
    }

    // Back from the company's page shows the page that was left, never a frozen Sending you.
    session = false
    await ways[0]!()
    await agree()
    await heading("The company's page")
    await page.goBack()
    await heading(text ? "Before you sign in" : "Sign in to support")
    expect(violations).toEqual([])
  })
}
