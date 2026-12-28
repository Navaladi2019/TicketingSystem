---
type: rfc
id: RFC-060
title: "The position fence accepts some late attempts: record the exception, and correct one rule for app steps"
status: DRAFT
revision: 0
date: 2026-12-28
issue: TICK-1891
becomes: ADR-024-E2 (one erratum, also correcting ADR-021-E1 and ADR-024-A1)
---

# RFC-060: late attempts that the fence accepts

> **Invariants source.** The project description is empty, so the check against its invariants is **incomplete**. Checked against ADR-001 I1 to I9: I7 (nothing happens twice) is touched. D1 keeps it. D3 repairs a rule that isn't built yet. Q1 names a gap that is still open.
>
> **Number.** RFC-057 to RFC-059 turn up in other open design issues, so I assumed 060.

**What changes:** three accepted texts are corrected. Two say that a delayed save of a workflow's position is always refused; some are accepted, and change nothing that matters. The third, about steps that call an app, would have refused a healthy workflow.
**Why:** the texts must match what the code does, because later work relies on them.
**What you'll see when it's done:** nothing on screen.
**Codes used below:**
- **Position** = the step a run is on, saved in `workflow_ref`. **Walk** = one `NextStep` call. It has a **start step** (`walk_step_id`), the step it saves, and, unless it is the first after a start or a continue-as-new, the step it came from (`from_step_id`). **Late attempt** = a try that Temporal, our workflow engine, gave up on, but whose save still arrives. **Fence** = the rule that refuses it. **Row 1, 2, 3** = the lines of D6's "Accept if" table: nothing saved; the saved step is the one this walk starts from; a repeat of the same walk that isn't older.
- **Continue-as-new** = a long run starting again under the same id. **Suspension** = a customer's work is paused, and the refused walk is scheduled again afterwards with a new time.
- **`run_app`** = the planned step that calls an app and waits. **Booking walk** = the walk that saves this step and books the call. **Leaving walk** = the one that goes on after the app has ended. **CI-11**, **CI-W10** = the tests of the fence and of its rule for `run_app`.

## 1. Recommendation

| # | Decision | Why |
|---|---|---|
| **D1** | **Keep D6's rule as written.** TICK-1589's `WHERE` doesn't change | An accepted late attempt moved the step in 0 of 2,316 simulated orders, except in the case of D4 |
| **D2** | **Record the exception by its cause, not as "two cases".** There is a third case, and it does have a `from_step_id` | The issue's wording would be wrong again |
| **D3** | **The exception also holds for `run_app` (check 2), but one condition of ADR-024-A1 must change:** a booking walk is also accepted if the saved step is the one it **came from** | No reading of today's text works for a `run_app` step reached from another step |
| **D4** | **Accept one harmful case as a residual:** the clock is set back by more than a suspension lasted | It was there before this question. Closing it needs a new design. The Technical Architect should confirm that it is rare enough |

## 2. When a late attempt is accepted

Apart from the residual R1 (section 7), it can pass after a newer save only if **its walk starts at the step that is saved now, and ends there too**. Such a walk passes no condition, so it can't choose another step.

| Case | Late attempt | Found by |
|---|---|---|
| 1. First walk S to S, scheduled again after a suspension, saved | accepted by row 2 | TICK-1589 |
| 2. Walk S to S saved, then a continue-as-new at S saved | accepted by row 2 | TICK-1589 |
| **3. Walk from P to S saved, then a continue-as-new at S whose clock was set back** | **accepted by row 3, although it has a `from_step_id`** | this RFC |

**What it changes:** only `walk_scheduled_at` and `walk_attempt`. The stored time usually goes back; if the clock was set back in between, it goes forward.

## 3. Proposed wording

### ADR-024 D6, "The fence": new bullet after "One exception to the second row"

> - **Some late attempts are accepted, and that is harmless.** A late attempt can pass after a newer save if its walk started at the step that is saved now and also ended there. This happens after a continue-as-new, or when a first walk was scheduled again after a suspension. Such a walk passes no condition and has the same inputs as the save before it. So step, cause, awaited signal, version, wait end and `signal_taken_seq` stay as they are; only `walk_scheduled_at` and `walk_attempt` change. The run's next walk is still accepted, because row 2 goes by the step. **So nothing may treat these two columns as proof of the newest attempt.** One rare case does harm: a clock set back by more than a suspension lasted (residual R1 of ADR-024-E2).

And the bullet "Why it holds" becomes:

> - **Why it holds:** definitions have no loops, so once the run has left a step, the saved step never equals the start of an older walk again. While the run is still at the step, the bullet above applies. Times are compared only between walks that start at the same step.

CI-11's "every late attempt refused" becomes "every late attempt refused, except the three cases of ADR-024-E2, which change only `walk_scheduled_at` and `walk_attempt`".

### ADR-021-E1

> **E1-1, added at the end:** A late attempt whose walk started and ended at the saved step can still be accepted. It changes only `walk_scheduled_at` and `walk_attempt` (ADR-024-E2).

> **"Why the step decides and not the clock", third sentence:** Workflow definitions have no loops, so an old walk never starts from the step that is saved now, **unless the run is still at that step. Then the old walk can only save the same position again.**

> **"What you'll see", last sentence:** Tests hold one save back, let the next ones pass, and show that the old one **doesn't move the position**.

### ADR-024-A1, "A walk that books its own first step"

