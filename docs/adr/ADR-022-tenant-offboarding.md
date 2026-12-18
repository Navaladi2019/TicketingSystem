---
type: adr
id: ADR-022
title: "Removing a tenant: close, final export, hard delete and proof of deletion; erasure wins over audit immutability, legal hold wins over erasure"
status: PROPOSED
date: 2026-12-18
issue: TICK-38
rfc: RFC-047 rev 1 (docs/adr/ADR-022/rfc/RFC-047-tenant-offboarding-and-erasure.md; rev 0 in rfc/rev-0/)
supersedes: none
amends: "ADR-016 D3 (new states; a deleted row never changes); ADR-004 decision 2 (commit check accepts a platform entry for nava_offboard), R7 and R9 (fenced tenants only); ADR-004-A3 A3-2 (action export, source offboarding) and A3-11 (legal_hold trigger); ADR-001 D22 and A.3 (nava-offboard Temporal identity; nava_offboard role; relay and purge state filters; two platform_audit_log policies); ADR-018 D7 and D11 (extended to live tenants and to the job); ADR-021 D7 (fence built first, keyed on state); ADR-017 D7 (portal_address kept at offboarding)"
deciders: "Solution Architect (author); Technical Architect (round 1 REVISE, re-check APPROVE); Security & Multi-Tenancy Reviewer (round 1 CHANGES, re-check APPROVE); Postgres & Data Modeling Specialist (round 1 CHANGES, re-check APPROVE); CTO (rulings on Q2, S3, the relay filter form, offboarding-row grants, freeze, onboarding hash)"
---

# ADR-022: removing a tenant and its data

**Status: PROPOSED, 2026-12-18.** All three reviewers approved RFC-047 rev 1 with no tenant-isolation gap. The CTO's rulings are folded in below. Three points rest on human answers that are still pending, each marked **[A1]**, **[A2]** or **[A3]**.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [[ADR-001-platform-blueprint]] I1–I9. Touched: I1, I2, I3, I4 (CTO ruling: held, by amending ADR-004 decision 2), I6, I7. The others are unchanged.

**What changes:** our staff can close a customer's account for good. The customer gets one last copy of all its data, then everything is deleted from the live system, and the customer gets a report of what was deleted and when the last backup copies expire.
**Why:** today a customer can only be switched off. Contracts and data-protection law require that a departing customer's data is handed back and then really deleted, and we have no way to do either.
**What you'll see when it's done:** one staff member starts closing a switched-off customer; a second approves the copy, and later the deletion. A command deletes everything and prints a report. Afterwards no row of that customer is left, its sign-in setup is gone, other customers are untouched, and nobody else can ever receive its mail, webhooks or portal visitors.
**Codes used below:**
- **Tenant** = one customer. **Operator** = a member of our team. **States:** `active` (live), `suspended` (switched off, [ADR-016](ADR-016-operator-tenant-management.md)), and new `closing`, `deleting`, `deleted`.
- **`nava-onboard`** = the service that serves operators; **`nava_onboard`** its database role. **`nava-offboard`** = the new one-shot command that exports and deletes; **`nava_offboard`** its database role. **Relay** = the process that sends saved workflow starts (rows in `outbox`); **purge** = the process that deletes expired rows. **Keycloak** = our sign-in server. **Temporal** = the workflow engine; a **run** is one workflow execution.
- **Fence** = a check at the start of every tenant transaction that refuses work for a tenant ([ADR-021](ADR-021-customer-pods.md) D7). **Filter** = the same rule written into the policies of the relay and purge, which read across tenants and so never pass the fence. **RLS** = PostgreSQL row-level security; a **policy** is one of its rules.
- **Audit chain** = the tenant's audit entries linked by hashes ([ADR-004](ADR-004-audit-log.md)); **commit check** = the trigger that refuses a write without its audit entry in the same transaction. **Platform audit log** = `platform_audit_log`, our team's audit table with no tenant column, so it outlives a deleted tenant ([ADR-004-A3](ADR-004-A3-platform-audit-sink.md)).
- **Tombstone** = a row kept only so that a name or address is never given to someone else ([ADR-011](ADR-011-inbound-caller-identity.md) IR11, [ADR-011-A1](ADR-011-A1-customer-labels-in-addresses.md) A1-2, [ADR-017](ADR-017-outside-users.md) D7). **Legal hold** = an order to keep data. **I1–I9** = the ground rules in ADR-001. **S64** = the story that builds this (TICK-1481). **AR-…** = rows in the [accepted-risks register](../security/accepted-risks.md). **CI-n** = acceptance tests in the RFC, §9.

