---
type: rfc
id: RFC-026
title: ADR-004-A3 — platform audit sink for operator and tenant-lifecycle actions
status: DRAFT (rev 0, for critique)
date: 2026-12-04
issue: TICK-1260
amends: ADR-004 (audit log); ADR-007 D13 (meaning of "audited" for the operator POST)
target: ADR-004-A3
---

# RFC-026: a platform audit sink (ADR-004-A3)

> **Numbering.** RFC-025 is the highest RFC in the repo, so this one is RFC-026. ADR-004-A2 is already reserved by ADR-007 D5 / RR5 (`envelope_version` and `via_client_id`), so this amendment is **ADR-004-A3**.
>
> **Invariants.** The project description is empty, so it does not list the invariants. I checked this design against ADR-001 §1 (I1–I9), which is the recorded set. My role brief says there are eight invariants and ADR-001 has nine. Treat the invariant check in §7 as **incomplete** until the project description is filled in.

## 1. Decision

Add **one new append-only table, `platform_audit_log`**. It holds audit entries whose subject has no tenant (a platform object) or whose subject is the tenant itself (its lifecycle and its binding to the identity provider).

- **`audit_log` does not change.** Its columns, CHECK constraints, RLS policies, triggers, hash chain, sealer, reader and export all stay as they are.
- **Only `nava_onboard` writes it, and only `nava_onboard` reads it.** Every tenant-facing role is shut out in two independent layers: no grant, and RLS with no policy for that role (see §4). CI proves both.
- **ADR-007 D13: "audited" for the operator POST** means exactly one `platform_audit_log` entry with `subject_type = embedding_client_registry` and `subject_key = client_id`. The tenant PUT stays in the tenant's `audit_log` under `embedding_client`, which TICK-810 already registered.
- **Tenant lifecycle is covered by the same amendment.** Create, activate, release and every later state change write one `tenant` entry in `platform_audit_log`. That closes the I8 gap that `db/audited-tables.yaml` records for `tenants`, `tenant_identity_binding`, `tenant_email_domain`, `tenant_admin_group` and `tenant_auditor_group`.
- **The rule for choosing a sink.** An operator action on a row that belongs to one existing tenant still goes to **that tenant's** `audit_log`. `tenant_limits` is the precedent, and that tenant's auditors are entitled to see it. `platform_audit_log` is only for subjects that have no tenant, and for the tenant's own existence and identity binding. The second group must outlive the tenant and is platform evidence.

## 2. Problem

ADR-007 D13 says `POST /api/v1/operator/embedding-clients` is audited. The entry cannot go into `audit_log`:

| Fact | Where |
|---|---|
| `tenant_id uuid NOT NULL`, FK to `tenants`, forced RLS on `app.tenant_id` | `db/migrations/20261102233600_audit_log.sql` |
| `audit.Append` takes the tenant from `app.tenant_id`, and returns `ErrInvalidEntry` when none is set | `internal/audit/append.go` (`prepare`) |
| `subject_id` is a uuid. The registry key is text `client_id` (1–255 characters) | `20261203233700_embedding_client_tables.sql` (TICK-814 branch) |
| R2 has no platform subject type. The same gap is already recorded for tenant lifecycle ("R2 has no tenant subject type") | `db/audited-tables.yaml`, `exempt:` |
| `embedding_client_registry` is the first entry in `db/global-tables.yaml` (no `tenant_id`, no RLS) | TICK-814 branch |

## 3. Options

| Option | Moving parts | Touches `audit_log` chain or RLS? | Tenants can read platform rows? | Verdict |
|---|---|---|---|---|
| **(a) Separate `platform_audit_log`** (this RFC) | 1 table, 2 triggers, 1 commit-check function, 1 Go writer, a manifest section, 2 allow-listed policies | No | No: no grant, and RLS with no policy for tenant roles | **Chosen** |
| (b1) Make `audit_log.tenant_id` nullable | NULL-aware PK, FKs, RLS, commit check, sealer, verifier and export | **Yes.** It breaks I1 ("every key leads with `tenant_id`") and the per-tenant chain | A NULL row falls outside every canonical policy, so a non-canonical policy would be needed | Rejected |
| (b2) A sentinel "platform tenant" in `audit_log` | A sentinel `tenants` row, chain head, sealer runs, a reader for operators | Its own chain, but the sentinel is a real tenant id | One bug away: any path that sets `app.tenant_id` to the sentinel reads every operator entry. Isolation would rest on "no binding names it", which is intended, not enforced | Rejected |
| (c) Structured log line only, and D13 drops "audited" | 0 | No | No | Rejected. A log line is not evidence (it is not transactional and has no retention contract). It leaves tenant lifecycle unaudited, so onboarding would need a second RFC, which the chair ruled out |
| (a′) Put each lifecycle entry in the target tenant's `audit_log` (the `tenant_limits` pattern) | 2 subject types | No | **Yes, by design**, which the chair rules out. Offboarding also cannot record itself in a log that must go with the tenant, and the registry has no target tenant | Rejected for lifecycle. Kept for per-tenant config (§1) |

