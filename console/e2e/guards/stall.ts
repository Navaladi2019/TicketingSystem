// TICK-1597: WebKit sometimes never finishes a page load that switches browsing context group, which
// our Cross-Origin-Opener-Policy: same-origin header makes every load from a page without it do
// (WebKit bug 327297, https://bugs.webkit.org/show_bug.cgi?id=327297; open, no fix in Playwright
// 1.65.2 or 1.66.0). The server answers; WebKit never reports the response, and the test hangs until
// its own timeout. Opening the same URL again worked every time we measured it.
//
// So in WebKit only, the guarded fixture wraps page.goto: if the load's HTML request has had no response
// after `stallMs` (15 s), it opens the same URL once more and logs one line. A second stall fails the
// test. Any response counts, a 4xx or 5xx included; a network error is not retried; a slow page whose
// HTML has arrived is left to load.
//
// The console then sends a signed-out browser on to Keycloak, and that page request can stall the same way.
// page.goto has returned by then, so the sign-in helpers open the console with openSignIn(), which applies
// the same rules to the request to Keycloak. Any other redirect or in-page navigation that stalls still
// fails the test (known limit, TICK-1597).
//
// Remove this file, and its uses, once Playwright ships a WebKit with 327297 fixed.
import { test, type Page, type Request, type Response } from "@playwright/test"

import type { Har } from "./har.ts"

/** Kept at 15 s on purpose: WebKit 327297 reports that retrying while a slow page still loads stalls more. */
export const STALL_MS = 15_000

export interface StallOptions {
  stallMs: number
  /** The test's title, for the log line. */
  test: string
  log: (line: string) => void
  /** Receives the URL of each abandoned HTML request, for withoutAbandoned(). */
  abandoned: string[]
}

type Goto = Page["goto"]
type Attempt = { stalled: false; response: Response | null } | { stalled: true; request: string }

/** The HTML requests given up on, for isAbandoned(). */
const givenUp = new WeakSet<Request>()

/** Whether a retry gave up on this request: the browser never reported a response to it, and nobody should wait for one. */
export const isAbandoned = (r: Request): boolean => givenUp.has(r)

/** The options for a page the guard did not make: the default wait, logging to the job log. */
export function unguardedStallOptions(): StallOptions {
  return { stallMs: STALL_MS, test: test.info().titlePath.slice(1).join(" › "), log: (line) => console.log(line), abandoned: [] }
}

/** The options of each wrapped page, for openSignIn(). */
const wrapped = new WeakMap<Page, StallOptions>()

/** Wraps page.goto with the one retry described above. Call it only for WebKit pages. */
export function retryStalledLoads(page: Page, opts: StallOptions): void {
  wrapped.set(page, opts)
  const goto: Goto = page.goto.bind(page)
  page.goto = async (url, options) => {
    const first = await attempt(page, goto, url, options, opts.stallMs)
    if (!first.stalled) return first.response
    const path = pathOf(first.request)
    opts.abandoned.push(first.request)
    opts.log(`WebKit page load stalled (WebKit bug 327297): no HTML response after ${opts.stallMs / 1000} s; opening it once more. test: ${opts.test}; path: ${path}`)
    const second = await attempt(page, goto, url, options, opts.stallMs)
    if (!second.stalled) return second.response
    throw new Error(`page.goto: the page load of ${path} stalled twice in WebKit (no HTML response after ${opts.stallMs / 1000} s, two attempts; WebKit bug 327297)`)
  }
}

/** One page.goto; reports a stall when its main-frame HTML request has neither a response nor a failure after stallMs. */
async function attempt(page: Page, goto: Goto, url: string, options: Parameters<Goto>[1], stallMs: number): Promise<Attempt> {
  let html: Request | undefined
  let settled = false
  const onRequest = (r: Request) => {
    if (!html && r.isNavigationRequest() && r.frame() === page.mainFrame()) html = r
  }
  const onResponse = (r: Response) => void (r.request() === html && (settled = true))
  const onFailed = (r: Request) => void (r === html && (settled = true))
  page.on("request", onRequest)
  page.on("response", onResponse)
  page.on("requestfailed", onFailed)
  let timer: ReturnType<typeof setTimeout> | undefined
  const load = goto(url, options)
  try {
    const stall = new Promise<Attempt>((resolve) => {
      timer = setTimeout(() => {
        if (settled) return
        if (html) givenUp.add(html)
        resolve({ stalled: true, request: html?.url() ?? new URL(url, page.url()).href })
      }, stallMs)
    })
    const result = await Promise.race([load.then((response): Attempt => ({ stalled: false, response })), stall])
    // The abandoned load rejects once the next navigation replaces it; nobody waits for it.
    if (result.stalled) load.catch(() => {})
    return result
  } finally {
    clearTimeout(timer)
    page.off("request", onRequest)
    page.off("response", onResponse)
    page.off("requestfailed", onFailed)
  }
}

