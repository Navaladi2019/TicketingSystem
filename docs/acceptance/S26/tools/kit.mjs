// S26 acceptance (TICK-838, PLAN-008 P8-33): the kit's API steps, before the browsers run.
//
//   node kit.mjs setup <kit-tenants.jsonl> <out-dir>
//
// From the two lines scripts/acceptance/embedding-tenants.sh printed (Kit A first), on a fresh
// stack started with NAVA_ENV=dev (tools/compose.dev-origins.yaml):
//   1. the operator registers kit-host for the sample host: redirect http://localhost:5174/, web
//      origin http://localhost:5174 (POST /api/v1/operator/embedding-clients);
//   2. Kit A's admin publishes loan_application (one SHOW/HIDE rule, one single-select, two
//      x-nava-filterable fields) with an access policy, and masks incident's "description"
//      from everyone but A's admins;
//   3. Kit A's admin creates two incidents with the agent as requester (first-party client
//      nava-web), so the agent's list has rows and a masked value to show;
//   4. Kit A's admin enables kit-host for http://localhost:5174 (PUT, state enabled); Kit B's
//      admin writes B's row disabled (B has not enabled it; the PUT answer is B's pair);
//   5. kit-host's access tokens are cut to 60 s in Keycloak (criterion 4 needs an expiry);
//   6. writes <out-dir>/host-config.json for examples/host-app/ (each tenant's pair is the D13
//      PUT answer, unchanged) and <out-dir>/setup.json (requests and answers, no token).
//
// Admins and agents sign in with PKCE through their tenant's upstream realm, with the pair
// (ADR-007-A1). Ports come from the compose variables. Dev-stack values only.
import { request as httpRequest } from "node:http";
import { createHash, randomBytes, randomUUID } from "node:crypto";
import { readFileSync, writeFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";

const KC = process.env.KEYCLOAK_PUBLIC_URL || `http://localhost:${process.env.KEYCLOAK_PORT || 18081}`;
const CORE = `http://localhost:${process.env.NAVA_CORE_PORT || 18080}`;
const ONBOARD = `http://127.0.0.1:${process.env.ACCEPT_ONBOARD_PORT || 18082}`;
const HOST = "http://localhost:5174";
const CLIENT = "kit-host";
const log = [];

// ---- HTTP: Node resolves localhost to ::1 only and the stack publishes on 127.0.0.1, so connect
// there and keep the Host header (the pinned issuer host, so Keycloak's URLs and cookies match).
function send(url, { method = "GET", headers = {}, body } = {}) {
  const u = new URL(url);
  const data = body === undefined ? undefined : typeof body === "string" ? body : JSON.stringify(body);
  return new Promise((resolve, reject) => {
    const req = httpRequest(
      { host: u.hostname === "localhost" ? "127.0.0.1" : u.hostname, port: u.port, path: u.pathname + u.search, method, headers: { Host: u.host, ...headers, ...(data !== undefined ? { "Content-Length": Buffer.byteLength(data) } : {}) } },
      (res) => {
        const chunks = [];
        res.on("data", (c) => chunks.push(c));
        res.on("end", () => {
          const text = Buffer.concat(chunks).toString("utf8");
          let json;
          try { json = JSON.parse(text); } catch { /* not JSON */ }
          resolve({ status: res.statusCode, headers: res.headers, text, json });
        });
      },
    );
    req.on("error", reject);
    if (data !== undefined) req.write(data);
    req.end();
  });
}
const form = (o) => new URLSearchParams(o).toString();

async function api(token, method, path, body, extra = {}) {
  const headers = { Authorization: `Bearer ${token}`, ...extra };
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (method !== "GET" && !headers["Idempotency-Key"]) headers["Idempotency-Key"] = `s26-${randomUUID()}`;
  const base = path.startsWith("/api/v1/operator/") ? ONBOARD : CORE;
  const r = await send(base + path, { method, headers, body });
  log.push({ request: { method, path, body, headers: Object.fromEntries(Object.entries(headers).filter(([k]) => k !== "Authorization")) }, response: { status: r.status, request_id: r.headers["x-request-id"], body: r.json ?? r.text.slice(0, 500) } });
  return r;
}
function must(r, status, what) {
  if (r.status !== status) throw new Error(`${what}: HTTP ${r.status}, want ${status}: ${r.text.slice(0, 400)}`);
  return r.json;
}

// ---- PKCE through the tenant's upstream realm, a browser without a browser (as the S23 kit does).
async function signIn(client, redirect, pair, user, password) {
  const verifier = randomBytes(32).toString("base64url");
  const challenge = createHash("sha256").update(verifier).digest("base64url");
  // Path-aware: both realms set cookies of the same names under their own /realms/<name>/ path.
  const jar = [];
  const cookie = (url) => {
    const path = new URL(url).pathname;
    return jar.filter((c) => path.startsWith(c.path)).map((c) => `${c.name}=${c.value}`).join("; ");
  };
  const keep = (h) => {
    for (const sc of [].concat(h["set-cookie"] || [])) {
      const [kv, ...attrs] = sc.split(";").map((x) => x.trim());
      const i = kv.indexOf("=");
      const name = kv.slice(0, i);
      const path = (attrs.find((x) => /^path=/i.test(x)) || "path=/").split("=")[1] || "/";
      const k = jar.findIndex((c) => c.name === name && c.path === path);
      if (k >= 0) jar.splice(k, 1);
      if (kv.slice(i + 1) !== "") jar.push({ name, value: kv.slice(i + 1), path });
    }
  };
  let url = `${KC}/realms/nava/protocol/openid-connect/auth?${form({
    client_id: client, redirect_uri: redirect, response_type: "code",
    scope: `openid organization:${pair.organization_alias}`, kc_idp_hint: pair.idp_hint,
    code_challenge: challenge, code_challenge_method: "S256", state: randomBytes(8).toString("hex"),
  })}`;
  let method = "GET";
  let body;
  for (let hop = 0; hop < 30; hop++) {
    if (url.startsWith(redirect)) {
      const code = new URL(url).searchParams.get("code");
      if (!code) throw new Error(`sign-in ${user}: no code at ${url}`);
      const t = await send(`${KC}/realms/nava/protocol/openid-connect/token`, {
        method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" },
        body: form({ grant_type: "authorization_code", client_id: client, code, code_verifier: verifier, redirect_uri: redirect }),
      });
      if (t.status !== 200) throw new Error(`sign-in ${user}: token HTTP ${t.status} ${t.text.slice(0, 200)}`);
      return t.json.access_token;
    }
    const r = await send(url, { method, headers: { Cookie: cookie(url), ...(body ? { "Content-Type": "application/x-www-form-urlencoded" } : {}) }, body });
    keep(r.headers);
    if (r.status >= 300 && r.status < 400 && r.headers.location) {
      url = new URL(r.headers.location, url).toString();
      method = "GET";
      body = undefined;
      continue;
    }
    const f = (r.text.match(/<form\b[^>]*>/gi) || []).find((x) => /kc-form-login/.test(x));
    const a = f && /action="([^"]+)"/.exec(f);
    if (!a || body) throw new Error(`sign-in ${user}: no upstream login form (HTTP ${r.status} at ${url})`);
    url = new URL(a[1].replace(/&amp;/g, "&"), url).toString();
    method = "POST";
    body = form({ username: user, password });
  }
  throw new Error(`sign-in ${user}: too many redirects`);
}
const webSignIn = (t, user) => signIn("nava-web", "http://localhost:5174/kit-callback", t, user, t.password);

