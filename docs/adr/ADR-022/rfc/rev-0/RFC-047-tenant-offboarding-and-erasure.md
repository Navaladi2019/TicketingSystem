---
type: rfc
id: RFC-047
title: "D23 part 1: tenant offboarding (close, final export, hard delete, proof) and erasure vs. the immutable audit trail"
status: DRAFT (rev 0, for critique round 1)
date: 2026-12-18
issue: TICK-38
author: Solution Architect
proposed_adr: ADR-022 (number assumed; highest in repo is ADR-021)
numbering_note: "RFC-047 assumed. Highest RFC number found is RFC-046 (open ADR-019-A3 branch); RFC-044 is used twice in docs/adr."
---

# RFC-047: removing a tenant, and erasing without breaking the audit trail

> **Invariants source.** The project description of *Ticket Management System* is empty, so the invariant check is **incomplete**. Checked against [[ADR-001-platform-blueprint]] I1–I9 (nine, not eight). Touched: I1, I2, I3, I4, I6, I7 (section 6).

## In plain words

- **What changes:** our staff can close a customer's account for good. The customer gets one last copy of all its data, everything is then deleted from the live system, and we hand over a report that says what was deleted and when the last backup copies expire.
- **Why:** today a customer can only be switched off (suspended). Contracts and data-protection law require that a departing customer's data is returned and then really deleted.
- **What you'll see when it's done:** one operator starts the closing of a suspended customer and exports its data; a second operator confirms the deletion; a job deletes everything and prints a deletion report. A new customer can never receive the old customer's mail or webhooks.
- **Codes used below:** **Tenant** = one customer. **Operator** = our staff. **Fence** = the database check, at the start of each tenant transaction, that refuses work for a tenant that is being closed ([[ADR-021-customer-pods]] D7). **Tombstone** = a row kept after deletion only so that a name or address is never handed to someone else. **Audit chain** = the tenant's audit entries linked by hashes ([[ADR-004-audit-log]]). **Platform audit log** = our staff's own audit table, which has no tenant column and so outlives a deleted tenant ([[ADR-004-A3-platform-audit-sink]]). **S64** = the story that builds this (TICK-1481); **S67** = suspension (TICK-1488, [[ADR-016-operator-tenant-management]]).

## 1. Summary

- **Offboarding is a four-state, two-operator, fenced hard delete in place.** `suspended → closing → deleting → deleted`. `closing` fences the tenant and allows the final export; a *second* operator moves it to `deleting`, which is irreversible; a resumable one-shot job `nava-offboard` deletes every row, Keycloak object and open workflow, verifies zero rows, and writes the deletion report into `platform_audit_log`.
- **What is kept:** the `tenants` row (scrubbed to `id`, `state`, `state_version`, `created_at`, `onboarding_request_hash`, `address_label`, `deleted_at`), retired `inbound_binding` rows (ADR-011 IR11 / A1-2), the `tenant_offboarding` record, and the platform audit entries. Nothing else.
- **Erasure beats immutability; legal hold beats erasure.** A person's erasure inside a live tenant uses the existing ADR-004 R23 transition (diff erased, chain still verifies) plus pseudonymising the `principals` row. A whole-tenant delete removes the tenant's audit chain after the tenant has received it in the export; we keep its head hash in the platform audit log so either side can later prove the export is complete and unaltered. A tenant under legal hold cannot be deleted.
- **I4 is kept by moving the audit, not skipping it:** every delete transaction writes one platform audit entry in the same transaction, and the commit-check trigger accepts that entry for `nava_offboard`.
- **`db/tenant-tables.yaml`** is introduced with two columns only, `export` and `delete`, checked in CI against the catalogue. The `move` column is ADR-021's.
- **What the human must accept:** copies stay in physical backups until the backup retention window passes (we state the date in the report; we do not erase backups), and a grace period between closing and deletion is a contract matter, not enforced by the platform (Q1).

## 2. Context

