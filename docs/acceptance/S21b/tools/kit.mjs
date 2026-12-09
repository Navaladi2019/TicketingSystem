// S21b acceptance (TICK-1010, PLAN-007-A1 T-A1-4): the API and metric steps
// of run.sh. Story TICK-1006, ADR-006-A1 A1-4 (the metric, the alert, the
// slow line).
//
//   node kit.mjs setup
//     As admin@tenant-a on a freshly seeded stack: publishes the next incident
//     version with one new optional text property, `s21b_site_code`, flagged
//     x-nava-filterable (a text field: its index rows live in the side table
//     rfv_text; a new field is never on an ADR-006-A3 slot), waits until a
//     filter on it answers 200 (field ready), then creates SEED_N incidents
//     through the API: every 20th has the probe value PROBE, every 4th is in
//     /service-desk (Alice's group).
//
//   node kit.mjs metric
//     Criterion 1. Reads nava-core's /metrics (admin listener, through
//     `docker compose exec`) around each list and asserts the deltas of
//     nava_records_list_data_filter_seconds_count by row_acl: Alice's filtered
//     list adds one row_acl="true", the admin's one row_acl="false", and a
//     list with no data filter (both users, plus a fixed-column filter) adds
//     nothing. Then reads Prometheus until it has scraped those counts and
//     asserts both row_acl series exist, equal /metrics, and that no series
//     of the metric carries a label outside ALLOWED_LABELS.
//
//   node kit.mjs slow-request
//     Criterion 2, the request half. run.sh holds LOCK TABLE rfv_text IN
//     ACCESS EXCLUSIVE MODE from psql; this sends one filtered list as the
//     admin and prints its status and client-side duration.
//
//   node kit.mjs slow-line <new-log-lines-file>
//     Criterion 2, the assertion. The file holds the nava-core log lines the
//     slow request added. Exactly one is "records list slow"; it has every
//     attribute of SLOW_LINE_ATTRS with the expected value, and neither the
//     field name, the field id nor the filter value appears anywhere in it.
//
//   node kit.mjs cross-tenant <all-nava-core-log-lines-file>
//     Tenant B sees none of tenant A's series or lines. As bob@tenant-b (in B's
//     /service-desk, the path Alice has in A): B's incident type has no
//     s21b_site_code (A's publish did
//     not leak); a filter on it is refused and adds no metric observation;
//     Bob creates one B incident (the control) and B's
//     incident list holds it and none of A's seeded records; each of A's probe
//     records answers 404 to B. Every "records list slow" line in the whole
//     nava-core log names tenant A, none tenant B. The metric's own labels are
//     asserted by `metric` (no tenant label, so no per-tenant series exists).
//
// Ports come from the same variables as compose.yaml. Only the dev-only seed
// users of docs/acceptance/guide/bruno/environments/local.bru. Prints no token.
import { readFileSync } from 'node:fs';
import { execFileSync } from 'node:child_process';
import { randomUUID } from 'node:crypto';

const CORE = `http://127.0.0.1:${process.env.NAVA_CORE_PORT || 18080}`;
const KC = `http://127.0.0.1:${process.env.KEYCLOAK_PORT || 18081}`;
const PROM = `http://127.0.0.1:${process.env.PROMETHEUS_PORT || 9091}`;
const TENANT_A = '00000000-0000-4000-8000-0000000000a1';
const TENANT_B = '00000000-0000-4000-8000-0000000000b1';

// The flagged field and the value the slow line must never show.
const FIELD = 's21b_site_code';
const PROBE = 'KESTREL-QUILL-4417';
const SEED_N = 300;
const METRIC = 'nava_records_list_data_filter_seconds';

// Every attribute the "records list slow" line must carry (ADR-006-A1 A1-4,
// the six that ship with TICK-1007, plus `storage` from TICK-1226 / ADR-006-A3
// D-7A3-8), with how its value is checked. The kit's field is a side-table
// field, so `storage` is "side".
const SLOW_LINE_ATTRS = {
  tenant_id: (v, ctx) => v === TENANT_A,
  entity_definition_id: (v, ctx) => v === ctx.definitionId,
  op: (v) => v === 'eq',
  row_acl: (v) => v === false,
  storage: (v) => v === 'side',
  count: (v, ctx) => v === ctx.probeCount,
  duration_ms: (v) => Number.isInteger(v) && v > 350,
};
// Keys the logger itself adds to every line (slog, logging.NewContextHandler).
const LOGGER_KEYS = ['time', 'level', 'msg', 'trace_id', 'span_id', 'request_id', 'tenant_id', 'principal_id'];
// Labels a series of METRIC may carry: the histogram's own, the exporter's
// scope labels and the scrape target. No tenant, type, field or value.
const ALLOWED_LABELS = ['__name__', 'job', 'instance', 'row_acl', 'phase', 'le', 'otel_scope_name', 'otel_scope_version', 'otel_scope_schema_url'];

