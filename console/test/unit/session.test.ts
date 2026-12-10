import { describe, expect, it, vi } from "vitest"

import type { ConsoleConfig, TokenSet } from "~/auth/oidc"
import { createSession, PENDING_KEY, REFRESH_WINDOW_MS, SessionEndedError, type SessionDeps } from "~/auth/session"

const config: ConsoleConfig = { issuer: "http://kc.test/realms/nava", client_id: "nava-web", build_id: "b1" }
const ORIGIN = "http://console.test"

const b64 = (o: unknown) => Buffer.from(JSON.stringify(o)).toString("base64url")
const jwt = (claims: Record<string, unknown>) => `h.${b64(claims)}.s`

let counter = 0
function tokenSet(over: { nonce?: string; claims?: Record<string, unknown>; expires_in?: number } = {}): TokenSet {
  counter++
  return {
    access_token: `access-${counter}`,
    refresh_token: `refresh-${counter}`,
    id_token: jwt({ nonce: over.nonce, organization: { acme: { id: "o1" } }, ...over.claims }),
    expires_in: over.expires_in ?? 300,
  }
}

function harness(opts: { search?: string; path?: string; now?: { t: number } } = {}) {
  const clock = opts.now ?? { t: 1_000_000 }
  const stored: { value: string | null; writes: string[] } = { value: null, writes: [] }
  const redirects: string[] = []
  const posts: Array<{ url: string; fields: Record<string, string> }> = []
  const replaced: string[] = []
  const posted: unknown[] = []
  let onMessage: (m: { type?: unknown }) => void = () => {}
  const clearCache = vi.fn()
  const exchangeCode = vi.fn<SessionDeps["exchangeCode"]>()
  const refreshTokens = vi.fn<SessionDeps["refreshTokens"]>()
  const deps: SessionDeps = {
    config,
    origin: ORIGIN,
    now: () => clock.t,
    redirect: (u) => void redirects.push(u),
    postForm: (url, fields) => void posts.push({ url, fields }),
    replaceUrl: (p) => void replaced.push(p),
    location: () => ({ path: opts.path ?? "/workspace", search: opts.search ?? "" }),
    pending: {
      get: () => stored.value,
      set: (v) => {
        stored.value = v
        stored.writes.push(v)
      },
      clear: () => {
        stored.value = null
      },
    },
    channel: { post: (m) => void posted.push(m), onMessage: (l) => (onMessage = l) },
    clearCache,
    exchangeCode,
    refreshTokens,
  }
  const session = createSession(deps)
  return { session, clock, stored, redirects, posts, replaced, posted, clearCache, exchangeCode, refreshTokens, fromOtherTab: (m: { type?: unknown }) => onMessage(m) }
}

/** Runs the redirect out and the callback in, as the browser would; returns the signed-in harness. */
async function signedIn(over: Parameters<typeof tokenSet>[0] = {}, startAt = "/workspace?x=1") {
  const first = harness({ path: "/workspace", search: "?x=1" })
  await first.session.start()
  const url = new URL(first.redirects[0]!)
  const state = url.searchParams.get("state")!
  const nonce = url.searchParams.get("nonce")!
  const second = harness({ search: `?code=c1&state=${state}` })
  second.stored.value = first.stored.value // the sessionStorage record survives the redirect
  second.exchangeCode.mockResolvedValue(tokenSet({ nonce, ...over }))
  await second.session.start()
  void startAt
  return { h: second, state, nonce, verifier: JSON.parse(first.stored.value!).verifier as string }
}

describe("sign-in redirect", () => {
  it("starts with a top-level redirect: PKCE S256, scope, return path in state", async () => {
    const h = harness({ path: "/workspace", search: "?q=1" })
    await h.session.start()
    const url = new URL(h.redirects[0]!)
    expect(url.origin + url.pathname).toBe("http://kc.test/realms/nava/protocol/openid-connect/auth")
    expect(url.searchParams.get("response_type")).toBe("code")
    expect(url.searchParams.get("client_id")).toBe("nava-web")
    expect(url.searchParams.get("scope")).toBe("openid organization")
    expect(url.searchParams.get("code_challenge_method")).toBe("S256")
    expect(url.searchParams.get("redirect_uri")).toBe(`${ORIGIN}/`)
    expect(url.searchParams.get("prompt")).toBeNull()
    const state = url.searchParams.get("state")!
    expect(Buffer.from(state.split(".")[1]!, "base64url").toString()).toBe("/workspace?q=1")
    expect(h.session.getSnapshot().phase).toBe("redirecting")
  })

  it("keeps only the PKCE record in storage, with no token in it", async () => {
    const h = harness()
    await h.session.start()
    const record = JSON.parse(h.stored.value!) as Record<string, unknown>
    expect(Object.keys(record).sort()).toEqual(["expires", "nonce", "state", "verifier"])
    expect(PENDING_KEY).toBe("nava.oidc.pending")
  })

  it("never sends a return path that leaves the origin", async () => {
    const h = harness()
    await h.session.signIn("//evil.example/steal")
    const state = new URL(h.redirects[0]!).searchParams.get("state")!
    expect(Buffer.from(state.split(".")[1]!, "base64url").toString()).toBe("/")
  })
})

