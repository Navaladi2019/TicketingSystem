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
// and what ADR-029 D3a (TICK-1776) changed, only when run with
// --lock-operator-profile, which does this and nothing else, in the operators'
// realm:
//
//   8. email, firstName and lastName may be edited by administrators only and
//      an account may have no email; the default role loses manage-account and
//      view-profile, and so does every user who holds them directly; the client
//      account-console is disabled; the client scope nava-operator-profile
//      (name and email in the access token) is on nava-operator-cli and
//      nava-operator-web. The fields' rules and the scope come from
//      OPERATORS_REALM_FILE; the rest of the realm's user profile is kept. It
//      refuses, and changes nothing, unless the realm and nava-operator-cli
//      exist. The lock comes first, so no token carries a name its owner chose
//      after the scope was added.
//
// and, for the 15-minute token limit of ADR-016-A1 A1-11 (TICK-1858), only when
// run with --check-token-lifetimes, which does this and nothing else and only
// reads:
//
//   0. names every access-token lifetime above 900 seconds, of the customers'
//      realm (REALM, default nava), the operators' realm and their clients, and
//      exits 1 if there is one or if anything could not be read. Run it before
//      a release with the limit: the services refuse longer tokens, so nobody
//      could sign in.
//
// and, for ADR-007-A3 (TICK-1899), two options that work on the customers'
// realm (REALM, default nava), run alone and only read:
//
//   --check-integration-clients names every client that is left of those
//      operators registered for a customer's program, and exits 1 while there
//      is one or if anything could not be read. A person deletes them
//      (docs/operator/retire-integration-accounts.md).
//   --show-staff-sign-in <tenant id> prints what Keycloak has now for the
//      tenant's staff sign-in server, its email domains, its administrators and
//      a fingerprint of the settings (docs/operator/customer-handover.md). It
//      prints everything or, with exit 1, nothing.
//
// It does not create the dev-only nava-test client (recreate a dev stack's
// volumes for it) and writes no redirect URI but those step 7's file holds (the
// production file holds none).
//
// An argument that is none of the options above, an empty one included, stops
// it before any request: a mistyped check must not run the upgrade.
//
// It only adds and aligns; it removes nothing, except steps 6 and 8 when asked. Idempotent: a second run, or a
// run on a fresh realm, prints "no changes" and writes nothing.
//
// Run it once after upgrading to S23, before operators register host apps:
//   KEYCLOAK_ADMIN_PASSWORD=... node tools/realm-upgrade/realm-upgrade.mjs
// Environment: KEYCLOAK_URL (default http://127.0.0.1:18081, or
// KEYCLOAK_PORT), KEYCLOAK_ADMIN (default admin), KEYCLOAK_ADMIN_PASSWORD
// (required), REALM_FILE (default deploy/compose/keycloak/import/realm-nava.json),
// REALM (default: the file's realm), OPERATORS_REALM (default nava-operators),
// OPERATORS_REALM_FILE (steps 7 and 8; default deploy/compose/keycloak/import/realm-nava-operators.json,
// whose ${NAVA_OPERATOR_PORT:18082} is filled from the environment). Exit 0 on success, 1 on any failure.
import { createHash, X509Certificate } from 'node:crypto';
import { readFileSync } from 'node:fs';

const POLICY = 'org.keycloak.services.clientregistration.policy.ClientRegistrationPolicy';
const SA = 'service-account-nava-onboarding';
const PROFILE_SCOPE = 'nava-operator-profile';
// The longest token the services accept: maxTokenLifetime in
// internal/identity/keycloak/keycloak.go.
const MAX_TOKEN_SECONDS = 900;
const CHECK_INTEGRATIONS = '--check-integration-clients';
const SHOW_SIGN_IN = '--show-staff-sign-in';
// The options that only read. Each runs alone.
const READ_ONLY = ['--check-token-lifetimes', CHECK_INTEGRATIONS, SHOW_SIGN_IN];
const OPTIONS = ['--remove-operators', '--add-operator-web', '--lock-operator-profile', ...READ_ONLY];
const PAGE = 100;

