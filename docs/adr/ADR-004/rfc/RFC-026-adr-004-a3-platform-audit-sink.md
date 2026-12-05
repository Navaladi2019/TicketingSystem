---
type: rfc
id: RFC-026
title: ADR-004-A3 — platform audit sink for operator and tenant-lifecycle actions
status: FINAL (rev 1; TA, Security and Postgres approve) → ADR-004-A3
date: 2026-12-04
issue: TICK-1260
amends: ADR-004 (audit log); ADR-007 D13 (meaning of "audited" for the operator POST)
target: ADR-004-A3
---

# RFC-026 rev 1: a platform audit sink (ADR-004-A3)

> **Numbering.** This is RFC-026. ADR-004-A2 is reserved by ADR-007 D5 / RR5 (`envelope_version`), so this RFC becomes **ADR-004-A3**.
>
> **Invariants.** The project description has no invariants. I checked against ADR-001 §1 (I1–I9). The invariant check is **incomplete** until the project description is filled in.

## Changelog from rev 0

| Item | From | Change | Where |
|---|---|---|---|
| **B1** (blocking) | TA, Security | The check on `tenant_admin_group` and `tenant_auditor_group` is **INSERT only**. The group-sync DELETE, direct or through the `groups` cascade, is **mirror-exempt** with a stated reason (chair ruling). A new CI-A3 rule: every role that holds a write privilege on a checked event of a `platform:` table must be `nava_onboard`. Any other write privilege must be an explicit `mirror_exempt` entry. | §4.4, PA-4 |
| N1 | TA | Onboarding is five transactions. Each step writes its own entry, and only when its guarded statement changed a row. The P5-23 reconcile for active tenants is named. `ReleaseDomains` is now `update`, not `delete`. | §4.6, PA-7 |
| N2 | TA | The row guard is replaced by a **statement-level** `BEFORE UPDATE OR DELETE OR TRUNCATE` guard, so it fires for the owner as well. PA-3 is rewritten. | §4.2, PA-3 |
| N3 | TA | Task B includes a fixture seeding helper for the roughly 209 lifecycle-table writes in tests and compose cases. | §8 |
| N4 | TA | CI-A3 reads `events:` (and an optional `when:`) from the manifest, and no longer derives them from the grants. | §4.4, Task A |
| Nit | TA | The lint is scoped to Go packages. | §4.3 |
| C1–C3 | Security | PA-9 pins: exactly two policies, both `{nava_onboard}`; no member of `nava_onboard`; both guard triggers present and enabled (`tgenabled = 'O'`). | §4.3, PA-9 |
| C4 | Security | `actor_system` is built only from `identity.Operator.PrincipalID`, with a unit test. | §4.5, PA-8 |
| C5 | Security | `AR-TICK-1260-01` in `docs/security/accepted-risks.md`, in the ADR PR. | §5 |
| PG 1 | Postgres | The `tenants` check becomes two triggers: `AFTER INSERT`, and `AFTER UPDATE OF state WHEN (OLD.state IS DISTINCT FROM NEW.state)`. | §4.4 |
| PG 2 | Postgres, chair | The dead `nava_migrator` exemption is dropped. There is **no backfill**, and the log starts at Task B (accepted risk R-A3-4). | §4.2, §5 |
| PG 3 | Postgres, chair | Task A ships `_pkey` and `_commit_key` only. `_subject` is dropped. Task C adds whatever index its plan needs. | §4.1 |
| Q4 | CTO | The operator read route (Task C) is out of M1 and becomes a backlog item after acceptance. Operators read the table directly as `nava_onboard`. | §4.7, §8 |
| Owner TRUNCATE | TA, chair | Named in R-A3-1 / AR-TICK-1260-01. | §5 |

## 1. Decision (unchanged)

Add **one append-only table, `platform_audit_log`**. It holds audit entries in two cases: the subject has no tenant (a platform object), or the subject is the tenant itself (its lifecycle and its identity binding). **`audit_log` does not change** (no DDL, RLS, chain, sealer, reader or export change).

