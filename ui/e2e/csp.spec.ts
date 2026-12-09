// ADR-013 spike S2, kept as a guard for every later ui/ change.
import { readdirSync, readFileSync } from "node:fs"
import type { Server } from "node:http"
import { fileURLToPath } from "node:url"
import { AxeBuilder } from "@axe-core/playwright"
import { expect, test, type Page } from "@playwright/test"

import { serve } from "./server.ts"

const dist = fileURLToPath(new URL("../dist", import.meta.url))
let url: string
let server: Server

test.beforeAll(async () => {
  ;({ url, server } = await serve(dist))
})
test.afterAll(() => {
  server.close()
})

type Violations = { __violations: string[] }

/** Opens the gallery and returns a check to call after every interaction. */
async function open(page: Page) {
  const errors: string[] = []
  page.on("console", (m) => {
    if (m.type() === "error" || /content.security.policy/i.test(m.text())) errors.push(m.text())
  })
  page.on("pageerror", (e) => errors.push(e.message))
  await page.addInitScript(() => {
    const w = window as unknown as Violations
    w.__violations = []
    document.addEventListener("securitypolicyviolation", (e) => w.__violations.push(`${e.violatedDirective} ${e.blockedURI}`))
  })
  await page.goto(url)
  await expect(page.getByRole("heading", { name: "Gallery" })).toBeVisible()
  return async (step: string) => {
    expect(await page.evaluate(() => (window as unknown as Violations).__violations), `CSP violations after ${step}`).toEqual([])
    expect(await page.evaluate(() => document.querySelectorAll("style").length), `<style> elements after ${step}`).toBe(0)
    expect(errors, `console errors after ${step}`).toEqual([])
  }
}

/**
 * Resolves once nothing is moving: no running or pending animation, and no element still in its
 * starting or ending style, on three frames in a row. A popover that has just opened can show an
 * empty getAnimations() for a frame before its enter transition begins (seen in WebKit on a slow
 * runner); axe would then measure half-faded colours.
 */
async function settled(page: Page) {
  await page.evaluate(async () => {
    const frame = () => new Promise<void>((resolve) => requestAnimationFrame(() => resolve()))
    const moving = () =>
      document.getAnimations().some((a) => a.pending || a.playState === "running") ||
      document.querySelector("[data-starting-style], [data-ending-style]") !== null
    let still = 0
    for (let i = 0; i < 300 && still < 3; i++) {
      await frame()
      still = moving() ? 0 : still + 1
    }
    if (still < 3) throw new Error("the page never stopped animating")
  })
}

