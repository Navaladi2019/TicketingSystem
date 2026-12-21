---
type: rfc
id: RFC-047
title: "D23 part 1: tenant offboarding (close, final export, hard delete, proof) and erasure vs. the immutable audit trail"
status: FINAL (rev 1, approved by all three reviewers; see ADR-022)
date: 2026-12-18
issue: TICK-38
author: Solution Architect
proposed_adr: ADR-022 (number assumed; highest in repo is ADR-021)
numbering_note: "RFC-047 assumed. Highest RFC number found is RFC-046 (open ADR-019-A3 branch); RFC-044 is used twice in docs/adr."
previous: rev 0 in rev-0/
---

# RFC-047: removing a tenant, and erasing without breaking the audit trail

> **Invariants source.** The project description of *Ticket Management System* is empty, so the invariant check is **incomplete**. Checked against [[ADR-001-platform-blueprint]] I1–I9 (nine, not eight). Touched: I1, I2, I3, I4, I6, I7 (section 6).

> **Rev 1 rests on three pending human answers, each marked `[assumption Ax]` where used:** **A1** the platform enforces no wait between closing and deleting (Q1); **A2** a legal hold set during `deleting` stops the job at its next batch; **A3** backup retention is a named, required parameter, `offboard.backup_retention`, whose value the human supplies (Q3). Each is the CTO's recommendation, put to the human on TICK-38.

## In plain words

- **What changes:** our staff can close a customer's account for good. The customer gets one last copy of all its data, everything is then deleted from the live system, and we hand over a report that says what was deleted and when the last backup copies expire.
- **Why:** today a customer can only be switched off (suspended). Contracts and data-protection law require that a departing customer's data is returned and then really deleted.
- **What you'll see when it's done:** one operator starts closing a suspended customer; a second operator approves the export and, later, the deletion; a job deletes everything and prints a deletion report. A new customer can never receive the old customer's mail, webhooks or portal visitors.
- **Codes used below:** **Tenant** = one customer. **Operator** = our staff. **Fence** = the database check, at the start of each tenant transaction, that refuses work for a tenant being closed ([[ADR-021-customer-pods]] D7). **Filter** = the same rule written into a cross-tenant role's policy, for the relay and purge, which don't run tenant transactions. **Tombstone** = a row kept after deletion only so that a name or address is never handed to someone else. **Audit chain** = the tenant's audit entries linked by hashes ([[ADR-004-audit-log]]). **Platform audit log** = our staff's own audit table, which has no tenant column and so outlives a deleted tenant ([[ADR-004-A3-platform-audit-sink]]). **S64** = the story that builds this (TICK-1481); **S67** = suspension (TICK-1488, [[ADR-016-operator-tenant-management]]).

## 1. Summary

- **Offboarding is a fenced hard delete in place, with two operators at each step that exposes or destroys data.** `suspended → closing → deleting → deleted`. `closing` fences the tenant. A **second operator** must approve the final export, and a second operator must move the tenant to `deleting`, which is irreversible. A resumable one-shot job, `nava-offboard`, then deletes every row, Keycloak object and workflow run, proves zero rows remain, and writes the deletion report into `platform_audit_log`.
- **What is kept:** the `tenants` row (scrubbed to `id`, `state`, `state_version`, `created_at`, `address_label`, `deleted_at`, `legal_hold`), the retired `inbound_binding` and `portal_address` rows, the `tenant_offboarding` record, and the platform audit entries. **Rule:** every namespace an accepted ADR calls "never reassigned" is kept as a tombstone.
- **Erasure beats immutability; legal hold beats erasure.** A person's erasure in a live tenant uses ADR-004 R23 (the chain still verifies) plus pseudonymising `principals`. A whole-tenant delete removes the tenant's audit chain after the tenant has received it; we keep its head hash. A legal hold blocks the delete, and stops a running one at its next batch `[assumption A2]`.
- **I4 is kept by moving the audit, not skipping it** (CTO ruling on Q2): each delete transaction writes one platform audit entry in the same transaction, which the commit check accepts for `nava_offboard` and that tenant only. It amends ADR-004 decision 2. The platform log is not hash-chained, and that is recorded as an accepted risk.
- **`db/tenant-tables.yaml`** comes with two columns only, `export` and `delete`, checked in CI against the catalogue. The `move` column is ADR-021's.
- **What the human must accept:** copies stay in the PostgreSQL and Temporal backups until `offboard.backup_retention` passes `[assumption A3]`; the platform enforces no wait before deletion `[assumption A1]`; the platform log records the delete without tamper evidence.

## 2. Context

- S67 gives `active ⇄ suspended`. [[ADR-016-operator-tenant-management]] says D23 *cannot* rely on running work having ended, so it **must block late writes in the database before deleting**, **require two operators**, **end held workflows**, and **clean up Keycloak**.
- [[ADR-018-abandon-failed-onboarding]] deletes a *never-active* tenant's Keycloak objects (steps 2a–2g, account rule D7) and frees its domains last. We reuse that procedure.
- [[ADR-011-inbound-caller-identity]] D4 and IR11, [[ADR-011-A1-customer-labels-in-addresses]] A1-2, and [[ADR-017-outside-users]] D7 (`portal_address`, never reassigned) define the namespaces that must survive the tenant.
- [[ADR-004-audit-log]]: `audit_log` is append-only, with no DELETE for any role (R9, enforced by grants and policies only). Every write to an audited table needs an audit entry in the same transaction (decision 2). Both commit-check functions are `SECURITY INVOKER`. FKs from audited tables are `NO ACTION`/`RESTRICT` (R29). `audit_log` itself has NO ACTION FKs to `principals` and `entity_definitions`.
- [[ADR-021-customer-pods]] D7 defines the fence, but schedules it with "Moves". Its "Later" step needs this RFC's delete. The relay and purge are **filtered**, not fenced: they read across tenants without a tenant transaction (`outbox_relay_select … USING (true)`, `db/migrations/00002_platform_tables.sql:133`).
- Temporal: payloads carry references only (ADR-001 D22). The namespace keeps closed runs for 7 days (`temporal-server/cmd/server/bootstrap.go:34`). Archival is configured nowhere (verified, U3). The existing `nava-operator` identity already holds `TerminateWorkflowExecution` and `ListWorkflowExecutions`.
- There is no object storage today, and no tenant-wide export except the ADR-004 audit export.

