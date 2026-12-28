# Technical Architect: re-check of RFC-060 revision 1

Copied from TICK-1891.

**Re-check of RFC-060 rev 1: T1 is resolved. Both T2 corrections are confirmed. R1 stays acceptable. No blocking items are left.**

### T1 · confirmed sound
The rule now has two parts: a booking walk always saves the `run_app` step and stores a closed execution when the app can't start, and `$dst = $walk` sits in the `WHERE`. Together they close the hole. The "can't start" decision is stored once, in the execution row, so a later attempt can't disagree with it. I checked each row of the second table in §4 against `booking.sql` and `booking_sql.out` (PostgreSQL 16.10, S as the first step and S reached from P):

| Case | Rev 1 result | Verdict |
|---|---|---|
| CTO's case: can't start, the answer is lost, the repeat | Case 1: the repeat is accepted and uses the one closed execution; the leaving walk takes `on_failed` (saved F, 1 execution) | holds |
| T1: late "can't start" X after Y booked | Case 2: accepted, the position stays at S, the execution stays `open, booked by 90.1`; X after the run left: refused | holds |
| The reverse order | Case 3: Y is accepted, and the stored closed execution decides | holds |
| A booking walk built the wrong way, saving F | Case 4: refused at its first try, so CI-W10 catches it | holds |

**One thing the A1 text should carry, non-blocking.** The "only a move books" test is safe only because `book()` reads the old step with `SELECT … FOR UPDATE` before the `UPDATE`. Under READ COMMITTED, the second of two concurrent attempts then waits and sees the first one's step, so it doesn't book a second execution. `UPDATE … RETURNING` returns only the new value, so a builder who drops that read has no correct way to tell a move. Proposed sentence for A1-4 (or TICK-1843): "**Whether the transaction moves the position is read from the row locked `FOR UPDATE` in that same transaction, before the update.**" Also add a CI-W10 case: two booking attempts at once, exactly one execution.

### T2 correction 1 · confirmed, with the split rev 1 already makes
- **(b) when only the commit's answer is lost:** the save commits, `InTenantTx` returns the error at once, and the retry comes after `activityInitialInterval` = 1 s (`workflow.go`). That attempt is refused as suspended, and a new activity is scheduled after the suspension. So the clock must go back by more than the suspension plus about 1 s plus two workflow-task turns. **Confirmed.**
- **(a), and (b) when the worker died after the commit:** the first attempt must time out first, so it takes at least about 11 s plus the suspension. Variant (a) always needs this path, because its late attempt is by definition one Temporal gave up on.
- **My view on rarity doesn't change.** The ~1 s path still needs three things inside one ~1 s window: a commit whose answer is lost, a suspension that starts right then, and a history host that steps its clock back by more than a second. With synced hosts, offsets are milliseconds (*Inferred*, no data at our versions). §7's wording ("about 11 s if the first try timed out, about 1 s if only the answer to its commit was lost") is correct as it stands.

### T2 correction 2 · confirmed from the code
On `origin/TICK-1589/workflow-positions` (`aa6a526a1c4`), `interpret` sets `at.step = ref.Step` before `executeStep(NextStep…)` and sets it to `d.Step` only after success. `closeFailed` passes `at.step` as `CloseInput.Step`, and `closeWorkflowRefSQL` writes it to `failed_step_id`. When the refused walk fails the run, the failed step is therefore that walk's start. In (a) the walk begins at the successor of the run's real step Q2, the `Next` or `OnTimeout` it was given, so a retry stays on the real branch. **Confirmed.** My T2 warning ("Retry would continue on the other branch") was wrong and is withdrawn. The rev 1 caveat stays right: the saved step and the step log can still show the other branch.

One note for the erratum, non-blocking. In (b), when the refused walk starts at a **condition**, a retry decides that condition again from the record as it is now. For ordinary steps that is the normal meaning of Retry. If that walk had booked a `run_app` step, it is TICK-1892's case (a walk from a condition), which rev 1 already hands over.

`position_refused`: agreed. Today `FailureCode(err)` would give `other`, and nothing could observe the revisit trigger.

**Nothing blocks on my side. The verdict can proceed.**