describe("callback", () => {
  it("exchanges the code with the verifier, strips code and state, clears the PKCE record", async () => {
    const { h, verifier } = await signedIn({ claims: { locale: "de", name: "Ada" } })
    expect(h.exchangeCode).toHaveBeenCalledWith(config, { code: "c1", verifier, redirectUri: `${ORIGIN}/` })
    expect(h.replaced).toEqual(["/workspace?x=1"])
    expect(h.stored.value).toBeNull()
    expect(h.session.getSnapshot()).toEqual({ phase: "authenticated", claims: { locale: "de", name: "Ada" } })
  })

  it("refuses a state it did not issue, without exchanging the code", async () => {
    const first = harness()
    await first.session.start()
    const h = harness({ search: "?code=c1&state=forged.L2V2aWw" })
    h.stored.value = first.stored.value
    await h.session.start()
    expect(h.exchangeCode).not.toHaveBeenCalled()
    expect(h.session.getSnapshot()).toMatchObject({ phase: "error", error: "callback" })
    expect(h.stored.value).toBeNull()
  })

  it("refuses an ID token whose nonce is not ours", async () => {
    const first = harness()
    await first.session.start()
    const state = new URL(first.redirects[0]!).searchParams.get("state")!
    const h = harness({ search: `?code=c1&state=${state}` })
    h.stored.value = first.stored.value
    h.exchangeCode.mockResolvedValue(tokenSet({ nonce: "someone-elses" }))
    await h.session.start()
    expect(h.session.getSnapshot()).toMatchObject({ phase: "error", error: "callback" })
    await expect(h.session.getToken()).rejects.toBeInstanceOf(SessionEndedError)
  })

  it("refuses a token bound to more than one organization", async () => {
    const { h } = await signedIn({ claims: { organization: { a: {}, b: {} } } })
    expect(h.session.getSnapshot()).toMatchObject({ phase: "error", error: "organization" })
  })

  it("treats an IdP error response as a failed sign-in", async () => {
    const h = harness({ search: "?error=access_denied" })
    await h.session.start()
    expect(h.session.getSnapshot()).toMatchObject({ phase: "error", error: "callback" })
  })
})

