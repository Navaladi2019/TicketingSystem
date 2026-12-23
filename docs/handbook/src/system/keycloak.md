---
title: "keycloak"
section: system
status: delivered
sources: [compose.yaml, deploy/compose/keycloak/Dockerfile, deploy/compose/README.md, deploy/compose/keycloak/import/realm-nava.json, internal/identity/keycloak/hostclient.go, internal/identitystack/embedding_org_scope_test.go, scripts/ci/identity-attacks.sh, .github/workflows/ci.yml, docs/acceptance/S23/README.md, deploy/compose/keycloak/import/realm-nava-operators.json, deploy/keycloak/realm-nava-operators.production.json, docs/operator/operators-realm.md, tools/realm-upgrade/realm-upgrade.mjs, internal/identity/keycloak/removetenant.go]
adrs: [ADR-001, ADR-007, ADR-007-A1, ADR-016, ADR-018, ADR-018-E1]
stories: [S23, S67, S65, S75]
invariants: [I2]
tests: [TestComposeKeycloakIssuerPinned, TestEveryTokenValidatorTrustsPinnedIssuer, TestE14, TestE14InvariantHelper, TestEnsureHostClientAgainstKeycloak, TestEnsureHostClientNeverAdoptsAnUnmarkedKeycloakClient, TestOnboardingAccountRegistersOnlyTheHostShape, TestOperatorSignInNeedsTheCode, TestOperatorWithoutRoleOrCodeAndLockout, TestEachRealmsTokenIsRefusedAtTheOtherService, TestOperatorRealmHasNoIdentityProvider, TestNavaServiceAccountsCannotReachTheOperatorsRealm, TestOperatorsRealmFiles, TestCustomersRealmHoldsNoOperatorAndProductionLocksBruteForce, TestOperatorWebClient, TestOperatorWebSignIn, TestOperatorWebSignInAsksEveryTime, TestOperatorWebRefreshIsSingleUseAndNeverOffline, TestOperatorsRealmSessionLimitsAreNavaWebs, TestRealmUpgradeAddsTheOperatorWebClient, TestRealmUpgradeRefusesAnUnsafeOperatorWebClient, TestRemoveTenantRemovesEverythingInOrder, TestRemoveTenantRemovesARenamedOrganization]
---

The identity provider. It has two realms (separate sets of accounts): `nava` for customers and, since S67, `nava-operators` for our own operators. Both are imported at first boot from `deploy/compose/keycloak/import`.

| | |
|---|---|
| Image | `nava/keycloak` (built from `deploy/compose/keycloak/Dockerfile`, `start --optimized`) |
| Networks | `default`, `internal` |
| Listeners | `:8080` HTTP (public and back channel), `:9000` management (health; unpublished) |
| Host port | `127.0.0.1:18081` (`KEYCLOAK_PORT`) |
| DB role | `keycloak`, owner of database `keycloak`, connecting directly to `postgres:5432` |
| Introduced by | PLAN-001 T02 (TICK-51) |

## What talks to it