## Decision

| # | Decision |
|---|---|
| **D1 · states** | `tenants.state` gains `closing`, `deleting`, `deleted`. ADR-016 D3's trigger also allows only `suspended→closing`, `closing→suspended` (undo), `closing→deleting`, and `deleting→deleted` **when `legal_hold` is false**. Anything else raises `42501` for every role, superusers included. **Any UPDATE of a row whose old state is `deleted` raises `42501`.** `CHECK ((state = 'deleted') = (deleted_at IS NOT NULL))`. `tenants_state_check` is replaced `NOT VALID`, then validated. A tenant with a non-empty ADR-021 `move_phase` can't enter `closing` (409 `tenant_moving`), except an old copy in phase `moved` (ADR-021 "Later"). |
| **D2 · fence and filter** | S64 builds ADR-021 D7's `tenant_fence` now, keyed on `state` (Moves adds `move_phase`). In `closing`, `deleting` and `deleted` it refuses every tenant transaction of `nava_app`, `nava_worker`, `nava_groupsync`, `nava_inbound`, `nava_portal`, `nava_erasure` and `nava_audit_reader`. The relay's (`outbox_relay_select`, `outbox_relay_update`) and purge's (`*_purge`, `*_purge_select`) policies gain `AND EXISTS (… tenants t … t.state IN ('provisioning','active','suspended','abandoned'))`, pinned by the catalogue gate (CTO ruling: the inclusion form fails closed for a future state). After `closing` commits, the job waits for transactions already holding the tenant's fence lock (`pg_locks`) and reports them. |
| **D3 · closing** | `PUT /api/v1/operator/tenants/{tenant}/state` `{state:"closing", confirm_domain, reason_code, reference?}` with `If-Match`. Reasons `customer_request`, `contract_ended`, `nonpayment`, `other`; `reference` as in ADR-016 D4. Only from `suspended`, held for at least 1 hour (so the audit chain is sealed). Undo with `{state:"suspended"}`. One platform `state_change` entry. The first closing inserts `tenant_offboarding`; a re-closing updates it and clears its request, export, approval and waiver columns. |
| **D4 · final export (two operators)** | `POST …/tenants/{tenant}/export-approval` `{}` with `If-Match`, by an operator other than the requester (`CHECK (export_approved_by <> requested_by)`), only in `closing`. `nava_offboard` can read a `closing` tenant only while that approval is set; its policy enforces it. `nava-offboard export <tenant> --out <file>` writes one ZIP, `nava.tenant.export/v1`: `manifest.json` (tenant, `state_version`, time, per-file `sha256` and row count, audit `anchor_seq`, `last_seq`, `head_hash`), one JSONL file per table marked `export: rows`, and `audit.jsonl`, the ADR-004 R20–R22 export of the whole chain, unmasked. No secret value. It then counts each table again and fails on any difference. It records the export on `tenant_offboarding` and writes a platform `export` entry. The operator hands the file over out of band. |
| **D5 · waiver** | The second operator may waive instead: `POST …/export-approval` `{waive:true, reason_code, reference?}`, reasons `customer_declined`, `security_incident`, `other`; no free text; a platform `update` entry. |
| **D6 · delete approval** | `POST …/tenants/{tenant}/delete` `{confirm_domain}` with `If-Match` moves `closing→deleting`. 409 `second_operator_required` if the caller is the requester (`CHECK (approved_by <> requested_by)`); 409 `export_missing` without an export or waiver for the current `state_version`; 409 `legal_hold`. The platform enforces no waiting period **[A1]**. |
| **D7 · `tenant_offboarding`** | Tenant table, canonical RLS, key `tenant_id`: `requested_by/at`, `reason_code`, `reference`, `export_approved_by/at`, `state_version_at_export`, `export_sha256`, `export_at`, `export_by`, `export_waived_by`, `export_waived_reason_code`, `export_waived_reference`, `approved_by/at`, `report jsonb`. `nava_onboard` writes the request and approval columns. **`nava_offboard` has column UPDATE only on `state_version_at_export`, `export_sha256`, `export_at`, `export_by` and `report`** (CTO ruling). **Once the tenant is `deleted`, the row is frozen for every role** (a trigger raises `42501`). It is kept after deletion. Listing in-progress offboardings uses ADR-016's list filtered on state; no new cross-tenant policy. |
| **D8 · tombstones** | The `tenants` row keeps `id`, `state`, `state_version`, `created_at`, `address_label`, `deleted_at`, `legal_hold`; every other column is reset in the final transaction, including `onboarding_request_hash` → NULL. Replaying the old onboarding request, with the same or a different body, gets 409 `onboarding_tenant_deleted` from the state check. `inbound_binding` and `portal_address` rows are kept, retired; `inbound_endpoint` rows are deleted after their bindings are retired in the same transaction. Domains and identity bindings are deleted. **Rule:** every namespace an accepted ADR calls "never reassigned" is kept. |
| **D9 · the delete job** | `nava-offboard delete <tenant>`, resumable, only in `deleting`. Before each batch it reads `legal_hold` and stops if set **[A2]**. Steps: (1) delete the tenant's `outbox` rows; (2) end every run (D10); (3) Keycloak (D11); (4) delete table by table in reverse foreign-key order computed from `pg_constraint`, at most 5,000 rows per transaction; a table that references itself is deleted leaves first; children are emptied before any cascading parent; secrets referenced by `external: secrets` tables are deleted through the secrets port first; (5) scrub and retire (D8); (6) free domains; (7) the final transaction (D13). Each step is safe to repeat. |
| **D10 · Temporal** | List open runs by `WorkflowId STARTS_WITH 't:<tenant>:'` and from `workflow_ref`; terminate each by workflow id with an empty run id; repeat until two lists at least 5 s apart both return none. New mTLS identity `nava-offboard`, allowed only `TerminateWorkflowExecution` (with the tenant-prefix check) and `ListWorkflowExecutions`. The server refuses to start with any archival configuration. Policy PR with Security review, as [ADR-001-A1](ADR-001-A1-temporal-server-1-29-7-workload-allow-list.md). |
| **D11 · Keycloak** | ADR-018 steps 2a–2g. An account is deleted, local accounts with a password included, only if its sole ties are this tenant's organization, IdP and groups. It is kept, with this tenant's membership removed, if it has another organization, a link to any other IdP, a group not exactly `/t/<uuid>` or under `/t/<uuid>/`, a non-default role, or is a service account. ADR-018 D7's re-check runs before each delete. |
| **D12 · erasure vs. immutability** | **Erasure wins over immutability; legal hold wins over erasure.** A whole tenant's audit chain is deleted with its data, after the tenant received it (D4) or a second operator waived it (D5); the report keeps `head_seq` and `head_hash`. One person in a live tenant: ADR-004 R23/R24 unchanged, plus their `principals` row is pseudonymised (the request workflow is deferred). `tenants.legal_hold boolean NOT NULL DEFAULT false`: set or cleared by an operator route, with a platform commit check on the column; refused in `deleted`; blocks the delete approval, a running delete at its next batch **[A2]**, and `deleting→deleted`. |
| **D13 · final transaction and proof** | In one transaction: assert from `pg_policies` that every manifest table has the pinned `nava_offboard` SELECT and DELETE policies (else stop and name it); count the tenant's rows in every manifest table, 0 required for every `delete: rows` table (else back to step 4); require 0 open runs; write the report; `deleting→deleted`; the platform `delete` and `state_change` entries. The report (≤ 64 KB, counts only, no ids or emails) is stored on `tenant_offboarding` and as the final platform entry's detail: operators, reason, export `sha256` or waiver, audit head, rows deleted and kept per table, Keycloak objects, runs ended, `temporal_history_expires_by` (last terminate + 7 days + 30 minutes), `backups_expire_by` (completion + `offboard.backup_retention`, covering the PostgreSQL and Temporal databases **[A3]**). |
| **D14 · `nava_offboard`** | Login role, member of nothing, no `BYPASSRLS`, owns nothing, credential only on the operator host. Tenant id from the operator, as ADR-018 D11. One policy per table and command, with the state clause inside it: SELECT in `deleting`, or in `closing` after export approval; DELETE in `deleting` without a hold; UPDATE only the D8 scrub and tombstone columns and the D7 columns. On `audit_log` SELECT includes `diff` and `diff_salt`, and DELETE is allowed, both only under those clauses; a `BEFORE DELETE` trigger on `audit_log` and every partition refuses any other deleter. On `platform_audit_log`: `SELECT (txid, subject_type, subject_key)` with `USING (txid = pg_current_xact_id())`, and `INSERT WITH CHECK (subject_type = 'tenant')`, both pinned. |
| **D15 · audit of the delete (I4)** | Each job transaction writes one platform entry, `action = delete`, `subject_type = tenant`, `subject_key = <tenant>`, `source = offboarding`, `detail = {tables:{name: rows}}`. `audit_commit_check()`, on its failure path only, accepts for `current_user = 'nava_offboard'` a platform entry with the same transaction id and `subject_key = OLD.tenant_id`. |
| **D16 · `db/tenant-tables.yaml`** | One entry per tenant table: `export: rows \| none`, `export_exclude`, `delete: rows \| keep \| scrub`, `keep_columns`, optional `external: [secrets]` and `small`, and a `reason` where required. `keep`/`scrub` only for `tenants`, `inbound_binding`, `portal_address`, `tenant_offboarding`. CI fails on: a tenant table missing; a non-kept `tenants` column `NOT NULL` without a default; a foreign-key cycle; an unlisted self-reference; a `delete: rows` table without a tenant-leading index (unless `small`); a missing `nava_offboard` policy; a `nava_onboard` policy without D17's clause. `move:` belongs to ADR-021. |
| **D17 · `nava_onboard` on live tenants only** | Every `nava_onboard` policy on a tenant table adds `state IN ('provisioning','active','suspended')` inside the policy, pinned. Exceptions: `tenant_offboarding`, the D1 transitions and `legal_hold`. |

