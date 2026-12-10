// The sample host's PKCE helper (TICK-838; ADR-007-A1 D1-A1.6): every authorization request
// carries scope=openid organization:<alias> and kc_idp_hint=<hint>, and nothing else is possible.
// Run: node --test examples/host-app/test/pkce.test.mjs (the widget's npm test runs it).
import { test } from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { authorizeUrl, challengeFor, requirePair, tokenSource } from "../pkce.js";

const cfg = { issuer: "http://localhost:18081/realms/nava", client_id: "kit-host", redirect_uri: "http://localhost:5174/" };
// A D13 answer: the helper uses its two pair members and ignores the rest.
const d13 = { client_id: "kit-host", state: "enabled", allowed_origins: ["http://localhost:5174"], version: 1, organization_alias: "t-1f0c", idp_hint: "idp-1f0c" };

test("the authorization URL carries the pair, PKCE S256 and the registered client", () => {
  const u = new URL(authorizeUrl(cfg, d13, { challenge: "c", state: "s" }));
  assert.equal(u.origin + u.pathname, "http://localhost:18081/realms/nava/protocol/openid-connect/auth");
  const q = Object.fromEntries(u.searchParams);
  assert.deepEqual(q, {
    client_id: "kit-host", redirect_uri: "http://localhost:5174/", response_type: "code",
    scope: "openid organization:t-1f0c", kc_idp_hint: "idp-1f0c",
    code_challenge: "c", code_challenge_method: "S256", state: "s",
  });
});

test("no pair, half a pair or a blank member: refused, never a bare organization scope or a missing hint", () => {
  for (const bad of [undefined, null, {}, { organization_alias: "t-1" }, { idp_hint: "idp-1" }, { organization_alias: "", idp_hint: "idp-1" }, { organization_alias: "t-1", idp_hint: "" }, { organization_alias: "t 1", idp_hint: "idp-1" }, { organization_alias: 1, idp_hint: "idp-1" }]) {
    assert.throws(() => authorizeUrl(cfg, /** @type {any} */ (bad), { challenge: "c", state: "s" }), TypeError, JSON.stringify(bad));
  }
  assert.deepEqual(requirePair(d13), { organization_alias: "t-1f0c", idp_hint: "idp-1f0c" });
});

test("challengeFor is BASE64URL(SHA-256(verifier)) without padding (RFC 7636 S256)", async () => {
  for (const v of ["dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWjzbIlQ", "a".repeat(43), "~._-0123456789"]) {
    assert.equal(await challengeFor(v), createHash("sha256").update(v).digest("base64url"), v);
  }
});

test("tokenSource hands out the current token, renews one about to expire once for concurrent calls", async () => {
  let session = { access_token: "a1", refresh_token: "r1", expires_at: Date.now() + 60_000 };
  const counts = { token: 0, refresh: 0 };
  const calls = [];
  const realFetch = globalThis.fetch;
  globalThis.fetch = async (url, init) => {
    calls.push({ url, body: String(init.body) });
    return new Response(JSON.stringify({ access_token: "a2", refresh_token: "r2", expires_in: 300 }), { status: 200 });
  };
  try {
    const get = tokenSource(cfg, () => session, (s) => { session = s; }, (e) => counts[e]++);
    assert.equal(await get(), "a1");
    session = { ...session, expires_at: Date.now() + 1000 }; // inside the renew margin
    assert.deepEqual(await Promise.all([get(), get()]), ["a2", "a2"]);
    assert.equal(calls.length, 1);
    assert.equal(calls[0].url, "http://localhost:18081/realms/nava/protocol/openid-connect/token");
    assert.match(calls[0].body, /grant_type=refresh_token/);
    assert.match(calls[0].body, /refresh_token=r1/);
    assert.equal(session.access_token, "a2");
    assert.deepEqual(counts, { token: 3, refresh: 1 });
  } finally {
    globalThis.fetch = realFetch;
  }
});

