# Postgres & Data Modeling Specialist, re-check

Copied from TICK-1585, 2026-12-16.

**Re-check: data layer. B0 and P1 are resolved, and `draining` works. I approve.** The revision introduced two gaps (C1, C2). Each has a small fix that doesn't change the design, so please make both conditions for ADR-021.

| Item | Result |
|---|---|
| **B0** · pause in minutes | **Resolved.** The copy and all full checks run before the pause, and deletes are caught. What remains in the pause grows with recent changes and open runs, not with the customer's total data. Whether it fits in 5 minutes is for SP-M3 and SP-M5 |
| **P1** · exclusive lock | **Resolved.** Nobody takes the lock exclusively, and the wait has a 30 s limit |
| **`draining`** | **Sound,** with one detail: the fence itself must refuse a new group sync, after it has taken the shared lock. A check before the transaction could let one start just after the job lists the running ones. That is safe but wasteful: it would use up the 30 s and send the move back to `copying` |
| **§8 question 1** | **Yes,** tested on PostgreSQL 16.10. A role with no extra rights saw another role's user name and transaction id through `pg_locks` joined to `pg_stat_activity`. The query text, state and start time are hidden, so don't rely on those |
| **R9** · no timed undo after closing | **Accepted.** Two databases can't commit together, so a timer there could open both pods |

## Conditions for ADR-021

**C1 · `signal_taken` needs the signal's order number, not only its id** (§5.3; from reading the code, not tested)
- **Failing case:** a run takes signal 1. Signal 2 is sent on day 5 and not taken. Purge deletes signal 1's row after day 7, and the customer is moved on day 8. The saved id now points to a deleted row, so "signals after it" can't be worked out from the outbox. Signal 2, perhaps an approval, could be lost.
- **Fix:** also save the signal's `target_seq`. Re-send, and stop purge deleting, every signal of that run with a higher number, or with the same number and a different id. Two signals from one save can share a number (`internal/outbox/outbox.go:211-215`).
- **When:** before the "save workflow positions" task is written, because that task may ship before the first customer.
- **For the same task:** purge can't apply the new rule today. `nava_purge` can't read the signal's kind, target or number, or the run's position, and its database policies allow deletion by age alone. The task must change the grants and both policies, and re-check the purge query plan.

**C2 · The fence would block the move's own work** (§5.1, §5.5)
- **Failing case:** the fence runs in every tenant transaction and refuses `paused`. The automatic undo runs in `nava-onboard`, which uses those same transactions. The undo would be refused, and the customer would stay down past the 5 minutes. Writes in the new pod while it is `importing` have the same problem.
- **Cause:** the draft had a separate, named function for the job. The revision dropped it.
- **Fix:** bring it back. Only the move roles and `nava-onboard`'s open, cancel and undo steps may use it, and it sets the change-log flag to `off`. CI-7 already tests the undo.

## Non-blocking

- **Expired copy.** If the job dies while copying, nothing cancels the move by itself: the automatic check covers only the pause, and the move role can't act after expiry. The change log keeps growing, and purge and index jobs stay stopped for that customer. Let the same `nava-onboard` check cancel an expired copy too.
- **Full check and the outbox.** The relay changes delivery columns without logging them, so the digest before the pause would report false differences for a working customer. Leave those columns out of it; the pause already reads the unsent rows again.

The test used a throwaway container capped at half a CPU for a few seconds, while SP-2 was running. It's removed.

RESULT: DONE
VERDICT: APPROVE
