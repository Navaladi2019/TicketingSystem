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
import { readFile } from "node:fs/promises"
import { gunzipSync, inflateRawSync } from "node:zlib"
import type { APIResponse, Download, Page, Request, Response, Route } from "@playwright/test"

import { isAbandoned } from "../guards/stall.ts"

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
  /** Writes whose body the browser did not give ("METHOD url"), see `unreadRequest`. */
  unreadRequests: string[]
  /** `body` is null when the file could not be read or decoded (see downloadText); `why` says which. */
  downloads: { name: string; body: string | null; why?: string }[]
}

const ZIP_LOCAL = 0x04034b50
const ZIP_CENTRAL = 0x02014b50
const ZIP_END = 0x06054b50

/**
 * The entries of a zip archive (an xlsx, an export bundle), each inflated. It reads the central directory, so an
 * entry written with a data descriptor (sizes 0 in the local header) is read too. Only stored (0) and deflate (8)
 * entries are read; any other method, an encrypted entry or a damaged archive throws, so the download is a violation.
 */
export function unzip(buf: Buffer): { name: string; data: Buffer }[] {
  let end = -1
  for (let i = buf.length - 22; i >= Math.max(0, buf.length - 22 - 0xffff); i--) {
    if (buf.readUInt32LE(i) === ZIP_END) {
      end = i
      break
    }
  }
  if (end < 0) throw new Error("zip: no end of central directory")
  const count = buf.readUInt16LE(end + 10)
  let at = buf.readUInt32LE(end + 16)
  const out: { name: string; data: Buffer }[] = []
  for (let n = 0; n < count; n++) {
    if (buf.readUInt32LE(at) !== ZIP_CENTRAL) throw new Error("zip: damaged central directory")
    const flags = buf.readUInt16LE(at + 8)
    const method = buf.readUInt16LE(at + 10)
    const size = buf.readUInt32LE(at + 20)
    const nameLen = buf.readUInt16LE(at + 28)
    const extraLen = buf.readUInt16LE(at + 30)
    const commentLen = buf.readUInt16LE(at + 32)
    const local = buf.readUInt32LE(at + 42)
    const name = buf.subarray(at + 46, at + 46 + nameLen).toString("utf8")
    at += 46 + nameLen + extraLen + commentLen
    if (flags & 1) throw new Error(`zip: ${name} is encrypted`)
    if (buf.readUInt32LE(local) !== ZIP_LOCAL) throw new Error(`zip: damaged local header of ${name}`)
    const start = local + 30 + buf.readUInt16LE(local + 26) + buf.readUInt16LE(local + 28)
    const raw = buf.subarray(start, start + size)
    if (method === 0) out.push({ name, data: Buffer.from(raw) })
    else if (method === 8) out.push({ name, data: inflateRawSync(raw) })
    else throw new Error(`zip: ${name} uses compression method ${method}`)
  }
  return out
}

/** Images inside an Office archive (an xlsx's pictures, its thumbnail): binary by nature, so not decoded. A field value is never stored as one. */
const MEDIA_ENTRY = /^(xl|word|ppt)\/media\/|^docProps\/thumbnail\./

/**
 * The text of a downloaded file, for the CANARY-M check. A gzip file is gunzipped and a zip archive (xlsx included)
 * is unpacked, each entry in turn, so a canary inside a compressed export is still seen. A file that is neither
 * and is not valid UTF-8 cannot be checked, so it throws: the walk records the download as unread (fail closed).
 */
