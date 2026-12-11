// @ts-check
// The S51 sample site's sign-in (TICK-1409). Authorization code with PKCE (S256) as the registered host app s51-host,
// tokens in memory, renewed with the refresh token. It reuses the S26 host's helper (examples/host-app/pkce.js, served
// as /pkce.js) for the challenge, the redirect back and token renewal.
//
// Only the authorization request differs. The kit signs in to the seeded tenant acme (tenant A, Keycloak organization
// "tenant-a"), whose users are local to realm nava: there is no upstream login realm on the normal stack, so there is no
// kc_idp_hint to send (ADR-007-A1 RR-A1-6: the seeded tenants do not have the D1-A1.3 names). The request names the
// organization, `scope=openid organization:tenant-a`, and Keycloak shows its username form, then the password form
// (ADR-007-A1 D1-A1.5). After that one sign-in, every other page of the site is signed in by the Keycloak session
// without a prompt.
import { challengeFor, completeSignIn, tokenSource } from "/pkce.js";

/**
 * /config.json, written by tools/setup.mjs.
 * @typedef {object} SiteConfig
 * @property {string} platform_url        the API origin, also each element's base-url
 * @property {string} issuer
 * @property {string} client_id
 * @property {string} organization_alias  the seeded tenant's Keycloak organization
 * @property {string} entity
 * @property {string} user                the requester to sign in as (shown on the page)
 * @property {{ open: string, resolved: string }} records
 */

// The key pkce.js's completeSignIn reads the verifier and state from (examples/host-app/pkce.js, PENDING).
const PENDING = "nava-host-pkce";
// Where to come back to: the redirect URI is the page without its query, so ?id= is kept here across the sign-in.
const RETURN = "s51-return";

/** @param {number} n */
function randomString(n) {
  let s = "";
  for (const b of crypto.getRandomValues(new Uint8Array(n))) s += String.fromCharCode(b);
  return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

/**
 * The authorization URL. Pure: the caller supplies the challenge and state.
 * @param {SiteConfig} cfg
 * @param {string} redirectUri
 * @param {{ challenge: string, state: string }} pkce
 */
export function authorizeUrl(cfg, redirectUri, pkce) {
  if (typeof cfg.organization_alias !== "string" || !/^[a-z0-9-]+$/.test(cfg.organization_alias)) throw new TypeError("organization_alias is required");
  const u = new URL(`${cfg.issuer}/protocol/openid-connect/auth`);
  u.search = new URLSearchParams({
    client_id: cfg.client_id,
    redirect_uri: redirectUri,
    response_type: "code",
    scope: `openid organization:${cfg.organization_alias}`,
    code_challenge: pkce.challenge,
    code_challenge_method: "S256",
    state: pkce.state,
  }).toString();
  return u.toString();
}

/**
 * Signs this page in: finishes a sign-in in progress, or starts one (the Keycloak session makes it silent after the first).
 * Resolves with the page's getToken and the signed-in user's email; never resolves while the page is being redirected.
 * @param {SiteConfig} cfg
 * @returns {Promise<{ getToken: () => Promise<string>, email: string }>}
 */
export async function signIn(cfg) {
  const redirectUri = location.origin + location.pathname;
  const oidc = { issuer: cfg.issuer, client_id: cfg.client_id, redirect_uri: redirectUri };
  const done = await completeSignIn(oidc);
  if (!done) {
    const verifier = randomString(32);
    const state = randomString(16);
    const url = authorizeUrl(cfg, redirectUri, { challenge: await challengeFor(verifier), state });
    sessionStorage.setItem(PENDING, JSON.stringify({ verifier, state, tenant: "acme" }));
    sessionStorage.setItem(RETURN, location.search + location.hash);
    location.assign(url);
    return new Promise(() => {});
  }
  const back = sessionStorage.getItem(RETURN);
  sessionStorage.removeItem(RETURN);
  if (back) history.replaceState(null, "", location.pathname + back);
  let session = done.session;
  const getToken = tokenSource(oidc, () => session, (s) => { session = s; });
  return { getToken, email: emailOf(session) };
}

/**
 * The signed-in user's email: the id token's `email`, else the access token's, else `preferred_username` (the realm's username is the email).
 * The access token alone carries none, which left the header reading "\u00b7 acme".
 * @param {{ access_token: string, id_token?: string }} session
 */
export function emailOf(session) {
  for (const jwt of [session.id_token, session.access_token]) {
    const c = jwt ? claims(jwt) : {};
    if (typeof c.email === "string" && c.email) return c.email;
  }
  const name = session.id_token ? claims(session.id_token).preferred_username : claims(session.access_token).preferred_username;
  return typeof name === "string" ? name : "";
}

/** @param {string} jwt */
function claims(jwt) {
  try {
    return JSON.parse(atob(jwt.split(".")[1].replace(/-/g, "+").replace(/_/g, "/")));
  } catch {
    return {};
  }
}
