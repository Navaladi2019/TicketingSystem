// The operator app's one route to the platform: /api/v1/operator/* on its own origin (api/paths/operator.yaml).
// The SDK has no operator client, so this module is the typed edge; it takes the transport and the token provider
// as arguments and never reads a token from, or writes one to, any storage.

export type TenantState = "provisioning" | "active" | "suspended" | "abandoned"

export const isTenantState = (v: unknown): v is TenantState => v === "active" || v === "suspended" || v === "provisioning" || v === "abandoned"

export interface TenantSummary {
  id: string
  display_name: string | null
  state: TenantState
  state_version: number
  domains: string[]
  created_at: string
  /** A cancelled setup whose identity-provider clean-up has not finished: its domains are still reserved (ADR-018). */
  cleanup_pending: boolean
}

export interface TenantList {
  tenants: TenantSummary[]
  next_after?: string
}

export interface AuditEntry {
  id: string
  occurred_at: string
  action: string
  actor: string
  before_state?: string
  after_state?: string
  reason_code?: string
  reference?: string
}

export interface AuditList {
  entries: AuditEntry[]
  next_after?: string
}

export interface OnboardRequest {
  admin_email: string
  email_domains: string[]
  display_name?: string
  identity_provider: { provider_id: "oidc" | "saml"; display_name?: string; config: Record<string, string> }
}

export interface OnboardedTenant {
  tenant_id: string
  state: "active"
  /** True when the platform answered 200: this request had already finished and nothing new was created. */
  replayed?: boolean
}

export interface SetStateRequest {
  state: "suspended" | "active"
  reason_code: string
  reference?: string
  confirm_domain?: string
}

export interface FieldProblem {
  pointer: string
  rule?: string
}

/** An RFC 9457 problem from the operator routes. `etag` is the current ETag a 412 carries. */
export class OperatorProblem extends Error {
  readonly status: number
  readonly code: string
  readonly fields: FieldProblem[]
  readonly etag?: string
  constructor(init: { status: number; code: string; fields?: FieldProblem[]; etag?: string }) {
    super(`operator API ${init.status} ${init.code}`)
    this.name = "OperatorProblem"
    this.status = init.status
    this.code = init.code
    this.fields = init.fields ?? []
    if (init.etag !== undefined) this.etag = init.etag
  }
}

/** The transport failed before any answer (offline, DNS, reset). */
export class NetworkError extends Error {
  constructor() {
    super("network error")
    this.name = "NetworkError"
  }
}

export interface OperatorApiOptions {
  baseUrl: string
  getToken: (ctx?: { rejected: string }) => Promise<string>
  fetch: typeof globalThis.fetch
  /** A 401 that survived the one refresh: the session is over. */
  onUnauthorized?: () => void
  /** The first answer the platform accepted (any 2xx). */
  onAccepted?: () => void
}

const BASE = "/api/v1/operator/tenants"

export function createOperatorApi(o: OperatorApiOptions) {
  async function send(method: string, path: string, init: { body?: unknown; headers?: Record<string, string> } = {}): Promise<Response> {
    const attempt = async (rejected?: string): Promise<Response> => {
      const token = await o.getToken(rejected === undefined ? undefined : { rejected })
      const headers: Record<string, string> = { accept: "application/json", authorization: `Bearer ${token}`, ...init.headers }
      if (init.body !== undefined) headers["content-type"] = "application/json"
      try {
        const res = await o.fetch(`${o.baseUrl}${path}`, {
          method,
          headers,
          ...(init.body !== undefined ? { body: JSON.stringify(init.body) } : {}),
          credentials: "omit",
          cache: "no-store",
        })
        return Object.assign(res, { sentToken: token })
      } catch (e) {
        if (e instanceof Error && e.name === "SessionEndedError") throw e
        throw new NetworkError()
      }
    }
    const first = (await attempt()) as Response & { sentToken: string }
    // One refresh after a 401: the provider is told which token the server refused.
    const res = first.status === 401 ? await attempt(first.sentToken) : first
    if (res.status === 401) o.onUnauthorized?.()
    else if (res.ok) o.onAccepted?.()
    return res
  }

  async function problem(res: Response): Promise<OperatorProblem> {
    let code = ""
    let fields: FieldProblem[] = []
    try {
      const body = (await res.json()) as { code?: unknown; errors?: unknown }
      if (typeof body.code === "string") code = body.code
      if (Array.isArray(body.errors)) {
        fields = body.errors.flatMap((e: unknown) => {
          const p = (e as { pointer?: unknown; rule?: unknown } | null) ?? {}
          return typeof p.pointer === "string" ? [{ pointer: p.pointer, ...(typeof p.rule === "string" ? { rule: p.rule } : {}) }] : []
        })
      }
    } catch {
      // not a problem document (a proxy page): the status says enough
    }
    const etag = res.headers.get("ETag")
    return new OperatorProblem({ status: res.status, code, fields, ...(etag ? { etag } : {}) })
  }

  async function json<T>(res: Response): Promise<T> {
    if (!res.ok) throw await problem(res)
    return (await res.json()) as T
  }

  const q = (params: Record<string, string | number | undefined>) => {
    const s = new URLSearchParams()
    for (const [k, v] of Object.entries(params)) if (v !== undefined && v !== "") s.set(k, String(v))
    const str = s.toString()
    return str ? `?${str}` : ""
  }

  return {
    listTenants: async (p: { state?: TenantState; domain?: string; after?: string; limit?: number } = {}) =>
      json<TenantList>(await send("GET", BASE + q({ state: p.state, domain: p.domain?.trim().toLowerCase(), after: p.after, limit: p.limit }))),
    /** The tenant and the ETag a state change must send back as `If-Match`. */
    getTenant: async (id: string): Promise<{ tenant: TenantSummary; etag: string }> => {
      const res = await send("GET", `${BASE}/${encodeURIComponent(id)}`)
      const tenant = await json<TenantSummary>(res)
      return { tenant, etag: res.headers.get("ETag") ?? `"${tenant.state_version}"` }
    },
    listAudit: async (id: string, p: { after?: string; limit?: number } = {}) =>
      json<AuditList>(await send("GET", `${BASE}/${encodeURIComponent(id)}/audit${q({ after: p.after, limit: p.limit })}`)),
    /** `idempotencyKey` is the form's key: the same on a retry, new when a field changed. */
    onboard: async (body: OnboardRequest, idempotencyKey: string): Promise<OnboardedTenant> => {
      const res = await send("POST", BASE, { body, headers: { "idempotency-key": idempotencyKey } })
      return { ...(await json<OnboardedTenant>(res)), replayed: res.status === 200 }
    },
    setState: async (id: string, body: SetStateRequest, etag: string) =>
      json<{ id: string; state: TenantState; state_version: number }>(
        await send("PUT", `${BASE}/${encodeURIComponent(id)}/state`, { body, headers: { "if-match": etag } }),
      ),
  }
}

export type OperatorApi = ReturnType<typeof createOperatorApi>