## 4. Design

### 4.1 Table

New, empty, unpartitioned. Volume is tens of rows a day (operator actions and onboarding).

```sql
CREATE TABLE platform_audit_log (
    id           uuid        NOT NULL,                              -- UUIDv7, minted by the writer
    occurred_at  timestamptz NOT NULL DEFAULT now(),
    txid         xid8        NOT NULL DEFAULT pg_current_xact_id(), -- commit check only
    action       text        NOT NULL,
    subject_type text        NOT NULL,
    subject_key  text        NOT NULL,                              -- client_id, or tenants.id as lowercase text
    actor_system text        NOT NULL,                              -- 'operator:<sub>' (tenantlimits pattern) or 'onboarding'
    source       text        NOT NULL,
    request_id   text,
    detail       json,                                              -- RFC 6902, stored bytes as written
    CONSTRAINT platform_audit_log_pkey PRIMARY KEY (id),
    CONSTRAINT platform_audit_log_commit_key UNIQUE (txid, subject_type, subject_key, action),
    CONSTRAINT platform_audit_log_action_check CHECK (action IN ('create', 'update', 'state_change', 'delete')),
    CONSTRAINT platform_audit_log_subject_type_check CHECK (subject_type IN ('embedding_client_registry', 'tenant')),
    CONSTRAINT platform_audit_log_source_check CHECK (source IN ('onboarding', 'system')),
    CONSTRAINT platform_audit_log_subject_key_check CHECK (length(subject_key) BETWEEN 1 AND 255),
    CONSTRAINT platform_audit_log_text_nonempty_check CHECK (actor_system <> '' AND request_id <> ''),
    CONSTRAINT platform_audit_log_detail_size_check CHECK (octet_length(detail::text) <= 65536)
);
CREATE INDEX platform_audit_log_subject ON platform_audit_log (subject_type, subject_key, occurred_at DESC);
```

- **No `tenant_id` column, on purpose.** A tenant lifecycle entry names its tenant in `subject_key`. There is no column a future policy could mistake for a tenant key, and no FK to `tenants`, so the entry outlives an offboarded tenant.
- **No `actor_principal_id`.** Operators are not tenant principals (D-P12 operator token). The actor is `operator:<sub>`, the same as `internal/tenantlimits`, or the system actor `onboarding`.
- **No diff salt and no erasure transition.** `detail` holds no end-user personal data (§4.5), so there is nothing to erase.
- **Vocabulary.** `internal/audit/subjects` gains a separate `Platform` list. A CHECK mirrors it, and a test in the style of `TestP510bSubjectTypesMirrorRegistry` fails on drift. A new platform subject type is a platform migration (I8), as in R2.

### 4.2 Append-only, enforced

| Layer | What it does |
|---|---|
| Grants (`db/grants.yaml`) | `nava_onboard`: INSERT on `(id, action, subject_type, subject_key, actor_system, source, request_id, detail)`, and SELECT on every column. No UPDATE or DELETE for any role. No other runtime role gets any grant. |
| `BEFORE INSERT` trigger (R10 pattern) | Asserts, and never rewrites, `occurred_at = now()` and `txid = pg_current_xact_id()` for every role except `nava_migrator`. `SECURITY INVOKER`, owned by `nava_migrator`. |
| `BEFORE UPDATE OR DELETE` trigger | Raises `42501` for every role, the owner included. There is no transition. |
| `TRUNCATE` | Not granted. The owner is a one-shot migrator granted to no one (D28). |

### 4.3 Who can read it: tenants never can, enforced

1. **Grants.** No tenant-facing role (`nava_app`, `nava_worker`, `nava_erasure`, `nava_groupsync`, `nava_audit_reader`) gets any privilege. `nava_backup` has no CONNECT. `db/grants.yaml` is the only source of grants (I3), and the catalogue gate fails CI and every `nava-db migrate` when the live grants differ from it.
2. **RLS as a second, independent layer.** `ENABLE` + `FORCE ROW LEVEL SECURITY`, with exactly two policies, both `TO nava_onboard`: `FOR SELECT USING (true)` and `FOR INSERT WITH CHECK (true)`. Both go on the A.3 allow-list (I1 requires that for a policy that does not test `app.tenant_id`). If a role is ever granted SELECT by mistake, it still reads zero rows and cannot insert.
3. **Reachability.** Only `cmd/nava-onboard` holds a `nava_onboard` pool. Its operator routes require the operator token (D-P12), and a tenant token is refused with 401. `internal/audit/read` and `internal/audit/export` query `audit_log` only. A lint test fails if `platform_audit_log` is named outside `internal/audit/platform` and `cmd/nava-onboard`.
4. **Isolation registry.** A new attack-path entry in `internal/tenancy/isolation` covers each tenant role × each command, plus "tenant auditor read and export return no platform entry".