describe("getToken: lazy single-flight refresh", () => {
  it("returns the access token with no request while more than 60 s remain", async () => {
    const { h } = await signedIn({ expires_in: 300 })
    const token = await h.session.getToken()
    expect(token).toBe("access-" + (counter))
    expect(h.refreshTokens).not.toHaveBeenCalled()
  })

  it("refreshes when fewer than 60 s remain, and uses the rotated tokens", async () => {
    const { h } = await signedIn({ expires_in: 300 })
    const firstRefresh = h.exchangeCode.mock.results.length // the signed-in refresh token is the exchange's
    void firstRefresh
    const exchanged = (await h.exchangeCode.mock.results[0]!.value) as TokenSet
    h.refreshTokens.mockResolvedValue(tokenSet({ expires_in: 300 }))
    h.clock.t += (300 - 59) * 1000 // 59 s left
    const token = await h.session.getToken()
    expect(h.refreshTokens).toHaveBeenCalledTimes(1)
    expect(h.refreshTokens).toHaveBeenCalledWith(config, exchanged.refresh_token)
    expect(token).toBe(`access-${counter}`)
    // and the next refresh presents the rotated refresh token, never the old one
    const rotated = (await h.refreshTokens.mock.results[0]!.value) as TokenSet
    h.refreshTokens.mockResolvedValue(tokenSet())
    h.clock.t += 290 * 1000
    await h.session.getToken()
    expect(h.refreshTokens).toHaveBeenLastCalledWith(config, rotated.refresh_token)
  })

  it("is exactly 60 s: at 61 s left there is no refresh", async () => {
    const { h } = await signedIn({ expires_in: 300 })
    h.clock.t += (300 - 61) * 1000
    await h.session.getToken()
    expect(h.refreshTokens).not.toHaveBeenCalled()
    expect(REFRESH_WINDOW_MS).toBe(60_000)
  })

  it("sends one refresh request for any number of concurrent callers", async () => {
    const { h } = await signedIn({ expires_in: 300 })
    let release!: (t: TokenSet) => void
    h.refreshTokens.mockReturnValue(new Promise<TokenSet>((r) => (release = r)))
    h.clock.t += 280 * 1000
    const calls = Array.from({ length: 8 }, () => h.session.getToken())
    await Promise.resolve()
    release(tokenSet())
    const tokens = await Promise.all(calls)
    expect(h.refreshTokens).toHaveBeenCalledTimes(1)
    expect(new Set(tokens).size).toBe(1)
  })

  it("goes straight to the sign-in redirect when the refresh is refused, and never retries with the old token", async () => {
    const { h } = await signedIn({ expires_in: 300 })
    h.session.markApiAccepted()
    h.refreshTokens.mockRejectedValue(new Error("invalid_grant"))
    h.clock.t += 280 * 1000
    h.redirects.length = 0
    await expect(h.session.getToken()).rejects.toBeInstanceOf(SessionEndedError)
    expect(h.refreshTokens).toHaveBeenCalledTimes(1)
    await vi.waitFor(() => expect(h.redirects).toHaveLength(1))
    expect(new URL(h.redirects[0]!).pathname).toContain("/protocol/openid-connect/auth")
    // a late caller does not try the consumed refresh token again
    await expect(h.session.getToken()).rejects.toBeInstanceOf(SessionEndedError)
    expect(h.refreshTokens).toHaveBeenCalledTimes(1)
  })

  it("a refused refresh starts exactly one sign-in redirect, however many callers wait", async () => {
    const { h } = await signedIn({ expires_in: 300 })
    h.session.markApiAccepted()
    h.refreshTokens.mockRejectedValue(new Error("invalid_grant"))
    h.clock.t += 280 * 1000
    h.redirects.length = 0
    const results = await Promise.all(Array.from({ length: 5 }, () => h.session.getToken().catch((e: unknown) => e)))
    results.forEach((r) => expect(r).toBeInstanceOf(SessionEndedError))
    await new Promise((r) => setTimeout(r, 20))
    await h.session.getToken().catch(() => {})
    await new Promise((r) => setTimeout(r, 20))
    expect(h.redirects).toHaveLength(1)
  })

  it("after a 401 refreshes once, then hands out the new token", async () => {
    const { h } = await signedIn({ expires_in: 300 })
    const stale = await h.session.getToken()
    h.refreshTokens.mockResolvedValue(tokenSet())
    const fresh = await h.session.getToken({ rejected: stale })
    expect(h.refreshTokens).toHaveBeenCalledTimes(1)
    expect(fresh).not.toBe(stale)
  })

  it("does not refresh again when the rejected token was already replaced", async () => {
    const { h } = await signedIn({ expires_in: 300 })
    const old = await h.session.getToken()
    h.refreshTokens.mockResolvedValue(tokenSet())
    await h.session.getToken({ rejected: old })
    await h.session.getToken({ rejected: old }) // a second caller that saw the same 401
    expect(h.refreshTokens).toHaveBeenCalledTimes(1)
  })

  it("a 401 before any API call succeeded shows an error and does not redirect (TICK-1453)", async () => {
    const { h } = await signedIn()
    h.redirects.length = 0
    h.session.expire()
    await Promise.resolve()
    expect(h.redirects).toEqual([])
    expect(h.session.getSnapshot()).toMatchObject({ phase: "error", error: "refused" })
    expect(h.clearCache).toHaveBeenCalled()
  })

  it("signing out from the refused screen posts Keycloak's logout with the ID token", async () => {
    const { h } = await signedIn()
    h.session.expire()
    h.session.signOut()
    expect(h.posts).toHaveLength(1)
    expect(h.posts[0]!.fields.id_token_hint).toBeTruthy()
    expect(h.session.getSnapshot().phase).toBe("signed-out")
  })

  it("a 401 while a refresh is running still keeps the ID token for the sign-out", async () => {
    const { h } = await signedIn({ expires_in: 30 })
    h.refreshTokens.mockReturnValue(new Promise(() => {})) // the refresh never answers
    void h.session.getToken()
    h.session.expire()
    h.session.signOut()
    expect(h.posts[0]!.fields.id_token_hint).toBeTruthy()
  })

  it("another tab's logout drops the kept ID token", async () => {
    const { h } = await signedIn()
    h.session.expire()
    h.fromOtherTab({ type: "logout" })
    h.session.signOut()
    expect(h.posts).toEqual([])
  })

  it("a refused refresh clears the query cache", async () => {
    const { h } = await signedIn({ expires_in: 30 })
    h.refreshTokens.mockRejectedValue(new Error("invalid_grant"))
    await h.session.getToken().catch(() => {})
    expect(h.clearCache).toHaveBeenCalled()
  })

  it("a successful token refresh does not reset the accepted flag: a later 401 redirects once", async () => {
    const { h } = await signedIn({ expires_in: 30 })
    h.session.markApiAccepted()
    h.refreshTokens.mockResolvedValue(tokenSet({ expires_in: 300 }))
    await h.session.getToken() // refreshes
    h.redirects.length = 0
    h.session.expire()
    await vi.waitFor(() => expect(h.redirects).toHaveLength(1))
    expect(h.session.getSnapshot().error).toBeUndefined()
  })

  it("a refused token refresh before any API call succeeded shows the error, no redirect", async () => {
    const { h } = await signedIn({ expires_in: 30 }) // under the refresh window: getToken() refreshes
    h.redirects.length = 0
    h.refreshTokens.mockRejectedValue(new Error("invalid_grant"))
    await expect(h.session.getToken()).rejects.toBeInstanceOf(SessionEndedError)
    expect(h.redirects).toEqual([])
    expect(h.session.getSnapshot()).toMatchObject({ phase: "error", error: "refused" })
    h.session.signOut()
    expect(h.posts[0]!.fields.id_token_hint).toBeTruthy()
  })

  it("a 401 that survived the retry ends the session with a sign-in redirect", async () => {
    const { h } = await signedIn()
    h.session.markApiAccepted()
    h.redirects.length = 0
    h.session.expire()
    await vi.waitFor(() => expect(h.redirects).toHaveLength(1))
    await expect(h.session.getToken()).rejects.toBeInstanceOf(SessionEndedError)
  })
})

