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
//
// Pages: /?view=list|record|create&entity=<key>[&record-id=<id>] and /canary.html (an inline style
// attribute: the detector's own control, it must report a violation).
// Test hooks, never used by the widget: /__token (the token the page's getToken returns),
// /__requests (the stub's request log), /__reset (clears the stub's records and log).

import { createServer, request as httpRequest } from "node:http";
import { readFileSync, readdirSync } from "node:fs";
import { randomUUID } from "node:crypto";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

export const CSP = "script-src 'self'; style-src 'self'";

const here = dirname(fileURLToPath(import.meta.url));
const pageDir = join(here, "page");
const cdnDir = join(here, "..", "dist", "cdn");
const PORT = Number(process.env.PORT || 4178);
const UPSTREAM = process.env.UPSTREAM || "";
export const STUB_TOKEN = "stub-token";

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
const stub = { records: [], keys: new Map(), log: [] };
function seedStub() {
  stub.records = [1, 2].map((n) => record({ applicant: n === 1 ? "Ada" : "Grace", amount: 100 * n, purpose: "home" }));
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

async function stubApi(req, res, url) {
  const body = await readBody(req);
  stub.log.push({ method: req.method, path: url.pathname, authorization: req.headers.authorization ?? null, idempotencyKey: req.headers["idempotency-key"] ?? null });
  if (req.headers.authorization !== `Bearer ${STUB_TOKEN}`) return problem(res, 401, "unauthenticated", "no or wrong bearer token");
  const parts = url.pathname.split("/").filter(Boolean); // api v1 <kind> <key> [id]
  const [, , kind, key, id] = parts;
  if (kind === "entity-types" && req.method === "GET" && key && !id) {
    return json(res, 200, { key, version: 1, name: "Loan application", schema: SCHEMA, published_at: "2026-01-01T00:00:00Z" });
  }
  if (kind === "records" && key) {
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
      client_id: "nava-web",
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

server.listen(PORT, "127.0.0.1", () => console.log(`widget e2e server on http://127.0.0.1:${PORT} (${UPSTREAM ? `proxy to ${UPSTREAM}` : "stub API"})`));
