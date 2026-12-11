// The widget's Playwright host page and dev proxy (TICK-836, PLAN-008 P8-31, D-8-14; RFC-017 CI-E9, CI-E8).
//
// One origin serves the test page, the CDN bundle and /api/, so the page runs same-origin with
// the API. Every response carries the strict host CSP of CI-E9:
//   Content-Security-Policy: script-src 'self'; style-src 'self'
// The page loads only same-origin script files (no inline script), so any inline script or
// style the widget adds is a violation.
//
//   UPSTREAM unset   /api/ is a stub API in this file (the widget job: no stack).
//   UPSTREAM=<url>   /api/ is proxied to nava-core at <url> (the widget_e2e stack case, CI-E8),
//                    and /__token returns a password-grant token from KEYCLOAK_URL for the
//                    dev-only seeded user WIDGET_USER / WIDGET_PASSWORD.
//   PORT             listen port (default 4178).
//   CORS_ORIGIN=<o>  platform mode for the cross-origin run (TICK-838, CI-E9): this server is the
//                    platform on its own origin and <o> is the sample host's (examples/host-app/).
//                    /api/ answers CORS for <o> as nava-core does (S23: preflight, echo, Vary,
//                    403 origin_not_allowed for another origin), /embed/v1/ serves the CDN bundle
//                    and its sha384 manifest, and /realms/nava/protocol/openid-connect/ is a stub
//                    OIDC provider that refuses an authorization request without the pair
//                    (scope organization:<alias> and kc_idp_hint, ADR-007-A1). Its tokens are
//                    opaque, expire after TOKEN_TTL seconds (default 300), and a token for tenant
//                    B's alias gets 403 client_not_enabled, as a tenant that never enabled the
//                    host app does. Hooks: /__oidc (the authorization requests seen).
//
// Pages: /?view=list|record|create&entity=<key>[&record-id=<id>] and /canary.html (an inline style
// attribute: the detector's own control, it must report a violation).
// Test hooks, never used by the widget: /__token (the token the page's getToken returns),
// /__requests (the stub's request log), /__reset (clears the stub's records and log).

import { createServer, request as httpRequest } from "node:http";
import { readFileSync, readdirSync } from "node:fs";
import { randomUUID, createHash } from "node:crypto";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

export const CSP = "script-src 'self'; style-src 'self'";

const here = dirname(fileURLToPath(import.meta.url));
const pageDir = join(here, "page");
const cdnDir = join(here, "..", "dist", "cdn");
const PORT = Number(process.env.PORT || 4178);
const UPSTREAM = process.env.UPSTREAM || "";
export const STUB_TOKEN = "stub-token";
const ME_ID = "11111111-1111-4111-8111-111111111111";
const CORS_ORIGIN = process.env.CORS_ORIGIN || "";
const TOKEN_TTL = Number(process.env.TOKEN_TTL || 300);

function cdnV2Bundle() {
  const dir = join(here, "..", "dist", "cdn-v2");
  const files = readdirSync(dir).filter((f) => f.endsWith(".js"));
  if (files.length !== 1) throw new Error(`dist/cdn-v2 holds ${files.length} .js files, want 1: run npm run build first`);
  return readFileSync(join(dir, files[0]));
}

/** A spike S1 host page: the same strict CSP, the v2 module, and one framework bundle (e2e/hosts/). */
function hostPage(fw) {
  return `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>S1 ${fw}</title><script src="/csp-watch.js"></script><script type="module" src="/nava-widget.js"></script></head><body><div id="app"></div>${fw === "angular" ? "<app-root></app-root>" : ""}<script type="module" src="/hosts/dist/${fw}.js"></script></body></html>`;
}

function cdnBundle() {
  const files = readdirSync(cdnDir).filter((f) => f.endsWith(".js"));
  if (files.length !== 1) throw new Error(`dist/cdn holds ${files.length} .js files, want 1: run npm run build first`);
  return readFileSync(join(cdnDir, files[0]));
}

const escapeAttr = (s) => String(s).replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;");

