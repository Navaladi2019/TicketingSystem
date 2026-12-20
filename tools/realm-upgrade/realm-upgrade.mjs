// Realm upgrade step (TICK-1277). Keycloak imports realm-nava.json only into a
// realm that does not exist yet (deploy/compose/README.md), so a stack
// upgraded from an older build keeps its old realm. This makes the existing
// realm match the shipped file for what S23 (TICK-814) changed, through the
// admin API, reading the delta from the file itself (no second copy):
//
//   1. the realm-management client roles the file gives
//      service-account-nava-onboarding (S23: create-client, view-clients;
//      without them POST /api/v1/operator/embedding-clients answers 500);
//   2. the realm's ClientRegistrationPolicy components, matched by name and
//      subType: an existing one gets the file's config, a missing one is
//      created.
//
// and what ADR-013 D3 (TICK-1374) changed:
//
//   3. the realm's refresh rotation and session limits;
//   4. nava-web: PKCE S256 required, password grant off;
//   5. every public host client the platform registered (attribute
//      nava.registered) requires PKCE S256. nava-core cannot do this: its
//      onboarding account may create clients, never edit them.
//
// and what ADR-016 D12 (S67) changed, only when run with --remove-operators:
//
//   6. removes the operator role, user, clients, audience scope and sign-in
//      flow from the customers' realm. Operators sign in at the realm
//      nava-operators now. It refuses, and changes nothing, unless that realm
//      exists. Run it after the new realm is imported and the operators are
//      moved (docs/operator/operators-realm.md).
//
// It does not create the dev-only nava-test client (recreate a dev stack's
// volumes for it) and does not write redirect URIs.
//
// It only adds and aligns; it removes nothing, except step 6 when asked. Idempotent: a second run, or a
// run on a fresh realm, prints "no changes" and writes nothing.
//
// Run it once after upgrading to S23, before operators register host apps:
//   KEYCLOAK_ADMIN_PASSWORD=... node tools/realm-upgrade/realm-upgrade.mjs
// Environment: KEYCLOAK_URL (default http://127.0.0.1:18081, or
// KEYCLOAK_PORT), KEYCLOAK_ADMIN (default admin), KEYCLOAK_ADMIN_PASSWORD
// (required), REALM_FILE (default deploy/compose/keycloak/import/realm-nava.json),
// REALM (default: the file's realm), OPERATORS_REALM (default nava-operators). Exit 0 on success, 1 on any failure.
import { readFileSync } from 'node:fs';

const POLICY = 'org.keycloak.services.clientregistration.policy.ClientRegistrationPolicy';
const SA = 'service-account-nava-onboarding';

// canon serialises with sorted keys, so two values compare by content, not by
// the key order a Keycloak response happens to use.
function canon(v) {
  if (Array.isArray(v)) return '[' + v.map(canon).sort().join(',') + ']';
  if (v && typeof v === 'object') {
    return '{' + Object.keys(v).sort().map((k) => JSON.stringify(k) + ':' + canon(v[k])).join(',') + '}';
  }
  return JSON.stringify(v);
}

// removeOperators deletes what ADR-016 D12 moved out of the customers' realm.
// Each piece is looked up first, so a second run finds nothing and changes
// nothing. It refuses before any change unless the operators' realm exists.
async function requireOperatorsRealm(KC, H, opsRealm) {
  const probe = await fetch(`${KC}/admin/realms/${encodeURIComponent(opsRealm)}`, { headers: H });
  if (probe.status !== 200) {
    throw new Error(`--remove-operators refused: realm ${opsRealm} does not exist (HTTP ${probe.status}); import it first, nothing was changed`);
  }
}

async function removeOperators(kc) {
  let n = 0;
  const gone = (what) => { n++; console.log(`realm-upgrade: removed ${what}`); };
  for (const u of await kc('GET', '/users?exact=true&username=' + encodeURIComponent('operator@nava.test'))) {
    await kc('DELETE', `/users/${u.id}`);
    gone('user operator@nava.test');
  }
  for (const id of ['nava-operator-cli', 'nava-operator-api']) {
    for (const c of await kc('GET', '/clients?clientId=' + encodeURIComponent(id))) {
      await kc('DELETE', `/clients/${c.id}`);
      gone(`client ${id}`);
    }
  }
  for (const sc of (await kc('GET', '/client-scopes')).filter((x) => x.name === 'nava-operator-audience')) {
    await kc('DELETE', `/client-scopes/${sc.id}`);
    gone('client scope nava-operator-audience');
  }
  // The sign-in flow and its role check (a sub-flow goes with its parent, so
  // list again after each delete).
  for (const alias of ['nava-operator-direct-grant', 'nava-operator-direct-grant-role-check']) {
    for (const f of (await kc('GET', '/authentication/flows')).filter((x) => x.alias === alias)) {
      await kc('DELETE', `/authentication/flows/${f.id}`);
      gone(`flow ${alias}`);
    }
  }
  try {
    const role = await kc('GET', '/roles/nava-operator');
    // Only the development operator is deleted above. In a real installation
    // the old operators' accounts stay enabled in this realm; deleting the role
    // takes the role from them, not the account. List them so they are removed.
    const left = await kc('GET', '/roles/nava-operator/users?max=1000');
    if (left.length) {
      console.log(`realm-upgrade: ${left.length} account(s) still hold nava-operator and stay enabled in this realm; remove them (docs/operator/operators-realm.md, step 7): ${left.map((u) => u.username).join(', ')}`);
    }
    await kc('DELETE', `/roles-by-id/${role.id}`);
    gone('realm role nava-operator');
  } catch (e) {
    if (!String(e.message).includes('HTTP 404')) throw e;
  }
  return n;
}