- S67 gives `active ⇄ suspended`. [[ADR-016-operator-tenant-management]] says D23 *cannot* rely on running work having ended, so it **must block late writes in the database before deleting**, **require two operators**, **end held workflows**, and **clean up Keycloak**.
- [[ADR-018-abandon-failed-onboarding]] already deletes a *never-active* tenant's Keycloak objects (steps 2a–2g, account rule D7) and frees its domains last. We reuse that procedure.
- [[ADR-011-inbound-caller-identity]] D4: no role may DELETE `inbound_binding`; FK to `tenants` does not cascade. IR11: offboarding must keep these tombstones. [[ADR-011-A1-customer-labels-in-addresses]] A1-2: keep the `tenants` row with `address_label`; this RFC says what else in that row is erased (D8).
- [[ADR-004-audit-log]]: `audit_log` is append-only, no DELETE for any role (R9), and every write to an audited table needs an audit entry in the same transaction (decision 2, commit-check trigger). R23/R24 already define a chain-safe erase of one entry's diff. Every FK from an audited table is `NO ACTION`/`RESTRICT` (ADR-004-E5 R29), so deletion must run children-first.
- [[ADR-021-customer-pods]] D7 defines the fence (`tenant_fence`, shared lock + phase read, drain via `pg_locks`), but it is scheduled with "Moves", not built. Its step "Later" needs this RFC's delete to remove an old copy 7 days after a move.
- Temporal: payloads carry references only (ADR-001 D22); the namespace keeps closed runs for **7 days** (`temporal-server/cmd/server/bootstrap.go:34`).
- There is no object storage in the platform today, and no tenant-wide export except the ADR-004 audit export.