function page(origin, q) {
  const attrs = [`base-url="${escapeAttr(origin)}"`, `entity="${escapeAttr(q.get("entity") || "loan_application")}"`];
  if (q.get("view")) attrs.push(`view="${escapeAttr(q.get("view"))}"`);
  if (q.get("record-id")) attrs.push(`record-id="${escapeAttr(q.get("record-id"))}"`);
  return readFileSync(join(pageDir, "index.html"), "utf8").replace("<!--ATTRS-->", attrs.join(" "));
}

function send(res, status, type, body, extra = {}) {
  res.writeHead(status, { "Content-Type": type, "Content-Security-Policy": CSP, "Cache-Control": "no-store", ...extra });
  res.end(body);
}
const json = (res, status, body, extra) => send(res, status, "application/json", JSON.stringify(body), extra);
const problem = (res, status, code, detail) =>
  send(res, status, "application/problem+json", JSON.stringify({ type: "about:blank", status, code, title: code, detail }));

// ---- The stub API (UPSTREAM unset): the shapes of api/openapi.yaml, just enough for the three views.

const SCHEMA = {
  type: "object",
  required: ["applicant", "amount"],
  properties: {
    applicant: { type: "string", title: "Applicant", "x-nava-filterable": true },
    amount: { type: "number", title: "Amount" },
    purpose: { type: "string", title: "Purpose", enum: ["home", "car", "other"], default: "home" },
    notes: { type: "string", title: "Notes", "x-nava-widget": "textarea" },
  },
};
const stub = { records: [], keys: new Map(), log: [], comments: [], transitioned: new Map() };
/** The first seeded record has a fixed id, so the sample hosts can point <nava-request> at it. */
export const FIRST_ID = "00000000-0000-4000-8000-000000000001";
function seedStub() {
  stub.records = [1, 2].map((n) => record({ applicant: n === 1 ? "Ada" : "Grace", amount: 100 * n, purpose: "home" }));
  stub.records[0].id = FIRST_ID;
  stub.records[0].state = "resolved";
  stub.comments = [];
  stub.transitioned = new Map();
  stub.keys = new Map();
  stub.log = [];
}
function record(data) {
  const n = stub.records.length + 1;
  const now = new Date().toISOString();
  return { id: randomUUID(), number: `LA-${String(n).padStart(4, "0")}`, version: 1, schema_version: 1, state: "new", data, created_at: now, updated_at: now };
}
seedStub();

function readBody(req) {
  return new Promise((resolve, reject) => {
    const chunks = [];
    req.on("data", (c) => chunks.push(c));
    req.on("end", () => resolve(Buffer.concat(chunks)));
    req.on("error", reject);
  });
}

// GET/POST .../comments, GET .../history, GET/POST .../transitions: the shapes of api/openapi.yaml, for <nava-request>.
function recordSub(req, res, body, id, sub) {
  const r = stub.records.find((x) => x.id === id);
  if (!r) return problem(res, 404, "not_found", "no such record");
  if (sub === "comments" && req.method === "GET") return json(res, 200, { items: stub.comments.filter((c) => c.record_id === id) });
  if (sub === "comments" && req.method === "POST") {
    const k = req.headers["idempotency-key"];
    if (!k) return problem(res, 400, "idempotency_key_required", "Idempotency-Key is required");
    const seen = stub.keys.get(k);
    if (seen) return json(res, 201, seen, { "Idempotent-Replayed": "true" });
    const b = JSON.parse(body.toString("utf8") || "{}");
    const c = { id: randomUUID(), record_id: id, visibility: b.visibility, body: b.body, author_id: ME_ID, created_at: new Date().toISOString() };
    stub.comments.push(c);
    stub.keys.set(k, c);
    return json(res, 201, c);
  }
  if (sub === "history" && req.method === "GET") {
    // The real shape: `changed` holds JSON pointers and `after` the record body (api/paths/records.yaml).
    return json(res, 200, { items: [{ at: "2026-01-02T00:00:00Z", source: "api", action: "update", changed: ["/data/purpose"], before: { data: { purpose: "car" } }, after: { data: { purpose: "home" } } }] });
  }
  if (sub === "transitions" && req.method === "GET") {
    return json(res, 200, r.state === "resolved" ? [{ to: "in_progress", label: "Reopen" }] : [{ to: "resolved", label: "Mark resolved" }]);
  }
  if (sub === "transitions" && req.method === "POST") {
    const k = req.headers["idempotency-key"];
    if (!k) return problem(res, 400, "idempotency_key_required", "Idempotency-Key is required");
    const seen = stub.transitioned.get(k);
    if (seen) return json(res, 200, seen);
    r.state = JSON.parse(body.toString("utf8") || "{}").to;
    r.version += 1;
    const done = { record_id: id, state: r.state, version: r.version };
    stub.transitioned.set(k, done);
    return json(res, 200, done, { ETag: `W/"${r.version}"` });
  }
  return problem(res, 404, "not_found", "not found");
}