- **ADR-007 D13: "audited" for the operator POST** = one `platform_audit_log` entry, `subject_type = embedding_client_registry`, `subject_key = client_id`. The tenant PUT stays in the tenant's `audit_log` under `embedding_client`.
- **Tenant lifecycle** writes `tenant` entries here. No second RFC is needed for onboarding.
- **Which sink:** an operator change to one existing tenant's configuration goes to **that tenant's** `audit_log`, as `tenant_limits` already does. `platform_audit_log` holds only tenantless subjects and the tenant's existence and binding. Mirror writes from group sync (Keycloak is the source) are audited in neither sink, exactly like `groups` today.

## 2. Problem, and 3. Options

These are unchanged from rev 0. In short: `audit_log.tenant_id` is NOT NULL and sits behind an FK and forced RLS; `Append` requires `app.tenant_id`; `subject_id` is a uuid; and R2 has no platform subject. Rejected options:
- `tenant_id` nullable (breaks I1 and the per-tenant chain);
- a sentinel tenant (isolation would rest on intent);
- a log line only (not evidence, and lifecycle stays unaudited);
- lifecycle entries in the tenant's own log (tenants could read them, and the entries would not outlive the tenant).

## 4. Design

### 4.1 Table

The table is new, empty and unpartitioned: about 10⁴ rows a year, which is about 20 MB of heap after ten years (Postgres Q2b).

```sql
CREATE TABLE platform_audit_log (
    id           uuid        NOT NULL,                              -- UUIDv7, minted by the writer
    occurred_at  timestamptz NOT NULL DEFAULT now(),
    txid         xid8        NOT NULL DEFAULT pg_current_xact_id(), -- commit check only
    action       text        NOT NULL,
    subject_type text        NOT NULL,
    subject_key  text        NOT NULL,                              -- client_id, or tenants.id as lowercase text
    actor_system text        NOT NULL,                              -- 'operator:<sub>' or 'onboarding'
    source       text        NOT NULL,
    request_id   text,
    detail       json,                                              -- RFC 6902, typed per subject (§4.5)
    CONSTRAINT platform_audit_log_pkey PRIMARY KEY (id),
    CONSTRAINT platform_audit_log_commit_key UNIQUE (txid, subject_type, subject_key, action),
    CONSTRAINT platform_audit_log_action_check CHECK (action IN ('create', 'update', 'state_change', 'delete')),
    CONSTRAINT platform_audit_log_subject_type_check CHECK (subject_type IN ('embedding_client_registry', 'tenant')),
    CONSTRAINT platform_audit_log_source_check CHECK (source IN ('onboarding', 'system')),
    CONSTRAINT platform_audit_log_subject_key_check CHECK (length(subject_key) BETWEEN 1 AND 255),
    CONSTRAINT platform_audit_log_text_nonempty_check CHECK (actor_system <> '' AND request_id <> ''),
    CONSTRAINT platform_audit_log_detail_size_check CHECK (octet_length(detail::text) <= 65536)
);
```

- **Indexes: two, and both back constraints.** The commit-check probe `(txid, subject_type, subject_key)` is an Index Only Scan on `_commit_key`: 0.02 ms at 10⁵ rows, and the generic plan holds on a table that was never analysed (Postgres Q2b). There is **no subject index in M1**. An operator query for a subject's history, run directly, costs 1.3 ms after one year and 12 ms after ten. Task C adds the index its keyset query's `EXPLAIN` asks for, with `CREATE INDEX CONCURRENTLY`.
- **No `tenant_id` column, no FK to `tenants`, no `actor_principal_id`, no salt and no erasure transition** (same reasons as rev 0).
- **Vocabulary:** a separate `Platform` list in `internal/audit/subjects`, mirrored by the CHECK and guarded by a drift test. A new platform subject type is a platform migration (I8).

### 4.2 Append-only, enforced (N2, PG 2)