// canon serialises with sorted keys, so two values compare by content, not by
// the key order a Keycloak response happens to use.
function canon(v) {
  if (Array.isArray(v)) return '[' + v.map(canon).sort().join(',') + ']';
  if (v && typeof v === 'object') {
    return '{' + Object.keys(v).sort().map((k) => JSON.stringify(k) + ':' + canon(v[k])).join(',') + '}';
  }
  return JSON.stringify(v);
}

// requireOperatorsRealm refuses, before any change, when the operators' realm
// does not exist.
async function requireOperatorsRealm(KC, H, opsRealm, option) {
  const probe = await fetch(`${KC}/admin/realms/${encodeURIComponent(opsRealm)}`, { headers: H });
  if (probe.status !== 200) {
    throw new Error(`${option} refused: realm ${opsRealm} does not exist (HTTP ${probe.status}); import it first, nothing was changed`);
  }
}

// removeOperators deletes what ADR-016 D12 moved out of the customers' realm.
// Each piece is looked up first, so a second run finds nothing and changes
// nothing.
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
  // Step 8 adds the profile scope, so a realm without it yet is no difference.
  const beforeStep8 = (names) => names.filter((s) => s !== PROFILE_SCOPE);
  differ('default client scopes', beforeStep8(client.defaultClientScopes ?? []), beforeStep8(want.defaultClientScopes));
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

// lockOperatorProfile is step 8. Every piece is compared before it is written,
// so a run after an interrupted one does only what is left.
async function lockOperatorProfile(kc, realm) {
  let n = 0;
  const changed = (what) => { n++; console.log(`realm-upgrade: ${what}`); };
  const [cli] = await kc('GET', '/clients?clientId=nava-operator-cli');
  if (!cli) throw new Error('--lock-operator-profile refused: client nava-operator-cli does not exist in this realm, nothing was changed');
  const [web] = await kc('GET', '/clients?clientId=nava-operator-web');
  if (!web) console.log('realm-upgrade: client nava-operator-web does not exist, skipped (add it with --add-operator-web, then run this again)');

  // The user profile: only the fields' rules, nothing else in it.
  const shipped = JSON.parse(realm.components['org.keycloak.userprofile.UserProfileProvider'][0].config['kc.user.profile.config'][0]).attributes;
  const profile = await kc('GET', '/users/profile');
  const fields = ['email', 'firstName', 'lastName'];
  // Keycloak refuses a username edit unless this realm setting is on.
  if ((await kc('GET', '')).editUsernameAllowed) fields.push('username');
  const locked = [];
  for (const name of fields) {
    const want = shipped.find((a) => a.name === name);
    const permissions = { view: ['admin', 'user'], edit: ['admin'] };
    const have = profile.attributes.find((a) => a.name === name);
    if (!have) profile.attributes.push({ ...want, permissions });
    else if (canon(have.permissions) !== canon(permissions) || (name === 'email' && have.required)) {
      have.permissions = permissions;
      if (name === 'email') delete have.required;
    } else continue;
    locked.push(name);
  }
  if (locked.length) {
    await kc('PUT', '/users/profile', profile);
    changed(`user profile: only administrators edit ${locked.join(', ')}`);
  }

  // The account console and its API.
  const [account] = await kc('GET', '/clients?clientId=account');
  if (account) {
    const closed = ['manage-account', 'view-profile'];
    const { defaultRole } = await kc('GET', '');
    const composites = `/roles-by-id/${defaultRole.id}/composites`;
    const drop = (await kc('GET', composites)).filter((r) => r.containerId === account.id && closed.includes(r.name));
    if (drop.length) {
      await kc('DELETE', composites, drop);
      changed(`role ${defaultRole.name}: removed ${drop.map((r) => r.name).join(', ')}`);
    }
    for (const name of closed) {
      // An installer may have deleted the role: then there is nothing to remove.
      const role = (await kc('GET', `/clients/${account.id}/roles`)).find((r) => r.name === name);
      if (!role) continue;
      // Holders of the role itself, not through the default role. Each page is
      // emptied, so the next one is the first again; the same page twice means
      // Keycloak kept the mapping.
      let previous = '';
      for (;;) {
        const users = await kc('GET', `/clients/${account.id}/roles/${encodeURIComponent(name)}/users?max=100`);
        if (!users.length) break;
        const ids = users.map((u) => u.id).join(',');
        if (ids === previous) throw new Error(`--lock-operator-profile: users ${ids} still hold ${name} after its removal; remove it by hand, then run this again`);
        previous = ids;
        for (const u of users) {
          await kc('DELETE', `/users/${u.id}/role-mappings/clients/${account.id}`, [role]);
          changed(`user ${u.id}: removed role ${name}`);
        }
      }
    }
  }
  const [accountConsole] = await kc('GET', '/clients?clientId=account-console');
  if (accountConsole?.enabled) {
    await kc('PUT', `/clients/${accountConsole.id}`, { ...accountConsole, enabled: false });
    changed('client account-console: disabled');
  }

  // The name and the email in the access token.
  const want = realm.clientScopes.find((s) => s.name === PROFILE_SCOPE);
  const find = async () => (await kc('GET', '/client-scopes')).find((s) => s.name === PROFILE_SCOPE);
  let scope = await find();
  if (!scope) {
    await kc('POST', '/client-scopes', want);
    scope = await find();
    changed(`client scope ${PROFILE_SCOPE}: created`);
  } else {
    const shape = (m) => canon({ name: m.name, protocolMapper: m.protocolMapper, config: m.config });
    const mappers = scope.protocolMappers ?? [];
    const path = `/client-scopes/${scope.id}/protocol-mappers/models`;
    for (const m of mappers.filter((x) => !want.protocolMappers.some((w) => shape(w) === shape(x)))) {
      await kc('DELETE', `${path}/${m.id}`);
      changed(`client scope ${PROFILE_SCOPE}: removed mapper ${m.name}, which differs from the file`);
    }
    for (const w of want.protocolMappers.filter((x) => !mappers.some((m) => shape(m) === shape(x)))) {
      await kc('POST', path, w);
      changed(`client scope ${PROFILE_SCOPE}: added mapper ${w.name}`);
    }
  }
  for (const client of [cli, web].filter(Boolean)) {
    if (client.defaultClientScopes.includes(PROFILE_SCOPE)) continue;
    // Keycloak ignores the call below while the scope is an optional one.
    if (client.optionalClientScopes.includes(PROFILE_SCOPE)) await kc('DELETE', `/clients/${client.id}/optional-client-scopes/${scope.id}`);
    await kc('PUT', `/clients/${client.id}/default-client-scopes/${scope.id}`);
    changed(`client ${client.clientId}: added client scope ${PROFILE_SCOPE}`);
  }
  return n;
}