/** Runs fn with fake browser globals; returns what the page did. */
async function withPage({ search, hash = "", path = "/", store = {} }, fn) {
  const saved = { location: globalThis.location, history: globalThis.history, sessionStorage: globalThis.sessionStorage };
  const replaced = [];
  const history = [];
  Object.assign(globalThis, {
    location: { search, pathname: path, hash, href: `http://localhost:5174${path}${search}${hash}`, replace: (u) => replaced.push(u) },
    history: { replaceState: (_s, _t, u) => history.push(u) },
    sessionStorage: { getItem: (k) => store[k] ?? null, setItem: (k, v) => { store[k] = v; }, removeItem: (k) => { delete store[k]; } },
  });
  try {
    return await fn({ replaced, history, store });
  } finally {
    for (const [k, v] of Object.entries(saved)) Object.defineProperty(globalThis, k, { value: v, configurable: true, writable: true });
  }
}
const never = (p) => Promise.race([p.then(() => "settled"), new Promise((r) => setTimeout(() => r("pending"), 20))]);
const pending = JSON.stringify({ verifier: "v", state: "xyz", tenant: "t1" });

test("completeSignIn: a used callback URL (no pending sign-in) is replaced by the clean address, no error", async () => {
  const { completeSignIn } = await import("../pkce.js");
  await withPage({ search: "?code=abc&state=xyz", hash: "#view=create" }, async ({ replaced, history, store }) => {
    assert.equal(await never(completeSignIn({})), "pending");
    assert.deepEqual(replaced, ["http://localhost:5174/#view=create"]);
    assert.deepEqual(history, []);
    assert.deepEqual(store, {});
  });
});

test("completeSignIn: the redirect back keeps the callback, navigates to the clean address, and the next load redeems the code", async () => {
  const { completeSignIn } = await import("../pkce.js");
  const store = { "nava-host-pkce": pending };
  await withPage({ search: "?code=abc&state=xyz", store }, async ({ replaced }) => {
    assert.equal(await never(completeSignIn({})), "pending");
    assert.deepEqual(replaced, ["http://localhost:5174/"]);
    assert.equal(store["nava-host-pkce"], undefined);
    assert.equal(JSON.parse(store["nava-host-callback"]).code, "abc");
  });
  const realFetch = globalThis.fetch;
  let body;
  globalThis.fetch = async (_u, init) => { body = Object.fromEntries(init.body); return { ok: true, json: async () => ({ access_token: "a", expires_in: 60 }) }; };
  try {
    await withPage({ search: "", store }, async ({ replaced }) => {
      const done = await completeSignIn(cfg);
      assert.equal(done.session.access_token, "a");
      assert.equal(done.tenant, "t1");
      assert.deepEqual(body, { client_id: "kit-host", grant_type: "authorization_code", code: "abc", code_verifier: "v", redirect_uri: "http://localhost:5174/" });
      assert.deepEqual(replaced, []);
      assert.equal(store["nava-host-callback"], undefined);
    });
  } finally {
    globalThis.fetch = realFetch;
  }
});

test("completeSignIn: a state that does not match is refused after the navigation", async () => {
  const { completeSignIn } = await import("../pkce.js");
  const store = { "nava-host-callback": JSON.stringify({ code: "abc", state: "other", pending }) };
  await withPage({ search: "", store }, async () => {
    await assert.rejects(completeSignIn(cfg), /state does not match/);
    assert.equal(store["nava-host-callback"], undefined);
  });
});

test("completeSignIn: an error= callback with no pending sign-in still reports the error", async () => {
  const { completeSignIn } = await import("../pkce.js");
  const store = {};
  await withPage({ search: "?error=access_denied", store }, async ({ replaced }) => {
    assert.equal(await never(completeSignIn({})), "pending");
    assert.deepEqual(replaced, ["http://localhost:5174/"]);
  });
  await withPage({ search: "", store }, async () => {
    await assert.rejects(completeSignIn({}), /sign-in failed: access_denied/);
  });
});

test("completeSignIn: an ordinary page load is not part of a sign-in", async () => {
  const { completeSignIn } = await import("../pkce.js");
  await withPage({ search: "" }, async () => assert.equal(await completeSignIn({}), null));
});

test("completeSignIn: a path starting with // never leaves the host's origin, with code or with error", async () => {
  const { completeSignIn } = await import("../pkce.js");
  for (const search of ["?code=x", "?error=x"]) {
    await withPage({ search, path: "//evil.example/", hash: "#view=list" }, async ({ replaced }) => {
      assert.equal(await never(completeSignIn({})), "pending");
      assert.equal(replaced.length, 1);
      assert.equal(new URL(replaced[0], "http://localhost:5174").origin, "http://localhost:5174");
      assert.equal(replaced[0], "http://localhost:5174//evil.example/#view=list");
    });
  }
});