## 3. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1 · states** | `tenants.state` gains `closing`, `deleting`, `deleted`. ADR-016 D3's trigger additionally allows only: `suspended→closing`; `closing→suspended` (undo); `closing→deleting`; `deleting→deleted`. Every other transition into or out of them raises `42501`, for every role, superusers included. `deleted` is final. A tenant whose ADR-021 `move_phase` is not empty can't enter `closing` (409 `tenant_moving`), except a pod's old copy in phase `moved`, which may go `moved→closing` directly (ADR-021 "Later"). | One irreversible point (`deleting`) that only a second operator can reach. A closed tenant can't be reactivated by the S67 route. |
| **D2 · fence** | S64 builds ADR-021 D7's `tenant_fence` now, keyed on `state` (Moves later adds `move_phase`). In `closing`, `deleting` and `deleted`, every tenant transaction of `nava_app`, `nava_worker`, `nava_relay`, `nava_purge`, `nava_groupsync`, `nava_inbound`, `nava_erasure` and `nava_audit_reader` is refused. Only `nava_offboard` and `nava_onboard` pass. After committing `closing`, the job lists transactions still holding the tenant's shared lock in `pg_locks` and waits until they end (no timeout in `closing`; it reports them). | ADR-016's "block late writes in the database". A held workflow or late request that wakes during the export or delete gets a refusal, not a half-deleted tenant. |
| **D3 · closing** | `PUT /api/v1/operator/tenants/{tenant}/state` `{state:"closing", confirm_domain, reason_code, reference?}` with `If-Match`; reason `customer_request`, `contract_ended`, `nonpayment`, `other`. Only from `suspended`, and only when the tenant has been `suspended` for at least 1 hour (read from its last `state_change` platform entry) so the sealer, exempt during suspension, has sealed the chain. Undo: the same route with `{state:"suspended"}` while still `closing`. Writes one `platform_audit_log` `state_change` entry (ADR-016 D10) and inserts the `tenant_offboarding` row (D7). | Reuses S67's route, confirmation and retry rules (ADR-016 D4, D8, D9). The 1-hour floor keeps the exported chain sealed in the normal case. |
| **D4 · final export** | `nava-offboard export <tenant> --out <file>` runs only in `closing`. It writes one ZIP, format `nava.tenant.export/v1`: `manifest.json` (tenant id, `state_version`, created time, per-file `sha256` and row count, audit `{anchor_seq, last_seq, head_hash}`), one JSONL file per table whose `export` is `rows` (excluded columns dropped), and `audit.jsonl`, the ADR-004 R20–R22 export of the whole chain, unmasked, with its trailer. Secret values are never exported (only references, and those only where `export` says so). On success it records `export_sha256`, `export_at`, `export_by` on `tenant_offboarding` and writes a platform `export` entry. The operator delivers the file to the customer out of band. Re-running produces a new file and overwrites the record. | The fence makes the export the final state. No object store (no new vendor). The customer can verify the audit part offline with `nava audit verify`. |
| **D5 · waiver** | Instead of D4, `nava-operator tenant export-waive <tenant> --reason <text>` records `export_waived_reason` (≤ 200 chars, no secrets scan needed: operator text) and a platform `update` entry. | A customer that declines its copy, or a tenant deleted for security reasons. |
| **D6 · second operator, then irreversible** | `POST /api/v1/operator/tenants/{tenant}/delete` `{confirm_domain}` with `If-Match` moves `closing→deleting`. Refused with 409 `second_operator_required` if the caller's operator id equals `tenant_offboarding.requested_by` (also a DB `CHECK (approved_by <> requested_by)`), 409 `export_missing` if neither export nor waiver is recorded **for the current `state_version`**, 409 `legal_hold` if `tenants.legal_hold` is true. | ADR-016's two-operator requirement; the export can't be skipped by accident; legal hold wins (D12). |
| **D7 · `tenant_offboarding`** | Tenant table, canonical RLS, `PRIMARY KEY (tenant_id)`: `requested_by`, `requested_at`, `reason_code`, `reference`, `state_version_at_export`, `export_sha256`, `export_at`, `export_by`, `export_waived_reason`, `approved_by`, `approved_at`, `report jsonb`. Written by `nava_onboard` (request, approval) and `nava_offboard` (export, report). Kept after deletion (`delete: keep`). Operator ids only; no tenant content. | The state of a multi-day, two-person process, readable by the operator list API, and surviving the delete. |
| **D8 · what the `tenants` row keeps** | Kept: `id`, `state` (=`deleted`), `state_version`, `created_at`, `onboarding_request_hash`, `address_label`, new `deleted_at`, `legal_hold` (false). **Every other column is reset** to NULL or its default in the final transaction: today `display_name` → NULL, `time_zone` → `'UTC'`, `access_two_person` → default. The keep list lives in `tenant-tables.yaml`; CI fails if a column not on it is `NOT NULL` without a default. `tenant_email_domain` and `tenant_identity_binding` rows are deleted (domains last, as ADR-018 step 3). `inbound_binding` rows are kept, all retired (`retired_at` set, `endpoint_id` NULL); `inbound_endpoint` rows are deleted after their bindings are retired in the same transaction (ADR-011 D4). | Answers A1-2 and keeps IR11: the label and mailbox names can never be re-bound, and an old onboarding key gets 409 (as ADR-018 D1). Nothing that names the customer stays. |
| **D9 · the delete job** | `nava-offboard delete <tenant>`, a one-shot, resumable command on the operator host, only in `deleting`. Steps, in order, each idempotent (I7): **(1)** terminate every open workflow of the tenant (D10); **(2)** Keycloak cleanup: ADR-018 steps 2a–2g with D11's account rule; **(3)** database delete, table by table in reverse FK order computed from `pg_constraint` over the `delete: rows` tables, `audit_log` and `audit_chain_head` last, in batches of at most 5,000 rows per transaction; tables with `external: secrets` delete the referenced secrets through the secrets port before the row; **(4)** scrub and retire (D8); **(5)** free domains; **(6)** one final transaction that counts rows of the tenant in every table of the manifest under RLS, requires 0 for every `delete: rows` table, writes the report (D13) and moves `deleting→deleted`. If any count is not 0, it returns to step 3. Each step can be re-run after a crash; a finished delete re-run writes nothing. | One process, one credential, one order. The final transaction makes "zero rows" and "deleted" the same commit. |
| **D10 · Temporal** | The job lists open runs from `workflow_ref` and from visibility (`WorkflowId STARTS_WITH 't:<tenant>:'`) and calls `TerminateWorkflowExecution` on each. It uses a new mTLS identity, `nava-offboard`, which the custom `Authorizer` allows **only** `TerminateWorkflowExecution` and `ListWorkflowExecutions` in namespace `nava`. Changed through a policy PR with Security review and an image rebuild ([[ADR-001-A1-temporal-server-1-29-7-workload-allow-list]]). Closed histories then expire after the 7-day namespace retention; the report states that date. | I6 forbids starts and signals outside the relay; termination is neither, and the relay is fenced. Held and timer-parked runs (an SLA timer can sleep for weeks) are ended without waiting for them to wake. |
| **D11 · Keycloak accounts for a tenant that was live** | ADR-018 D7's rule, extended: an account whose **only** ties are this tenant's organization and groups is deleted, **including a local account with a credential** (invited users). An account with any other tie (another organization, a group outside `/t/<tenant>`, a non-default role, a service account) loses its membership and groups and is kept. Deletion counts go to the report; no emails. | Live tenants have invited local users, which ADR-018 never deleted. People who also belong to another customer keep their login. |
| **D12 · erasure vs. audit immutability** | **Rule: erasure wins over immutability; legal hold wins over erasure.** (a) **Whole tenant:** the tenant's audit chain is deleted with its data, *after* the tenant received it (D4) or waived it (D5). The report keeps the chain's `head_seq` and `head_hash`, so the exported chain can be proven complete and unaltered against our record. (b) **One person inside a live tenant:** unchanged ADR-004 R23/R24 (diff and salt erased, chain verifies, erasure is itself a chained entry), plus the `principals` row is pseudonymised (name, email and other personal columns cleared; `id` kept so actor references still resolve). Building (b)'s request workflow is deferred (section 8). (c) **Legal hold:** a new `tenants.legal_hold boolean NOT NULL DEFAULT false`, set and cleared only by `nava_onboard` through an operator route with a platform `update` entry, blocks `closing→deleting` and (when built) subject erasure for that tenant. | Data-protection law requires deletion of content; the chain was designed (salted diff hash) to survive erasure; a court or regulator's hold must stop both. |
| **D13 · proof of deletion** | The report is one JSON document, stored in `tenant_offboarding.report` **and** as the `detail` of the final platform `delete` entry: tenant id, timestamps, the two operator ids, reason code, export `sha256` or waiver reason, audit `head_seq`/`head_hash`, rows deleted per table, rows kept per table (tombstones), Keycloak objects deleted and accounts kept, runs terminated, `temporal_history_expires_by` (+7 days), `backups_expire_by` (newest base backup that contains the tenant + backup retention), and the platform entry id. `nava-operator tenant report <id>` prints it; the operator sends it to the customer. | A checkable statement of what was removed, what was kept and why, and what still exists in backups until when. |
| **D14 · the `nava_offboard` role** | New login role, member of nothing, no `BYPASSRLS`, owns nothing, credential only on the operator host (like `nava_erasure`, ADR-001-A6.1). Runs with `app.tenant_id` set to the id the operator typed (ADR-018 D11 extended to this job). On every tenant table: canonical tenant policy **AND** `EXISTS (SELECT 1 FROM tenants t WHERE t.id = <table>.tenant_id AND t.state IN (…))`: `SELECT` in `closing`/`deleting`, `DELETE` in `deleting` only; `UPDATE` only on the D8 scrub columns and `inbound_binding (retired_at, endpoint_id)`. On `audit_log`, SELECT includes `diff` and `diff_salt` (for the export) only under that state condition, and DELETE in `deleting`, **amending ADR-004 R9 and R7** for fenced tenants only. INSERT on `platform_audit_log` only (no SELECT). Grants come from `db/grants.yaml`; the catalogue gate pins the state clause in each policy. | Least privilege (I3): the broad DELETE right is dead for any tenant that a second operator has not moved to `deleting`. No allow-list entry is needed: every policy tests `app.tenant_id`. |
| **D15 · audit of the delete itself (I4)** | Every transaction of D9 step 3–6 writes one `platform_audit_log` entry, `action = delete`, `subject_type = tenant`, `subject_key = <tenant id>`, `detail = {table, rows}`. The ADR-004 commit-check trigger on audited tables accepts, **for `current_user = nava_offboard` only**, a platform entry with the same `txid` and that subject instead of an `audit_log` entry. `platform_audit_log` vocabulary gains `export` (A3-2 action CHECK). | "Commit with audit in one transaction" still holds, in the log that survives the tenant. Tens to hundreds of entries per tenant (1M rows / 5,000), within A3-3's sizing. |
| **D16 · `db/tenant-tables.yaml`** | One entry per tenant table: `export: rows \| none`, `export_exclude: [{column, reason}]`, `delete: rows \| keep \| scrub`, `keep_columns` (for `scrub`), `external: [secrets]` (optional), `reason` (required for `none`, `keep`, `scrub`). CI: the set of tenant tables in the catalogue (every platform table not in `global-tables.yaml`) equals the manifest's set; `keep` and `scrub` are allowed only for `tenants`, `inbound_binding`, `tenant_offboarding` (adding one is a security-review change, like `global-tables.yaml`); the D16 nullability check (D8). `move:` is left to ADR-021's Moves work. | One list that a new migration can't forget: a new tenant table fails CI until someone decides how it is exported and deleted. |

