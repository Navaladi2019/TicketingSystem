// @ts-check
// The sample host's sign-in helper (TICK-838; ADR-007 D1 as amended by ADR-007-A1 D1-A1.3..A1.6).
//
// A browser host app signs its user in with the authorization-code flow and PKCE (S256) as the
// registered public client (here kit-host). The tenant is named by the pair the platform hands
// out for this host app and tenant, the GET /api/v1/embedding-clients/{client_id} response
// object: { organization_alias, idp_hint }. Every authorization request carries
//   scope=openid organization:<organization_alias>   and   kc_idp_hint=<idp_hint>
// Both members are required: there is no bare "organization" scope and no call without the hint
// (D1-A1.6). Without the hint the user sees Keycloak's username form; with an alias the user
// cannot use and no hint, the user is stranded there (RR-A1-1).
//
// Tokens stay in memory (the caller keeps the Session); only the PKCE verifier and state cross
// the redirect, in sessionStorage, and are removed when the code is redeemed.

/**
 * The pair, exactly as GET /api/v1/embedding-clients/{client_id} returns it (other members are ignored).
 * @typedef {{ organization_alias: string, idp_hint: string }} HostPair
 */

/**
 * @typedef {object} OidcConfig
 * @property {string} issuer        e.g. http://localhost:18081/realms/nava
 * @property {string} client_id     the registered host app, e.g. kit-host
 * @property {string} redirect_uri  a redirect URI registered for it, e.g. http://localhost:5174/
 */

/**
 * @typedef {object} Session
 * @property {string} access_token
 * @property {string} refresh_token
 * @property {number} expires_at    epoch ms after which the access token is not used
 * @property {string} [id_token]
 */

const PENDING = "nava-host-pkce";

/**
 * Refuses anything but a complete pair: both members non-empty strings without whitespace.
 * @param {HostPair} pair
 * @returns {HostPair}
 */
export function requirePair(pair) {
  const ok = (/** @type {unknown} */ v) => typeof v === "string" && v !== "" && !/\s/.test(v);
  if (!pair || !ok(pair.organization_alias) || !ok(pair.idp_hint)) {
    throw new TypeError("sign-in needs the embedding-client pair: organization_alias and idp_hint, both from GET /api/v1/embedding-clients/{client_id}");
  }
  return { organization_alias: pair.organization_alias, idp_hint: pair.idp_hint };
}

/** @param {Uint8Array} bytes */
function base64url(bytes) {
  let s = "";
  for (const b of bytes) s += String.fromCharCode(b);
  return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

/** @param {number} n */
function randomString(n) {
  return base64url(crypto.getRandomValues(new Uint8Array(n)));
}

/** @param {string} verifier */
export async function challengeFor(verifier) {
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(verifier));
  return base64url(new Uint8Array(digest));
}

/**
 * The authorization URL. Pure: the caller supplies the challenge and state.
 * @param {OidcConfig} cfg
 * @param {HostPair} pair
 * @param {{ challenge: string, state: string }} pkce
 */
export function authorizeUrl(cfg, pair, pkce) {
  const p = requirePair(pair);
  const u = new URL(`${cfg.issuer}/protocol/openid-connect/auth`);
  u.search = new URLSearchParams({
    client_id: cfg.client_id,
    redirect_uri: cfg.redirect_uri,
    response_type: "code",
    scope: `openid organization:${p.organization_alias}`,
    kc_idp_hint: p.idp_hint,
    code_challenge: pkce.challenge,
    code_challenge_method: "S256",
    state: pkce.state,
  }).toString();
  return u.toString();
}

/**
 * Starts the sign-in: keeps the verifier and state for the redirect back, then leaves the page.
 * @param {OidcConfig} cfg
 * @param {HostPair} pair
 * @param {string} [tenant]  the host's own label for the tenant, returned by completeSignIn
 */
export async function beginSignIn(cfg, pair, tenant = "") {
  const verifier = randomString(32);
  const state = randomString(16);
  const url = authorizeUrl(cfg, pair, { challenge: await challengeFor(verifier), state });
  sessionStorage.setItem(PENDING, JSON.stringify({ verifier, state, tenant }));
  location.assign(url);
}

