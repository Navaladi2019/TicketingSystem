// A stand-in for nava-onboard and the operators' Keycloak realm, for e2e/operator-stub.spec.ts only. It serves operator-console/dist with the
// headers of internal/consolebundle (the console's Content-Security-Policy, nosniff), /operator-console/config.json, an OIDC provider that
// enforces PKCE S256, and /api/v1/operator/*. The real thing is the S65 kit (scripts/acceptance/s65.sh) against the compose stack.
import { createHash, randomUUID } from "node:crypto"
import { readFile } from "node:fs/promises"
import { createServer, type IncomingMessage, type Server, type ServerResponse } from "node:http"
import { extname, join, normalize } from "node:path"

const TYPES: Record<string, string> = { ".html": "text/html; charset=utf-8", ".js": "text/javascript", ".css": "text/css", ".woff2": "font/woff2" }

export interface StubTenant {
  id: string
  display_name: string | null
  state: "provisioning" | "active" | "suspended" | "abandoned"
  state_version: number
  domains: string[]
  created_at: string
  cleanup_pending: boolean
}

export interface StubOptions {
  dist: string
  tenants: StubTenant[]
  /** The next N onboarding calls answer 500. */
  onboardFailures?: number
}

export interface Stub {
  url: string
  server: Server
  tenants: StubTenant[]
  /** Every request the app made: method and path. */
  requests: Array<{ method: string; path: string }>
  /** The Idempotency-Key of each onboarding call, in order. */
  onboardKeys: string[]
  setOnboardFailures(n: number): void
  /** While true every operator API call answers 401, whatever token it carries (a refresh does not help). */
  setUnauthorized(on: boolean): void
}

const b64 = (o: unknown) => Buffer.from(JSON.stringify(o)).toString("base64url")

