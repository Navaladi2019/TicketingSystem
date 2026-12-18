// S53 acceptance kit (TICK-1422): what run-kit.sh needs before the Bruno folder.
// Tenant `acme` is tenant A of docs/acceptance/guide/tools/seed.sh.
//
//   node setup.mjs users
//     Keycloak: Bob (a second admin of acme), an HR person and a contractor,
//     and the groups HR and Contractors. run-kit.sh then runs one group sync.
//     Also the admin of tenant B, for the cross-tenant requests.
//     Dev-only passwords. Idempotent.
//
//   node setup.mjs data
//     Alice adds the property `salary` to the incident type and turns the
//     two-person rule on (seed.sh leaves it off). Idempotent.
import { randomUUID } from 'node:crypto';

const CORE = `http://127.0.0.1:${process.env.NAVA_CORE_PORT || 18080}`;
const KC = `http://127.0.0.1:${process.env.KEYCLOAK_PORT || 18081}`;
const A = '00000000-0000-4000-8000-0000000000a1';
const B = '00000000-0000-4000-8000-0000000000b1';

async function token(realm, form) {
  const r = await fetch(`${KC}/realms/${realm}/protocol/openid-connect/token`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body: new URLSearchParams({ grant_type: 'password', ...form }),
  });
  if (r.status !== 200) throw new Error(`sign-in ${form.username}: HTTP ${r.status}`);
  return (await r.json()).access_token;
}

async function send(url, tok, method, body, headers = {}) {
  const r = await fetch(url, {
    method,
    headers: { Authorization: 'Bearer ' + tok, 'Content-Type': 'application/json', ...headers },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await r.text();
  let json = null;
  try { json = JSON.parse(text); } catch { /* empty */ }
  return { status: r.status, etag: r.headers.get('etag'), body: json ?? text };
}

function must(r, want, what) {
  if (!want.includes(r.status)) throw new Error(`${what}: HTTP ${r.status} ${JSON.stringify(r.body)}`);
  return r.body;
}

async function users() {
  const tok = await token('master', {
    client_id: 'admin-cli',
    username: process.env.KEYCLOAK_ADMIN || 'admin', password: process.env.KEYCLOAK_ADMIN_PASSWORD || 'dev-only-admin',
  });
  const kc = (method, path, body) => send(`${KC}/admin/realms/nava${path}`, tok, method, body);

  const root = must(await kc('GET', `/group-by-path/t/${A}`), [200], `group /t/${A}`);
  for (const name of ['HR', 'Contractors']) {
    must(await kc('POST', `/groups/${root.id}/children`, { name }), [201, 409], `create group ${name}`);
  }
  const people = [
    ['admin2@tenant-a.test', 'dev-only-admin2', 'Bob', 'admins'],
    ['hr@tenant-a.test', 'dev-only-hr', 'Hanna', 'HR'],
    ['contractor@tenant-a.test', 'dev-only-contractor', 'Carl', 'Contractors'],
  ];
  for (const [username, password, firstName, group] of people) {
    const find = async () => must(await kc('GET', `/users?username=${encodeURIComponent(username)}&exact=true`), [200], `find ${username}`)[0];
    let user = await find();
    if (!user) {
      must(await kc('POST', '/users', {
        username, email: username, emailVerified: true, firstName, lastName: 'Acme', enabled: true,
        credentials: [{ type: 'password', value: password, temporary: false }],
      }), [201], `create ${username}`);
      user = await find();
    }
    // Organization membership gives the token acme's organization claim.
    must(await kc('POST', `/organizations/${A}/members`, user.id), [201, 204, 409], `${username}: organization`);
    const g = must(await kc('GET', `/group-by-path/t/${A}/${group}`), [200], `group ${group}`);
    must(await kc('PUT', `/users/${user.id}/groups/${g.id}`), [204], `${username}: group ${group}`);
    console.log(`s53: ${username} is in /${group}`);
  }

  // The admin of tenant B, for the cross-tenant requests (36, 43): an admin
  // of B is past B's admin check, so only tenant isolation can stop them.
  const [bUser, bPassword] = ['admin@tenant-b.test', 'dev-only-admin-b'];
  const findB = async () => must(await kc('GET', `/users?username=${encodeURIComponent(bUser)}&exact=true`), [200], `find ${bUser}`)[0];
  let ub = await findB();
  if (!ub) {
    must(await kc('POST', '/users', {
      username: bUser, email: bUser, emailVerified: true, firstName: 'Admin', lastName: 'B', enabled: true,
      credentials: [{ type: 'password', value: bPassword, temporary: false }],
    }), [201], `create ${bUser}`);
    ub = await findB();
  }
  must(await kc('POST', `/organizations/${B}/members`, ub.id), [201, 204, 409], `${bUser}: organization`);
  const gb = must(await kc('GET', `/group-by-path/t/${B}/admins`), [200], 'group admins of tenant B');
  must(await kc('PUT', `/users/${ub.id}/groups/${gb.id}`), [204], `${bUser}: admins of tenant B`);
  console.log(`s53: ${bUser} is an admin of tenant B`);
}

async function data() {
  const alice = await token('nava', { client_id: 'nava-test', scope: 'openid', username: 'admin@tenant-a.test', password: 'dev-only-admin-a' });
  const call = (method, path, body, headers = {}) =>
    send(CORE + path, alice, method, body, { ...(method === 'GET' ? {} : { 'Idempotency-Key': `s53-${randomUUID()}` }), ...headers });

  const type = must(await call('GET', '/api/v1/entity-types/incident'), [200], 'the incident type');
  if (!type.schema.properties.salary) {
    const schema = { ...type.schema, properties: { ...type.schema.properties, salary: { type: 'integer', title: 'Salary' } } };
    const definition = { schema, fixed_columns: type.fixed_columns, states: type.states };
    must(await call('POST', '/api/v1/entity-types/incident/versions', { definition }), [201], 'add salary to incident');
  }
  console.log('s53: incident has the property salary');

  const path = '/api/v1/tenant/settings/access-two-person';
  const setting = await call('GET', path);
  must(setting, [200], 'read the two-person setting');
  if (!setting.body.enabled) {
    must(await call('PUT', path, { enabled: true }, { 'If-Match': setting.etag }), [200], 'turn the two-person rule on');
  }
  console.log('s53: the two-person rule is on for acme');
}

const mode = process.argv[2];
if (mode === 'users') await users();
else if (mode === 'data') await data();
else {
  console.error('usage: node setup.mjs users | data');
  process.exit(2);
}
