<!-- Archived from TICK-38 comment 01a289c6-003c-7d1b-8ed9-d1aabea129d9, 2026-12-18T15:29:44Z. -->

## Critique, round 1: Postgres & Data Modeling (RFC-047 rev 0)

**Evidence.** I ran a spike on PostgreSQL 16.10 (`postgres:16.10`, throwaway container, fsync off). It applied every migration on `main` through the real migrator (`migratedCluster`), then read the catalogue and ran the delete cases. This is a functional check on 1,111 rows, not a timing run. The spike file is attached (`rfc047_u4_spike_test.go`); it can go into `docs/adr/ADR-022/spikes/` in step 4.

### Blocking

**B1 · The delete order in D9 breaks on FKs that exist today.** D9 says to delete `audit_log` and `audit_chain_head` last. But `audit_log` has two FKs that point into tenant tables:
- `audit_log_actor_principal_fkey` → `principals`
- `audit_log_entity_definition_fkey` → `entity_definitions`

Both are NO ACTION and not deferrable. So deleting `principals` or `entity_definitions` while any audit entry still points at them raises `23503`, and CI-5 fails on the first tenant that has data. The order computed from `pg_constraint` over the 46 tenant tables has no cycles, and it puts `audit_log` early (third), before `principals` and `entity_definitions`.
**Fix:** drop "last". Use the order computed from `pg_constraint`. The fence and the irreversible `deleting` state already make it harmless that the chain goes before the data.

**B2 · U4, settled by the spike: arbitrary batches fail on the `org_units` self-FK.** `org_units_parent_fkey` is NO ACTION and not deferrable, so it is checked at the end of each statement.

| Case (1,111 units: root, fan-out 10, depth 4) | Result |
|---|---|
| Arbitrary batch, `ORDER BY id LIMIT 200` | `23503 org_units_parent_fkey` |
| Leaves first (`NOT EXISTS` child, uses index `org_units_parent`), `LIMIT 200` | ok, 10 statements |
| One statement for the whole tenant | ok |
| `parent_id = NULL` first, then arbitrary batches | ok, but needs an UPDATE grant that D14 doesn't give |

A tenant with more than 5,000 units fails D9 step 3. "Return to step 3" then repeats the same failure forever. `org_units` is the only self-FK today. `record_links` is a child of `records`, not a self-reference.
**Fix:** for any table with a self-FK, found from `pg_constraint`, the job deletes leaves first in batches. That is generic, needs no new grant, and is bounded by tree depth.

**B3 · D14 and D15 contradict each other: every `nava_offboard` transaction fails at COMMIT.** `platform_audit_commit_check()` and `audit_commit_check()` are `SECURITY INVOKER`. Their probe runs with the writer's own SELECT rights. D14 gives `nava_offboard` "INSERT on `platform_audit_log` only (no SELECT)". The spike ran with exactly that grant: inserting the platform entry and deleting a `tenant_email_domain` row (which already has a DELETE platform check) fails with **`42501 permission denied for table platform_audit_log`**.
**Fix (spike-verified):** `GRANT SELECT` plus policy `FOR SELECT TO nava_offboard USING (txid = pg_current_xact_id())`. The commit then succeeds. Outside its own transaction the role sees **0** platform rows (the superuser saw 1). The probe is index-backed: `platform_audit_log_commit_key (txid, subject_type, subject_key, action)` leads with `txid`. This is a new policy on an allow-listed table, so it goes to Security.

**B4 · The zero-row check fails open.** Every tenant table is `FORCE ROW LEVEL SECURITY`. Take a table where `nava_offboard` has the GRANT but no policy. This is the drift `grants.yaml` against SQL policies allows: grants are generated, policies are hand-written. On that table the DELETE removes 0 rows, the count returns 0, and the report says the data was deleted while it is still there. A missing GRANT fails closed (42501). A missing policy does not.
**Fix:** in the final transaction, before counting, assert from `pg_policies` that each counted table has `nava_offboard` SELECT and DELETE policies. CI-1 asserts the same thing statically. If either check fails, the job stops and names the table. It does not loop.

### Non-blocking