async function operatorToken() {
  const t = await send(`${KC}/realms/nava/protocol/openid-connect/token`, {
    method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: form({ grant_type: "password", client_id: "nava-operator-cli", scope: "openid", username: "operator@nava.test", password: "dev-only-operator" }),
  });
  if (t.status !== 200) throw new Error(`operator sign-in: HTTP ${t.status}`);
  return t.json.access_token;
}

// ---- The loan_application type of criterion 2: two filterable fields, a single-select (purpose),
// one SHOW/HIDE rule (company, shown for purpose = business), and server-side constraints
// (minLength, minimum/maximum) whose 422 field errors the widget must show. state is its fixed
// column; nothing on the form asks for a user id.
export const LOAN_SCHEMA = {
  $schema: "https://json-schema.org/draft/2020-12/schema",
  type: "object",
  additionalProperties: false,
  required: ["applicant", "amount", "purpose", "state"],
  properties: {
    applicant: { type: "string", title: "Applicant", minLength: 2, maxLength: 120, "x-nava-filterable": true },
    amount: { type: "number", title: "Amount", minimum: 1000, maximum: 500000 },
    purpose: { type: "string", title: "Purpose", enum: ["home", "car", "business"], "x-nava-filterable": true },
    company: { type: "string", title: "Company", maxLength: 120, "x-nava-rule": { effect: "SHOW", when: { field: "purpose", const: "business" } } },
    notes: { type: "string", title: "Notes", maxLength: 2000, "x-nava-widget": "textarea" },
    // An array: not on the create form (the widget's D8 kinds), read-only JSON on the record view.
    tags: { type: "array", title: "Tags", items: { type: "string", maxLength: 40 }, maxItems: 10 },
    state: { type: "string", title: "State", enum: ["new", "in_review", "approved", "declined"], default: "new" },
  },
};
const LOAN_STATES = { initial: "new", states: ["new", "in_review", "approved", "declined"], transitions: [{ from: "new", to: "in_review" }, { from: "in_review", to: "approved" }, { from: "in_review", to: "declined" }] };