| Layer | What it does |
|---|---|
| Grants (`db/grants.yaml`) | `nava_onboard`: INSERT on `(id, action, subject_type, subject_key, actor_system, source, request_id, detail)`, plus SELECT. No UPDATE, DELETE or TRUNCATE for any runtime role. No other runtime role gets any grant. |
| `BEFORE INSERT ... FOR EACH ROW` assert | `occurred_at = now()` and `txid = pg_current_xact_id()`, for **every** role. There is **no `nava_migrator` exemption**: the owner has no INSERT policy, so it could never use one (spike F7). |
| `BEFORE UPDATE OR DELETE OR TRUNCATE ... FOR EACH STATEMENT` guard | Raises `42501` for every role, **the owner included**. It is statement-level because a row guard never fires when FORCE RLS leaves the owner 0 matching rows, and TRUNCATE has no rows (TA spike T1, T1b, T7). Both functions are `SECURITY INVOKER` and owned by `nava_migrator`. |
| What remains | Only the owner or a superuser can `DISABLE TRIGGER` and then tamper. The catalogue gate (C3) catches a trigger left disabled. A disable, tamper and re-enable inside one migration is R-A3-1. |

**Note for Task A:** a test helper that resets tables with TRUNCATE must leave out `platform_audit_log`, or drop and recreate it, because the guard refuses TRUNCATE.

### 4.3 Who can read it: tenants never can, enforced in two independent layers (Q1: both, per Security)

1. **Grants.** Only `nava_onboard` has any grant. `nava_app`, `nava_worker`, `nava_erasure`, `nava_groupsync` and `nava_audit_reader` have none, and `nava_backup` has no CONNECT. The catalogue gate fails CI and every `nava-db migrate` on drift from `db/grants.yaml`.
2. **RLS.** ENABLE + FORCE, with exactly two policies, both `TO nava_onboard`: `FOR SELECT USING (true)` and `FOR INSERT WITH CHECK (true)`. Both are on the A.3 allow-list. A role granted access by mistake still reads 0 rows (PA-2).
3. **Pins (C1–C3, in PA-9):**
   - exactly those two policies, each with `polroles = {nava_onboard}` and its command, and nothing for `PUBLIC`, UPDATE or DELETE;
   - `pg_auth_members` has **no member of `nava_onboard`**, because a `TO nava_onboard` policy also applies to its members;
   - both guard triggers are present, with `tgenabled = 'O'`.
4. **Reachability.** Only `cmd/nava-onboard` holds a `nava_onboard` pool, and only behind `ResolveOperator` (audience `nava-operator-api`, realm role `nava-operator`, an `(iss, sub)` allow-list, RS256). A tenant token fails the audience check. `internal/audit/read` and `internal/audit/export` query `audit_log` only. **The lint is scoped to Go packages (nit):** it fails if `platform_audit_log` is named in any Go package other than `internal/audit/platform`, `cmd/nava-onboard` and `internal/db/catalog`, and their tests. Migrations and the YAML manifests are not linted.
5. **Isolation registry:** each tenant role × each command, plus "tenant auditor read and export return no platform entry".

### 4.4 Same-transaction rule (B1, N4, PG 1)

There is one deferred constraint trigger function, `platform_audit_commit_check(subject_type, key_column)`, `SECURITY INVOKER`, written like `audit_commit_check`: plpgsql locals, and it reads `OLD` on DELETE. At COMMIT it requires an entry with `txid = pg_current_xact_id()`, the same `subject_type`, and `subject_key = <row>.<key_column>::text`. A single entry covers every checked row in the transaction that shares the subject (spike F2). An entry written inside a savepoint counts (F3).

**`platform:` section of `db/audited-tables.yaml`** (CI-A3 reads `events` and `when` from it; N4):

| Table | `events` | `when` | `subject_type` / key | Write privileges that are **not** checked (`mirror_exempt`) | Lands in |
|---|---|---|---|---|---|
| `embedding_client_registry` | INSERT, UPDATE, DELETE | — | `embedding_client_registry` / `client_id` | none | **Task A** |
| `tenants` (trigger 1) | INSERT | — | `tenant` / `id` | `nava_app` UPDATE (`time_zone`): not a lifecycle column, audited as `tenant_setting` in the tenant's log | Task B |
| `tenants` (trigger 2) | UPDATE OF `state` | `OLD.state IS DISTINCT FROM NEW.state` | `tenant` / `id` | (as above) | Task B |
| `tenant_identity_binding` | INSERT | — | `tenant` / `tenant_id` | none | Task B |
| `tenant_email_domain` | INSERT, DELETE | — | `tenant` / `tenant_id` | none | Task B |
| `tenant_admin_group` | **INSERT** | — | `tenant` / `tenant_id` | `nava_groupsync` DELETE, directly or through `REFERENCES groups ON DELETE CASCADE`: **mirror of the identity provider, Keycloak is the source; same reason as `groups`** | Task B |
| `tenant_auditor_group` | **INSERT** | — | `tenant` / `tenant_id` | (same as `tenant_admin_group`) | Task B |