async function main() {
  const env = process.env;
  if (!env.KEYCLOAK_ADMIN_PASSWORD) throw new Error('KEYCLOAK_ADMIN_PASSWORD is required');
  const KC = env.KEYCLOAK_URL || `http://127.0.0.1:${env.KEYCLOAK_PORT || 18081}`;
  const file = env.REALM_FILE || new URL('../../deploy/compose/keycloak/import/realm-nava.json', import.meta.url);
  const realm = JSON.parse(readFileSync(file, 'utf8'));
  const R = `${KC}/admin/realms/${encodeURIComponent(env.REALM || realm.realm)}`;

  const t = await fetch(`${KC}/realms/master/protocol/openid-connect/token`, {
    method: 'POST',
    body: new URLSearchParams({ grant_type: 'password', client_id: 'admin-cli', username: env.KEYCLOAK_ADMIN || 'admin', password: env.KEYCLOAK_ADMIN_PASSWORD }),
  });
  if (t.status !== 200) throw new Error(`master admin sign-in: HTTP ${t.status}`);
  const H = { Authorization: 'Bearer ' + (await t.json()).access_token, 'Content-Type': 'application/json' };
  async function kc(method, path, body) {
    const r = await fetch(R + path, { method, headers: H, body: body === undefined ? undefined : JSON.stringify(body) });
    const text = await r.text();
    if (r.status >= 300) throw new Error(`${method} ${path}: HTTP ${r.status} ${text.slice(0, 200)}`);
    return text ? JSON.parse(text) : null;
  }
  let changes = 0;
  // Step 6 refuses before anything else runs, so a refused run changes nothing.
  if (process.argv.includes('--remove-operators')) await requireOperatorsRealm(KC, H, env.OPERATORS_REALM || 'nava-operators');

  // 1. The onboarding service account's realm-management roles.
  const sa = realm.users.find((u) => u.username === SA);
  const want = sa.clientRoles['realm-management'];
  const [user] = await kc('GET', '/users?exact=true&username=' + encodeURIComponent(SA));
  if (!user) throw new Error(`user ${SA} not found in the realm`);
  const [rm] = await kc('GET', '/clients?clientId=realm-management');
  const have = (await kc('GET', `/users/${user.id}/role-mappings/clients/${rm.id}`)).map((r) => r.name);
  const add = [];
  for (const name of want.filter((n) => !have.includes(n))) add.push(await kc('GET', `/clients/${rm.id}/roles/${encodeURIComponent(name)}`));
  if (add.length) {
    await kc('POST', `/users/${user.id}/role-mappings/clients/${rm.id}`, add);
    changes += add.length;
    console.log(`realm-upgrade: ${SA} realm-management roles: added [${add.map((r) => r.name).join(', ')}]`);
  }

  // 2. The client registration policies.
  const { id: realmId } = await kc('GET', '');
  const existing = await kc('GET', `/components?parent=${realmId}&type=${encodeURIComponent(POLICY)}`);
  for (const c of realm.components[POLICY]) {
    const cur = existing.find((e) => e.name === c.name && e.subType === c.subType);
    const body = { name: c.name, providerId: c.providerId, providerType: POLICY, parentId: realmId, subType: c.subType, config: c.config };
    if (!cur) {
      await kc('POST', '/components', body);
      changes++;
      console.log(`realm-upgrade: policy ${c.name} (${c.subType}): created`);
    } else if (canon(cur.config) !== canon(c.config)) {
      await kc('PUT', `/components/${cur.id}`, { ...body, id: cur.id });
      changes++;
      console.log(`realm-upgrade: policy ${c.name} (${c.subType}): config ${canon(cur.config)} -> ${canon(c.config)}`);
    }
  }
  // 3. Refresh rotation and session limits.
  const current = await kc('GET', '');
  const keys = ['revokeRefreshToken', 'refreshTokenMaxReuse', 'ssoSessionIdleTimeout', 'ssoSessionMaxLifespan'];
  const drift = keys.filter((k) => realm[k] !== undefined && current[k] !== realm[k]);
  if (drift.length) {
    await kc('PUT', '', { realm: current.realm, ...Object.fromEntries(drift.map((k) => [k, realm[k]])) });
    changes++;
    console.log(`realm-upgrade: realm settings: ${drift.map((k) => `${k} ${current[k]} -> ${realm[k]}`).join(', ')}`);
  }

  // 4 and 5. PKCE on nava-web and on the registered host clients.
  const PKCE = 'pkce.code.challenge.method';
  for (let first = 0; ; first += 100) {
    const page = await kc('GET', `/clients?first=${first}&max=100`);
    for (const c of page) {
      const web = c.clientId === 'nava-web';
      if (!web && !(c.publicClient && c.attributes?.['nava.registered'] === 'true')) continue;
      if (c.attributes?.[PKCE] === 'S256' && !(web && c.directAccessGrantsEnabled)) continue;
      await kc('PUT', `/clients/${c.id}`, {
        ...c, attributes: { ...c.attributes, [PKCE]: 'S256' }, directAccessGrantsEnabled: web ? false : c.directAccessGrantsEnabled,
      });
      changes++;
      console.log(`realm-upgrade: client ${c.clientId}: PKCE S256${web ? ', password grant off' : ''}`);
    }
    if (page.length < 100) break;
  }
  // 6. Remove the operator pieces from this realm.
  if (process.argv.includes('--remove-operators')) changes += await removeOperators(kc);
  if (!changes) console.log('realm-upgrade: no changes');
}

main().catch((e) => { console.error('realm-upgrade: FAILED:', e.message); process.exit(1); });