const memberOf = (name, ops, who) => ({ name, ops, when: { all: [{ any: [{ member_of: who }] }] } });

async function adminSetup(admin, agent) {
  const types = must(await api(admin, "GET", "/api/v1/entity-types"), 200, "list entity types");
  const keys = (types.items || []).map((x) => x.key);
  if (!keys.includes("incident")) throw new Error(`Kit A has no incident type (has ${keys.join(", ")})`);
  const incident = must(await api(admin, "GET", "/api/v1/entity-types/incident"), 200, "incident type");
  const meAdmin = must(await api(admin, "GET", "/api/v1/me"), 200, "admin /me");
  const meAgent = must(await api(agent, "GET", "/api/v1/me"), 200, "agent /me");
  const adminGroups = (meAdmin.group_paths || []).filter((g) => g.path === "/admins").map((g) => g.id);
  if (adminGroups.length === 0) throw new Error(`no /admins group in the admin's /me: ${JSON.stringify(meAdmin).slice(0, 400)}`);

  // incident: onboarding's default policy, plus a mask on "description": only A's admins read it.
  const acl = await api(admin, "GET", "/api/v1/entity-types/incident/access");
  const policy = must(acl, 200, "incident access policy");
  const masks = [{ field: "description", read: { groups: adminGroups }, write: { groups: adminGroups } }];
  must(await api(admin, "PUT", "/api/v1/entity-types/incident/access", { rules: policy.rules, masks }, { "If-Match": acl.headers.etag }), 200, "mask incident.description");

  // loan_application: admins as for incident; the agent (by user id: the fixture puts the agent in no group) reads and writes.
  if (!keys.includes("loan_application")) {
    must(await api(admin, "POST", "/api/v1/entity-types", {
      key: "loan_application", name: "Loan application", number_prefix: "LOAN",
      definition: { schema: LOAN_SCHEMA, fixed_columns: { state: "state" }, states: LOAN_STATES },
    }), 201, "create loan_application");
  }
  const loanAcl = await api(admin, "GET", "/api/v1/entity-types/loan_application/access");
  const loanHeaders = { "If-Match": loanAcl.status === 200 ? loanAcl.headers.etag : 'W/"0"' }; // the first publish is based on W/"0"
  const loanRules = { format: 2, conditions: [], policies: [memberOf("admins", ["read", "write", "internal"], { groups: adminGroups }), memberOf("agent", ["read", "write"], { users: [meAgent.user_id] })] };
  must(await api(admin, "PUT", "/api/v1/entity-types/loan_application/access", { rules: loanRules }, loanHeaders), 200, "loan_application access policy");

  // Two incidents with the agent as requester, so the agent's list has rows and a masked
  // description. The admin writes them: the mask also keeps the agent from writing description.
  const created = [];
  for (const [n, priority] of [[1, 1], [2, 4]]) {
    const data = { short_description: `S26 kit incident ${n}`, description: `internal note ${n}: only admins read this`, state: "new", priority, requester: meAgent.user_id };
    created.push(must(await api(admin, "POST", "/api/v1/records/incident", { data }), 201, `admin creates incident ${n}`));
  }
  // One loan application with tags (an array), for criterion 1's read-only JSON.
  const loan = must(await api(admin, "POST", "/api/v1/records/loan_application", { data: { applicant: "Seeded Applicant", amount: 250000, purpose: "home", tags: ["first-home", "fixed-rate"], state: "new" } }), 201, "admin creates the seeded loan application");
  return { loan: { id: loan.id, number: loan.number, data: loan.data }, admin_groups: adminGroups, agent: meAgent.user_id, incidents: created.map((r) => ({ id: r.id, number: r.number, data: r.data })) };
}

