---
type: rfc
id: RFC-060
title: "The position fence accepts some late attempts: record the exception, and correct one rule for app steps"
status: REVISED
revision: 1
date: 2026-12-28
issue: TICK-1891
becomes: ADR-024-E2 (one erratum, also correcting ADR-021-E1 and ADR-024-A1)
---

# RFC-060: late attempts that the fence accepts

> **Revision 1, 2026-12-28.** Changed after the Technical Architect's critique and the CTO's questions: the rule for `run_app` (D3, sections 3 and 4), who clears "needs attention" (D5, new), and the text of residual R1. The lost-answer gap moved to TICK-1892. Answers: [section 9](#9-response--round-1).

> **Invariants source.** The project description is empty, so the check against its invariants is **incomplete**. Checked against ADR-001 I1 to I9: I7 (nothing happens twice) is touched. D1 keeps it. D3 repairs a rule that isn't built yet. A related gap is open in TICK-1892.
>
> **Number.** RFC-057 to RFC-059 turn up in other open design issues, so I assumed 060.

**What changes:** three accepted texts are corrected. Two say that a delayed save of a workflow's position is always refused; some are accepted, and change nothing that matters. The third, about steps that call an app, would have refused a healthy workflow. Also, only the hourly check now decides whether a run "needs attention".
**Why:** the texts must match what the code does, because later work relies on them.
**What you'll see when it's done:** nothing on screen today, because the app step and the run page aren't built yet.
**Codes used below:**
- **Position** = the step a run is on, saved in `workflow_ref`. **Walk** = one `NextStep` call. It has a **start step** (`walk_step_id`), the step it saves, and, unless it is the first after a start or a continue-as-new, the step it came from (`from_step_id`). **Late attempt** = a try that Temporal, our workflow engine, gave up on, but whose save still arrives. **Fence** = the rule that refuses it. **Row 1, 2, 3** = the lines of D6's "Accept if" table: nothing saved; the saved step is the one this walk starts from; a repeat of the same walk that isn't older.
- **Continue-as-new** = a long run starting again under the same id. **Suspension** = a customer's work is paused, and the refused walk is scheduled again afterwards with a new time.
- **`run_app`** = the planned step that calls an app and waits. **Booking walk** = the walk that saves this step and books the call. **Leaving walk** = the one that goes on after the app has ended. **Execution** = the stored row of one app call. **Way out `on_failed`** = the path a run takes if the app fails or can't start. **CI-11**, **CI-W10** = the tests of the fence and of its rule for `run_app`.

## 1. Recommendation

| # | Decision | Why |
|---|---|---|
| **D1** | **Keep D6's rule as written.** TICK-1589's `WHERE` doesn't change | An accepted late attempt moved the step in 0 of 2,316 simulated orders, except in the case of D4 |
| **D2** | **Record the exception by its cause, not as "two cases".** There is a third case, and it does have a `from_step_id` | The issue's wording would be wrong again |
| **D3** | **The exception also holds for `run_app` (check 2), but ADR-024-A1's rule for the booking walk must change:** it is also accepted if the saved step is the one it **came from**. **It always saves the `run_app` step itself,** also if the app can't start; any other step is refused | No reading of today's text works for a `run_app` step reached from another step. And two sentences of A1 read as if a booking walk could take `on_failed` itself |
| **D4** | **Accept one harmful case as a residual (R1):** the clock is set back by more than a suspension lasted | It was there before this question, and closing it needs a new design. The Technical Architect finds it rare enough |
| **D5** | **Only the hourly check sets and clears `needs_attention_at`.** It also looks at every run that has the flag | A late save would clear it, although nothing got better |

## 2. When a late attempt is accepted

Apart from the residual R1 (section 7), it can pass after a newer save only if **its walk starts at the step that is saved now, and ends there too**. Such a walk can't choose another step: at an action step (`timer`, `wait_signal`, `update_record`, `end`), `NextStep` returns that step without evaluating anything. For `run_app`, D3 makes the same true.

| Case | Late attempt | Found by |
|---|---|---|
| 1. First walk S to S, scheduled again after a suspension, saved | accepted by row 2 | TICK-1589 |
| 2. Walk S to S saved, then a continue-as-new at S saved | accepted by row 2 | TICK-1589 |
| **3. Walk from P to S saved, then a continue-as-new at S whose clock was set back** | **accepted by row 3, although it has a `from_step_id`** | this RFC |

**What it changes:** only `walk_scheduled_at` and `walk_attempt`. The stored time usually goes back; if the clock was set back in between, it goes forward.

## 3. Proposed wording

### ADR-024 D6, "The fence": new bullet after "One exception to the second row"

> - **Some late attempts are accepted, and that is harmless.** A late attempt can pass after a newer save if its walk started at the step that is saved now and also ended there. This happens after a continue-as-new, or when a first walk was scheduled again after a suspension. Such a walk can't choose another step, because `NextStep` at an action step returns that step without evaluating anything (for `run_app`, ADR-024-A1 has its own rule). It also has the same inputs as the save before it. So step, cause, awaited signal, version, wait end and `signal_taken_seq` stay as they are; only `walk_scheduled_at` and `walk_attempt` change. The run's next walk is still accepted, because row 2 goes by the step. **So nothing may treat these two columns as proof of the newest attempt, or show them.** One rare case does harm: a clock set back by more than a suspension lasted (residual R1 of ADR-024-E2).

And the bullet "Why it holds" becomes:

> - **Why it holds:** definitions have no loops, so once the run has left a step, the saved step never equals the start of an older walk again. While the run is still at the step, the bullet above applies. Times are compared only between walks that start at the same step.

CI-11's "every late attempt refused" becomes "every late attempt refused, except the three cases of ADR-024-E2, which change only `walk_scheduled_at` and `walk_attempt`". It also covers two late attempts in a row.

### ADR-021-E1

> **E1-1, added at the end:** A late attempt whose walk started and ended at the saved step can still be accepted. It changes only `walk_scheduled_at` and `walk_attempt` (ADR-024-E2).

> **"Why the step decides and not the clock", third sentence:** Workflow definitions have no loops, so an old walk never starts from the step that is saved now, **unless the run is still at that step. Then the old walk can only save the same position again.**

> **"What you'll see", last sentence:** Tests hold one save back, let the next ones pass, and show that the old one **doesn't move the position**.

### ADR-024 D7, "Dead runs"

The last sentence of the row "Running" is **"The run's next position write clears it"**. It goes. The row becomes:

> | Running | Nothing. If its workflow task keeps failing, set `needs_attention_at`, unless it is set already, and alert our operators. The plan sets after how many failures. If it no longer fails, clear it. **Only this check writes the column** |

The check must then also select flagged runs. Otherwise a run that recovers and starts a five-day wait would keep the flag for five days, because its `wait_until` is in the future:

```sql
closed_at IS NULL AND (needs_attention_at IS NOT NULL
  OR COALESCE(wait_until, walk_scheduled_at, created_at) < now() - interval '1 hour')
```

**The cost:** a run that has recovered can show "needs attention" until the next hourly check.

### ADR-024-A1

**"The fence and the locks": the bullet "A walk that books its own first step" becomes**

> - **A booking walk always saves the `run_app` step,** and never takes a way out itself. If the app can't start, it stores an execution that is already closed, with its code, and nothing is sent. The leaving walk then takes `on_failed`. A repeat uses the stored execution, even if the app could start by now.
> - **A booking walk that starts at the `run_app` step** is accepted only if there is no saved position, or the saved step is the one it came from (`from_step_id`), or it is this step. A save of any other step is refused. D6's third row doesn't apply. D6's exception does: an equal scheduled time with a lower attempt is refused. This holds however the run got here: as its first step, by a retry, or from another step.
> - **A walk that starts at a condition and ends at the `run_app` step** keeps D6's rules. If its repeat chooses another step than the one saved, D6's third row accepts the repeat, and an execution that was already booked stays open. TICK-1892 decides what must happen then.

```sql
-- booking walk: starts at a run_app step ($walk), without that step's signal id
closed_at IS NULL AND $dst = $walk AND (step_id IS NULL OR (
      step_id IN ($from, $walk)      -- $from is NULL for a first walk, and then never matches
      AND NOT (walk_step_id = $walk AND walk_scheduled_at = $s AND walk_attempt > $a)))
```

**Two sentences that misled readers:**

| Where | Today | New |
|---|---|---|
| A1-10b, last sentence | "Otherwise `on_failed`, code `choice_hidden_from_app`, nothing sent." | "Otherwise the execution is stored closed with the code `choice_hidden_from_app`, nothing is sent, and the run leaves by `on_failed`." |
| "When the app changes", first row | "A run that arrives takes `on_failed` at once, and nothing is sent" | "A run that arrives stores a closed execution, sends nothing, and leaves by `on_failed` at once" |

## 4. Check 2: does the exception hold for `run_app`?

**Yes.** A late booking attempt that arrives while the run is still at the step is accepted, and the position stays. By A1-4 nothing is booked again, because only a transaction that **moves** the position to the step may book. So CI-W10's added case stands.

**But A1's rule is wrong for a step reached from another step.** RFC-056's model (mine) let the walk from P start at P. In the code it starts at S, with `from_step_id = P`, so booking and leaving walks both start at S there too. Each reading over every order of the clocks:

| Reading of A1, `run_app` reached from P | Result in 240 orders |
|---|---|
| Only D6 applies, because it isn't the first step (what RFC-056 meant) | A late booking attempt moves the position back from T to S in **12**, and the next real walk is refused |
| A1's sentence as written | **The first booking walk is refused in all 240:** the saved step is P |
| D6's rows 1 and 2 only | None of the 240 fails, but **a repeat after a lost answer is refused**, so the run fails |
| **This RFC** | None fails, and the repeat passes |

### Can a booking walk take `on_failed` itself? (T1 and the CTO's case)

**Not in the accepted design.** "An execution that can't start is stored all the same, already closed", with its signal, "so every case takes the same path" (RFC-056, below the table of ways out). And A1 says that a `NextStep` without the step's signal id "never leaves a `run_app` step". TICK-1843 says both too. But the two sentences above read otherwise, so a builder could get it wrong as well.

Both cases, for S as the first step and for S reached from P:

| Case | If a booking walk saved F itself | **In the accepted design, with this RFC's condition** |
|---|---|---|
| **CTO:** the app can't start, the answer is lost, the repeat finds the same | Real: rev 0 and T1's fix refuse every repeat. The CTO's candidate accepts it | The first try saves S and a closed execution. The repeat is accepted and uses it. The leaving walk goes to F |
| **T1:** a late attempt found that the app can't start; a newer one has booked | Real: rev 0 moves the position from S to F. T1's fix and the CTO's candidate refuse it | The late attempt can only save S again. The position stays at S, and the booked execution isn't touched |
| **The reverse:** "can't start" lands first, then a real repeat finds that the app can start | **All three conditions refuse the real repeat,** and the run fails | The stored execution decides: the repeat is accepted, and the run leaves by `on_failed` |

**So I keep the accepted design and make the text say it,** instead of widening the condition. The third row is the reason: the decision is stored once, so a repeat can't disagree with it. `$dst = $walk` is a safeguard. A booking walk built the wrong way is refused at its first try, and so fails its first test.

**CI-W10 gains,** each with S as the first step and with S reached from a timer:
1. First booking; repeat after a lost answer; late attempt after the leaving walk, with the clock set back.
2. The app can't start and the answer is lost: the repeat is accepted, there is one closed execution, and the run leaves by `on_failed`.
3. A late attempt that found that the app can't start arrives after a newer one has booked: the position stays at S, and the execution stays open and unchanged.
4. The reverse order of 3: the closed execution stays, and the run leaves by `on_failed`.

## 5. What I tested

| Claim | How | Result |
|---|---|---|
| Only the two walk columns change | The whole position write of TICK-1589 as SQL, on PostgreSQL 16.10; the row compared before and after, in cases 1 to 3 (`full_row.sql`, `.out`) | Holds. The next real walk is accepted each time |
| A continue-as-new has the same inputs | A test against the real interpreter on the S36 story branch (f3fc7346c5), also with the cause changed by a signal, and two continue-as-new in a row (`rfc060_test.go`, `interpreter.out`) | Holds: same version, record and cause, and it starts at the saved step |
| No accepted late attempt moves the step | A model with every order of the clocks and one late attempt at every later point (`model.py`, `model.out`) | 276 of 2,316 accepted, 0 moved, no real walk refused |
| The rule for `run_app`, four readings | The same model | Section 4, first table |
| T1, the CTO's case and the reverse, under four conditions | A second model (`booking.py`, `booking.out`), also with two late attempts at once | Section 4, second table |
| The booking walk as A1 describes it, with this RFC's condition | SQL on PostgreSQL 16.10, with a table of executions (`booking.sql`, `booking_sql.out`). A model of the design: nothing of A1 is built | Position and execution as in the last column of section 4. One execution per run |

## 6. Not verified, and what settles it

None of this has to be settled before the verdict (Technical Architect, T6).

| # | Item | Settled by |
|---|---|---|
| 1 | The product's own save: `SavePosition` still has the old statement, and my SQL is a copy of TICK-1589's text | CI-11, with a real late commit, for all three cases |
| 2 | A continue-as-new sends no `from_step_id` (the field isn't sent yet) | CI-11: the first `StepRef` after a continue-as-new has `From == nil` |
| 3 | The step log gets no second entry | CI-11, log half (P24-03): one entry, with the same step and way out |
| 4 | Two late attempts on ordinary steps | CI-11 |
| 5 | The new hourly query: not run | CI-14 (P24-04): a flagged run that recovers into a long wait is cleared |
| 6 | How often a Temporal host's clock goes back by seconds: no data | R1's trigger |

## 7. Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **R1** (D4) | **A healthy run can fail** if the clock goes back between a walk and the same walk scheduled again after a suspension. *(a)* A late attempt that saw another branch moves the saved step, and the real next walk is refused. *(b)* Without any late attempt: the first try saved, its answer was lost, and the repeat is refused. **How far back:** at least the whole suspension plus the time before it, about 11 s if the first try timed out, about 1 s if only the answer to its commit was lost. | Solution Architect | One run closed with the code `position_refused`; or a move is built, because it would restart from the saved step |

**What the operator sees:** after ten tries, about 4 to 6 minutes, the run closes as `failed`. Once retry is built (D9), an admin can retry it once, after checking the record. Until then there is no way to continue it. The retry starts at the step where the refused walk began (`failed_step_id`), which is on the run's real branch. In (a), the saved step and the step log may show the other branch.

**The trigger needs its own code.** Today such a run would get the failure code `other`, because the refused save is a plain error whose text is withheld. TICK-1589 should give it a fixed error type and the code `position_refused`.

## 8. Options considered

| Option | Why not |
|---|---|
| For a walk that starts at the stored `walk_step_id`, compare only time and attempt | A clock set back before a continue-as-new fails a healthy run |
| Store Temporal's run id as well | A column and more input, for a save that changes nothing. By itself it doesn't close R1, which happens inside one Temporal run |
| Order repeats by Temporal's run id and activity id instead of the time | Might close R1 without a clock. Not tested. The first thing to try if R1's trigger fires |
| T1's fix, or the CTO's candidate, for the booking walk | Each repairs a booking walk that takes `on_failed` itself, which the design rules out. Both would still fail a healthy run in the reverse order (section 4) |
| A position write clears `needs_attention_at` only if it is a new walk | The fence can't tell a late attempt from a new walk |
| Correct only the two sentences, and leave A1 | Whoever builds A1 would meet a rule that refuses the first booking |

## 9. Response — round 1

| Item | Answer | What changed |
|---|---|---|
| **T1** (blocking) | **Accepted: the text and rev 0's condition allowed it.** Resolved differently from the proposed predicate: a booking walk always saves S, as RFC-056 already says, and the condition refuses anything else. If a walk did save F, your predicate would accept that from P, and then fail a healthy run in the reverse order | Section 3, A1; section 4; CI-W10, 3 and 4 |
| **CTO's case** | **Real only if a booking walk saved F itself.** I ran it: rev 0 and T1's fix then refuse every repeat, and your candidate accepts it. In the accepted design the walk saves S, and the repeat passes | Section 4; CI-W10, 2 |
| **A repeat that chooses a different step** | Can't happen to a walk that starts at the `run_app` step. For a walk that starts at a condition, D6 stands until TICK-1892 decides; the erratum says so | Section 3, A1, third bullet |
| **T2** | **Accepted, with two corrections.** *Threshold:* about 11 s holds when the first try timed out. If only the answer to the commit is lost, `InTenantTx` returns the error at once, and the next try comes after about 1 s. *Recovery:* a retry doesn't continue on the wrong branch. It starts at `failed_step_id`, and `workflow.go` sets that to the start of the refused walk, not to the saved step. Both from reading the code | R1; the code `position_refused` |
| **T3** | **Accepted** | "or show them" in D6; two late attempts in CI-11 |
| **T4** | **Accepted, with one addition:** the check must also select flagged runs, or the flag could outlive a long wait | D5; section 3, D7 |
| **T5** | **Accepted** | The reason is in section 2 and in the D6 bullet |
| **T6** | **Accepted** | Section 6 |

## 10. Texts that must follow after the verdict

For the Technical Lead. S89's tasks are still rows in its story, without issues of their own.

| Issue | Change |
|---|---|
| TICK-1589 | "Known exception": three cases, not two, and the third has a `from_step_id`. CI-11: that case, two late attempts, `From == nil` after a continue-as-new. New: error type and code `position_refused`. The `WHERE` doesn't change |
| TICK-1677 (S89), row P24-04 | The hourly check sets **and clears** the flag, and also selects flagged runs. CI-14 gains the case in section 6 |
| TICK-1677 (S89), row P24-02 | `needs_attention_at` is "set and cleared by the hourly check"; no other code writes it |
| TICK-1677 (S89), row P24-03 | Log test: a late attempt that is accepted leaves one entry |
| TICK-1843 (S116) | Fence rule 3: the new condition. A1-10b's "Otherwise `on_failed`": the execution is stored closed. CI-W10: the four cases of section 4 |
