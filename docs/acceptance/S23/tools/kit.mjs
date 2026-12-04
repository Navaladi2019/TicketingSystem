// S23 acceptance (TICK-819): the two steps run-kit.sh needs outside Bruno.
//
//   node kit.mjs env <kit-tenants.jsonl>
//     Prints the --env-var arguments of folder S23 (s23_a_* and s23_b_*) from
//     the two lines scripts/acceptance/embedding-tenants.sh printed, Kit A
//     first. One argument per line.
//
//   node kit.mjs register <evidence-dir>
//     The operator registers the kit's host app kit-host through
//     POST /api/v1/operator/embedding-clients (TICK-814, P8-09) with the same
//     Idempotency-Key and body as Bruno's S23.2, so S23.2 is its replay.
//     run-kit.sh counts the kit tenants' audit_log rows around this call
//     (ADR-004-A3 PA-5). Writes <evidence-dir>/register.json (request and
//     answer, no token).
//
// Ports come from the same variables as the compose file and api-test.sh.
// Only the dev-only operator of docs/acceptance/guide/bruno/environments/local.bru.
import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

const [mode, arg] = process.argv.slice(2);
const KC = `http://127.0.0.1:${process.env.KEYCLOAK_PORT || 18081}`;
const ONBOARD = `http://127.0.0.1:${process.env.ACCEPT_ONBOARD_PORT || 18082}`;

// Must equal the body of S23.2 in docs/acceptance/guide/build/kits_s23.py.
const REGISTRATION = {
  client_id: 'kit-host',
  display_name: 'S23 kit host app',
  kind: 'browser',
  redirect_uris: ['https://host-a.example/cb', 'https://host-b.example/cb'],
  web_origins: ['https://host-a.example', 'https://host-b.example'],
};

function env(file) {
  const lines = readFileSync(file, 'utf8').split('\n').filter((l) => l.trim() !== '').map((l) => JSON.parse(l));
  if (lines.length !== 2) throw new Error(`${file}: want 2 fixture lines (Kit A, Kit B), got ${lines.length}`);
  const out = [];
  lines.forEach((t, i) => {
    const x = i === 0 ? 'a' : 'b';
    const want = `admin@kit-${x}.test`;
    if (t.admin_user !== want) throw new Error(`${file}: line ${i + 1} is ${t.admin_user}, want ${want}`);
    const vars = {
      tenant: t.tenant_id, admin: t.admin_user, agent: t.agent_user, password: t.password,
      alias: t.organization_alias, hint: t.idp_hint,
    };
    for (const [k, v] of Object.entries(vars)) {
      if (!v || /\s/.test(v)) throw new Error(`${file}: line ${i + 1} has no usable ${k}`);
      out.push('--env-var', `s23_${x}_${k}=${v}`);
    }
  });
  process.stdout.write(out.join('\n') + '\n');
}

async function register(dir) {
  const t = await fetch(`${KC}/realms/nava/protocol/openid-connect/token`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body: new URLSearchParams({
      grant_type: 'password', client_id: 'nava-operator-cli', scope: 'openid',
      username: 'operator@nava.test', password: 'dev-only-operator',
    }),
  });
  if (t.status !== 200) throw new Error(`operator sign-in: HTTP ${t.status}`);
  const tok = (await t.json()).access_token;
  const headers = { 'Content-Type': 'application/json', 'Idempotency-Key': 's23-kit-host' };
  const r = await fetch(`${ONBOARD}/api/v1/operator/embedding-clients`, {
    method: 'POST', headers: { ...headers, Authorization: 'Bearer ' + tok }, body: JSON.stringify(REGISTRATION),
  });
  const text = await r.text();
  let body = text;
  try { body = JSON.parse(text); } catch { /* not JSON */ }
  writeFileSync(join(dir, 'register.json'), JSON.stringify({
    request: { method: 'POST', path: '/api/v1/operator/embedding-clients', headers, body: REGISTRATION },
    response: { status: r.status, request_id: r.headers.get('x-request-id'), body },
  }, null, 2) + '\n');
  if (r.status !== 201) throw new Error(`register kit-host: HTTP ${r.status} ${text.slice(0, 300)}`);
  console.log(`s23: kit-host registered (HTTP ${r.status}, request ${r.headers.get('x-request-id')})`);
}

if (mode === 'env' && arg) {
  env(arg);
} else if (mode === 'register' && arg) {
  await register(arg);
} else {
  console.error('usage: node kit.mjs env <kit-tenants.jsonl> | register <evidence-dir>');
  process.exit(2);
}
