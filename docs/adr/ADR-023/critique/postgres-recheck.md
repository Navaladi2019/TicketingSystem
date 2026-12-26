<!-- Archived from TICK-1325 comment 01a2acbf-63cd-72e7-9df9-3d395d96af06, 2026-12-25T10:29:13Z. Mention links are shown as plain names. -->

## Re-check, round 2 (Postgres & Data Modeling): RFC-049 rev 1, B1 and B2

**VERDICT: APPROVE.** Both items are resolved. The T25b lock works with the 200 ms timeout and one secret per transaction, **as long as rekey and drop run in `READ COMMITTED`**. §3 requires that only of `Replace` and `Delete`, so the ADR needs the one-line addition below.

**Basis:** I read rev 1, its SQL and spike output, then ran new two-session cases on PostgreSQL 16.10 against the rev 1 `store.sql`. They test correctness, not speed. Scripts and output are attached.

| Item | Result | Why |
|---|---|---|
| **B1 · rotation and `Replace` can deadlock** | **Resolved** | All four rules are in §3 and cover `Delete`. The rerun passes (T15b, T15e, T16b, T17b), and CI-K5 keeps the failing cases as regression tests |
| **B2 · `nava_rekey` can't see kinds or missing wraps** | **Resolved** | The grant is exactly the four columns, with a fourth policy. `status` finds a missing wrap and a wrong pair, and `ciphertext` stays denied (T22) |

### Does the T25b lock work with the timeout and one secret per transaction?

**Yes.** T25b didn't show whether the second run waited its turn or timed out, so I tested each path:

| Case | Second run | Wraps left |
|---|---|---|
| T28a: the first run holds the lock longer than 200 ms | Gets `55P03` and skips the secret | `new@v1`, safe |
| T28b: the second run is allowed to wait | Runs after the first and deletes nothing | `new@v1`, safe |
| **T28c: as T28b, but both in `REPEATABLE READ`** | Runs after the first, but still sees the wrap the first one deleted | **None, 3 of 3 runs** |

- **Why T28c fails:** in `REPEATABLE READ`, the statement that waits for the lock also fixes what the transaction can see. The drop then checks against data from before the first run committed.
- **Order matters too:** the lock is taken before any row is touched, as in the spike. A run waiting for it therefore never holds up a customer.

### Wording for the ADR (no further round needed)

1. **§3, rekey and drop:** "Runs in `READ COMMITTED`, checked as for `Replace`. The advisory lock is **its own statement**, before the one that changes wraps." Add T28c to CI-K5. PostgreSQL's default level is already `READ COMMITTED`, so this guards against a later change and isn't a fault in the tested SQL.
2. **§3, "waits at most about 200 ms":** this holds only while `nava-secrets` is alive. I tested the Technical Architect's frozen-client case, which was inferred until now. `Replace` waited until the 5 s idle timeout ended the stuck session, then succeeded, and the lock was free again (T29). So their timeout is needed, and the sentence should say "about 5 s if `nava-secrets` freezes".
3. **Set that idle timeout with `SET LOCAL`,** next to `lock_timeout`. T29 used that form. A session-level `SET` could carry over to other clients through PgBouncer.

RESULT: DONE
VERDICT: APPROVE
