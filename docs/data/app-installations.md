# Installed apps, agents and API keys (TICK-1684)

Scope: ADR-025 D1, D2, D3, D5 and D15, ADR-001-A8, ADR-007-E4, and
`tenants.address_label` of ADR-011-A1 A1-1. Five migrations, listed in
[Migrations](#migrations); grants in `db/grants.yaml`, policy pins in
`internal/db/catalog/policy.go`. Tests: `internal/db/dbtest/app_tables_test.go`.

A tenant can install an **app**, a program that calls the API with a key, or an
**agent**, which runs inside our worker and never has a key. Each installation
is a row in `app_installation` and acts as an account of its own, a row in
`principals` of kind `app`. An app's keys are in `scoped_token`, as SHA-256 only.

```mermaid
erDiagram
    tenants ||--o{ principals : "tenant_id"
    principals ||--o| app_installation : "tenant_id, principal_id, kind app"
    principals ||--o{ app_installation : "installed_by"
    app_installation ||--o{ scoped_token : "tenant_id, id, principal_id, kind app"
    principals ||--o{ scoped_token : "issued_by"
    app_installation {
        uuid tenant_id PK, FK
        uuid id PK
        text kind "app or agent"
        text app_key "apps only"
        text agent_key "agents only"
        text display_name "1 to 100 characters"
        uuid principal_id FK, UK "the account it acts as"
        text principal_kind FK "always app"
        text_array scopes "allowed list depends on kind"
        boolean records_ever "has, or once had, a records scope"
        text state "enabled, disabled or uninstalled"
        numeric rate_limit_share "above 0, at most 1"
        int version "from 1"
        uuid installed_by FK
        timestamptz created_at
        timestamptz updated_at
    }
    scoped_token {
        uuid tenant_id PK, FK
        uuid id PK
        bytea token_hash UK "SHA-256, 32 bytes"
        text audience "always api"
        uuid installation_id FK
        uuid principal_id FK
        text installation_kind FK "always app"
        text_array scopes
        uuid issued_by FK
        timestamptz created_at
        timestamptz expires_at "at most 2160 hours later"
        timestamptz revoked_at
        timestamptz last_used_at
    }
```

## Who may do what

| Role | `app_installation` | `scoped_token` | `principals` of kind `app` |
| --- | --- | --- | --- |
| `nava_app` | SELECT; INSERT without `state`, `version`, `records_ever` and the times; UPDATE of `display_name`, `scopes`, `state`, `rate_limit_share`, `version`, `updated_at` | SELECT; INSERT without `created_at`, `revoked_at`, `last_used_at`; UPDATE of `expires_at`, `revoked_at`, `last_used_at` | SELECT; INSERT; UPDATE of `enabled`, `email`, `display_name`, `deleted_at` |
| `nava_worker` | SELECT of `tenant_id`, `id`, `principal_id`, `kind`, `agent_key`, `scopes`, `state` | nothing | SELECT, as for every principal |
| `nava_groupsync` | nothing | nothing | nothing: its policies admit `user` and `integration` only |

No other runtime role holds anything on the two tables, and nobody may delete.
The purge of expired keys comes with TICK-1686.

**A column grant covers the whole table.** `nava_app`'s right on
`principals.deleted_at` is meant for app accounts, and reaches outside users'
rows too, through `principals_external_update`. Staff rows stay out of reach.

## Rules the database keeps

| Rule | How | Refusal |
| --- | --- | --- |
| A key acts only as its own installation's account | One foreign key over installation, account and kind | 23503 |
| An agent has no key | The same foreign key, and `installation_kind = 'app'` | 23503, 23514 |
| One live installation per key and tenant | Two partial unique indexes, `WHERE state <> 'uninstalled'` | 23505 |
| An app has only an `app_key`, an agent only an `agent_key` | `app_installation_key_check` | 23514 |
| Uninstalled and revoked are final | `app_installation_guard`, `scoped_token_guard`, for every role | 42501 |
| A key's `expires_at` never moves later; rotation shortens it | `scoped_token_guard`, for every role | 42501 |
| `records_ever` never goes back to false | `app_installation_guard`, for every role; a CHECK requires it while a `records:*` scope is present | 42501, 23514 |
| Every write of an installation has an audit entry | `audit_commit_check` at COMMIT, subject `app_installation` | 23514 |
| An app or agent is in no group and no org unit | The INSERT policies of both membership tables | 42501 |
| An access rule or mask names no app or agent | `acl2_tenant_ids()`: the answer is that of an unknown id. The API refuses it first, with the pointer of the id (`usersInTenantSQL`, TICK-1685). TICK-1690 lifts it for agents only | 23514 |

**What the database does not do:** raise `version` when a key changes. The shared
function of TICK-1686 does that. `scoped_token` is exempt from the audit check
for that reason (`db/audited-tables.yaml`).

2160 hours, not 90 days: a day has 23 or 25 hours when the clocks change.

## Address label

`tenants.address_label` is `t` and 20 hexadecimal digits, drawn by the column's
DEFAULT. Only `nava_app` reads it, and no runtime role may write it.

## The lock on the AI model

While the two-person rule is on and an agent is installed, a switched-off one
included, one administrator can't change which AI service gets the ticket text
([ADR-007-E4](../adr/ADR-007-E4-agents-before-app-keys.md), E4-6): 409
`agent_installed`. Only the prices may change. Two functions in
`internal/appinstall`:

- `Lock` takes an advisory lock per tenant until the transaction ends. Every
  write of a model calls it first, before it reads anything that the decision
  depends on. The install route (TICK-1686) and the storing of a model key
  (TICK-1671) must do the same.
- `AgentLocksModel` reads the setting and the agents.

## Indexes

Measured with `scratch/tick-1684/explain.sql`: PostgreSQL 16.10 in Docker on a
shared 16-CPU laptop, 2,000 tenants, 101,950 installations (2,000 in the largest
tenant, 50 in each other one) and 183,510 keys, with row-level security on. One
run each, so read the buffers rather than the times.

| Query | Role | Index | Buffers | Time |
| --- | --- | --- | --- | --- |
| A request's key, with installation, account and tenant (ADR-025 D5) | `nava_app` | `scoped_token_token_hash_key`, then one row by key in each of the three | 15, of which 7 read from disk | 1.03 ms |
| One installation's keys | `nava_app` | `scoped_token_installation` | 4 | 0.08 ms |
| Is this app already installed? | `nava_app` | `app_installation_live_app_key` | 4 | 0.24 ms |
| All 2,000 installations of the largest tenant | `nava_app` | `app_installation_pkey` | 21 | 1.81 ms |
| Is this agent still enabled? | `nava_worker` | an `app_installation` key that starts with `(tenant_id, id)` | 4 | 0.08 ms |

| Table | Rows (heap) | Its indexes | Entries per insert |
| --- | --- | --- | --- |
| `app_installation` | 20 MB | 23 MB in five | 4: one of the two partial indexes applies |
| `scoped_token` | 39 MB | 33 MB in four | 4 |

- **Every index but two is a key the rules above need.** The two are
  `scoped_token_installation`, for the key list, and `scoped_token_expires_at`,
  for the purge.
- **`(tenant_id, id, agent_key)` came after the measurement** (TICK-1980), so it
  is not in the table: a sixth index and a fifth entry per insert. It is for the
  foreign key of `agent_run.installation_id` (TICK-1361), so that a run can't
  point to another agent's installation or to an app's.
- **No index on `installed_by` or `issued_by`.** Principals are marked deleted,
  never deleted, so no foreign-key check looks from that side.
- `last_used_at` is in no index, so writing it can stay a heap-only update.

## Migrations

| Migration | What it does | Locks | Down refuses |
| --- | --- | --- | --- |
| `20261231200000_tenants_address_label.sql` | Adds `address_label` | `ACCESS EXCLUSIVE` on `tenants`; rewrites the table, one short row per tenant | never; the labels are lost |
| `20261231200100_app_audit_check.sql` | Adds the audit subject type, `NOT VALID` | `ACCESS EXCLUSIVE` on `audit_log`; no scan | while an entry about an installation exists |
| `20261231200200_app_principals.sql` | Admits kind `app`; the policies and `acl2_tenant_ids()` | `ACCESS EXCLUSIVE` on `principals`, `group_members`, `org_unit_members`; no scan | while an app account exists |
| `20261231200300_app_tables.sql` | Creates the two tables | `SHARE ROW EXCLUSIVE` on `principals`; no scan | while an app account exists |
| `20261231200400_app_checks_validate.sql` | Validates the three checks | `SHARE UPDATE EXCLUSIVE` during the scans; reads and writes go on | never: nothing to undo |
| `20270101160000_app_installation_id_agent_key.sql` | Adds the unique key `(tenant_id, id, agent_key)`. `nava-db` will take it as the sign that the model lock below was installed first (TICK-1690) | `ACCESS EXCLUSIVE` on `app_installation` while it builds the index of an empty table | never |

Each waits at most 5 s for a lock. No tenant needs DDL of its own. Kind `app` and
the refusals that keep such an account out of groups and access rules arrive in
one transaction, so an older `nava-core` meets them too. There is no way back once
an app is installed: fix forward.