export async function startStub(opts: StubOptions): Promise<Stub> {
  const tenants = opts.tenants.map((t) => ({ ...t }))
  const requests: Stub["requests"] = []
  const onboardKeys: string[] = []
  let failures = opts.onboardFailures ?? 0
  let unauthorized = false
  const codes = new Map<string, { challenge: string; nonce: string }>()
  const liveAccess = new Set<string>()
  let origin = ""

  const csp = () => `default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self' ${origin}; form-action 'self' ${origin}; frame-ancestors 'none'; base-uri 'none'; object-src 'none'`
  const json = (res: ServerResponse, status: number, value: unknown, extra: Record<string, string> = {}) => {
    res.writeHead(status, { "content-type": "application/json", "cache-control": "no-store", ...extra })
    res.end(JSON.stringify(value))
  }
  const problem = (res: ServerResponse, status: number, code: string, errors?: unknown[], extra: Record<string, string> = {}) =>
    json(res, status, { type: `urn:nava:problem:${code}`, title: code, status, code, detail: "", instance: "urn:x", ...(errors ? { errors } : {}) }, extra)
  const read = async (req: IncomingMessage) => {
    const chunks: Buffer[] = []
    for await (const c of req) chunks.push(c as Buffer)
    return Buffer.concat(chunks).toString()
  }

  const server = createServer(async (req, res) => {
    const u = new URL(req.url ?? "/", origin || "http://x")
    const headers = { "content-security-policy": csp(), "x-content-type-options": "nosniff", "referrer-policy": "no-referrer" }
    if (u.pathname === "/operator-console/config.json") {
      res.writeHead(200, { ...headers, "content-type": "application/json" })
      return void res.end(JSON.stringify({ issuer: `${origin}/realms/nava-operators`, client_id: "nava-operator-web", build_id: "stub-build" }))
    }
    if (u.pathname === "/realms/nava-operators/protocol/openid-connect/auth") {
      if (u.searchParams.get("code_challenge_method") !== "S256") return void json(res, 400, { error: "pkce_required" })
      const code = randomUUID()
      codes.set(code, { challenge: u.searchParams.get("code_challenge") ?? "", nonce: u.searchParams.get("nonce") ?? "" })
      const back = new URL(u.searchParams.get("redirect_uri") ?? "/")
      back.searchParams.set("code", code)
      back.searchParams.set("state", u.searchParams.get("state") ?? "")
      res.writeHead(302, { location: back.toString() })
      return void res.end()
    }
    if (u.pathname === "/realms/nava-operators/protocol/openid-connect/token" && req.method === "POST") {
      const f = new URLSearchParams(await read(req))
      if (f.get("grant_type") === "authorization_code") {
        const rec = codes.get(f.get("code") ?? "")
        codes.delete(f.get("code") ?? "")
        const digest = createHash("sha256").update(f.get("code_verifier") ?? "").digest("base64url")
        if (!rec || rec.challenge !== digest) return void json(res, 400, { error: "invalid_grant" })
        const access = `acc-${randomUUID()}`
        liveAccess.add(access)
        return void json(res, 200, { access_token: access, refresh_token: `ref-${randomUUID()}`, id_token: `h.${b64({ nonce: rec.nonce, name: "Maya Chen" })}.s`, expires_in: 300 })
      }
      return void json(res, 400, { error: "unsupported_grant_type" })
    }
    if (u.pathname === "/realms/nava-operators/protocol/openid-connect/logout") {
      res.writeHead(302, { location: "/" })
      return void res.end()
    }
    if (u.pathname.startsWith("/api/v1/operator/")) {
      requests.push({ method: req.method ?? "GET", path: u.pathname })
      const token = (req.headers.authorization ?? "").replace(/^Bearer /, "")
      if (unauthorized || !liveAccess.has(token)) return problem(res, 401, "unauthorized")
      const parts = u.pathname.split("/").slice(4) // after /api/v1/operator
      if (parts[0] !== "tenants") return problem(res, 404, "not_found")
      if (parts.length === 1 && req.method === "GET") {
        const state = u.searchParams.get("state")
        const domain = u.searchParams.get("domain")
        const after = u.searchParams.get("after")
        const limit = Number(u.searchParams.get("limit") ?? "50")
        let list = [...tenants].sort((a, b) => (a.created_at < b.created_at ? 1 : -1)).filter((t) => (!state || t.state === state) && (!domain || t.domains.includes(domain)))
        if (after) list = list.slice(list.findIndex((t) => t.id === after) + 1)
        const page = list.slice(0, limit)
        return void json(res, 200, { tenants: page, ...(list.length > page.length ? { next_after: page.at(-1)!.id } : {}) })
      }
      if (parts.length === 1 && req.method === "POST") {
        const key = String(req.headers["idempotency-key"] ?? "")
        onboardKeys.push(key)
        const body = JSON.parse(await read(req)) as { email_domains: string[]; display_name?: string }
        if (failures > 0) {
          failures--
          return problem(res, 500, "internal")
        }
        if (body.email_domains.some((d) => tenants.some((t) => t.domains.includes(d)))) return problem(res, 409, "domain_claimed", [{ pointer: "/email_domains/0" }])
        const id = randomUUID()
        tenants.push({ id, display_name: body.display_name ?? null, state: "active", state_version: 1, domains: body.email_domains, created_at: new Date().toISOString(), cleanup_pending: false })
        return void json(res, 201, { tenant_id: id, state: "active" })
      }
      const t = tenants.find((x) => x.id === parts[1])
      if (!t) return problem(res, 404, "not_found")
      if (parts.length === 2 && req.method === "GET") return void json(res, 200, t, { etag: `"${t.state_version}"` })
      if (parts[2] === "audit") return void json(res, 200, { entries: [{ id: "e1", occurred_at: t.created_at, action: "update", actor: "onboarding", before_state: "provisioning", after_state: "active" }] })
      if (parts[2] === "state" && req.method === "PUT") {
        const body = JSON.parse(await read(req)) as { state: StubTenant["state"] }
        if (req.headers["if-match"] !== `"${t.state_version}"`) return problem(res, 412, "version_conflict", undefined, { etag: `"${t.state_version}"` })
        t.state = body.state
        t.state_version++
        return void json(res, 200, { id: t.id, state: t.state, state_version: t.state_version }, { etag: `"${t.state_version}"` })
      }
      return problem(res, 404, "not_found")
    }
    requests.push({ method: req.method ?? "GET", path: u.pathname })
    const path = normalize(u.pathname)
    const file = extname(path) ? path : "index.html"
    readFile(join(opts.dist, file)).then(
      (content) => {
        res.writeHead(200, { ...headers, "content-type": TYPES[extname(file)] ?? "application/octet-stream" })
        res.end(content)
      },
      () => res.writeHead(404).end(),
    )
  })
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve))
  const address = server.address()
  if (typeof address !== "object" || !address) throw new Error("no port")
  origin = `http://127.0.0.1:${address.port}`
  return { url: origin, server, tenants, requests, onboardKeys, setOnboardFailures: (n) => (failures = n), setUnauthorized: (on) => (unauthorized = on) }
}
