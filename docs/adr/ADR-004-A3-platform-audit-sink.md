---
type: adr-amendment
id: ADR-004-A3
title: "Amendment A3 to ADR-004: a platform audit sink, platform_audit_log, for operator actions on tenantless tables and for tenant lifecycle"
status: ACCEPTED
accepted: 2026-12-04 (Solution Architect verdict, TICK-1260 comment thread 01a24097-bda6)
date: 2026-12-04
issue: TICK-1260
rfc: docs/adr/ADR-004/rfc/RFC-026-adr-004-a3-platform-audit-sink.md (rev 1, archived with rev-0/ and rev-1/; thread under TICK-1260 comment 01a23faa-ff3c-7141-8724-720890cdb2f7)
supersedes: none
amends: "[[ADR-004-audit-log]] decision 1 (one log) and decision 2 (same-transaction rule), R2 (vocabulary), R12 / CI-A3 (manifest); [[ADR-007-embedding-widget-and-sdk]] D13 (meaning of 'audited' for the operator POST); db/audited-tables.yaml exempt reasons for tenants, tenant_identity_binding, tenant_email_domain, tenant_admin_group, tenant_auditor_group"
source: "TICK-814 (Senior Software Engineer): the ADR-007 D13 operator POST cannot write an audit_log entry (tenant_id NOT NULL, FK, forced RLS; audit.Append needs app.tenant_id; subject_id is uuid, the registry key is text)"
deciders: Solution Architect (author); Technical Architect (round 1 REVISE B1 + N1-N4 with spike, comment 01a2404f; round 2 B1 RESOLVED, comment 01a24084); Security & Multi-Tenancy Reviewer (round 1 CHANGES B1 + C1-C5, comment 01a24050; round 2 APPROVE, comment 01a24085); Postgres & Data Modeling Specialist (round 1 ACCEPT Q2 with changes 1-3 and spike, comment 01a24058); CTO (chair; Q4 ruling, comment 01a24024; rulings on B1, indexes, backfill and TRUNCATE, comment 01a24067)
---

# ADR-004 amendment A3: a platform audit sink

> **Status: ACCEPTED** on 2026-12-04 by the Solution Architect (TICK-1260). All three reviewers approved RFC-026 rev 1: the Technical Architect and the Security reviewer in round 2, and the Postgres specialist in round 1. The CTO's rulings on B1, the indexes, the backfill and owner TRUNCATE are written in, so no tie-break was needed. No human sign-off is required under the current policy. Changing a rule here needs a superseding ADR or a further amendment.
>
> **Numbering.** ADR-004-A2 is reserved by ADR-007 D5 / RR5 (`envelope_version`, `via_client_id`), so this amendment is A3.
>
> **Proposed amendment [ADR-031](ADR-031-restore-an-administrator.md) (PROPOSED 2027-01-01, not in force).** A3-6 and A3-7: `nava_directory` becomes a second role that writes and reads this log, for the subject `admin_restore` only.

> **Invariants source.** The project description defines no invariants. As in ADR-004, this amendment is checked against [[ADR-001-platform-blueprint]] §1, I1–I9.

> **Amended by [ADR-029](ADR-029-support-access.md)** (2026-12-26). A3-4 and A3-12 gain the platform subject `support_grant`.

## Context

ADR-004's `audit_log` is per tenant by construction:
- `tenant_id` is NOT NULL, has an FK to `tenants`, and sits under forced RLS on `app.tenant_id`;
- the per-tenant hash chain hangs off it;
- `audit.Append` takes the tenant from the transaction and refuses when none is set.

Two kinds of change have no tenant to file under:
1. **Platform objects.** The ADR-007 D13 operator route `POST /api/v1/operator/embedding-clients` writes `embedding_client_registry`, a global table with no `tenant_id`, keyed by the text `client_id`. D13 says it is audited.
2. **The tenant's own lifecycle and identity binding.** Onboarding writes `tenants`, `tenant_identity_binding`, `tenant_email_domain`, `tenant_admin_group` and `tenant_auditor_group`. `db/audited-tables.yaml` exempts all five because "R2 has no subject type". A record of a tenant's offboarding cannot live in a log that must be deleted with the tenant.

The chair set three constraints:
- one amendment must cover both cases;
- tenants must never be able to read platform audit rows, and that must be **enforced**;
- the hash chain and RLS on `audit_log` must stay untouched.

## Decision

**One new append-only table, `platform_audit_log`, written and read only by `nava_onboard`. `audit_log` does not change in any way: no DDL, policy, trigger, chain, sealer, reader or export change.**

### Which sink an entry goes to (A3-1)