export function downloadText(buf: Buffer, depth = 0): string {
  if (depth > 3) throw new Error("archive nested more than 3 deep")
  if (buf.length >= 2 && buf[0] === 0x1f && buf[1] === 0x8b) return downloadText(gunzipSync(buf), depth + 1)
  if (buf.length >= 4 && buf.readUInt32LE(0) === ZIP_LOCAL) {
    return unzip(buf)
      .map((e) => (MEDIA_ENTRY.test(e.name) ? `${e.name} (image, not read)` : `${e.name}\n${downloadText(e.data, depth + 1)}`))
      .join("\n")
  }
  if (buf.length >= 4 && buf.readUInt32LE(0) === ZIP_END) return "" // an empty zip archive
  try {
    return new TextDecoder("utf-8", { fatal: true }).decode(buf)
  } catch {
    throw new Error("binary, not UTF-8, gzip or zip")
  }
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
 *
 * One request is let go: the HTML request of a page load that WebKit never finished and the walk opened once more
 * (guards/stall.ts, TICK-1597). Its handler may never end, so stop() does not wait for it, and since the page never
 * got its body, an unread one is no violation. A body the handler did read is checked like any other, and so is
 * everything the second load asks for.
 */
/** Keycloak's realm paths: authorize, token, login actions, the logout and check-session endpoints. */
const IDP_PATH = /^\/realms\//

/**
 * A request to the identity provider itself: a realm path on the Keycloak origin. The path alone is not enough, or a
 * console page under `/realms/` would skip the stub. Before the console has named its issuer, nothing is one.
 */
export function isIdpRequest(url: string, idpOrigin: string | undefined): boolean {
  const u = new URL(url)
  return u.origin === idpOrigin && IDP_PATH.test(u.pathname)
}

/** The Keycloak origin of the console's `config.json`; `undefined` when the body names no issuer. */
export function issuerOrigin(body: string): string | undefined {
  try {
    return new URL((JSON.parse(body) as { issuer: string }).issuer).origin
  } catch {
    return undefined
  }
}

async function watch(page: Page) {
  const seen: Seen = { responses: [], requests: [], unreadRequests: [], downloads: [] }
  const pending: Promise<unknown>[] = []
  /** The route handlers still to wait for, by request: an abandoned request's is not waited for. */
  const handling: { request: Request; run: Promise<void> }[] = []
  /** The requests whose body the route handler could not read. */
  const unread: { request: Request; url: string; status: number }[] = []
  const routed = new Set<Request>()
  let idp: string | undefined // learnt from config.json, which every page load reads before it signs in
  const onRequest = (r: Request) => {
    seen.requests.push(`${r.method()} ${r.url()} ${JSON.stringify(r.headers())} ${r.postData() ?? ""}`)
    if (unreadRequest({ method: r.method(), body: r.postData() })) seen.unreadRequests.push(`${r.method()} ${r.url()}`)
  }
  // A download whose file cannot be read or decoded is recorded with no body, never dropped: an unread file is an
  // unchecked file (TICK-1382 review). d.path() rejects when the download failed or was cancelled.
  const onDownload = (d: Download) => {
    const name = d.suggestedFilename()
    pending.push(
      d
        .path()
        .then(async (p) => {
          const buf = await readFile(p)
          try {
            seen.downloads.push({ name, body: downloadText(buf) })
          } catch (e) {
            seen.downloads.push({ name, body: null, why: e instanceof Error ? e.message : String(e) })
          }
        })
        .catch((e: unknown) => void seen.downloads.push({ name, body: null, why: `not read: ${(e instanceof Error ? e.message : String(e)).split("\n")[0]}` })),
    )
  }
  const handler = (route: Route): Promise<void> => {
    // The identity provider's own requests (the silent sign-in on each page load) go to the browser as they are: a
    // re-sent request lacks the browser's IdP session cookie in WebKit, so the sign-in failed and no screen loaded.
    // They are not added to `routed`, so onResponse still reads and checks each body (an unreadable one, other
    // than a 3xx, is still a violation). Record data never comes from the IdP.
    if (isIdpRequest(route.request().url(), idp)) return route.continue().catch(() => {})
    const run = (async () => {
      routed.add(route.request())
      const url = route.request().url()
      let response: APIResponse
      try {
        response = await route.fetch({ maxRedirects: 0 })
      } catch {
        // Nothing was read: record it (fail closed), and let the page have its own answer.
        unread.push({ request: route.request(), url, status: 0 })
        await route.continue().catch(() => {})
        return
      }
      let body: string | null = null
      try {
        body = await response.text()
      } catch {
        // stays null: unreadable
      }
      if (body === null) unread.push({ request: route.request(), url, status: response.status() })
      else seen.responses.push({ url, status: response.status(), body })
      if (body !== null && new URL(url).pathname === "/console/config.json") idp = issuerOrigin(body)
      await route.fulfill({ response }).catch(() => {})
    })()
    handling.push({ request: route.request(), run })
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
      await Promise.allSettled([...pending, ...handling.filter((h) => !isAbandoned(h.request)).map((h) => h.run)])
      for (const u of unread) if (!isAbandoned(u.request)) seen.responses.push({ url: u.url, status: u.status, body: null })
    },
  }
}

/** N4, fail closed: a body the check could not read is a body it did not check, unless the response is a 3xx (it has none). */
export function unreadable(r: { status: number; body: string | null }): boolean {
  return r.body === null && (r.status < 300 || r.status >= 400)
}

/**
 * The same rule for what the page sends: a write with no visible body is one the check did not read. Routing every
 * request makes the browser give the body (TICK-1429: without it, postData() is null for the SDK's calls in Chromium),
 * except a Blob or beacon body in WebKit. A write that has no body looks the same, so it is a violation too; no screen
 * of the walk sends one today.
 */