async function stubApi(req, res, url) {
  const body = await readBody(req);
  stub.log.push({ method: req.method, path: url.pathname, query: url.search, authorization: req.headers.authorization ?? null, idempotencyKey: req.headers["idempotency-key"] ?? null, origin: req.headers.origin ?? null });
  const denied = CORS_ORIGIN ? platformAuth(req) : req.headers.authorization === `Bearer ${STUB_TOKEN}` ? null : [401, "unauthenticated", "no or wrong bearer token"];
  if (denied) return problem(res, ...denied);
  const parts = url.pathname.split("/").filter(Boolean); // api v1 <kind> <key> [id]
  const [, , kind, key, id] = parts;
  // v2 (TICK-1408): GET /me, and a key that is not this tenant's answers the one 404.
  if (kind === "me" && req.method === "GET") return json(res, 200, { user_id: ME_ID, tenant_id: randomUUID(), groups: [], display_name: null, tenant_display_name: null });
  if (key === "other-tenant") return problem(res, 404, "not_found", "not found");
  if (kind === "entity-types" && req.method === "GET" && key && !id) {
    return json(res, 200, { key, version: 1, name: "Loan application", schema: SCHEMA, published_at: "2026-01-01T00:00:00Z" });
  }
  if (kind === "records" && key) {
    const sub = parts[5];
    if (id && sub) return recordSub(req, res, body, id, sub);
    if (req.method === "GET" && !id) return json(res, 200, { items: stub.records, next_cursor: null, total: stub.records.length, total_state: "exact" });
    if (req.method === "GET" && id) {
      const r = stub.records.find((x) => x.id === id);
      return r ? json(res, 200, r, { ETag: `W/"${r.version}"` }) : problem(res, 404, "not_found", "no such record");
    }
    if (req.method === "POST" && !id) {
      const k = req.headers["idempotency-key"];
      if (!k) return problem(res, 400, "idempotency_key_required", "Idempotency-Key is required");
      // I7: the same key replays the first response; nothing new is written.
      const seen = stub.keys.get(k);
      if (seen) return json(res, 201, seen, { "Idempotent-Replayed": "true" });
      const data = JSON.parse(body.toString("utf8") || "{}").data ?? {};
      // The API's contract: record field errors sit under /data (api/paths/records.yaml).
      const errors = [];
      if (typeof data.applicant !== "string" || data.applicant.length < 2) errors.push({ pointer: "/data/applicant", rule: "minLength" });
      if (!(Number(data.amount) >= 1)) errors.push({ pointer: "/data/amount", rule: "minimum" });
      if (errors.length > 0) {
        return send(res, 422, "application/problem+json", JSON.stringify({ type: "about:blank", status: 422, code: "record_invalid", title: "record_invalid", detail: "The record is not accepted. See errors for the failing fields.", errors }));
      }
      const r = record(data);
      stub.records.push(r);
      stub.keys.set(k, r);
      return json(res, 201, r);
    }
  }
  return problem(res, 404, "not_found", `stub: no route for ${req.method} ${url.pathname}`);
}

