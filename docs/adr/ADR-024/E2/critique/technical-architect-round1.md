# Technical Architect: round 1 on RFC-060 revision 0

Copied from TICK-1891.

**Critique round 1 of RFC-060: CHANGES. One blocking finding, in the new A1 condition. One predicate fixes it.** D1 (keep D6's `WHERE`), D2 and the exception itself hold for ordinary steps. R1 can be accepted, but its text understates the threshold and leaves out the recovery step. I left Q1 out (TICK-1892).

| # | Item | Verdict | Known / Inferred |
|---|---|---|---|
| T1 | §3 new A1 condition | **blocking** | Known: A1 text plus the RFC's own model, extended |
| T2 | R1: what sets `ScheduledTime`, and how far back it can go | **non-blocking**: accept, with two edits to the text | Source: Known. Rarity: Inferred |
| T3 | Check 1: what reads `walk_scheduled_at` / `walk_attempt`, and a third attempt | **confirmed sound** (one caveat) | Known from text and code; the third-attempt case is reasoned |
| T4 | `needs_attention_at` cleared by a late save | **non-blocking** | Inferred |
| T5 | §2 premise "such a walk passes no condition" | **confirmed sound for today's step types**; false for `run_app` (the cause of T1) | Known: `activities.go:225-258` |
| T6 | §6, items 1 to 7 | Only item 7 needed settling before the verdict, and T2 settles it. The rest go to CI-11 / CI-W10 | see table below |

### T1 · blocking: a late booking attempt that chose `on_failed` moves the run off the `run_app` step
A booking walk **does not always end at the `run_app` step S.** Before it books, it checks A1-10b (the app can read the record and the installation still has `records:read`). It also checks whether the app is switched off or removed (A1, table "Switched off, removed…"). If either check fails, it saves S's `on_failed` target F. So the walk passes a condition. The proposed clause `step_id IN (COALESCE($from,$walk), $walk)` accepts any booking walk while the run is at S. It compares no times, and the equal-time exception only fires within one activity.

**Break, with a normal clock:** activity X (scheduled at 10) reads the record while the installation lacks `records:read`. It chooses F, and its commit stalls. Its attempt 2 is refused because the tenant is suspended. After the suspension, `executeStep` schedules a new activity Y (scheduled at 90, same input). By then the rights are back, so Y books S. Then X's commit arrives. The saved step S is in `{P, S}`, and 10 ≠ 90, so the exception doesn't fire: **accepted, and the position moves from S to F while the booked execution stays open.** D6 as written refuses X here (by row 3's time order). The literal A1 sentence and the proposal both accept it when S is the first step. This is not a clock fault, and it contradicts "nothing may move the position".

**Fix.** Accept "already here" only if the walk also ends here, and use `$from` without `COALESCE`:
```sql
-- booking walk: starts at a run_app step S, without S's signal id
closed_at IS NULL AND (step_id IS NULL OR (
      (   ($from IS NOT NULL AND step_id = $from)      -- the move P -> S that books
       OR (step_id = $walk AND $dst = $walk))          -- a repeat that stays at S: harmless
  AND NOT (walk_step_id = $walk AND walk_scheduled_at = $s AND walk_attempt > $a)))
```
Wording for A1: "…accepted only if there is no saved position; or the saved step is the one it came from (`from_step_id`); or the saved step is this one **and the walk saves this step again**." A side effect: R1(b) can no longer hit a booking walk, because a repeat that stays at S is accepted by its step, not by its time. **CI-W10 gains one case:** a late booking attempt that chose `on_failed`, arriving after a re-scheduled attempt booked: refused, and the position stays at S.

Results (the RFC's `model.py` `fence()` unchanged, plus this rule; script below):
```
from=P clock normal   RFC-060 proposed     booking ok, late on_failed ACCEPTED -> moves S>F
from=P clock normal   proposed + dst=walk  booking ok, late on_failed refused
from=- clock normal   A1 literal           booking ok, late on_failed ACCEPTED -> moves S>F
from=- clock normal   proposed + dst=walk  booking ok, late on_failed refused
from=P R1(b) repeat, clock set back, proposed+dst=walk: accepted
model Part 2 with the fix: S first 36 orders / reached from P 240 orders: 0 accepted, 0 moved, 0 real walks refused, repeat after lost answer ok
```
I also tried a late booking attempt after the run has **left** S (saved T, then U), with the fix in place. It is refused: T and U are neither `$from` (P) nor `$walk` (S), because definitions have no loops. The fix also refuses a real repeat with an equal time and a higher attempt that now chooses F after a lost answer. That case is TICK-1892's gap, and refusing it is the safer failure.

### T2 · R1: accept as a residual, with two edits
**What Temporal takes `ScheduledTime` from (Known).** SDK v1.49.0 `internal/activity.go:329` reads `task.GetScheduledTime()`. Server v1.29.7 `service/matching/matching_engine.go:2795` fills that field with `scheduledEvent.EventTime`, the time of the `ActivityTaskScheduled` event. The current attempt's time goes in a separate field, `CurrentAttemptScheduledTime` (`:2794`, from `recordactivitytaskstarted/api.go:145`), which we don't use. Two consequences:
- **Every retry of one activity carries the same `ScheduledTime`.** Only a new activity gets a new one: a re-schedule after a suspension (`hold.go` `executeStep`, the same `ref` in a loop), or a walk after a continue-as-new.
- That time is the wall clock of the **history host that owned the shard** when the schedule command was processed. "Set back" therefore means an NTP step on that host, or a skew between two history hosts across a shard handover (deploy, restart). *Inferred:* I know of no monotonic guard on event times in the server.

**Edit 1: state the real threshold.** Both variants need two activities, separated by attempt 1 → `StartToClose` (10 s, `workflow.go:20`) → backoff (1 s, `:29`) → attempt 2 refused as suspended → the suspension → a new schedule. So the clock must go back by **at least about 11 s plus the whole suspension**, not just "more than the suspension". Variant (a) also needs one commit stalled that long. With NTP in sync, history hosts differ by milliseconds, so a skew above 11 s means a host was out of sync (*Inferred*; no data at our versions). That is rare enough to accept.

**Edit 2: say what the operator sees and how to recover.** Every retry has the same `ScheduledTime`, so all 10 refusals are certain. After about 4 to 6 minutes of backoff the run closes as `failed` (E1-4) with the failure code TICK-1589 uses for a refused position. The operator recovers with D9 Retry (once). **But in variant (a) the saved step is the branch the run did not take (Q1), so a Retry from the failed step would continue on that branch.** The R1 row should say: "a `failed` run with the refused-position code after a suspension: check the record before Retry; the saved step may be the branch the run did not take." The revisit trigger needs that code to be distinct and counted as a metric. Otherwise nobody can see when the trigger fires. A clock-free fix, if it ever fires: order repeats by (Temporal run id, activity sequence id) instead of time. The SDK numbers activity ids in sequence within a run (*Inferred*, a spike before use). That combines the two options in §8.

### T3 · Check 1: confirmed sound
- **Hourly check:** it reads `walk_scheduled_at` only when `wait_until` is NULL (ADR-024 D7 SQL). The late save keeps `wait_until` (the `CASE` in `full_row.sql`). An older time makes the run eligible sooner: one `DescribeWorkflowExecution` call answers "Running", and nothing happens. *Caveat:* if the clock was set back between the two writes, the stored time moves **forward**, and dead-run detection for that run is delayed by the skew. That is bounded and needs no change.
- **Third attempt after the late one:** an attempt of the newest activity with a higher attempt number passes row 3. A lower one is no longer refused by the equal-time exception, because the late write replaced the stored time. It is then accepted by row 2 with the same inputs, which is harmless. The exception can be switched off only by such a harmless write, so the case reduces to §2 again. CI-11 should hold two late attempts.
- **Nothing else reads the two columns.** `git grep` finds only D6/D7 and spikes. Plan §3's "times" on one run must not be taken from `walk_scheduled_at`. Please add that to the D6 sentence: "so nothing may treat these two columns as proof of the newest attempt, **or show them**."

### T4 · `needs_attention_at`: non-blocking
The harm is real but bounded. The late save makes the run look healthy for up to one hourly cycle. The flag is set again at the next check, because the row stays eligible: an older time can only make it more eligible. The tenant-facing `needs_attention` blinks off for that cycle. If the alert fires on each change from empty to set, operators get a second page (*Inferred*). **Proposed fix, since P24-02 isn't built:** the hourly check owns both setting and clearing the flag, and a position write never touches it. A late save is not progress, and the check already asks Temporal whether the run is healthy.

### T5 · the premise of §2, by step type
`nextStep` (`activities.go:225-258`) reads conditions only while the current step is a `condition` or a `branch`. At a `timer`, `wait_signal`, `update_record` or `end` step, it returns that step's directive at once. Saved positions are always such steps, so a walk that starts at the saved step ends there (Known). `run_app` is the first action step that can end elsewhere, and T1 covers it. Please add the reason to the D6 bullet: "…because `NextStep` at an action step returns that step without evaluating anything; `run_app` is the exception (A1)."

### T6 · §6 item by item
| # | Item | Settled by | Before the verdict? |
|---|---|---|---|
| 1 | The product's own save | CI-11, with a real late commit through `SavePosition`, for cases 1 to 3: accepted, and only the two columns change | No |
| 2 | `StepRef.From` / `Taken`; a continue-as-new sends no `From` | CI-11: assert that the first `StepRef` after a continue-as-new has `From == nil` | No |
| 3 | A re-schedule after a suspension has the same input | **Settled now:** `hold.go:121-130` passes the same `ref`, and each pass is a new activity with a new `ScheduledTime` (T2) | Done |
| 4 | The step log gets no second entry | CI-11 (log part). Note that the late write **does** change a row (`ROW_COUNT 1`), so the log write runs and updates the entry with an older time. Assert one entry and the same step and exit | No |
| 5 | Check 1 | T3 | Done |
| 6 | Two late attempts | CI-11, a case with two late attempts (T3) | No |
| 7 | How far a Temporal clock can go back | T2: the source is known and the threshold is at least 11 s; the rest is an operations matter | Done |

**For the revision:** T1's predicate and wording in §3 and CI-W10; the two edits to R1 (T2); "or show them" (T3); the `needs_attention_at` owner (T4); the action-step reason in the D6 bullet (T5). If those land as written, I have nothing more on RFC-060.

<details><summary>Spike code (Python 3, no database; needs the RFC's <code>model.py</code> attachment as its argument)</summary>

```python
# ta_booking_branch.py: a booking walk has two outcomes (S = book, F = on_failed).
# Run: python -I ta_booking_branch.py model.py
import sys, importlib.util, io, contextlib
spec = importlib.util.spec_from_file_location("m", sys.argv[1]); m = importlib.util.module_from_spec(spec)
with contextlib.redirect_stdout(io.StringIO()): spec.loader.exec_module(m)
W, fence = m.W, m.fence
def fixed(st, w, s, a):
    saved, walk, ws, wa = st
    if saved is None: return True
    lower = walk == w["walk"] and ws == s and wa > a
    came = w["frm"] is not None and saved == w["frm"] and not lower   # $from only, never COALESCE
    here = saved == w["walk"] and w["to"] == w["walk"] and not lower  # stays at S only
    return came or here
for frm in ("P", None):
    st0 = (frm, frm, 0, 1) if frm else (None,)*4
    real = W(frm, "S", "S", True)   # activity Y, after the suspension, books S
    late = W(frm, "S", "F", True)   # activity X, before it, saw no records:read -> on_failed F
    for clock, (sx, sy) in (("normal", (10, 90)), ("set back", (90, 10))):
        for name, f in (("D6", lambda st,w,s,a: fence(st,w,s,a,"D6")),
                        ("A1 literal", lambda st,w,s,a: fence(st,w,s,a,"literal")),
                        ("RFC-060 proposed", lambda st,w,s,a: fence(st,w,s,a,"proposed")),
                        ("proposed + dst=walk", fixed)):
            ok1 = f(st0, real, sy, 1); st = ("S", "S", sy, 1) if ok1 else st0
            ok2 = f(st, late, sx, 1)
            print(f"from={frm or '-'} clock {clock:8} {name:20} booking {'ok' if ok1 else 'REFUSED'}, "
                  f"late on_failed {'ACCEPTED -> moves S>F' if ok2 else 'refused'}")
    print(f"from={frm or '-'} R1(b) repeat, clock set back, proposed+dst=walk: "
          f"{'accepted' if fixed(('S','S',90,1), real, 10, 1) else 'REFUSED'}")
```
The full-order check swaps `fixed` into `model.py`'s `fence` for booking walks, and runs `m.show(...)` and `m.repeat_after_lost_answer(...)` on Part 2's "S is the first step" and "S reached from P".
</details>
