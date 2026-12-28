---
type: adr-erratum
id: ADR-024-E2
title: "Erratum E2 to ADR-024: some delayed saves are accepted and do no harm, and an app step is always saved first"
status: ACCEPTED
date: 2026-12-28
accepted: 2026-12-28 (Solution Architect verdict, TICK-1891)
issue: TICK-1891
rfc: RFC-060 rev 1 (docs/adr/ADR-024/E2/rfc/RFC-060-late-attempt-exception.md; rev 0 in rfc/rev-0/)
supersedes: none
amends: "[[ADR-024-workflow-builder-and-run-view]] D6 (the fence), D7 (needs_attention_at) and CI-11; [[ADR-021-E1-position-fence-and-failed-runs]] E1-1 and 'Why the step decides'; [[ADR-024-A1-workflow-step-calls-an-app]] A1-4, A1-10b, 'The fence and the locks', 'When the app changes' and CI-W10"
evidence: "docs/adr/ADR-024/E2/spikes/README.md; docs/adr/ADR-024/E2/critique/"
deciders: "Solution Architect (author); Technical Architect (round 1 CHANGES, re-check APPROVE); CTO (the two added notes, and the split with TICK-1892)"
---

# ADR-024 erratum E2: some delayed saves are accepted, and do no harm

**Status: ACCEPTED, 2026-12-28** by the Solution Architect, after the Technical Architect approved, the CTO's additions went in, and the comprehension check.

> **Completed by erratum [ADR-024-E3](ADR-024-E3-a-repeated-walk-keeps-its-first-answer.md) (PROPOSED 2026-12-28).** It answers the question left open here (TICK-1892): a repeated walk returns the step it saved first. From TICK-1843 on, the third case below writes nothing, and E2-R1 is closed.

> **Invariants source.** The project description is empty, so the check against its invariants is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9 instead: I7 (nothing happens twice) is touched and holds. One gap next to it is open in TICK-1892.

**What changes:** three accepted designs for workflows (automatic steps on a ticket) are corrected. Two say that a delayed save of the step a workflow is on is always refused. Some are accepted, but, apart from one rare case under "Risks", they only save the same step again. The third is about steps that call an app, a small program that a customer adds to our product: its rule would have refused the first save of such a step whenever another step comes before it.
**Why:** these parts are being built now, from these texts. Later work relies on them too, such as moving a customer to another copy of the platform.
**What you'll see when it's done:** nothing on screen, because the parts it corrects aren't finished. Their tests hold a save back, let it arrive late, and show that the workflow's step stays the same.

**Codes used below:**
- **[ADR-024](ADR-024-workflow-builder-and-run-view.md)** = the workflow builder and run view: **D6** = its rule for saving where a run is, **D7** = its hourly check for runs that ended without telling us, **D9** = its retry by an administrator. **[ADR-021-E1](ADR-021-E1-position-fence-and-failed-runs.md)** = the same rule as D6, in the design for moving customers. **[ADR-024-A1](ADR-024-A1-workflow-step-calls-an-app.md)** = the step that calls an app; **A1-4**, **A1-10b** = its decisions. **RFC-060** = this erratum's [proposal](ADR-024/E2/rfc/RFC-060-late-attempt-exception.md).
- **Run** = one execution of a workflow for one record. **Temporal** = our workflow engine. **`workflow_ref`** = our table with one row per run. **Position** = the step a run is on, saved there in `step_id`. **Walk** = one call of the activity `NextStep`, which decides the next step and saves it. A walk **starts** at one step and **saves** a step. When a timer ends, for example, the interpreter (our program that runs workflows) calls `NextStep` with the step after the timer. If that step waits or writes, the walk saves that same step; if it is a condition, the walk goes on to the step that the condition chooses. `from_step_id` = the step the run came from; the first walk of a run, and the first after a continue-as-new, has none.
- **Attempt** = one try of a walk. **Late attempt** = one that Temporal has given up on, but whose save still arrives. **Fence** = the condition that refuses outdated saves. **Its three rows** (D6): (1) nothing is saved yet; (2) the saved step is the walk's `from_step_id` or, if it has none, the step it starts at; (3) it is a repeat of the same walk, and not older. `walk_step_id`, `walk_scheduled_at` and `walk_attempt` = columns that keep the start step, time and number of the attempt that saved last. In SQL, `$from`, `$walk`, `$dst`, `$s` and `$a` are the arriving attempt's `from_step_id`, start step, step to save, time and number.
- **Also saved with the position:** the **cause** (the message that started or woke the run), the **awaited signal** (the message it waits for), the **version** of the workflow's definition, the **wait end** (`wait_until`), and `signal_taken_seq` (the number of the last message it used). **Step log** = the table with one row per walk; its **way out** = the edge by which the run left the step before.
- **Continue-as-new** = a long run starting again under the same id. **Suspension** = a customer's work is paused; a walk refused for that reason is scheduled again afterwards, with a new time.
- **`run_app`** = the step that calls an app. **Execution** = the stored row of one such call. **Booking walk** = the walk that saves this step and stores the execution. **Leaving walk** = the later one that moves on when the app has ended. **Signal id** = what the leaving walk carries and the booking walk doesn't. **`on_failed`** = the path a run takes if the app failed or can't start.
- **`needs_attention_at`** = set on a run that Temporal keeps failing to continue. **CI-11**, **CI-14**, **CI-W10** = planned tests: of the fence, of the hourly check, and of the fence around `run_app`. **TICK-1589** = the task that builds the fence, **TICK-1843** the app step, **TICK-1677** (story S89) the run view; **P24-02 to P24-04** are its tasks. **TICK-1892** = the open question of a repeated walk that takes another branch.