## Context it rests on

- ADR-016 requires D23 to block late writes in the database, use two operators, end held workflows and clean up Keycloak. ADR-018 already cleans Keycloak for a tenant that never went live.
- `audit_log` has no DELETE for any role and both commit-check functions run with the writer's rights (`SECURITY INVOKER`). Foreign keys are `NO ACTION`/`RESTRICT` and not deferrable; `audit_log` references `principals` and `entity_definitions`.
- Spikes (PostgreSQL 16.10): arbitrary batches over a self-reference fail with `23503`; leaves-first and whole-tenant deletes pass. A `nava_offboard` with INSERT but no SELECT on the platform log fails at COMMIT (`42501`); the own-transaction SELECT policy fixes it and shows 0 other rows. Temporal 1.29.7 visibility rewrites `STARTS_WITH` to an escaped `LIKE`; archival is configured nowhere; retention is 7 days plus up to 30 minutes.

## Consequences

- **Build order.** The `Design spike` on fence overhead (create-ticket p95 with and without `tenant_fence`, pass at most 5%) runs **before** S64's database task; a fail returns D2 to the Solution Architect. S64 depends on S67 (TICK-1488) merged.
- **Handbook:** operator pages (suspend, offboard), `database/audit.md`, roles and grants, the Temporal identity list.
- **The restore runbook** must re-run `nava-offboard delete` for every deletion report dated after the restored backup.

