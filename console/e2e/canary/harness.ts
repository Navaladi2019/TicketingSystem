// The browser canary check for field masks (ADR-013 D5, CI-C5, PLAN-014 contract C4, TICK-1379).
//
// A tenant has a masked role. The masked field `secret` holds CANARY-M-<uuid>, its readable sibling
// `visible` holds CANARY-V-<uuid>, on a record, in its history, in an audit diff and in the export range.
// Walking every registered screen as the masked role:
//   - CANARY-M (plain, JSON \u-escaped, URL-encoded, base64) is in no response body, request, download
//     body, DOM or browser storage;
//   - the key `secret` is in no record-carrying response (it may be in the schema, capabilities and
//     masked_field; an audit diff may keep the op's path with the value {"redacted":"mask"});
//   - CANARY-V is in the DOM of every screen (the positive control: a screen that never loaded the
//     record cannot pass).
// See README.md for how a screen task registers its screens.
import { randomUUID } from "node:crypto"
import type { APIResponse, Download, Page, Request, Response, Route } from "@playwright/test"

/** The seeded canary, as a screen's path and steps see it. */
export interface Canary {
  /** The entity type key that carries the masked field. */
  type: string
  /** The canary record's id. */
  recordId: string
  /** The masked field's key. */
  maskedKey: "secret"
  /** The readable sibling's key. */
  visibleKey: "visible"
  /** CANARY-M-<uuid>: must never reach the browser. */
  masked: string
  /** CANARY-V-<uuid>: must reach every screen. */
  visible: string
  /**
   * Field names the masked role must not get at all (a masked category field, or the category and every field of it):
   * in no API response and nowhere on the page. The entity-type response is configuration, as `schema` is, and is exempt.
   */
  hidden?: string[]
}

/**
 * Where the canary is seeded. The stub stack (stub-stack.ts) answers as nava-core does for the masked
 * role, so the console's half of D5 is tested in every console CI run; the real-stack implementation,
 * which seeds through the admin API, lands with the first record screen (P14-10) and is the one P14-17
 * walks.
 */
export interface CanaryStack {
  /** Writes the canary record, an update (history), its audit entry and the export range. */
  seed(c: Canary): Promise<void>
}

export async function seedCanary(stack: CanaryStack, type = "canary"): Promise<Canary> {
  const c: Canary = {
    type,
    recordId: randomUUID(),
    maskedKey: "secret",
    visibleKey: "visible",
    masked: `CANARY-M-${randomUUID()}`,
    visible: `CANARY-V-${randomUUID()}`,
  }
  await stack.seed(c)
  return c
}

/** One screen of the walk. */
export interface Screen {
  name: string
  /** The console path to open, e.g. c => `/workspace/incidents/${c.recordId}`. */
  path: string | ((c: Canary) => string)
  /** What a user does on the screen once it is open (open a tab, page, download the export), then waits until it settled. */
  steps: (page: Page, c: Canary) => Promise<void>
}

const screens: Screen[] = []

/** Adds a screen to the walk. Every screen task registers each screen it adds (PLAN-014 C4). */
export function registerScreen(name: string, path: Screen["path"], steps: Screen["steps"]): void {
  if (screens.some((s) => s.name === name)) throw new Error(`canary: screen ${name} is registered twice`)
  screens.push({ name, path, steps })
}

export function registeredScreens(): readonly Screen[] {
  return screens
}

/**
 * The base64 and base64url characters that v alone decides when it sits at byte offset 1 or 2 of a larger
 * value (a JWT payload, a cookie): the whole 4-character groups of base64("x"+v) and base64("xx"+v) after
 * the first group. The first group and the last partial group also hold neighbouring bytes (N3).
 */
function innerBase64(v: string): string[] {
  const out: string[] = []
  for (const prefix of ["x", "xx"]) {
    const bytes = Buffer.from(prefix + v)
    const groups = Math.floor(bytes.length / 3)
    for (const enc of ["base64", "base64url"] as const) {
      const inner = bytes.toString(enc).slice(4, groups * 4)
      if (inner.length > 0) out.push(inner)
    }
  }
  return out
}

/** The encodings of v the body, URL, DOM and storage checks look for. */
export function encodings(v: string): string[] {
  const hex = (c: string) => c.charCodeAt(0).toString(16).padStart(2, "0")
  return [
    v,
    JSON.stringify(v).slice(1, -1),
    [...v].map((c) => "\\u" + hex(c).padStart(4, "0")).join(""),
    encodeURIComponent(v),
    [...v].map((c) => "%" + hex(c).toUpperCase()).join(""),
    [...v].map((c) => "%" + hex(c)).join(""),
    Buffer.from(v).toString("base64").replace(/=+$/, ""),
    Buffer.from(v).toString("base64url"),
    ...innerBase64(v),
  ].filter((e, i, all) => all.indexOf(e) === i)
}

