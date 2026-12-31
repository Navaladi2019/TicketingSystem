// S87 acceptance kit (TICK-1961): what scripts/acceptance/s87.sh needs beside the browser. Dev-only users of a local stack.
//
//   node kit.mjs team             Keycloak: the group Network of tenant A. Idempotent; a group sync makes it known.
//   node kit.mjs types <run>      Tenant A: one ticket type per check, "S87 <check> <run>", with the incident template's
//                                 schema and the incident type's access policy.
//   node kit.mjs steps <file>     The steps of a definition (an answer of GET /workflow-definitions/{key}) as one line,
//                                 in the order a run takes them, with keys replaced by numbers: two workflows that do the
//                                 same print the same.
import { randomUUID } from 'node:crypto';
import { readFileSync } from 'node:fs';

const CORE = `http://127.0.0.1:${process.env.NAVA_CORE_PORT || 18080}`;
const KC = `http://127.0.0.1:${process.env.KEYCLOAK_PORT || 18081}`;
const A = '00000000-0000-4000-8000-0000000000a1';
const CHECKS = ['draw', 'keys', 'problems', 'shared', 'switch', 'phone', 'isolation'];

async function send(url, token, method, body, headers = {}) {
  const r = await fetch(url, {
    method,
    headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json', ...headers },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await r.text();
  let parsed = text;
  try { parsed = JSON.parse(text); } catch { /* an empty answer */ }
  return { status: r.status, body: parsed };
}

function must(r, want, what) {
  if (!want.includes(r.status)) throw new Error(`${what}: HTTP ${r.status} ${JSON.stringify(r.body)}`);
  return r.body;
}

async function signIn(realm, form) {
  const r = await fetch(`${KC}/realms/${realm}/protocol/openid-connect/token`, { method: 'POST', body: new URLSearchParams({ grant_type: 'password', ...form }) });
  if (r.status !== 200) throw new Error(`sign-in ${form.username}: HTTP ${r.status}`);
  return (await r.json()).access_token;
}

async function team() {
  const token = await signIn('master', {
    client_id: 'admin-cli', username: process.env.KEYCLOAK_ADMIN || 'admin', password: process.env.KEYCLOAK_ADMIN_PASSWORD || 'dev-only-admin',
  });
  const parent = must(await send(`${KC}/admin/realms/nava/group-by-path/t/${A}`, token, 'GET'), [200], `group /t/${A}`);
  // 409: it is there already.
  must(await send(`${KC}/admin/realms/nava/groups/${parent.id}/children`, token, 'POST', { name: 'Network' }), [201, 409], 'create the group Network');
}

async function types(run) {
  if (!/^[0-9a-f]{8}$/.test(run ?? '')) throw new Error('types needs the run id, 8 hex digits');
  const token = await signIn('nava', { client_id: 'nava-test', scope: 'openid', username: 'admin@tenant-a.test', password: 'dev-only-admin-a' });
  const api = (method, path, body, headers = {}) =>
    send(`${CORE}/api/v1${path}`, token, method, body, { ...(method === 'GET' ? {} : { 'Idempotency-Key': `s87-${randomUUID()}` }), ...headers });
  // The template, not the live type: an earlier stack case may have added fields to that.
  const { schema, fixed_columns, states } = JSON.parse(readFileSync(new URL('../../../../internal/metadata/templates/incident.json', import.meta.url), 'utf8'));
  const access = must(await api('GET', '/entity-types/incident/access'), [200], 'the access policy of incident');
  const masks = (access.masks ?? []).filter((m) => m.field in schema.properties);
  const letters = run.slice(0, 5).replace(/[0-9a-f]/g, (c) => 'ABCDEFGHIJKLMNOP'[parseInt(c, 16)]);
  for (const [i, check] of CHECKS.entries()) {
    const key = `s87_${check}_${run}`;
    const type = { key, name: `S87 ${check} ${run}`, number_prefix: `${letters}${'QRSTUVW'[i]}`, definition: { schema, fixed_columns, states } };
    must(await api('POST', '/entity-types', type), [201], `create the type ${key}`);
    must(await api('PUT', `/entity-types/${key}/access`, { rules: access.rules, masks }, { 'If-Match': 'W/"0"' }), [200], `the access policy of ${key}`);
  }
}

function steps(file) {
  const { body } = JSON.parse(readFileSync(file, 'utf8'));
  const byKey = new Map(body.steps.map((s) => [s.key, s]));
  const number = new Map();
  const todo = [body.start];
  // Every string that is a step's key, outside the values a step writes, is a way out.
  const ways = (v, name) => (name === 'set' || name === 'value' || name === 'key' ? [] : typeof v === 'string' ? (byKey.has(v) ? [v] : []) : v && typeof v === 'object' ? Object.keys(v).sort().flatMap((k) => ways(v[k], k)) : []);
  while (todo.length > 0) {
    const key = todo.shift();
    if (number.has(key) || !byKey.has(key)) continue;
    number.set(key, number.size + 1);
    todo.push(...ways(byKey.get(key)));
  }
  const plain = (v, name) => {
    if (name === 'set' || name === 'value') return v && typeof v === 'object' && !Array.isArray(v) ? Object.fromEntries(Object.entries(v).sort()) : v;
    if (typeof v === 'string') return number.has(v) ? number.get(v) : v;
    if (Array.isArray(v)) return v.map((x) => plain(x));
    return v && typeof v === 'object' ? Object.fromEntries(Object.keys(v).sort().map((k) => [k, plain(v[k], k)])) : v;
  };
  const ordered = [...body.steps].sort((x, y) => (number.get(x.key) ?? Infinity) - (number.get(y.key) ?? Infinity));
  process.stdout.write(JSON.stringify({ on: body.trigger.on, steps: ordered.map((s) => plain(s)) }));
}

const [mode, arg] = process.argv.slice(2);
if (mode === 'team') await team();
else if (mode === 'types') await types(arg);
else if (mode === 'steps') steps(arg);
else {
  console.error('usage: node kit.mjs team | types <run> | steps <file>');
  process.exit(2);
}