## API test scenarios

| Operation | Scenarios |
|---|---|
| `PUT …/state` `closing` / `suspended` | 200 suspended→closing and back; 409 from `active`, under 1 hour suspended, or `tenant_moving`; 428 no `If-Match`; 412 stale; 422 wrong `confirm_domain` writes nothing; a repeat with the target already reached is 200 with no write; tenant token 403 |
| `POST …/export-approval` | 200 by a second operator; 409 `second_operator_required` by the requester; 409 outside `closing`; waiver without `reason_code` 422 writes nothing; repeat writes once |
| `POST …/delete` | 200 closing→deleting; 409 `second_operator_required`, `export_missing`, stale export, `legal_hold`; 412 stale; repeat writes once |
| `PUT …/legal-hold` | 200 set and clear with a platform entry; 409 in `deleted`; 412 stale |
| `GET …/offboarding` | 200 with the report after `deleted`; 404 for an unknown tenant; tenant token 403 |
| Onboarding replay of a deleted tenant | 409 `onboarding_tenant_deleted`, same body and different body; A's row unchanged |
| Cross-tenant | Every route above for tenant A never reads or writes tenant B (CI-5 checksums) |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R1 | Backups (PostgreSQL and Temporal) keep the tenant until `offboard.backup_retention` passes **[A3]**; a restore needs the delete re-run. AR-TICK-38-02 | Operations; Solution Architect | A contract needs backup erasure sooner |
| R3 | Entries written in the last hour before `closing` by exempt jobs may export unsealed (flagged) | Technical Lead | Any production export with unsealed lines |
| R4 | The export leaves through the operator unencrypted; encryption to a customer key is deferred. AR-TICK-38-03 | Solution Architect | A customer asks, or a regulated customer's first export |
| R5 | The host credential can end any tenant's prefixed runs (availability only; `nava-operator` already can). AR-TICK-38-04 | Security & Multi-Tenancy Reviewer | A second use of that credential |
| R6 | The platform audit log keeps the tenant's display name, IdP aliases, email domains, issuer and old free-text reasons. AR-TICK-38-05 | Security & Multi-Tenancy Reviewer | A legal opinion that these are personal data |
| R7 | Logs, metrics and Keycloak events keep tenant and user ids and IP addresses until their own retention. AR-TICK-38-06 | Operations | Retention above 30 days |
| R8 | Delete throughput is unmeasured: a `Performance pending` budget, not a gate | Postgres & Data Modeling Specialist | First tenant over 1M rows |
| R9 | The delete is audited but not tamper-evident: the platform log has no hash chain and records counts. AR-TICK-38-01 | Solution Architect | External anchoring (ADR-004 R-A1), or a disputed report |