### Initial manifest (draft, for the plan to complete)

| Table group | `export` | `delete` |
|---|---|---|
| `records`, `rfv_*`, `record_links`, `record_shares`, `comments`, `entity_definitions`, `entity_definition_versions`, `workflow_definitions`, `workflow_definition_versions`, `number_formats`, `number_format_versions`, `org_units`, `org_unit_members`, `groups`, `group_members`, `principals`, `principal_preferences`, `acl_versions`, `access_change_request`, `tenant_theme`, `tenant_limits`, `embedding_client`, `pending_invite` | rows | rows |
| `audit_log`, `audit_chain_head` | via the ADR-004 export | rows (last) |
| `outbox`, `idempotency_keys`, `workflow_ref`, `workflow_cause`, `cascade_start`, `record_write_keys`, `record_counters`, `numbering_epochs`, `record_index_fields`, `entity_record_estimates`, `org_unit_closure`, `schema_backfill*` | none (transport, caches, derived; reason per row) | rows |
| `tenant_identity_binding`, `tenant_email_domain`, `tenant_admin_group`, `tenant_auditor_group` | rows (`tenant_email_domain`, others none) | rows (domains in step 5) |
| `tenants` | rows (kept columns + `display_name`, `time_zone`) | scrub (D8) |
| `inbound_binding` (not built) | rows | keep (retired) |
| `inbound_endpoint` (not built) | rows, credential excluded | rows, `external: secrets` |
| `tenant_offboarding` | none | keep |

