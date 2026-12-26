# Two-person access change requests (TICK-1419, TICK-1420)

Design: ADR-012-A1 A1-8, A1-12, Consequences, A6
(`docs/adr/ADR-012-A1-ai-drafted-access-two-person.md`). Plan: PLAN-013-A1
(`docs/delivery/plan-adr-012-a1.md`, D-13A1-6, D-13A1-7). Schema:
`db/migrations/20261214103000_access_change_request.sql` and its validate
step `20261214103100`; the guard is
`db/migrations/20261214160000_two_person_guard.sql`. Tests:
`internal/db/dbtest/access_change_request_test.go`,
`internal/db/dbtest/two_person_guard_test.go`,
`internal/groupsync/added_at_integration_test.go`, isolation registry entries
in `internal/tenancy/isolation/registry.go`.

## Model

```mermaid
erDiagram
    tenants ||--o{ access_change_request : "tenant_id"
    entity_definitions ||--o{ access_change_request : "(tenant_id, definition_id), kind acl only"
    principals ||--o{ access_change_request : "requested_by, decided_by"
    access_change_request ||--o| acl_versions : "(tenant_id, change_request_id)"
    principals ||--o{ group_members : "principal_id"

    access_change_request {
        uuid tenant_id PK
        uuid id PK
        text kind "acl | setting"
        uuid definition_id "acl only"
        int base_acl_version "acl only"
        jsonb rules "acl only, canonical"
        jsonb masks "acl only, canonical"
        bool setting_value "setting only"
        jsonb reasons "array"
        uuid requested_by
        uuid ai_run_id "no FK until TICK-1432"
        text state "pending | approved | rejected | withdrawn"
        timestamptz created_at
        timestamptz expires_at "set by the writer"
        uuid decided_by
        timestamptz decided_at
        int applied_version "approved acl only, single use"
    }
    acl_versions {
        uuid change_request_id "new, NULL unless from a request"
    }
    group_members {
        timestamptz added_at "new, DEFAULT now()"
    }
    tenants {
        bool access_two_person "new, NOT NULL DEFAULT true"
    }
```

## Constraints

| Constraint | Rule |
|---|---|
| `access_change_request_acl_columns_check` | `acl`: `definition_id`, `base_acl_version`, `rules`, `masks` set, `setting_value` NULL. `setting`: the reverse. |
| `access_change_request_applied_check` | `applied_version` is set exactly when `state = 'approved' AND kind = 'acl'`. |
| `access_change_request_applied_key` (unique, partial) | `(tenant_id, definition_id, applied_version) WHERE applied_version IS NOT NULL`: a published version comes from at most one request. |
| `access_change_request_decision_check` | `decided_by` and `decided_at` are set together, exactly when `state <> 'pending'`. |
| `access_change_request_approver_check` | An `approved` request has `decided_by <> requested_by`. |
| `access_change_request_withdrawer_check` | A `withdrawn` request has `decided_by = requested_by`. |
| `access_change_request_expires_check` | `expires_at > created_at`. Bounds (1 h to 30 d, default 7 d) are the writer's platform config. |
| `access_change_request_reasons_check` | `reasons` is a JSON array. |
| `kind_check`, `state_check`, `base_version_check` | Closed vocabularies; `base_acl_version >= 0`. |

Expired and stale are not states: they are computed at read and decide time
from database `now()` and the current ACL version (A1-8).

## Access

- `nava_app`: SELECT; INSERT of every column except `state`, `created_at`,
  `decided_by`, `decided_at` and `applied_version`, so a request is always
  filed pending, at `now()` and undecided; UPDATE of `state`, `decided_by`,
  `decided_at`, `applied_version` only. No DELETE (a request is withdrawn).
  The keys and the stored content cannot change after filing. No other role
  has any privilege. RLS is enabled and forced, one policy per command,
  canonical tenant predicate on `tenant_id`.