export function unreadRequest(r: { method: string; body: string | null }): boolean {
  return r.body === null && !["GET", "HEAD", "OPTIONS"].includes(r.method)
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
      // __copied: what the page wrote to the clipboard (the stub clipboard, installClipboard).
      storage: JSON.stringify({ l: Object.entries(localStorage), s: Object.entries(sessionStorage), c: document.cookie, caches, idb, name: window.name, h: history.state, clip: (window as unknown as { __copied?: string[] }).__copied ?? [] }),
    }
  })
}

const clipboards = new WeakSet<Page>()

/**
 * Replaces the page's clipboard with a list the walk reads (window.__copied), so a copy button is checked the same
 * way in Chromium, Firefox and WebKit, and what it copied is in the storage check. Once per page, before it loads.
 */
export async function installClipboard(page: Page): Promise<void> {
  if (clipboards.has(page)) return
  clipboards.add(page)
  await page.addInitScript(() => {
    const w = window as unknown as { __copied: string[] }
    w.__copied = []
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: (s: string) => (w.__copied.push(s), Promise.resolve()) } })
  })
}

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

/**
 * Clicks every "Copy id of ..." button in the part `testId` (the history and comment rows, TICK-1387) and requires
 * that there is at least one and that each copied a principal id, nothing else. A button that copied a field value
 * would be a new way for a record's data to leave the page.
 */
export async function copyEveryId(page: Page, testId: string): Promise<void> {
  const buttons = page.getByTestId(testId).getByRole("button", { name: /^Copy id of / })
  const n = await buttons.count()
  if (n === 0) throw new Error(`${testId}: no copy-id button, so the walk did not cover it`)
  const copied = () => page.evaluate(() => (window as unknown as { __copied?: string[] }).__copied ?? [])
  const before = (await copied()).length
  for (let i = 0; i < n; i++) await buttons.nth(i).click()
  const deadline = Date.now() + 5_000
  while ((await copied()).length < before + n && Date.now() < deadline) await page.waitForTimeout(50)
  const got = (await copied()).slice(before)
  if (got.length !== n) throw new Error(`${testId}: ${n} copy-id buttons copied ${got.length} values`)
  const bad = got.filter((v) => !UUID.test(v))
  if (bad.length) throw new Error(`${testId}: a copy-id button copied something other than a principal id: ${JSON.stringify(bad).slice(0, 200)}`)
}

/**
 * Checks that every part shows CANARY-V, each on its own, and names every part that does not: one failed part does
 * not stop the others being checked (TICK-1379 review N1).
 */
export async function eachShows(page: Page, c: Canary, parts: string[], timeout = 5_000): Promise<void> {
  const missing: string[] = []
  for (const part of parts) {
    try {
      await page.getByTestId(part).filter({ hasText: c.visible }).first().waitFor({ timeout })
    } catch {
      missing.push(part)
    }
  }
  if (missing.length) throw new Error(`no CANARY-V in ${missing.map((p) => `${p}`).join(", ")}`)
}

/** The violations on one screen; an empty list is a pass. */
export async function checkScreen(page: Page, screen: Screen, c: Canary): Promise<string[]> {
  await installClipboard(page)
  // Leave the previous page first: its requests still in flight (a sign-in landing's prefetches) would otherwise be
  // answered under this screen's watch, after a navigation that made their bodies unreadable.
  await page.goto("about:blank")
  const w = await watch(page)
  const path = typeof screen.path === "function" ? screen.path(c) : screen.path
  await page.goto(path)
  const v: string[] = []
  const where = `screen ${screen.name}`
  try {
    await screen.steps(page, c)
  } catch (e) {
    // A screen's own assertions (each part shows CANARY-V) fail the walk; they never abort it unseen.
    // The whole error (the locator, what it expected, what it received, the call log), not its first line: a red
    // real-stack run must say why from the CI log alone.
    const msg = (e instanceof Error ? e.message : String(e)).replace(/\u001b\[[0-9;]*m/g, "").replace(/\s*\n\s*/g, " | ")
    v.push(`${where}: steps failed: ${msg.slice(0, 2000)}`)
  }
  // Bounded: a page that polls (WebKit's real-stack run never reached network idle) must not hang the walk. Nothing
  // goes unchecked by it: stop() still waits for every request the route handler took, and reads each body.
  await page.waitForLoadState("networkidle", { timeout: 15_000 }).catch(() => {})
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
  for (const r of w.seen.unreadRequests) v.push(`${where}: request body of ${r} unreadable, so it was not checked`)
  for (const d of w.seen.downloads) {
    if (d.body === null) v.push(`${where}: download ${d.name} unread (${d.why ?? "no body"}), so it was not checked`)
    else if (found(d.body, c.masked)) v.push(`${where}: CANARY-M in the download ${d.name}`)
  }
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