/**
 * @param {OidcConfig} cfg
 * @param {Record<string, string>} form
 * @returns {Promise<Session>}
 */
async function tokenRequest(cfg, form) {
  const r = await fetch(`${cfg.issuer}/protocol/openid-connect/token`, {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({ client_id: cfg.client_id, ...form }),
  });
  if (!r.ok) throw new Error(`token endpoint answered HTTP ${r.status}`);
  const t = await r.json();
  if (typeof t.access_token !== "string" || typeof t.expires_in !== "number") throw new Error("token endpoint answered without access_token or expires_in");
  return { access_token: t.access_token, refresh_token: t.refresh_token ?? "", expires_at: Date.now() + t.expires_in * 1000, id_token: t.id_token };
}

/**
 * Finishes the sign-in on the redirect back: redeems ?code= with the kept verifier, after
 * checking state, and removes code and state from the address bar. Null when this page load is
 * not a redirect back.
 * @param {OidcConfig} cfg
 * @returns {Promise<{ session: Session, tenant: string } | null>}
 */
export async function completeSignIn(cfg) {
  const q = new URLSearchParams(location.search);
  const code = q.get("code");
  const raw = sessionStorage.getItem(PENDING);
  if (!code && !q.get("error")) return null;
  sessionStorage.removeItem(PENDING);
  // A reload of a used callback URL has no pending sign-in: drop the stale code and show the picker.
  if (!raw && code && !q.get("error")) {
    await cleanCallbackUrl();
    return null;
  }
  try {
    if (q.get("error")) throw new Error(`sign-in failed: ${q.get("error")} ${q.get("error_description") ?? ""}`.trim());
    if (!raw) throw new Error("sign-in failed: no sign-in was started from this tab");
    const pending = JSON.parse(raw);
    if (q.get("state") !== pending.state) throw new Error("sign-in failed: state does not match");
    const session = await tokenRequest(cfg, { grant_type: "authorization_code", code: /** @type {string} */ (code), code_verifier: pending.verifier, redirect_uri: cfg.redirect_uri });
    return { session, tenant: pending.tenant };
  } finally {
    // Before the caller reports "signed in": a fragment link clicked right after must not find ?code= in the history entry.
    await cleanCallbackUrl();
  }
}

/** Removes ?code=/?state= from the address once the document has finished loading (Firefox reloads the old URL otherwise). */
async function cleanCallbackUrl() {
  if (document.readyState !== "complete") await new Promise((r) => window.addEventListener("load", r, { once: true }));
  history.replaceState(null, "", location.pathname + location.hash);
}

/**
 * A new access token from the refresh token. Keycloak keeps the organization scope of the sign-in.
 * @param {OidcConfig} cfg
 * @param {Session} session
 * @returns {Promise<Session>}
 */
export function refreshSession(cfg, session) {
  if (!session.refresh_token) return Promise.reject(new Error("no refresh token: sign in again"));
  return tokenRequest(cfg, { grant_type: "refresh_token", refresh_token: session.refresh_token });
}

/** How long before expires_at a token is renewed instead of handed out. */
export const RENEW_MARGIN_MS = 2000;

/**
 * The getToken a host gives <nava-records>: the current access token, renewed first when it is
 * about to expire. Concurrent calls share one refresh.
 * @param {OidcConfig} cfg
 * @param {() => Session} current
 * @param {(s: Session) => void} replace
 * @param {(event: "token" | "refresh") => void} [count]
 * @returns {() => Promise<string>}
 */
export function tokenSource(cfg, current, replace, count = () => {}) {
  /** @type {Promise<Session> | null} */
  let renewing = null;
  return async () => {
    count("token");
    const s = current();
    if (Date.now() < s.expires_at - RENEW_MARGIN_MS) return s.access_token;
    if (!renewing) {
      count("refresh");
      renewing = refreshSession(cfg, s).then(
        (n) => { replace(n); renewing = null; return n; },
        (e) => { renewing = null; throw e; },
      );
    }
    return (await renewing).access_token;
  };
}
