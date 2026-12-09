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
import type { Download, Page, Request, Response } from "@playwright/test"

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
      if (typeof op.path === "string" && op.path.split("/").includes(key) && JSON.stringify(op.value) !== '{"redacted":"mask"}') {
        out.push(`audit entry ${e.id}: op on ${op.path} carries ${JSON.stringify(op.value)}`)
      }
    }
  }
  return out
}

interface Seen {
  responses: { url: string; status: number; body: string }[]
  requests: string[]
  downloads: { name: string; body: string }[]
}

function watch(page: Page) {
  const seen: Seen = { responses: [], requests: [], downloads: [] }
  const pending: Promise<unknown>[] = []
  const onRequest = (r: Request) => void seen.requests.push(`${r.method()} ${r.url()} ${JSON.stringify(r.headers())} ${r.postData() ?? ""}`)
  const onResponse = (r: Response) => {
    pending.push(
      r.text().then(
        (body) => seen.responses.push({ url: r.url(), status: r.status(), body }),
        () => seen.responses.push({ url: r.url(), status: r.status(), body: "" }), // a redirect has no body
      ),
    )
  }
  const onDownload = (d: Download) => {
    pending.push(
      d.path().then(async (p) => {
        const { readFile } = await import("node:fs/promises")
        seen.downloads.push({ name: d.suggestedFilename(), body: await readFile(p, "utf8") })
      }),
    )
  }
  page.on("request", onRequest)
  page.on("response", onResponse)
  page.on("download", onDownload)
  return {
    seen,
    async stop() {
      page.off("request", onRequest)
      page.off("response", onResponse)
      page.off("download", onDownload)
      await Promise.all(pending)
    },
  }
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
  const w = watch(page)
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