async function shortTokens() {
  const admin = await send(`${KC}/realms/master/protocol/openid-connect/token`, {
    method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: form({ grant_type: "password", client_id: "admin-cli", username: process.env.KEYCLOAK_ADMIN || "admin", password: process.env.KEYCLOAK_ADMIN_PASSWORD || "dev-only-admin" }),
  });
  if (admin.status !== 200) throw new Error(`Keycloak admin sign-in: HTTP ${admin.status}`);
  const h = { Authorization: `Bearer ${admin.json.access_token}`, "Content-Type": "application/json" };
  const list = await send(`${KC}/admin/realms/nava/clients?clientId=${CLIENT}`, { headers: h });
  const c = list.json?.[0];
  if (!c) throw new Error(`no ${CLIENT} client in realm nava`);
  c.attributes = { ...(c.attributes || {}), "access.token.lifespan": "60" };
  const put = await send(`${KC}/admin/realms/nava/clients/${c.id}`, { method: "PUT", headers: h, body: c });
  if (put.status !== 204) throw new Error(`set ${CLIENT} token lifespan: HTTP ${put.status} ${put.text.slice(0, 200)}`);
}

async function setup(file, out) {
  const [A, B] = readFileSync(file, "utf8").split("\n").filter((l) => l.trim()).map((l) => JSON.parse(l));
  if (!A || !B || A.admin_user !== "admin@kit-a.test" || B.admin_user !== "admin@kit-b.test") throw new Error(`${file}: want the Kit A and Kit B lines`);
  mkdirSync(out, { recursive: true });

  const op = await operatorToken();
  const reg = await api(op, "POST", "/api/v1/operator/embedding-clients", {
    client_id: CLIENT, display_name: "S26 sample host", kind: "browser", redirect_uris: [`${HOST}/`], web_origins: [HOST],
  }, { "Idempotency-Key": "s26-kit-host" });
  if (reg.status !== 201 && reg.status !== 200) throw new Error(`register ${CLIENT}: HTTP ${reg.status} ${reg.text.slice(0, 300)}`);

  const adminA = await webSignIn(A, A.admin_user);
  const agentA = await webSignIn(A, A.agent_user);
  const seeded = await adminSetup(adminA, agentA);

  const pairA = must(await api(adminA, "PUT", `/api/v1/embedding-clients/${CLIENT}`, { state: "enabled", allowed_origins: [HOST] }), 200, "Kit A enables kit-host");
  const adminB = await webSignIn(B, B.admin_user);
  const pairB = must(await api(adminB, "PUT", `/api/v1/embedding-clients/${CLIENT}`, { state: "disabled", allowed_origins: [HOST] }), 200, "Kit B writes its row disabled");
  for (const [t, p] of [[A, pairA], [B, pairB]]) {
    if (p.organization_alias !== t.organization_alias || p.idp_hint !== t.idp_hint) throw new Error(`D13 pair ${JSON.stringify(p)} differs from the fixture line of ${t.admin_user}`);
  }
  await shortTokens();

  const config = {
    platform_url: CORE, issuer: `${KC}/realms/nava`, client_id: CLIENT, redirect_uri: `${HOST}/`,
    entity: "incident", create_entity: "loan_application",
    tenants: [{ id: "a", label: "Kit A", pair: pairA }, { id: "b", label: "Kit B", pair: pairB }],
  };
  writeFileSync(join(out, "host-config.json"), JSON.stringify(config, null, 2) + "\n");
  writeFileSync(join(out, "setup.json"), JSON.stringify({ seeded, log }, null, 2) + "\n");
  console.log(`s26: setup done: kit-host registered (HTTP ${reg.status}), enabled for Kit A, disabled for Kit B, ${seeded.incidents.length} incidents`);
}

