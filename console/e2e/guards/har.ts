// CI-C1 (ADR-013 D2, PLAN-014 P14-06): the HAR contract. Every guarded e2e run records a HAR; this
// checker fails on any request the console made that is not an operation of api/openapi.bundled.yaml
// (method and path template), on any /api/v1/operator/* call, and on any other request except the
// OIDC ones the issuer answers. It also fails when a forbidden text (the tenant display name,
// ADR-013-E1) appears in a URL.
//
// What is allowed, and why:
//   console origin  GET /console/config.json, GET /assets/*, GET /favicon.ico (the bundle itself)
//                   any document navigation (Accept: text/html): deep links, the redirect back
//                   /api/v1/* only as (method, path template) of the bundled spec, never operator/*
//   issuer          POST <issuer>/protocol/openid-connect/token and .../logout (token, end-session)
//                   document navigations (the authorize redirect, the login form and its POST)
//                   GET <issuer origin>/resources/* (the login page's own assets, Keycloak's, not ours)
//   anything else   a violation: a raw fetch to an unlisted path, a CDN, a beacon, a font host...
import { readFileSync } from "node:fs"

export interface Operation {
  method: string
  template: string
  pattern: RegExp
}

/** Reads (method, path template) pairs from the bundled spec's top-level `paths:` block. */
export function loadContract(specText: string): Operation[] {
  const ops: Operation[] = []
  let inPaths = false
  let path = ""
  for (const line of specText.split(/\r?\n/)) {
    if (/^paths:\s*$/.test(line)) {
      inPaths = true
      continue
    }
    if (inPaths && /^\S/.test(line)) break
    if (!inPaths) continue
    const p = /^ {2}(\/\S*):\s*$/.exec(line)
    if (p) {
      path = p[1]!
      continue
    }
    const m = /^ {4}(get|put|post|patch|delete|head|options):\s*$/.exec(line)
    if (m && path) ops.push({ method: m[1]!.toUpperCase(), template: path, pattern: templatePattern(path) })
  }
  return ops
}

export function loadContractFile(specPath: string): Operation[] {
  return loadContract(readFileSync(specPath, "utf8"))
}

function templatePattern(template: string): RegExp {
  const parts = template.split(/(\{[^}]+\})/).map((part) => (part.startsWith("{") ? "[^/]+" : part.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")))
  return new RegExp(`^${parts.join("")}$`)
}

export interface HarEntry {
  request: { method: string; url: string; headers: Array<{ name: string; value: string }> }
}

export interface Har {
  log: { entries: HarEntry[] }
}

export interface ContractOptions {
  consoleOrigin: string
  /** The configured issuer, e.g. http://localhost:8081/realms/nava. */
  issuer: string
  /** Texts that must never appear in a URL (the tenant display name). */
  forbidden?: string[]
  /**
   * URLs requested by a document on the issuer's origin (Keycloak's own login page and its scripts),
   * when the issuer is on another origin than the console. They are Keycloak's, not the console's.
   */
  providerPageRequests?: ReadonlySet<string>
  /**
   * URLs the browser loaded as navigations (Playwright's request.isNavigationRequest()). When given,
   * only these are documents, so a fetch() that sends `Accept: text/html` is not a navigation.
   * Without it (the unit tests), the Accept header decides.
   */
  navigations?: ReadonlySet<string>
}

const header = (e: HarEntry, name: string) => e.request.headers.find((h) => h.name.toLowerCase() === name)?.value ?? ""
const isDocument = (e: HarEntry, navigations?: ReadonlySet<string>) => (navigations ? navigations.has(e.request.url) : /text\/html/.test(header(e, "accept")))

/** Every request of the HAR that breaks the contract, one line each. Empty means clean. */
export function checkHar(har: Har, contract: Operation[], opts: ContractOptions): string[] {
  const problems: string[] = []
  const issuer = new URL(opts.issuer)
  const issuerPath = issuer.pathname.replace(/\/$/, "")
  for (const e of har.log.entries) {
    const { method } = e.request
    let url: URL
    try {
      url = new URL(e.request.url)
    } catch {
      problems.push(`${method} ${e.request.url}: not a URL`)
      continue
    }
    if (url.protocol === "data:" || url.protocol === "blob:") continue
    const where = `${method} ${url.origin}${url.pathname}`
    let decoded = e.request.url
    try {
      decoded = decodeURIComponent(e.request.url.replace(/\+/g, " "))
    } catch {
      // keep the raw URL
    }
    for (const text of opts.forbidden ?? []) if (text && decoded.includes(text)) problems.push(`${where}: the URL carries "${text}"`)

    if (issuer.origin !== opts.consoleOrigin && opts.providerPageRequests?.has(e.request.url)) continue
    if (url.origin === issuer.origin && (url.pathname === issuerPath || url.pathname.startsWith(`${issuerPath}/`))) {
      const rest = url.pathname.slice(issuerPath.length)
      if (method === "POST" && (rest === "/protocol/openid-connect/token" || rest === "/protocol/openid-connect/logout")) continue
      if (isDocument(e, opts.navigations)) continue
      problems.push(`${where}: only the token and end-session calls (and navigations) may reach the issuer`)
      continue
    }
    if (url.origin === issuer.origin && url.origin !== opts.consoleOrigin && method === "GET" && url.pathname.startsWith("/resources/")) continue

    if (url.origin !== opts.consoleOrigin) {
      problems.push(`${where}: a request to another origin (only the console and the issuer are allowed)`)
      continue
    }
    if (url.pathname.startsWith("/api/v1/operator/") || url.pathname === "/api/v1/operator") {
      problems.push(`${where}: the console never calls the operator API`)
      continue
    }
    if (url.pathname.startsWith("/api/")) {
      if (!contract.some((op) => op.method === method && op.pattern.test(url.pathname))) problems.push(`${where}: not an operation of api/openapi.bundled.yaml`)
      continue
    }
    if (method === "GET" && (url.pathname === "/console/config.json" || url.pathname.startsWith("/assets/") || url.pathname === "/favicon.ico")) continue
    if ((method === "GET" || method === "HEAD") && isDocument(e, opts.navigations)) continue
    problems.push(`${where}: neither the bundle, a navigation nor an API operation`)
  }
  return problems
}

/** Console log lines that carry a forbidden text (ADR-013-E1: the display name is never logged). */
export function checkLogs(lines: string[], forbidden: string[]): string[] {
  return lines.flatMap((l) => forbidden.filter((f) => f && l.includes(f)).map((f) => `a console log line carries "${f}": ${l.slice(0, 120)}`))
}