// tokenLifetimeProblem says what is wrong with a lifetime Keycloak holds, or
// gives '' for a good one. The value is quoted: whoever registered a client
// chose its text.
function tokenLifetimeProblem(value) {
  if (!/^[0-9]+$/.test(String(value)) || Number(value) === 0) return `is ${JSON.stringify(value) ?? 'missing'}, not a positive whole number of seconds`;
  return Number(value) > MAX_TOKEN_SECONDS ? `is ${value} s, more than ${MAX_TOKEN_SECONDS} s` : '';
}

// checkTokenLifetimes is step 0 for one realm: it prints each problem and
// returns how many there are. Disabled clients count, because they can be
// switched on.
async function checkTokenLifetimes(kc, name) {
  let n = 0;
  const check = (what, value) => {
    const problem = tokenLifetimeProblem(value);
    if (!problem) return;
    n++;
    console.log(`realm-upgrade: realm ${name}: ${what} ${problem}`);
  };
  const realm = await kc('GET', '');
  const clients = await kc('GET', '/clients');
  // Every realm has clients of Keycloak's own.
  if (!clients.length) throw new Error('Keycloak lists no client; is this account allowed to see them?');
  check('accessTokenLifespan', realm.accessTokenLifespan);
  if (clients.some((c) => c.implicitFlowEnabled)) check('accessTokenLifespanForImplicitFlow', realm.accessTokenLifespanForImplicitFlow);
  for (const c of clients) {
    const own = c.attributes?.['access.token.lifespan'];
    if (own !== undefined) check(`client ${JSON.stringify(c.clientId)}: access.token.lifespan`, own);
  }
  return n;
}