// ---- S60 AC6 (TICK-1456): the category type on Kit A, after `setup`. Two types from the S60 seed's definition:
// incident_by_category (the agent reads and writes every field) and incident_category_ro (the agent may read Category
// but not set it). Needs node --experimental-strip-types (it imports console/e2e/category/seed.ts).
async function category(file, out) {
  const { DEFINITION } = await import("../../../../console/e2e/category/seed.ts");
  const [A] = readFileSync(file, "utf8").split("\n").filter((l) => l.trim()).map((l) => JSON.parse(l));
  const admin = await webSignIn(A, A.admin_user);
  const agent = await webSignIn(A, A.agent_user);
  const meAdmin = must(await api(admin, "GET", "/api/v1/me"), 200, "admin /me");
  const agentId = must(await api(agent, "GET", "/api/v1/me"), 200, "agent /me").user_id;
  const groups = (meAdmin.group_paths || []).filter((g) => g.path === "/admins").map((g) => g.id);
  if (groups.length === 0) throw new Error("no /admins group in the admin's /me");
  const rules = { format: 2, conditions: [], policies: [memberOf("admins", ["read", "write", "internal"], { groups }), memberOf("agent", ["read", "write"], { users: [agentId] })] };
  const readOnly = [{ field: "category", read: { groups, users: [agentId] }, write: { groups } }];
  for (const [key, name, number_prefix, masks] of [["incident_by_category", "Incident by category", "IBC", []], ["incident_category_ro", "Incident, category read-only", "IBR", readOnly]]) {
    const type = `/api/v1/entity-types/${key}`;
    if ((await api(admin, "GET", type)).status === 404) must(await api(admin, "POST", "/api/v1/entity-types", { key, name, number_prefix, definition: DEFINITION }), 201, `create ${key}`);
    const acl = await api(admin, "GET", `${type}/access`);
    must(await api(admin, "PUT", `${type}/access`, { rules, masks }, { "If-Match": acl.status === 200 ? acl.headers.etag : 'W/"0"' }), 200, `${key} access policy`);
  }
  writeFileSync(join(out, "category-setup.json"), JSON.stringify({ log }, null, 2) + "\n");
  console.log("s60: incident_by_category and incident_category_ro published on Kit A");
}

const [mode, ...args] = process.argv.slice(2);
if (mode === "setup" && args.length === 2) {
  await setup(args[0], args[1]).catch((e) => {
    try { writeFileSync(join(args[1], "setup.json"), JSON.stringify({ error: String(e), log }, null, 2) + "\n"); } catch { /* no dir */ }
    console.error(`s26: setup FAILED: ${e instanceof Error ? e.message : e}`);
    process.exit(1);
  });
} else if (mode === "category" && args.length === 2) {
  await category(args[0], args[1]).catch((e) => {
    console.error(`s60: category setup FAILED: ${e instanceof Error ? e.message : e}`);
    process.exit(1);
  });
} else {
  console.error("usage: node kit.mjs setup|category <kit-tenants.jsonl> <out-dir>");
  process.exit(2);
}