| Change | Sink |
|---|---|
| A subject with no tenant (today `embedding_client_registry`) | `platform_audit_log` |
| A tenant's existence, lifecycle state or identity binding (the five onboarding tables) | `platform_audit_log`, subject `tenant` |
| An operator's change to one existing tenant's configuration (for example `tenant_limits`) | **That tenant's `audit_log`**, unchanged |
| A tenant admin's change (for example the ADR-007 PUT on `embedding_client`) | The tenant's `audit_log`, unchanged |
| Group sync's mirror writes (Keycloak is the source) | Neither sink. Mirror-exempt, as `groups` already is |

**ADR-007 D13, amended:** "audited" for the operator POST means exactly one `platform_audit_log` entry: `create`, `subject_type = embedding_client_registry`, `subject_key = client_id`. The ADR-007 test table's "one audit entry" is that entry.

### Rules

| # | Rule |
|---|---|
| **A3-2 · table** | `platform_audit_log(id uuid PK, occurred_at timestamptz DEFAULT now(), txid xid8 DEFAULT pg_current_xact_id(), action, subject_type, subject_key text, actor_system text NOT NULL, source, request_id, detail json)`. There is **no `tenant_id` column** and no FK to `tenants`, so an entry outlives an offboarded tenant. There is no `actor_principal_id` (operators are not tenant principals), no salt and no erasure transition. CHECKs: `action ∈ {create, update, state_change, delete}`; `subject_type ∈ {embedding_client_registry, tenant}`; `source ∈ {onboarding, system}`; `subject_key` 1–255 characters; non-empty text; `detail` ≤ 64 KB. The DDL is in RFC-026 rev 1 §4.1. |
| **A3-3 · indexes** | Only `platform_audit_log_pkey (id)` and `platform_audit_log_commit_key UNIQUE (txid, subject_type, subject_key, action)`. The commit-check probe is an Index Only Scan on `_commit_key` (0.02 ms at 10⁵ rows). There is no partitioning, at about 20 MB of heap per ten years. A later reader adds its own index with `CREATE INDEX CONCURRENTLY` once its `EXPLAIN` asks for one. |
| **A3-4 · vocabulary** | A separate `Platform` list in `internal/audit/subjects`, mirrored by the CHECK and guarded by a drift test. A new platform subject type is a platform migration (I8), as in R2. |
| **A3-5 · append-only** | Grants: `nava_onboard` has INSERT on the writer columns, and SELECT. No role has UPDATE, DELETE or TRUNCATE. A `BEFORE INSERT FOR EACH ROW` assert requires `occurred_at = now()` and `txid = pg_current_xact_id()` for **every** role, with no migrator exemption (the owner has no INSERT policy). A `BEFORE UPDATE OR DELETE OR TRUNCATE FOR EACH STATEMENT` guard raises `42501` for every role, **the owner included**. It is statement-level because a row guard never fires when FORCE RLS leaves the owner 0 matching rows, and TRUNCATE has no rows. Both functions are `SECURITY INVOKER` and owned by `nava_migrator`. |
| **A3-6 · tenants never read it (two independent layers)** | (1) **Grants:** no tenant-facing role (`nava_app`, `nava_worker`, `nava_erasure`, `nava_groupsync`, `nava_audit_reader`) holds any privilege, and the catalogue gate fails CI and `nava-db migrate` on drift from `db/grants.yaml`. (2) **RLS:** ENABLE + FORCE, with exactly two policies, both `TO nava_onboard` (`FOR SELECT USING (true)`, `FOR INSERT WITH CHECK (true)`), both on the A.3 allow-list. A role granted access by mistake still reads 0 rows. The table is listed in `db/global-tables.yaml` (a D-P10 security-review change). |
| **A3-7 · pins** | The catalogue gate asserts: (C1) exactly those two policies, `polroles = {nava_onboard}`, SELECT and INSERT, and nothing for `PUBLIC`, UPDATE or DELETE; (C2) no row in `pg_auth_members` with `roleid = nava_onboard`; (C3) both guard triggers present with `tgenabled = 'O'`. |
| **A3-8 · reachability** | Only `cmd/nava-onboard` holds a `nava_onboard` pool, behind `ResolveOperator` (audience `nava-operator-api`, realm role `nava-operator`, an `(iss, sub)` allow-list, RS256). `internal/audit/read` and `export` query `audit_log` only. A lint fails if a Go package other than `internal/audit/platform`, `cmd/nava-onboard` or `internal/db/catalog` (or their tests) names `platform_audit_log`. Migrations and YAML manifests are not linted. *(Corrected by [[ADR-004-E11-a3-pa6-403-and-dbtest-lint-exemption]]: the allowed set is exactly `internal/audit/platform`, `internal/audit/platform/platformtest`, `cmd/nava-onboard`, `internal/db/catalog` with their tests, plus only the `_test.go` files of `internal/db/dbtest`.)* |
| **A3-9 · same-transaction rule** | `platform_audit_commit_check(subject_type, key_column)` is a deferred `SECURITY INVOKER` constraint trigger. It reads `OLD` on DELETE. At COMMIT it requires an entry with the same `txid`, `subject_type` and `subject_key = key::text`. One entry covers every checked row of that subject in the transaction. Its attachments are listed in the `platform:` section of `db/audited-tables.yaml` (A3-10). |
| **A3-10 · manifest and CI-A3** | `platform:` entries name `events`, optional `when`, `subject_type`, `key_column`, `attached`, and `mirror_exempt [{role, privilege, reason}]`. CI-A3 reads `events`/`when` from the manifest and does not derive them from the grants. It allows two triggers on one table. **(i)** Every role holding a write privilege that maps to a checked event must be `nava_onboard`. **(ii)** Every other write privilege on the table must have a `mirror_exempt` entry with a non-empty reason. Otherwise CI-A3 fails. |
| **A3-11 · attachments** | `embedding_client_registry`: INSERT, UPDATE, DELETE, key `client_id`. `tenants`: INSERT, and `UPDATE OF state WHEN (OLD.state IS DISTINCT FROM NEW.state)` (two triggers), key `id`. `tenant_identity_binding`: INSERT *(and DELETE, added by [[ADR-018-abandon-failed-onboarding]] D9)*. `tenant_email_domain`: INSERT, DELETE. `tenant_admin_group` and `tenant_auditor_group`: **INSERT only**. The last four are keyed by `tenant_id`. **Mirror-exempt:** `nava_groupsync` DELETE on both pointer tables, direct or through `REFERENCES groups ON DELETE CASCADE`, because the mirror of the identity provider has Keycloak as its source (same reason as `groups`). `nava_app` UPDATE (`time_zone`) on `tenants` is not a lifecycle column; it is audited as `tenant_setting` in the tenant's log. `pending_invite` stays exempt. |
| **A3-12 · writer** | `audit.AppendPlatform(ctx, pgx.Tx, PlatformEntry)` in `internal/audit/platform` writes inside the caller's transaction and ignores `app.tenant_id`. `detail` is typed per subject type: `RegistryDetail{client_id, display_name, kind, state}` and `TenantDetail{state, issuer, org_id, idp_aliases, email_domains, admin_group_id, auditor_group_id}`. It is serialised as RFC 6902 and passes `secrets.Check` (R5, R6). There is no field for an email address, a secret or a token. A 23505 on `_commit_key` maps to `ErrDuplicateEntry`. |
| **A3-13 · actor** | The actor is `"operator:" + identity.Operator.PrincipalID` (the validated `sub` from `ResolveOperator`), or the system constant `onboarding`. `AppendPlatform` takes an `identity.Operator`, never a free string. Nothing in the request can set the actor. |
| **A3-14 · rows-changed rule** | Each flow writes its entry only when its guarded statement changed at least one row. A replay writes nothing, and needs nothing, because the trigger does not fire. |

