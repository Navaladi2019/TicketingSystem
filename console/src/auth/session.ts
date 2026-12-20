// PLAN-014 contract C2: the console's whole session, in memory only.
//
// Tokens live in the closure of createSession(); nothing here writes one to localStorage,
// sessionStorage, IndexedDB, a cookie or a URL. The one storage write is the single-use PKCE
// "pending sign-in" record (verifier, state, nonce), needed to survive the top-level redirect to
// Keycloak and deleted the moment the redirect returns. It holds no token.
import { useSyncExternalStore } from "react"

import {
  authorizeUrl,
  endSessionEndpoint,
  endSessionFields,
  exchangeCode,
  loadConfig,
  refreshTokens,
  type ConsoleConfig,
  type TokenSet,
} from "./oidc"
import { challengeS256, encodeState, randomString, returnPathFromState, safeReturnPath } from "./pkce"

/** The only storage keys the console may ever write (CI-C3 allowlist). */
export const PENDING_KEY = "nava.oidc.pending"
export const RELOAD_GUARD_KEY = "nava.reloaded-build"
export const STORAGE_ALLOWLIST: readonly string[] = [PENDING_KEY, RELOAD_GUARD_KEY]

/** Refresh when fewer than this many ms remain (T9). */
export const REFRESH_WINDOW_MS = 60_000
const PENDING_TTL_MS = 10 * 60_000
export const CHANNEL_NAME = "nava-session"

export type SessionPhase = "starting" | "authenticated" | "redirecting" | "signed-out" | "error"
export type SessionError = "callback" | "organization" | "config" | "refused"

export interface Claims {
  locale?: string
  name?: string
}

export interface SessionState {
  phase: SessionPhase
  error?: SessionError
  claims: Claims
}

/** Thrown by getToken() when the session is gone; a sign-in redirect is already under way. */
export class SessionEndedError extends Error {
  constructor() {
    super("the session ended; signing in again")
    this.name = "SessionEndedError"
  }
}

export interface SessionChannel {
  post(message: { type: "logout" }): void
  onMessage(listener: (message: { type?: unknown }) => void): void
}

export interface SessionDeps {
  config: ConsoleConfig
  origin: string
  now(): number
  /** Top-level navigation. */
  redirect(url: string): void
  /** Top-level navigation by form POST, so no parameter appears in a URL (RP-initiated logout). */
  postForm(url: string, fields: Record<string, string>): void
  /** history.replaceState, to strip `code` and `state`. */
  replaceUrl(pathAndQuery: string): void
  location(): { path: string; search: string }
  pending: { get(): string | null; set(value: string): void; clear(): void }
  channel: SessionChannel | null
  /** Drops the whole query cache. */
  clearCache(): void
  exchangeCode: typeof exchangeCode
  refreshTokens: typeof refreshTokens
}

interface Pending {
  state: string
  verifier: string
  nonce: string
  expires: number
}

function decodeClaims(jwt: string): Record<string, unknown> {
  const payload = jwt.split(".")[1]
  if (!payload) return {}
  try {
    const bin = atob(payload.replace(/-/g, "+").replace(/_/g, "/"))
    const parsed: unknown = JSON.parse(new TextDecoder().decode(Uint8Array.from(bin, (c) => c.charCodeAt(0))))
    return typeof parsed === "object" && parsed !== null ? (parsed as Record<string, unknown>) : {}
  } catch {
    return {}
  }
}

/** More than one organization in the token: the console never guesses a tenant. */
class OrganizationError extends Error {}

function organizationCount(claim: unknown): number {
  if (Array.isArray(claim)) return claim.length
  if (typeof claim === "object" && claim !== null) return Object.keys(claim).length
  return 0
}

