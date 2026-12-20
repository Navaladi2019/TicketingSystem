// S51 acceptance kit setup (TICK-1409; story TICK-1400). Run once on a fresh, seeded stack, before the sample site:
//
//   node docs/acceptance/S51/tools/setup.mjs [out-dir]        (default out-dir: .s51-kit)
//
// On the stack started with docs/acceptance/S26/tools/compose.dev-origins.yaml (NAVA_ENV=dev, so a tenant may allow
// http://localhost:5174) and seeded with docs/acceptance/guide/tools/seed.sh (tenant acme = tenant A):
//   1. the operator registers the embedding client s51-host for the sample site: redirect URIs are the site's pages,
//      web origin http://localhost:5174 (POST /api/v1/operator/embedding-clients);
//   2. acme's admin enables s51-host for http://localhost:5174 (PUT /api/v1/embedding-clients/s51-host);
//   3. acme's admin creates the test data: for the requester an open incident (in_progress) with a public reply and an
//      internal work note, and a resolved incident; and one incident for another requester;
//   4. it checks, with the requester's own token, what the pages must show: the list holds the requester's two
//      incidents and not the other one, the work note is not in the comments, the resolved one offers "Reopen" and
//      the open one "Cancel request";
//   5. writes <out-dir>/config.json for the site (public values only) and <out-dir>/setup.json (requests and
//      answers, no token).
// The API sign-ins use the dev-only nava-test client (password grant), as the S47 and S50 kits do; the browser signs in
// through s51-host. Ports come from the compose variables. Dev-stack values only.
import { randomUUID } from "node:crypto";
import { mkdirSync, writeFileSync } from "node:fs";
import { operatorForm, OPERATOR_REALM } from "../../../../scripts/acceptance/operator-totp.mjs";

import { join } from "node:path";

const KC_PUBLIC = process.env.KEYCLOAK_PUBLIC_URL || `http://localhost:${process.env.KEYCLOAK_PORT || 18081}`;
const KC = `http://127.0.0.1:${process.env.KEYCLOAK_PORT || 18081}`;
const CORE_PUBLIC = `http://localhost:${process.env.NAVA_CORE_PORT || 18080}`;
const CORE = `http://127.0.0.1:${process.env.NAVA_CORE_PORT || 18080}`;
const ONBOARD = `http://127.0.0.1:${process.env.ACCEPT_ONBOARD_PORT || 18082}`;
const SITE = `http://localhost:${process.env.S51_SITE_PORT || 5174}`;
const CLIENT = "s51-host";
const ORG_ALIAS = "tenant-a"; // acme's Keycloak organization in realm-nava.json
const PAGES = ["/", "/v1-names.html", "/react.html", "/angular.html", "/vue.html", "/svelte.html"];
const USERS = {
  operator: ["nava-operator-cli", "operator@nava.test", "dev-only-operator"],
  admin: ["nava-test", "admin@tenant-a.test", "dev-only-admin-a"],
  requester: ["nava-test", "requester-emea@tenant-a.test", "dev-only-requester-emea"],
  other: ["nava-test", "requester-germany@tenant-a.test", "dev-only-requester-germany"],
};
const RUN = Date.now().toString(36);
const log = [];

async function token(who) {
  const [client, username, password] = USERS[who];
  const op = client === "nava-operator-cli"; // ADR-016 D12: its own realm, and a one-time code
  const r = await fetch(`${KC}/realms/${op ? OPERATOR_REALM : "nava"}/protocol/openid-connect/token`, {
    method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams(op ? operatorForm(username, password) : { grant_type: "password", client_id: client, scope: "openid", username, password }),
  });
  if (r.status !== 200) throw new Error(`sign-in ${username}: Keycloak answered HTTP ${r.status}`);
  return (await r.json()).access_token;
}

async function api(tok, method, path, body, headers = {}) {
  const h = { Authorization: `Bearer ${tok}`, ...headers };
  if (body !== undefined && !h["Content-Type"]) h["Content-Type"] = "application/json";
  if (method !== "GET" && !h["Idempotency-Key"]) h["Idempotency-Key"] = `s51-${RUN}-${randomUUID()}`;
  const base = path.startsWith("/api/v1/operator/") ? ONBOARD : CORE;
  const r = await fetch(base + path, { method, headers: h, body: body === undefined ? undefined : JSON.stringify(body) });
  const text = await r.text();
  let json;
  try { json = JSON.parse(text); } catch { /* not JSON */ }
  log.push({ request: { method, path, body, headers: Object.fromEntries(Object.entries(h).filter(([k]) => k !== "Authorization")) }, response: { status: r.status, body: json ?? text.slice(0, 500) } });
  return { status: r.status, etag: r.headers.get("etag"), json, text };
}
function must(r, statuses, what) {
  if (![].concat(statuses).includes(r.status)) throw new Error(`${what}: HTTP ${r.status}: ${r.text.slice(0, 400)}`);
  return r.json;
}

/** Creates an incident as the admin and moves it through `states` (each a PATCH with If-Match). */
async function incident(admin, data, states = []) {
  let rec = must(await api(admin, "POST", "/api/v1/records/incident", { data }), 201, `create "${data.short_description}"`);
  for (const state of states) {
    rec = must(await api(admin, "PATCH", `/api/v1/records/incident/${rec.id}`, { data: { state } }, { "Content-Type": "application/merge-patch+json", "If-Match": `W/"${rec.version}"` }), 200, `"${data.short_description}" to ${state}`);
  }
  return rec;
}
const comment = async (tok, id, visibility, body) => must(await api(tok, "POST", `/api/v1/records/incident/${id}/comments`, { visibility, body }), 201, `${visibility} comment`);