describe("sign-out and tenant switch", () => {
  it("clears tokens and the cache, tells other tabs, then ends the Keycloak session", async () => {
    const { h } = await signedIn()
    const idToken = (await h.exchangeCode.mock.results[0]!.value).id_token as string
    h.redirects.length = 0
    h.session.signOut()
    expect(h.clearCache).toHaveBeenCalled()
    expect(h.posted).toEqual([{ type: "logout" }])
    // A form POST: the ID token is in the body, never in a URL.
    expect(h.redirects).toEqual([])
    expect(h.posts).toHaveLength(1)
    expect(h.posts[0]!.url).toBe("http://kc.test/realms/nava/protocol/openid-connect/logout")
    expect(h.posts[0]!.url).not.toContain(idToken)
    expect(h.posts[0]!.fields).toEqual({ client_id: "nava-web", id_token_hint: idToken, post_logout_redirect_uri: `${ORIGIN}/` })
    await expect(h.session.getToken()).rejects.toBeInstanceOf(SessionEndedError)
  })

  it("drops its tokens when another tab signs out", async () => {
    const { h } = await signedIn()
    h.redirects.length = 0
    h.fromOtherTab({ type: "logout" })
    expect(h.session.getSnapshot().phase).toBe("signed-out")
    expect(h.clearCache).toHaveBeenCalled()
    expect(h.redirects).toEqual([])
    await expect(h.session.getToken()).rejects.toBeInstanceOf(SessionEndedError)
  })

  it("ignores other messages on the channel", async () => {
    const { h } = await signedIn()
    h.fromOtherTab({ type: "ping" })
    expect(h.session.getSnapshot().phase).toBe("authenticated")
  })

  it("switch tenant clears all state and signs in again, naming the tenant when given", async () => {
    const { h } = await signedIn()
    h.redirects.length = 0
    await h.session.switchTenant("globex")
    expect(h.clearCache).toHaveBeenCalled()
    const url = new URL(h.redirects[0]!)
    expect(url.searchParams.get("scope")).toBe("openid organization:globex")
    expect(url.searchParams.get("prompt")).toBe("login")
    await expect(h.session.getToken()).rejects.toBeInstanceOf(SessionEndedError)
  })
})