> - **A booking walk that starts at the `run_app` step** is accepted only if there is no saved position, or the saved step is **the one it came from (`from_step_id`)**, or it is this step. D6's third row doesn't apply to it. D6's exception does: an equal scheduled time with a lower attempt is refused. This holds however the run got here: as its first step, by a retry, or from another step. A walk that starts at a condition and ends at the `run_app` step keeps D6's rules.

```sql
-- booking walk: starts at a run_app step, without that step's signal id
closed_at IS NULL AND (step_id IS NULL OR (
      step_id IN (COALESCE($from, $walk), $walk)
      AND NOT (walk_step_id = $walk AND walk_scheduled_at = $s AND walk_attempt > $a)))
```

## 4. Check 2: does the exception hold for `run_app`?

**Yes for the exception.** A late booking attempt that arrives while the run is still at the step is accepted, and the position stays. By A1-4 nothing is booked again, because only a transaction that **moves** the position to the step may book. So CI-W10's added case stands.

**But A1's rule is wrong for a step reached from another step.** RFC-056's model (mine) let the walk from P start at P. In the code it starts at S, with `from_step_id = P`, so booking and leaving walks both start at S there too. I ran each reading over every order of the clocks:

| Reading of A1, `run_app` reached from P | Result in 240 orders |
|---|---|
| Only D6 applies, because it isn't the first step (what RFC-056 meant) | A late booking attempt moves the position back from T to S in **12**, and the next real walk is refused |
| A1's sentence as written | **The first booking walk is refused in all 240:** the saved step is P |
| D6's rows 1 and 2 only | None of the 240 fails, but **a repeat after a lost answer is refused**, so the run fails |
| **Proposed** | None fails, and the repeat passes |

Nothing of A1 is built, so this costs text and test cases. **CI-W10 gains:** `run_app` reached from a timer: first booking; repeat after a lost answer; late attempt after the leaving walk with the clock set back.

## 5. What I tested

| Claim | How | Result |
|---|---|---|
| Only the two walk columns change | The whole position write of TICK-1589 as SQL, on PostgreSQL 16.10; the row compared before and after, in cases 1 to 3 (`full_row.sql`, `.out`) | Holds. The next real walk is accepted each time |
| A continue-as-new has the same inputs | A test against the real interpreter on the S36 story branch (f3fc7346c5), also with the cause changed by a signal, and two continue-as-new in a row (`rfc060_test.go`, `interpreter.out`) | Holds: same version, record and cause, and it starts at the saved step |
| No accepted late attempt moves the step | A model with every order of the clocks and one late attempt at every later point (`model.py`, `model.out`) | 276 of 2,316 accepted, 0 moved, no real walk refused |
| The rule for `run_app` | The same model | Section 4 |

## 6. Not verified: for the critique

1. **The product's own save.** `SavePosition` still has the old statement. My SQL is a copy of TICK-1589's text. CI-11 has to prove it with a real late commit.
2. **`StepRef.From` and `Taken`** aren't sent yet, so the interpreter test couldn't cover them. TICK-1589 says a continue-as-new sends no `From`.
3. **A walk scheduled again after a suspension has the same input.** Only read (`executeStep` in `hold.go` passes the same `ref`).
4. **The step log gets no second entry.** From RFC-050's table; no code exists.
5. **Check 1, my reading only.** Nothing built reads the two columns. The planned hourly check does, for steps without a wait end. An older time makes it ask Temporal about a live run, which answers "running", and nothing happens. One more place to look: "the run's next position write clears `needs_attention_at`". A late save would clear it too, until a later check sets it again.
6. **A third attempt after the late one:** the argument of section 2 covers it, but the model holds only one late attempt.
7. **How far a Temporal host's clock can go back** (D4). I don't have the data.

## 7. Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **R1** (D4) | A walk is scheduled again after a suspension, and the clock was set back by **more than the suspension lasted**. Then (a) a late attempt that saw another branch moves the saved step, and the real next walk is refused; or (b) without any late attempt: the first try saved, its answer was lost, and the repeat is refused. Both end in a failed run after ten tries. Shown in `full_row.out`, D and E | Solution Architect | One run fails with a refused position after a suspension; or a move is built, because it would restart from the saved step |

## 8. Options considered

| Option | Why not |
|---|---|
| For a walk that starts at the stored `walk_step_id`, compare only time and attempt | A clock set back before a continue-as-new fails a healthy run |
| Store Temporal's run id as well | A column and more input, for a save that changes nothing. By itself it doesn't close R1, which happens inside one Temporal run |
| Order repeats by Temporal's activity id instead of its time | Might close R1 without a clock. Not tested. The first thing to try if R1's trigger fires |
| Correct only the two sentences, and leave A1 | Whoever builds A1 would meet a rule that refuses the first booking |

## 9. Open question

**Q1, for the CTO: a separate gap in ADR-024-A1, not solved here.** A walk passes a condition and books an app call at step S. Its answer is lost. Somebody edits the ticket, and the repeat takes the other branch. Row 3 accepts the repeat, as it should, but **the call booked at S stays open, and the app acts on a branch the run didn't take.** No clock problem is needed. I found no rule for this in A1, RFC-056 or its critiques; this comes from reading, not from a test. A possible fix: a repeat of a walk that already saved returns the saved step instead of deciding again. I recommend a separate RFC, before the app step's `NextStep` is built. It doesn't affect TICK-1589.