**CI-A3 rules for `platform:` (Security B1 fix 3, chair ruling):**
- (i) Every role that holds a privilege mapping to a listed event (INSERT → INSERT; UPDATE, including column UPDATE, of a listed column → UPDATE; DELETE → DELETE) **must be `nava_onboard`**. The check reads the platform log as the invoker, and only `nava_onboard` may read it.
- (ii) Every other write privilege on the table must have a `mirror_exempt` entry `{role, privilege, reason}` with a non-empty reason. CI-A3 fails on a write privilege that is in neither place.
- (iii) Trigger shapes, events and `WHEN` clauses must equal the manifest, and two triggers on one table are allowed.

Task A delivers the `events:`/`when:` reading in CI-A3 (N4), with the registry row. Rules (i) and (ii) are enforced from Task B, where the first table with another writer appears. The registry trivially satisfies them in Task A.

**Why mirror-exempt is safe.** No `nava_groupsync` write fires a platform check, so group sync never needs to read the platform log, and the "only `nava_onboard` reads it" boundary holds. The DELETE is still recorded at its source: Keycloak's admin event log for the group, and the `groups` tombstone row.

### 4.5 The writer

`audit.AppendPlatform(ctx, tx pgx.Tx, e PlatformEntry) (uuid.UUID, error)`, in `internal/audit/platform`.

- It ignores `app.tenant_id`.
- `detail` is typed: `RegistryDetail{client_id, display_name, kind, state}` and `TenantDetail{state, issuer, org_id, idp_aliases, email_domains, admin_group_id, auditor_group_id}`. It goes through `secrets.Check`. There is no field for an email address, a secret or a token.
- **C4:** for operator actions, the `Actor` is built only from `identity.Operator.PrincipalID`, the validated `sub` from `ResolveOperator`, as `"operator:" + sub`. Nothing in the request body or headers can set it. `AppendPlatform` takes an `identity.Operator` (or the `onboarding` system constant), never a free string, and a unit test pins this.
- A 23505 on `_commit_key` maps to `ErrDuplicateEntry`.

### 4.6 What each flow writes (N1)

**The rows-changed rule:** each step writes its entry **only when its guarded statement changed at least one row** (`RowsAffected() > 0`). A replay that changes nothing writes nothing, and it needs nothing, because the trigger does not fire either (spikes T6, F4). An unconditional write would add a stray entry on replay.

| Flow (`internal/onboard/store.go` unless noted) | Transaction | Entry |
|---|---|---|
| `POST /api/v1/operator/embedding-clients` (TICK-814) | the registry INSERT | `create`, `embedding_client_registry`, `client_id`, `operator:<sub>`, `source = system` |
| `Begin` (:77): `tenants` INSERT and domains INSERT | its own | `create`, `tenant` (one entry covers both) |
| `Bind` (:138) | its own | `update`, `tenant` |
| `recordGroup` admin (:205) | its own | `update`, `tenant`, only if the pointer INSERT changed a row. **Today the code discards `RowsAffected` (:224); Task B must read it.** |
| `recordGroup` auditor | its own | (same as admin) |
| **P5-23 auditor reconcile for active tenants** (`recordGroup` through `tenant_auditor_group_insert_active`) | its own | (same rule: an entry only when it inserted a row) |
| `Activate` (:315) | its own | `state_change`, `tenant`, only if `WHERE state = 'provisioning'` matched |
| `ReleaseDomains` (:353) | its own | `update`, `tenant`, only if it deleted at least one domain. The tenant is not deleted. |
| Later suspend or offboard | — | `state_change` or `delete`, `tenant` |
| Group sync deletes a pointer (directly or by cascade) | group sync's | **none: mirror-exempt** (§4.4) |

