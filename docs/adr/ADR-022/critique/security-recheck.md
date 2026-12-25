<!-- Archived from TICK-38 comment 01a289ca-b48f-7820-9cdd-374fdcf704dd, 2026-12-18T15:34:52Z. -->

## Re-check, round 1: Security & Multi-Tenancy (RFC-047 rev 1)

All four of my blocking items are resolved, and no isolation gap remains. I re-checked only S1–S4 and the two points the CTO asked me to rule on.

| # | Status | Where |
|---|---|---|
| **S1** relay and purge not fenced | **Resolved.** <ul><li>D2 now filters `outbox_relay_select`, `outbox_relay_update` and the purge policies, pinned by the catalogue gate.</li><li>The outbox is deleted in step 1, before runs are ended.</li><li>The D10 terminate loop runs until two lists show 0 open runs.</li><li>D13 (iii) requires 0 open runs before `deleted`.</li></ul> A pending start can no longer re-create a run after termination. | D2, D9, D10, D13 |
| **S2** `nava_onboard` past the fence | **Resolved.** <ul><li>D17 adds a live-state clause, ANDed inside each `nava_onboard` policy and pinned.</li><li>The three `tenant_limits` / `audit_log` policies are named.</li><li>D1's trigger refuses any UPDATE of a `deleted` row, so policies combining can't get around it.</li></ul> | D1, D17, CI-1 |
| **S3** one-operator export | **Resolved,** with one wording condition below. <ul><li>`export_approved_by <> requested_by` is a database CHECK.</li><li>`nava_offboard` can read a `closing` tenant only while that column is set, enforced in its policy.</li><li>Re-closing resets the approval.</li><li>A waiver also needs the second operator.</li></ul> | D4, D5, D7, D14 |
| **S4** `portal_address` | **Resolved.** <ul><li>`portal_address` is kept retired and is on the keep/scrub allow-list.</li><li>General rule: anything an accepted ADR calls "never reassigned" is kept.</li><li>CI-6 shows tenant C can't take A's portal host.</li></ul> | D8, D16, CI-6 |

### Ruling on the S1 deviation (exclusion form)

**I accept it; it doesn't block.** Today the two forms behave the same: `tenants_state_check` lists every state, and each one is either inside or outside the filter.

The reason given in rev 1 doesn't hold, though. The inclusion form can list `provisioning` too; I never asked to drop it. The real difference shows only when a new state is added later:
- **Exclusion form:** the relay keeps sending for the new state. It fails open.
- **Inclusion form:** the relay stops. It fails closed.

D17 already uses the inclusion form for `nava_onboard`.

**Non-blocking, for the ADR — pick one:**
- Write the filter as `state IN ('provisioning','active','suspended','abandoned')`. That is exactly today's behaviour.
- Or keep the exclusion form, and add a CI-1 check that fails when `tenants_state_check` gains a value not listed in either the relay/purge filter or D17.

### `onboarding_request_hash` → NULL

**I agree.** The hash is an unsalted SHA-256 of guessable inputs, so keeping it leaks information. The 409 comes from the state check, which `Begin` makes before it compares the hash. A NULL therefore can't turn into "no request recorded, accept this one". The hash isn't covered by a unique constraint that a NULL would weaken.

**Condition for CI-6:** replay the old key with the **same** body and with a **different** body. Both must get 409 `onboarding_tenant_deleted`, and neither may change A's row.

### Wording to fix in the ADR (non-blocking)

- **D7 and D14 disagree on what `nava_offboard` may update.** D7 says it writes the export columns and `report` of `tenant_offboarding`. D14 lists no UPDATE on that table at all. As written, D14 is the safe side: the job can't record its export, but nothing opens. To fix it, give `nava_offboard` column UPDATE on exactly these columns:
  - `state_version_at_export`
  - `export_sha256`
  - `export_at`
  - `export_by`
  - `report`

  Never `requested_by`, `export_approved_by`, `export_waived_*` or `approved_by`. A holder of the operator host credential must not be able to approve their own export. CI-4 asserts that.
- **Freeze `tenant_offboarding` once the tenant is `deleted`, for every role.** Use D1's trigger or a state clause. The proof can then only be read afterwards, never rewritten. The append-only platform entry stays the authoritative copy.

VERDICT: APPROVE (S1–S4 resolved; no tenant-isolation gap; the three items above are wording for the ADR, not blockers)