### What each flow writes (A3-15)

| Flow | Entry |
|---|---|
| `POST /api/v1/operator/embedding-clients` | `create`, `embedding_client_registry`, `client_id`, `operator:<sub>`, `system` |
| Onboarding `Begin` (`tenants` and domains INSERT) | `create`, `tenant`, `onboarding` |
| `Bind` | `update`, `tenant` |
| `recordGroup` admin, auditor, and the P5-23 auditor reconcile for active tenants | `update`, `tenant`, only if the pointer INSERT changed a row (`RowsAffected` must be read) |
| `Activate` | `state_change`, `tenant`, only if `WHERE state = 'provisioning'` matched |
| `ReleaseDomains` | `update`, `tenant`, only if a domain was deleted |
| Later suspend or offboard | `state_change` or `delete`, `tenant`. No new RFC is needed while the subject stays `tenant`. |
| Group sync deletes a pointer | none (mirror-exempt) |

### Reading it

There is no read route in M1 (CTO ruling, Q4). Operators read the table directly as `nava_onboard`. An operator read route is a backlog item.

## Consequences

- `embedding_client_registry` is unblocked: TICK-814 calls `AppendPlatform` in its registry transaction. TICK-802 can be accepted on D13 "audited".
- Onboarding gets audit coverage without a second RFC. The cost is a sweep of about 209 fixture writes in 72 test and compose-case files, which now need a platform entry (a seeding helper).
- Test helpers that reset tables with TRUNCATE must leave `platform_audit_log` out.
- Attaching the Task B triggers takes SHARE ROW EXCLUSIVE on `tenants` and the onboarding tables under `lock_timeout = '5s'`. Reads and FK-checked child writes are not blocked (Postgres L1).
- **Handbook:** `database/audit.md`, `database/roles-and-grants.md` and the ADR-004 page need a platform-sink section (the Technical Lead's handbook task).

### Sequencing (the plan is owned by the Technical Lead)

1. **Task A, which unblocks TICK-814.**
   - A3-2 to A3-10, and A3-12 and A3-13, for the registry only.
   - CI-A3 reads `events`/`when`.
   - Tests PA-1, 2, 3, 4 (A), 6, 8, 9 (A part) and 10.
2. **Task B.**
   - The onboarding entries (A3-14, A3-15).
   - The `tenants` and onboarding-table triggers, in the same migration as the code.
   - `mirror_exempt`, and CI-A3 rules (i) and (ii).
   - Move the five tables out of `exempt:`.
   - The fixture helper and sweep.
   - Tests PA-4 (B) and PA-7.
3. **Task C, backlog:** the operator read route and its index.

## Competitive Gate (ADR-008)

**Result:** N/A. Internal audit mechanics for platform operators and onboarding: no tenant-visible axis, limit, API, configuration surface or upgrade path changes, and tenants gain no read or write path. Parity: I1–I9 unchanged (`audit_log` untouched; I1 and I3 hold for the new table through A3-5 to A3-7).

## Rejected options

| Option | Why it lost |
|---|---|
| Make `audit_log.tenant_id` nullable | It breaks I1 (every key leads with `tenant_id`) and the per-tenant chain. A NULL row needs a non-canonical policy. |
| A sentinel "platform tenant" in `audit_log` | Isolation would rest on "no binding names the sentinel": intended, not enforced. One bug that sets `app.tenant_id` to it reads every operator entry. |
| A structured log line, with D13 dropping "audited" | A log line is not evidence: it is not transactional and has no retention contract. Lifecycle would stay unaudited, and onboarding would need a second RFC. |
| Lifecycle entries in the target tenant's own `audit_log` | Tenants could read them, and the entries could not outlive an offboarded tenant. The registry has no target tenant. |
| Grant `nava_groupsync` read on the platform log, or a `SECURITY DEFINER` check, to fix B1 | A tenant-context role would read every tenant's binding (a cross-tenant read), or I3 would be broken and the function would become an existence oracle. |
| Route the group-sync pointer DELETE to the tenant's `audit_log` | A larger Task B for a mirror write whose source of truth is Keycloak (chair ruling). |
| A row-level append-only guard | It never fires for the owner under FORCE RLS, and never fires on TRUNCATE (spike T1, T1b). |
| A subject-history index in M1 | It serves only a reader that is not in M1. 1.3 ms after one year, 12 ms after ten, without it. |
| A `nava_migrator` backfill of `tenant/create` | The owner has no INSERT policy, by design. A backfill policy would be a second writer for a one-off. |
| A hash chain on the platform log | Whoever can get past the guard (the owner or a superuser) can recompute a chain too. It would not stop the realistic in-role abuse, which A3-13 bounds. |

## Accepted risks

| # | Risk | Mitigation | Owner | Revisit trigger |
|---|---|---|---|---|
| **R-A3-1 / AR-TICK-1260-01 (Low)** | No hash chain. The owner (`nava_migrator`) or a superuser can `DISABLE TRIGGER`, then UPDATE, DELETE or **TRUNCATE** (which ignores RLS) `platform_audit_log`, and re-enable it within one migration, leaving no trace. Same class as R-A1 / AR-TICK-409-01. | Statement guard (A3-5), the `tgenabled` pin (A3-7), the migrator is one-shot and granted to no one (D28), append-only grants. | Solution Architect | The same trigger as R-A1: an external anchor for both logs at once. |
| R-A3-2 | A compromised `nava-onboard` can insert forged entries under its own credential. | A3-13: the actor comes only from the validated `sub`. Bounded by `nava_onboard`'s grants. | Security reviewer | The `nava-onboard` credential is shared with another service. |
| R-A3-3 | Tenants cannot see their own onboarding record. | An operator record by design (chair). | CTO | A buyer asks for it. Then an operator-curated export, never a tenant read path. |
| R-A3-4 | **No backfill.** Tenants onboarded before Task B have no lifecycle entries; history starts at Task B's migration. The registry has no gap (empty until TICK-814). | `tenants.created_at` and `state` remain. | Technical Lead | An auditor asks for pre-Task-B lifecycle evidence. |
| R-A3-5 | The first two non-tenant `USING (true)` policies, on a global table. | `TO nava_onboard` only, no members, pinned (A3-7). | Security reviewer | A new role is proposed for them. |
| R-A3-6 | The group-sync pointer DELETE is audited in neither sink. | Keycloak admin events and the `groups` tombstone, as for `groups`. | Security reviewer | Group sync writes anything that Keycloak does not hold. |

## Acceptance tests

| # | Test | Task |
|---|---|---|
| PA-1 | As each of `nava_app`, `nava_worker`, `nava_erasure`, `nava_groupsync` and `nava_audit_reader`: SELECT, INSERT, UPDATE, DELETE and TRUNCATE on `platform_audit_log` each fail with `42501`. | A |
| PA-2 | The migrator grants `nava_app` SELECT in a rolled-back test transaction. `nava_app` reads 0 rows from a seeded table. | A |
| PA-3 | `nava_onboard` UPDATE, DELETE and TRUNCATE fail with `42501`. As the owner (`nava_migrator`), UPDATE, DELETE and TRUNCATE each raise `42501` from the statement guard. An INSERT with a forged `occurred_at` fails for every role. | A |
| PA-4 (A) | A registry INSERT with no entry fails at COMMIT with `23514`. With the entry, it commits. | A |
| PA-4 (B) | `tenants` INSERT with no entry fails. `SET state = state` with no entry commits *(this clause only, replaced by [[ADR-016-operator-tenant-management]] D3: refused with `42501`)*. A real state change with no entry fails. A `nava_app` `time_zone` update commits. Binding, domain and pointer INSERTs and a domain DELETE with no entry fail. **The group-sync pointer DELETE commits with no entry, both directly (the existing tombstone integration test, unchanged) and through the `groups` cascade.** | B |
| PA-5 | The operator POST writes exactly one entry, and `audit_log` is unchanged for every tenant. | TICK-814 |
| PA-6 | Seeded platform entries never appear in a tenant auditor's read or export, and tenant chain verification is byte-identical. A tenant token on `/api/v1/operator/*` gets 401. *(Corrected by [[ADR-004-E11-a3-pa6-403-and-dbtest-lint-exemption]]: refused, 403 `forbidden` when its tenant resolves, 401 `invalid_token` otherwise.)* | A |
| PA-7 | Provision writes one entry per step that changed a row (A3-15). Replays, and the P5-23 reconcile on an already-linked tenant, write none. | B |
| PA-8 | A secret-shaped `detail` value is refused before the INSERT. No `PlatformEntry` struct has an email or secret field. A spoofed operator name in the request still stores `operator:<validated sub>`. | A |
| PA-9 | The grants equal the manifest. C1, C2 and C3 (A3-7). CI-A3 reads `events`/`when`, and enforces rules (i) and (ii) from Task B. | A (B adds i, ii) |
| PA-10 | No DDL change to `audit_log`, `audit_chain_head` or their policies and triggers. | A |

## Invariant check (ADR-001 I1–I9)

| Invariant | Holds | How |
|---|---|---|
| I1 | Yes | `audit_log` is untouched. The new table is a declared global table with FORCE RLS and two allow-listed, pinned policies. |
| I2 | Yes | No tenant comes from the caller. A lifecycle key is read from the platform-written row. |
| I3 | Yes | No new role, no `SECURITY DEFINER`, no grant widened (B1). Every grant comes from the manifest. |
| I7 | Yes | `_commit_key` plus the rows-changed rule. |
| I8 | Yes | Platform subject types are added by platform migration. No tenant DDL. |
| I4, I5, I6, I9 | n/a | |

## Evidence

- RFC-026: `docs/adr/ADR-004/rfc/RFC-026-adr-004-a3-platform-audit-sink.md` (final), `rev-0/`, `rev-1/`. The Security round-1 critique is in `RFC-026-critique-round-1-security.md`.
- Technical Architect spike T1–T7 (PG 16.10: owner row guard, TRUNCATE, group-sync B1 failure, `time_zone` update, replay, statement guard): `docs/adr/ADR-004/spikes/postgres/rfc-026/ta-critique-and-spike-t1-t7.md`.
- Postgres specialist spike F1–F9, W1, L1 and index sizes and plans at 10⁴ and 10⁵ rows: `docs/adr/ADR-004/spikes/postgres/rfc-026/pg-q2-commit-check-and-indexes.md`.
