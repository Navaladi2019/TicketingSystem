---
type: rfc
id: RFC-061
title: "A repeated walk keeps the answer that it saved first"
status: APPROVED (round 1), recorded as ADR-024-E3
date: 2026-12-28
issue: TICK-1892
amends: "ADR-024-A1 (A1-4, A1-9, 'The fence and the locks', CI-W10); ADR-024 D6 (one new check before the fence) and D9 (where a retry starts); ADR-024-E2 (E2-R1 closes; the booking walk that starts at a condition)"
author: Solution Architect
---

# RFC-061: a repeated walk keeps the answer that it saved first

> **Archived.** The text below is the reviewed one, unchanged except for the new last section, "Response, round 1". [ADR-024-E3](../../../ADR-024-E3-a-repeated-walk-keeps-its-first-answer.md) is the decision and wins where they differ. In the archive, `output.txt`, `model.py` and `model_output.txt` are called `interpreter.output.txt`, `model.py.txt` and `model.output.txt` ([spikes](../spikes/README.md)).

**What changes:** when a workflow has chosen its next step and saved that choice, a repeat of the same work returns the saved choice. It doesn't choose again.
**Why:** if the first answer gets lost and somebody edits the ticket meanwhile, the repeat can choose the other path. An app (a small program that a customer adds to our product) was already asked to act on the first path, and it still does.
**What you'll see when it's done:** nothing on screen. A test loses an answer, edits the ticket, and shows that the workflow and the app follow the same path.
**Codes used below:**
- **Run** = one execution of a workflow for one record. **Walk** = one logical call of `NextStep`, the activity that chooses the next step and saves it. **Attempt** = one try of a walk. **Late attempt** = one that Temporal, our workflow engine, has given up on, but whose save still arrives. **Repeat** = any attempt of a walk after one of its attempts has saved. After a **suspension** (a customer's work is paused) the same walk is scheduled again as a new activity; that is a repeat too.
- **Position** = the step a run is on, saved in **`workflow_ref`**, one row per run. `step_id` = the saved step; `walk_step_id` = the step where the walk that saved it began; `from_step_id` = the step that a walk comes from. The first walk of a run, and the first after a **continue-as-new** (a long run starting again with a short history), has none. In SQL, `$from` and `$walk` are the arriving attempt's `from_step_id` and first step.
- **Fence** = D6's condition that refuses outdated saves. Its **three rows** accept: (1) nothing saved yet; (2) the saved step is where this walk comes from, or begins; (3) the same walk again, not older by the clock.
- **`run_app`** = the step that calls an app. **Execution** = the stored row of one call. **Booking walk** = the walk that reaches the step and stores the row. **Leaving walk** = the later one that moves on. **Directive** = `NextStep`'s answer.
- **ADR-024** = the workflow builder; **A1** = its amendment for `run_app`; **E2** = its erratum on late attempts; **E2-R1** = E2's accepted risk: a healthy run can fail if a clock goes back. **A1-9** = the table of what Retry does. **CI-11**, **CI-W10** = planned tests of the fence. **TICK-1589** = the task that builds the fence, **TICK-1843** = the one that builds the booking. **I7** = nothing happens twice (ADR-001).

> **Invariants source.** The project description is empty, so the check against its invariants is **incomplete**. Checked against ADR-001 I1 to I9 instead: I7 is broken today in the case below, and holds with this change.

## 1. Summary

- **The gap is real.** I reproduced it with the real interpreter, TICK-1589's real save and PostgreSQL 16.10. Only the booking is a stand-in, because nothing of A1 is built.
- **Recommendation:** a walk that has saved already returns the saved step and writes nothing.
- **It needs no new column, no clock and no change to workflow code.** Two columns that TICK-1589 already saves are enough to recognise a repeat.
- **It also closes E2-R1,** and a third failure that I found on the way: a run fails if the ticket can't be read when the repeat comes.
- **Main trade-off:** the first saved choice stands, even if the ticket changed since, and even if a suspension of days lies in between. That is what would have happened had the answer arrived.
- **TICK-1589 can merge as it is.** The change goes into TICK-1843, before the first real booking.

## 2. Can it happen? Yes

A run waits at a timer, then a condition picks `low` or `high`. The first attempt saves `low`, its answer is lost, and the ticket is edited so that the condition picks `high`.

| # | Case | Today | With this RFC |
|---|---|---|---|
| 1 | Answer lost, no edit | Agrees | Agrees |
| **2** | **Answer lost, then an edit: the reported gap** | **Call booked at `low`, run took `high`** | Both `low` |
| **3** | As 2, with an app on both branches | **Both calls booked** | `low` only |
| 4 | As 2, with the app on `high` only | Agrees: `high`, one call | Agrees: `low`, no call |
| **5** | As 2, but repeated after a suspension | **Call at `low`, run took `high`** | Both `low` |
| **6** | As 5, clock set back (E2-R1, variant b) | **Run fails, `position_refused`,** and the call stays booked | Both `low` |
| 7, 8 | A late attempt lands after the repeat, without or with a suspension | Refused | Nothing is written |
| **9** | As 8, clock set back (E2-R1, variant a) | **Run fails, and a call is booked at `low`** | Nothing is written; the run completes on `high` |
| **10** | Answer lost, then the ticket can't be read | **Run fails, `not_found`,** and the call stays booked | Both `low` |
| 11 | As 4, and `low` waits for a change of the ticket | Agrees: `high` | Agrees: `low`; the edit doesn't make it try forever |

## 3. Decisions

| # | Decision | What it prevents |
|---|---|---|
| **D1 · the first save stands** | If this walk has saved already, `NextStep` returns the directive of the **saved** step and writes nothing: no position, no execution, no step log entry. | A call on a branch that the run didn't take |
| **D2 · how a walk knows** | The saved step isn't where this walk comes from, **and** the walk that saved it began where this one begins. SQL below. | Asking a clock, or an attempt number |
| **D3 · two looks** | **First look:** before the ticket is read, without a lock. **Second look:** in the save's transaction, on the `workflow_ref` row locked `FOR UPDATE`, before anything is written, and before "the record has moved" is reported. The lock order stays: record, then run. | First: case 10. Second: two attempts at once |
| **D4 · Retry starts at the saved step** | If a run fails in a walk that had saved, Retry starts at the **saved** step, and A1-9's table applies to that step's execution. | A second call. Today Retry would start at the condition, and A1-9 has no row for "failed before the app step, but its call is booked" |
| **D5 · where it ships** | In TICK-1843. The fence's `WHERE` stays as it is. `run_app` can't be published until every worker knows it (A1, "Two releases"), so no old worker can meet a booked call. | Holding up TICK-1589 |

```sql
-- D2: true if this walk has saved already. Its answer is then step_id.
closed_at IS NULL AND walk_step_id = $walk AND step_id <> COALESCE($from, $walk)
```

```mermaid
flowchart TD
  A["NextStep attempt"] --> B{"Has this walk saved?<br/>(first look)"}
  B -- yes --> R["Return the saved step,<br/>write nothing"]
  B -- no --> C["Read the ticket, choose a step"]
  C --> D["Lock the record if needed, then the run"]
  D --> E{"Has this walk saved?<br/>(second look)"}
  E -- yes --> R
  E -- no --> F["The fence as today:<br/>save and book, or refuse"]
```

### Why D2 doesn't mistake something else for a repeat

Before a walk's first save, the saved step is always the one it comes from. After it, that is never so, unless the walk began and ended at the same step.

| Could be mistaken | What happens |
|---|---|
| **The first walk after a continue-as-new** | It begins at the saved step and has no `$from`, so the last condition is false. It runs as today |
| **Late attempts that E2 accepts:** its cases 1 and 2 | The same: they have no `$from` and begin at the saved step. As today, only two columns change |
| **E2's case 3** (it came from P, and the clock was set back) | It **is** a repeat of a walk that saved. It now writes nothing at all |
| **A late booking attempt after the run has left the app step** | Both walks begin at `run_app`, so it can look like a repeat of the leaving walk. It writes nothing, and nobody waits for its answer. A live walk can't get here |
| **A repeat of a booking walk that is the run's first** | Not recognised, because the walk begins and ends at the same step. E2-3 handles it: it always saves that step and uses the stored execution |
| **A loop that comes back to the same step** | **Can't happen today:** publish refuses a loop (`internal/workflow/def/def.go`, `cycle`). **If loops are ever allowed, D2 breaks:** in the model, 1,003 of 100,000 runs took a new walk for a repeat. See R1 |

**The fence's third row** never decides alone any more. If D2 is false, a walk that began at the same step also matches row 2. The row stays as a second safeguard.

### If the app already has the call when the repeat arrives

Nothing special happens: the repeat returns the app step, and the run waits for that call, as it would have. If the execution has ended already, `AppWaitState` says `closed` and the run leaves. If it was purged, it says `missing`, and the run fails with `app_result_expired`, as A1-4 says.

### Other effects stored with the position

| Effect | Same problem? |
|---|---|
| **App call** | **Yes** |
| **Position, cause, end of the wait, last signal used** | No. The repeat overwrites them or has the same values |
| **The wait for a change of the ticket** | **A small one, found by reading.** While `low` is saved, an edit sends the run a signal. If the repeat goes to `high`, that signal can wake a later wait for a change too early. D1 removes this |
| **Closing an execution when time is up** | No. The repeat finds it closed and takes the same way out. A condition after it can still differ, which is the gap again |
| **Step log** (not built) | No. A repeat updates its own row, so the log follows the run. With D1 the first entry stands |
| **AI agent steps** (not built) | No, as designed: a second activity starts the agent, after the answer has arrived (ADR-012-E4, E4-3) |

Whatever is added to this transaction later is covered too.

## 4. Options considered

Each rule ran on 100,000 random runs of a model (`model.py`) with lost answers, late attempts, suspensions, any clock and an edit at any time. **The numbers compare the rules. They are not rates:** the model makes faults very common. The first column leaves out runs that failed.

| Option | App may act on a branch not taken | Healthy walk refused | Why / why not |
|---|---|---|---|
| Today | 14,110 | 35,694 | |
| **Return the saved step (recommended)** | **0** | **0** | |
| **Close the call left behind** when the repeat takes another branch | **7,794** | 35,695 | Works only if the app hasn't started. A request that was sent can't be taken back, so the app has acted on the wrong branch, and with an app on both branches two calls go out. In 3,849 runs a third attempt went back to the first branch and found its call closed |
| **Book in a second activity,** after the answer has arrived (runner-up) | **0** | 35,797 | It closes the gap, and AI agent steps work this way. But it adds an activity to every app step and replaces A1-4, and E2-R1 and case 10 stay |
| Refuse a repeat that chooses differently | not run | not run | An edit at the wrong moment would fail a healthy run |
| Give each walk an id of its own | not run | not run | Would survive loops. Needs a column, a new input and care with replay, for something publish refuses. First choice if loops come |

## 5. Evidence

| Claim | How | Result |
|---|---|---|
| The gap, and cases 1 to 11 | `repeat_test.go.txt` on `TICK-1589/workflow-positions` (`35988216553`). A trigger books a call in the transaction that moves the position to an app step; a timer stands for that step | Today: 6 of 11 cases fail. With the prototype: all 11 pass (`output.txt`) |
| Two attempts at once that saw different branches | `at_once_test.go.txt`: the prototype's save, 50 pairs | One wrote each time (attempt 1 in 26, attempt 2 in 24), and the other got the saved step |
| No first save is taken for a repeat | `model.py`, `model_output.txt` | 0 of 100,000 runs without loops |
| TICK-1589's own tests, with the prototype | CI-11, CI-12, position and hold tests | **8 of CI-11's cases fail, all in what they expect.** In 6, the dead attempt gets another answer than `ErrLateAttempt`. 2 are E2's case 3, which now writes nothing. In none did the position move. TICK-1843 must change these 8 |

`prototype.patch.txt` is throwaway code, not a proposal for the implementation.

## 6. Not verified: for the Technical Architect

1. **The real booking.** The stand-in has no outbox row, no `app_wait` and no `due_at`. The directive for a saved `run_app` step must take its signal id and `due_at` from the stored execution. By reading only.
2. **A real Temporal server.** The tests use the SDK's test environment and set the clock back by changing the time that the save sees.
3. **D4 and the hole in A1-9.** By reading: `failed_step_id` is where the failed walk began (`workflow.go`, `at.step`). Retry isn't built.
4. **The early wake** in section 3's table of effects. By reading `waitSignal`. Case 11 let the wait time out and delivered no signal.
5. **A move to another copy of the platform** (ADR-021). It restarts at the saved step like a continue-as-new, so D2 should be false. Not run.
6. **The cost.** One more read of `workflow_ref` by its key per walk. Not measured.
7. **Two irregular test runs.** The first run of the "at once" test ended after 26 s without any message; the second passed. And tests in `internal/workflow/interp` hit their own 3 s limit on a busy machine, **with and without** the prototype, so I have no clean full run of that package with it. Alone, the test that failed with it passed twice.

**Please try hardest to break D2:** a live walk whose first save is taken for a repeat.

## 7. Tests

| Test | Gains | Task |
|---|---|---|
| **CI-W10** | Cases 2, 3, 5, 6, 9 and 10 with the real booking: exactly one execution, on the branch the run took. The same after a leaving walk that passes a condition to a second app step. Two attempts at once that saw different branches. The app has finished before the repeat arrives. **Without D1, case 2 must fail** | TICK-1843 |
| **CI-11** | The 8 changed expectations. The first walk after a continue-as-new isn't taken for a repeat | TICK-1843 |
| **Retry** | A run fails after its walk has booked a call: Retry starts at the app step, and A1-9's table decides | The task that builds A1-9 |
| **Publish** | The test that refuses a loop names this RFC, so nobody allows loops without reading R1 | TICK-1843 |

No API operation changes.

## 8. Risks

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **R1** | D2 depends on definitions without loops | Solution Architect | Anyone proposes loops. Then each walk needs an id of its own |
| **R2** | After a long suspension, a run can go on with a choice from before it, if that choice was saved | Solution Architect | A customer reports it |

**E2-R1 closes when TICK-1843 ships;** until then it stays in the accepted-risks register (AR-TICK-1891-01).

## 9. Open questions

1. **Technical Architect:** does D2 hold, and is D3's first look worth one more read per walk? Without it, case 10 stays.
2. **Technical Lead:** may TICK-1843 carry the change to `NextStep`'s save, or is that too much for one PR?

## Competitive Gate (ADR-008)

N/A: it corrects the inner workings of a feature that isn't built.

## Response, round 1

Both reviewers approved, with nothing blocking. All nine points are in ADR-024-E3.

| Point | Answer | Where |
|---|---|---|
| **Technical Architect 1:** the exact rule for where Retry starts | Accepted, with the proposed `CASE` | E3-5 |
| **Technical Architect 2** and **Security 3:** a saved `run_app` step's answer comes from the stored execution; if that is gone, the run fails and books nothing | Accepted, as one rule. This corrects section 3 above, which left a purged execution to `AppWaitState`: its directive would need the signal id and `due_at` from the missing row | E3-3 |
| **Technical Architect 3:** the worker refuses loops too | Accepted | "Why a first save is never taken for a repeat", E3-R1 |
| **Technical Architect 4:** three more tests | Accepted | Tests |
| **Security 1:** suspension, then version, then the first look | Accepted | E3-4 |
| **Security 2:** both looks compare the tenant | Accepted | E3-4 |
| **Security 4:** a new booking after Retry runs the whole A1-10b check | Accepted | E3-5 |
| **Security 5:** access removed after the lost answer | Accepted | CI-W10 (g) |
| **Security, case 10:** the run goes on where it fails today | Stated as an accepted risk | E3-R3 |
| **Security, existing gap:** A1-10b is checked at booking only | Recorded, not fixed here | E3-R4 |
| **Open question 1:** keep the first look? | Yes (Technical Architect) | E3-4 |
| **Open question 2:** one PR or two for TICK-1843? | Left to the Technical Lead, for the plan | |
