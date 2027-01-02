# Technical Architect, re-check

> Copied from TICK-1997, comment `01a2cf60-cd79-7e9b-9192-d9fb25c3c5b6`, 2027-01-01.

## RFC-066 rev 1: re-check, round 2 (Technical Architect)

**My blocking item F1 is resolved, and F2, F3, F5 and the Q3 conditions are written in as I asked.** I found no failing case in any of these fixes. Two small conditions are listed at the end for the ADR text; neither blocks.

I read rev 1 and checked its claims against the code at `347af55b` and `fe750b63`. I ran nothing.

| Item | Status | Why |
|---|---|---|
| **F1** old or rolled-back API process | **Resolved** | D11's trigger fires for old code too. The update that every version of the store sends always sets `state` (`internal/records/store/store.go:243`), so `BEFORE UPDATE OF state … WHEN (OLD.state IS DISTINCT FROM NEW.state)` catches it. The proof is sound. `NEW.version` is already the next version (the update adds 1, `store.go:245`), and a ticket's version never repeats, so an old approval can't be used again. The row can't be forged by `nava_worker`, and release-1 code never writes it. Only `nava_app` and `nava_worker` may update `records` (`db/grants.yaml`, `db/migrations/00002_platform_tables.sql:90`), and the trigger runs for both. Rollback is covered: the trigger and `approval_guard` stay in the database when the code goes back. If a rolled-back service publishes, the guard rows stay, so that fails closed. |
| **F2** asking again | **Resolved** | The signal belongs to the (run, step) pair, and D12 step 5 books a signal. `ApprovalWaitState` reads the **newest** request and answers `wait` with its `expires_at`, so the run re-arms its timer. Timer against ask-again: both take the ticket lock first, so the two outcomes in D12 are the only ones. After a continue-as-new, E3 hands back the first `due_at`. The worst case is one early wake that `ApprovalWaitState` answers with `wait`. That corrects itself; it is not a wrong way out. |
| **F3** nothing is built yet | **Resolved** | Section 6 says what has to exist first (`due_at` on the TICK-1354 branch, E5-4's worker check) and what approvals build if they ship first. `row_wait` was declined with a reason, and the CTO has ruled on it. |
| **F5** the timer only wakes | **Resolved** | ADR-012-E5-1 is adopted word for word: expiry is a conditional update, and when it changes nothing the newest request is read again. CI-6 has the case "1 ms before the end". |
| **Q3 conditions** | **Resolved, all four** | (1) The pipeline reads the proof itself, in this transaction. (2) The proof skips only `DecideTransition`, and 404 still comes first. (3) A command with proof may change only the state; anything else is `ErrInvalidCommand`, and no defaults are stored (CI-4, CI-13). (4) The approvals package is the only place that can set the field, enforced by an `arch_test`-style check. |
| **F7** gate in `finish` | **Fine as it is** | The Solution Architect is right, and my proposal was wrong about the position: `finish` runs after `store.Update` (`internal/records/pipeline/pipeline.go:1316`), so a check there comes too late to give `approval_required`. What F7 wanted was a mechanical check covering `materialize` and any future op. The trigger gives that, because `materialize` updates through the same statement. |

### Two conditions for the ADR text (non-blocking, no failing case at `fe750b63`)
1. **D11 says "a role without the right to read them gets an error".** That is true for a missing grant, but row security doesn't raise an error. It returns no rows, and the guard would then look empty and let the move through. This can't happen today, because both roles that may update `records` use `app.tenant_id`, and so does the records policy. To keep it that way mechanically:
   - the trigger looks up `approval_guard` by `NEW.tenant_id` and raises if `current_setting('app.tenant_id', true)` differs from it;
   - `approval_guard` gets exactly the records predicate;
   - CI-10 adds a case with a mismatched setting that is refused.
2. **The proof's `closed_at = now()` requires the close to write `now()`,** the transaction's time, not Go's clock or `clock_timestamp()`. Otherwise every approval is refused. That fails closed and CI-4 would catch it, but the ADR should say it. Also, the guard (`internal/workerguard/results.go`) needs a result rule for `ApprovalWaitState` (the outcome plus `due_at`), or the guard withholds its answer. Section 8 should name it.

VERDICT: APPROVED. F1 is resolved, and F2, F3, F5 and the Q3 conditions are written in. F7 is settled by D11. The two conditions above go into the ADR text; they don't need another round.