### The sequence

```mermaid
sequenceDiagram
  participant A as Operator A
  participant B as Operator B
  participant ON as nava-onboard
  participant J as nava-offboard job
  participant DB as PostgreSQL
  participant KC as Keycloak
  participant T as Temporal
  A->>ON: PUT state closing (confirm domain)
  ON->>DB: suspended to closing, fence on, platform entry
  A->>J: export
  J->>DB: drain fenced transactions, read all tables
  J-->>A: ZIP file and sha256 (recorded)
  B->>ON: POST delete (confirm domain)
  ON->>DB: closing to deleting (B is not A, export recorded, no hold)
  A->>J: delete
  J->>T: terminate open runs
  J->>KC: ADR-018 cleanup, extended account rule
  J->>DB: batched deletes, each with a platform entry
  J->>DB: scrub tenants row, retire bindings, free domains
  J->>DB: count zero, report, deleting to deleted
  J-->>A: deletion report
```

```mermaid
stateDiagram-v2
  active --> suspended: S67
  suspended --> active: S67
  suspended --> closing: operator A
  closing --> suspended: undo
  closing --> deleting: operator B, export or waiver, no legal hold
  deleting --> deleted: job, zero rows
```

## 4. Options considered

| Option | Why it lost |
|---|---|
| **Crypto-shredding** (per-tenant key encrypts all tenant data; delete = destroy key) | Only real gain is backups. Needs every column encrypted, which breaks GIN, filter fields and indexes ([[ADR-006-filterable-tenant-fields]]), plus a KMS: a new vendor and recurring cost. Revisit trigger in section 7 (R2). |
| **Soft delete, purge later** (mark deleted, age out) | Data stays readable to every runtime role until purge; fails S64 acceptance 3 and gives no clear proof point. |
| **Partition per tenant, `DROP PARTITION`** | Every table re-partitioned by tenant; thousands of partitions per table; contradicts G7 shared tables. Delete speed is a budget, not worth that shape change. |
| **Delete by `nava_migrator` or a superuser with triggers off** | Breaks I3 (owner-class role in a recurring operation) and I4 (no audit). |
| **`pg_dump` for the export** | Needs a role that reads all tenants. RLS-scoped export by `nava_offboard` gives the same data for one tenant. |
| **Terminate runs through the relay** (outbox rows of a new kind) | Keeps "only the relay touches Temporal", but the relay must then pass the fence for one row kind, which the fence can't see. A Terminate-only identity on the operator host is narrower. |
| **Let held runs end themselves** (a `tenant_closed` error at the next step) | A run parked on a long timer wakes only when the timer fires; deletion would wait weeks. Also a workflow code change needing versioning. |
| **Immutability wins** (never erase audit content) | Refuses lawful erasure of content inside diffs. ADR-004 already made the chain erasure-safe. |
| **Pseudonymise only** (no diff erase) | Diffs hold free-text personal data that pseudonymising the actor doesn't remove. |
| **Keep the `tenants` row only if the tenant had an address** (A1-2's minimum) | Two kinds of deleted tenants; always keeping it is a few bytes and also stops an old onboarding key reviving the tenant. |

## 5. Bounded contexts touched

- **`nava-onboard`** (operator routes): D3, D5, D6, legal hold route, report read.
- **`cmd/nava-offboard`** (new one-shot job, operator host): D4, D9–D11, D13. Holds `nava_offboard` DB credential, `nava-offboard` Temporal certificate, the onboard Keycloak admin client.
- **Database**: states and trigger, `tenant_fence`, `nava_offboard` role and policies, `tenant_offboarding`, `legal_hold`, commit-check carve-out, `db/tenant-tables.yaml` + CI.
- **`temporal-server/authz`**: the `nava-offboard` identity (policy PR).
- **Not touched:** `nava-core` write pipeline, workflow code, `nava-inbound` (already refuses any state other than `active`, ADR-011-E2 E2-2).

## 6. Invariants

| | Effect | Status |
|---|---|---|
| I1 | `nava_offboard` policies are canonical plus a state clause; no cross-tenant read; tenant B untouched (CI-5). | Held |
| I2 | The tenant id comes from the operator, after operator authentication (ADR-018 D11 extended to the job). | Held, extended precedent |
| I3 | New role, no membership, no ownership, no `BYPASSRLS`; DELETE live only in `deleting`. | Held |
| I4 | Deletion is a writer; it commits with audit in the same transaction, in `platform_audit_log` (D15). | Held by D15; **CTO to confirm the reading (Q2)** |
| I5 | Unchanged. | — |
| I6 | No new start or signal; Terminate by a dedicated identity (D10). | Held; Authorizer amended |
| I7 | Every step re-runnable; terminate and Keycloak deletes treat "not found" as done. | Held |
| I8, I9 | Unchanged; no tenant DDL, no cascade. | — |

**Amendments the ADR will carry:** ADR-016 D3 (transitions); ADR-004 decision 2 (commit-check carve-out), R7 and R9 (fenced tenants only); ADR-004-A3 A3-2 (`export` action); ADR-001 A.2/D22 (Authorizer identity) and A.3 (new role); ADR-018 D7 and D11 (extended); ADR-021 D7 (fence built first, state-keyed).

## 7. Risks and accepted residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R1 | **Backups keep the tenant** until the retention window passes. A restore from an older backup brings it back; the restore runbook must re-run `nava-offboard delete` for every report dated after the backup. Reports are kept outside the database by operations. | Operations (runbook), Solution Architect (design) | A contract requires erasure from backups sooner than the window |
| R2 | No crypto-shredding. | Solution Architect | As R1, or a KMS arrives for another reason |
| R3 | Unsealed tail: writes by exempt jobs in the last hour before `closing` may export as `sealed: false` (verifier flags them). | Technical Lead | Any export with unsealed lines in production |
| R4 | The export file leaves through the operator; its transport and storage are an operator procedure. | Operations | A customer asks for self-service download |
| R5 | A compromised operator host holds a Terminate-only Temporal identity: it can end any tenant's runs (availability, not confidentiality). | Security & Multi-Tenancy Reviewer | Any second use of that host credential |
| R6 | `platform_audit_log` keeps the tenant's email domains and issuer forever (ADR-004-A3 `TenantDetail`). These are company identifiers, not personal data. | Security & Multi-Tenancy Reviewer | A legal opinion that they are personal data |
| R7 | Application logs and metrics may carry tenant ids until their own retention (`docs/architecture/observability-notes.md`). | Operations | Log retention set above 30 days |
| R8 | Delete throughput is unmeasured. It is a budget (how long a delete takes), not a gate; label `Performance pending` if the plan wants a number. | Postgres & Data Modeling Specialist | First tenant over 1M rows |

## 8. Deferred (out of this RFC)

| Item | Why deferred | Owner | Trigger |
|---|---|---|---|
| **Partition management** for `audit_log` (ADR-004 R28, DEFAULT partition only) and any other table | Offboarding deletes by `tenant_id`, which the partition key does not help; nothing here depends on it. | Postgres & Data Modeling Specialist | DEFAULT partition size alert, or before the first production tenant above 10M audit entries |
| **General retention** (per-tenant retention of records and audit age-out) | A product policy question with its own contract terms; not needed to close an account. | Solution Architect (next D23 RFC) | First contract with a retention clause |
| **Temporal-history erasure** inside a live tenant | Payloads carry references only (D22) and closed histories expire in 7 days; offboarding is covered by D10. Needs a spike that confirms no personal data reaches histories (search attributes, failure messages; `workerguard` already scrubs errors). | Technical Architect (spike) | First subject-erasure request, or the spike finds personal data |
| **Subject-erasure request workflow** (find a person's data across records, comments, principals, then apply D12 (b)) | The rule is decided here; the search and API are a separate design. | Solution Architect | First data-subject request, or before the first EU customer |
| **`move` column** of `tenant-tables.yaml` | ADR-021's Moves work owns it. | Whoever plans Moves | Moves planned |
| **External anchoring** of the chain head (ADR-004 R-A1) | Unchanged CTO deferral. | Solution Architect | As R-A1 |
| **G6 items not listed above** | This RFC is part 1 of D23 by the CTO's scope ruling; part 2 picks up the rest of G6. | Solution Architect | S64 accepted |

## 9. Test and acceptance spec

| Test | Catches |
|---|---|
| **CI-1 manifest** | A tenant table missing from `tenant-tables.yaml`, an unknown value, `keep`/`scrub` outside the allow-list, a non-kept `tenants` column that is `NOT NULL` with no default |
| **CI-2 states** | Every transition other than D1's raises `42501`, superuser included; `deleted` is final; `closing` from `active` refused |
| **CI-3 fence** | In `closing` and `deleting`, a transaction of each listed runtime role for tenant A is refused; tenant B is not; a transaction open before `closing` is reported and waited for |
| **CI-4 role** | `nava_offboard` reads 0 rows of a tenant in `active`/`suspended`, deletes 0 rows outside `deleting`, sees nothing of tenant B, can update only the scrub columns, cannot read `platform_audit_log` |
| **CI-5 end to end** | Tenants A and B with rows in every manifest table: after offboarding A, counts for A are 0 except the keep list; a checksum of every table for B is unchanged |
| **CI-6 tombstones** | A's `tenants` row keeps `id` and `address_label`, other columns reset; A's bindings remain retired; tenant C can't bind A's mailbox name or label; deleting A's `tenants` row gives `23503`; replaying A's onboarding key gives 409 |
| **CI-7 resume** | Killing the job after each step and re-running finishes with the same report; re-running a finished delete writes nothing |
| **CI-8 audit** | Every delete transaction has a platform entry with its `txid`; an `nava_offboard` delete without one fails at COMMIT; A's `audit_log` is gone; the platform entries remain |
| **CI-9 export** | `nava audit verify` passes on the audit part; the manifest `sha256` equals the recorded one; the secret scanner finds no secret value; a write attempted during the export is refused (fence) |
| **CI-10 two operators and hold** | Same operator approving: 409 `second_operator_required`; no export or waiver: 409 `export_missing`; export from an older `state_version`: 409; legal hold: 409 `legal_hold` |
| **CI-11 Keycloak** | A's organization, IdP and groups are gone; an invited local user of A only is deleted; a user also in B keeps the account and B's membership |
| **CI-12 Temporal** | A's open runs, including one held by S67 and one parked on a 30-day timer, are terminated; B's are untouched; the `nava-offboard` identity is refused Start, Signal, Query and Reset |

## 10. Unverified assumptions (critique may label these `verify-by-spike`)

- **U1** Temporal 1.29.7 visibility on PostgreSQL supports `WorkflowId STARTS_WITH` in `ListWorkflowExecutions`. Fallback: `workflow_ref` plus outbox start rows only.
- **U2** Our custom `Authorizer` can scope one certificate identity to `TerminateWorkflowExecution` and `ListWorkflowExecutions` only.
- **U3** Archival is off in every environment, so closed histories are really gone after 7 days.
- **U4** Self-referencing `RESTRICT` FKs (e.g. `org_units`, `record_links`) can be deleted in batches children-first, or need one statement per tenant per table.
- **U5** The commit-check carve-out (D15) adds no measurable cost to normal writes (one `current_user` comparison before the existing lookup).

## 11. Open questions

| # | Question | Who answers | Recommendation |
|---|---|---|---|
| Q1 | Should the platform enforce a minimum wait between `closing` and `deleting` (e.g. 30 days)? | **Human** (business/contract) | No platform wait; contracts set it and operators follow it. Undo exists until `deleting`. |
| Q2 | Does D15 (audit in the platform sink, same transaction) satisfy I4, or is it an I4 change needing a superseding ADR? | **CTO** | It satisfies I4: the delete commits with an audit entry in the same transaction. |
| Q3 | What is the backup retention window? | **Operations / human** | I don't have the data. The report prints whatever is configured; the ADR needs a number to state R1. |

## 12. Sketch for the plan (Technical Lead decides)

S64, about five tasks plus "Handbook update": (1) database: states, `tenant_fence`, `nava_offboard`, `tenant_offboarding`, `legal_hold`, commit-check carve-out, `tenant-tables.yaml` + CI-1–CI-4; (2) operator routes and CLI for closing, undo, waiver, delete approval, legal hold, report; (3) `nava-offboard export`; (4) `nava-offboard delete` with Keycloak and verification; (5) the Temporal identity (policy PR, Security review) and CI-12. S64 depends on S67 merged. U1–U4 are small spikes inside the tasks that need them, not separate issues.