const USERS = {
  admin: ['admin@tenant-a.test', 'dev-only-admin-a'],
  alice: ['alice@tenant-a.test', 'dev-only-alice'],
  bob: ['bob@tenant-b.test', 'dev-only-bob'],
};

let failed = 0;
function check(ok, msg) {
  console.log(`${ok ? 'PASS' : 'FAIL'}  ${msg}`);
  if (!ok) failed++;
  return ok;
}
function must(ok, msg) {
  if (!ok) throw new Error('s21b: ' + msg);
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

const tokens = {};
async function token(who) {
  if (tokens[who]) return tokens[who];
  const [username, password] = USERS[who];
  const r = await fetch(`${KC}/realms/nava/protocol/openid-connect/token`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body: new URLSearchParams({ grant_type: 'password', client_id: 'nava-test', scope: 'openid', username, password }),
  });
  must(r.status === 200, `sign-in ${username}: HTTP ${r.status}`);
  tokens[who] = (await r.json()).access_token;
  return tokens[who];
}

async function call(who, method, path, body, headers = {}) {
  const h = { Authorization: 'Bearer ' + (await token(who)), ...headers };
  if (body !== undefined) h['Content-Type'] = 'application/json';
  if (method !== 'GET') h['Idempotency-Key'] = 's21b-' + randomUUID();
  for (let attempt = 0; ; attempt++) {
    const t0 = performance.now();
    const r = await fetch(CORE + path, { method, headers: h, body: body === undefined ? undefined : JSON.stringify(body) });
    const ms = performance.now() - t0;
    const text = await r.text();
    if (r.status === 429 && attempt < 20) { await sleep(250); continue; }
    let json = null;
    try { json = JSON.parse(text); } catch { /* not JSON */ }
    return { status: r.status, json, etag: r.headers.get('etag'), ms };
  }
}

const filterPath = (value) => `/api/v1/records/incident?filter[${FIELD}]=${encodeURIComponent(value)}&limit=50`;

async function setup() {
  const cur = await call('admin', 'GET', '/api/v1/entity-types/incident');
  must(cur.status === 200, `read incident: HTTP ${cur.status}`);
  const schema = cur.json.schema;
  must(!schema.properties[FIELD], `incident already has ${FIELD}: the kit needs a fresh stack`);
  schema.properties[FIELD] = { type: 'string', title: 'S21b site code', maxLength: 40, 'x-nava-filterable': true };
  const pub = await call('admin', 'POST', '/api/v1/entity-types/incident/versions',
    { definition: { schema, fixed_columns: cur.json.fixed_columns, states: cur.json.states } });
  must(pub.status === 201, `publish ${FIELD}: HTTP ${pub.status} ${JSON.stringify(pub.json)}`);
  must(pub.json.schema.properties[FIELD]['x-nava-filterable'] === true, `${FIELD} is not flagged in version ${pub.json.version}`);
  console.log(`setup: incident version ${pub.json.version} (${pub.json.compat}) adds ${FIELD}, x-nava-filterable`);

  const t0 = Date.now();
  let last;
  for (;;) {
    last = await call('admin', 'GET', filterPath(PROBE));
    if (last.status === 200) break;
    must(last.status === 422 && last.json && last.json.code === 'field_not_ready',
      `waiting for ${FIELD}: HTTP ${last.status} ${JSON.stringify(last.json)}`);
    must(Date.now() - t0 < 180000, `${FIELD} not ready after 180 s`);
    await sleep(2000);
  }
  console.log(`setup: ${FIELD} ready after ${Math.round((Date.now() - t0) / 1000)} s`);

  const me = await call('alice', 'GET', '/api/v1/me');
  const sd = (me.json.group_paths || []).find((g) => /(^|\/)service-desk$/.test(g.path));
  must(sd, 'alice@tenant-a is not in service-desk (run tools/seed.sh)');
  let next = 0;
  const create = async () => {
    for (let n; (n = next++) < SEED_N;) {
      const data = {
        short_description: `S21b seed ${n}`,
        priority: 1 + (n % 4),
        [FIELD]: n % 20 === 0 ? PROBE : `SITE-${String(n % 19).padStart(2, '0')}`,
      };
      if (n % 4 === 0) data.assignment_group = sd.id;
      const r = await call('admin', 'POST', '/api/v1/records/incident', { data });
      must(r.status === 201, `create ${n}: HTTP ${r.status} ${JSON.stringify(r.json)}`);
    }
  };
  await Promise.all([create(), create(), create(), create()]);
  console.log(`setup: ${SEED_N} incidents created through the API, ${SEED_N / 20} with the probe value, ${SEED_N / 4} in service-desk`);
}

