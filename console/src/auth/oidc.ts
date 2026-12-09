// The only module that talks to the network outside @nava/sdk (ESLint exception, ADR-013 CI-C2):
// /console/config.json, and Keycloak's token endpoint. The end-session call is a top-level
// redirect built here, not a fetch. No tokens are stored here; session.ts holds them in memory.

/** What nava-core serves at /console/config.json (internal/consolebundle). */
export interface ConsoleConfig {
  /** The Keycloak realm URL. */
  issuer: string
  client_id: string
  /** Identifies the build, for the chunk-load reload guard. */
  build_id: string
}

export interface TokenSet {
  access_token: string
  refresh_token: string
  id_token: string
  /** Seconds. */
  expires_in: number
}

export type FetchFn = (input: string, init: RequestInit) => Promise<Response>

export const SCOPE = "openid organization"
export const CONFIG_PATH = "/console/config.json"

const realBase = (issuer: string) => issuer.replace(/\/+$/, "")
export const authorizeEndpoint = (issuer: string) => `${realBase(issuer)}/protocol/openid-connect/auth`
export const tokenEndpoint = (issuer: string) => `${realBase(issuer)}/protocol/openid-connect/token`
export const endSessionEndpoint = (issuer: string) => `${realBase(issuer)}/protocol/openid-connect/logout`

function isConfig(value: unknown): value is ConsoleConfig {
  if (typeof value !== "object" || value === null) return false
  const v = value as Record<string, unknown>
  return typeof v.issuer === "string" && typeof v.client_id === "string" && typeof v.build_id === "string"
}

export async function loadConfig(fetchFn: FetchFn = (input, init) => fetch(input, init)): Promise<ConsoleConfig> {
  const res = await fetchFn(CONFIG_PATH, { cache: "no-store" })
  if (!res.ok) throw new Error(`console config: HTTP ${res.status}`)
  const body: unknown = await res.json()
  if (!isConfig(body)) throw new Error("console config: unexpected shape")
  return body
}

export class TokenRequestError extends Error {
  readonly status: number
  constructor(status: number) {
    super(`token endpoint answered ${status}`)
    this.name = "TokenRequestError"
    this.status = status
  }
}

async function tokenRequest(config: ConsoleConfig, form: Record<string, string>, fetchFn: FetchFn): Promise<TokenSet> {
  const res = await fetchFn(tokenEndpoint(config.issuer), {
    method: "POST",
    headers: { "content-type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({ client_id: config.client_id, ...form }),
    credentials: "omit",
  })
  if (!res.ok) throw new TokenRequestError(res.status)
  const body = (await res.json()) as Partial<TokenSet>
  if (typeof body.access_token !== "string" || typeof body.refresh_token !== "string" || typeof body.id_token !== "string" || typeof body.expires_in !== "number") {
    throw new TokenRequestError(502)
  }
  return { access_token: body.access_token, refresh_token: body.refresh_token, id_token: body.id_token, expires_in: body.expires_in }
}

export const exchangeCode = (config: ConsoleConfig, p: { code: string; verifier: string; redirectUri: string }, fetchFn: FetchFn = (i, n) => fetch(i, n)) =>
  tokenRequest(config, { grant_type: "authorization_code", code: p.code, code_verifier: p.verifier, redirect_uri: p.redirectUri }, fetchFn)

export const refreshTokens = (config: ConsoleConfig, refreshToken: string, fetchFn: FetchFn = (i, n) => fetch(i, n)) =>
  tokenRequest(config, { grant_type: "refresh_token", refresh_token: refreshToken }, fetchFn)

export interface AuthorizeParams {
  redirectUri: string
  state: string
  nonce: string
  challenge: string
  /** `organization:<alias>` to pick a tenant; bare `organization` otherwise. */
  tenantAlias?: string | undefined
  /** Force Keycloak to ask again (tenant switch). */
  forceLogin?: boolean
}

export function authorizeUrl(config: ConsoleConfig, p: AuthorizeParams): string {
  const scope = p.tenantAlias ? `openid organization:${p.tenantAlias}` : SCOPE
  const q = new URLSearchParams({
    response_type: "code",
    client_id: config.client_id,
    redirect_uri: p.redirectUri,
    scope,
    state: p.state,
    nonce: p.nonce,
    code_challenge: p.challenge,
    code_challenge_method: "S256",
  })
  if (p.forceLogin) q.set("prompt", "login")
  return `${authorizeEndpoint(config.issuer)}?${q}`
}

/** The form fields of RP-initiated logout. Sent as a top-level POST: id_token_hint never goes in a URL. */
export function endSessionFields(config: ConsoleConfig, p: { idTokenHint: string; postLogoutRedirectUri: string }): Record<string, string> {
  return { client_id: config.client_id, id_token_hint: p.idTokenHint, post_logout_redirect_uri: p.postLogoutRedirectUri }
}