**Assumptions pending the human:** **A1** no platform wait before deletion; **A2** a hold set mid-delete stops it at the next batch, leaving the tenant partly deleted and fenced; **A3** backup retention is the required parameter `offboard.backup_retention`, value to be supplied.

**Deferred:** partition management (Postgres Specialist); general retention and the rest of G6 (Solution Architect, D23 part 2); Temporal-history erasure in a live tenant (Technical Architect spike); the subject-erasure request workflow, which must also detach the Keycloak account (Solution Architect); export encryption (Solution Architect); the `move` column and directory tombstones (Moves).

## Rejected options

| Option | Why |
|---|---|
| Crypto-shredding (per-tenant keys) | Only helps backups; breaks indexes and filter fields; needs a KMS, a new vendor |
| Soft delete, purge later | Data stays readable; no clear proof point |
| One partition per tenant | Re-partitions every table; thousands of partitions |
| Delete as the migrator or a superuser with triggers off | Breaks I3 and I4 |
| `pg_dump` export | Needs a role that reads every tenant |
| Terminate through the relay | The relay would have to pass its own filter for one row kind |
| Export in one long snapshot | Holds back vacuum for every tenant; the fence, filters and re-count suffice |
| One-operator export (rev 0) | One insider could copy a live customer and restore it |
| Immutability wins / pseudonymise only | Refuses lawful erasure / leaves personal data in diffs |
| Exclusion-form relay filter (rev 1) | Fails open for a future state (CTO ruling) |

**Dissent:** none. Rejected non-blocking points (single export snapshot; refusing a hold in `deleting`; skipping commit-check probes) are recorded with reasons in the archived RFC.

## Competitive Gate (ADR-008)

**Result:** N/A. A lifecycle and compliance capability for operators: no product axis, limit or tenant-facing configuration changes. Parity: I1–I9 held; I4 by the amendment in D15.
