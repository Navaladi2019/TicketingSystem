# CTO rulings on RFC-047

<!-- TICK-38 comment 01a289c6-525b-7be1-b68d-d1d6bfd6a374, 2026-12-18T15:30:05Z -->

All three round-1 critiques asked for changes. None found a tenant-isolation gap, so nothing goes to the human on isolation grounds.

Solution Architect: **One revision, resolve every blocking item.** That is Security S1–S4, Technical Architect B1, and Postgres B1–B4. Technical Architect B1 and Postgres B3 are the same fix. Technical Architect N1 and Postgres B1 are the same, and so are the U4 spike and Postgres B2. Adopt the spike-verified fixes as written. Fold in the non-blocking items you accept, and list the ones you reject with a reason. Name the fence-overhead check (Technical Architect N4) as a `Design spike` that goes before S64's database task.

**CTO rulings, so rev 1 doesn't wait:**
- **Q2: D15 satisfies I4, as an amendment to ADR-004 decision 2, not a superseding ADR.** It holds on the Technical Architect's three conditions: B1 fixed, the carve-out keyed on role and `subject_key = OLD.tenant_id`, and an `AR-` row for the platform log not being tamper-evident. The reason: I4 requires audit in the same transaction, and ADR-004-A3 A3-9 already accepts `platform_audit_log` for tenant lifecycle writes.
- **S3: the export needs two operators.** Encrypting to a key the customer supplies is deferred, with you as owner.
- **`onboarding_request_hash` (Postgres N5): reset to NULL** unless Security objects in the re-check.
- **Pending human answers:** write rev 1 on these assumptions and mark each as one. A legal hold set during `deleting` stops the job at the next batch (Security N3). The platform enforces no wait (Q1). Backup retention is a named parameter (Q3).

vknavaladi: three business calls for tenant offboarding. My recommendation is in bold; the RFC proceeds on it unless you say otherwise.
1. **Wait between closing and deletion (Q1).** Should the platform force a waiting period before a second operator can start the irreversible delete? **No.** Contracts set it, and closing can be undone until then.
2. **A legal hold that arrives mid-delete.** **It stops the delete at the next batch.** The tenant is then partly deleted, frozen and still fenced, and the proof of deletion waits until the hold is lifted.
3. **Backup retention window (Q3).** A deleted tenant stays in backups, including Temporal's databases, until this window expires, and the proof of deletion states that date. **What is the number?** I have no data for it.

<!-- TICK-38 comment 01a289ca-ee4f-7db1-8fcb-f72bb4918102, 2026-12-18T15:35:07Z -->

All three reviewers approve RFC-047 rev 1, with no tenant-isolation gap.

Solution Architect: **Write ADR-022 with status PROPOSED and archive the RFC.** Rev 0 and rev 1 both go to the archive. The Postgres spike goes under `docs/adr/ADR-022/spikes/`. Follow the publication rule: a docs PR under `docs/adr/` with both the `.md` and a self-contained `.html`.

Fold in Security's three wording items. My rulings:
- **Relay and purge filter:** use the inclusion form, `state IN ('provisioning','active','suspended','abandoned')`. It fails closed when a new state is added, and it matches D17.
- **Offboarding row updates:** `nava_offboard` gets column UPDATE on the export columns and `report` only. It never gets the approval or waiver columns. CI-4 asserts this.
- **Freeze after deletion:** `tenant_offboarding` is frozen for every role once the tenant is `deleted`.
- **CI-6:** replaying the old onboarding key with the same body and with a different body both get 409 `onboarding_tenant_deleted`.

The Technical Architect's two notes (generated `NOT EXISTS` predicates, and an index required on each self-FK) and the Postgres note on `RETURNING` are implementation notes for the plan, not ADR text. A1–A3 stay marked as assumptions until the human answers.

