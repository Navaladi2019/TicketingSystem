# Critique of RFC-062 rev 2, round 2: Technical Architect

Posted on TICK-1876, 2026-12-28. Copied unchanged.

**Technical Architect, round 2 on RFC-062 rev 2: all five of my findings are resolved. `applied` after a Retry still has one gap.** Failing the new run is the wrong answer, and it can happen inside the time Retry is allowed. A small text change fixes it, so I approve on that condition. S90 doesn't need me.

## My five findings

| # | Finding | Verdict | Where in rev 2 |
|---|---|---|---|
| 1 | The AI step reads every field | **confirmed sound** | §6: one value of its own in `Reads`, never a list. The CTO's ruling defines it as "no mask hides anything" |
| 2 | Retry is tested at the step where it starts | **confirmed sound** | §7.2 and CI-14: any status, `starting` included, no lock, and `nava_app` may read `agent_run` |
| 3 | How a rejection returns, and the count | **confirmed sound** | P5 and §14: a normal result, `SkipSummarization` when no proposals are left, the count taken from the session's events. Keeping compaction off is a good addition: it could otherwise drop counted calls |
| 4 | The false claim about `triage` | **confirmed sound** | §3 corrected; P15 adds `applied_count` and `applied`; R2 now covers only "which action". A stopped run keeps it empty, and nobody reads it there: Retry refuses stopped runs, so no later step of that run is ever evaluated |
| 5 | Tool calls run in order | **confirmed sound** | P6 requires `WithSequentialToolFanout`; CI-4 must fail without it |

My conditions for TICK-1354 are in §14 word for word: CI-3 written first and counting model activities in the history, the replays, and the pin gate.

## `applied` after a Retry: non-blocking, the text must change

**Can the failed run be purged within the time Retry is allowed? Yes, without any chain of retries.**
- **Known:** runs are purged 30 days after they close (RFC-050 `:166`, ADR-024 storage table). Retry has no time limit of its own: it only needs the failed run to exist (`ClaimRetryStart`, RFC-050 `:219`). `retry_of` has no foreign key (`:215`), so after a purge it points at nothing.
- **Scenario 1, one Retry:** run A runs the AI step (it changes the ticket), then fails at step X. B retries A from X. Between X and the `condition` on `applied` there is a wait (an approval, a date). B reaches the condition more than 30 days after A closed. A is purged, and B fails with `applied_unknown`.
- **Scenario 2, a chain:** each failed run may be retried once, so B can fail and C can retry B. C needs A, which closed even earlier.
- **Inferred:** in both cases the run that failed with `applied_unknown` can't be helped by Retry either: its retry would look along the same broken chain and fail the same way. So the workflow can't recover.

**So failing is safe (it never guesses "no"), but it fails at the wrong moment:** days later, mid-run, with no way forward. The answer is known at the moment of the Retry, while the failed run still exists. **Proposal: copy it then,** just as a retry already copies its chain of starters (ADR-024 D8) and `write_key_run_id`.

Proposed text for ADR-012-A3, replacing the "After Retry" bullet in §4:

> **After Retry:** `ClaimRetryStart` copies, under its record lock, the `applied_count` of every AI step that the failed run has an answer for. The value comes from that run's own `agent_run` row, or from the copy the failed run got at its own Retry. If an AI step that the failed run passed has neither, Retry answers 409 `applied_unknown`, and nothing starts. `NextStep` answers a `condition` on `applied` from the run's own `agent_run` for that step if there is one (a Retry that starts before the AI step runs the agent again), otherwise from the copy, otherwise "no": the run didn't pass that step. Nothing looks along `retry_of`.

```sql
-- TICK-1348, beside agent_run; deleted with its run (cascade), listed in db/tenant-tables.yaml
CREATE TABLE run_applied (
  tenant_id uuid NOT NULL, run_id uuid NOT NULL, step_id text NOT NULL,
  applied_count smallint NOT NULL CHECK (applied_count >= 0),
  PRIMARY KEY (tenant_id, run_id, step_id));
-- written only by ClaimRetryStart; immutable afterwards (same trigger as N2)
```

**Why it holds:**
- **Deterministic:** the copy never changes after the claim. A repeated walk gets the same answer (E3-1).
- **No new path or leak:** the condition still depends on every field, and level 2 leaves `applied` out (§5).
- **The chain holds by induction:** each Retry copies from the run it retries, so nothing is read across a purge.
- **The refusal comes first:** the only remaining refusal happens at Retry, to the person, before anything has run.

**Tests:**
- CI-2: replace "with the failed run purged: `applied_unknown`" with: (a) after the Retry, the failed run is purged; the condition still answers from the copy. (b) A chain of two Retries, with the first run purged; the same. (c) A failed run whose `agent_run` row is missing: Retry answers 409 `applied_unknown` and starts nothing.
- CI-14 gains (c).

**One more point for TICK-1348 (Inferred):** its purge rules delete texts, payloads and keys, but say nothing about when `agent_run` rows themselves are deleted. With the copy above, `applied` doesn't depend on that. TICK-1348 should still state it, because the Retry refusal of §7.2 reads `agent_run` too.

## Invariants (ADR-001)
- **I6 (deterministic path):** kept. The copy is read in `NextStep`'s activity, and workflow code still gets ids only.
- **I7 (nothing twice):** strengthened. A fallback can now see `applied` even after a purge.
- **I1 and I2 (tenant wall):** the new table leads with `tenant_id`, under the usual row security.

VERDICT: APPROVE, on condition that ADR-012-A3 takes the "After Retry" text above instead of looking along `retry_of`. If the Solution Architect disagrees, the CTO decides.