## Decision

| # | Decision |
|---|---|
| **E2-1 · the fence stays** | D6's condition, and so the `WHERE` in TICK-1589, doesn't change. |
| **E2-2 · the exception** | A late attempt can be accepted after a newer save if its walk **started at the step that is saved now and also saves that step**. It changes only `walk_scheduled_at` and `walk_attempt`. Step, cause, awaited signal, version, wait end and `signal_taken_seq` stay, and the next real walk is accepted by row 2. [Three cases](#the-three-cases-e2-2). [E2-R1](#risks-and-residuals) is a separate, harmful case, in which a clock was set back. Nothing may treat the two columns as proof of the newest attempt, or show them. |
| **E2-3 · the booking walk** | It **always saves the `run_app` step itself,** never the target of a way out. If the app can't start, it stores an execution that is already closed, with its code; nothing is sent, and the leaving walk takes `on_failed`. A repeat uses the stored execution. The condition below replaces ADR-024-A1's rule for a booking walk that starts at the `run_app` step. One that starts at a condition keeps D6's rows; ADR-024-A1's rule was never meant for it. |
| **E2-4 · needs attention** | Only the hourly check sets and clears `needs_attention_at`. A position write never does. It sets the flag when Temporal says that the run's workflow task keeps failing, and clears it when that is no longer so. It also looks at every open run that has the flag. |
| **E2-5 · what counts as a move** (A1-4) | Only a transaction that moves the position to the `run_app` step may store an execution. Whether the transaction moves the position is read from the `workflow_ref` row, locked `FOR UPDATE` in that same transaction, **before** the update. |
| **E2-6 · a code for a refused save** | If a run fails because its saves were refused, its failure code is `position_refused`, not `other`. For that, a refused save returns a fixed error type. Otherwise nobody could see that [E2-R1](#risks-and-residuals) happened. |

```sql
-- E2-3: a booking walk that starts at a run_app step ($walk), without that step's signal id
closed_at IS NULL AND $dst = $walk AND (step_id IS NULL OR (
      step_id IN ($from, $walk)      -- $from is NULL for a first walk, and then never matches
      AND NOT (walk_step_id = $walk AND walk_scheduled_at = $s AND walk_attempt > $a)))

-- E2-4: the runs that the hourly check asks Temporal about
closed_at IS NULL AND (needs_attention_at IS NOT NULL
  OR COALESCE(wait_until, walk_scheduled_at, created_at) < now() - interval '1 hour')
```

### The three cases (E2-2)

| Case | Accepted by |
|---|---|
| The first walk of a run, scheduled again after a suspension and saved; then its old attempt arrives | Row 2: it has no `from_step_id`, and the saved step is the one it starts at |
| A walk that started at S and saved S, then a continue-as-new at S has saved; then the old attempt arrives. The walk had no `from_step_id` | Row 2, in the same way |
| A walk that came from P, started at S and saved S; then a continue-as-new at S whose clock was set back; then the old attempt arrives | Row 3: it starts at the same step and has a later time |

**Why the step can't change:** a walk that starts at a step that waits, writes or ends returns that step without evaluating anything. The run leaves the step later, with a new walk that starts at the next one. Only conditions and branches choose, and `NextStep` never returns one, so a run is never saved at one. The inputs are the same too: a continue-as-new follows directly after a `NextStep`, with the same version, record and cause.

### The booking walk (E2-3)

**What was wrong.** ADR-024-A1 accepted this walk only if nothing was saved, or the saved step was this one. A step reached from a timer has the timer's step saved, so its first booking would have been refused.

**A repeat that chooses another step than the one saved:**

| The walk starts at | Then |
|---|---|
| The `run_app` step | It can't: it always saves that step, and the stored execution decides whether the app starts |
| A condition before it | D6 applies as before, and row 3 accepts the repeat. An execution that was already stored stays open, and its app may act on a branch the run didn't take. **ADR-024-E3 decides this: the repeat returns the saved step instead** |

## Consequences

- **Corrected in place,** each marked with this erratum: ADR-024 D6 (new bullet "Some late attempts are accepted"), D7 (table and query), CI-11 and CI-14; ADR-021-E1 (E1-1 and "Why the step decides"); ADR-024-A1 (A1-4, A1-10b, "The fence and the locks", "When the app changes", CI-W10).
- **Cost of E2-4:** a run that has recovered can show "needs attention" for up to an hour more.
- **Not verified:** the product's own save, which isn't written yet; the step log; the hourly query; a real late commit. The tests below cover them.

## Tests

| Test | Gains | Task |
|---|---|---|
| **CI-11** | The three cases, each with a real late commit: accepted, only the two columns change, and the next walk is accepted. Two late attempts, one after the other and at once. The first `NextStep` after a continue-as-new has no `from_step_id`. Saves refused until the run fails: code `position_refused` | TICK-1589 |
| **CI-11, log half** | An accepted late attempt leaves one entry, with the same step and way out | P24-03 |
| **CI-14** | A flagged run that recovers and starts a five-day wait loses the flag at the next check. A position write leaves the flag alone | P24-04 |
| **CI-W10,** with `run_app` as the first step, and reached from a timer | **(a)** First booking; repeat after a lost answer; late attempt after the leaving walk, with the clock set back. **(b)** The app can't start and the answer is lost: the repeat is accepted, there is one closed execution, and the run leaves by `on_failed`. **(c)** A late attempt that found that the app can't start arrives after a newer one has booked: position and execution stay as they are. **(d)** The reverse order: the closed execution stays, and the run leaves by `on_failed`. **(e)** Two booking attempts at once: exactly one execution | TICK-1843 |

No API operation changes, so there are no API scenarios.

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **E2-R1** | **A healthy run can fail** if the clock of a Temporal host goes back between a walk and the same walk scheduled again after a suspension. *(a)* A late attempt that saw another branch moves the saved step, and the real next walk is refused. *(b)* Without a late attempt: the first try saved, its answer was lost, and the repeat is refused. The clock must go back by the whole suspension plus about 11 s if the first try timed out, or about 1 s in (b) if only the answer to its commit was lost. The Technical Architect finds that rare enough, because synchronised hosts differ by milliseconds; we have no measurements | Solution Architect | One run with the code `position_refused`; or moving customers to another copy of the platform is built, because it would restart from the saved step |

**If it happens:** after ten tries, about 4 to 6 minutes, the run closes as `failed`. Once retry (D9) is built, an administrator can retry it, once per failed run as D9 says, after checking that the record is as they expect. Until then the run can't be continued. The retry begins where the refused walk started, which is on the run's real branch. **If that is a condition, it is decided again from the record as it is now.** In (a), the saved step and the step log may show the other branch.

It is in the [accepted-risks register](../security/accepted-risks.md) as AR-TICK-1891-01.

## Rejected options

| Option | Why |
|---|---|
| Compare only time and attempt when a walk starts at the stored `walk_step_id` | A clock set back before a continue-as-new would fail a healthy run |
| Also store Temporal's run id | A column and more input, for a save that changes nothing. It doesn't close E2-R1, which happens inside one Temporal run |
| Order repeats by Temporal's run id and activity id instead of the time | Might close E2-R1, because it needs no clock. Not tested. The first thing to try if its trigger fires |
| Let the booking walk take `on_failed` itself, with a wider condition | If "can't start" is saved first, and the real repeat finds that the app can start, each of the three conditions we tried fails a healthy run ([output](ADR-024/E2/spikes/booking.output.txt), case B3) |
| A new walk clears `needs_attention_at`, a late one doesn't | The fence can't tell them apart |

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** N/A. It corrects the inner workings of features that aren't built. Parity: I1–I9 unchanged.
