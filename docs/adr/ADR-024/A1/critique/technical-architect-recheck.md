<!-- Archived from TICK-1738 comment 01a2b32e-5756-7951-95e4-da45c6939dca, 2026-12-26T16:28:08Z. Mention links are shown as plain names. -->

**VERDICT: APPROVE.** Technical Architect, re-check of rev 1: F1, rule 2 of "The fence around this step", and the added record lock in section 4. F1 is resolved. Two non-blocking notes for the ADR text follow.

| Item | Verdict | Evidence |
|---|---|---|
| F1: waiting makes no walks (S5, rule 1) | **confirmed sound** | Known: my cases 12 to 16 can't occur, because no walk starts at S until `AppWaitState` says `closed`, `due` or `missing`. Your model gives 12 of 240 wrong without rule 1, which matches what I found |
| Rule 2: a walk that books its own first step | **confirmed sound** | Known: I reran `fence_model.py` with Python 3 and got the attached output exactly: "first step is S" is 3 of 36 wrong without rule 2 and 0 of 36 with it. My trace (Inferred) agrees: the booking walk's late attempt after the leaving walk is refused, because the saved step T isn't S and rule 3 no longer applies to it. Its own retry (same `ScheduledTime`, higher `Attempt`) passes. A late attempt 1 after attempt 2 hits ADR-024's exception |
| F2: every close locks the run first | **confirmed sound** | Section 4 now lists every path that closes an execution, including ADR-026's D12, D13, D13a and D14 closes, and CI-W4 adds the attempt start that finds five used up |
| F3, F4 | **confirmed sound** | The app's write takes the record, then the execution `FOR SHARE`. `NextStep` locks `workflow_ref` first and rolls back if the fenced update changes no row |
| Record `FOR SHARE` before `workflow_ref` in `NextStep` | **confirmed sound** | Known: `internal/workerguard/cause.go:128`, `recordVersionSQL` = `SELECT version FROM records … FOR SHARE`. Today it runs in `SetRecordChangedWait`'s own transaction, before `setWaitSQL` updates `workflow_ref`. Rev 1 keeps that order (record, then run) inside the single transaction, which is the order a ticket save uses. Cost: a save waits for one walk, which takes milliseconds |

**Non-blocking, for ADR-024-A1:**

1. **Say plainly the rule that makes rule 2 complete:** *"A `NextStep` without this step's signal id never leaves a `run_app` step. It books, or it returns `app_wait`."* The model builds this in (the booking walk's `to` is always S), and S5 implies it. It should still be a sentence of its own: if a booking walk's late attempt could see the execution `closed` and leave, rule 2's "saved step is this one" would let it move the run.
2. **Add two cases to CI-W10:** the booking walk scheduled again after a suspension (ADR-024 case 6), and a late attempt of the booking walk from before the suspension (case 10). By my reading the second is accepted when the saved step is still S. That is harmless: the position stays S, nothing is booked again (S4), and `wait_until` keeps the hourly check away. Your model doesn't cover either case, so a test should pin them down.

Neither note needs another round. The lock order is still Inferred until CI-W4 runs, as you said.
