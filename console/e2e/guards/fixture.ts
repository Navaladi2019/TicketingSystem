// The guarded test: every console e2e journey runs through this fixture. It records a HAR for the
// whole browser context and, when the test ends, closes the context and fails the test on any CI-C1
// breach (the HAR contract, the display name in a URL or a console log line), any CSP violation or
// uncaught page error. Storage (CI-C3) and axe (CI-C7) are checked by the journey at each state with
// `guard.storage(page, label)` and `guard.a11y(page, label)`, which collect rather than throw, so one
// run reports every breach; the fixture fails the test on any of them at the end.
import { mkdirSync, readFileSync } from "node:fs"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import { test as base, expect, type BrowserContext, type Page, type Request } from "@playwright/test"

import { axeProblems } from "./a11y.ts"
import { closeContext } from "./close.ts"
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
  /**
   * Values that must never reach a screen or an API response body (a masked field's value, TICK-1429 criterion 2).
   * The HAR omits bodies, so the guard reads every `/api/` response and the text of every open page itself, at each
   * a11y/storage state and when the test ends. What the console sends is read too (URLs and request bodies). A number is also looked for as `424,242` and `424.242`.
   */
  forbidValue(...values: string[]): void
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

/**
 * Runs in every page before its own scripts: reports the body of each call made with fetch(). In Chromium, Playwright's
 * postData() is null for the SDK's calls unless the test routes them (canary/harness.ts does), so the network events alone
 * do not show what the console sends.
 */
function reportSentBodies() {
  const w = window as unknown as { __navaSent?: (method: string, url: string, body: string | null) => Promise<void> }
  /* eslint-disable no-restricted-properties -- wraps the console's own fetch to read what it sends */
  const real = window.fetch
  window.fetch = function (input: RequestInfo | URL, init?: RequestInit) {
    try {
      // A clone: the call itself still sends the original, whose body can be read only once.
      const copy = new Request(input instanceof Request ? input.clone() : input, init)
      const { method, url } = copy
      if (method !== "GET" && method !== "HEAD")
        copy.text().then(
          (body) => void w.__navaSent?.(method, url, body),
          () => void w.__navaSent?.(method, url, null),
        )
    } catch {
      // Not reported, so the guard counts the body as unread.
    }
    return real.call(window, input, init)
  }
  /* eslint-enable no-restricted-properties */
}

