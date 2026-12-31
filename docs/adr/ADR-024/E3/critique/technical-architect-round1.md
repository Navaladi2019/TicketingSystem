# Critique of RFC-061, round 1: Technical Architect

Posted on TICK-1892, 2026-12-28. Copied unchanged.

**VERDICT: APPROVE WITH CHANGES.** D2 holds: I found no live walk whose first save is taken for a repeat. Two changes go into the ADR text: the Retry start rule needs its exact condition (D4), and the directive of a saved `run_app` step must come from the stored execution (§6 item 1). Nothing needs a spike before the ADR.

Read on `TICK-1589/workflow-positions` (`9357b9a9193`), with the RFC's prototype patch and `repeat_test.go.txt`. I ran nothing; all of this comes from reading the code.

## D2: attempts to break it

D2 is true only when `step_id <> COALESCE($from, $walk)`. For a live walk to be mistaken, the row's step would have to differ from where the workflow believes it stands. Every way I found that this could happen:

| # | Case (mine) | Result | Evidence |
|---|---|---|---|
| 1 | Two walks in one run begin at the same step without a loop: both `next` and `on_timeout` point to X | **confirmed sound.** One visit to X, so one walk | `workflow.go:192-203`: a walk begins at `follow(d.X)` and `From = d.Step` |
| 2 | A stored version with a loop gets past publish (an old version, or an import) | **confirmed sound.** The worker refuses it too: `workflowdefs/reader.go:49` loads through `def.Parse`, which runs `cycle()` (`def.go:522`). **This is stronger than the RFC claims:** it isn't only publish that refuses a loop, so R1 can't be reached without a code change | Known |
| 3 | The first walk of a run begins at a condition (`start: check`) and its answer is lost | **confirmed sound.** `low <> COALESCE(NULL, check)` is true, so the repeat is recognised. Only a walk that begins and ends at the same step goes unrecognised, as the RFC says | Known, by arithmetic on the SQL |
| 4 | The first walk after a continue-as-new, where the walk before it began and ended at S (a timer) | **confirmed sound.** `S <> COALESCE(NULL, S)` is false, so it runs as today | `continueAsNew` carries `d.Step` (`workflow.go:337`) |
| 5 | **Retry starts again at the condition (your question)** | **Not taken for a repeat, and that is why D4 is needed.** Retry is a **new run** (ADR-024 D9, A1-9: "starts a new run at the failed step") and gets its own `workflow_ref` row, keyed by its own `outbox_id`. Its first walk sees `step_id IS NULL`, D2 is NULL (false), and the fence's row 1 accepts. The retry decides at `check` again and may pick `high`. A1-9's table looks for an execution at the **failed** step, which is `check`; it finds none and allows the retry. The call at `low` may already be sent. | Known: `failed_step_id = at.step` = where the failed walk began (`workflow.go:152,192`) |
| 6 | A Temporal workflow reset to before a walk completed | **Inferred, harmless.** A reset to the moment the walk was scheduled replays it with the same `$from`, so D2 returns the saved step (the consistent answer). A reset to anything earlier is refused by the fence, as today. Reset is not an operation we support; out of scope | Inferred |
| 7 | A repeat's first look returns `low` (a `wait_signal` on `record_changed`): is its signal id the same one the edit's signal targets? | **confirmed sound.** The id comes from the version (`activities.go:234`, `StepIDs[SignalKey(RecordChangedSignal)]`), not from the record. An edit made after the first save sits buffered and wakes `low` right away. That is what would have happened had the answer arrived | Known (id); Inferred (wake order, see §6 item 4) |
| 8 | Two attempts at once (the first look sees nothing) | **confirmed sound.** The second look runs on the row locked `FOR UPDATE`, before the moved record is reported (patch, `position.go` +19..26) | Known (prototype, 50 pairs) |
| 9 | Late attempts that E2 accepts, and a late attempt of an earlier walk | **confirmed sound.** An earlier walk began elsewhere, so `walk_step_id <> $walk` and the fence refuses it as today | Known (CI-11 runs) |

Also confirmed: **D2 depends on neither clock nor attempt number.** It reads `walk_step_id`, `step_id` and `closed_at` only. So the Temporal server's ScheduledTime and Attempt semantics drop out of this decision.

## D4: **non-blocking, but the ADR must state the exact rule**