// readPages reads a whole list of Keycloak's, page by page.
async function readPages(kc, path) {
  const all = [];
  for (;;) {
    const page = await kc('GET', `${path}?first=${all.length}&max=${PAGE}`);
    if (!Array.isArray(page)) throw new Error(`GET ${path}: the answer is no list`);
    all.push(...page);
    if (page.length < PAGE) return all;
  }
}

// checkIntegrationClients prints the clients S24's operator route created that
// are left, enabled or not, and returns how many. That route marked them
// nava.registered and gave them a service account; a host application has the
// mark but never a service account. The list is filtered here, not by Keycloak,
// and holds the clients' secrets, so only the id is printed, quoted.
async function checkIntegrationClients(kc) {
  const clients = await readPages(kc, '/clients');
  // Every realm has clients of Keycloak's own; an account that may not see them
  // gets an empty list, or clients without their settings.
  if (!clients.length) throw new Error('Keycloak lists no client; is this account allowed to see them?');
  if (clients.some((c) => typeof c?.serviceAccountsEnabled !== 'boolean')) throw new Error('Keycloak lists a client without its settings; is this account allowed to see them?');
  const left = clients.filter((c) => c.serviceAccountsEnabled && c.attributes?.['nava.registered'] === 'true');
  for (const c of left) console.log(`realm-upgrade: integration client ${JSON.stringify(c.clientId)}`);
  return left.length;
}

// What the customer's own system must confirm, by provider type (PLAN-007-A3,
// "Handover check", step 4). Without idpEntityId Keycloak doesn't check who
// issued a SAML answer, and setup can't store it yet.
const MUST_MATCH = {
  oidc: ['authorizationUrl', 'clientId', 'issuer', 'jwksUrl', 'logoutUrl', 'metadataDescriptorUrl', 'tokenUrl', 'userInfoUrl'],
  saml: ['entityId', 'idpEntityId', 'metadataDescriptorUrl', 'principalAttribute', 'principalType', 'signingCertificate', 'singleLogoutServiceUrl', 'singleSignOnServiceUrl'],
};

// idpFingerprint is IdPSettingsFingerprint of
// internal/identity/keycloak/idpfingerprint.go, which describes the exact form:
// SHA-256 over the RFC 8785 canonical JSON of the provider's config without
// clientSecret. JSON.stringify writes a string, and sort() orders keys, as that
// RFC asks. canon() above is another form: it reorders lists.
function idpFingerprint(config) {
  const keys = Object.keys(config).filter((k) => k !== 'clientSecret').sort();
  const json = '{' + keys.map((k) => JSON.stringify(k) + ':' + JSON.stringify(config[k])).join(',') + '}';
  return createHash('sha256').update(json, 'utf8').digest('hex');
}

// Values are compared character by character, so they are printed quoted, and a
// character that could pass for another, or for none, as \uXXXX. In a person's
// name only the invisible ones are: letters such as "ë" belong there.
const escapeUnits = (s) => [...Array(s.length).keys()].map((i) => '\\u' + s.charCodeAt(i).toString(16).padStart(4, '0')).join('');
const quoteASCII = (v) => JSON.stringify(v).replace(/[^\x20-\x7e]/g, escapeUnits);
const quoteName = (v) => JSON.stringify(v).replace(/(?! )[\p{C}\p{Z}]/gu, escapeUnits);

// certificateLines gives the fingerprint of each certificate of a SAML
// provider. Keycloak keeps them as base64, separated by commas.
function certificateLines(value) {
  return value.split(',').map((text, i) => {
    const der = Buffer.from(text.replace(/-----(BEGIN|END) CERTIFICATE-----|\s/g, ''), 'base64');
    let cert;
    try {
      cert = new X509Certificate(der);
    } catch {
      throw new Error(`signingCertificate ${i + 1} is no certificate`);
    }
    if (!cert.raw.equals(der)) throw new Error(`signingCertificate ${i + 1} holds more than one certificate`);
    return `signingCertificate ${i + 1} = SHA-256 ${cert.fingerprint256}`;
  });
}

