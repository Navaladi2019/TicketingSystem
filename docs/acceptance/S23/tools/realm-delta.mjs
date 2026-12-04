// S23 acceptance (TICK-819), used by run-kit.sh after the upgrade. Keycloak
// imports realm-nava.json only into a realm that does not exist yet
// (deploy/compose/README.md), so an upgraded stack keeps the pre-S23 realm.
// This applies S23's realm delta (TICK-814) to that realm through the admin
// API, read from this checkout's realm-nava.json, never copied by hand:
//
//   1. the realm-management client roles realm-nava.json gives
//      service-account-nava-onboarding (S23 adds create-client and
//      view-clients, so nava-onboard can register a host app);
//   2. the realm's ClientRegistrationPolicy components, matched by name and
//      subType: an existing one gets the file's config, a missing one is
//      created.
//
// Prints what it changed, one line each. Idempotent. Dev-only master admin.
// Usage: node docs/acceptance/S23/tools/realm-delta.mjs
import { readFileSync } from 'node:fs';

const KC = `http://127.0.0.1:${process.env.KEYCLOAK_PORT || 18081}`;
const R = `${KC}/admin/realms/nava`;
const POLICY = 'org.keycloak.services.clientregistration.policy.ClientRegistrationPolicy';
const realm = JSON.parse(readFileSync(new URL('../../../../deploy/compose/keycloak/import/realm-nava.json', import.meta.url), 'utf8'));

const t = await fetch(`${KC}/realms/master/protocol/openid-connect/token`, {
  method: 'POST',
  body: new URLSearchParams({ grant_type: 'password', client_id: 'admin-cli', username: 'admin', password: process.env.KEYCLOAK_ADMIN_PASSWORD || 'dev-only-admin' }),
});
if (t.status !== 200) throw new Error(`master admin sign-in: HTTP ${t.status}`);
const H = { Authorization: 'Bearer ' + (await t.json()).access_token, 'Content-Type': 'application/json' };
async function kc(method, path, body) {
  const r = await fetch(R + path, { method, headers: H, body: body === undefined ? undefined : JSON.stringify(body) });
  const text = await r.text();
  if (r.status >= 300) throw new Error(`${method} ${path}: HTTP ${r.status} ${text.slice(0, 200)}`);
  return text ? JSON.parse(text) : null;
}

// 1. The onboarding service account's realm-management roles.
const sa = realm.users.find((u) => u.username === 'service-account-nava-onboarding');
const want = sa.clientRoles['realm-management'];
const [user] = await kc('GET', '/users?exact=true&username=' + encodeURIComponent(sa.username));
const [rm] = await kc('GET', '/clients?clientId=realm-management');
const have = (await kc('GET', `/users/${user.id}/role-mappings/clients/${rm.id}`)).map((r) => r.name);
const add = [];
for (const name of want.filter((n) => !have.includes(n))) add.push(await kc('GET', `/clients/${rm.id}/roles/${encodeURIComponent(name)}`));
if (add.length) await kc('POST', `/users/${user.id}/role-mappings/clients/${rm.id}`, add);
console.log(`realm-delta: ${sa.username} realm-management roles: had [${have.sort().join(', ')}], added [${add.map((r) => r.name).join(', ')}]`);

// 2. The client registration policies.
const { id: realmId } = await kc('GET', '');
const existing = await kc('GET', `/components?parent=${realmId}&type=${encodeURIComponent(POLICY)}`);
for (const c of realm.components[POLICY]) {
  const cur = existing.find((e) => e.name === c.name && e.subType === c.subType);
  const body = { name: c.name, providerId: c.providerId, providerType: POLICY, parentId: realmId, subType: c.subType, config: c.config };
  if (!cur) {
    await kc('POST', '/components', body);
    console.log(`realm-delta: policy ${c.name} (${c.subType}): created`);
  } else if (JSON.stringify(cur.config) !== JSON.stringify(c.config)) {
    await kc('PUT', `/components/${cur.id}`, { ...body, id: cur.id });
    console.log(`realm-delta: policy ${c.name} (${c.subType}): config ${JSON.stringify(cur.config)} -> ${JSON.stringify(c.config)}`);
  } else {
    console.log(`realm-delta: policy ${c.name} (${c.subType}): unchanged`);
  }
}