const found = (text: string, v: string) => encodings(v).find((e) => text.includes(e))

/** A record-carrying response: the record routes (a record, a list, history, comments, links). */
const RECORD_ROUTE = /\/api\/v1\/records\//
const AUDIT_ROUTE = /\/api\/v1\/audit\/entries/

/** Where `key` is an object key, or a JSON pointer in `changed`, anywhere in v. */
function keyHits(v: unknown, key: string, at = "$"): string[] {
  if (Array.isArray(v)) {
    return v.flatMap((x, i) => (typeof x === "string" && x.split("/").includes(key) ? [`${at}[${i}] = ${x}`] : keyHits(x, key, `${at}[${i}]`)))
  }
  if (v && typeof v === "object") {
    return Object.entries(v).flatMap(([k, x]) => (k === key ? [`${at}.${k}`] : keyHits(x, key, `${at}.${k}`)))
  }
  return []
}

/** RFC 6902 ops on `key` in audit entries whose value is anything but the mask. */
function auditKeyHits(body: unknown, key: string): string[] {
  const items = (body as { items?: { id?: string; diff?: unknown }[] })?.items ?? []
  const out: string[] = []
  for (const e of items) {
    for (const op of Array.isArray(e.diff) ? (e.diff as { path?: string; value?: unknown }[]) : []) {
      // An op with no `value` is allowed: nava-core returns a masked path's `remove` op unchanged (mask.go), and it carries none.
      if (typeof op.path === "string" && op.path.split("/").includes(key) && "value" in op && JSON.stringify(op.value) !== '{"redacted":"mask"}') {
        out.push(`audit entry ${e.id}: op on ${op.path} carries ${JSON.stringify(op.value)}`)
      }
    }
  }
  return out
}

interface Seen {
  /** `body` is null when the browser could not read it. */
  responses: { url: string; status: number; body: string | null }[]
  requests: string[]
  downloads: { name: string; body: string }[]
}

/**
 * Records every request, response body and download of the page. Bodies are read in a route handler, before
 * the page gets the response: a body read from the `response` event is lost when the page navigates on
 * (the sign-in redirects), and an unread body must not pass (N4). A 3xx has no body and is passed through.
 *
 * Three ways a body could still go unread, each recorded as an unreadable response (a violation, see
 * `unreadable`): the route's own fetch fails (the request is then continued to the page, and the failure is
 * recorded); a request Playwright does not route, which is every request reached by a redirect (Playwright
 * 1.65.2), is read from its `response` event instead and recorded unreadable when that fails; and `stop()`
 * waits for every handler that is still running.
 */
async function watch(page: Page) {
  const seen: Seen = { responses: [], requests: [], downloads: [] }
  const pending: Promise<unknown>[] = []
  const routed = new Set<Request>()
  const onRequest = (r: Request) => void seen.requests.push(`${r.method()} ${r.url()} ${JSON.stringify(r.headers())} ${r.postData() ?? ""}`)
  const onDownload = (d: Download) => {
    pending.push(
      d.path().then(async (p) => {
        const { readFile } = await import("node:fs/promises")
        seen.downloads.push({ name: d.suggestedFilename(), body: await readFile(p, "utf8") })
      }),
    )
  }
  const handler = (route: Route): Promise<void> => {
    const run = (async () => {
      routed.add(route.request())
      const url = route.request().url()
      let response: APIResponse
      try {
        response = await route.fetch({ maxRedirects: 0 })
      } catch {
        // Nothing was read: record it (fail closed), and let the page have its own answer.
        seen.responses.push({ url, status: 0, body: null })
        await route.continue().catch(() => {})
        return
      }
      let body: string | null = null
      try {
        body = await response.text()
      } catch {
        // stays null: unreadable
      }
      seen.responses.push({ url, status: response.status(), body })
      await route.fulfill({ response }).catch(() => {})
    })()
    pending.push(run)
    return run
  }
  // A response to a request the route never saw (a redirect target): read it here, or record that it could not be read.
  const onResponse = (r: Response) => {
    if (routed.has(r.request())) return
    pending.push(
      r
        .text()
        .then((body) => void seen.responses.push({ url: r.url(), status: r.status(), body }))
        .catch(() => void seen.responses.push({ url: r.url(), status: r.status(), body: null })),
    )
  }
  page.on("request", onRequest)
  page.on("download", onDownload)
  page.on("response", onResponse)
  await page.route("**/*", handler)
  return {
    seen,
    async stop() {
      await page.unroute("**/*", handler)
      page.off("request", onRequest)
      page.off("download", onDownload)
      page.off("response", onResponse)
      // Handlers and reads that started before the unroute may still be running; wait for all of them.
      await Promise.allSettled(pending)
    },
  }
}