- Browsers and API clients log in on the published port.
- **nava-core**: discovery and JWKS on `keycloak:8080`, and its health check on `:9000` and the token endpoint.
- **nava-onboard**: creates the tenant organisation and its admin group (Admin API), removes them again when a failed setup is [cancelled](#removing-a-failed-setup-s75) (S75, story branch), and, since S23, the Keycloak client of a host app the operator registers.
- **Host apps** (S23): browsers sign users in through a host app's own public client, asking for `organization:<alias>`.
- **nava-groupsync**: reads users, groups and memberships (Admin API), and the org-unit groups under `/t/<tenant_id>/ou/`.

## The operators' realm (S67)

[ADR-016](../adr/adr-016.md) D12 (TICK-1493). Operators sign in at
`nava-operators`, not beside customers. In a shared realm, a customer's own
company login skips the one-time code.

| | |
|---|---|
| Who is in it | Operators only: no customer login systems, no organizations, no service accounts from `nava` |
| Sign-in | Clients `nava-operator-cli` (the command) and, since S65, `nava-operator-web` (the web app): password, then the role `nava-operator`, then a one-time code |
| Lockout | Brute-force lock on |
| Who trusts it | `nava-onboard` only. `nava-core` refuses its tokens, and `nava-onboard` refuses `nava`'s as operator tokens |
| Development | `operator@nava.test`, with a fixed development-only code secret; a code may be reused, so tests need not wait |
| Production | The file holds no user and no secret; a code works once |

- **Being in the realm is not enough.** An operator must also be on
  `nava-onboard`'s `NAVA_OPERATORS` list ([token validation](../security/01-token.md)).
- **`nava` holds no operator any more:** its role, user, clients, audience scope
  and sign-in flow are gone from both realm files. The production file also
  sets brute-force lock and a password policy.
- **An existing installation** has to be moved by hand once:
  [Upgrade: move operators](../operations/move-operators.md).
- **The web app's client `nava-operator-web` (S65, TICK-1498).** Public,
  code flow with PKCE S256 required, no password grant, exact redirect URIs
  and web origins. Its browser flow asks for the password, checks the
  operator role, then the one-time code, every time: there is no silent
  sign-in from a customer's session. Refresh and session limits are
  `nava-web`'s; a refresh token works once and is never offline.
  - In development its two redirect URIs are `http://localhost:${NAVA_OPERATOR_PORT}/`
    and `http://127.0.0.1:${NAVA_OPERATOR_PORT}/`, with matching web origins,
    filled in when the realm is imported.
  - The production file ships it with **no** redirect URI: the installer
    sets the exact `https://<operator host>/`.
  - A realm imported before S65 gets the client from
    `node tools/realm-upgrade/realm-upgrade.mjs --add-operator-web`, which
    never edits an existing client and refuses a wildcard or an `http://`
    address in a TLS realm
    ([`operators-realm.md`](../../../operator/operators-realm.md#a-realm-imported-before-this-release)).
  - **Unlike the command, the web sign-in offers a user with no code to set
    one up.** Never list an operator in `NAVA_OPERATORS` before their code is
    registered.

## Removing a failed setup (S75)

[ADR-018](../adr/adr-018.md) D4 and [E1](../adr/adr-018-e1.md) (TICK-1523,
`internal/identity/keycloak/removetenant.go`, story branch). When an operator
[cancels a setup](nava-onboard.md#cancel-a-failed-setup-s75), `nava-onboard`
removes from realm `nava` what the setup made, in this order:

1. Find the organization: search for `t-<tenant id>`, then for each email
   domain the tenant still owns. Keycloak matches a name or a domain, never an
   alias, so the alias is compared afterwards and must be exactly
   `t-<tenant id>`.
2. Disable the IdP, so nobody new signs in. Check it is linked to no other
   organization, and that every account passes the
   [account rule](../security/07-identity-boundary.md#cancelling-a-setup-deletes-accounts-s75).
3. Delete the accounts, then the organization, the IdP and the group.
4. Wait one second, then look for accounts by the tenant's email domains, for
   a sign-in that was under way.
5. Confirm everything is gone. Only Keycloak's own "not found" counts, not a
   proxy's 404.

Something already missing is not an error, so a repeat finishes a removal that
stopped. No new Keycloak permission was needed.

## The `nava_primary_org_unit` attribute (S31)

The `nava` realm user profile declares `nava_primary_org_unit`, a user's
primary org unit when they are in more than one. It is **admin-only**, for
view and edit, so users cannot set it themselves. Group sync reads it to pick
the user's primary unit (D-11-6; see [nava-groupsync](nava-groupsync.md#org-units-s31)).
Filling it from a tenant's own identity provider through a mapper is
deferred to a follow-up issue. Since S31 the realm fixture also seeds tenant
A's `EMEA`, `EMEA/Germany` and `APAC` units, the `/requesters` group and five
users for the S31 kit.

## Host-app clients (S23)

ADR-007 D1 and ADR-007-A1. A host app is a **public** Keycloak client with
PKCE (S256), the standard flow only, the `organization` scope optional and the
redirect URIs and web origins exactly as the operator sent them.
`POST /api/v1/operator/embedding-clients` creates it through
`identity.HostClientAdmin.EnsureHostClient` (`internal/identity/keycloak/hostclient.go`):
create, or adopt a client an earlier attempt created with the platform's
marker and the same configuration. A client without the marker, or with
another configuration, is never adopted or changed (409). Nothing is ever
deleted.

The realm file grants `service-account-nava-onboarding` `create-client` and
`view-clients` (never `manage-clients`), and pins the authenticated
client-registration policy "Allowed Client Scopes" to `basic, nava-idp,
nava-api-audience, organization`, so the onboarding account can register only
the host shape (`TestOnboardingAccountRegistersOnlyTheHostShape`).

**Signing in through a host app.** The host sends
`scope=openid organization:<organization_alias>` and
`kc_idp_hint=<idp_hint>`, both from `GET`/`PUT
/api/v1/embedding-clients/{client_id}` (`t-<tenant uuid>`, `idp-<tenant
uuid>`). The alias is a hint, never a trust input: the tenant still comes
from the signed `organization` claim through the binding. Keycloak's answers
are pinned by CI-E14a to d and CI-E15: an alias the user cannot use gives a
sign-in form, `invalid_scope`, or a token with no `organization` claim (then
401); **no issued token ever names an organization the user is not in** (the
E14 invariant). `nava-web` keeps the bare `organization` scope. The seed
tenants `tenant-a` and `tenant-b` do not follow the derived pair
(AR-TICK-843-05), so the S23 kit onboards its own tenants.

**`TestE14` runs only on full CI.** It is in the CI-5 stream of
`scripts/ci/identity-attacks.sh` (`-run '^(TestCI5|TestE14)$'`, build tags
`identitystack,ci5`), which needs the stack's Keycloak and runs only on a
full run: a pull request labelled **`ci:full`**, the daily run on `main`, or
a manual run. A task PR into a story branch is a fast run and does not run
it. **Any pull request that touches `internal/identity/`, `internal/identitystack/`, `deploy/compose/keycloak/` or `scripts/ci/identity-attacks.sh` must carry the
`ci:full` label**: the adapter, the realm, the Keycloak image and the script
that selects the tests are checked against a real Keycloak only there (review
standard: `docs/delivery/review-standard-identity.md`; the same paths are in
the `security` list of `docs/delivery/review-paths.yaml`).

## Integration clients (S24)

ADR-007 D4. A host backend is a **confidential** Keycloak client with a
service account (`client_credentials` only, no standard flow, no redirect
URIs or web origins). `POST /api/v1/operator/embedding-clients` with
`kind: integration` creates or adopts it through
`internal/identity/keycloak/integrationclient.go` (same marker rule as host
clients: an unmarked or browser client is never adopted), then adds its
service account `service-account-<clientId>` to the tenant's organization
`t-<tenant_id>` and to the requested groups under `/t/<tenant_id>/`. Before
any write it checks, read-only, that the account is in no other tenant's
organization or `/t/` group.

S24 gives `service-account-nava-onboarding` `manage-users` beside its other
roles: Keycloak 26.8.1 needs it to add an organization member (AR-030,
`TestOnboardingAccountFloor` pins the exact role list). The realm upgrade
step below reads the list from the realm file, so an upgraded stack gets it
too.

Keycloak puts the `organization` claim in a `client_credentials` token only
when the service account is in exactly one organization; in two, the claim
is missing and the API answers 401. Keycloak does not stop a second
membership being added by hand, so group sync checks it every cycle
([integration principals](../security/12-integration-principals.md)). The
secret is rotated in the admin console (Clients, Credentials, Regenerate),
never by a platform account: [rotate the secret](../operations/host-backends.md#3-rotate-the-secret).
`TestIntegrationClientBindingAgainstKeycloak` and
`TestEnsureIntegrationClientAgainstKeycloak` (`internal/identitystack`, full CI
only) check this against a real Keycloak.

## Upgrading the realm

Keycloak imports `realm-nava.json` only into a realm that does not exist yet
(`deploy/compose/README.md`). A fresh stack gets every realm change; a stack
upgraded from before S23 keeps the old realm, and there the operator
registration answers 500 (Keycloak refuses nava-onboard's client registration
with `403 insufficient_scope`). Run the upgrade step once after upgrading
(TICK-1277, PR #1089):

```
read -rs KEYCLOAK_ADMIN_PASSWORD; export KEYCLOAK_ADMIN_PASSWORD   # from a prompt or your secret store
KEYCLOAK_URL=<keycloak admin URL> node tools/realm-upgrade/realm-upgrade.mjs
```

- **Keep the admin password out of shell history.** Read it from a secret
  store or a prompt, as above, never inline on the command line.
- **Use HTTPS for a remote `KEYCLOAK_URL`.** Plain HTTP is fine only for the
  local default `http://127.0.0.1:18081`.

It reads the delta from the shipped realm file: it gives
`service-account-nava-onboarding` the `create-client` and `view-clients` roles
and creates or aligns the client-registration policies. It only adds and
aligns, except with `--remove-operators`, which removes the old operator setup
from `nava`. **Aligning also resets:** a registration policy you
changed locally goes back to the shipped value. Check the step's output and
apply your local changes again. A second run, or a run on a fresh realm, prints
`no changes`.

**Upgrading an existing installation to S46: running this step is
required.** Host clients the platform registered before S46 accept an
authorization-code flow **without PKCE** until it runs, and `nava-web` keeps
its password grant and its old token settings. `nava-core` cannot fix them
itself: `EnsureHostClient` refuses to adopt a client without S256
(`ErrClientConflict`) instead of editing it, because the onboarding account
has no `manage-clients` right (TICK-814).

Since ADR-013 (TICK-1374) the step also sets refresh-token rotation and the
session limits, requires PKCE S256 on `nava-web` and turns its password grant
off, and requires PKCE S256 on every host client the platform registered
(nava-core cannot: its account creates clients and never edits them). It does
not create `nava-test`, the password-grant client of the dev and CI realm
only: recreate a dev stack's volumes to get it. The production realm template
is `deploy/keycloak/realm-nava.production.json`; the installer writes
`nava-web`'s redirect URIs and web origins.

The console's client settings and why they are set so: [Console
sign-in](../security/13-console-sign-in.md#enforcement-point).

The S23 kit runs the same step; `TestRealmUpgrade*` in
`internal/identitystack/realm_upgrade_test.go` checks it against a real
Keycloak, starting from the pre-S23 realm. Runbook: `docs/operator/onboarding.md`.

## Boundary it enforces

**I2, the tenant comes only from a platform-verified source.** The issuer is pinned (`KC_HOSTNAME`), so a token's `iss` never follows the request's `Host` header. Every validator trusts exactly the customers' issuer; `nava-onboard` alone also trusts the operators' one. `TestComposeKeycloakIssuerPinned` and `TestEveryTokenValidatorTrustsPinnedIssuer` prove it.

[Back to the system map](index.md)