- **Known:** the hole is real (case 5 above). A failed run's close writes only `closed_at, outcome, failed_step_id, failure_code` (`workerguard/workflowref.go:44`). So `step_id` still names the step the failed walk saved, and Retry can find it.
- **Known:** with D1, a walk that saved can still fail in only a few ways:
  - all 10 attempts are used up: about 6 minutes of retryable errors, for example a Postgres failover during the first look (`workflow.go:27-31`);
  - `load` or the guard refuses the walk before the first look.
- So the case is rare, but it is a real path when the database fails.
- **The ADR's "start at the saved step" is not testable as written.** Rows don't store `from`, so "a walk that had saved" must be decided from closed-row columns only. Proposed text for D4:

```sql
-- the step a Retry starts at
CASE WHEN walk_step_id = failed_step_id AND step_id IS DISTINCT FROM failed_step_id
     THEN step_id          -- the failed walk had saved: start at what it saved; A1-9 applies to that step's execution
     ELSE failed_step_id   -- as today (no save, a failed ApplyStep, a failed wait)
END
```

- **Why it can't misfire:**
  - A failed `ApplyStep` or a failed wait has `failed_step_id = step_id`, so the CASE takes the ELSE branch.
  - A walk that failed before saving began at `next(step_id)`. The earlier walk would have had to begin there too, which needs a loop; and no stored version can have a loop (case 2).
- **Test:** the Retry test that RFC §7 already lists, in the task that builds A1-9. Add a row where the failed walk did not save, and check that Retry starts at the condition.

## Section 6: before the ADR, or a test in TICK-1843

| # | Item | Verdict | When |
|---|---|---|---|
| 1 | Real booking | **non-blocking, but needs ADR text.** The directive that a repeat returns for a saved `run_app` step must take its signal id and `due_at` from the stored execution, never compute them again. Otherwise every repeat would move the deadline. This adds one more read, for `run_app` repeats only | Text in the ADR; CI-W10 in TICK-1843 |
| 2 | A real Temporal server | **confirmed sound for D2:** D2 uses neither clock nor attempt (above). It relies only on a retried activity getting the same input, which is the SDK's contract | Not needed |
| 3 | D4 and the hole in A1-9 | Settled by reading (above) | ADR text now; test in the A1-9 task |
| 4 | Early wake | Settled by reading (row 7). Case 11 still doesn't deliver a signal | TICK-1843: case 11 with the signal delivered before the repeat; `low` wakes once, on that signal |
| 5 | Move to another copy (ADR-021) | **Inferred sound.** A restart at `step_id` (D2 false) and a restart at `walk_step_id` with no `from` (D2 true, returns `step_id`) both end at the same step | A test in the task that builds the move; not TICK-1843 |
| 6 | The cost | See open question 1 | TICK-1843 |
| 7 | Irregular test runs | **non-blocking.** The 3 s limit in `interp` also fails without the prototype, so it was already there. The "at once" test once ended after 26 s with no message, and nobody knows why | TICK-1843 must have a clean run of `internal/workflow/interp` and `TwoAttemptsAtOnce` in CI before merge. The 26 s end must be explained there; if it was a deadlock, it would be in the lock order of D3 |

## Open question 1: is the first look worth one more read per walk?

**Yes, keep it.**

- **Known:** it reads one `workflow_ref` row by its key, in its own tenant transaction. It comes after `refuseSuspended` and `load` (patch, `activities.go` +164), so a suspended tenant is still held before it.
- **Inferred:**
  - It costs one more statement and one more round of `InTenantTx` per **step**, not per API request. `NextStep` already loads the definition, reads the ticket and runs the save transaction.
  - The only way to drop it is to look only when the walk fails. That adds a path that runs only on failure, for a small saving, which goes against the rule "fewer paths that only run on failure".
- **Unverified:** no budget exists for walk latency, so this can't break one. In TICK-1843, add a statement-count assertion on one `NextStep` (+1 statement and +1 transaction, nothing more). It doesn't need a CPU slot.
- Whether the repeat may answer before the ticket is read when access was lost or the tenant is suspended (A1-10b) is the Security reviewer's question. I don't answer it here.

## Changes for revision 1

1. In D4, add the `CASE` rule above, and say that it is decided from the closed row's columns.
2. In D1, add: for a saved `run_app` step, the directive is built from the stored execution (signal id, `due_at`), never recomputed.
3. In R1 and §3, say that the worker refuses a loop as well (`workflowdefs/reader.go:49` → `def.Parse` → `cycle()`), not only publish.
4. In §7, add to TICK-1843:
   - case 11 with the signal delivered;
   - the statement-count assertion;
   - a clean CI run of `interp` and `TwoAttemptsAtOnce`, with the 26 s end explained.
