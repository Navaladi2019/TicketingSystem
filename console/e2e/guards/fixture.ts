// The guarded test: every console e2e journey runs through this fixture. It records a HAR for the
// whole browser context and, when the test ends, closes the context and fails the test on any CI-C1
// breach (the HAR contract, the display name in a URL or a console log line), any CSP violation or
// uncaught page error. Storage (CI-C3) and axe (CI-C7) are checked by the journey at each state with
// `guard.storage(page, label)` and `guard.a11y(page, label)`, which collect rather than throw, so one
// run reports every breach; the fixture fails the test on any of them at the end.
import { mkdirSync, readFileSync } from "node:fs"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import { test as base, expect, type BrowserContext, type Page } from "@playwright/test"

import { axeProblems } from "./a11y.ts"
import { checkHar, checkLogs, loadContractFile, type Har } from "./har.ts"
import { retryStalledLoads, STALL_MS, withoutAbandoned } from "./stall.ts"
import { checkStorage, dumpStorage } from "./storage.ts"

export const SPEC = fileURLToPath(new URL("../../../api/openapi.bundled.yaml", import.meta.url))
const contract = loadContractFile(SPEC)

export interface Guard {
  context: BrowserContext
  page: Page
  /** Origins the run is checked against; set by the test once it knows them (the stub's port). */
  setOrigins(consoleOrigin: string, issuer: string): void
  /** Texts that must never reach a URL or a console log line (the tenant display name, ADR-013-E1). */
  forbid(...texts: string[]): void
  /** CI-C3 at this state; collects the breaches under `label`. */
  storage(page: Page, label: string): Promise<void>
  /** CI-C7 at this state; collects the serious and critical findings under `label`. */
  a11y(page: Page, label: string): Promise<void>
  /** Wires CSP and error watching into a second tab of the same context. */
  watch(page: Page): Promise<void>
  /** The labels a11y() and storage() ran at, in order (evidence for the kit). */
  states: { a11y: string[]; storage: string[] }
  /** The log lines of the WebKit page-load retries in this test (TICK-1597, guards/stall.ts). */
  stalls: string[]
}

async function watchPage(page: Page, problems: string[], logs: string[]) {
  await page.addInitScript(() => {
    document.addEventListener("securitypolicyviolation", (e) => console.error(`[csp] ${e.violatedDirective} ${e.blockedURI}`))
  })
  page.on("pageerror", (e) => problems.push(`page error: ${e.message}`))
  page.on("console", (m) => {
    logs.push(m.text())
    if (m.text().startsWith("[csp] ")) problems.push(`CSP violation: ${m.text().slice(6)}`)
  })
}

export const test = base.extend<{ guard: Guard; stallMs: number }>({
  /** How long a WebKit page load may wait for its HTML response before it is opened again (guards/stall.ts). */
  stallMs: [STALL_MS, { option: true }],
  guard: async ({ browser, browserName, stallMs }, use, info) => {
    const dir = info.outputPath("har")
    mkdirSync(dir, { recursive: true })
    const harPath = join(dir, "run.har")
    const { baseURL, viewport, userAgent, deviceScaleFactor, isMobile, hasTouch, locale } = info.project.use
    const context = await browser.newContext({ baseURL, viewport, userAgent, deviceScaleFactor, isMobile, hasTouch, locale, recordHar: { path: harPath, content: "omit" } })
    const page = await context.newPage()
    const problems: string[] = []
    const logs: string[] = []
    const forbidden: string[] = []
    let origins: { consoleOrigin: string; issuer: string } | null = null
    const states = { a11y: [] as string[], storage: [] as string[] }
    const stalls: string[] = []
    const abandoned: string[] = []
    // TICK-1597 (WebKit 327297): in WebKit, a page.goto whose HTML never answers is opened once more.
    const retry = (p: Page) => {
      if (browserName !== "webkit") return
      retryStalledLoads(p, {
        stallMs,
        test: info.titlePath.slice(1).join(" › "),
        abandoned,
        log: (line) => {
          stalls.push(line)
          console.log(line)
        },
      })
    }
    retry(page)
    context.on("page", retry)
    // Which document asked for each URL: Keycloak's own pages are judged by Keycloak, not by CI-C1.
    const frameOrigins = new Map<string, Set<string>>()
    // What the browser loaded as a document: CI-C1 never takes a request's own Accept header for it.
    const navigations = new Set<string>()
    context.on("request", (r) => {
      if (r.isNavigationRequest()) navigations.add(r.url())
      let origin = ""
      try {
        origin = new URL(r.frame().url()).origin
      } catch {
        return
      }
      if (r.isNavigationRequest()) return
      const set = frameOrigins.get(r.url()) ?? new Set<string>()
      set.add(origin)
      frameOrigins.set(r.url(), set)
    })
    await watchPage(page, problems, logs)
    await use({
      context,
      page,
      states,
      stalls,
      setOrigins: (consoleOrigin, issuer) => void (origins = { consoleOrigin, issuer }),
      forbid: (...texts) => void forbidden.push(...texts),
      storage: async (p, label) => {
        states.storage.push(label)
        for (const f of checkStorage(await dumpStorage(p))) problems.push(`CI-C3 at "${label}": ${f}`)
      },
      a11y: async (p, label) => {
        states.a11y.push(label)
        for (const f of await axeProblems(p)) problems.push(`CI-C7 at "${label}": ${f}`)
      },
      watch: (p) => watchPage(p, problems, logs),
    })
    await context.close() // writes the HAR
    // Assigned in a closure, so TypeScript cannot see it change.
    const checked = origins as { consoleOrigin: string; issuer: string } | null
    if (!checked) throw new Error("guard: the test never called setOrigins()")
    const har = withoutAbandoned(JSON.parse(readFileSync(harPath, "utf8")) as Har, abandoned)
    await info.attach("har", { path: harPath, contentType: "application/json" })
    const issuerOrigin = new URL(checked.issuer).origin
    // Only URLs that no console document ever asked for.
    const providerPageRequests = new Set([...frameOrigins].filter(([, o]) => o.has(issuerOrigin) && !o.has(checked.consoleOrigin)).map(([u]) => u))
    for (const f of checkHar(har, contract, { ...checked, forbidden, providerPageRequests, navigations })) problems.push(`CI-C1: ${f}`)
    for (const f of checkLogs(logs, forbidden)) problems.push(`CI-C1: ${f}`)
    expect(problems, "console guards (CI-C1, CI-C3, CI-C7, CSP, page errors)").toEqual([])
  },
})

export { expect }