- `nava_app` also reads and updates `tenants.access_two_person` (the publish
  gate, the setting route and a setting request's approval). That update is
  audited as `tenant_setting`, so it is a `mirror_exempt` column of the
  platform `tenants` entry, like `time_zone` and `display_name`.
- Every tenant-scoped query leads with `tenant_id`: the primary key serves
  get and lock by id, `access_change_request_list (tenant_id, state,
  created_at)` serves the list, and the single-use key serves lookups by
  definition.

## Gate and decisions in Go (TICK-1420)

`internal/authz/twoperson.go` (gate, approver checks, audit entries) and
`internal/authz/changerequest.go` (the four operations). Tests:
`internal/server/two_person_integration_test.go`,
`internal/server/two_person_security_integration_test.go`,
`internal/authz/twoperson_test.go`.

`publishRaw` holds the only insert into `acl_versions`, so every publish path
meets the gate, under the definition's row lock:

```mermaid
flowchart TD
    P["publishRaw: PUT access, PublishIfNone,<br/>LimitWriteFields, the test seam"] --> V{"has the type a version?"}
    V -- no --> I["insert the version and its audit entry"]
    V -- yes --> C{"ClassifyChange against the newest version"}
    C -- narrowing --> I
    C -- widening --> S{"tenants.access_two_person?"}
    S -- off --> I
    S -- on --> R["ErrSecondApprovalRequired with the reasons,<br/>nothing written"]
    A["ApproveChangeRequest"] --> Q{"request row: approved with decided_at = now(),<br/>by this publisher, same definition, version and bytes?"}
    Q -- yes --> I
    Q -- no --> R
```

The approval reaches `publishRaw` in an unexported field that only
`approveACL` sets. `TestAccessVersionsAreInsertedBehindTheGate` checks both
that and the single insert.

| Operation | Order of checks | Errors |
|---|---|---|
| `CreateChangeRequest` | No AI run, admin, user, base version is the newest, ids are the tenant's, widening | `ErrAIRunNotAccepted`, `ErrForbidden`, `ErrRequesterNotUser`, `ConflictError`, `InvalidPolicyError`, `ErrNotWidening` |
| `ApproveChangeRequest` | Lock the request, then the definition. User, first-party client (ADR-012-E7), admin, not the requester, separate. Pending, not expired, not stale. Stored policy checked again, same bytes, still widening. | `ErrNoChangeRequest`, `ErrForbidden`, `ErrApproverNotUser`, `ErrApproverClient`, `ErrApproverIsRequester`, `ErrApproverNotSeparate`, `ErrRequestDecided`, `ErrRequestExpired`, `ErrRequestStale`, `InvalidPolicyError`, `ErrNotWidening` |
| `RejectChangeRequest` | Lock, admin, pending | `ErrNoChangeRequest`, `ErrForbidden`, `ErrRequestDecided` |
| `WithdrawChangeRequest` | Lock, requester, pending | `ErrNoChangeRequest`, `ErrNotRequester`, `ErrRequestDecided` |

- **Separate** means: the requester is a user, not an integration; no shared
  email (compared without case and surrounding space); no shared federated
  identity (provider and user id); and an admin membership older than the
  request. Unknown is refused: a missing or blank email on either side, a NULL
  `added_at`, NULL `federated_links`, or a link to a common provider with no
  user id. All of it is read at approval, so a pending request can be approved
  once a missing email is set and group sync has run (ADR-012-E1).
- **The caller must roll back on an error.** The request is marked approved
  before its version is published. `tenancy.InTenantTx` does this.
- **Checks the route adds.** Mask fields, policy fields, transition targets
  and the number-format coupling need the definition's reader, so the route
  runs them in the same transaction, for a filing and an approval as for a
  `PUT`.
- **Fixtures.** The rule is on by default. A test fixture that publishes
  widening versions directly calls `acltest.TwoPersonOff` as the superuser.

## Guard (TICK-1420)

A column grant cannot say "only with an approval", so the database checks it.
Every check below applies to `nava_app` only.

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
| `tenants_access_two_person_guard` (BEFORE UPDATE on `tenants`) | Turning the setting off without a setting request approved in the same transaction: 42501. |
| `tenants_access_two_person_audit_commit_check` (deferred, on `tenants`) | Any change of the setting without a `tenant_setting` entry (subject id the tenant id) in the same transaction: 23514 at COMMIT. |
| `access_change_request_decide_once` (BEFORE UPDATE on `access_change_request`) | Changing a request that is already decided, or a `decided_at` other than the database's `now()`: 42501. Without it, an old approval could be stamped again and pass the guard. |

What the writer must do:

- Set `decided_at = now()` in SQL, never from the Go clock, for every
  decision (approve, reject, withdraw).
- For a setting request, mark the request approved first, then update
  `tenants`.
- The operator command (`nava-onboard two-person-off`, TICK-1422) runs as
  `nava_onboard`, which none of these triggers checks. TICK-1422 adds its
  column grant, an UPDATE policy (`tenants_activate` covers only a
  `provisioning` tenant) and its platform-audit check.

The guard does not check who the approver is. That they are a tenant admin, a
user, and separate from the requester beyond `decided_by <> requested_by` is
checked in `authz.ApproveChangeRequest`, and so are expiry and staleness.

## Known limitation

`acl_versions.change_request_id` may cite a request that was never approved:
the foreign key only proves that the request exists in the same tenant. The
effect is a misleading history entry, with no effect on access, so there is
no trigger for it. `authz.ApproveChangeRequest` is meant to be the only code
that sets the column. For an `acl` request, the request's own
`applied_version` says which version it produced.

## Audit

The commit check is attached with the new subject type
`access_change_request` (subject id the request id). Every INSERT, and every
UPDATE of a decision column, must have an audit entry about the request in
the same transaction. So the service writes one entry on create and one on
each decision (approve, reject, withdraw). An approval also writes its
`acl_policy` publish entry, with `CausationID` the request entry (A1-8). The
DB enforces the request entries; it does not enforce the causation link. A
setting approval writes a `tenant_setting` entry instead, with the same
`CausationID`.

## Columns on existing tables

All three are catalogue-only changes. A NULL column, or a non-volatile
default stored as the attribute's missing value, rewrites no table; the lock
is a brief ACCESS EXCLUSIVE under `lock_timeout = 5s`.

- `acl_versions.change_request_id`: the FK is added in the same `ALTER TABLE`
  as the column, so every existing row is NULL and `MATCH SIMPLE` checks none.
  This is the TICK-715 exemption (`docs/data/fk-validate-force-rls.md`).
- `group_members.added_at timestamptz NULL DEFAULT now()` (A6): existing rows
  read the migration time, earlier than any request, so existing admins can
  approve. groupsync's `applyMembers` inserts only new pairs and deletes only
  pairs no longer wanted, so an unchanged membership keeps its value.
  Removing and re-adding a member gives a newer value, which fails closed.
  `TestA6AddedAtSurvivesResync` pins this. A NULL refuses the approval.
- `tenants.access_two_person boolean NOT NULL DEFAULT true` (A1-12, OQ1): on
  for every tenant, existing ones included.

## Index cost

No benchmark: the table is written about once per widening access change and
holds at most a few thousand rows per tenant. Each insert maintains three
B-trees: the primary key, the list index, and the single-use key. The
single-use key holds only approved `acl` rows. Nothing on the record write or
read path changes: the new columns on `acl_versions`, `group_members` and
`tenants` have no index. The approval reads `added_at` through the existing
primary key `(tenant_id, group_id, principal_id)`.

The guard adds no index. It runs only when the setting is turned off, and
reads one tenant's approved requests through `access_change_request_list`.
The decide-once trigger makes no query. The setting's commit check is one
probe of `audit_log` for each change of the setting, the same probe as
`audit_commit_check`.

## Down

`20261214160000` down drops its three triggers, their functions and the two
CHECKs; no data changes. `db/grants.yaml` is not part of the migration, so
the narrowed INSERT grant stays until an older `nava-db migrate` runs.

`20261214103000` down drops the table and the three columns, and restores
the old subject list as a NOT VALID CHECK. It is safe only while no audit
entry has subject type `access_change_request`. Such a row would stay, but a later VALIDATE (a
dump and restore) would refuse it.

## Operator override (TICK-1422)

Migration `20261217100000_access_two_person_operator.sql` lets
`nava-onboard two-person-off` turn the rule off for a tenant with one admin
(`internal/onboard/twoperson.go`, tests
`internal/server/twopersonoff_integration_test.go`):

- `nava_onboard` gets SELECT and UPDATE on `tenants.access_two_person`
  (`db/grants.yaml`).
- The policy `tenants_onboard_two_person` lets it update the transaction's own
  tenant while it is `active`, and leaves it `active`.
- The deferred trigger `tenants_access_two_person_operator_audit_check`
  refuses the commit (23514) without an `update` platform audit entry for the
  tenant (an activation's `state_change` entry does not count). It
  runs for `nava_onboard` only; `nava_app` keeps the `tenant_setting` check. It
  is not a `platform_audit_commit_check` trigger, because that would mark the
  column as one only `nava_onboard` may write (A3-10 rule (i)).

The trigger `tenants_state_transition` refuses (42501) any illegal write of a
tenant's `state`, which the new policy would otherwise let through. It replaced
`tenants_onboard_state_guard`, and
`tenants_access_two_person_suspended_guard` keeps the override off a suspended
tenant (TICK-1489, [`tenant-states.md`](tenant-states.md)).

`nava_onboard` cannot read the admins, so the command counts them as
`nava_app` first (AR-TICK-1422-01).