### 4.4 Same-transaction rule (ADR-004 decision 2, applied to platform tables)

There is one deferred constraint trigger function, `platform_audit_commit_check(subject_type, key_column)`, `SECURITY INVOKER`. At COMMIT it requires an entry with `txid = pg_current_xact_id()`, the same `subject_type`, and `subject_key = NEW.<key_column>::text`. It is attached to:

| Table | Events | `subject_type` | Key |
|---|---|---|---|
| `embedding_client_registry` | INSERT, UPDATE, DELETE (UPDATE and DELETE have no grant yet; the check is ready for the retire route) | `embedding_client_registry` | `client_id` |
| `tenants` | INSERT, UPDATE OF `state` (not `time_zone`, which `nava_app` sets under `tenant_setting` in the tenant's log) | `tenant` | `id` |
| `tenant_identity_binding`, `tenant_email_domain`, `tenant_admin_group`, `tenant_auditor_group` | INSERT, UPDATE, DELETE | `tenant` | `tenant_id` |

`db/audited-tables.yaml` gets a `platform:` section (table, writer roles, events, subject type, key column, attached). CI-A3 treats it like `audited:`. Those five tenant tables move out of `exempt:`. `pending_invite` stays exempt (see Q3).

### 4.5 The writer

`audit.AppendPlatform(ctx, tx pgx.Tx, e PlatformEntry) (uuid.UUID, error)` lives in `internal/audit/platform`. It writes inside the caller's transaction.

- **It ignores `app.tenant_id`.** It neither reads nor requires one. Onboarding's provisioning transaction has the new tenant set, and the operator POST has none. Who may write is decided by the role grant, not by the code.
- **`detail` is typed, not free-form.** There is one Go struct per subject type: `RegistryDetail{client_id, display_name, kind, state}`, and `TenantDetail{state, issuer, org_id, idp_aliases, email_domains, admin_group_id, auditor_group_id}`. The writer serialises it as an RFC 6902 diff and runs `secrets.Check` (R5, R6) before the INSERT. Invite emails, Keycloak client secrets and tokens have no field, so they cannot be written. That is the enforcement of "no end-user personal data".
- **Idempotency (I7).** `platform_audit_log_commit_key` allows at most one entry per (transaction, subject, action). A replayed onboarding request or POST that writes nothing writes no entry. A 23505 on `_commit_key` maps to `ErrDuplicateEntry`, as `Append` does.

### 4.6 What each flow writes

| Flow | Entry |
|---|---|
| `POST /api/v1/operator/embedding-clients` (TICK-814) | `create`, `embedding_client_registry`, `client_id`, `operator:<sub>`, `source = system`, `detail` = the four public columns. Written in the same `nava_onboard` transaction as the registry INSERT. |
| Onboarding provision (creates `tenants`, binding, domains, group pointers) | One `create`, `tenant`, `<tenant id>`, `onboarding`, `source = onboarding` |
| Activate (`provisioning` → `active`) | `state_change`, `tenant` |
| Release a provisioning tenant (TICK-280 deletes its domains) | `delete`, `tenant` |
| Later lifecycle (suspend, offboard) | `state_change` or `delete`, `tenant`. No new RFC is needed while the subject stays `tenant`. |

### 4.7 Reading it

M1 has no reader beyond tests. I recommend a small operator route, `GET /api/v1/operator/audit/entries` on nava-onboard (operator token, keyset pagination on `(occurred_at, id)`, filter by subject), as its own task. TICK-814 and the acceptance of TICK-802 do not depend on it.

## 5. Accepted risks (proposed)

| # | Risk | Mitigation | Revisit trigger |
|---|---|---|---|
| R-A3-1 | **No hash chain.** A superuser or the migrator could rewrite `platform_audit_log` without detection. (`audit_log` has R-A1 for whole-chain rewrites by the owner, but per-row tampering there is detected.) | Append-only by grant and by trigger. The migrator is one-shot and granted to no one. At this volume, an in-transaction chain on a single head row is cheap to add later without changing the writer API. | A customer or certification asks for tamper evidence on operator actions. |
| R-A3-2 | Tenants cannot see their own onboarding record (binding, domains, activation). | It is an operator record by design (chair's constraint). | A buyer asks for it. Then add an operator-curated export, never a tenant read path. |
| R-A3-3 | The two allow-listed `USING (true)` policies are the first non-tenant policies on a global table. | They apply to `nava_onboard` only, which already creates tenants. The allow-list test pins exactly these two. | Any new role is proposed for them. |

## 6. Acceptance tests (for the ADR)

| # | Test |
|---|---|
| PA-1 | As each of `nava_app`, `nava_worker`, `nava_erasure`, `nava_groupsync` and `nava_audit_reader`: SELECT, INSERT, UPDATE and DELETE on `platform_audit_log` each fail with `42501`. |
| PA-2 | The migrator grants `nava_app` SELECT inside a rolled-back test transaction. `nava_app` then reads **0** rows from a seeded table, so the RLS layer holds on its own. |
| PA-3 | `nava_onboard` UPDATE and DELETE fail. A `nava_migrator` UPDATE fails at the trigger. |
| PA-4 | A registry INSERT with no entry fails at COMMIT. With the entry it commits. The same holds for `tenants` INSERT and UPDATE OF `state`, and for each of the four onboarding tables. A `time_zone` update needs no platform entry. |
| PA-5 | The operator POST writes exactly one `platform_audit_log` entry, and the `audit_log` row count is unchanged for every tenant. |
| PA-6 | With platform entries seeded, a tenant auditor's `GET /api/v1/audit/entries` and export return none of them, and chain verification for the tenant is byte-identical to before. A tenant token on `/api/v1/operator/*` gets 401. |
| PA-7 | Provision → one `tenant/create`. Activate → one `state_change`. Release → one `delete`. A replayed onboarding request → no new entry. |
| PA-8 | A secret-shaped value in a `detail` field is refused before the INSERT. A test asserts that no `PlatformEntry` struct has an email or secret field. |
| PA-9 | Catalogue: the grants equal `db/grants.yaml`, the allow-list holds exactly the two `nava_onboard` policies, and CI-A3 covers the `platform:` section. |
| PA-10 | A schema snapshot shows no DDL change to `audit_log`, `audit_chain_head` or their policies and triggers. |

## 7. Invariant check (against ADR-001 I1–I9; incomplete, see the note at the top)

| Invariant | Holds? | How |
|---|---|---|
| I1 tenant wall | Yes | `audit_log` is untouched. The new table is a declared global table (a D-P10 security-review change) and still has FORCE RLS. Its two non-tenant policies are allow-listed. |
| I2 tenant source | Yes | No tenant is taken from the caller. A lifecycle entry's key is read from the onboarding row the platform wrote. |
| I3 least privilege | Yes | No new role and no `SECURITY DEFINER`. Every grant comes from the manifest. |
| I4 write pipeline | n/a | These are not record writes. The same-transaction rule is kept by §4.4. |
| I6 durable path | n/a | No workflow starts. |
| I7 idempotency | Yes | `_commit_key`, and a replay writes no entry. |
| I8 configuration over code | Yes | A new platform subject type is a platform migration. No tenant DDL. |
| I5, I9 | n/a | |

## 8. Sequencing (for the Technical Lead)

1. **Task A (unblocks TICK-814):** the table, triggers, grants, policies and allow-list; `AppendPlatform`; the commit check on `embedding_client_registry`; the manifest `platform:` section; PA-1, 2, 3, 4 (registry), 5, 6, 8, 9, 10. TICK-814 then calls `AppendPlatform` in its transaction.
2. **Task B:** onboarding writes the `tenant` entries, and the check is attached to `tenants` and the four onboarding tables in the same migration as the code (PA-4 tenant part, PA-7). It must land together, or onboarding fails at COMMIT.
3. **Task C (optional for M1):** the operator read route.

The migration locks: creating the table takes no lock on an existing table. Attaching the triggers takes SHARE ROW EXCLUSIVE on `tenants` and the onboarding tables for milliseconds, under `lock_timeout = '5s'`.

## 9. Open questions for critique

- **Q1 (Security & Multi-Tenancy Reviewer):** do you want both layers (grants plus allow-listed RLS), or grants and the catalogue gate alone? I recommend both: two policies buy a layer that still holds when one grant goes wrong.
- **Q2 (Postgres specialist):** is it safe to put the deferred commit-check trigger on `tenants`? It is hot for reads, but its writes are rare, and the trigger fires only on INSERT and UPDATE OF `state`. Also, do you agree that an unpartitioned table with one subject index is right at about 10⁴ rows a year?
- **Q3:** `pending_invite` (written by onboarding and holding an email). Should it stay exempt (the user-identity mirror), or have its re-invite count as a `tenant/update` with no email in `detail`? I recommend it stays exempt.
- **Q4 (CTO):** is the operator read route (Task C) M1 scope?