export const test = base.extend<{ guard: Guard; stallMs: number }>({
  /** How long a WebKit page load may wait for its HTML response before it is opened again (guards/stall.ts). */
  stallMs: [STALL_MS, { option: true }],
  guard: async ({ browser, browserName, stallMs }, use, info) => {
    const title = info.titlePath.slice(1).join(" › ")
    const dir = info.outputPath("har")
    mkdirSync(dir, { recursive: true })
    const harPath = join(dir, "run.har")
    const { baseURL, viewport, userAgent, deviceScaleFactor, isMobile, hasTouch, locale } = info.project.use
    const context = await browser.newContext({ baseURL, viewport, userAgent, deviceScaleFactor, isMobile, hasTouch, locale, recordHar: { path: harPath, content: "omit" } })
    // What the pages say they sent, by "METHOD url": null for a body the page could not read either.
    const reported = new Map<string, (string | null)[]>()
    await context.exposeBinding("__navaSent", (_source, method: string, url: string, body: string | null) => {
      const key = `${method} ${url}`
      reported.set(key, [...(reported.get(key) ?? []), body])
    })
    await context.addInitScript(reportSentBodies)
    const page = await context.newPage()
    const problems: string[] = []
    const logs: string[] = []
    const forbidden: string[] = []
    const valuesForbidden: string[] = []
    const bodyReads: Promise<void>[] = []
    const variants = () => valuesForbidden.flatMap((v) => (/^\d{4,}$/.test(v) ? [v, Number(v).toLocaleString("en-US"), Number(v).toLocaleString("de-DE")] : [v]))
    // Bodies the guard could not check. They only matter to a test that looks for a value, which is known at the end
    // (forbidValue may come after the first request), so they are kept apart from `problems` until then.
    const unchecked: string[] = []
    // Every body read, judged at the end for the same reason: forbidValue may come after the body did.
    const bodies: { where: string; text: string }[] = []
    const sentTexts: string[] = []
    // The /api/ writes whose body the network event does not give, by "METHOD url": each needs a report from its page.
    const needReport = new Map<string, number>()
    // The /api/ requests that have not finished: a response that comes after the last check is still read.
    const open = new Set<Request>()
    const isApi = (r: Request) => {
      try {
        return new URL(r.url()).pathname.startsWith("/api/")
      } catch {
        return false
      }
    }
    context.on("request", (r) => {
      sentTexts.push(r.url(), r.postData() ?? "")
      if (isApi(r)) open.add(r)
      // A redirected call repeats the body of the first one.
      if (isApi(r) && !["GET", "HEAD"].includes(r.method()) && r.postData() === null && !r.redirectedFrom()) {
        const key = `${r.method()} ${r.url()}`
        needReport.set(key, (needReport.get(key) ?? 0) + 1)
      }
    })
    context.on("requestfinished", (r) => void open.delete(r))
    context.on("requestfailed", (r) => {
      open.delete(r)
      // A call the page itself cancelled (a route change) has nothing to check; a connection cut or reset may have held the value, and as canary/harness.ts does (N4) it fails closed.
      const why = r.failure()?.errorText ?? ""
      if (isApi(r) && !/ERR_ABORTED|aborted|cancel/i.test(why)) unchecked.push(`CI-C1: ${r.method()} ${new URL(r.url()).pathname} failed (${why}), so its body was not checked`)
    })
    context.on("response", (r) => {
      let path = ""
      try {
        path = new URL(r.url()).pathname
      } catch {
        return
      }
      if (!path.startsWith("/api/")) return
      bodyReads.push(
        r.text().then(
          (text) => void bodies.push({ where: `${r.request().method()} ${path}`, text }),
          () => {
            // Only a redirect has no body. Any other body the guard cannot read is one it did not check (as canary/harness.ts: unreadable).
            const status = r.status()
            if (!(status >= 300 && status < 400)) unchecked.push(`CI-C1: the body of ${r.request().method()} ${path} (${status}) could not be read, so it was not checked`)
          },
        ),
      )
    })
    const checkPages = async (label: string) => {
      for (const p of context.pages()) {
        let text = ""
        try {
          // innerText leaves out what is typed in a field, so the field values are read as well.
          text = await p.evaluate(() => [document.body?.innerText ?? "", ...[...document.querySelectorAll("input, textarea, select")].map((e) => (e as HTMLInputElement).value)].join("\n"))
        } catch {
          continue // a page that is navigating or closed
        }
        for (const v of variants()) if (text.includes(v)) problems.push(`CI-C1: a forbidden value is on the page at "${label}"`)
      }
    }
    let origins: { consoleOrigin: string; issuer: string } | null = null
    const states = { a11y: [] as string[], storage: [] as string[] }
    const stalls: string[] = []
    const abandoned: string[] = []
    // TICK-1597 (WebKit 327297): in WebKit, a page.goto whose HTML never answers is opened once more.
    const retry = (p: Page) => {
      if (browserName !== "webkit") return
      retryStalledLoads(p, {
        stallMs,
        test: title,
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
      forbidValue: (...values) => void valuesForbidden.push(...values),
      storage: async (p, label) => {
        states.storage.push(label)
        await checkPages(label)
        for (const f of checkStorage(await dumpStorage(p))) problems.push(`CI-C3 at "${label}": ${f}`)
      },
      a11y: async (p, label) => {
        states.a11y.push(label)
        await checkPages(label)
        for (const f of await axeProblems(p)) problems.push(`CI-C7 at "${label}": ${f}`)
      },
      watch: (p) => watchPage(p, problems, logs),
    })
    // A response that is still coming is waited for (bounded): its body is read and checked before the run is judged.
    if (valuesForbidden.length > 0) await new Promise((ok) => setTimeout(ok, 250)) // a request the page just made reaches the context's request event first
    const deadline = Date.now() + (valuesForbidden.length > 0 ? 10_000 : 0)
    for (let seen = -1; (open.size > 0 || seen !== bodyReads.length) && Date.now() < deadline; ) {
      seen = bodyReads.length
      await Promise.all(bodyReads)
      if (open.size > 0) await new Promise((ok) => setTimeout(ok, 50))
    }
    if (open.size > 0) unchecked.push(`CI-C1: ${open.size} /api/ request(s) had not finished 10 s after the test, so their bodies were not checked`)
    await checkPages("the end of the test")
    await Promise.all(bodyReads)
    await closeContext(context, title, problems) // writes the HAR
    // Everything sent and received is judged after the close: a call the page made during the last check ends there.
    await Promise.all(bodyReads) // closing ends every read that was still open, so each one is now a text or unchecked
    for (const b of bodies) for (const v of variants()) if (b.text.includes(v)) problems.push(`CI-C1: a forbidden value is in the body of ${b.where}`)
    for (const [key, sent] of needReport) {
      const read = (reported.get(key) ?? []).filter((b) => b !== null).length
      const [method, url] = key.split(" ") as [string, string]
      if (read < sent) unchecked.push(`CI-C1: ${sent - read} request body(ies) of ${method} ${new URL(url).pathname} could not be read, so they were not checked`)
    }
    sentTexts.push(...[...reported.values()].flat().flatMap((b) => b ?? []))
    // A test that looks for a value fails closed on a body it could not check; one that looks for none has nothing to miss.
    if (valuesForbidden.length > 0) problems.push(...unchecked)
    // The value in a URL, a request body or a console line is a leak too.
    const encoded = (v: string) => [v, encodeURIComponent(v)]
    for (const v of variants().flatMap(encoded)) {
      if (sentTexts.some((u) => u.includes(v))) problems.push("CI-C1: a forbidden value is in a request URL or body")
      if (logs.some((l) => l.includes(v))) problems.push("CI-C1: a forbidden value is in a console line")
    }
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