async function setup(out) {
  mkdirSync(out, { recursive: true });
  const [op, admin, requester, other] = [await token("operator"), await token("admin"), await token("requester"), await token("other")];

  // 1. The embedding client. A re-run with the same body answers 200 (the client exists).
  const reg = await api(op, "POST", "/api/v1/operator/embedding-clients", {
    client_id: CLIENT, display_name: "S51 sample site", kind: "browser", redirect_uris: PAGES.map((p) => SITE + p), web_origins: [SITE],
  }, { "Idempotency-Key": "s51-host-registration" });
  must(reg, [200, 201], `register ${CLIENT}`);

  // 2. acme enables it for the site's origin (If-Match when its row already exists).
  const row = await api(admin, "GET", `/api/v1/embedding-clients/${CLIENT}`);
  const enabled = must(await api(admin, "PUT", `/api/v1/embedding-clients/${CLIENT}`, { state: "enabled", allowed_origins: [SITE] }, row.status === 200 && row.etag ? { "If-Match": row.etag } : {}), [200, 201], `acme enables ${CLIENT}`);

  // 3. The test data.
  const me = must(await api(requester, "GET", "/api/v1/me"), 200, "requester /me");
  const them = must(await api(other, "GET", "/api/v1/me"), 200, "other requester /me");
  const NOTE = `S51 work note ${RUN}: internal only, the requester must never see this`;
  const open = await incident(admin, { short_description: `S51 laptop does not start (${RUN})`, requester: me.user_id, priority: 3 }, ["in_progress"]);
  await comment(admin, open.id, "public", "We have ordered a new battery. We will update you here.");
  await comment(admin, open.id, "internal", NOTE);
  const resolved = await incident(admin, { short_description: `S51 cannot print on floor 3 (${RUN})`, requester: me.user_id, priority: 4 }, ["in_progress", "resolved"]);
  await comment(admin, resolved.id, "public", "The printer queue was restarted. Please reopen if it happens again.");
  const theirs = await incident(admin, { short_description: `S51 someone else's incident (${RUN})`, requester: them.user_id, priority: 4 });

  // 4. What the pages must show, read with the requester's own token.
  const q = new URLSearchParams({ "filter[requester]": me.user_id }).toString();
  const mine = must(await api(requester, "GET", `/api/v1/records/incident?${q}`), 200, "the requester's list");
  const ids = (mine.items || []).map((r) => r.id);
  const check = (ok, what) => { if (!ok) throw new Error(`check failed: ${what}`); console.log(`s51: ok: ${what}`); };
  check(ids.includes(open.id) && ids.includes(resolved.id), "the requester's list holds the open and the resolved incident");
  check(!ids.includes(theirs.id), "the requester's list does not hold the other requester's incident");
  const seen = must(await api(requester, "GET", `/api/v1/records/incident/${open.id}/comments`), 200, "the requester's comments");
  check(!JSON.stringify(seen).includes(NOTE), "the work note is not in the requester's comments");
  const tr = (id) => api(requester, "GET", `/api/v1/records/incident/${id}/transitions`, undefined, { "Accept-Language": "en" });
  const onResolved = must(await tr(resolved.id), 200, "transitions of the resolved incident");
  const onOpen = must(await tr(open.id), 200, "transitions of the open incident");
  const list = (x) => (Array.isArray(x) ? x : x.items || []);
  check(list(onResolved).some((t) => t.to === "in_progress"), "the resolved incident offers Reopen");
  check(list(onOpen).some((t) => t.to === "cancelled"), "the open incident offers Cancel request");

  // 5. The site's configuration and the record of what was done.
  const config = {
    platform_url: CORE_PUBLIC, issuer: `${KC_PUBLIC}/realms/nava`, client_id: CLIENT, organization_alias: ORG_ALIAS,
    entity: "incident", user: USERS.requester[1], records: { open: open.id, resolved: resolved.id },
  };
  writeFileSync(join(out, "config.json"), JSON.stringify(config, null, 2) + "\n");
  const seeded = {
    requester: { email: USERS.requester[1], user_id: me.user_id }, other: { email: USERS.other[1], user_id: them.user_id },
    open: { id: open.id, number: open.number, work_note: NOTE }, resolved: { id: resolved.id, number: resolved.number }, other_incident: { id: theirs.id, number: theirs.number },
    embedding_client: { registration: reg.status, acme_row: enabled },
  };
  writeFileSync(join(out, "setup.json"), JSON.stringify({ seeded, log }, null, 2) + "\n");
  console.log(`s51: setup done. Sign in as ${USERS.requester[1]} / ${USERS.requester[2]}.`);
  console.log(`s51:   open incident     ${open.number}  (${open.id}), with a work note`);
  console.log(`s51:   resolved incident ${resolved.number}  (${resolved.id})`);
  console.log(`s51:   someone else's    ${theirs.number}  (${theirs.id}), must not show`);
}

const out = process.argv[2] || ".s51-kit";
await setup(out).catch((e) => {
  try { mkdirSync(out, { recursive: true }); writeFileSync(join(out, "setup.json"), JSON.stringify({ error: String(e), log }, null, 2) + "\n"); } catch { /* no dir */ }
  console.error(`s51: setup FAILED: ${e instanceof Error ? e.message : e}`);
  process.exit(1);
});
