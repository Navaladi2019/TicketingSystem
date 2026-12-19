// S55 acceptance kit (TICK-1429): what the browser journeys need on top of the S53 seed.
// Tenant `acme` is tenant A of docs/acceptance/guide/tools/seed.sh; Bob, HR and Contractors come from
// docs/acceptance/S53/tools/setup.mjs (run-seed.sh runs that first).
//
//   node seed.mjs layout   (before setup.mjs data, which turns the two-person rule on)
//     Alice adds device_name and device_type to the incident type and lets a requester fill them in on a new
//     ticket, for steps 3 and 4. Idempotent.
//
//   node seed.mjs canary   (after setup.mjs data, which adds `salary`)
//     Alice files three tickets whose salary is the canary number (her own, one for Rita and one for Hanna), then
//     masks `salary` from everyone but HR (a narrowing publish, so it goes live at once). The browser checks fail if
//     that number is ever in a response or on a page, except for Hanna, who is in HR. Idempotent.
import { randomUUID } from 'node:crypto';

const CORE = `http://127.0.0.1:${process.env.NAVA_CORE_PORT || 18080}`;
const KC = `http://127.0.0.1:${process.env.KEYCLOAK_PORT || 18081}`;
export const CANARY_SALARY = 424242;

async function token(form) {
  const r = await fetch(`${KC}/realms/nava/protocol/openid-connect/token`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body: new URLSearchParams({ grant_type: 'password', client_id: 'nava-test', scope: 'openid', ...form }),
  });
  if (r.status !== 200) throw new Error(`sign-in ${form.username}: HTTP ${r.status}`);
  return (await r.json()).access_token;
}

const alice = await token({ username: 'admin@tenant-a.test', password: 'dev-only-admin-a' });
async function call(method, path, body, headers = {}) {
  const r = await fetch(CORE + path, {
    method,
    headers: { Authorization: 'Bearer ' + alice, 'Content-Type': 'application/json', ...(method === 'GET' ? {} : { 'Idempotency-Key': `s55-${randomUUID()}` }), ...headers },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await r.text();
  let json = null;
  try { json = JSON.parse(text); } catch { /* empty */ }
  return { status: r.status, body: json ?? text };
}
function must(r, want, what) {
  if (!want.includes(r.status)) throw new Error(`${what}: HTTP ${r.status} ${JSON.stringify(r.body)}`);
  return r.body;
}

const me = async (username, password) => {
  const r = await fetch(`${CORE}/api/v1/me`, { headers: { Authorization: 'Bearer ' + (await token({ username, password })) } });
  if (r.status !== 200) throw new Error(`GET me as ${username}: HTTP ${r.status}`);
  return (await r.json()).user_id;
};

// Before the two-person rule is on: widening what a requester may write would need Bob.
async function layout() {
  const type = must(await call('GET', '/api/v1/entity-types/incident'), [200], 'the incident type');
  if (!type.schema.properties.device_name) {
    const schema = { ...type.schema, properties: { ...type.schema.properties,
      device_name: { type: 'string', title: 'Device name', maxLength: 100 },
      device_type: { type: 'string', title: 'Device type', enum: ['laptop', 'phone', 'printer'] } } };
    must(await call('POST', '/api/v1/entity-types/incident/versions', { definition: { schema, fixed_columns: type.fixed_columns, states: type.states } }), [201], 'add the device fields');
  }
  const access = must(await call('GET', '/api/v1/entity-types/incident/access'), [200], 'read the access policy');
  const rule = access.rules.policies.find((p) => p.name === 'default_requester_new');
  if (!rule) throw new Error('no rule default_requester_new on incident');
  const missing = ['device_name', 'device_type'].filter((f) => !rule.fields.includes(f));
  if (missing.length > 0) {
    rule.fields.push(...missing);
    must(await call('PUT', '/api/v1/entity-types/incident/access', { rules: access.rules, masks: access.masks }, { 'If-Match': `W/"${access.version}"` }), [200], 'let a requester fill in the device fields');
  }
  console.log('s55: incident has device_name and device_type, and a requester may fill them in');
}

async function canary() {
  const hr = must(await call('GET', '/api/v1/groups?q=HR'), [200], 'find HR').items.find((g) => g.path === '/HR');
  if (!hr) throw new Error('no group /HR: run docs/acceptance/S53/tools/setup.mjs users and a group sync first');

  // The tickets first: once the mask is on, Alice may not write a salary either (422 field_not_writable).
  const items = must(await call('GET', '/api/v1/records/incident?limit=100'), [200], 'list the tickets').items;
  const tickets = [
    ['S55 canary ticket', {}],
    ['S55 canary ticket (Rita)', { requester: await me('requester-emea@tenant-a.test', 'dev-only-requester-emea'), device_name: 'LT-0001' }],
    ['S55 canary ticket (Hanna)', { requester: await me('hr@tenant-a.test', 'dev-only-hr') }],
  ];
  for (const [short_description, more] of tickets) {
    if (items.some((i) => i.data.short_description === short_description)) continue;
    const made = must(await call('POST', '/api/v1/records/incident', { data: { short_description, salary: CANARY_SALARY, ...more } }), [201], `create "${short_description}"`);
    if (made.data.salary !== CANARY_SALARY) throw new Error(`"${short_description}" was stored without the canary salary`);
  }
  console.log(`s55: three tickets carry the canary salary ${CANARY_SALARY}`);

  const access = must(await call('GET', '/api/v1/entity-types/incident/access'), [200], 'read the access policy');
  if (!access.masks.some((m) => m.field === 'salary')) {
    const who = { groups: [hr.id], users: [] };
    must(await call('PUT', '/api/v1/entity-types/incident/access',
      { rules: access.rules, masks: [...access.masks, { field: 'salary', read: who, write: who }] },
      { 'If-Match': `W/"${access.version}"` }), [200], 'mask salary');
  }
  console.log('s55: salary is masked from everyone but HR');
}

const mode = process.argv[2];
if (mode === 'layout') await layout();
else if (mode === 'canary') await canary();
else {
  console.error('usage: node seed.mjs layout | canary');
  process.exit(2);
}
