# Critique of RFC-062 rev 0, round 1: Postgres & Data Modeling Specialist

Posted on TICK-1876, 2026-12-28. Copied unchanged.

**Round 1, data layer: the `exit` column, its index and accept against expiry hold up. Two gaps need fixing first:** a repeated insert can ask a person twice, and one kind of closed run has no path.

I tested on PostgreSQL 16.10 in a throwaway container limited to 2 CPUs, with 200,000 suggestions (half in one tenant, 1 % open) and row security on. The tables were simplified, because the real ones don't exist yet. Both scripts are attached.

## Blocking

**B1. Nothing stops the same proposal from being stored twice.**
- **Cause:** ADR-012-E5 (E5-1) creates a suggestion by insert-or-get, but contract C1 in TICK-1348 lists no unique key for that. The new index covers open suggestions only. The RFC's test didn't show this, because its table had `PRIMARY KEY (run_id, call_no)`.
- **Scenario:** the insert commits and its answer is lost. The person accepts, then the activity repeats. I ran the repeat: call 1 then had two rows, one `accepted` and one `pending`. The person is asked again, and the step can't end while that row is open.
- **Fix:** add `UNIQUE (tenant_id, run_id, call_no)` to `ai_suggestion`, and insert with `ON CONFLICT (tenant_id, run_id, call_no) DO NOTHING`. Name those columns: a bare `ON CONFLICT DO NOTHING` also silently drops a second open suggestion, which should fail with `23505`.
- **The same key makes the finish fast.** It reads suggestions in every status, which the open-only index can't serve:

| Finish reads one run's suggestions | Plan | Buffers | Time |
|---|---|---|---|
| RFC's index only | Parallel sequential scan | 10,000 | 28.9 ms |
| With the key | Index scan | 4 | 0.05 ms |

**B2. A `cancelled` agent run whose workflow is still open has no path.**
- **Cause:** §3 treats `cancelled` as "an administrator stopped the run". ADR-024-E1's hourly check also writes `cancelled` when Temporal says the agent was terminated or cancelled, whatever state the parent is in.
- **Scenario:** an operator terminates only the agent in Temporal. The parent is open, reads `exit`, and finds it empty. I found no text that says what it does then. This is from reading the designs, not from a test.
- **Fix, one of two:** the hourly check writes `failed` and `on_error` if the parent is open (this changes a row in ADR-024-E1, so §6 must say so). Or the parent takes `on_error` when it is open and finds a closed run without a path.
- **What would change my mind:** an accepted text that already covers this case.

## Non-blocking

- **N1. Say which locks expiry takes.** §4 gives them for the finish only, and the RFC's `expire` takes none on the run. If expiry updates the suggestion and then locks the run in the same transaction, it deadlocks with an accept: 6 of 6 overlaps. There was still one winner, but the loser got an error; in 3 of the 6 that was the person accepting, who should get a 409. With the run locked first: 0 of 3. **Text to add:** "Accept, reject, expiry and finish all lock the agent's `workflow_ref`, then `agent_run`, check that it is open, and only then touch `ai_suggestion`." The check also stops expiry from writing to a stopped run, which it did in my test.
- **N2. "Written once" isn't enforced.** The table's check and C1's rule on ended statuses both allow `next` to become `on_rejected` on a closed run; I did it. The trigger in TICK-1348 should also refuse any change of `exit` or `closed_at` once the run is closed. Add that to CI-7.
- **N3. Limit what the API may write to a suggestion.** C1 gives `nava_app` no rule here. Proposed: `UPDATE (status, decided_by, decided_at)` only, on rows that are `pending` with `expires_at > now()`, and only to `accepted` or `rejected` with `decided_at = now()`. In my test this refused `timed_out` and a second decision. The Security & Multi-Tenancy Reviewer should check the policy.

## Confirmed

- **The `exit` check** fits the stop: `nava_app` can cancel a run, `exit` stays empty, and it can't set `exit`. A nullable column is right, and it needs no index of its own.
- **`ai_suggestion_one_open`** is needed and starts with the tenant. Finding a run's open suggestion took 6 buffers and 0.05 ms.
- **Accept against expiry** has one winner, also when the accept starts before `expires_at` and commits after it. The accept then counts, because `now()` is the start of its transaction. P10 and E5-1 both say `now()`; the RFC's script used `clock_timestamp()`, so CI-6 should cover this case.
- **"Lock first, read in a new statement"** is right at PostgreSQL's default isolation level, Read Committed. Please name that level in §4: under Repeatable Read the second statement wouldn't see the decision.

**Index cost for 200,000 rows (table 78 MB):** the new key takes 9.7 MB, the open-only index 96 kB. Because `status` is in that index's condition, a decision writes to every index on the table. That happens once per suggestion, so I accept it.

**For TICK-1348 after acceptance:** the column, both indexes, N2 and N3.

VERDICT: CHANGES
RESULT: DONE