export function createSession(deps: SessionDeps) {
  let tokens: { access: string; refresh: string; id: string; expiresAt: number } | null = null
  let refreshing: Promise<void> | null = null
  // Bumped whenever the session is cleared (sign-out, another tab's logout, expiry, tenant switch,
  // a refused refresh). A refresh that finishes under an older generation is discarded.
  let generation = 0
  let started: Promise<void> | null = null
  // True once any API call has succeeded since this sign-in. In memory only (ADR-013 D3). A 401 before that
  // means the platform never accepted this user, so redirecting would loop through Keycloak forever.
  let apiAccepted = false
  // The latest ID token, memory only. It outlives dropTokens() so the "refused" screen can sign out at Keycloak
  // (ADR-013-E4); a refresh in flight does not hide it. Cleared by clearEverything() and signIn().
  let heldIdToken: string | null = null
  let state: SessionState = { phase: "starting", claims: {} }
  const listeners = new Set<() => void>()

  const set = (next: SessionState) => {
    state = next
    listeners.forEach((l) => l())
  }

  const dropTokens = () => {
    generation++
    tokens = null
    refreshing = null
  }

  function adopt(set_: TokenSet, expectedNonce?: string): void {
    const claims = decodeClaims(set_.id_token)
    if (expectedNonce !== undefined && claims.nonce !== expectedNonce) throw new Error("nonce mismatch")
    if (organizationCount(claims.organization) > 1) throw new OrganizationError()
    heldIdToken = set_.id_token
    tokens = { access: set_.access_token, refresh: set_.refresh_token, id: set_.id_token, expiresAt: deps.now() + set_.expires_in * 1000 }
    const next: Claims = {}
    if (typeof claims.locale === "string") next.locale = claims.locale
    if (typeof claims.name === "string") next.name = claims.name
    set({ phase: "authenticated", claims: next })
  }

  async function signIn(returnPath: string, opts: { tenantAlias?: string; forceLogin?: boolean } = {}): Promise<void> {
    heldIdToken = null
    const verifier = randomString(48)
    const nonce = randomString(16)
    const state_ = encodeState(randomString(16), safeReturnPath(returnPath, deps.origin))
    const challenge = await challengeS256(verifier)
    const record: Pending = { state: state_, verifier, nonce, expires: deps.now() + PENDING_TTL_MS }
    deps.pending.set(JSON.stringify(record))
    set({ phase: "redirecting", claims: {} })
    deps.redirect(
      authorizeUrl(deps.config, { redirectUri: `${deps.origin}/`, state: state_, nonce, challenge, tenantAlias: opts.tenantAlias, forceLogin: opts.forceLogin }),
    )
  }

  const here = () => {
    const l = deps.location()
    return `${l.path}${l.search}`
  }

  async function complete(code: string, returnedState: string): Promise<void> {
    const raw = deps.pending.get()
    deps.pending.clear() // single use, whatever happens next
    // The code is single-use too: strip it from the address bar before anything can fail.
    deps.replaceUrl(returnPathFromState(returnedState, deps.origin))
    let pending: Pending | null = null
    try {
      pending = raw ? (JSON.parse(raw) as Pending) : null
    } catch {
      pending = null
    }
    if (!pending || pending.state !== returnedState || pending.expires < deps.now()) {
      set({ phase: "error", error: "callback", claims: {} })
      return
    }
    // Same guard as doRefresh(): a sign-out (here or in another tab) or a tenant switch while the
    // code is being exchanged owns the next step, and the late token set must not revive the session.
    const mine = generation
    apiAccepted = false
    try {
      const fresh = await deps.exchangeCode(deps.config, { code, verifier: pending.verifier, redirectUri: `${deps.origin}/` })
      if (mine !== generation) return
      adopt(fresh, pending.nonce)
    } catch (e) {
      if (mine !== generation) return
      dropTokens()
      set({ phase: "error", error: e instanceof OrganizationError ? "organization" : "callback", claims: {} })
    }
  }

  function start(): Promise<void> {
    started ??= (async () => {
      const { search } = deps.location()
      const q = new URLSearchParams(search)
      const code = q.get("code")
      const returned = q.get("state")
      if (code && returned) return complete(code, returned)
      if (q.get("error")) {
        deps.pending.clear()
        deps.replaceUrl("/")
        set({ phase: "error", error: "callback", claims: {} })
        return
      }
      // A reload or a new tab has no tokens: go to Keycloak with no prompt; the path rides in `state`.
      return signIn(here())
    })()
    return started
  }

  /** The platform never accepted this user: an error screen, not a redirect that Keycloak answers at once. */
  function refuse(): void {
    deps.clearCache()
    set({ phase: "error", error: "refused", claims: {} })
  }

  function endedBy(redirectBack: boolean): SessionEndedError {
    dropTokens()
    if (redirectBack && !apiAccepted && state.phase === "authenticated") {
      refuse()
    } else if (redirectBack && state.phase !== "redirecting") {
      // Mark it now, not after signIn's first await, so a second caller sees one redirect under way.
      set({ phase: "redirecting", claims: {} })
      void signIn(here())
    }
    return new SessionEndedError()
  }

  async function doRefresh(): Promise<void> {
    const current = tokens
    if (!current) throw endedBy(true)
    // The refresh token is consumed by this one request. Whatever happens, it is never used again.
    tokens = null
    const mine = generation
    let fresh: TokenSet
    try {
      fresh = await deps.refreshTokens(deps.config, current.refresh)
    } catch {
      // Cleared meanwhile (sign-out, tenant switch...): that path already owns the next step.
      throw mine === generation ? endedBy(true) : new SessionEndedError()
    }
    // A refresh that lands after the session was cleared must not bring it back.
    if (mine !== generation) throw new SessionEndedError()
    try {
      adopt(fresh)
    } catch {
      throw endedBy(true)
    }
  }

  function refreshOnce(): Promise<void> {
    refreshing ??= doRefresh().finally(() => {
      refreshing = null
    })
    return refreshing
  }

  async function getToken(ctx?: { rejected: string }): Promise<string> {
    if (refreshing) await refreshing
    if (!tokens) throw endedBy(state.phase === "authenticated")
    const stale = deps.now() > tokens.expiresAt - REFRESH_WINDOW_MS
    // After a 401 refresh once, unless someone already did while this call waited.
    if (stale || (ctx !== undefined && ctx.rejected === tokens.access)) await refreshOnce()
    if (!tokens) throw new SessionEndedError()
    return tokens.access
  }

  function clearEverything(next: SessionPhase): void {
    dropTokens()
    heldIdToken = null
    deps.clearCache()
    set({ phase: next, claims: {} })
  }

  function signOut(): void {
    const idToken = heldIdToken ?? undefined
    clearEverything("signed-out")
    deps.channel?.post({ type: "logout" })
    // A form POST, so the ID token never appears in a URL, history entry or log.
    if (idToken) deps.postForm(endSessionEndpoint(deps.config.issuer), endSessionFields(deps.config, { idTokenHint: idToken, postLogoutRedirectUri: `${deps.origin}/` }))
    else deps.redirect(`${deps.origin}/`)
  }

  async function switchTenant(alias?: string): Promise<void> {
    clearEverything("redirecting")
    await signIn("/", alias ? { tenantAlias: alias, forceLogin: true } : { forceLogin: true })
  }

  /** A 401 that survived the one retry: the session is not good any more. */
  function expire(): void {
    if (state.phase !== "authenticated") return
    dropTokens()
    deps.clearCache()
    if (!apiAccepted) {
      // Refused before any call worked: show an error; its button signs out at Keycloak (needs the ID token).
      refuse()
      return
    }
    void signIn(here())
  }

  deps.channel?.onMessage((m) => {
    if (m.type === "logout") clearEverything("signed-out")
  })

  return {
    start,
    signIn,
    signOut,
    switchTenant,
    getToken,
    expire,
    markApiAccepted: () => {
      apiAccepted = true
    },
    getSnapshot: () => state,
    subscribe(listener: () => void) {
      listeners.add(listener)
      return () => listeners.delete(listener)
    },
  }
}