## 3. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1 · states** | `tenants.state` gains `closing`, `deleting` and `deleted`. ADR-016 D3's trigger additionally allows only: `suspended→closing`; `closing→suspended` (undo); `closing→deleting`; `deleting→deleted`, **only when `legal_hold` is false**. Every other transition into or out of them raises `42501`, for every role, superusers included. **Any UPDATE of a row whose `OLD.state = 'deleted'` raises `42501`, for every role.** `tenants_state_check` is replaced `NOT VALID`, then `VALIDATE`d. New `CHECK ((state = 'deleted') = (deleted_at IS NOT NULL))`. A tenant whose ADR-021 `move_phase` is not empty can't enter `closing` (409 `tenant_moving`); only a pod's old copy in phase `moved` may go `moved→closing` (ADR-021 "Later"). | One irreversible point (`deleting`) that only a second operator reaches. A trigger can't be bypassed by permissive policies combining, as policies can (ADR-018 D9). A deleted row can never change again. |
| **D2 · fence and filter** | S64 builds ADR-021 D7's `tenant_fence` now, keyed on `state` (Moves adds `move_phase` later). **Fence:** in `closing`, `deleting` and `deleted`, every tenant transaction of `nava_app`, `nava_worker`, `nava_groupsync`, `nava_inbound`, `nava_portal`, `nava_erasure` and `nava_audit_reader` is refused. **Filter:** the cross-tenant policies of `nava_relay` (`outbox_relay_select`, `outbox_relay_update`) and `nava_purge` (`*_purge`, `*_purge_select`) gain `AND EXISTS (SELECT 1 FROM tenants t WHERE t.id = <table>.tenant_id AND t.state NOT IN ('closing','deleting','deleted'))`, pinned by the catalogue gate. `nava_onboard` passes the fence, but its policies are state-limited (D17). `nava_offboard` passes. After committing `closing`, the job lists transactions still holding the tenant's shared lock in `pg_locks` and waits until they end, reporting them. | ADR-016's "block late writes in the database". Security S1: the relay can't send a pending start after the runs were ended. The exclusion form keeps today's relay behaviour for `provisioning` (onboarding's first `audit.seal` start) and `abandoned`. |
| **D3 · closing** | `PUT /api/v1/operator/tenants/{tenant}/state` `{state:"closing", confirm_domain, reason_code, reference?}` with `If-Match`; reason `customer_request`, `contract_ended`, `nonpayment`, `other`; `reference` as in ADR-016 D4 (an id, `[A-Za-z0-9._/-]{1,64}`, no free text). Only from `suspended`, and only when the tenant has been `suspended` for at least 1 hour (read from its last `state_change` platform entry), so the sealer, exempt during suspension, has sealed the chain. Undo: the same route with `{state:"suspended"}` while `closing`. Writes one platform `state_change` entry (ADR-016 D10). The first closing inserts the `tenant_offboarding` row; **a later re-closing UPDATEs it** and resets `requested_*`, `export_*`, `export_approved_*`, `export_waived_*` and `approved_*` (D7). | Reuses S67's route and retry rules (ADR-016 D4, D8, D9). Postgres N1: undo then re-close would otherwise hit `23505` on the PK. |
| **D4 · final export, two operators** | **Approval:** `POST …/tenants/{tenant}/export-approval` by an operator other than `requested_by` (DB `CHECK (export_approved_by <> requested_by)`), only in `closing`. **`nava_offboard` reads a `closing` tenant only while `export_approved_by` is set for the current closing** (enforced in its SELECT policy, D14, not in the CLI). **Export:** `nava-offboard export <tenant> --out <file>` writes one ZIP, `nava.tenant.export/v1`: `manifest.json` (tenant id, `state_version`, time, per-file `sha256` and row count, audit `{anchor_seq, last_seq, head_hash}`), one JSONL file per `export: rows` table (excluded columns dropped), and `audit.jsonl`, the ADR-004 R20–R22 export of the whole chain, unmasked, with its trailer. Secret values are never exported. **Consistency check:** after writing, the job counts each table again and fails if any count differs from the manifest. On success it records `export_sha256`, `export_at`, `export_by` and writes a platform `export` entry. The operator hands the file to the customer out of band. | Security S3 (CTO ruling): one operator can no longer copy a live customer's data and put it back. The fence and filters make the export final; the re-count catches a writer we missed without holding a database-wide snapshot. |
| **D5 · waiver** | Instead of D4's export, the second operator may record a waiver: `POST …/export-approval` with `{waive: true, reason_code, reference?}`; reason `customer_declined`, `security_incident`, `other`. No free text. Writes `export_waived_by`, `export_waived_reason_code`, `export_waived_reference` and a platform `update` entry. | A customer that declines its copy, or a tenant removed for security reasons. Security N5: no free text that could name a person. |
| **D6 · second operator, then irreversible** | `POST /api/v1/operator/tenants/{tenant}/delete` `{confirm_domain}` with `If-Match` moves `closing→deleting`. Refused with 409 `second_operator_required` if the caller equals `requested_by` (also `CHECK (approved_by <> requested_by)`); 409 `export_missing` if neither export nor waiver is recorded for the current `state_version`; 409 `legal_hold` if `tenants.legal_hold` is true. The platform enforces **no wait** between closing and this call `[assumption A1]`. | ADR-016's two-operator requirement. The export can't be skipped by accident. |
| **D7 · `tenant_offboarding`** | Tenant table, canonical RLS, `PRIMARY KEY (tenant_id)`: `requested_by`, `requested_at`, `reason_code`, `reference`, `export_approved_by`, `export_approved_at`, `state_version_at_export`, `export_sha256`, `export_at`, `export_by`, `export_waived_by`, `export_waived_reason_code`, `export_waived_reference`, `approved_by`, `approved_at`, `report jsonb`. Written by `nava_onboard` (request, approvals, re-close) and `nava_offboard` (export, report). Kept after deletion. Operator ids, codes and counts only. **Listing:** ADR-016's `nava_tenant_list` already reads `tenants.state`, so "offboardings in progress" is the list filtered on `closing`/`deleting`. The detail reads `tenant_offboarding` in that tenant's transaction. No new cross-tenant policy. | The state of a multi-day, multi-person process, surviving the delete. |
| **D8 · what the `tenants` row keeps** | Kept: `id`, `state` (=`deleted`), `state_version`, `created_at`, `address_label`, `deleted_at`, `legal_hold` (false). **Every other column is reset** in the final transaction: `display_name` → NULL, `time_zone` → `'UTC'`, `access_two_person` → default, **`onboarding_request_hash` → NULL** (CTO ruling; it is an unsalted hash of a body with guessable inputs). Replaying the old onboarding request maps to the same tenant id (derived from the operator's Keycloak id) and gets **409 `onboarding_tenant_deleted`** from the state check, which `Begin` already makes before the hash (as ADR-018 D5). `tenant_email_domain` and `tenant_identity_binding` rows are deleted (domains last, as ADR-018 step 3). `inbound_binding` and `portal_address` rows are kept, retired (`retired_at` set, `endpoint_id` NULL); `inbound_endpoint` rows are deleted after their bindings are retired in the same transaction (ADR-011 D4). | A1-2 and IR11 kept; ADR-017 D7 kept (Security S4). Nothing that names the customer stays in the tenant tables. |
| **D9 · the delete job** | `nava-offboard delete <tenant>`: one-shot, resumable, on the operator host, only in `deleting`. Before every batch it reads `legal_hold`; **if set, it stops with exit code `legal_hold`**, leaving the tenant partly deleted, fenced and frozen until the hold is lifted and the job is re-run `[assumption A2]`. Steps, each idempotent (I7):<br>**(1)** delete the tenant's `outbox` rows (so nothing more can be sent);<br>**(2)** end every workflow run (D10);<br>**(3)** Keycloak cleanup: ADR-018 steps 2a–2g with D11's account rule;<br>**(4)** database delete, table by table in **reverse FK order computed from `pg_constraint`** over the `delete: rows` tables (no hard-coded position; `audit_log` comes before `principals` and `entity_definitions`). At most 5,000 rows per transaction, using the table's tenant-leading index. **A table with a self-FK is deleted leaves first:** each batch takes only rows that no remaining row references (`NOT EXISTS` on the child index), bounded by tree depth. Children-first order empties every `ON DELETE CASCADE`/`SET NULL` child before its parent, so no cascade fires. Tables with `external: secrets` delete the referenced secrets through the secrets port before the row;<br>**(5)** scrub and retire (D8);<br>**(6)** free domains;<br>**(7)** final transaction (D13). | One process, one credential, one order. Postgres B1/B2 and Technical Architect N1/U4: the order and batch shape that the spikes showed to work on PostgreSQL 16.10. Security S1: outbox first. |
| **D10 · Temporal** | The job lists open runs with `ListWorkflowExecutions` on `WorkflowId STARTS_WITH 't:<tenant>:'` (rewritten to an escaped `LIKE` by the SQL visibility store, U1), plus every `workflow_ref` row. It calls `TerminateWorkflowExecution` **by workflow id with an empty run id**, so it hits the current run of a continue-as-new chain. Children end with their parent (the SDK default parent-close policy, `TERMINATE`, is used everywhere). **It loops list → terminate until two lists at least 5 s apart both return 0 open runs.** It uses a new mTLS identity, `nava-offboard`, allowed **only** `TerminateWorkflowExecution` and `ListWorkflowExecutions` in namespace `nava`, with `tenantPrefixDenial` applied to Terminate, so it can never end a workflow without a tenant prefix. Changed through a policy PR with Security review and an image rebuild ([[ADR-001-A1-temporal-server-1-29-7-workload-allow-list]]). `checkConfig` refuses any `archival:` block, so closed histories really expire. | I6 forbids starts and signals outside the relay; termination is neither. Held and timer-parked runs end without waiting for them to wake. Technical Architect D10: workflow tasks never touch PostgreSQL, so the fence doesn't stop a continue-as-new; the fixpoint loop does. |
| **D11 · Keycloak accounts** | ADR-018 D7's rule, extended for a tenant that was live. An account whose **only** ties are this tenant's organization, its IdP and its groups is deleted, **including a local account with a credential** (invited users). Ties elsewhere: another organization; **an IdP link to any other IdP**; a group whose path is not exactly `/t/<tenant uuid>` or under `/t/<tenant uuid>/` (never a bare prefix match); a role other than the default; a service account. An account with such a tie loses this tenant's membership and groups, and is kept. ADR-018 D7's re-check runs just before each delete. Counts go to the report, never emails or ids. | Security N4. People who also belong to another customer keep their login. |
| **D12 · erasure vs. audit immutability** | **Rule: erasure wins over immutability; legal hold wins over erasure.** (a) **Whole tenant:** the tenant's audit chain is deleted with its data, *after* the tenant received it (D4) or a second operator waived it (D5). The report keeps the chain's `head_seq` and `head_hash`, so the exported chain can be proven complete and unaltered against our record. (b) **One person in a live tenant:** ADR-004 R23/R24 unchanged (diff and salt erased, the chain verifies, the erasure is itself a chained entry), plus the `principals` row is pseudonymised (name, email and other personal columns cleared, `id` kept). The deferred workflow must also detach or delete the Keycloak account, or group sync writes the name back (Security N6). (c) **Legal hold:** `tenants.legal_hold boolean NOT NULL DEFAULT false`, set and cleared only by `nava_onboard` through an operator route. A platform commit-check trigger `AFTER UPDATE OF legal_hold` enforces its audit entry. Allowed in every state except `deleted` (409 `tenant_deleted`). It blocks `closing→deleting`, stops a running delete at its next batch, and blocks `deleting→deleted`. When subject erasure is built, the hold blocks that too. | Data-protection law requires deleting content. The chain was designed (salted diff hash) to survive erasure. A court or regulator's hold must stop both. |
| **D13 · final transaction and proof of deletion** | In one transaction: **(i)** assert from `pg_policies` that every manifest table has the pinned `nava_offboard` SELECT and DELETE policies (if not, stop and name the table; no loop); **(ii)** count the tenant's rows in every manifest table under RLS, requiring 0 for every `delete: rows` table (if not 0, return to step 4); **(iii)** require visibility to show 0 open runs; **(iv)** write the report, move `deleting→deleted`, set `deleted_at`, and write the platform `delete` entry for the transaction plus the `state_change` entry that the `tenants` commit check needs. **The report** is stored in `tenant_offboarding.report` and as the `detail` of the final `delete` entry, under 65,536 bytes: tenant id, timestamps, the operator ids, reason code, export `sha256` or waiver code, audit `head_seq`/`head_hash`, **counts** of rows deleted and kept per table, Keycloak objects deleted and accounts kept per type, runs terminated, `temporal_history_expires_by` (last terminate + 7 days + 30 minutes of retention jitter), `backups_expire_by` (completion time + `offboard.backup_retention`, covering the PostgreSQL **and** Temporal databases `[assumption A3]`), and the residuals of R6 and R7 by name. No id or email lists. `nava-operator tenant report <id>` prints it; the operator sends it to the customer. | Postgres B4 and Security N1: a missing policy reads as 0 rows, so the proof would be false; the assertion turns that into a stop. Technical Architect U3: the expiry dates are exact. |
| **D14 · the `nava_offboard` role** | New login role, member of nothing, no `BYPASSRLS`, owns nothing, credential only on the operator host. Runs with `app.tenant_id` set to the id the operator typed (ADR-018 D11 extended to this job). On every tenant table, the state clause is **ANDed inside one policy** (never a second permissive policy): canonical tenant predicate AND `EXISTS (…tenants t… t.state …)`. **SELECT:** in `deleting`, or in `closing` when `tenant_offboarding.export_approved_by` is set. **DELETE:** in `deleting` and `NOT t.legal_hold`. **UPDATE:** only the D8 scrub columns and `(retired_at, endpoint_id)` of the tombstone tables. On `audit_log`, SELECT includes `diff` and `diff_salt` under the same SELECT clause, and DELETE under the DELETE clause, **amending ADR-004 R7 and R9 for fenced tenants only**. A new `BEFORE DELETE` trigger on `audit_log` (cloned to every partition, `audit_log_default` included, and pinned by the catalogue gate) raises `42501` unless `current_user = 'nava_offboard'` and the tenant is in `deleting`. **`platform_audit_log`, as spiked:** `GRANT SELECT (txid, subject_type, subject_key)`, policy `FOR SELECT TO nava_offboard USING (txid = pg_current_xact_id())`, and `FOR INSERT TO nava_offboard WITH CHECK (subject_type = 'tenant')`, both pinned in `AllowList()`. Grants come from `db/grants.yaml`. | Technical Architect B1 = Postgres B3: both commit-check functions are `SECURITY INVOKER`, so the writer must be able to read its own entry. Outside its own transaction it sees 0 rows (spike). Security N2: a later mistaken grant can't open audit DELETE. |
| **D15 · audit of the delete itself (I4)** | Every transaction of D9 steps 1 and 4–7 writes **one** platform entry: `action = delete` (or `state_change` in step 7, in addition), `subject_type = tenant`, `subject_key = <tenant id>`, `source = offboarding`, `detail = {tables: {name: rows}}`. The A3-2 CHECKs gain action `export` and source `offboarding`. The carve-out in `audit_commit_check()` sits **on the failure path only** and is keyed on the role **and** the row's tenant:<br>`IF NOT FOUND THEN IF current_user = 'nava_offboard' THEN PERFORM 1 FROM platform_audit_log WHERE txid = v_txid AND subject_type = 'tenant' AND subject_key = v_tenant::text LIMIT 1; IF FOUND THEN RETURN NULL; END IF; END IF; RAISE … END IF;`<br>where `v_tenant` is `OLD.tenant_id`. `SET plan_cache_mode = force_custom_plan` is kept. | CTO ruling on Q2: this satisfies I4 as an amendment to ADR-004 decision 2. A normal write finds its `audit_log` entry and never reaches the new branch (U5). |
| **D16 · `db/tenant-tables.yaml`** | One entry per tenant table: `export: rows \| none`, `export_exclude: [{column, reason}]`, `delete: rows \| keep \| scrub`, `keep_columns` (for `scrub`), `external: [secrets]` (optional), `small: true` (optional, with reason), `reason` (required for `none`, `keep`, `scrub`, `small`). **Rule:** a table holding a namespace that an accepted ADR calls never reassigned is `keep`. The allow-list for `keep`/`scrub` is `tenants`, `inbound_binding`, `portal_address`, `tenant_offboarding`; adding one is a security-review change. **CI-1 checks:** the catalogue's tenant tables equal the manifest's; every non-kept `tenants` column is nullable or has a default; the FK graph minus self-loops is a DAG, and self-FK tables are listed; every `delete: rows` table has a tenant-leading btree, unless `small`; every manifest table has the pinned `nava_offboard` SELECT and DELETE policies; every `nava_onboard` policy carries the live-state clause (D17). `move:` is left to ADR-021's Moves. | One list a new migration can't forget. Security S4 and N1; Postgres N7; Technical Architect N1. |
| **D17 · `nava_onboard` limited to live tenants** | Every `nava_onboard` policy on a tenant table carries `AND EXISTS (…t.state IN ('provisioning','active','suspended'))`, ANDed inside the policy and pinned by the catalogue gate. Exceptions: `tenant_offboarding`, the D1 state transitions, and `legal_hold`. Today this changes `tenant_limits_insert_onboard`, `tenant_limits_update_onboard` and `audit_log_limits_onboard_insert` (`db/migrations/20261127110700_tenant_limits.sql:49-56`). | Security S2: an operator could change a closed tenant's limits after the export, or write to a deleted tenant after the proof. Together with D1's "no update of a deleted row", the operator path can't reach a closed tenant's data. |

### Initial manifest (draft, for the plan to complete)

| Table group | `export` | `delete` |
|---|---|---|
| `records`, `rfv_*`, `record_links`, `record_shares`, `comments`, `entity_definitions`, `entity_definition_versions`, `workflow_definitions`, `workflow_definition_versions`, `number_formats`, `number_format_versions`, `org_units` (self-FK), `org_unit_members`, `groups`, `group_members`, `principals`, `principal_preferences`, `acl_versions`, `access_change_request`, `tenant_theme`, `tenant_limits`, `embedding_client`, `pending_invite` | rows | rows |
| `audit_log`, `audit_chain_head` | via the ADR-004 export | rows (order from `pg_constraint`) |
| `outbox`, `idempotency_keys`, `workflow_ref`, `workflow_cause`, `cascade_start`, `record_write_keys`, `record_counters`, `numbering_epochs`, `record_index_fields`, `entity_record_estimates`, `org_unit_closure`, `schema_backfill*` | none (transport, caches, derived; reason per row) | rows (`outbox` in step 1) |
| `tenant_identity_binding`, `tenant_admin_group`, `tenant_auditor_group` | none | rows |
| `tenant_email_domain` | rows | rows, step 6, `small` |
| `tenants` | rows (kept columns, `display_name`, `time_zone`) | scrub (D8) |
| `inbound_binding`, `portal_address` (not built) | rows | keep (retired) |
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
  ON->>DB: suspended to closing, fence and filters on
  B->>ON: POST export-approval
  A->>J: export
  J->>DB: drain, read all tables, re-count
  J-->>A: ZIP file and sha256 (recorded)
  B->>ON: POST delete (confirm domain)
  ON->>DB: closing to deleting (B is not A, export recorded, no hold)
  A->>J: delete
  J->>DB: delete outbox rows
  J->>T: list and terminate until two empty lists
  J->>KC: ADR-018 cleanup, extended account rule
  J->>DB: batched deletes, each with a platform entry, hold checked per batch
  J->>DB: scrub tenants row, retire tombstones, free domains
  J->>DB: policy check, zero counts, report, deleting to deleted
  J-->>A: deletion report
```

```mermaid
stateDiagram-v2
  active --> suspended: S67
  suspended --> active: S67
  suspended --> closing: operator A
  closing --> suspended: undo
  closing --> deleting: operator B, export or waiver, no legal hold
  deleting --> deleted: job, zero rows, no legal hold
```

## 4. Options considered

| Option | Why it lost |
|---|---|
| **Crypto-shredding** (per-tenant key; delete = destroy key) | Only real gain is backups. Needs every column encrypted, which breaks GIN, filter fields and indexes ([[ADR-006-filterable-tenant-fields]]), plus a KMS: a new vendor and recurring cost. Revisit trigger R2. |
| **Soft delete, purge later** | Data stays readable to every runtime role until purge; fails S64 acceptance 3 and gives no clear proof point. |
| **Partition per tenant, `DROP PARTITION`** | Every table re-partitioned by tenant; thousands of partitions; contradicts G7. Delete speed is a budget. |
| **Delete by `nava_migrator` or a superuser with triggers off** | Breaks I3 and I4. |
| **`pg_dump` for the export** | Needs a role that reads all tenants. |
| **Terminate runs through the relay** | The relay would have to pass its own filter for one row kind, which a policy can't express cleanly. A Terminate-only identity with `tenantPrefixDenial` is narrower than the existing `nava-operator` identity. |
| **Let held runs end themselves** | A run parked on a long timer wakes only when the timer fires; also a workflow code change needing versioning. |
| **Export in one `REPEATABLE READ READ ONLY` snapshot** (Technical Architect N3) | Holds back the database-wide xmin for the length of a large export, delaying vacuum for every tenant; ADR-004 rejected the same for the audit export. The fence, the D2 filters, D17 and the D4 re-count give the same guarantee here. |
| **One-operator export** (rev 0) | Security S3: one insider could copy a live customer and put it back. |
| **Immutability wins** / **pseudonymise only** | Refuses lawful erasure of content / leaves free-text personal data in diffs. |
| **Keep the `tenants` row only if the tenant had an address** | Two kinds of deleted tenants. Always keeping it costs a few bytes and gives `onboarding_tenant_deleted`. |

## 5. Bounded contexts touched

- **`nava-onboard`** (operator routes): closing and undo, export approval or waiver, delete approval, legal hold, report read; D17's limits on its policies.
- **`cmd/nava-offboard`** (new one-shot job, operator host): D4, D9–D11, D13. Holds the `nava_offboard` DB credential, the `nava-offboard` Temporal certificate, and the onboard Keycloak admin client.
- **Database:** states and trigger, `tenant_fence`, relay and purge filters, `nava_offboard` role and policies, `audit_log` DELETE guard, `tenant_offboarding`, `legal_hold`, commit-check carve-out, `db/tenant-tables.yaml` + CI.
- **`temporal-server`:** the `nava-offboard` identity (policy PR); `checkConfig` refuses archival.
- **Not touched:** the `nava-core` write pipeline and workflow code. `nava-inbound` already refuses any state but `active` (ADR-011-E2 E2-2).

## 6. Invariants

| | Effect | Status |
|---|---|---|
| I1 | `nava_offboard` policies are canonical with the state clause ANDed inside; the relay and purge filters only narrow; tenant B is untouched (CI-5). Security round 1: no isolation gap. | Held |
| I2 | The tenant id comes from the operator after operator authentication (ADR-018 D11 extended to the job). | Held, extended precedent |
| I3 | New role, no membership, no ownership, no `BYPASSRLS`; DELETE live only in `deleting` without a hold; own-transaction read of the platform log only. | Held |
| I4 | The delete commits with an audit entry in the same transaction, in `platform_audit_log` (D15). | **Held, CTO ruling:** amends ADR-004 decision 2 |
| I5 | Unchanged. | — |
| I6 | No new start or signal; Terminate by a dedicated identity (D10); the relay can't send for a closed tenant (D2). | Held; Authorizer amended |
| I7 | Every step re-runnable; terminate and Keycloak deletes treat "not found" as done; re-close UPDATEs. | Held |
| I8, I9 | Unchanged. | — |

**Amendments the ADR will carry:** ADR-016 D3 (transitions, deleted-row freeze); ADR-004 decision 2 (D15), R7 and R9 (fenced tenants only); ADR-004-A3 A3-2 (`export`, `offboarding`) and A3-11 (`legal_hold` trigger); ADR-001 A.2/D22 (Authorizer identity) and A.3 (new role, relay and purge filters, two `platform_audit_log` policies); ADR-018 D7 and D11 (extended); ADR-021 D7 (fence built first, state-keyed; relay and purge filtered on `state` as well as `move_phase`); ADR-017 D7 (`portal_address` kept at offboarding).

## 7. Risks and accepted residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R1 | **Backups keep the tenant** (PostgreSQL, and Temporal's `temporal` and `temporal_visibility` databases) until `offboard.backup_retention` passes `[assumption A3]`. A restore from an older backup brings it back; the restore runbook must re-run `nava-offboard delete` for every report dated after the backup. Operations keeps the reports outside the database. | Operations (runbook), Solution Architect (design) | A contract requires erasure from backups sooner than the window |
| R2 | No crypto-shredding. | Solution Architect | As R1, or a KMS arrives for another reason |
| R3 | Unsealed tail: writes by exempt jobs in the last hour before `closing` may export as `sealed: false` (the verifier flags them). | Technical Lead | Any export with unsealed lines in production |
| R4 | The export file leaves through the operator. Encrypting it to a key the customer supplies (age format, no new vendor) is **deferred** (CTO ruling on S3). | Solution Architect | A customer asks for it, or the first export of a regulated customer |
| R5 | A compromised operator host holds a Terminate-only identity able to end any tenant's prefixed runs (availability only). Not a new power: `nava-operator` already has more. | Security & Multi-Tenancy Reviewer | Any second use of that host credential |
| R6 | `platform_audit_log` keeps forever: the tenant's `display_name`, `idp_aliases`, email domains and issuer (`TenantDetail`, `internal/audit/platform/detail.go:39-55`), and the free-text `reason` written by earlier flows. New offboarding entries carry codes and ids only. These are company identifiers, but a person may be named in old free text. | Security & Multi-Tenancy Reviewer | A legal opinion that any of them is personal data |
| R7 | Application logs and metrics may carry tenant ids, and Keycloak's login and admin events keep user ids and IP addresses, until their own retention. | Operations | Log or event retention set above 30 days |
| R8 | Delete throughput is unmeasured: a budget, `Performance pending`, not a gate. About 0.1–0.2 s of commit-check cost per 5,000-row batch (Technical Architect, inferred). | Postgres & Data Modeling Specialist | First tenant over 1M rows |
| R9 | **The delete is audited but not tamper-evident.** `platform_audit_log` has no hash chain, and a D15 entry carries row counts per table, not subject ids, so the owner role could alter them without trace. Recorded as `AR-TICK-38-01` next to R-A3-1 in `docs/security/accepted-risks.md` with the ADR. | Solution Architect | ADR-004 R-A1 (external anchoring) revisited, or a customer disputes a report |
| R10 | Mail arriving for a closing tenant is dropped and counted, like mail for a suspended one (ADR-011-E2 E2-R1). | Solution Architect | As E2-R1 |

## 8. Deferred (out of this RFC)

| Item | Why deferred | Owner | Trigger |
|---|---|---|---|
| **Partition management** for `audit_log` (ADR-004 R28) and other tables | Offboarding deletes by `tenant_id`; nothing here depends on partitions. | Postgres & Data Modeling Specialist | DEFAULT partition size alert, or a production tenant above 10M audit entries |
| **General retention** (per-tenant retention, audit age-out) | A product policy with its own contract terms; not needed to close an account. | Solution Architect (D23 part 2) | First contract with a retention clause |
| **Temporal-history erasure** inside a live tenant | References-only payloads and 7-day expiry; offboarding is covered by D10. Needs a spike confirming no personal data reaches histories. | Technical Architect (spike) | First subject-erasure request, or the spike finds personal data |
| **Subject-erasure request workflow** (D12 (b)) | The rule is decided here; search, API, and detaching the Keycloak account (Security N6) are a separate design. | Solution Architect | First data-subject request, or before the first EU customer |
| **Export encryption to a customer key** | CTO ruling on S3. | Solution Architect | As R4 |
| **`move` column** of `tenant-tables.yaml`; directory tombstones for labels and portal hosts (ADR-021 D2) | ADR-021's Moves own them. | Whoever plans Moves | Moves planned |
| **External anchoring** (ADR-004 R-A1) | Unchanged CTO deferral; would also close R9. | Solution Architect | As R-A1 |
| **Rest of G6** | Part 1 of D23 by the CTO's scope ruling. | Solution Architect | S64 accepted |

## 9. Test and acceptance spec

| Test | Catches |
|---|---|
| **CI-1 manifest** | Everything D16 lists: a missing tenant table, an unknown value, `keep`/`scrub` outside the allow-list, a non-kept `tenants` column that is `NOT NULL` with no default, an FK cycle, an unlisted self-FK, a `delete: rows` table with no tenant-leading index, a missing `nava_offboard` policy, a `nava_onboard` policy without the live-state clause |
| **CI-2 states** | Every transition other than D1's raises `42501`, superuser included; `deleting→deleted` with a hold raises; any UPDATE of a `deleted` row raises; the `deleted_at` CHECK holds |
| **CI-3 fence and filter** | In `closing` and `deleting`, a transaction of each fenced role for A is refused; B is not; a transaction open before `closing` is waited for. The relay and purge see 0 rows of A |
| **CI-4 roles** | `nava_offboard` reads 0 rows of A in `active`/`suspended`, and in `closing` before export approval; deletes 0 rows outside `deleting` or under a hold; sees nothing of B; updates only the scrub columns; reads only its own transaction's platform entries. As `nava_onboard`, INSERT or UPDATE of `tenant_limits` for A in `closing` and `deleted` gives `42501` or 0 rows. The state clause is inside one policy (`pg_policies`) |
| **CI-5 end to end** | A and B with rows in every manifest table, including a 5,000+-unit `org_units` tree: after offboarding A, an independent role (test superuser) counts 0 for A except the keep list; a checksum of every table for B is unchanged |
| **CI-6 tombstones** | A's `tenants` row keeps `id` and `address_label`, other columns reset, `onboarding_request_hash` NULL; replaying A's onboarding gives 409 `onboarding_tenant_deleted`; A's bindings and portal addresses remain retired; tenant C can't take A's mailbox name, label or portal host; deleting A's `tenants` row gives `23503` |
| **CI-7 resume** | Killing the job after each step and re-running finishes with the same report; re-running a finished delete writes nothing; a removed `nava_offboard` policy makes step 7 stop and name the table |
| **CI-8 audit** | Every job transaction has its platform entry; an `nava_offboard` delete whose entry names **another** tenant fails at COMMIT; a DELETE on `audit_log` by any other role, or in another state, raises; A's `audit_log` is gone, the platform entries remain; a normal write's audit path is unchanged |
| **CI-9 export** | Without a second operator's approval, the export reads 0 rows and the CLI refuses; `nava audit verify` passes on the audit part; the manifest `sha256` equals the recorded one; the secret scanner finds no secret value; a write during the export is refused |
| **CI-10 operators and hold** | Same operator approving export or delete: 409 `second_operator_required`; no export or waiver: 409 `export_missing`; stale export: 409; hold: 409 `legal_hold`; hold set mid-delete: the job stops at the next batch, and resumes after it is lifted; hold on a `deleted` tenant: 409 |
| **CI-11 Keycloak** | A's organization, IdP and groups are gone; an invited local user of A only is deleted; a user also in B, or linked to B's IdP, or in a group `/t/<A uuid>x`, keeps the account |
| **CI-12 Temporal** (spike S-TA-2) | A pending outbox start for A in `deleting` is never sent; A's held run, a run on a 30-day timer, a continue-as-new-ing backfill and a coordinator with a child all end, with 0 open runs at `deleted`; B's runs are untouched; the `nava-offboard` identity is refused Start, Signal, Query and Reset, and Terminate on an id without a tenant prefix; the server refuses to start with an archival block |

## 10. Spikes

| Spike | Kind | Pass / fail | When |
|---|---|---|---|
| **U1, U2, U3, U5** | settled | Confirmed sound by the Technical Architect (source and config, round 1) | — |
| **U4** self-FK batches | settled | FAIL for arbitrary batches; leaves-first passes (Technical Architect and Postgres spikes, PostgreSQL 16.10). Adopted in D9 | Spike files archived with the ADR |
| **B1/B3** platform-log grant | settled | Spike-verified by Postgres; adopted in D14 | — |
| **S-TA-1 fence overhead** | **`Design spike`**, needs a CPU slot | create-ticket p95 with `tenant_fence` vs. without, same data and concurrency. Pass: at most 5% (ADR-021's threshold). Fail: D2/ADR-021 D7 come back to the Solution Architect | **Before S64's database task** |
| **S-TA-2 termination fixpoint** | functional, no slot | CI-12 | Inside S64's Temporal task |

## 11. Open questions

| # | Question | Who | Status |
|---|---|---|---|
| Q1 | Should the platform enforce a wait between closing and deleting? | Human | Put to the human by the CTO; rev 1 assumes **no** `[A1]` |
| Q2 | Does D15 satisfy I4? | CTO | **Ruled: yes**, as an amendment to ADR-004 decision 2, on three conditions, all in rev 1 (D14, D15, R9) |
| Q3 | What is the backup retention window? | Human / operations | Put to the human; rev 1 makes it the required parameter `offboard.backup_retention` `[A3]` |
| Q4 | Does a legal hold set mid-delete stop it? | Human | Put to the human; rev 1 assumes **yes, at the next batch** `[A2]` |

## 12. Sketch for the plan (Technical Lead decides)

S64, about five tasks plus "Handbook update", after the `Design spike` S-TA-1: (1) database: states and triggers, `tenant_fence`, relay and purge filters, `nava_offboard`, D17 policy limits, `tenant_offboarding`, `legal_hold`, the audit-log guard, the commit-check carve-out, `tenant-tables.yaml` + CI-1–CI-4; (2) operator routes and CLI: closing, undo, export approval or waiver, delete approval, legal hold, report; (3) `nava-offboard export`; (4) `nava-offboard delete` with Keycloak and the final transaction; (5) the Temporal identity and archival check (policy PR, Security review) and CI-12. S64 depends on S67 merged.

---

## Response — round 1

Every blocking item is **accepted**. None is rejected or deferred.

### Blocking

| Item | Resolution | Where |
|---|---|---|
| **Security S1** relay not fenced | Accepted. Relay and purge are filtered in their policies (exclusion form `state NOT IN ('closing','deleting','deleted')`, so `provisioning` and `abandoned` keep today's behaviour; Security asked for the inclusion form `IN ('active','suspended')`, which would stop onboarding's first `audit.seal` start). D2 now says "filtered, not fenced". Outbox deleted in step 1, before terminating. The final transaction requires 0 open runs. CI-3, CI-12 | D2, D9, D13 |
| **Security S2** `nava_onboard` past the fence | Accepted as written: live-state clause on every `nava_onboard` tenant policy, pinned, with the three exceptions; any UPDATE of a deleted row raises `42501`. CI-2, CI-4 | D1, D17, D16 |
| **Security S3** single-operator export | Accepted (CTO ruling): `export_approved_by` with `CHECK <> requested_by`, enforced in `nava_offboard`'s SELECT policy. Customer-key encryption deferred, owner Solution Architect. CI-9 | D4, D7, D14, R4 |
| **Security S4** `portal_address` | Accepted: kept retired, on the allow-list, plus the general rule. ADR-021 directory tombstones listed under Deferred for Moves | D8, D16, §8 |
| **Technical Architect B1 = Postgres B3** commit check can't read the platform log | Accepted, spike-verified SQL adopted as written | D14 |
| **Postgres B1 = Technical Architect N1** `audit_log` not last | Accepted: order from `pg_constraint`, no hard-coded position; CI-1 asserts a DAG | D9, D16 |
| **Postgres B2 = U4** self-FK batches | Accepted: leaves first with `NOT EXISTS` on the child index, generic over self-FK tables; no new grant. CI-5 uses a 5,000+-unit tree | D9 |
| **Postgres B4 = Security N1** zero-count fails open | Accepted: `pg_policies` assertion in the final transaction (stop, no loop) and in CI-1; CI-5 counts with an independent role | D13, D16 |

### Non-blocking: accepted

| Item | Where |
|---|---|
| Security N2: `BEFORE DELETE` guard on `audit_log` and its partitions | D14, CI-8 |
| Security N3: `NOT legal_hold` in the DELETE clause, refused in `deleted`; mid-delete stop `[A2]` | D1, D9, D12, D14 |
| Security N4: IdP-link tie, exact group paths, re-check before each delete | D11, CI-11 |
| Security N5: residuals listed; waiver reason becomes a code plus id; Keycloak events added | D5, R6, R7 |
| Security N6: deferred workflow must detach the Keycloak account | D12, §8 |
| Security N7 / Technical Architect U2: `tenantPrefixDenial` on Terminate; prefix, not `NavaTenantId` (Technical Architect U1) | D10 |
| Technical Architect D10: empty run id, list–terminate fixpoint, continue-as-new in CI-12 | D10, CI-12 |
| Technical Architect U3: expiry includes 30 min jitter; backups include Temporal's databases; `checkConfig` refuses archival | D10, D13, R1 |
| Technical Architect U5: carve-out on the failure path only | D15 |
| Technical Architect N2 = Postgres N2: report under 64 KB, counts only; source `offboarding` | D13, D15 |
| Technical Architect N4: fence overhead as a `Design spike` before S64's database task | §10, §12 |
| Postgres N1: re-close UPDATEs; listing through `nava_tenant_list` | D3, D7 |
| Postgres N3: one `delete` entry per transaction with `{tables:{…}}`; extra `state_change` in the final one | D13, D15 |
| Postgres N4 (part): commit-check trigger on `legal_hold`; refused in `deleted` | D12 |
| Postgres N5: `onboarding_request_hash` NULL (CTO ruling; Security may object in the re-check); `deleted_at` CHECK; `NOT VALID` then `VALIDATE` | D1, D8 |
| Postgres N6: don't rely on cascades; children first | D9 |
| Postgres N7: tenant-leading index required, `small` exemption | D16 |
| CTO condition 3: `AR-TICK-38-01` | R9 |

### Non-blocking: rejected

| Item | Reason |
|---|---|
| **Technical Architect N3** (export in one `REPEATABLE READ` snapshot) | Holds the database-wide xmin for the whole export of a large tenant and delays vacuum for every tenant; ADR-004 rejected the same for the audit export. After S1 and S2, nothing writes to a `closing` tenant, and the D4 re-count turns any missed writer into a failed export. |
| **Postgres N4** (part: refuse setting a hold in `deleting`) | Conflicts with Security N3 and the CTO's assumption A2: a hold that arrives mid-delete must take effect. With `NOT legal_hold` in the DELETE clause and the per-batch check, the flag does change something in `deleting`. |
| **Postgres N8** (stop probing after the first hit) | An optimisation of an unmeasured budget (R8). Revisit when the `Performance pending` run shows the commit check dominates. |
| **Security S1 inclusion form** (`IN ('active','suspended')`) | Replaced by the exclusion form; see S1 above. Same protection for closed tenants. |

---

## After the re-check (recorded at archiving, 2026-12-18)

All three reviewers approved rev 1 (`critique/*-recheck.md`). The CTO's rulings (`critique/cto-rulings.md`) changed four points, which ADR-022 carries and this text does not repeat:
- the relay and purge filter uses the inclusion form `state IN ('provisioning','active','suspended','abandoned')`;
- `nava_offboard` has column UPDATE on `tenant_offboarding` only for `state_version_at_export`, `export_sha256`, `export_at`, `export_by` and `report`;
- `tenant_offboarding` is frozen for every role once the tenant is `deleted`;
- CI-6 replays the old onboarding key with the same and with a different body; both get 409 `onboarding_tenant_deleted`.

Implementation notes for the plan, not ADR text: generate the leaves-first `NOT EXISTS` predicate from `conkey`/`confkey` (MATCH SIMPLE); CI-1 requires an index on each self-reference's columns; platform-log inserts by `nava_offboard` use no `RETURNING`.
