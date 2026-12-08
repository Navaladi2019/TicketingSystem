// S24 acceptance (TICK-824): the steps run-kit.sh needs outside Bruno.
//
//   node kit.mjs env <kit-tenants.jsonl>
//     Prints the --env-var arguments of folder S24 (s24_a_* and s24_b_*) from
//     the two lines scripts/acceptance/embedding-tenants.sh printed, Kit A
//     first. One argument per line.
//
//   node kit.mjs group <tenant_id>
//     Creates the Keycloak group /t/<tenant_id>/s24-integration that the
//     operator names when registering kit-backend (the operator route checks
//     that every group exists). Idempotent. Master-realm dev-only admin.
//
//   node kit.mjs register <evidence-dir> <tenant_id> <secret-file>
//     The operator registers kit-backend (kind integration, bound to the
//     tenant and its s24-integration group) through
//     POST /api/v1/operator/embedding-clients (TICK-822), with the same
//     Idempotency-Key and body as Bruno's S24.2, so S24.2 is its replay.
//     The one-time client_secret is written to <secret-file> only (lib/s24.js
//     reads it); <evidence-dir>/register.json has the request and the answer
//     with the secret replaced by "(redacted)".
//
// Ports come from the same variables as the compose file and api-test.sh.
// Only dev-only credentials of docs/acceptance/guide/bruno/environments/local.bru.
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { dirname, join } from 'node:path';

const [mode, ...args] = process.argv.slice(2);
const KC = `http://127.0.0.1:${process.env.KEYCLOAK_PORT || 18081}`;
const ONBOARD = `http://127.0.0.1:${process.env.ACCEPT_ONBOARD_PORT || 18082}`;
const CLIENT = 'kit-backend';
const GROUP = 's24-integration';

// Must equal the body of S24.2 in docs/acceptance/guide/build/kits_s24.py.
const registration = (tenant) => ({
  client_id: CLIENT,
  display_name: 'S24 kit host backend',
  kind: 'integration',
  tenant_id: tenant,
  groups: [`/t/${tenant}/${GROUP}`],
  redirect_uris: [],
  web_origins: [],
});

function env(file) {
  const lines = readFileSync(file, 'utf8').split('\n').filter((l) => l.trim() !== '').map((l) => JSON.parse(l));
  if (lines.length !== 2) throw new Error(`${file}: want 2 fixture lines (Kit A, Kit B), got ${lines.length}`);
  const out = [];
  lines.forEach((t, i) => {
    const x = i === 0 ? 'a' : 'b';
    const want = `admin@kit-${x}.test`;
    if (t.admin_user !== want) throw new Error(`${file}: line ${i + 1} is ${t.admin_user}, want ${want}`);
    const vars = { tenant: t.tenant_id, admin: t.admin_user, password: t.password, alias: t.organization_alias, hint: t.idp_hint };
    for (const [k, v] of Object.entries(vars)) {
      if (!v || /\s/.test(v)) throw new Error(`${file}: line ${i + 1} has no usable ${k}`);
      out.push('--env-var', `s24_${x}_${k}=${v}`);
    }
  });
  process.stdout.write(out.join('\n') + '\n');
}

async function token(realm, form) {
  const r = await fetch(`${KC}/realms/${realm}/protocol/openid-connect/token`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body: new URLSearchParams(form),
  });
  if (r.status !== 200) throw new Error(`token (${realm}, ${form.client_id}): HTTP ${r.status}`);
  return (await r.json()).access_token;
}

async function group(tenant) {
  const tok = await token('master', {
    grant_type: 'password', client_id: 'admin-cli',
    username: process.env.KEYCLOAK_ADMIN || 'admin', password: process.env.KEYCLOAK_ADMIN_PASSWORD || 'dev-only-admin',
  });
  const h = { Authorization: 'Bearer ' + tok, 'Content-Type': 'application/json' };
  const root = await fetch(`${KC}/admin/realms/nava/group-by-path/t/${tenant}`, { headers: h });
  if (root.status !== 200) throw new Error(`group /t/${tenant}: HTTP ${root.status}`);
  const { id } = await root.json();
  const r = await fetch(`${KC}/admin/realms/nava/groups/${id}/children`, { method: 'POST', headers: h, body: JSON.stringify({ name: GROUP }) });
  if (r.status !== 201 && r.status !== 409) throw new Error(`create /t/${tenant}/${GROUP}: HTTP ${r.status} ${(await r.text()).slice(0, 200)}`);
  console.log(`s24: group /t/${tenant}/${GROUP} ${r.status === 201 ? 'created' : 'already there'}`);
}

async function register(dir, tenant, secretFile) {
  const tok = await token('nava', {
    grant_type: 'password', client_id: 'nava-operator-cli', scope: 'openid',
    username: 'operator@nava.test', password: 'dev-only-operator',
  });
  const body = registration(tenant);
  const headers = { 'Content-Type': 'application/json', 'Idempotency-Key': 's24-kit-backend' };
  const r = await fetch(`${ONBOARD}/api/v1/operator/embedding-clients`, {
    method: 'POST', headers: { ...headers, Authorization: 'Bearer ' + tok }, body: JSON.stringify(body),
  });
  const text = await r.text();
  let out = text;
  try { out = JSON.parse(text); } catch { /* not JSON */ }
  const secret = out && typeof out === 'object' ? out.client_secret : undefined;
  if (secret) {
    mkdirSync(dirname(secretFile), { recursive: true });
    writeFileSync(secretFile, secret + '\n', { mode: 0o600 });
    out = { ...out, client_secret: '(redacted)' };
  }
  writeFileSync(join(dir, 'register.json'), JSON.stringify({
    request: { method: 'POST', path: '/api/v1/operator/embedding-clients', headers, body },
    response: { status: r.status, request_id: r.headers.get('x-request-id'), cache_control: r.headers.get('cache-control'), body: out },
  }, null, 2) + '\n');
  if (r.status !== 201) throw new Error(`register ${CLIENT}: HTTP ${r.status} ${text.slice(0, 300)}`);
  if (!secret) throw new Error(`register ${CLIENT}: the first 201 has no client_secret`);
  if (!/no-store/.test(r.headers.get('cache-control') || '')) throw new Error(`register ${CLIENT}: the 201 with the secret has no Cache-Control: no-store`);
  console.log(`s24: ${CLIENT} registered (HTTP 201 with a one-time secret, request ${r.headers.get('x-request-id')})`);
}

if (mode === 'env' && args[0]) {
  env(args[0]);
} else if (mode === 'group' && args[0]) {
  await group(args[0]);
} else if (mode === 'register' && args.length === 3) {
  await register(...args);
} else {
  console.error('usage: node kit.mjs env <kit-tenants.jsonl> | group <tenant_id> | register <evidence-dir> <tenant_id> <secret-file>');
  process.exit(2);
}