async function axe(page: Page, step: string) {
  await settled(page)
  const { violations } = await new AxeBuilder({ page }).analyze()
  const bad = violations.filter((v) => v.impact === "serious" || v.impact === "critical")
  expect(bad.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(", ")}`), `axe after ${step}`).toEqual([])
}

// The overlays the spike names: how to open each one and the role that appears.
const OVERLAYS = [
  { name: "Open dialog", role: "dialog", control: "button" },
  { name: "Open drawer", role: "dialog", control: "button" },
  { name: "Open menu", role: "menu", control: "button" },
  { name: "Priority", role: "listbox", control: "combobox" },
] as const

async function openOverlay(page: Page, { name, role, control }: (typeof OVERLAYS)[number]) {
  const trigger = page.getByRole(control, { name, exact: true })
  await trigger.focus()
  await page.keyboard.press("Enter")
  await expect(page.getByRole(role)).toBeVisible()
  return trigger
}

for (const colorScheme of ["light", "dark"] as const) {
  test(`first render, ${colorScheme}`, async ({ page }) => {
    await page.emulateMedia({ colorScheme, reducedMotion: "reduce" })
    const check = await open(page)
    await check("first render")
    await axe(page, "first render")
    // Styled from --nava-*: the page background is the token's colour.
    const [body, token] = await page.evaluate(() => {
      const probe = document.createElement("div")
      probe.style.backgroundColor = "var(--nava-color-bg)"
      document.body.append(probe)
      const out = [getComputedStyle(document.body).backgroundColor, getComputedStyle(probe).backgroundColor]
      probe.remove()
      return out
    })
    expect(body).toBe(token)
  })
}

test("keyboard open and close of Dialog, Drawer, Menu, Select", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" })
  const check = await open(page)
  for (const overlay of OVERLAYS) {
    const trigger = await openOverlay(page, overlay)
    await check(`opening ${overlay.name}`)
    await page.keyboard.press("Escape")
    await expect(page.getByRole(overlay.role)).toBeHidden()
    await expect(trigger).toBeFocused()
    await check(`closing ${overlay.name}`)
  }
})

// axe has its own page per overlay: Playwright 1.65.2 Firefox crashes the page when a modal is closed
// after an axe scan of it (not reproducible without the scan, so the close is checked above).
for (const overlay of OVERLAYS) {
  test(`axe on the open ${overlay.name} overlay`, async ({ page }) => {
    await page.emulateMedia({ reducedMotion: "reduce" })
    const check = await open(page)
    await openOverlay(page, overlay)
    await axe(page, `opening ${overlay.name}`)
    await check(`axe on ${overlay.name}`)
  })
}

test("every other interaction stays inside the CSP", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" })
  const check = await open(page)

  await page.getByRole("textbox", { name: "Title" }).fill("hello")
  await page.getByRole("button", { name: "Primary" }).click()
  await check("Button and Input")

  await page.getByRole("combobox", { name: "Fruit" }).fill("Ban")
  await page.getByRole("option", { name: "Banana" }).click()
  await check("Combobox")

  await page.getByRole("button", { name: "2026-12-09" }).click()
  await expect(page.getByRole("grid")).toBeVisible()
  await axe(page, "Date Picker")
  await check("Date Picker open")
  await page.getByRole("grid").getByText("15", { exact: true }).click()
  await expect(page.getByRole("button", { name: "2026-12-15" })).toBeVisible()
  await check("Date Picker choose")

  await page.getByRole("tab", { name: "History" }).click()
  await expect(page.getByText("History panel")).toBeVisible()
  await check("Tabs")

  await page.getByRole("button", { name: "Show toast" }).click()
  await expect(page.getByText("Your change was saved.").first()).toBeVisible()
  await axe(page, "Toast")
  await check("Toast")

  await page.getByRole("button", { name: "Hover me" }).hover()
  await expect(page.getByText("Tooltip text")).toBeVisible()
  await check("Tooltip")

  await page.getByRole("link", { name: "2", exact: true }).click()
  await check("Pagination")

  await page.getByRole("button", { name: "Title" }).click()
  await expect(page.getByRole("columnheader", { name: "Title" })).toHaveAttribute("aria-sort", "ascending")
  await page.getByRole("checkbox", { name: "Select INC-1" }).click()
  await expect(page.getByRole("checkbox", { name: "Select INC-1" })).toBeChecked()
  await page.getByRole("button", { name: "Actions for INC-1" }).click()
  await expect(page.getByRole("menuitem", { name: "Assign to me" })).toBeVisible()
  await axe(page, "table row actions")
  await check("DataTable")
  await page.keyboard.press("Escape")

  const sidebar = page.getByRole("button", { name: "Toggle Sidebar" }).first()
  await sidebar.click()
  await sidebar.click()
  await check("Sidebar desktop")
  expect(await page.evaluate(() => [document.cookie, localStorage.length, sessionStorage.length])).toEqual(["", 0, 0])
})

for (const scan of [false, true]) {
  test(`Sidebar at mobile width ${scan ? "passes axe in" : "opens and closes"} its Sheet`, async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 800 })
    await page.emulateMedia({ reducedMotion: "reduce" })
    const check = await open(page)
    await page.getByRole("button", { name: "Toggle Sidebar" }).first().click()
    await expect(page.getByRole("dialog").getByRole("button", { name: "Queue" })).toBeVisible()
    await check("mobile sidebar open")
    if (scan) {
      await axe(page, "mobile sidebar")
      return
    }
    await page.keyboard.press("Escape")
    await expect(page.getByRole("dialog")).toBeHidden()
    await check("mobile sidebar close")
  })
}

// Negative tests: the guard above must see both failure modes, each on its own.
test("the guard catches an injected style element", async ({ page }) => {
  const check = await open(page)
  await page.evaluate(() => {
    const style = document.createElement("style")
    style.textContent = "body{outline:1px solid}"
    document.head.append(style)
  })
  await expect(check("injected style")).rejects.toThrow(/CSP violations|<style> elements/)
})

// Security review (PR #1174): the page is really under the exact D4 policy. Written out here, not
// imported from server.ts, so loosening or dropping the served header turns this file red.
const D4 =
  "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; " +
  "connect-src 'self' http://localhost:8081; form-action 'self' http://localhost:8081; " +
  "frame-ancestors 'none'; base-uri 'none'; object-src 'none'"

test("the page is served with the exact D4 headers and an empty csp-nonce meta", async ({ page }) => {
  const response = await page.goto(url)
  const headers = response!.headers()
  expect(headers["content-security-policy"]).toBe(D4)
  expect(headers["content-security-policy"]).not.toMatch(/unsafe-|nonce-|sha(256|384|512)-|\*/)
  expect(headers["x-content-type-options"]).toBe("nosniff")
  expect(headers["referrer-policy"]).toBe("no-referrer")
  expect(headers["cross-origin-opener-policy"]).toBe("same-origin")
  // One meta, no value: UI SDK must take the constructed-style-sheet path (ADR-013 D4).
  const metas = await page.evaluate(() =>
    [...document.querySelectorAll('meta[property="csp-nonce"]')].map((m) => [m.getAttribute("content"), m.getAttribute("nonce")]),
  )
  expect(metas).toEqual([[null, null]])
})

test("the browser enforces the policy: injected style and script raise violations and do not apply", async ({ page }) => {
  await open(page)
  await page.evaluate(() => {
    const style = document.createElement("style")
    style.textContent = "body{outline:3px solid red}"
    document.head.append(style)
    const script = document.createElement("script")
    script.textContent = "window.__inlineRan = true"
    document.head.append(script)
  })
  const directives = () => page.evaluate(() => (window as unknown as Violations).__violations.map((v) => v.split(" ")[0]))
  await expect.poll(directives).toEqual(expect.arrayContaining([expect.stringMatching(/^style-src/), expect.stringMatching(/^script-src/)]))
  expect(await page.evaluate(() => getComputedStyle(document.body).outlineStyle)).toBe("none")
  expect(await page.evaluate(() => (window as unknown as { __inlineRan?: boolean }).__inlineRan)).toBeUndefined()
})

test("built CSS has no @import url() and no remote url()", () => {
  const css = readdirSync(`${dist}/assets`).filter((f) => f.endsWith(".css"))
  expect(css.length).toBeGreaterThan(0)
  for (const file of css) {
    const text = readFileSync(`${dist}/assets/${file}`, "utf8")
    expect(text).not.toMatch(/@import/)
    expect(text).not.toMatch(/url\(\s*["']?(https?:)?\/\//)
  }
})
