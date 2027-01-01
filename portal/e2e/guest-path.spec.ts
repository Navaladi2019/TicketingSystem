// The guest's screens on the built page, under nava-portal's content policy, over a fake API (TICK-1727). It runs
// in Chromium with the other built checks, and in WebKit, which drops our Secure cookie over plain http.
import { createServer, type Server } from "node:http"
import type { AddressInfo } from "node:net"
import { expect, test } from "@playwright/test"

import { ticket, type Call } from "../test/component/fake"
import { world } from "../test/component/guest-world"
import { sendPage } from "./built-page"

let server: Server
let base = ""
let tenant = world()

test.beforeAll(async () => {
  server = createServer(async (req, res) => {
    const url = new URL(req.url!, "http://localhost")
    const api = url.pathname.startsWith("/api/") || /^\/portal\/(config|puzzle|code|code\/verify|logout|guest|guest\/lookup)$/.test(url.pathname)
    if (!api) return sendPage(res, url.pathname)
    let text = ""
    for await (const chunk of req) text += chunk
    const call: Call = { method: req.method!, path: url.pathname, search: url.searchParams, body: text ? JSON.parse(text) : undefined, headers: new Headers(req.headers as Record<string, string>) }
    const route = tenant.routes[`${call.method} ${call.path}`]
    const answer = route === undefined ? { status: 404, body: { code: "not_found" } } : typeof route === "function" ? await route(call) : route
    res.writeHead(answer.status ?? 200, { "Content-Type": "application/json" })
    res.end(answer.status === 204 ? undefined : JSON.stringify(answer.body ?? {}))
  })
  await new Promise<void>((done) => server.listen(0, "127.0.0.1", done))
  base = `http://localhost:${(server.address() as AddressInfo).port}`
})

test.afterAll(() => server.close())

test("the guest's whole path breaks no content policy and keeps the code out of the address and storage", async ({ page }) => {
  tenant = world({ config: { consent: { version: "1", text: "We keep your tickets." } } })
  const violations: string[] = []
  const requests: string[] = []
  page.on("console", (m) => {
    if (/content security policy/i.test(m.text())) violations.push(m.text())
  })
  page.on("request", (r) => requests.push(r.url()))
  await page.addInitScript(() => {
    document.addEventListener("securitypolicyviolation", (e) => console.error(`content security policy: ${e.violatedDirective} ${e.blockedURI}`))
  })
  const h1 = (name: string) => expect(page.getByRole("heading", { level: 1, name })).toBeVisible()
  const storages = () => page.evaluate(() => JSON.stringify([{ ...window.localStorage }, { ...window.sessionStorage }, window.location.href]))

  await page.goto(`${base}/portal/`)
  await page.getByRole("link", { name: "Continue without email" }).click()
  await h1("Before you raise a ticket")
  await page.getByRole("checkbox").check()
  await page.getByRole("button", { name: "Continue" }).click()
  await page.getByLabel(/Summary/).fill("Parcel arrived with a broken lid")
  await page.getByLabel(/Description/).fill("The lid was cracked.")
  await page.getByRole("button", { name: "Submit ticket" }).click()
  await h1("Keep your ticket code")
  await page.getByRole("button", { name: "Copy code" }).click()
  await expect(page.getByText(/Code copied|couldn't copy/)).toBeVisible()
  expect(await storages()).not.toContain("K7MW")
  await page.getByRole("button", { name: "I've kept it, open my ticket" }).click()
  await h1("Parcel arrived with a broken lid")
  await page.getByRole("button", { name: "Sign out" }).click()
  await h1("Sign in to support")
  await page.getByRole("link", { name: "I have a ticket code" }).click()
  await page.getByLabel("Ticket code", { exact: true }).fill("k7mw 4qxr 9tdh")
  await page.getByRole("button", { name: "Open ticket" }).click()
  await h1("Parcel arrived with a broken lid")
  expect(page.url()).toBe(`${base}/portal/tickets/delivery/${ticket().id}`)

  // A customer's claim.
  tenant = world({ session: "customer" })
  tenant.once("POST /api/v1/guest-tickets:claim", { body: { entity_type: "delivery", id: ticket().id, number: ticket().number } })
  await page.goto(`${base}/portal/claim`)
  await page.getByLabel("Ticket code", { exact: true }).fill("K7MW-4QXR-9TDH")
  await page.getByRole("button", { name: "Move to my account" }).click()
  await h1("Ticket moved to your account")

  expect(requests.filter((r) => /K7MW/i.test(r) || !r.startsWith(base))).toEqual([])
  expect(violations).toEqual([])
})