// ---- Platform mode (CORS_ORIGIN set, TICK-838): CORS, the bundle, and a stub OIDC provider.

// The two kit tenants' pairs, as GET /api/v1/embedding-clients/kit-host would return them.
// e2e/cross-origin/host-config.json holds the same values.
export const PAIRS = {
  a: { organization_alias: "t-kit-a", idp_hint: "idp-kit-a" },
  b: { organization_alias: "t-kit-b", idp_hint: "idp-kit-b" },
};
const oidc = { codes: new Map(), tokens: new Map(), log: [] };

function platformAuth(req) {
  const m = /^Bearer (.+)$/.exec(req.headers.authorization || "");
  const t = m && oidc.tokens.get(m[1]);
  if (!t) return [401, "unauthenticated", "no or unknown bearer token"];
  if (Date.now() >= t.expiresAt) return [401, "unauthenticated", "the access token has expired"];
  if (t.alias !== PAIRS.a.organization_alias) return [403, "client_not_enabled", "this host app is not enabled for your tenant"];
  return null;
}

const ALLOW_HEADERS = "Authorization, Content-Type, Idempotency-Key, If-Match, Nava-SDK";

// As nava-core answers a browser host app (S23 criterion 2): the allowed origin echoed with
// Vary: Origin on every answer, a preflight with the ADR's methods and headers, never credentials.
// Returns true when it answered the request itself.
function cors(req, res, url) {
  const origin = req.headers.origin;
  if (!origin) return false;
  res.setHeader("Access-Control-Allow-Origin", origin);
  res.setHeader("Vary", "Origin");
  res.setHeader("Access-Control-Expose-Headers", "ETag, Idempotent-Replayed, Retry-After, X-Request-Id");
  if (origin !== CORS_ORIGIN) {
    problem(res, 403, "origin_not_allowed", `origin ${origin} is not allowed for this host app`);
    return true;
  }
  if (req.method === "OPTIONS") {
    res.writeHead(204, {
      "Access-Control-Allow-Methods": "GET, POST, PUT, PATCH, DELETE",
      "Access-Control-Allow-Headers": ALLOW_HEADERS,
      "Access-Control-Max-Age": "7200",
    });
    res.end();
    return true;
  }
  void url;
  return false;
}

function cdnFile() {
  const files = readdirSync(cdnDir).filter((f) => f.endsWith(".js"));
  if (files.length !== 1) throw new Error(`dist/cdn holds ${files.length} .js files, want 1: run npm run build first`);
  const body = readFileSync(join(cdnDir, files[0]));
  const version = /^nava-records\.(.+)\.js$/.exec(files[0])?.[1] ?? "unknown";
  return { file: files[0], version, body, integrity: "sha384-" + createHash("sha384").update(body).digest("base64") };
}

// GET /embed/v1/manifest.json and /embed/v1/<file>, as internal/embedbundle serves them.
function embed(res, url) {
  const b = cdnFile();
  const name = url.pathname.slice("/embed/v1/".length);
  const headers = { "Access-Control-Allow-Origin": "*", "Cross-Origin-Resource-Policy": "cross-origin", "X-Content-Type-Options": "nosniff" };
  if (name === "manifest.json") return send(res, 200, "application/json", JSON.stringify({ versions: [{ version: b.version, file: b.file, integrity: b.integrity }] }), headers);
  if (name === b.file) return send(res, 200, "text/javascript", b.body, headers);
  return send(res, 404, "text/plain", "not found", headers);
}

const pkceChallenge = (verifier) => createHash("sha256").update(verifier).digest("base64url");

function issue(alias) {
  const access = `stub-${randomUUID()}`;
  oidc.tokens.set(access, { alias, expiresAt: Date.now() + TOKEN_TTL * 1000 });
  const refresh = `refresh-${randomUUID()}`;
  oidc.tokens.set(refresh, { alias, refresh: true, expiresAt: Infinity });
  // A readable (unsigned) id-token-shaped access token is not needed: the host reads expires_in.
  return { access_token: access, refresh_token: refresh, token_type: "Bearer", expires_in: TOKEN_TTL };
}