`source` is `onboarding` for every `internal/onboard` step, and `system` for the operator POST and the operator limits-style routes.

### 4.7 Reading it (Q4 ruling)

There is no read route in M1. Operators read the table directly as `nava_onboard`. Task C, the operator route `GET /api/v1/operator/audit/entries` with its index, becomes a backlog item once the ADR is accepted.

## 5. Accepted risks (proposed)

| # | Risk | Mitigation | Owner | Revisit trigger |
|---|---|---|---|---|
| **R-A3-1 / AR-TICK-1260-01 (Low)** | **There is no hash chain.** The table owner (`nava_migrator`) or a superuser can `DISABLE TRIGGER` and then UPDATE, DELETE or **TRUNCATE** `platform_audit_log`, and re-enable the trigger within one migration, with no trace. TRUNCATE ignores RLS. With the triggers on, the statement guard refuses all three. This is the same class as R-A1 / AR-TICK-409-01: whoever can do this could also recompute a chain. | The statement-level guard; the C3 pin on `tgenabled`; the migrator is one-shot and granted to no one (D28); append-only grants. | Solution Architect | The same trigger as R-A1: an external anchor for both logs at once. |
| R-A3-2 | A compromised `nava-onboard` could insert a forged entry under its own credential. | C4: the actor comes only from the validated operator `sub`. Writes are bounded to `nava_onboard`'s grants. | Security reviewer | The `nava-onboard` credential is shared with another service. |
| R-A3-3 | Tenants cannot see their own onboarding record. | It is an operator record by design (chair). | CTO | A buyer asks for it. Then add an operator-curated export, never a tenant read path. |
| R-A3-4 | **No backfill.** Tenants onboarded before Task B have no `tenant/create` entry, and their lifecycle history starts at Task B's migration. The registry has no gap, because it is empty until TICK-814 ships with Task A. | The `tenants.created_at` and `state` columns remain the record of earlier onboarding. The migrator cannot write the table (no INSERT policy, by design). | Technical Lead | An auditor asks for pre-Task-B lifecycle evidence. |
| R-A3-5 | The two allow-listed `USING (true)` policies are the first non-tenant policies on a global table. | `TO nava_onboard` only, with no members (C2), pinned by PA-9. | Security reviewer | Any new role is proposed for them. |
| R-A3-6 | The group-sync pointer DELETE is audited in neither sink. | Keycloak's admin events and the `groups` tombstone; same as `groups` today. | Security reviewer | Group sync starts writing anything that Keycloak does not hold. |

## 6. Acceptance tests

| # | Test | Task |
|---|---|---|
| PA-1 | As each of `nava_app`, `nava_worker`, `nava_erasure`, `nava_groupsync` and `nava_audit_reader`: SELECT, INSERT, UPDATE, DELETE and TRUNCATE on `platform_audit_log` each fail with `42501`. | A |
| PA-2 | The migrator grants `nava_app` SELECT inside a rolled-back test transaction. `nava_app` reads 0 rows from a seeded table. | A |
| PA-3 | `nava_onboard` UPDATE, DELETE and TRUNCATE each fail with `42501`. As `nava_migrator`, the owner: UPDATE, DELETE and TRUNCATE each raise `42501` from the statement guard. An INSERT with a forged `occurred_at` fails for every role. | A |
| PA-4 (A) | A registry INSERT with no entry fails at COMMIT with `23514`. With the entry, it commits. | A |
| PA-4 (B) | `tenants` INSERT with no entry fails. `UPDATE tenants SET state = state` with no entry **commits** (the WHEN clause). A real state change with no entry fails. A `nava_app` `time_zone` update commits. Binding, domain and pointer INSERTs with no entry fail, and a domain DELETE with no entry fails. **The group-sync pointer DELETE commits with no entry, both directly (the existing groupsync tombstone integration test, unchanged) and through the `groups` `ON DELETE CASCADE` route.** | B |
| PA-5 | The operator POST writes exactly one entry, and the `audit_log` row count is unchanged for every tenant. | A (TICK-814) |
| PA-6 | With platform entries seeded, a tenant auditor's read and export return none of them, and tenant chain verification is byte-identical. A tenant token on `/api/v1/operator/*` gets 401. | A |
| PA-7 | Provision writes **one entry per step that changed a row** (§4.6 table). A replayed `Begin`, `Bind`, `recordGroup` or `Activate`, and the P5-23 reconcile on an already-linked tenant, write no new entry. | B |
| PA-8 | A secret-shaped `detail` value is refused before the INSERT. No `PlatformEntry` struct has an email or secret field. **C4:** with a request that carries a spoofed operator name, the stored `actor_system` is `operator:<validated sub>`. | A |
| PA-9 | Catalogue: the grants equal the manifest. **C1:** exactly two policies, `{nava_onboard}`, SELECT and INSERT. **C2:** no row in `pg_auth_members` with `roleid = nava_onboard`. **C3:** both guard triggers are present with `tgenabled = 'O'`. CI-A3 reads `events`/`when` (N4) and, from Task B, rules (i) and (ii). | A (B adds i, ii) |
| PA-10 | No DDL change to `audit_log`, `audit_chain_head` or their policies and triggers. | A |

