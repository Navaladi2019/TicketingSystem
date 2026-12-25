---
title: "7. Identity boundary and deprovisioning"
section: security
status: delivered
sources: [docs/security/deprovisioning-identity-boundary.md, docs/security/identity-ci5.md, internal/groupsync, internal/identity/keycloak/directory.go, internal/identity/keycloak/admin.go, internal/identity/pgstore, internal/tenancy/isolation/registry.go, docs/security/accepted-risks.md, internal/identity/keycloak/removetenant.go]
evidence: [docs/security/deprovisioning-identity-boundary.md]
adrs: [ADR-001, ADR-013-A1, ADR-017, ADR-016, ADR-018]
invariants: [I2]
stories: [S3, S4, S5, S58, S68, S67, S75, S70]
tables: [principals, principal_preferences, groups]
packages: [internal/groupsync, internal/identitystack, internal/tenancy/isolation]
tests: [TestTICK1510SyncWithOutsideUsers, TestTICK1510GroupSyncNeverTouchesOutsideUsers, TestTICK1510GroupSyncNeverMakesStaffExternal, TestTICK1510TenantWall, TestTICK1510OldPoliciesFailTheOldBuild, TestRegisteredPaths, TestStackPathsExist, TestSelfServiceCannotChangeTenantRoleOrGroupAttributes, TestServiceAccountTokenCannotActInAnyTenant, TestTokenExchangeStaysDisabled, TestUserCannotSelfAssignOperatorRole, TestHostileSnapshotNeverTouchesAnotherTenant, TestTombstoneIsolatedPerTenant, TestDisableUserInAnotherTenantsSubtreeIsRefused, TestTenantACannotReachTenantBGroups, TestInviteCannotEnrolAnotherTenantsUser, TestInviteCannotSquatAnotherTenantsEmail, TestGetMeTombstonedAndDisabledPrincipals, TestChangesSince, TestUserDeletedDuringSnapshotIsTombstonedOnlyInItsTenant, TestUserStillThereOrUnreadableFailsOnlyItsTenant, TestDeletedUserReadsAre404, TestPrincipalPreferencesGrants, TestMyTimeZoneCrossTenant, TestMyTimeZoneSameTenantProbe, TestMyTimeZoneIntegrationPrincipal, TestNavaServiceAccountsCannotReachTheOperatorsRealm, TestNavaTokenShapedLikeAnOperatorCannotChangeOrReadTenantState, TestSyncRemovesAUserOfASuspendedTenant, TestAccountRule, TestRemoveTenantLeavesTheNeighbourAlone, TestRemoveTenantStopsAtAnAccountTiedElsewhere, TestCancelRepeatLeavesTheCorrectedTenantLive, TestAbandonTenantRefusesNonOperators]
---

## Boundary

A user removed from a group, or disabled, loses that access **within 10
minutes**, even while holding an unexpired token. Nobody can raise their own
tenant, role or group through Keycloak self-service, a service account,
token exchange or the operator role. Group sync and invitations act only
inside one tenant.

## Enforcement point

- **Groups and `enabled` come from the database, not the token.** The API
  reads the principal's groups and its `enabled` flag from the synced rows on
  every request (`pgstore.principalSQL`). Once one `nava-groupsync` cycle has
  applied a change, an unexpired token already sees it.
- **The bound (D-P9).** `nava-groupsync` runs at most every 5 minutes
  (`config.MaxGroupsyncInterval`), and the realm's access-token lifespan is at
  most 300 s.
- **Group sync is per tenant.** Each cycle applies one tenant's snapshot inside
  that tenant's transaction as `nava_groupsync`; a hostile snapshot that names
  another tenant's rows changes nothing there.
