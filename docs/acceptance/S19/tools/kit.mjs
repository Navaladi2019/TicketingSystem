// S19 acceptance (TICK-683): the step run-kit.sh needs outside Bruno.
//
//   node kit.mjs setup <evidence-dir>
//     In tenants A and B, the tenant admin creates the ticket type `visa`
//     (prefix VISA) whose `branch` property is a required, immutable enum
//     (bangalore, delhi, chennai), on the default numbering, and gives it an
//     access policy: the tenant's admins and service-desk groups read and
//     write (group ids from the default incident ACL). Writes
//     <evidence-dir>/setup.json and <evidence-dir>/setup.env (tenant A's
//     group ids for Bruno, no credentials).
//
// admin@tenant-b.test is seeded by the S18 helper (kit.mjs admin-b, me-b).
// Ports come from the same variables as the compose file and api-test.sh.
// Only dev-only seed users (docs/acceptance/guide/bruno/environments/local.bru).
import { writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { randomUUID } from 'node:crypto';

const [mode, dir] = process.argv.slice(2);
const CORE = `http://127.0.0.1:${process.env.NAVA_CORE_PORT || 18080}`;
const KC = `http://127.0.0.1:${process.env.KEYCLOAK_PORT || 18081}`;
const USERS = {
  admin_a: ['admin@tenant-a.test', 'dev-only-admin-a'],
  admin_b: ['admin@tenant-b.test', 'dev-only-admin-b'],
};

// Must equal kits_s19.py definition(): the Bruno folder links the format with
// the same definition.
const DEFINITION = {
  schema: {
    $schema: 'https://json-schema.org/draft/2020-12/schema',
    type: 'object',
    additionalProperties: false,
    required: ['short_description', 'state', 'branch'],
    properties: {
      short_description: { type: 'string', minLength: 1, maxLength: 160 },
      state: { type: 'string', enum: ['new', 'closed'], default: 'new' },
      branch: { type: 'string', enum: ['bangalore', 'delhi', 'chennai'], 'x-nava-immutable': true },
      note: { type: 'string', maxLength: 200 },
    },
  },
  fixed_columns: { state: 'state' },
  states: { initial: 'new', states: ['new', 'closed'], transitions: [{ from: 'new', to: 'closed' }] },
};

async function token(who) {
  const [username, password] = USERS[who];
  const r = await fetch(`${KC}/realms/nava/protocol/openid-connect/token`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body: new URLSearchParams({ grant_type: 'password', client_id: 'nava-web', scope: 'openid', username, password }),
  });
  if (r.status !== 200) throw new Error(`sign-in ${who}: HTTP ${r.status}`);
  return (await r.json()).access_token;
}

// One Idempotency-Key per call; a 429 or 503 is sent again with the same key
// after its Retry-After, up to 10 times.
async function call(tok, method, path, body, headers = {}) {
  const key = `s19-kit-${randomUUID()}`;
  for (let attempt = 1; ; attempt++) {
    const r = await fetch(CORE + path, {
      method,
      headers: { Authorization: 'Bearer ' + tok, 'Content-Type': 'application/json', 'Idempotency-Key': key, ...headers },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    const text = await r.text();
    if ((r.status === 429 || r.status === 503) && attempt < 10) {
      await new Promise((ok) => setTimeout(ok, 1000 * Number(r.headers.get('Retry-After') || 1)));
      continue;
    }
    let json = null;
    try { json = JSON.parse(text); } catch { /* not JSON */ }
    return { status: r.status, body: json ?? text };
  }
}

function must(r, want, what) {
  if (!want.includes(r.status)) throw new Error(`${what}: HTTP ${r.status} ${JSON.stringify(r.body)}`);
  return r.body;
}

// The tenant's admins and service-desk groups, from its default incident ACL
// (format 2: policies default_admins and default_service_desk, member_of).
async function groups(tok) {
  const inc = must(await call(tok, 'GET', '/api/v1/entity-types/incident/access'), [200], 'incident ACL');
  const of = (name) => {
    const p = (inc.rules.policies || []).find((x) => x.name === name);
    const m = JSON.stringify(p || {}).match(/"member_of":\{"groups":\["([0-9a-f-]{36})"/);
    return m && m[1];
  };
  const g = { admins: of('default_admins'), service_desk: of('default_service_desk') };
  if (!g.admins) throw new Error('no admins group in the default incident ACL');
  return g;
}

// A format-2 policy letting a group read and write.
const policy = (name, group) => ({ name, ops: ['read', 'write'], when: { all: [{ any: [{ member_of: { groups: [group] } }] }] } });

async function visa(who) {
  const tok = await token(who);
  const g = await groups(tok);
  must(await call(tok, 'POST', '/api/v1/entity-types', { key: 'visa', name: 'Visa application', number_prefix: 'VISA', definition: DEFINITION }), [201], `${who}: create visa`);
  const acl = must(await call(tok, 'PUT', '/api/v1/entity-types/visa/access', {
    rules: {
      format: 2,
      conditions: [],
      policies: [policy('s19_admins', g.admins), ...(g.service_desk ? [policy('s19_service_desk', g.service_desk)] : [])],
    },
  }, { 'If-Match': 'W/"0"' }), [200], `${who}: visa ACL`);
  return { groups: g, acl_version: acl.version };
}

if (mode === 'setup') {
  const a = await visa('admin_a');
  if (!a.groups.service_desk) throw new Error('tenant A has no service-desk group');
  const b = await visa('admin_b');
  writeFileSync(join(dir, 'setup.json'), JSON.stringify({
    step: 'kit.mjs setup: type visa (prefix VISA, branch required + x-nava-immutable + enum) and its ACL in tenants A and B',
    definition: DEFINITION, tenant_a: a, tenant_b: b,
  }, null, 2) + '\n');
  writeFileSync(join(dir, 'setup.env'), `s19_admins=${a.groups.admins}\ns19_service_desk=${a.groups.service_desk}\n`);
  console.log('s19: visa created in tenants A and B');
} else {
  console.error('usage: node kit.mjs setup <evidence-dir>');
  process.exit(2);
}