// The stub's authorization endpoint: refuses what Keycloak would not answer with a code for this
// host app, and what ADR-007-A1 forbids the host to send (no pair, a bare organization scope).
function authorize(res, url) {
  const q = url.searchParams;
  const entry = { client_id: q.get("client_id"), scope: q.get("scope"), kc_idp_hint: q.get("kc_idp_hint"), code_challenge_method: q.get("code_challenge_method"), redirect_uri: q.get("redirect_uri") };
  oidc.log.push(entry);
  const scope = (q.get("scope") || "").split(" ");
  const org = scope.filter((s) => s.startsWith("organization"));
  const pair = Object.values(PAIRS).find((p) => org.length === 1 && org[0] === `organization:${p.organization_alias}`);
  const why =
    q.get("response_type") !== "code" ? "response_type must be code"
    : q.get("code_challenge_method") !== "S256" || !q.get("code_challenge") ? "PKCE S256 is required"
    : !scope.includes("openid") ? "scope must include openid"
    : !pair ? `scope must name exactly one known organization:<alias>, got "${q.get("scope")}"`
    : q.get("kc_idp_hint") !== pair.idp_hint ? `kc_idp_hint must be the pair's idp_hint ${pair.idp_hint}, got "${q.get("kc_idp_hint") ?? ""}"`
    : !q.get("redirect_uri") || new URL(q.get("redirect_uri")).origin !== CORS_ORIGIN ? "redirect_uri is not registered"
    : "";
  if (why) return send(res, 400, "text/plain; charset=utf-8", `stub OIDC refused the authorization request: ${why}`);
  const code = randomUUID();
  oidc.codes.set(code, { alias: pair.organization_alias, challenge: q.get("code_challenge"), redirect: q.get("redirect_uri") });
  const back = new URL(q.get("redirect_uri"));
  back.searchParams.set("code", code);
  if (q.get("state")) back.searchParams.set("state", q.get("state"));
  res.writeHead(302, { Location: back.toString(), "Cache-Control": "no-store" });
  res.end();
}

async function token(req, res) {
  const form = new URLSearchParams((await readBody(req)).toString("utf8"));
  const bad = (d) => json(res, 400, { error: "invalid_grant", error_description: d });
  if (form.get("grant_type") === "authorization_code") {
    const c = oidc.codes.get(form.get("code") || "");
    oidc.codes.delete(form.get("code") || "");
    if (!c) return bad("unknown or used code");
    if (pkceChallenge(form.get("code_verifier") || "") !== c.challenge) return bad("PKCE verification failed");
    if (form.get("redirect_uri") !== c.redirect) return bad("redirect_uri does not match");
    return json(res, 200, issue(c.alias));
  }
  if (form.get("grant_type") === "refresh_token") {
    const t = oidc.tokens.get(form.get("refresh_token") || "");
    if (!t || !t.refresh) return bad("unknown refresh token");
    return json(res, 200, issue(t.alias));
  }
  return bad("unsupported grant_type");
}

async function platform(req, res, url) {
  if (url.pathname.startsWith("/embed/v1/")) return embed(res, url);
  const oidcPrefix = "/realms/nava/protocol/openid-connect/";
  if (url.pathname.startsWith("/api/") || url.pathname === `${oidcPrefix}token`) {
    if (cors(req, res, url)) return;
  }
  if (url.pathname === `${oidcPrefix}auth`) return authorize(res, url);
  if (url.pathname === `${oidcPrefix}token` && req.method === "POST") return token(req, res);
  if (url.pathname.startsWith("/api/")) return stubApi(req, res, url);
  if (url.pathname === "/__oidc") return json(res, 200, oidc.log);
  if (url.pathname === "/__requests") return json(res, 200, stub.log);
  if (url.pathname === "/__reset") {
    seedStub();
    oidc.log = [];
    return json(res, 200, { ok: true });
  }
  return send(res, 404, "text/plain", "not found");
}