- **Outside users cannot hold up deprovisioning (S68).** Row-level security
  hides a tenant's outside users (`kind = 'external'`,
  [ADR-017](../adr/adr-017.md)) from group sync. A group sync built before
  S68 fails on one visible row, and that tenant's leavers would keep their
  access. The current build also skips rows with no Keycloak id. Group sync also
  cannot change an outside user, create one, or turn staff into one
  ([policies](../database/identity.md#outside-users-and-group-sync-s68)).
- **An outside user is cut off at once (S70).** Group sync plays no part: the
  administrator disables the person or their company, or blocks their domain, and the next
  request is refused ([how](14-outside-user-sign-in.md)). Their own employer's
  directory is not asked, so a leaver there keeps access while they can still
  read the mailbox (AR-TICK-176-02).
- **A user deleted while a tenant is read (TICK-1113).** Group sync reads the
  member lists first, then each user. It leaves a user out of the snapshot, and
  so tombstones the user in that tenant, only when two reads answer 404: the
  user's federated identities, then the user (`GET /users/{id}`). Any other
  answer to these two reads fails that tenant, and the cycle changes nothing in
  it.
  A 404 from Keycloak's token endpoint is never read as "gone"
  (`statusError.Is`). The rule looks at the status only, so it cannot tell
  Keycloak's 404 from a proxy's: `AR-TICK-1113-01` below, which TICK-1141 is
  to fix.
- **Keycloak.** The account console and profile cannot change any attribute
  that feeds a tenant, role or group claim; token exchange is disabled; service
  accounts carry no organization; `nava-operator` cannot be self-assigned, and
  an operator must also be on the adapter's allow-list
  ([token](01-token.md)).
- **Operator and tenant tokens do not cross.** A tenant admin's token is
  refused on `/api/v1/operator/*`; an operator token (audience
  `nava-operator-api` only) gets 401 on a tenant endpoint.
- **Operators have their own realm (S67, [ADR-016](../adr/adr-016.md) D12).**
  The service accounts of `nava` can reset passwords there, but can't read or
  change anything in `nava-operators`. So a stolen service secret no longer
  gives an operator account, once an installation has reached step 4 of
  [the move](../operations/move-operators.md). It is still serious for
  customers: the onboarding account's secret can add a signing key to `nava`,
  and so forge tokens for any tenant (AR-030).
- **Suspension does not stop deprovisioning (S67).** Group sync keeps running
  for a suspended tenant, so a person removed meanwhile has no access after the
  reactivation either.

- **Cancelling a failed setup deletes accounts (S75),** under a strict rule:
  [below](#cancelling-a-setup-deletes-accounts-s75).

```mermaid
sequenceDiagram
    participant U as User (unexpired token)
    participant KC as Keycloak
    participant GS as nava-groupsync (5 min or less)
    participant API as nava-core
    participant DB as PostgreSQL (RLS)
    U->>API: GET /api/v1/me
    API->>DB: principal + groups (tenant A)
    API-->>U: 200, group A1
    KC->>KC: admin removes the user from A1, or disables the user
    GS->>KC: changes since (tenant A)
    GS->>DB: delete the membership / enabled = false (tenant A's transaction)
    U->>API: GET /api/v1/me (same token)
    API->>DB: principal + groups
    API-->>U: 200 without A1, or 401 tenant_unresolved
```

## Cancelling a setup deletes accounts (S75)

[ADR-018](../adr/adr-018.md) D7. When an operator cancels a setup
that never finished, the people who had already signed in through it have
accounts in Keycloak. They must go, or their email addresses would block them
in the corrected setup. A mistake here would delete a live customer's user, so
an account is deleted only with **one proof and no tie elsewhere**:

| | Requires |
|---|---|
| Proof 1: signed in | It has a login link, and every link is to this tenant's own IdP |
| Proof 2: stopped halfway | No login link; its email is in a domain the tenant **still owns**; it was created after the tenant's row |
| No tie elsewhere | Not a service account; no credential; no role but the default; no group outside `/t/<tenant id>`; no other organization |

- **If it fails,** an account linked to the IdP or in the organization stops
  the cancel with 409 `abandon_conflict`, and a person decides. One found only
  by its email domain is left alone and counted in the log.
- **Read again before each delete.** A fact that cannot be read never counts
  as a pass.
- **"Still owns" protects the corrected customer.** Once the domain is freed it
  can belong to the new tenant, so a repeated cancel no longer searches by it.
- **Only the tenant's own organization** is deleted: its alias must be exactly
  `t-<tenant id>`. One that holds the domain under another alias is left alone.
- **Who can cancel:** operators only. The tenant id comes from the path, and is
  parsed once, after the operator token is verified (D11).

## A person's own preferences (S58)

`principal_preferences` holds one person's display time zone in one tenant
([ADR-013-A1](../adr/adr-013-a1.md)). Two boundaries apply:

- **Between tenants, the database.** Forced RLS with the tenant predicate, and
  a foreign key that includes `tenant_id`. `nava_worker`, `nava_relay` and
  `nava_groupsync` have no privilege on the table, so no workflow can read a
  display preference and use it for business time.
- **Within a tenant, the application only.** Every query uses the tenant and
  principal ids of the token's principal, and the body may not name either.
  No database rule stops a handler bug from reaching a colleague's row: this
  is `AR-TICK-1448-01` below.

## Proving tests

The eight T26 cases (TICK-82), one named test or registered path each:

| # | Case | Test |
|---|---|---|
| 1 | A group removal takes effect within 10 minutes | path `T26-1` in `TestRegisteredPaths` (real `groupsync.Syncer` between two calls with one token) |
| 2 | A disabled user's token stops working within 10 minutes | path `T26-2` in `TestRegisteredPaths` |
| 3 | Self-service cannot change a tenant, role or group attribute | `TestSelfServiceCannotChangeTenantRoleOrGroupAttributes` |
| 4 | A service-account token cannot act in any tenant | `TestServiceAccountTokenCannotActInAnyTenant` |
| 5 | Token exchange stays disabled | `TestTokenExchangeStaysDisabled` |
| 6 | A tenant admin token is refused on operator routes | path `T26-6` in `TestRegisteredPaths` |
| 7 | A user cannot self-assign `nava-operator` | `TestUserCannotSelfAssignOperatorRole` |
| 8 | An operator token on a tenant endpoint gets 401 | path `T26-8` in `TestRegisteredPaths` |

Cases 3, 4, 5 and 7 need the real Keycloak and run in
`make stack-test-identity`; the isolation report lists them as `STACK`.

Operators and suspended tenants (S67): `TestNavaServiceAccountsCannotReachTheOperatorsRealm`
(real Keycloak), `TestNavaTokenShapedLikeAnOperatorCannotChangeOrReadTenantState`
and `TestSyncRemovesAUserOfASuspendedTenant`.

Group sync and invitations across tenants: `TestHostileSnapshotNeverTouchesAnotherTenant`,
`TestTombstoneIsolatedPerTenant`, `TestTenantACannotReachTenantBGroups`,
`TestDisableUserInAnotherTenantsSubtreeIsRefused`,
`TestInviteCannotEnrolAnotherTenantsUser`, `TestInviteCannotSquatAnotherTenantsEmail`,
`TestGetMeTombstonedAndDisabledPrincipals`.

Outside users and group sync (real PostgreSQL):

| Case | Test |
|---|---|
| With outside users in tenants A and B, A's sync succeeds, a leaver loses access, and no outside row changes | `TestTICK1510SyncWithOutsideUsers` |
| Group sync cannot read, update or insert an outside user | `TestTICK1510GroupSyncNeverTouchesOutsideUsers` |
| It cannot turn staff into an outside user | `TestTICK1510GroupSyncNeverMakesStaffExternal` |
| In A's transaction, none of B's rows are visible; with no tenant set, 0 rows | `TestTICK1510TenantWall` |
| Red proof: with the old policies, the old query fails on an outside user | `TestTICK1510OldPoliciesFailTheOldBuild` |

Cancelling a failed setup:

| Case | Test | Runs on |
|---|---|---|
| The account rule, case by case | `TestAccountRule` | Unit |
| A live neighbour is untouched | `TestRemoveTenantLeavesTheNeighbourAlone` | Real Keycloak |
| An account tied elsewhere stops the cancel | `TestRemoveTenantStopsAtAnAccountTiedElsewhere` | Real Keycloak |
| A repeat never touches the corrected tenant's people | `TestCancelRepeatLeavesTheCorrectedTenantLive` | Real Keycloak |
| Anyone but an operator is refused | `TestAbandonTenantRefusesNonOperators` | Real PostgreSQL |

A person's own preferences:

| Case | Test |
|---|---|
| A token aimed at another tenant changes only its own row | `TestMyTimeZoneCrossTenant` |
| A body naming a colleague is refused and changes nothing | `TestMyTimeZoneSameTenantProbe` |
| An integration principal gets `403`, and a raw insert fails | `TestMyTimeZoneIntegrationPrincipal` |
| No role but `nava_app` has a privilege; `nava_app` has no `DELETE` | `TestPrincipalPreferencesGrants` |

A user deleted while a tenant is read:

| Case | Test | Runs on |
|---|---|---|
| Two 404s leave the user out; one 404, another status or a token-endpoint 404 fails the tenant | `TestChangesSince` | Fake Keycloak, no database |
| The user is tombstoned in their tenant; the other user and the other tenant are unchanged | `TestUserDeletedDuringSnapshotIsTombstonedOnlyInItsTenant` | Fake Keycloak, real PostgreSQL |
| The second read answers 200 or 500: the tenant fails and keeps its rows, the other tenant syncs | `TestUserStillThereOrUnreadableFailsOnlyItsTenant` | Fake Keycloak, real PostgreSQL |
| Keycloak answers 404 to both reads of a deleted user | `TestDeletedUserReadsAre404` | Real Keycloak (`make stack-test-identity`) |

## Fixture that turns it red

`TestStackPathsExist` fails when a stack case's named test is renamed or
deleted, so the four Keycloak-only cases cannot silently drop out of the
report. Cases 1 and 2 call the real handler with the same token before and
after the sync cycle, and require the first call to show the group (or to
succeed), so a case that never had the access cannot pass.

## Accepted risks

<!-- gen:accepted-risks ids=AR-022,AR-030,AR-038,AR-045,AR-S8-01,AR-TICK-529-04,AR-TICK-1113-01,AR-TICK-1448-01,AR-TICK-1448-02,AR-TICK-1479-05,AR-TICK-1486-01,AR-TICK-1486-03,AR-TICK-1486-05,AR-TICK-1632-01 -->

## Related

- [nava-groupsync](../system/nava-groupsync.md), [Keycloak](../system/keycloak.md).
- Full case notes: [deprovisioning-identity-boundary.md](../../../security/deprovisioning-identity-boundary.md).
