---
title: "Access control and masks"
section: database
status: delivered
tables: [acl_versions, record_shares, access_change_request, tenants, group_members]
adrs: [ADR-001, ADR-010, ADR-010-A1, ADR-010-A2, ADR-010-A6, ADR-010-A7, ADR-012-A1]
stories: [S10, S30, S31, S12, S50, S53]
sources: [docs/data/acl-tables.md, docs/data/acl-versions-shape-check.md, db/migrations/20261119100000_acl_rules_valid_format2.sql, db/migrations/20261119100100_acl_versions_bytes_validate.sql, db/migrations/20261121000100_acl_tenant_ids_org_units.sql, db/migrations/20261121161036_acl2_under_sets_cap.sql, db/migrations/20261201120300_acl_op_internal.sql, db/migrations/20261210130200_acl_op_transition.sql, internal/onboard/acl.go, db/grants.yaml, db/migrations/20261213080000_acl_policy_fields.sql, docs/data/acl-format2-checks.md, docs/data/access-change-request.md, db/migrations/20261214103000_access_change_request.sql, db/migrations/20261214103100_access_change_request_validate.sql, db/migrations/20261214160000_two_person_guard.sql, db/migrations/20261217100000_access_two_person_operator.sql]
tests: [TestTICK940Format2Fixtures, TestTICK940Caps, TestTICK940ForeignIDs, TestTICK940ByteCeilings, TestTICK940WorkerCannotPublish, TestTICK940MigrationOverFormat1Rows, TestTICK1059UnderSetsCap, TestTick902ACLOpInternal, TestInternalOpValidation, TestTick1404ACLOpTransition, TestTick1550ACLPolicyFields, TestTick1550ACLPolicyFieldsDownAndUp, TestTick1419Grants, TestTick1419Checks, TestTick1419TenantIsolationAndCommitCheck, TestTick1419NewColumns, TestTick1419DownAndUp, TestTick1420GuardRefusesTurningOff, TestTick1420SettingChangesAreAudited, TestTick1420OperatorPathStaysOpen, TestTick1420ActivationEntryIsNotTheOverride, TestTick1420FilingCannotPreApprove, TestTick1420DecisionIsFinal, TestTick1420GuardDownAndUp, TestA6AddedAtSurvivesResync, TestTick1422OnboardRoleOnTenants, TestTick1422OnboardCannotCarryStateWithTheOverride]
---