## 7. Invariant check (ADR-001 I1–I9; incomplete, see the note at the top)

| Invariant | Holds? | How |
|---|---|---|
| I1 tenant wall | Yes | `audit_log` is untouched. The new table is a declared global table (a D-P10 review). It has FORCE RLS, and its two non-tenant policies are allow-listed and pinned. |
| I2 tenant source | Yes | No tenant comes from the caller. A lifecycle key is read from the row the platform wrote. |
| I3 least privilege | Yes | No new role, no `SECURITY DEFINER`, no grant to `nava_groupsync` (B1 closed without widening). Every grant comes from the manifest. |
| I7 idempotency | Yes | `_commit_key` plus the rows-changed rule: a replay writes nothing. |
| I8 configuration over code | Yes | Platform subject types are added by platform migration. |
| I4, I5, I6, I9 | n/a | |

## 8. Sequencing (for the Technical Lead)

1. **Task A, which unblocks TICK-814.** Only what the registry needs:
   - the table, with `_pkey` and `_commit_key`;
   - the INSERT assert with no exemption, and the statement guard (N2);
   - grants, the two RLS policies, the allow-list and the `global-tables.yaml` entry;
   - `AppendPlatform` with the typed `RegistryDetail` and the C4 actor rule;
   - the commit-check function, attached to `embedding_client_registry`;
   - the `platform:` manifest section, with CI-A3 reading `events`/`when` (N4);
   - the C1–C3 pins, and the Go-scoped lint;
   - tests PA-1, 2, 3, 4 (A), 6, 8, 9 (A part) and 10.
   TICK-814 then calls `AppendPlatform` and owns PA-5.
2. **Task B: onboarding lifecycle.**
   - Every §4.6 step writes its entry under the rows-changed rule, including `recordGroup` reading `RowsAffected` and the P5-23 reconcile.
   - The triggers on `tenants` (split, PG 1) and the four onboarding tables, in the same migration as the code. Otherwise onboarding fails at COMMIT.
   - The `mirror_exempt` entries, and CI-A3 rules (i) and (ii).
   - Move the five tables out of `exempt:`.
   - **A fixture seeding helper** (for example, `dbtest.SeedTenant` writing a `tenant/create` entry as `nava_onboard`) and the migration of the roughly 209 writes in 72 test and compose-case files (N3). The Technical Lead sizes this; it may justify splitting the fixture sweep from the code.
   - Tests PA-4 (B) and PA-7.
3. **Task C: backlog, outside M1** (Q4).

**Lock plan (Postgres L1).** Creating the table locks nothing existing. In Task B, attaching the triggers takes SHARE ROW EXCLUSIVE on `tenants` and the onboarding tables under `lock_timeout = '5s'`. Reads and FK-checked child writes are not blocked; only writers to `tenants` queue.

## 9. Open questions

None for this revision. Every rev 0 question is answered: Q1 (both layers), Q2 (safe, with the trigger split and two indexes), Q3 (`pending_invite` stays exempt; TA and Security agree), Q4 (Task C out of M1).