// staffSignIn returns the lines of --show-staff-sign-in. It returns them
// together, so that a failed read prints none of them.
async function staffSignIn(kc, tenant) {
  const alias = `idp-${tenant}`;
  const org = `t-${tenant}`;
  const path = `/t/${tenant}/admins`;

  const idp = await kc('GET', `/identity-provider/instances/${alias}`);
  const { providerId: type, config } = idp;
  if (idp.alias !== alias || !config || Object.values(config).some((v) => typeof v !== 'string')) throw new Error(`Keycloak gave no readable settings for ${alias}`);
  if (!Object.hasOwn(MUST_MATCH, type)) throw new Error(`${alias} has the type ${JSON.stringify(type)}, which setup never creates; tell Security`);
  const setting = (k) => {
    if (!config[k]) return [`${k} = (empty)`];
    return k === 'signingCertificate' ? certificateLines(config[k]) : [`${k} = ${quoteASCII(config[k])}`];
  };
  const others = Object.keys(config).filter((k) => k !== 'clientSecret' && !MUST_MATCH[type].includes(k)).sort();

  const found = (await kc('GET', `/organizations?search=${org}&exact=true&max=5`)).find((o) => o.alias === org);
  if (!found) throw new Error(`organization ${org} not found`);
  const { domains } = await kc('GET', `/organizations/${found.id}`);
  if (!Array.isArray(domains)) throw new Error(`Keycloak gave no email domains for ${org}`);

  const group = await kc('GET', `/group-by-path${path}`);
  if (group.path !== path) throw new Error(`group ${path} not found`);
  const members = await readPages(kc, `/groups/${group.id}/members`);
  if (members.some((m) => typeof m?.enabled !== 'boolean')) throw new Error(`Keycloak lists a member of ${path} without its settings`);
  const admins = members.map((m) => {
    const name = [m.firstName, m.lastName].filter(Boolean).join(' ');
    return `${name ? quoteName(name) : '(no name)'}, ${m.email ? quoteASCII(m.email) : '(no email)'}, ${m.enabled ? 'enabled' : 'disabled'}`;
  });

  const section = (heading, lines) => [heading, ...(lines.length ? lines : ['(none)']).map((l) => `  ${l}`)];
  return [
    `Identity provider ${alias}, type ${type}`,
    ...section("Settings that must match the customer's own system:", MUST_MATCH[type].flatMap(setting)),
    ...section('Other settings:', others.flatMap(setting)),
    ...section('Email domains:', domains.map((d) => quoteASCII(d.name)).sort()),
    ...section('Administrators:', admins.sort()),
    `Fingerprint of the settings (SHA-256): ${idpFingerprint(config)}`,
  ];
}

// readArguments refuses, before any request, an option the tool doesn't know
// and a read-only one beside another. It returns the tenant id that follows
// --show-staff-sign-in, if that is asked for.
function readArguments(args) {
  const at = args.indexOf(SHOW_SIGN_IN);
  const hasValue = at >= 0 && at + 1 < args.length && !args[at + 1].startsWith('--');
  const options = args.filter((_, i) => !hasValue || i !== at + 1);
  const unknown = options.filter((a) => !OPTIONS.includes(a));
  if (unknown.length) throw new Error(`unknown option ${unknown.map((a) => JSON.stringify(a)).join(', ')}, nothing was changed; the options are ${OPTIONS.join(', ')}`);
  const alone = READ_ONLY.find((o) => options.includes(o));
  if (alone && options.length > 1) throw new Error(`${alone} runs alone, nothing was changed`);
  if (at < 0) return undefined;
  const tenant = hasValue ? args[at + 1].toLowerCase() : '';
  if (!/^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$/.test(tenant)) throw new Error(`${SHOW_SIGN_IN} needs a tenant id after it, nothing was changed`);
  return tenant;
}

