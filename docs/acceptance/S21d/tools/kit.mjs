// S21d acceptance (TICK-1224): the API steps run-kit.sh needs around the seed.
//
//   node kit.mjs setup <evidence-dir>
//     On a fresh stack (incident at version 1 in both tenants):
//       1. as admin@tenant-a, publishes the next incident version with two
//          new optional properties, `s21d_level` (integer 1-4) and
//          `s21d_score` (integer), and every seed-template flag removed
//          (`priority` since TICK-752): seed.sql's bulk write skips the
//          field-index trigger, so nothing may be flagged while it runs.
//          run-kit.sh waits for the removal to delete the registry rows.
//       2. as admin@tenant-a, keeps the incident ACL's rules and masks
//          `s21d_level` to tenant A's admins group (criterion 3: a masked
//          promoted field).
//       3. as admin@tenant-b, publishes tenant B's incident with
//          `s21d_weight` (integer 1-4, flagged), then creates 50 tenant B
//          incidents through the API: s21d_weight and priority 1 + n % 4.
//
//   node kit.mjs flag <evidence-dir>
//     After seed.sql: as admin@tenant-a, publishes the incident version that
//     flags priority, s21d_level and s21d_score. run-kit.sh then waits for
//     the three backfills (registry state `ready`).
//
// Each mode appends its requests and answers to <evidence-dir>/setup.json
// (no credentials). Ports come from the same variables as the compose file
// and api-test.sh. Only the dev-only seed users of
// docs/acceptance/guide/bruno/environments/local.bru.
import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { randomUUID } from 'node:crypto';

const [mode, dir] = process.argv.slice(2);
const CORE = `http://127.0.0.1:${process.env.NAVA_CORE_PORT || 18080}`;
const KC = `http://127.0.0.1:${process.env.KEYCLOAK_PORT || 18081}`;
const LOG = dir ? join(dir, 'setup.json') : null;
const log = LOG && existsSync(LOG) ? JSON.parse(readFileSync(LOG, 'utf8')) : [];

async function token(username, password) {
  const r = await fetch(`${KC}/realms/nava/protocol/openid-connect/token`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body: new URLSearchParams({ grant_type: 'password', client_id: 'nava-test', scope: 'openid', username, password }),
  });
  if (r.status !== 200) throw new Error(`sign-in ${username}: HTTP ${r.status}`);
  return (await r.json()).access_token;
}

async function call(tok, method, path, body, headers = {}) {
  const h = { Authorization: 'Bearer ' + tok, ...headers };
  if (body !== undefined) h['Content-Type'] = 'application/json';
  if (method !== 'GET') h['Idempotency-Key'] = 's21d-setup-' + randomUUID();
  const r = await fetch(CORE + path, { method, headers: h, body: body === undefined ? undefined : JSON.stringify(body) });
  const text = await r.text();
  let json = null;
  try { json = JSON.parse(text); } catch { /* not JSON */ }
  const { Authorization, ...shown } = h;
  log.push({ mode, request: { method, path, headers: shown, body: body ?? null }, response: { status: r.status, etag: r.headers.get('etag'), body: json ?? text } });
  return { status: r.status, json, etag: r.headers.get('etag') };
}

function save() { if (LOG) writeFileSync(LOG, JSON.stringify(log, null, 2) + '\n'); }

function must(cond, msg) {
  if (!cond) { save(); throw new Error(`s21d ${mode}: ${msg}`); }
}

async function publish(tok, schema, cur, what) {
  const pub = await call(tok, 'POST', '/api/v1/entity-types/incident/versions',
    { definition: { schema, fixed_columns: cur.json.fixed_columns, states: cur.json.states } });
  must(pub.status === 201 && pub.json.compat === 'compatible', `${what}: HTTP ${pub.status} ${JSON.stringify(pub.json)}`);
  return pub;
}