- **N1 · `tenant_offboarding` PK `(tenant_id)` against undo.** A sequence of `closing → suspended → closing` inserts a second time and gets `23505`, and no role has DELETE. State that re-closing UPDATEs the row and resets `requested_*`, `export_*`, `export_waived_reason` and `approved_*`. Keep `state_version_at_export`: D6's check already rejects a stale export. Also, with canonical RLS the operator list API can only read one tenant per transaction. A cross-tenant "offboardings in progress" list needs an allow-listed policy or a loop over tenants. The plan should say which.
- **N2 · The report must fit in 65,536 bytes.** `platform_audit_log_detail_size_check` caps `detail`, and D13 stores the report there. Use counts per table and per Keycloak object type, never id lists.
- **N3 · Shape of the D15 entry.** `UNIQUE (txid, subject_type, subject_key, action)` allows one `delete` entry per transaction. Steps 4–5 touch several tables, so use `detail = {tables: {name: rows}}`. The final transaction also needs a `state_change` entry, because `tenants_platform_audit_commit_check_state` fires on `deleting→deleted`.
- **N4 · `legal_hold` on `tenants`: confirmed as the right place.** It sits on the same row that `closing→deleting` updates. The row lock therefore serialises "set hold" against "approve delete", and no extra lock protocol is needed. Who set it and why goes in the platform entry, so no extra columns. Two additions:
  - attach a platform commit-check trigger `AFTER UPDATE OF legal_hold`, so the audit is enforced and not just a convention;
  - have the hold route refuse with 409 in `deleting` and `deleted`, instead of setting a flag that changes nothing.
- **N5 · The reset `tenants` row.** Columns on `main` today: `id`, `state`, `onboarding_request_hash`, `created_at`, `time_zone` (NOT NULL DEFAULT), `display_name`, `access_two_person` (NOT NULL DEFAULT true). `state_version` and `address_label` don't exist yet; they come with S67 and ADR-011. D8 covers all of these, and the nullability gate in CI-1 is the right guard.
  - `onboarding_request_hash` is an unsalted SHA-256 of the onboarding request body (`idempotency.RequestHash`), which includes the display name and domain. Those are guessable inputs. `state = 'deleted'` alone can produce ADR-018 D1's 409, so I recommend resetting it to NULL. Security to confirm.
  - Add `CHECK ((state = 'deleted') = (deleted_at IS NOT NULL))`.
  - Replace `tenants_state_check` with `NOT VALID` followed by `VALIDATE`.
- **N6 · Cascade FKs.** There are 8 `ON DELETE CASCADE` edges: `group_members`, `org_unit_members`, `principal_preferences`, `tenant_admin_group`, `tenant_auditor_group` and `schema_backfill_*`. Children-first order empties them before the cascade would fire, so keep it that way and don't rely on the cascades. Cascaded deletes run as the table owner, past `nava_offboard`'s RLS, and would not appear in D15's per-table counts.
- **N7 · Indexes for batching.** 45 of the 46 tenant tables have a tenant-leading index. `tenant_email_domain` (PK `domain INCLUDE tenant_id`) does not, but it is a few rows. CI-1 should require a tenant-leading btree on every `delete: rows` table. Without one, each 5,000-row batch seq-scans the table, so N batches cost N full scans.
- **N8 · Cost of the commit check (feeds R8, which I own).** Each deleted row in an audited table queues one deferred event and runs one index probe at COMMIT: 5,000 per batch. Optional: since D15's subject is the tenant, the carve-out could stop probing after its first hit in a transaction. Write amplification of the delete itself is WAL plus index maintenance only; no new index is proposed. Delete throughput stays `Performance pending` and needs a CPU slot. It is not a gate.

### Confirmed
- The FK graph over the 46 tenant tables has no cycles, so reverse-topological order always exists. `audit_chain_head` references only `tenants`.
- `audit_log` has no DELETE trigger, only INSERT and UPDATE guards. R9 is enforced by grants and policy, so D14's state-gated DELETE policy amends exactly that, nothing hidden.
- `tenant_offboarding`'s columns are enough for the two-operator check, the export-currency check (`state_version_at_export`) and the report. Keeping it with `delete: keep` is correct.

VERDICT: CHANGES (B1–B4: each fix is a spec change of a line or two; B2 and B3 already have spike-verified fixes)
