// Throwaway probe (TICK-1729): what NVDA would say on the guest path. Never merged.
import { readFileSync } from "node:fs"
import { createServer, type Server } from "node:http"
import type { AddressInfo } from "node:net"
import { expect, test } from "@playwright/test"
import { type Call } from "../test/component/fake"
import { world } from "../test/component/guest-world"
import { sendPage } from "./built-page"

let server: Server
let base = ""
const tenant = world({ config: { consent: { version: "1", text: "We keep your tickets." } } })
const SLOW = ["POST /api/v1/records/delivery", "POST /portal/guest/lookup"]

test.beforeAll(async () => {
  server = createServer(async (req, res) => {
    const url = new URL(req.url!, "http://localhost")
    const api = url.pathname.startsWith("/api/") || /^\/portal\/(config|puzzle|code|code\/verify|logout|guest|guest\/lookup)$/.test(url.pathname)
    if (!api) return sendPage(res, url.pathname)
    let text = ""
    for await (const chunk of req) text += chunk
    const call: Call = { method: req.method!, path: url.pathname, search: url.searchParams, body: text ? JSON.parse(text) : undefined, headers: new Headers(req.headers as Record<string, string>) }
    const name = `${call.method} ${call.path}`
    if (SLOW.includes(name)) await new Promise((r) => setTimeout(r, 4000))
    const route = tenant.routes[name]
    const answer = route === undefined ? { status: 404, body: { code: "not_found" } } : typeof route === "function" ? await route(call) : route
    res.writeHead(answer.status ?? 200, { "Content-Type": "application/json" })
    res.end(answer.status === 204 ? undefined : JSON.stringify(answer.body ?? {}))
  })
  await new Promise<void>((done) => server.listen(0, "127.0.0.1", done))
  base = `http://localhost:${(server.address() as AddressInfo).port}`
})
test.afterAll(() => server.close())

test("guest path with NVDA", async ({ page }) => {
  test.setTimeout(180_000)
  const LOG = process.env.NVDA_LOG!
  const spoken = () => readFileSync(LOG, "utf8").split(/\r?\n/).filter((l) => l.startsWith("Speaking "))
  let seen = spoken().length
  const heard: Record<string, string> = {}
  const step = async (name: string, wait = 3000) => {
    await page.waitForTimeout(wait)
    const all = spoken()
    heard[name] = all.slice(seen).join("\n")
    console.log(`\n### ${name}\n${heard[name]}`)
    seen = all.length
  }
  /** Keyboard only: Tab until the named control has focus. */
  const tabTo = async (name: string | RegExp, role: "link" | "button" | "checkbox" | "textbox", press = "Tab") => {
    const target = page.getByRole(role, { name, exact: typeof name === "string" })
    await target.waitFor()
    for (let i = 0; i < 40; i++) {
      if (await target.evaluate((e) => e === document.activeElement)) return
      await page.keyboard.press(press)
      await page.waitForTimeout(250)
      console.log("  focus:", await page.evaluate(() => `${document.hasFocus()} ${document.activeElement?.tagName} ${(document.activeElement?.textContent ?? "").trim().slice(0, 40)}`))
    }
    throw new Error(`Tab never reached ${name}`)
  }
  const h1 = (name: string) => expect(page.getByRole("heading", { level: 1, name })).toBeVisible({ timeout: 20_000 })

  await page.goto(`${base}/portal/`)
  await page.bringToFront()
  await step("sign-in page", 8000)
  await tabTo("Continue without email", "link")
  await page.keyboard.press("Enter")
  await h1("Before you raise a ticket")
  await step("consent")
  await tabTo(/.*/, "checkbox")
  await page.keyboard.press("Space")
  await tabTo("Continue", "button")
  await page.keyboard.press("Enter")
  await page.getByLabel(/Summary/).waitFor()
  await step("form")
  await tabTo(/Summary/, "textbox")
  await page.keyboard.type("Parcel arrived with a broken lid")
  await tabTo(/Description/, "textbox")
  await page.keyboard.type("The lid was cracked.")
  await tabTo("Submit ticket", "button")
  await step("before submit")
  await page.keyboard.press("Enter")
  await step("SUBMIT: expect Saving", 3500)
  await h1("Keep your ticket code")
  await step("code page")
  await tabTo("Copy code", "button")
  await step("before copy", 1500)
  await page.keyboard.press("Enter")
  await step("COPY: expect Code copied")
  const clip = await page.getByText(/Code copied|couldn't copy/).first().textContent()
  console.log("page says:", clip)
  await tabTo("I've kept it, open my ticket", "button")
  await page.keyboard.press("Enter")
  await h1("Parcel arrived with a broken lid")
  await step("ticket")
  await tabTo("Sign out", "button", "Shift+Tab")
  await page.keyboard.press("Enter")
  await h1("Sign in to support")
  await page.bringToFront()
  await step("signed out")
  await tabTo("I have a ticket code", "link")
  await page.keyboard.press("Enter")
  await page.getByLabel("Ticket code", { exact: true }).waitFor()
  await step("code screen")
  await page.keyboard.press("Control+V")
  console.log("pasted:", await page.getByLabel("Ticket code", { exact: true }).inputValue())
  await tabTo("Open ticket", "button")
  await step("before open", 1500)
  await page.keyboard.press("Enter")
  await step("OPEN: expect Checking", 3500)
  await h1("Parcel arrived with a broken lid")
  await step("ticket again")

  expect.soft(heard["SUBMIT: expect Saving"]).toContain("Saving")
  expect.soft(heard["COPY: expect Code copied"]).toContain("Code copied")
  expect.soft(heard["OPEN: expect Checking"]).toContain("Checking")
})
