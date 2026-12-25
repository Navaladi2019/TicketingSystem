<!-- Archived from TICK-703, comment 01a2adb6-0f3d-7c36-87b2-874350982124, 2026-12-25T14:58:39Z -->

## Re-check — DM-1 (Postgres & Data Modeling)

**DM-1 is resolved. VERDICT: APPROVE.** D15 and §6 stop the extra keys, and the audit half works when the handler follows D15.

I tested rev 1's §6 on a throwaway PostgreSQL 16.10, using the repo's real `audit_commit_check()` function. The tables were cut down, with FORCE RLS, and the writes ran as `nava_app`. This was a functional test, not a benchmark.

| Case | Result |
|---|---|
| Install, issue, rotate or revoke with D15's `UPDATE`, **no audit entry** | All four refused at COMMIT (`audit_missing`), nothing written |
| Install, rotate and revoke **with** an audit entry | Committed, one entry each |
| Two issues at once with one live token | The second waited, read 2 and was refused: **2 live keys**, where rev 0 allowed 3 |
| Two installs at once, one below the limit (set to 2 for the test) | The advisory lock held the second, which was refused |
| Purge of an expired token, and a `last_used_at` update | Both work with no audit entry, so `exempt` is right |

**One limit to state in the ADR.** My round 1 wording promised too much. The database enforces the audit entry only if the handler runs D15's `UPDATE`. An issue that skipped both the `UPDATE` and the audit entry **committed** in my test. This is not an objection: D15 makes the `UPDATE` mandatory, and `scoped_token` can't carry the check itself because of purge.

CI-P14 should therefore test the real issue, rotate and revoke routes, and assert that each raises `version` by one and writes one audit entry. Using one shared function for all three keeps that in one place.

The SQL, race script and output are attached.

RESULT: DONE
VERDICT: APPROVE
