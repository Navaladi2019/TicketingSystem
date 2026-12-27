<!-- Archived from TICK-1738 comment 01a2b274-8550-7427-8d08-c8cfcd3efbe2, 2026-12-26T13:05:10Z. Mention links are shown as plain names. -->

**VERDICT: CHANGES.** Technical Architect, Q1 (section 7, points 1 to 3). The lock order holds if two rules are added. The fence does not hold as drafted: one blocking finding, and the fix is small.

| # | Mechanism | Verdict | Known / Inferred |
|---|---|---|---|
| F1 | Fence when a walk starts and ends at the `run_app` step (S5, §7.1) | **blocking** | Known: ADR-024's `fence()` run on the new cases (below) |
| F2 | Every path that closes a workflow execution follows §4's lock order | **non-blocking**, must be in rev 1 | Known: ADR-026 (PR #1473) "Starting an attempt", steps 1 and 4 |
| F3 | Where the app's D14 write check sits relative to the record lock | **non-blocking**, one sentence | Inferred: the RFC says `FOR SHARE` but not after which lock |
| F4 | One transaction in `NextStep` (§7.3) | **confirmed sound**, with two ordering rules | Known: ADR-024 D6 fence SQL; PostgreSQL row locks |
| F5 | Signal + timer wait, `due_at` from the directive, rows decide | **confirmed sound** | Known: S5 is the ADR-012 D3 / E5-1 pattern. `due_at` is in an activity result, so the timer is deterministic on replay |
| F6 | §4 lock order with stop, the app's close, time-up and the hourly check | **confirmed sound**, once F2 and F3 are added | Known: E1-4 order. I traced each transaction below |

### F1 · blocking: wait walks break the fence's proof

ADR-024's fence is safe because "the saved step never equals the start of an older walk again". With S5, **every wait walk and the walk that leaves all start at S**, so they share `walk_step_id = S`. Rule 3 ("same walk, `(ScheduledTime, Attempt)` not older") then compares two *different* walks by the clock alone. ADR-024 rejected that ("Fence on the clock alone: the clock can go backwards").

The RFC argues "it can only write the same position again". That doesn't hold either. With one transaction (§7.3), a late attempt reads the execution **when it commits**. So a late wait walk that commits after the close sees `closed` and leaves the step itself.

Here is ADR-024's `fence()` (`docs/adr/ADR-024/spikes/solution-architect/adr/rights-and-fence-check.md`, the SQL function), ported line for line and run on the new cases. P→S is the walk that arrives. W2 and W2' are wait walks from S. W3 is the walk that leaves S for T:

```
12 late wait-walk W2 (s=20) after leave-walk W3 (s=30)                 accepted=False want=False ok
13 same, clock went backwards: W3 s=5                                  accepted=True  want=False BROKEN
14 late W2 (s=20) after wait-walk W2' (s=30); W2 now sees closed       accepted=True  want=False BROKEN
15 real W3 (s=40) after late W2 left to T (stored T,S,20)              accepted=True  want=True  ok
16 real W3, clock backwards (s=10), after late W2 left (T,S,20)        accepted=False want=True  BROKEN
17 late arriving walk P->S after W3 (stored T,S,30)                    accepted=False want=False ok
```

What goes wrong:
- **13:** the saved position goes back from T to S while Temporal follows W3.
- **14:** a walk Temporal had given up on leaves S. It writes the log and books the outbox rows for the next step, and if that next step is another `run_app`, its execution too. If the record changed between that late attempt and W3, W3 can take a different edge. The app is then called on a branch the run never took.
- **16:** the real walk is refused as late, again on every retry, until the run fails. A healthy run dies.