async function main() {
  const tenant = readArguments(process.argv.slice(2));
  const env = process.env;
  if (!env.KEYCLOAK_ADMIN_PASSWORD) throw new Error('KEYCLOAK_ADMIN_PASSWORD is required');
  const KC = env.KEYCLOAK_URL || `http://127.0.0.1:${env.KEYCLOAK_PORT || 18081}`;
  const checkLifetimes = process.argv.includes('--check-token-lifetimes');
  const operatorWeb = process.argv.includes('--add-operator-web');
  const lockProfile = process.argv.includes('--lock-operator-profile');
  if (lockProfile && (operatorWeb || process.argv.includes('--remove-operators'))) throw new Error('--lock-operator-profile runs alone, nothing was changed');
  const inOperatorsRealm = operatorWeb || lockProfile;
  const file = inOperatorsRealm
    ? env.OPERATORS_REALM_FILE || new URL('../../deploy/compose/keycloak/import/realm-nava-operators.json', import.meta.url)
    : env.REALM_FILE || new URL('../../deploy/compose/keycloak/import/realm-nava.json', import.meta.url);
  const realm = readRealm(file);
  const R = `${KC}/admin/realms/${encodeURIComponent((inOperatorsRealm ? env.OPERATORS_REALM : env.REALM) || realm.realm)}`;

  const t = await fetch(`${KC}/realms/master/protocol/openid-connect/token`, {
    method: 'POST',
    body: new URLSearchParams({ grant_type: 'password', client_id: 'admin-cli', username: env.KEYCLOAK_ADMIN || 'admin', password: env.KEYCLOAK_ADMIN_PASSWORD }),
  });
  if (t.status !== 200) throw new Error(`master admin sign-in: HTTP ${t.status}`);
  const H = { Authorization: 'Bearer ' + (await t.json()).access_token, 'Content-Type': 'application/json' };
  const adminOf = (base) => async (method, path, body) => {
    const r = await fetch(base + path, { method, headers: H, body: body === undefined ? undefined : JSON.stringify(body) });
    const text = await r.text();
    if (r.status >= 300) throw new Error(`${method} ${path}: HTTP ${r.status} ${text.slice(0, 200)}`);
    try {
      return text ? JSON.parse(text) : null;
    } catch {
      // JSON.parse's message quotes the answer, which may hold a secret.
      throw new Error(`${method} ${path}: the answer is not JSON`);
    }
  };
  if (checkLifetimes) {
    const realms = [env.REALM || 'nava', env.OPERATORS_REALM || 'nava-operators'];
    let problems = 0;
    for (const name of realms) {
      try {
        problems += await checkTokenLifetimes(adminOf(`${KC}/admin/realms/${encodeURIComponent(name)}`), name);
      } catch (e) {
        problems++;
        console.log(`realm-upgrade: realm ${name}: could not be checked: ${e.message}`);
      }
    }
    if (problems) throw new Error(`--check-token-lifetimes: ${problems} problem(s), named above; nothing was changed`);
    console.log(`realm-upgrade: no access-token lifetime above ${MAX_TOKEN_SECONDS} s in ${realms.join(' and ')}`);
    return;
  }
  const customers = adminOf(`${KC}/admin/realms/${encodeURIComponent(env.REALM || 'nava')}`);
  if (process.argv.includes(CHECK_INTEGRATIONS)) {
    const left = await checkIntegrationClients(customers);
    if (left) throw new Error(`${CHECK_INTEGRATIONS}: ${left} client(s) left, named above; delete them in Keycloak and run this again; nothing was changed`);
    console.log('realm-upgrade: no integration clients left');
    return;
  }
  if (tenant) {
    console.log((await staffSignIn(customers, tenant)).join('\n'));
    return;
  }
  const kc = adminOf(R);
  if (operatorWeb) {
    if (!(await addOperatorWeb(kc, realm))) console.log('realm-upgrade: no changes');
    return;
  }
  if (lockProfile) {
    await requireOperatorsRealm(KC, H, env.OPERATORS_REALM || realm.realm, '--lock-operator-profile');
    if (!(await lockOperatorProfile(kc, realm))) console.log('realm-upgrade: no changes');
    return;
  }
  let changes = 0;
  // Step 6 refuses before anything else runs, so a refused run changes nothing.
  if (process.argv.includes('--remove-operators')) await requireOperatorsRealm(KC, H, env.OPERATORS_REALM || 'nava-operators', '--remove-operators');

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
