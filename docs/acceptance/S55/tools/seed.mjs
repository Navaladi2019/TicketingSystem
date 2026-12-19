// S55 acceptance kit (TICK-1429): what the browser journeys need on top of the S53 seed.
// Tenant `acme` is tenant A of docs/acceptance/guide/tools/seed.sh; Bob, HR and Contractors come from
// docs/acceptance/S53/tools/setup.mjs (run-seed.sh runs that first).
//
//   node seed.mjs
//     Alice files one ticket whose salary is the canary number, then masks the new `salary` property from everyone
//     but HR (a narrowing publish, so it goes live at once). The browser checks fail if that number is ever
//     in a response the Access tab, the request screens or the setting screen load. Idempotent.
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

const hr = must(await call('GET', '/api/v1/groups?q=HR'), [200], 'find HR').items.find((g) => g.path === '/HR');
if (!hr) throw new Error('no group /HR: run docs/acceptance/S53/tools/setup.mjs users and a group sync first');

// The ticket first: once the mask is on, Alice, who is not in HR, may not write a salary either (422 field_not_writable).
const list = must(await call('GET', '/api/v1/records/incident?filter%5Bshort_description%5D=S55%20canary%20ticket'), [200, 400], 'find the canary ticket');
if (!Array.isArray(list.items) || list.items.length === 0) {
  must(await call('POST', '/api/v1/records/incident', { data: { short_description: 'S55 canary ticket', salary: CANARY_SALARY } }), [201], 'create the canary ticket');
}
console.log(`s55: a ticket carries the canary salary ${CANARY_SALARY}`);

const access = must(await call('GET', '/api/v1/entity-types/incident/access'), [200], 'read the access policy');
if (!access.masks.some((m) => m.field === 'salary')) {
  const who = { groups: [hr.id], users: [] };
  must(await call('PUT', '/api/v1/entity-types/incident/access',
    { rules: access.rules, masks: [...access.masks, { field: 'salary', read: who, write: who }] },
    { 'If-Match': `W/"${access.version}"` }), [200], 'mask salary');
}
console.log('s55: salary is masked from everyone but HR');