/** N4, fail closed: a body the check could not read is a body it did not check, unless the response is a 3xx (it has none). */
export function unreadable(r: { status: number; body: string | null }): boolean {
  return r.body === null && (r.status < 300 || r.status >= 400)
}

/** What the browser holds once the screen settled: the DOM with form values, and every storage. */
async function browserState(page: Page): Promise<{ dom: string; text: string; storage: string }> {
  return page.evaluate(async () => {
    const values = [...document.querySelectorAll("input, textarea, select")].map((e) => (e as HTMLInputElement).value)
    const caches = "caches" in window ? await Promise.all((await window.caches.keys()).map(async (k) => [k, (await (await window.caches.open(k)).keys()).map((r) => r.url)])) : []
    const idb = "databases" in indexedDB ? (await indexedDB.databases()).map((d) => d.name) : []
    return {
      dom: document.documentElement.outerHTML + "\n" + values.join("\n") + "\n" + document.title + "\n" + location.href,
      text: document.body.innerText,
      storage: JSON.stringify({ l: Object.entries(localStorage), s: Object.entries(sessionStorage), c: document.cookie, caches, idb, name: window.name, h: history.state }),
    }
  })
}

/** The violations on one screen; an empty list is a pass. */
export async function checkScreen(page: Page, screen: Screen, c: Canary): Promise<string[]> {
  const w = await watch(page)
  const path = typeof screen.path === "function" ? screen.path(c) : screen.path
  await page.goto(path)
  const v: string[] = []
  const where = `screen ${screen.name}`
  try {
    await screen.steps(page, c)
  } catch (e) {
    // A screen's own assertions (each part shows CANARY-V) fail the walk; they never abort it unseen.
    v.push(`${where}: steps failed: ${(e instanceof Error ? e.message : String(e)).split("\n")[0]}`)
  }
  await page.waitForLoadState("networkidle")
  const state = await browserState(page)
  await w.stop()
  for (const r of w.seen.responses) {
    if (r.body === null) {
      if (unreadable(r)) v.push(`${where}: body of ${r.url} unreadable`)
      continue
    }
    const enc = found(r.body, c.masked)
    if (enc) v.push(`${where}: CANARY-M (${enc === c.masked ? "plain" : "encoded"}) in the response body of ${r.url}`)
    let json: unknown
    try {
      json = JSON.parse(r.body)
    } catch {
      continue
    }
    if (RECORD_ROUTE.test(new URL(r.url).pathname)) {
      for (const hit of keyHits(json, c.maskedKey)) v.push(`${where}: key ${c.maskedKey} at ${hit} in the record response of ${r.url}`)
    }
    if (AUDIT_ROUTE.test(new URL(r.url).pathname)) {
      for (const hit of auditKeyHits(json, c.maskedKey)) v.push(`${where}: ${hit} (${r.url})`)
    }
  }
  for (const name of c.hidden ?? []) {
    for (const r of w.seen.responses) {
      const path = new URL(r.url).pathname
      if (path.startsWith("/api/") && path !== `/api/v1/entity-types/${c.type}` && r.body?.includes(name)) v.push(`${where}: field ${name} in the response body of ${r.url}`)
    }
    if (state.dom.includes(name)) v.push(`${where}: field ${name} in the DOM`)
  }
  for (const r of w.seen.requests) if (found(r, c.masked)) v.push(`${where}: CANARY-M in a request: ${r.slice(0, 200)}`)
  for (const d of w.seen.downloads) if (found(d.body, c.masked)) v.push(`${where}: CANARY-M in the download ${d.name}`)
  if (found(state.dom, c.masked)) v.push(`${where}: CANARY-M in the DOM`)
  if (found(state.storage, c.masked)) v.push(`${where}: CANARY-M in browser storage`)
  if (!state.text.includes(c.visible)) v.push(`${where}: CANARY-V is not on the screen (the record did not load, so the check proves nothing)`)
  return v
}

/** Every registered screen; the walk is green when the list is empty. */
export async function walk(page: Page, c: Canary, list: readonly Screen[] = screens): Promise<string[]> {
  if (list.length === 0) return ["canary: no screen is registered"]
  const out: string[] = []
  for (const s of list) out.push(...(await checkScreen(page, s, c)))
  return out
}