/**
 * Opens a console path as a signed-out user, whom the console sends on to Keycloak. In WebKit, a page request to
 * Keycloak that has had no response after stallMs is abandoned and the path opened once more; a second stall
 * throws. Once Keycloak answered, whatever it answered, this returns and the caller's own waits decide.
 * A page nobody wrapped gets the default wait and logs to the job log.
 */
export async function openSignIn(page: Page, path: string): Promise<void> {
  if (page.context().browser()?.browserType().name() !== "webkit") return void (await page.goto(path))
  const opts = wrapped.get(page) ?? unguardedStallOptions()
  const first = await signInAttempt(page, path, opts.stallMs)
  if (first === null) return
  opts.abandoned.push(first)
  opts.log(`WebKit sign-in stalled (WebKit bug 327297): no response from the sign-in page after ${opts.stallMs / 1000} s; opening ${path} once more. test: ${opts.test}; path: ${pathOf(first)}`)
  const second = await signInAttempt(page, path, opts.stallMs)
  if (second === null) return
  throw new Error(`sign-in: the page load of ${pathOf(second)} stalled twice in WebKit (no response after ${opts.stallMs / 1000} s, two attempts; WebKit bug 327297)`)
}

/** The OIDC authorization endpoint of a Keycloak realm: where the console sends a signed-out browser. */
const AUTHORIZE = /\/protocol\/openid-connect\/auth$/

/** One opening of the console; the URL of the page request to Keycloak if that stalled, else null. */
async function signInAttempt(page: Page, path: string, stallMs: number): Promise<string | null> {
  let authorize: Request | undefined
  let timer: ReturnType<typeof setTimeout> | undefined
  let settle: (stalled: string | null) => void = () => {}
  const settled = new Promise<string | null>((resolve) => (settle = resolve))
  const onRequest = (r: Request) => {
    if (authorize || !r.isNavigationRequest() || r.frame() !== page.mainFrame() || !AUTHORIZE.test(pathOf(r.url()))) return
    authorize = r
    clearTimeout(timer)
    timer = setTimeout(() => {
      givenUp.add(r)
      settle(r.url())
    }, stallMs)
  }
  const onResponse = (r: Response) => void (r.request() === authorize && settle(null))
  const onFailed = (r: Request) => void (r === authorize && settle(null))
  const onClose = () => settle(null)
  page.on("request", onRequest)
  page.on("response", onResponse)
  page.on("requestfailed", onFailed)
  page.on("close", onClose)
  const load = page.goto(path)
  try {
    // The stall can also keep the console page's own load event from firing, so it does not wait for the load.
    const stalled = await Promise.race([settled, load.then(() => {
      // The console never went to Keycloak: not a stall, so the caller's own waits report it.
      if (!authorize) timer = setTimeout(() => settle(null), stallMs)
      return settled
    })])
    if (stalled === null) await load
    // The abandoned load may reject once the next navigation replaces it; nobody waits for it.
    else load.catch(() => {})
    return stalled
  } finally {
    clearTimeout(timer)
    page.off("request", onRequest)
    page.off("response", onResponse)
    page.off("requestfailed", onFailed)
    page.off("close", onClose)
  }
}

/** The URL's path alone, no query or fragment: a sign-in URL carries a one-time code. */
function pathOf(url: string): string {
  try {
    return new URL(url).pathname
  } catch {
    return url.replace(/[?#].*$/, "")
  }
}

interface AnsweredEntry {
  request: { method: string; url: string }
  response?: { status?: number }
}

/**
 * The HAR without the abandoned HTML requests: for each abandoned URL, the first GET of it that never got
 * a response. Every other entry, the answered retry included, stays for the CI-C1 check.
 */
export function withoutAbandoned(har: Har, abandoned: string[]): Har {
  const entries = [...har.log.entries]
  for (const url of abandoned) {
    const i = entries.findIndex((e) => {
      const a = e as AnsweredEntry
      return a.request.method === "GET" && a.request.url === url && !((a.response?.status ?? 0) > 0)
    })
    if (i >= 0) entries.splice(i, 1)
  }
  return { ...har, log: { ...har.log, entries } }
}