**Proposed fix, for S5:**
> A walk never starts at a `run_app` step while its execution can still be open. On a signal or the timer, the interpreter calls a read-only activity, `AppWaitState(run, step)`. It returns `closed`, `due` (the database's `now() >= due_at`) or `wait` with `due_at`, and it writes nothing. Only on `closed` or `due` does the interpreter call `NextStep` from the step, and that walk always leaves it. If it finds the execution open and not yet due, because the clocks disagree, it returns a retryable error and writes nothing. A continue-as-new during the wait carries the step, the signal id and `due_at`, and goes back to `AppWaitState`, never to `NextStep`.

Then each visit to a `run_app` step has exactly **one** walk that starts there. Definitions have no loops, and a retry is a new run. So ADR-024's proof and its eleven cases hold unchanged, and the fence gets no new state. Late `AppWaitState` attempts are harmless. It also drops the "it could still set `walk_scheduled_at` back" caveat.

**Pass criterion for CI-W10:** cases 12 to 16, plus "the timer fires before the database's `due_at`", all give the wanted result. With the rule removed, case 14 or 16 must fail. This is a unit-level test and needs no CPU slot.

### F2 · non-blocking: ADR-026 closes executions with the execution locked first

§4 binds "the app's own closing transaction". But ADR-026 closes executions in other places, and those lock the **execution first**. Its "Starting an attempt" step 1 locks the execution row, and step 4 closes the execution if five attempts are used up. Under S5 that close must book the signal, so it locks `workflow_ref` **after** the execution. A stop at the same time holds `workflow_ref` and waits for the execution, and the two deadlock. The same applies to D12 (48 h), D13a (`engine_lost`) and the close after a refused request (D14, app off).

**Proposed text, for §4:**
> Every transaction that closes a `workflow` execution reads `run_id` without a lock (it never changes), then locks `workflow_ref` `FOR UPDATE`, then the execution `FOR UPDATE`, and checks the state again. This covers the normal end, S7 time-up, S8 stop, the hourly check, and ADR-026's attempt start (D13 step 4), D12, D13a and the refused-request close.

CI-W4 should then also run an attempt start that hits the fifth attempt.

### F3 · non-blocking: where D14's check sits relative to the record lock

S8 relies on "every write holds the execution row `FOR SHARE`". Please state that this lock comes **after** the record lock, as for `ApplyStep` and E1's agents. If a `request` handler's `save` and close are one transaction, the order is record, then `workflow_ref`, then execution. If D14 locked the execution before the record, an app write (execution, then record) would deadlock against that save-and-close (record, then execution).

### F4 · the one transaction in `NextStep`: confirmed sound, with two rules

1. **Lock `workflow_ref` at the start** (`SELECT … FOR UPDATE`, then evaluate the fence), not only in the conditional `UPDATE` at the end. Otherwise S7's "lock the execution, close as `timed_out`" takes the execution before `workflow_ref`, against §4. The cost: a stop waits for one walk, which is milliseconds.
2. **Book the next execution and its outbox row only after the fenced update has changed one row.** On 0 rows, roll back, as the log is today. The unique key prevents a second execution anyway, but a refused walk should leave nothing behind.

The record reads stay unlocked, as today, so one transaction is never worse than two.

### F6 · how I traced the lock order (all hold once F2 and F3 are in)

- **Stop:** `workflow_ref`, then agents, then execution.
- **The app's close:** `workflow_ref`, then execution.
- **`NextStep` with F4.1:** `workflow_ref`, then execution.
- **Hourly check:** one `workflow_ref` row per transaction, then its rows (E1-4).
- **The app's write:** record, then execution `FOR SHARE` (F3). It never takes `workflow_ref`.
- **`ApplyStep`:** record, then `workflow_ref` `FOR SHARE`.
- **Retry:** record, then plain reads of rows that are closed and final.

No transaction takes a lock that sits earlier in the order than one it already holds, so none can wait in a circle. This is Inferred until CI-W4 runs it.

### Spikes

None needed beyond what I ran. F1 was settled by running the fence predicate, not by argument. The fence port is `def fence(saved, walk, ws, wa, n_from, n_walk, s, a): return saved is None or (saved == (n_from or n_walk) and not (walk == n_walk and ws == s and wa > a)) or (walk == n_walk and (ws, wa) <= (s, a))`, with the case tuples shown above. It needs Python 3 and no database, and runs in under a second. Point 4 of §7 is for the Postgres & Data Modeling Specialist.

On the `config.lock` in the shared repository cache: I hit it too, and worked in a separate clone. I didn't touch it.