Authorization runs inside the query (ADR-001 I5), from two insert-only
tables (S53 adds a third table, `access_change_request`, for
[changes that wait for a second admin](#change-requests-accesschangerequest-s53)):

- **`acl_versions`**: one immutable row per published ACL version of an
  entity type. `rules` and `masks` are JSON documents, each checked by a
  `CHECK` that calls the `acl_*_valid` functions. **There is no mask table.**
  Field masks are the `masks` document of the ACL version, read together with
  its rules.
- **`record_shares`**: per-record shares to a principal or a group. Each of
  the two typed columns has its own foreign key, so a share cannot name a
  principal or group that does not exist.

Neither table is updated or deleted; a new ACL is a new version. Publishing
an ACL is audited under its own subject type, `acl_policy`.

## What the database checks on an `acl_versions` insert (S30, S31)

Since S30 (TICK-940, ADR-010 D4 and ADR-010-A1) `rules` holds either an S10
format-1 array or a format-2 document (`{"format": 2, "conditions": [...],
"policies": [...]}`). Every new version is stored as format 2; format-1 rows
already stored stay as they are and are converted when read. The database
repeats the route's checks, so a row that bypasses the route still cannot
store a broken or oversized document:

| Check | Object | Refuses |
|---|---|---|
| Byte ceiling on `rules` | `acl_versions_bytes_rules_check`: `NOT (rules ? 'format') OR octet_length(rules::text) <= 131072` | a format-2 `rules` over 128 KiB |
| Byte ceiling on `masks` | `acl_versions_bytes_masks_check`: `octet_length(masks::text) <= 131072` | `masks` over 128 KiB |
| Format-2 grammar and caps | `acl_versions_rules_check`, through the `acl2_*` functions | unknown node kinds, bad names, unresolved refs, cycles, depth over 8, more than 16 children, 64 policies or 128 leaves; since S31, more than 4 distinct `under` start sets in one policy, refs expanded (`under_sets_exceeded`, TICK-1059) |
| Ids belong to the tenant | trigger `acl_versions_tenant_ids` (`AFTER INSERT`, `SECURITY INVOKER`) | a group or user id that is not the row's tenant's, or (since S31, TICK-947) an `under` id that is not a **live** org unit of the row's tenant |

The two `bytes_` constraints are named so that PostgreSQL, which runs
`CHECK`s in name order, refuses an oversized row before any walk of it.
They were added `NOT VALID` and validated in a separate migration. The
128 KiB ceiling is the top of the operator setting
[`NAVA_ACL_MAX_DOCUMENT_BYTES`](../operations/acl-document-limit.md); the
route enforces the configured (lower or equal) limit first. A refusal
carries a JSON `DETAIL` with the column, code and pointer, which the route
maps to the same 422 it would have given itself.

**Only `nava_app` inserts into `acl_versions`** (ADR-010-A1 A1-3). It is the
only role in the `acl_versions_insert` policy and with `INSERT` on the table
and `EXECUTE` on the check functions. `nava_worker` reads versions but cannot
publish one. See [Roles and grants](roles-and-grants.md).

## The op `internal` (S12)

On the S12 story branch (`TICK-338/comments-notes-links`, not yet on `main`)
a rule may grant a third op beside `read` and `write`: **`internal`**. It lets
the rule's subject read and add **work notes** (internal comments, see
[Comments, work notes and links](comments-links.md)) on the records the rule
matches (S12 D-3-22, PLAN-003 D-3-30). No rule grants it unless it names it,
so by default nobody sees work notes: fail closed. Masks never involve it.

Migration `20261201120300` widens the ops list in the two check functions,
`acl_rules_valid` (format 1) and `acl2_problem` (format 2), exactly as
`authz.ValidOp` does in Go. Any other op is still refused at the same pointer
with the same code. Only the function bodies change; the `CHECK` keeps its
name and its validated state, because accepting one more value cannot fail a
stored row.

**The default incident ACL** (`onboard.DefaultIncidentRules`) grants
`internal` to the `default-admins` rule and the `default-service-desk` rule
(the incidents assigned to one of the agent's groups), never to a requester
rule. A requester therefore sees public comments on their own ticket and can
reply, but never sees a work note.

**Tenants onboarded before S12 have no `internal` grant.** Their stored ACL
was published without it, and S12 does not migrate stored ACLs. Until a
tenant admin republishes the incident ACL with `internal` on the agents'
rules (`PUT /api/v1/entity-types/incident/access`), their agents get `403
forbidden` when adding a work note and see none. Nothing leaks in the
meantime: the gap fails closed. A fresh stack and every tenant onboarded
after S12 get the grant from the default ACL.

## The op `transition` (S50)

Delivered by [S50](../stories/s50.md). Migration
`20261210130200` changes the same two check functions to accept the op
[`transition`](../system/core-acl.md#the-op-transition-s50) with its `to` list
of target states. For a format-2 document they refuse a malformed pair with the
code and pointer the route uses, and count `to` entries as leaves. Only the function bodies change,
so the `CHECK` stays validated.

Whether a `to` state exists is checked by the route and by onboarding, not here:
a `CHECK` cannot read the type's definition.

## Write fields (ADR-010-A7)

Migration `20261213080000_acl_policy_fields` (TICK-1550) changes the same two
check functions, `acl_rules_valid` (format 1) and `acl2_problem` (format 2), to
accept a [`fields`](../system/core-acl.md#write-fields-adr-010-a7) list beside
`write`. They refuse, with the code and pointer the route uses:

| Problem | Code | Pointer |
|---|---|---|
| `fields` on a policy without `write` | `value` | `.../fields` |
| An empty list | `empty` | `.../fields` |
| A repeated name | `duplicate` | the second entry, `.../fields/<i>` |
| Not an array of strings | `type` | `.../fields` or the entry |

Only the function bodies change. No stored row could hold the key before, so
the `CHECK` stays validated. Whether a name is a top-level schema property is
checked by the route and by onboarding (`field`), not here: a `CHECK` cannot
read the type's definition. Run the down migration only while no stored ACL
has `fields`.

## Change requests: `access_change_request` (S53)

Story [S53](../stories/s53.md) (TICK-1419, TICK-1420, TICK-1422;
[ADR-012-A1](../adr/adr-012-a1.md) A1-8, A1-12). The design note is
[`docs/data/access-change-request.md`](../../../data/access-change-request.md).
Migrations: `20261214103000_access_change_request` and its validate step
`20261214103100`, the guard `20261214160000_two_person_guard`, and the
operator override `20261217100000_access_two_person_operator`.

A widening access change waits in this table for a second tenant admin. One
row is one request, of one of two kinds:

| `kind` | Holds | Approval does |
|---|---|---|
| `acl` | `definition_id`, `base_acl_version`, the canonical `rules` and `masks` | publishes the stored bytes as the next `acl_versions` row, `published_by` the approver, `change_request_id` this request; `applied_version` records the version |
| `setting` | `setting_value` (`false`: turn the two-person rule off) | sets `tenants.access_two_person` |

`state` is `pending`, `approved`, `rejected` or `withdrawn`. **Expired and
stale are not states**: they are computed at read and decide time from the
database `now()` against `expires_at`, and from the current ACL version
against `base_acl_version`. `expires_at` is set by the writer from
`NAVA_ACCESS_REQUEST_TTL` (1 h to 30 days, default 7 days).

| Constraint | Rule |
|---|---|
| `access_change_request_acl_columns_check` | The `acl` columns are set exactly for `kind = 'acl'`, `setting_value` exactly for `setting`. |
| `access_change_request_applied_check` | `applied_version` is set exactly when an `acl` request is `approved`. |
| `access_change_request_applied_key` (unique, partial) | A published version comes from at most one request. |
| `access_change_request_decision_check` | `decided_by` and `decided_at` are set together, exactly when `state <> 'pending'`. |
| `access_change_request_approver_check` | An approved request has `decided_by <> requested_by`. |
| `access_change_request_withdrawer_check` | Only the requester withdraws. |
| `access_change_request_expires_check`, `reasons_check`, `kind_check`, `state_check`, `base_version_check` | `expires_at > created_at`; `reasons` is a JSON array; closed vocabularies. |

**Access.** `nava_app` may SELECT; INSERT every column except `state`,
`created_at`, `decided_by`, `decided_at` and `applied_version`, so a request is
always filed pending, at `now()` and undecided; and UPDATE only those decision
columns. No role may DELETE: a request is withdrawn, never removed. RLS is
enabled and forced, with the canonical tenant predicate. Every key leads with
`tenant_id`; `access_change_request_list (tenant_id, state, created_at)` serves
the list route.

**Audit.** The `audit_commit_check` trigger is attached with the subject type
`access_change_request` (subject id the request id): every INSERT and every
change of a decision column needs an audit entry about the request in the same
transaction, or the commit fails. See [Audit log](audit.md#access-change-requests-s53).

### New columns on existing tables

All three are catalogue-only: no table is rewritten.

| Column | Meaning |
|---|---|
| `acl_versions.change_request_id` | The request a version was approved from; NULL for a direct publish. The foreign key proves only that the request exists in the same tenant: the request's own `applied_version` says which version it produced. |
| `group_members.added_at` | When a membership started (`DEFAULT now()`). An approver's admin membership must be older than the request. Group sync keeps the value on an unchanged membership (`TestA6AddedAtSurvivesResync`); removing and re-adding a member resets it, which fails closed. A NULL refuses the approval. See [Identity](identity.md). |
| `tenants.access_two_person` | The two-person rule, `NOT NULL DEFAULT true`: on for every tenant, existing ones included. See [Tenancy](tenancy.md#the-two-person-rule-tenantsaccesstwoperson-s53). |

### The guard on `tenants.access_two_person`

A column grant cannot say "only with an approval", so the database checks it.

```mermaid
flowchart TD
    A["nava_app updates tenants.access_two_person"] --> B{"true to false?"}
    B -- yes --> C{"setting request of this tenant, for false,<br/>approved with decided_at = now()?"}
    C -- no --> D["42501, at the statement"]
    C -- yes --> E{"tenant_setting audit entry<br/>in this transaction?"}
    B -- "no, false to true" --> E
    E -- no --> F["23514, at COMMIT"]
    E -- yes --> G["committed"]
```

| Trigger | Refuses |
|---|---|
| `tenants_access_two_person_guard` (BEFORE UPDATE on `tenants`, `nava_app`) | Turning the rule off without a setting request approved in the same transaction: 42501. |
| `tenants_access_two_person_audit_commit_check` (deferred, `nava_app`) | Any change of the setting without a `tenant_setting` entry for the tenant in the same transaction: 23514 at COMMIT. |
| `access_change_request_decide_once` (BEFORE UPDATE on `access_change_request`, `nava_app`) | Changing a decided request, or a `decided_at` other than the database's `now()`: 42501. Without it an old approval could be stamped again and pass the guard. |
| `tenants_access_two_person_operator_audit_check` (deferred, `nava_onboard` only) | The operator override without an `update` platform audit entry for the tenant in the same transaction: 23514 at COMMIT. An activation's `state_change` entry does not count. |

The operator override (`nava-onboard two-person-off`, see
[nava-onboard](../system/nava-onboard.md#turning-the-two-person-rule-off-for-a-one-admin-tenant-s53))
runs as `nava_onboard`. It has SELECT and UPDATE on the one column, and the
policy `tenants_onboard_two_person` lets it update its own tenant only while
it is `active`. Since [S63](tenancy.md#states-and-suspension-s63) two triggers
back that up: `tenants_access_two_person_suspended_guard` refuses the override
on a suspended tenant, and `tenants_state_transition` refuses any illegal
change of `state`. Both raise 42501.

The guard does not check who approved. That the approver is a tenant admin, a
person, and separate from the requester is checked in Go
(`authz.ApproveChangeRequest`, see [Core: record ACL](../system/core-acl.md#two-person-approval-s53)).

## Diagram

<!-- gen:er area=acl -->

## Tables

<!-- gen:tables area=acl -->
