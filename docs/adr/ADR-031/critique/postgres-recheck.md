# Postgres & Data Modeling Specialist, re-check of rev 1

> Copied from TICK-1790, comment `01a2cda3-5973-75bd-979d-899178681b8f`, 2026-12-31. Attached files are in [`../spikes/`](../spikes/README.md).

**B1, B2 and B3 are settled in the design. One error in `rfc064_rev1.sql` must be corrected before it goes into the repo: staff still can't press Stop this.** I ran rev 1 on our real schema (every migration on `main` at `88dade1e0f5`, PostgreSQL 16.10), with a separate connection for each role.

| Point | Settled? | Evidence |
|---|---|---|
| **B1 · rights** | **Yes, with the correction below** | File, confirm, agree and place work with exactly the rights in section 3. Both logs work with the real commit checks, and neither role can log another subject (G1 to G8) |
| **B2 · the wait** | **Yes** | Keycloak 8 days late: the new administrator is refused until 7 days after `admin_since` (W1, W2). `not_added` is refused while they are a member. If they join after it closes, they still wait out its 7 days (W4, W5) |
| **B3 · two-person rule** | **Yes** | Switched off before filing or during the notice, it still counts as on until the wait ends (T1, T2). Your approval rule also works on the real `access_change_request` table (T3). The Go change isn't built |

## Correct this in the SQL

- **What happens:** **Stop this** fails with `55000: record "ten" is not assigned yet`, and the restore stays open (Q1).
- **Why:** the trigger fills `ten` only for `nava_directory` and `nava_groupsync`, but the expression that `nava_app` runs also mentions it. Your P5 passed because the whole trial shares one session. On your own tables it fails too, once Stop comes from a new connection.
- **Fix, tested:** two plain variables, `ten_state text` and `ten_version bigint`, instead of the record (Q3).
- **CI-R12:** test each role on its own connection, or the test can miss this.

## Same-moment cases you hadn't tested

All hold, with the fix above:
- **Agree or stop, against placing:** the second waits and then sees the first one's result (M1 to M5).
- **`admin_since` or `not_added`, against an approval:** the new administrator is refused (M6, M7).
- **`admin_since` against `not_added`:** only one succeeds, even without the sync lock (M8, M9).

## For the ADR text (non-blocking)

1. **A row can still get stuck.** If the person joined the group but was disabled before `admin_since`, nothing can close the row and no new restore can be filed (W6). The runbook should say: remove them from the group in Keycloak, then `not_added` works.
2. **"A row it can't see is an error" isn't always true.** Without the policy on `group_members`, or on `principals` when the administrators group is empty, the confirmation passes with too short a notice or without asking for agreement. Placing was still refused (R4, R5). CI-R12 should therefore expect "never placed", not "the move fails".
3. **Filing for a suspended tenant is accepted** (Q4), although section 3 says `active`. The confirmation refuses it. Add the check to the insert trigger.
4. **"The candidate has signed in" needs a log entry** (G4), or the commit check refuses the change. Section 5 doesn't list it.
5. **`twoPersonOn` has three callers.** Only the one that publishes access rules (`internal/authz/twoperson.go:90`) should use the new condition. The two in `changerequest.go` (lines 248 and 443) handle the setting itself and need the stored value.
6. **Set `admin_since` in cycles where nothing changed too.** Today's sync returns early then (`internal/groupsync/groupsync.go`, `changes.Unchanged`), so one missed step would never be repeated.

**Not tested:** Keycloak, the Go code and PgBouncer. `support_grant` is still a stand-in table, and `nava_directory` is a role I created for the test.

Scripts and output are attached; case numbers refer to them. To rerun, keep both `.py` files in one folder.

VERDICT: APPROVE, provided the Stop correction is in the SQL that ships with the ADR
RESULT: DONE
