// A stand-in for nava-core + Keycloak, only for e2e/stub.spec.ts: serves console/dist with the exact
// ADR-013 D4 headers, /console/config.json, an OIDC provider that enforces PKCE S256 and refresh-token
// rotation (a reused refresh token is refused and counted), and /api/v1/me. The real thing is
// session.spec.ts against the compose stack.
import { createHash, randomUUID } from "node:crypto"
import type { Me } from "@nava/sdk"
import { readFile } from "node:fs/promises"
import { createServer, type IncomingMessage, type Server, type ServerResponse } from "node:http"
import { extname, join, normalize } from "node:path"

const TYPES: Record<string, string> = { ".html": "text/html; charset=utf-8", ".js": "text/javascript", ".css": "text/css", ".woff2": "font/woff2" }

export interface StubOptions {
  dist: string
  /** Seconds the access token lives; under 60 makes every getToken() refresh. */
  expiresIn?: number
  me?: Partial<Me>
  /** The caller's ACL ops on the stub's one entity type, `incident` (default: a fulfiller, who holds `internal`). */
  ops?: string[]
  /** Every /api/v1 call answers 401, as for a user the platform does not know (TICK-1453). */
  refuseApi?: boolean
  /** While it returns true, every /api/v1 call answers 403 `tenant_suspended` (TICK-1496; the suspend API is TICK-1495). */
  suspended?: () => boolean
  /** Extra /api/v1 routes, asked after the bearer check (the canary stack, e2e/canary/stub-stack.ts). */
  api?: (path: string, query: URLSearchParams, req: { method: string; body: unknown; /** The request body as sent. */ text?: string; headers: IncomingMessage["headers"] }) => { status: number; body: unknown; /** Extra response headers (a `location` for a redirect). */ headers?: Record<string, string>; /** A body sent as is, with this media type (a file download); `body` is then ignored. */ raw?: { contentType: string; text: string }; /** Drop the connection without answering. */ destroy?: boolean } | undefined
}

export interface Stub {
  url: string
  server: Server
  stats: {
    authorizes: number
    refreshes: number
    reusedRefreshTokens: number
    badVerifiers: number
    apiCalls: string[]
    scopes: string[]
    /** Every /api/v1 call with the bearer it carried and the tenant that token belongs to (CI-C4). */
    calls: Array<{ path: string; token: string; tenant: string | undefined; at: number }>
  }
}

/** Two tenants (CI-C4): a sign-in with `prompt=login` and no alias switches to the other one. */
export const TENANTS = {
  acme: { tenant_id: "7d1e8c40-1111-2222-3333-444455556666", tenant_display_name: "Acme Corp", tenant_time_zone: "Europe/Berlin" },
  globex: { tenant_id: "9a2f0d11-7777-8888-9999-aaaabbbbcccc", tenant_display_name: "Globex Ltd", tenant_time_zone: "America/New_York" },
} as const
export type TenantAlias = keyof typeof TENANTS

const b64 = (o: unknown) => Buffer.from(JSON.stringify(o)).toString("base64url")