// nava-core's /metrics, read inside its container (the admin port is not
// published). Returns the data-filter count by row_acl.
function coreCounts() {
  const out = execFileSync('docker', ['compose', 'exec', '-T', 'nava-core', 'wget', '-qO-', 'http://127.0.0.1:9090/metrics'],
    { encoding: 'utf8', env: { ...process.env, MSYS_NO_PATHCONV: '1' } });
  const counts = { true: 0, false: 0 };
  const series = [];
  for (const line of out.split('\n')) {
    if (!line.startsWith(METRIC)) continue;
    series.push(line);
    const m = new RegExp(`^${METRIC}_count\\{(.*)\\} (\\S+)$`).exec(line);
    // ADR-006-A4 A4-5: page and count observations share the series; the
    // whole-request count is phase="request" only.
    if (m && /phase="request"/.test(m[1])) {
      const acl = /row_acl="(true|false)"/.exec(m[1]);
      must(acl, `count series without row_acl: ${line}`);
      counts[acl[1]] += Number(m[2]);
    }
  }
  return { counts, series };
}

async function metric() {
  const steps = [
    ['alice', `filter[${FIELD}]=${PROBE}`, filterPath(PROBE), { true: 1, false: 0 }],
    ['admin', `filter[${FIELD}]=${PROBE}`, filterPath(PROBE), { true: 0, false: 1 }],
    ['admin', 'no filter', '/api/v1/records/incident?limit=50', { true: 0, false: 0 }],
    ['alice', 'no filter', '/api/v1/records/incident?limit=50', { true: 0, false: 0 }],
    ['admin', 'filter[state]=new (a fixed column, no data filter)', '/api/v1/records/incident?filter[state]=new&limit=50', { true: 0, false: 0 }],
  ];
  let before = coreCounts().counts;
  console.log(`metric: /metrics before: row_acl="true" ${before.true}, row_acl="false" ${before.false}`);
  for (const [who, label, path, want] of steps) {
    const r = await call(who, 'GET', path);
    must(r.status === 200, `${who} ${label}: HTTP ${r.status} ${JSON.stringify(r.json)}`);
    const after = coreCounts().counts;
    const d = { true: after.true - before.true, false: after.false - before.false };
    check(d.true === want.true && d.false === want.false,
      `${who} ${label}: 200, ${r.json.items.length} items; count delta row_acl="true" +${d.true}, row_acl="false" +${d.false} (want +${want.true}, +${want.false})`);
    before = after;
  }
  const local = coreCounts();
  for (const s of local.series) {
    const labels = (/\{(.*)\}/.exec(s) || [, ''])[1].match(/([a-zA-Z_][a-zA-Z0-9_]*)="/g) || [];
    for (const l of labels.map((x) => x.slice(0, -2))) {
      if (!ALLOWED_LABELS.includes(l)) check(false, `/metrics: ${METRIC} has label ${l}: ${s}`);
    }
  }

  // Prometheus scrapes every 15 s: wait until it has the counts /metrics has.
  const q = async (expr) => {
    const r = await fetch(`${PROM}/api/v1/query?query=${encodeURIComponent(expr)}`);
    must(r.status === 200, `Prometheus ${expr}: HTTP ${r.status}`);
    return (await r.json()).data.result;
  };
  const t0 = Date.now();
  let got;
  for (;;) {
    got = {};
    for (const s of await q(`sum by (row_acl) (${METRIC}_count{phase="request"})`)) got[s.metric.row_acl] = Number(s.value[1]);
    if (got.true === local.counts.true && got.false === local.counts.false) break;
    if (Date.now() - t0 > 90000) break;
    await sleep(3000);
  }
  check(got.true === local.counts.true && got.false === local.counts.false && got.true >= 1 && got.false >= 1,
    `Prometheus ${PROM}: sum by (row_acl) (${METRIC}_count{phase="request"}) = row_acl="true" ${got.true}, row_acl="false" ${got.false} (/metrics: ${local.counts.true}, ${local.counts.false})`);
  const all = await q(`{__name__=~"${METRIC}.*"}`);
  const seen = new Set();
  let bad = 0;
  for (const s of all) {
    for (const l of Object.keys(s.metric)) {
      seen.add(l);
      if (!ALLOWED_LABELS.includes(l)) { bad++; check(false, `Prometheus series with label ${l}: ${JSON.stringify(s.metric)}`); }
    }
  }
  check(all.length > 0 && bad === 0,
    `Prometheus: ${all.length} series of ${METRIC}*, labels {${[...seen].sort().join(', ')}}; no tenant, type, field or value label`);
  const buckets = await q(`count by (le) (${METRIC}_bucket)`);
  check(buckets.some((s) => s.metric.le === '0.35'), `Prometheus: le="0.35" is a bucket edge (the alert reads it)`);
  const rows = await q(`sum by (row_acl, le) (${METRIC}_bucket{phase="request"})`);
  console.log(`metric: Prometheus buckets now: ${rows.filter((s) => ['0.35', '+Inf'].includes(s.metric.le)).map((s) => `row_acl="${s.metric.row_acl}" le="${s.metric.le}" ${s.value[1]}`).sort().join('; ')}`);
}

async function slowRequest() {
  const r = await call('admin', 'GET', filterPath(PROBE));
  console.log(`slow-request: admin filter[${FIELD}]=<probe>: HTTP ${r.status}, ${r.json && r.json.items ? r.json.items.length : '?'} items, total ${r.json && r.json.total} (${r.json && r.json.total_state}), ${Math.round(r.ms)} ms at the client`);
  must(r.status === 200, `slow request: HTTP ${r.status}`);
}

// One value from psql as the database superuser.
function sql(q) {
  return execFileSync('docker', ['compose', 'exec', '-T', 'postgres', 'sh', '-c',
    'PGPASSWORD=$(cat /run/pg_superuser_password) psql -X -At -U pgadmin -d nava -c "$1"', 'sh', q],
  { encoding: 'utf8', env: { ...process.env, MSYS_NO_PATHCONV: '1' } }).trim();
}

async function slowLine(file) {
  const [definitionId, fieldId, sideTable] = sql(
    `SELECT f.entity_definition_id || '|' || f.id || '|' || f.value_type FROM record_index_fields f JOIN entity_definitions d ON d.tenant_id = f.tenant_id AND d.id = f.entity_definition_id WHERE f.tenant_id = '${TENANT_A}' AND d.key = 'incident' AND f.field_key = '${FIELD}'`).split('|');
  must(definitionId && fieldId, `no record_index_fields row for ${FIELD}`);
  console.log(`slow-line: ${FIELD} is value_type ${sideTable} (side table rfv_${sideTable}), field id ${fieldId}, incident definition ${definitionId}`);
  check(sideTable === 'text', `${FIELD} is indexed in rfv_text, the table run.sh locked (value_type ${sideTable})`);
  const ctx = { definitionId, probeCount: SEED_N / 20 };
  const lines = readFileSync(file, 'utf8').split('\n').filter((l) => l.includes('records list slow'));
  check(lines.length === 1, `exactly one "records list slow" line from the slow request (got ${lines.length})`);
  if (lines.length !== 1) return;
  const raw = lines[0];
  console.log(`slow-line: ${raw}`);
  const line = JSON.parse(raw);
  for (const [k, ok] of Object.entries(SLOW_LINE_ATTRS)) {
    check(k in line && ok(line[k], ctx), `slow line ${k} = ${JSON.stringify(line[k])}`);
  }
  check(line.level === 'WARN' && line.msg === 'records list slow', `slow line level ${line.level}, msg "${line.msg}"`);
  const extra = Object.keys(line).filter((k) => !(k in SLOW_LINE_ATTRS) && !LOGGER_KEYS.includes(k));
  check(extra.length === 0, `slow line has no key beyond SLOW_LINE_ATTRS and the logger's own (${LOGGER_KEYS.join(', ')})${extra.length ? ': ' + extra.join(', ') : ''}`);
  const lower = raw.toLowerCase();
  check(!lower.includes(FIELD.toLowerCase()) && !lower.includes('site_code'), `the field name ${FIELD} appears nowhere in the line`);
  check(!lower.includes(PROBE.toLowerCase()) && !lower.includes('kestrel') && !lower.includes('4417'), `the filter value appears nowhere in the line`);
  check(!lower.includes(fieldId), `the field's registry id appears nowhere in the line`);
}

async function crossTenant(file) {
  // A's probe records, read as A: the ids B must never see.
  const a = await call('admin', 'GET', filterPath(PROBE));
  must(a.status === 200 && a.json.items.length === SEED_N / 20, `admin@tenant-a probe list: HTTP ${a.status}, ${a.json && a.json.items && a.json.items.length} items`);
  const aIds = new Set(a.json.items.map((r) => r.id));
  console.log(`cross-tenant: tenant A has ${aIds.size} probe records`);

  const bType = await call('bob', 'GET', '/api/v1/entity-types/incident');
  must(bType.status === 200, `bob@tenant-b read incident: HTTP ${bType.status}`);
  check(!(FIELD in bType.json.schema.properties), `tenant B's incident (version ${bType.json.version}) has no ${FIELD}: A's publish did not leak`);

  const who = 'bob';
  const user = USERS[who][0];
  const me = await call(who, 'GET', '/api/v1/me');
  must(me.status === 200 && me.json.tenant_id === TENANT_B, `${user} GET /me: HTTP ${me.status}, tenant ${me.json && me.json.tenant_id}`);
  const sd = (me.json.group_paths || []).find((g) => /(^|\/)service-desk$/.test(g.path));
  must(sd, `${user} is not in tenant B's service-desk (run tools/seed.sh)`);
  console.log(`cross-tenant: ${user} is in tenant B, group ${sd.path} (the path alice@tenant-a has in A)`);

  // Control: a record B owns, so an empty list cannot pass by accident.
  const ctl = await call(who, 'POST', '/api/v1/records/incident', { data: { short_description: 'S21b tenant B control', priority: 2, assignment_group: sd.id } });
  must(ctl.status === 201, `${user} create the control incident: HTTP ${ctl.status} ${JSON.stringify(ctl.json)}`);

  const before = coreCounts().counts;
  const r = await call(who, 'GET', filterPath(PROBE));
  const after = coreCounts().counts;
  const items = (r.json && r.json.items) || [];
  check(r.status !== 200 && items.length === 0,
    `${user} filter[${FIELD}]=<probe>: HTTP ${r.status} ${r.json && r.json.code}, ${items.length} items (want refused: B has no such field)`);
  check(!items.some((x) => aIds.has(x.id)) && !JSON.stringify(r.json || '').includes(PROBE), `${user}: none of A's records and not the probe value in the answer`);
  check(after.true === before.true && after.false === before.false,
    `${user}: the refused filter adds no observation (row_acl="true" +${after.true - before.true}, row_acl="false" +${after.false - before.false})`);

  const seen = [];
  let path = '/api/v1/records/incident?limit=100';
  for (let page = 0; path && page < 50; page++) {
    const l = await call(who, 'GET', path);
    must(l.status === 200, `${user} incident list: HTTP ${l.status}`);
    seen.push(...l.json.items);
    path = l.json.next_cursor ? `/api/v1/records/incident?limit=100&cursor=${encodeURIComponent(l.json.next_cursor)}` : null;
  }
  const fromA = seen.filter((x) => aIds.has(x.id) || JSON.stringify(x).includes('S21b seed') || JSON.stringify(x).includes(PROBE));
  check(seen.some((x) => x.id === ctl.json.id) && fromA.length === 0,
    `${user} incident list: ${seen.length} record(s), holds B's control, none of tenant A's ${SEED_N} S21b records`);

  const codes = {};
  for (const id of aIds) {
    const g = await call(who, 'GET', `/api/v1/records/incident/${id}`);
    codes[g.status] = (codes[g.status] || 0) + 1;
  }
  check(Object.keys(codes).length === 1 && codes[404] === aIds.size,
    `${user} GET each of A's ${aIds.size} probe records by id: ${JSON.stringify(codes)} (want all 404)`);

  const lines = readFileSync(file, 'utf8').split('\n').filter((l) => l.includes('records list slow'));
  const tenants = {};
  for (const l of lines) {
    const t = JSON.parse(l).tenant_id;
    tenants[t] = (tenants[t] || 0) + 1;
  }
  check(lines.length >= 1 && Object.keys(tenants).every((t) => t === TENANT_A),
    `the whole nava-core log: ${lines.length} "records list slow" line(s), by tenant_id ${JSON.stringify(tenants)}; none names tenant B`);
  check(!lines.some((l) => l.includes(TENANT_B)), `no slow line carries tenant B's id anywhere`);
}

const [mode, arg] = process.argv.slice(2);
try {
  if (mode === 'setup') await setup();
  else if (mode === 'metric') await metric();
  else if (mode === 'slow-request') await slowRequest();
  else if (mode === 'slow-line') await slowLine(arg);
  else if (mode === 'cross-tenant') await crossTenant(arg);
  else throw new Error('usage: kit.mjs setup | metric | slow-request | slow-line <file> | cross-tenant <file>');
} catch (e) {
  console.log(`FAIL  ${e.message}`);
  process.exit(1);
}
if (failed) { console.log(`s21b ${mode}: ${failed} check(s) FAILED`); process.exit(1); }
console.log(`s21b ${mode}: PASS`);
