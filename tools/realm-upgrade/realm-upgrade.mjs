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
// and what ADR-016 D11 (S65) added, only when run with --add-operator-web,
// which does this and nothing else, in the operators' realm:
//
//   7. the client nava-operator-web, its browser flow (password, the operator
//      role, then a one-time code) and its scope mapping, read from
//      OPERATORS_REALM_FILE. An existing client is never edited: its flags,
//      PKCE, scopes and browser flow are compared with the file first, and if
//      they differ, or it has a wildcard redirect URI, the step names the
//      differences, exits 1 and writes nothing. Its exact redirect URIs are the
//      installer's own. It writes no http:// redirect URI into a realm whose
//      sslRequired is "all".
//
// It does not create the dev-only nava-test client (recreate a dev stack's
// volumes for it) and writes no redirect URI but those step 7's file holds (the
// production file holds none).
//
// It only adds and aligns; it removes nothing, except step 6 when asked. Idempotent: a second run, or a
// run on a fresh realm, prints "no changes" and writes nothing.
//
// Run it once after upgrading to S23, before operators register host apps:
//   KEYCLOAK_ADMIN_PASSWORD=... node tools/realm-upgrade/realm-upgrade.mjs
// Environment: KEYCLOAK_URL (default http://127.0.0.1:18081, or
// KEYCLOAK_PORT), KEYCLOAK_ADMIN (default admin), KEYCLOAK_ADMIN_PASSWORD
// (required), REALM_FILE (default deploy/compose/keycloak/import/realm-nava.json),
// REALM (default: the file's realm), OPERATORS_REALM (default nava-operators),
// OPERATORS_REALM_FILE (step 7; default deploy/compose/keycloak/import/realm-nava-operators.json,
// whose ${NAVA_OPERATOR_PORT:18082} is filled from the environment). Exit 0 on success, 1 on any failure.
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

// readRealm reads a realm file, filling ${NAME:default} from the environment as
// Keycloak does at import.
function readRealm(file) {
  return JSON.parse(readFileSync(file, 'utf8').replace(/\$\{(NAVA_[A-Z_]+):([^}]*)\}/g, (_, name, fallback) => process.env[name] || fallback));
}

// createFlow builds the flow `alias` of the file through the admin API, its
// sub-flows included, in the file's order, and returns its id. Keycloak has no
// call that takes a whole flow.
async function createFlow(kc, realm, alias) {
  const flow = realm.authenticationFlows.find((f) => f.alias === alias);
  await kc('POST', '/authentication/flows', { alias, description: flow.description, providerId: flow.providerId, topLevel: true, builtIn: false });
  await fillFlow(kc, realm, flow, alias);
  return (await kc('GET', '/authentication/flows')).find((f) => f.alias === alias).id;
}

async function fillFlow(kc, realm, flow, alias) {
  const path = `/authentication/flows/${encodeURIComponent(alias)}/executions`;
  for (const step of [...flow.authenticationExecutions].sort((a, b) => a.priority - b.priority)) {
    const sub = step.flowAlias && realm.authenticationFlows.find((f) => f.alias === step.flowAlias);
    if (sub) await kc('POST', `${path}/flow`, { alias: sub.alias, description: sub.description, provider: 'registration-page-form', type: sub.providerId });
    else await kc('POST', `${path}/execution`, { provider: step.authenticator });
    // The new step is the last direct child; a new step starts disabled.
    const added = (await kc('GET', path)).filter((e) => e.level === 0).at(-1);
    await kc('PUT', path, { ...added, requirement: step.requirement });
    if (step.authenticatorConfig) {
      const { config } = realm.authenticatorConfig.find((c) => c.alias === step.authenticatorConfig);
      await kc('POST', `/authentication/executions/${added.id}/config`, { alias: `${step.authenticatorConfig}-${alias}`, config });
    }
    if (sub) await fillFlow(kc, realm, sub, sub.alias);
  }
}

// flowSteps flattens the file's flow `alias` the way Keycloak lists a flow's
// executions: depth first, in priority order.
function flowSteps(realm, alias, level = 0) {
  const flow = realm.authenticationFlows.find((f) => f.alias === alias);
  return [...flow.authenticationExecutions].sort((a, b) => a.priority - b.priority).flatMap((e) => {
    const config = e.authenticatorConfig ? realm.authenticatorConfig.find((c) => c.alias === e.authenticatorConfig).config : null;
    const step = { level, step: e.flowAlias ? 'sub-flow' : e.authenticator, requirement: e.requirement, config };
    return e.flowAlias ? [step, ...flowSteps(realm, e.flowAlias, level + 1)] : [step];
  });
}

async function liveFlowSteps(kc, id) {
  const flow = (await kc('GET', '/authentication/flows')).find((f) => f.id === id);
  if (!flow) return [];
  const out = [];
  for (const e of await kc('GET', `/authentication/flows/${encodeURIComponent(flow.alias)}/executions`)) {
    const config = e.authenticationConfig ? (await kc('GET', `/authentication/config/${e.authenticationConfig}`)).config : null;
    out.push({ level: e.level, step: e.authenticationFlow && !e.providerId ? 'sub-flow' : e.providerId, requirement: e.requirement, config });
  }
  return out;
}