export async function startStub(opts: StubOptions): Promise<Stub> {
  const stats: Stub["stats"] = { authorizes: 0, refreshes: 0, reusedRefreshTokens: 0, badVerifiers: 0, apiCalls: [], scopes: [], calls: [] }
  const codes = new Map<string, { challenge: string; nonce: string; tenant: TenantAlias }>()
  const liveRefresh = new Map<string, TenantAlias>()
  const spentRefresh = new Set<string>()
  const liveAccess = new Map<string, TenantAlias>()
  let ssoTenant: TenantAlias = "acme" // the provider's SSO session
  let origin = ""

  const csp = () =>
    `default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self' ${origin}; form-action 'self' ${origin}; frame-ancestors 'none'; base-uri 'none'; object-src 'none'`

  const mint = (tenant: TenantAlias, nonce?: string) => {
    const access = `acc-${randomUUID()}`
    const refresh = `ref-${randomUUID()}`
    liveAccess.set(access, tenant)
    liveRefresh.set(refresh, tenant)
    const id = `h.${b64({ nonce, locale: "en", name: "Stub", organization: { [tenant]: { id: TENANTS[tenant].tenant_id } } })}.s`
    return { access_token: access, refresh_token: refresh, id_token: id, expires_in: opts.expiresIn ?? 300 }
  }

  async function body(req: IncomingMessage) {
    const chunks: Buffer[] = []
    for await (const c of req) chunks.push(c as Buffer)
    return new URLSearchParams(Buffer.concat(chunks).toString())
  }

  const json = (res: ServerResponse, status: number, value: unknown, extra: Record<string, string> = {}) => {
    res.writeHead(status, { "content-type": "application/json", "cache-control": "no-store", "access-control-allow-origin": "*", ...extra })
    res.end(JSON.stringify(value))
  }

  const server = createServer(async (req, res) => {
    const u = new URL(req.url ?? "/", origin || "http://x")
    const headers = { "content-security-policy": csp(), "x-content-type-options": "nosniff", "referrer-policy": "no-referrer", "cross-origin-opener-policy": "same-origin" }
    if (u.pathname === "/console/config.json") {
      res.writeHead(200, { ...headers, "content-type": "application/json" })
      return void res.end(JSON.stringify({ issuer: `${origin}/realms/nava`, client_id: "nava-web", build_id: "stub-build" }))
    }
    if (u.pathname === "/realms/nava/protocol/openid-connect/auth") {
      stats.authorizes++
      stats.scopes.push(u.searchParams.get("scope") ?? "")
      if (u.searchParams.get("code_challenge_method") !== "S256") return void json(res, 400, { error: "pkce_required" })
      const named = /organization:(\S+)/.exec(u.searchParams.get("scope") ?? "")?.[1]
      if (named && named in TENANTS) ssoTenant = named as TenantAlias
      else if (u.searchParams.get("prompt") === "login") ssoTenant = ssoTenant === "acme" ? "globex" : "acme"
      const code = randomUUID()
      codes.set(code, { challenge: u.searchParams.get("code_challenge") ?? "", nonce: u.searchParams.get("nonce") ?? "", tenant: ssoTenant })
      const back = new URL(u.searchParams.get("redirect_uri") ?? "/")
      back.searchParams.set("code", code)
      back.searchParams.set("state", u.searchParams.get("state") ?? "")
      res.writeHead(302, { location: back.toString() })
      return void res.end()
    }
    if (u.pathname === "/realms/nava/protocol/openid-connect/token" && req.method === "POST") {
      const f = await body(req)
      if (f.get("grant_type") === "authorization_code") {
        const rec = codes.get(f.get("code") ?? "")
        codes.delete(f.get("code") ?? "")
        const digest = createHash("sha256")
          .update(f.get("code_verifier") ?? "")
          .digest("base64url")
        if (!rec || rec.challenge !== digest) {
          stats.badVerifiers++
          return void json(res, 400, { error: "invalid_grant" })
        }
        return void json(res, 200, mint(rec.tenant, rec.nonce))
      }
      if (f.get("grant_type") === "refresh_token") {
        stats.refreshes++
        const token = f.get("refresh_token") ?? ""
        if (spentRefresh.has(token)) {
          stats.reusedRefreshTokens++
          liveRefresh.clear() // reuse ends the whole client session, the newest token included (S1)
          return void json(res, 400, { error: "invalid_grant" })
        }
        const tenant = liveRefresh.get(token)
        if (!tenant || !liveRefresh.delete(token)) return void json(res, 400, { error: "invalid_grant" })
        spentRefresh.add(token)
        return void json(res, 200, mint(tenant))
      }
      return void json(res, 400, { error: "unsupported_grant_type" })
    }
    if (u.pathname === "/realms/nava/protocol/openid-connect/logout") {
      // RP-initiated logout is a form POST: the ID token must not be in the URL.
      if (req.method !== "POST" || u.search !== "") return void json(res, 400, { error: "logout must be a POST with no query" })
      const f = await body(req)
      if (!f.get("id_token_hint")) return void json(res, 400, { error: "no id_token_hint" })
      res.writeHead(302, { location: f.get("post_logout_redirect_uri") ?? "/" })
      return void res.end()
    }
    if (u.pathname.startsWith("/api/v1/")) {
      stats.apiCalls.push(u.pathname)
      const token = (req.headers.authorization ?? "").replace(/^Bearer /, "")
      const tenant = liveAccess.get(token)
      stats.calls.push({ path: u.pathname, token, tenant, at: Date.now() })
      if (!tenant || opts.refuseApi) return void json(res, 401, { type: "urn:nava:problem:unauthorized", title: "unauthorized", status: 401, code: "unauthorized", detail: "", instance: "urn:x" })
      if (opts.suspended?.()) return void json(res, 403, { type: "urn:nava:problem:tenant_suspended", title: "Organization suspended", status: 403, code: "tenant_suspended", detail: "Your organization's access is suspended. Contact your administrator.", instance: "urn:x" })
      if (u.pathname === "/api/v1/me") {
        const meBody: Me = {
          user_id: "0b9f1c2e-aaaa-bbbb-cccc-ddddeeeeffff",
          tenant_id: TENANTS[tenant].tenant_id,
          groups: [],
          display_name: "Ada Lovelace",
          idp_alias: tenant,
          group_paths: [{ id: "g1", path: "service-desk" }],
          tenant_display_name: TENANTS[tenant].tenant_display_name,
          tenant_time_zone: TENANTS[tenant].tenant_time_zone,
          time_zone: null,
          ...opts.me,
        }
        return void json(res, 200, meBody)
      }
      let parsed: unknown
      let text: string | undefined
      if (req.method === "POST" || req.method === "PATCH" || req.method === "PUT") {
        const chunks: Buffer[] = []
        for await (const c of req) chunks.push(c as Buffer)
        try {
          text = Buffer.concat(chunks).toString()
          parsed = JSON.parse(text)
        } catch {
          parsed = undefined
        }
      }
      const extra = opts.api?.(u.pathname, u.searchParams, { method: req.method ?? "GET", body: parsed, ...(text === undefined ? {} : { text }), headers: req.headers })
      if (extra?.destroy) return void req.socket.destroy()
      if (extra?.raw) {
        res.writeHead(extra.status, { "content-type": extra.raw.contentType, "cache-control": "no-store", ...extra.headers })
        return void res.end(extra.raw.text)
      }
      if (extra) return void json(res, extra.status, extra.body, extra.headers)
      if (u.pathname === "/api/v1/entity-types") {
        return void json(res, 200, { items: [{ key: "incident", name: "Incident", number_prefix: "INC", numbering_mode: "gaps", current_version: 1, updated_at: "2026-12-01T10:00:00Z" }] })
      }
      if (u.pathname === "/api/v1/records/incident") return void json(res, 200, { items: [], total: 0, total_state: "exact" })
      if (u.pathname === "/api/v1/entity-types/incident") return void json(res, 200, { key: "incident", name: "Incident", version: 1, current: true, schema: { type: "object", properties: { title: { type: "string", title: "Title" } } } })
      if (u.pathname === "/api/v1/entity-types/incident/capabilities") {
        return void json(res, 200, { ops: opts.ops ?? ["read", "create", "write", "internal"], readable: ["title"], writable: ["title"] })
      }
      if (u.pathname === "/api/v1/tenant/settings/time-zone") return void json(res, 200, { time_zone: "Europe/Berlin" })
      if (u.pathname === "/api/v1/tenant/settings/theme") return void json(res, 200, { light: {} }, { etag: '"stub"' })
      return void json(res, 404, { type: "urn:nava:problem:not_found", title: "not found", status: 404, code: "not_found", detail: "", instance: "urn:x" })
    }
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
  return { url: origin, server, stats }
}