export type Session = ReturnType<typeof createSession>

// ---- the browser singleton -------------------------------------------------------------------

let current: Session | null = null
let cacheCleaner: () => void = () => {}

/** main.tsx hands over the QueryClient's clear(). */
export function setCacheCleaner(fn: () => void): void {
  cacheCleaner = fn
}

/** Drops every cached answer (the suspended notice calls it). */
export function clearQueryCache(): void {
  cacheCleaner()
}

/** Builds the browser session from /console/config.json. Called once, by main.tsx. */
export async function initSession(config?: ConsoleConfig): Promise<{ session: Session; config: ConsoleConfig }> {
  const cfg = config ?? (await loadConfig())
  const channel =
    typeof BroadcastChannel === "undefined"
      ? null
      : (() => {
          const bc = new BroadcastChannel(CHANNEL_NAME)
          return {
            post: (m: { type: "logout" }) => bc.postMessage(m),
            onMessage: (l: (m: { type?: unknown }) => void) => {
              bc.onmessage = (e: MessageEvent<{ type?: unknown }>) => l(e.data ?? {})
            },
          }
        })()
  current = createSession({
    config: cfg,
    origin: window.location.origin,
    now: () => Date.now(),
    redirect: (url) => window.location.assign(url),
    postForm: (url, fields) => {
      const form = document.createElement("form")
      form.method = "POST"
      form.action = url
      for (const [name, value] of Object.entries(fields)) {
        const input = document.createElement("input")
        input.type = "hidden"
        input.name = name
        input.value = value
        form.append(input)
      }
      document.body.append(form)
      form.submit()
    },
    replaceUrl: (p) => window.history.replaceState(null, "", p),
    location: () => ({ path: window.location.pathname, search: window.location.search }),
    pending: {
      get: () => window.sessionStorage.getItem(PENDING_KEY),
      set: (v) => window.sessionStorage.setItem(PENDING_KEY, v),
      clear: () => window.sessionStorage.removeItem(PENDING_KEY),
    },
    channel,
    clearCache: () => cacheCleaner(),
    exchangeCode,
    refreshTokens,
  })
  return { session: current, config: cfg }
}

function need(): Session {
  if (!current) throw new Error("session: initSession() has not run")
  return current
}

export const getToken = (ctx?: { rejected: string }) => need().getToken(ctx)
export const signIn = (returnPath: string) => need().signIn(returnPath)
export const signOut = () => need().signOut()
export const switchTenant = (alias?: string) => need().switchTenant(alias)
export const expireSession = () => need().expire()
export const markApiAccepted = () => need().markApiAccepted()

export function useSession(): SessionState {
  const s = need()
  return useSyncExternalStore(s.subscribe, s.getSnapshot)
}

/** Warn on `beforeunload` while a form has unsaved changes (for later screens). */
export function guardUnsavedChanges(isDirty: () => boolean): () => void {
  const handler = (e: BeforeUnloadEvent) => {
    if (isDirty()) e.preventDefault()
  }
  window.addEventListener("beforeunload", handler)
  return () => window.removeEventListener("beforeunload", handler)
}
