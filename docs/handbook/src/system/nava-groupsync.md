---
title: "nava-groupsync"
section: system
status: delivered
sources: [db/migrations/20261210205000_principals_hide_outside_users.sql, compose.yaml, cmd/nava-groupsync/main.go, db/grants.yaml, internal/groupsync/apply.go, internal/groupsync/closure.go, internal/groupsync/groupsync.go, internal/identity/keycloak/directory.go, deploy/compose/prometheus/rules/groupsync.yml, docs/data/org-units.md, docs/data/org-unit-closure.md]
adrs: [ADR-001, ADR-002, ADR-010, ADR-010-A2, ADR-010-E4, ADR-017]
stories: [S31, S68]
tables: [org_units, org_unit_members, org_unit_closure]
packages: [cmd/nava-groupsync, internal/groupsync]
invariants: [I3]
tests: [TestTICK1510SyncWithOutsideUsers, TestE5GroupsyncCannotRekeyGroups, TestTwoSyncersNeverSyncOneTenantConcurrently, TestGroupsyncAccountFloor, TestOrgMembersAndPrimaryWritten, TestOrgUnitWithMembersRemovedAndRevived, TestOrgSubtreeMaxReported, TestClosureFollowsTheTree, TestClosureDriftCheckComparesSetsNotCounts, TestClosureUnrootedUnitIsReported, TestUnderClosureAgreementNestedMovedAndTombstoned, TestChangesSince]
---

Mirrors each tenant's users, groups, memberships and org units under `/t/<tenant_id>/` from Keycloak into the identity tables, every `NAVA_GROUPSYNC_INTERVAL` (default 5m, at most 5m). A principal resolves (`GET /api/v1/me`) only after a cycle has synced it. `--once` runs one cycle and exits.

| | |
|---|---|
| Network | `internal` |
| Listeners | `:9090` admin only |
| Host port | none (tunnel 19092) |
| DB role | `nava_groupsync` through PgBouncer |
| Talks to | keycloak (Admin API read, client `nava-groupsync`); pgbouncer; otel-collector |
| Introduced by | PLAN-001 T21b (TICK-234) |

## A user deleted while a tenant is read (TICK-1113)

The cycle leaves that user out and goes on, and writes one INFO line per tenant:
`directory snapshot: users deleted while it was read were left out`, with
`tenant_id` and `users_gone` (a count; no user is named). No line is written
when nobody is gone. When the reads do not agree that the user is gone, the
tenant fails with `group sync failed; tenant rolled back`. The rule and its
tests: [Identity boundary](../security/07-identity-boundary.md#enforcement-point).

A `users_gone` close to the tenant's number of users is a reason to look at
what answers for Keycloak: a proxy that answers 404 gives the same line
(`AR-TICK-1113-01`). A 404 on the tenant's root group writes no such line. Its
signs are the WARN line `group sync: the tenant's admins group was deleted in
the directory; the tenant has no admin until one is recorded`, or a
`principals_tombstoned` close to the tenant's number of users in `group sync
applied`.

## Outside users (S68)

Group sync deals only with people who are in Keycloak: staff and integration
principals. Row-level security hides `principals` rows of kind `external`
(outside users, [ADR-017](../adr/adr-017.md)) from `nava_groupsync`, and
`applyPrincipals` skips any row with no Keycloak id. So an outside user never
stops a tenant's sync and is never tombstoned by it. No such row can exist yet.
Policies: [Identity and directory](../database/identity.md#outside-users-and-group-sync-s68).

## Org units (S31)

Since S31 the org-unit tree drives the `under` access leaf, so group sync
writes three tables per tenant, in the same transaction as the rest of that
tenant's sync ([Org units](../database/org-units.md)):

- **`org_units`.** A unit that vanished from Keycloak is tombstoned
  (`deleted_at` set), and so are its descendants. Its memberships are deleted
  first, because the live foreign key refuses a member of a tombstoned unit.
  A unit that comes back is revived on the same id. Units are never deleted.
- **`org_unit_members` and the primary unit (D-11-6).** Each user's units,
  with one primary: the user attribute `nava_primary_org_unit`, else the
  user's only unit, else none. The attribute is declared in the `nava` realm
  user profile with admin-only view and edit, so users cannot set it
  ([Keycloak](keycloak.md)).
- **`org_unit_closure`.** A run that touched units replaces only the closure
  rows of the touched subtrees (TICK-1054); an empty stored closure (the first
  import included) takes the full rebuild. An **applied** run that touched no unit compares
  the stored and the live closure as sets and rebuilds on drift. Since TICK-1166 every
  tenant is also compared on the first cycle that holds its lock one hour or more after
  the last committed comparison (unchanged cycles and runs that touched units
  included), in a savepoint: a failed comparison does not undo the run's revocations
  and the tenant stays due. The timer is in memory, so a restart compares on the
  first cycle. Both run under the per-tenant advisory lock.
  [ADR-010-E4](../adr/adr-010-e4.md) records this; a wrong row outside the touched
  subtrees lasts at most 1 hour plus one cycle, except while the tenant's sync
  fails (`AR-TICK-1118-01`).
- **Unrooted check (TICK-1058).** After every rebuild call, and on every
  unchanged-snapshot cycle, it counts the tenant's live units with no closure
  self row. Such a unit is outside every region. A count above 0 is reported
  and **does not fail the sync**: failing would repair nothing and would hold
  back that tenant's tombstones and group removals.
- **Never refuses a sync on size (TICK-1072).** A large tree raises an alert,
  nothing else, so deprovisioning is never held back.

| Metric (no tenant label, T01) | What it is | Alert |
|---|---|---|
| `groupsync_org_subtree_max` | Histogram, once per tenant in every cycle that gets the lock and succeeds: the most live units under any one unit a user belongs to | None |
| `groupsync_org_units_live_max` | Gauge, set once per cycle: the largest live-unit count of any tenant visited | `GroupsyncOrgUnitsAboveCertified`: above 10,111 for 10 minutes, the tree ADR-010-A2 is certified to (A2-7) |
| `groupsync_org_closure_unrooted_units` | Counter: live units found with no closure self row; a unit that stays unrooted adds to it again every cycle, so its value is not a number of units | `GroupsyncOrgUnitsUnrooted`: any increase in 15 minutes (TICK-1116). It can miss the first sample of a series that starts at 1; the WARN line, which repeats every cycle, covers that case |

No metric names a tenant. The unrooted WARN line does, and so does the INFO
line "largest live org-unit tree" (`tenant_id`, `live_org_units`), logged when
the largest tenant or its count changes (TICK-1132). A
`--once` run exits with its own metrics, so `groupsync_org_units_live_max`
has no sample until the long-running service's first cycle; the cycle's log
line carries `org_subtree_max` and `org_closure_rows`.

## Boundary it enforces

**I3.** `nava_groupsync` may write only the identity tables, and cannot re-key a group: `TestE5GroupsyncCannotRekeyGroups`. Its Keycloak account holds only the roles the sync needs: `TestGroupsyncAccountFloor`.

[Back to the system map](index.md)