async function setup() {
  const tok = await token('admin@tenant-a.test', 'dev-only-admin-a');
  const cur = await call(tok, 'GET', '/api/v1/entity-types/incident');
  must(cur.status === 200, `read incident: HTTP ${cur.status}`);
  const schema = cur.json.schema;
  must(!schema.properties.s21d_level && !schema.properties.s21d_score, 'incident already has the S21d fields: the kit needs a fresh stack');
  schema.properties.s21d_level = { type: 'integer', enum: [1, 2, 3, 4], title: 'S21d level' };
  schema.properties.s21d_score = { type: 'integer', title: 'S21d score' };
  const unflagged = [];
  for (const [k, p] of Object.entries(schema.properties)) {
    if (p['x-nava-filterable']) { delete p['x-nava-filterable']; unflagged.push(k); }
  }
  const pub = await publish(tok, schema, cur, `publish the S21d fields${unflagged.length ? ', unflag ' + unflagged.join(',') : ''}`);

  const me = await call(tok, 'GET', '/api/v1/me');
  const admins = me.json.group_paths.find((g) => g.path === '/admins');
  must(admins, 'admin@tenant-a is not in /admins (run tools/seed.sh)');
  const pol = await call(tok, 'GET', '/api/v1/entity-types/incident/access');
  must(pol.status === 200, `read access policy: HTTP ${pol.status}`);
  const masks = (pol.json.masks || []).filter((m) => m.field !== 's21d_level');
  masks.push({ field: 's21d_level', read: { groups: [admins.id] }, write: { groups: [admins.id] } });
  const put = await call(tok, 'PUT', '/api/v1/entity-types/incident/access', { rules: pol.json.rules, masks }, { 'If-Match': pol.etag });
  must(put.status === 200, `publish the s21d_level mask: HTTP ${put.status} ${JSON.stringify(put.json)}`);

  const btok = await token('admin@tenant-b.test', 'dev-only-admin-b');
  const bcur = await call(btok, 'GET', '/api/v1/entity-types/incident');
  must(bcur.status === 200, `read tenant B incident: HTTP ${bcur.status}`);
  const bschema = bcur.json.schema;
  bschema.properties.s21d_weight = { type: 'integer', enum: [1, 2, 3, 4], title: 'S21d weight', 'x-nava-filterable': true };
  const bpub = await publish(btok, bschema, bcur, 'publish tenant B s21d_weight');
  for (let n = 1; n <= 50; n++) {
    const v = 1 + (n % 4);
    const r = await call(btok, 'POST', '/api/v1/records/incident', { data: { short_description: `S21d tenant B ${n}`, priority: v, s21d_weight: v } });
    must(r.status === 201, `tenant B incident ${n}: HTTP ${r.status} ${JSON.stringify(r.json)}`);
  }
  save();
  console.log(`s21d setup: tenant A incident version ${pub.json.version} (s21d_level, s21d_score; unflagged ${unflagged.join(',') || 'nothing'}), ACL version ${put.json.version} masks s21d_level; tenant B incident version ${bpub.json.version} flags s21d_weight, 50 incidents`);
}

async function flag() {
  const tok = await token('admin@tenant-a.test', 'dev-only-admin-a');
  const cur = await call(tok, 'GET', '/api/v1/entity-types/incident');
  must(cur.status === 200, `read incident: HTTP ${cur.status}`);
  const schema = cur.json.schema;
  for (const f of ['priority', 's21d_level', 's21d_score']) {
    must(schema.properties[f], `incident has no ${f} (run kit.mjs setup first)`);
    schema.properties[f]['x-nava-filterable'] = true;
  }
  const pub = await publish(tok, schema, cur, 'flag priority, s21d_level, s21d_score');
  save();
  console.log(`s21d flag: incident version ${pub.json.version} flags priority, s21d_level, s21d_score`);
}

if (!dir) { console.error('usage: node kit.mjs setup|flag <evidence-dir>'); process.exit(2); }
if (mode === 'setup') await setup();
else if (mode === 'flag') await flag();
else { console.error('usage: node kit.mjs setup|flag <evidence-dir>'); process.exit(2); }