// ---- The proxy (UPSTREAM set): /api/ to nava-core, unchanged.

function proxy(req, res, url) {
  const target = new URL(url.pathname + url.search, UPSTREAM);
  const headers = { ...req.headers, host: target.host };
  const up = httpRequest(target, { method: req.method, headers }, (r) => {
    res.writeHead(r.statusCode ?? 502, { ...r.headers, "content-security-policy": CSP });
    r.pipe(res);
  });
  up.on("error", (e) => problem(res, 502, "proxy_error", e.message));
  req.pipe(up);
}

async function upstreamToken() {
  const kc = process.env.KEYCLOAK_URL;
  if (!kc) throw new Error("UPSTREAM is set but KEYCLOAK_URL is not");
  const r = await fetch(`${kc}/realms/${process.env.NAVA_REALM || "nava"}/protocol/openid-connect/token`, {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({
      grant_type: "password",
      client_id: "nava-test",
      scope: "openid",
      username: process.env.WIDGET_USER || "alice@tenant-a.test",
      password: process.env.WIDGET_PASSWORD || "dev-only-alice",
    }),
  });
  if (r.status !== 200) throw new Error(`Keycloak answered HTTP ${r.status}`);
  return (await r.json()).access_token;
}

const server = createServer(async (req, res) => {
  try {
    const url = new URL(req.url ?? "/", "http://localhost");
    const origin = `http://${req.headers.host}`;
    if (CORS_ORIGIN) return await platform(req, res, url);
    if (url.pathname.startsWith("/api/")) return UPSTREAM ? proxy(req, res, url) : await stubApi(req, res, url);
    switch (url.pathname) {
      case "/":
        return send(res, 200, "text/html; charset=utf-8", page(origin, url.searchParams));
      case "/canary.html":
      case "/csp-watch.js":
      case "/host.js": {
        const type = url.pathname.endsWith(".js") ? "text/javascript" : "text/html; charset=utf-8";
        return send(res, 200, type, readFileSync(join(pageDir, url.pathname.slice(1))));
      }
      case "/v2.html":
      case "/v2-host.js":
      case "/v2-host.css": {
        const type = url.pathname.endsWith(".js") ? "text/javascript" : url.pathname.endsWith(".css") ? "text/css" : "text/html; charset=utf-8";
        return send(res, 200, type, readFileSync(join(pageDir, url.pathname.slice(1))));
      }
      case "/hosts/react.html":
      case "/hosts/vue.html":
      case "/hosts/svelte.html":
      case "/hosts/angular.html": {
        const fw = url.pathname.slice("/hosts/".length, -".html".length);
        return send(res, 200, "text/html; charset=utf-8", hostPage(fw));
      }
      case "/hosts/dist/react.js":
      case "/hosts/dist/vue.js":
      case "/hosts/dist/svelte.js":
      case "/hosts/dist/angular.js":
        return send(res, 200, "text/javascript", readFileSync(join(here, "hosts", url.pathname.slice("/hosts/".length))));
      case "/nava-widget.js":
        return send(res, 200, "text/javascript", cdnV2Bundle());
      case "/nava-records.js":
        return send(res, 200, "text/javascript", cdnBundle());
      case "/__token":
        return send(res, 200, "text/plain", UPSTREAM ? await upstreamToken() : STUB_TOKEN);
      case "/__requests":
        return json(res, 200, stub.log);
      case "/__reset":
        seedStub();
        return json(res, 200, { ok: true });
      default:
        return send(res, 404, "text/plain", "not found");
    }
  } catch (e) {
    if (!res.headersSent) problem(res, 500, "dev_server_error", e instanceof Error ? e.message : String(e));
  }
});

server.listen(PORT, "127.0.0.1", () => console.log(`widget e2e server on http://127.0.0.1:${PORT} (${CORS_ORIGIN ? `platform for ${CORS_ORIGIN}` : UPSTREAM ? `proxy to ${UPSTREAM}` : "stub API"})`));