describe("storage", () => {
  it("never writes an access, refresh or ID token to the only storage sink it has", async () => {
    const { h } = await signedIn()
    const exchanged = (await h.exchangeCode.mock.results[0]!.value) as TokenSet
    h.refreshTokens.mockResolvedValue(tokenSet())
    h.clock.t += 290 * 1000
    await h.session.getToken()
    h.session.signOut()
    const everything = h.stored.writes.join("\n")
    for (const secret of [exchanged.access_token, exchanged.refresh_token, exchanged.id_token]) expect(everything).not.toContain(secret)
    expect(everything).not.toMatch(/eyJ|\.[A-Za-z0-9_-]{20,}\./)
  })
})

// Adversarial (TICK-1377 security review): a refresh that was already in flight when the session
// was cleared must not bring the session back. Shared-computer case: the user signs out in tab A
// while tab B is refreshing; tab B must stay signed out, with no token to hand out.
describe("adversarial: a late refresh never revives a cleared session", () => {
  async function refreshInFlight() {
    const { h } = await signedIn({ expires_in: 300 })
    let release!: (t: TokenSet) => void
    h.refreshTokens.mockReturnValue(new Promise<TokenSet>((r) => (release = r)))
    h.clock.t += 280 * 1000
    const pending = h.session.getToken().catch((e: unknown) => e)
    await vi.waitFor(() => expect(h.refreshTokens).toHaveBeenCalledTimes(1))
    return { h, pending, release }
  }

  it("after another tab signs out", async () => {
    const { h, pending, release } = await refreshInFlight()
    h.fromOtherTab({ type: "logout" })
    release(tokenSet())
    expect(await pending).toBeInstanceOf(SessionEndedError)
    expect(h.session.getSnapshot().phase).toBe("signed-out")
    await expect(h.session.getToken()).rejects.toBeInstanceOf(SessionEndedError)
  })

  it("after this tab signs out", async () => {
    const { h, pending, release } = await refreshInFlight()
    h.session.signOut()
    release(tokenSet())
    expect(await pending).toBeInstanceOf(SessionEndedError)
    expect(h.session.getSnapshot().phase).toBe("signed-out")
    await expect(h.session.getToken()).rejects.toBeInstanceOf(SessionEndedError)
  })

  it("after a tenant switch: the old tenant's token is never handed out", async () => {
    const { h, pending, release } = await refreshInFlight()
    const switching = h.session.switchTenant("globex")
    const oldTenant = tokenSet()
    release(oldTenant)
    await switching
    expect(await pending).toBeInstanceOf(SessionEndedError)
    expect(h.session.getSnapshot().phase).toBe("redirecting")
    await expect(h.session.getToken()).rejects.toBeInstanceOf(SessionEndedError)
  })
})

// TICK-1378 (TICK-1377 security re-review, Low): the code exchange gets the same generation guard as
// doRefresh(). Another tab signs out while this tab's callback is exchanging its code: the late token
// set must be dropped, never adopted, so this tab stays signed out with nothing to hand out.
describe("adversarial: a late code exchange never revives a cleared session", () => {
  async function exchangeInFlight() {
    const first = harness({ path: "/workspace", search: "" })
    await first.session.start()
    const url = new URL(first.redirects[0]!)
    const state = url.searchParams.get("state")!
    const nonce = url.searchParams.get("nonce")!
    const h = harness({ search: `?code=c1&state=${state}` })
    h.stored.value = first.stored.value
    let release!: (t: TokenSet) => void
    h.exchangeCode.mockReturnValue(new Promise<TokenSet>((r) => (release = r)))
    const done = h.session.start()
    await vi.waitFor(() => expect(h.exchangeCode).toHaveBeenCalledTimes(1))
    return { h, done, release, nonce }
  }

  it("after another tab signs out during the exchange", async () => {
    const { h, done, release, nonce } = await exchangeInFlight()
    h.fromOtherTab({ type: "logout" })
    release(tokenSet({ nonce }))
    await done
    expect(h.session.getSnapshot().phase).toBe("signed-out")
    await expect(h.session.getToken()).rejects.toBeInstanceOf(SessionEndedError)
  })

  it("after a tenant switch during the exchange", async () => {
    const { h, done, release, nonce } = await exchangeInFlight()
    const switching = h.session.switchTenant("globex")
    release(tokenSet({ nonce }))
    await Promise.all([done, switching])
    expect(h.session.getSnapshot().phase).toBe("redirecting")
    await expect(h.session.getToken()).rejects.toBeInstanceOf(SessionEndedError)
  })

  it("still signs in when nothing cleared the session meanwhile", async () => {
    const { h, done, release, nonce } = await exchangeInFlight()
    release(tokenSet({ nonce }))
    await done
    expect(h.session.getSnapshot().phase).toBe("authenticated")
    expect(await h.session.getToken()).toMatch(/^access-/)
  })
})