// operatorWebDifferences names what makes an existing client, or its sign-in,
// differ from the file's.
async function operatorWebDifferences(kc, realm, client, want) {
  const diffs = [];
  const differ = (what, have, wanted) => {
    if (canon(have) !== canon(wanted)) diffs.push(`${what} is ${canon(have)}, want ${canon(wanted)}`);
  };
  for (const k of ['enabled', 'publicClient', 'standardFlowEnabled', 'implicitFlowEnabled', 'directAccessGrantsEnabled', 'serviceAccountsEnabled', 'fullScopeAllowed']) {
    differ(k, client[k], want[k]);
  }
  const PKCE = 'pkce.code.challenge.method';
  differ(PKCE, client.attributes?.[PKCE] ?? '', want.attributes[PKCE]);
  for (const k of ['oauth2.device.authorization.grant.enabled', 'oidc.ciba.grant.enabled', 'standard.token.exchange.enabled']) {
    differ(k, client.attributes?.[k] ?? 'false', 'false');
  }
  differ('default client scopes', client.defaultClientScopes ?? [], want.defaultClientScopes);
  differ('optional client scopes', client.optionalClientScopes ?? [], want.optionalClientScopes);
  differ('client protocol mappers', (client.protocolMappers ?? []).map((m) => m.name), []);
  const mappings = await kc('GET', `/clients/${client.id}/scope-mappings`);
  const extra = [
    ...(mappings.realmMappings ?? []).map((r) => r.name).filter((name) => name !== 'nava-operator'),
    ...Object.entries(mappings.clientMappings ?? {}).flatMap(([id, m]) => m.mappings.map((r) => `${id}/${r.name}`)),
  ];
  differ('roles in scope besides nava-operator', extra, []);
  const addresses = [...(client.redirectUris ?? []), ...(client.webOrigins ?? []), client.attributes?.['post.logout.redirect.uris'] ?? ''];
  differ('wildcard redirect URIs or web origins', addresses.filter((a) => a.includes('*')), []);
  // The order of the steps matters, so the lists are compared as they are.
  const alias = realm.authenticationFlows.find((f) => f.id === want.authenticationFlowBindingOverrides.browser).alias;
  const have = (await liveFlowSteps(kc, client.authenticationFlowBindingOverrides?.browser)).map(canon);
  const wanted = flowSteps(realm, alias).map(canon);
  if (have.join() !== wanted.join()) diffs.push(`browser flow is [${have.join(', ')}], want [${wanted.join(', ')}]`);
  return diffs;
}

// addOperatorWeb is step 7. The client is created after its flow, so a client
// that exists has its whole flow; flows without a client are an interrupted
// run's and are built again.
async function addOperatorWeb(kc, realm) {
  const ID = 'nava-operator-web';
  const want = realm.clients.find((c) => c.clientId === ID);
  let n = 0;
  let [client] = await kc('GET', `/clients?clientId=${ID}`);
  if (client) {
    const diffs = await operatorWebDifferences(kc, realm, client, want);
    if (diffs.length) throw new Error(`client ${ID} exists and differs from the file, nothing was changed (correct it, or delete it and run this again): ${diffs.join('; ')}`);
  } else {
    // The dev file's addresses in a production realm: OPERATORS_REALM_FILE was forgotten.
    const plain = [...want.redirectUris, ...want.webOrigins].filter((a) => a.startsWith('http://'));
    if (plain.length && (await kc('GET', '')).sslRequired === 'all') {
      throw new Error(`this realm requires TLS (sslRequired all); refusing to write ${plain.join(', ')}, nothing was changed (set OPERATORS_REALM_FILE to the production file)`);
    }
    const alias = realm.authenticationFlows.find((f) => f.id === want.authenticationFlowBindingOverrides.browser).alias;
    const children = realm.authenticationFlows.find((f) => f.alias === alias).authenticationExecutions.map((e) => e.flowAlias).filter(Boolean);
    for (const name of [alias, ...children]) {
      for (const f of (await kc('GET', '/authentication/flows')).filter((x) => x.alias === name)) await kc('DELETE', `/authentication/flows/${f.id}`);
    }
    const browser = await createFlow(kc, realm, alias);
    await kc('POST', '/clients', { ...want, authenticationFlowBindingOverrides: { browser } });
    [client] = await kc('GET', `/clients?clientId=${ID}`);
    n++;
    console.log(`realm-upgrade: client ${ID} and flow ${alias}: created`);
    if (!want.redirectUris.length) console.log(`realm-upgrade: ${ID} has no redirect URI, so nobody can sign in through it yet: set it (docs/operator/operators-realm.md)`);
  }
  const mapped = `/clients/${client.id}/scope-mappings/realm`;
  if (!(await kc('GET', mapped)).some((r) => r.name === 'nava-operator')) {
    await kc('POST', mapped, [await kc('GET', '/roles/nava-operator')]);
    n++;
    console.log(`realm-upgrade: client ${ID}: role nava-operator in scope`);
  }
  return n;
}

async function main() {
  const env = process.env;
  if (!env.KEYCLOAK_ADMIN_PASSWORD) throw new Error('KEYCLOAK_ADMIN_PASSWORD is required');
  const KC = env.KEYCLOAK_URL || `http://127.0.0.1:${env.KEYCLOAK_PORT || 18081}`;
  const operatorWeb = process.argv.includes('--add-operator-web');
  const file = operatorWeb
    ? env.OPERATORS_REALM_FILE || new URL('../../deploy/compose/keycloak/import/realm-nava-operators.json', import.meta.url)
    : env.REALM_FILE || new URL('../../deploy/compose/keycloak/import/realm-nava.json', import.meta.url);
  const realm = readRealm(file);
  const R = `${KC}/admin/realms/${encodeURIComponent((operatorWeb ? env.OPERATORS_REALM : env.REALM) || realm.realm)}`;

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
  if (operatorWeb) {
    if (!(await addOperatorWeb(kc, realm))) console.log('realm-upgrade: no changes');
    return;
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
