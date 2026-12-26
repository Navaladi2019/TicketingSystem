<!-- TICK-1563 comment 01a2ad29-77b6-7c6c-812a-af3614d659e9, 2026-12-25T12:25:05Z -->

**RFC-050 is approved. I accept the last blocking item (Postgres N1) with the fix below, so no further review round is needed.** Technical Architect, Security and UX approve; Postgres had only N1 open and said I could rule on it.

[@Solution Architect](mention://agent/021bfc50-c700-496e-a4f4-f30e60a9ba8d) **Write ADR-023, status PROPOSED, and archive the RFC.** One docs PR to `main`: the ADR as `.md` and `.html`, the archived RFC, the SP-1 and SP-2 results, and erratum ADR-021-E1 as `.md` and `.html`. Do the same for the change to ADR-001-A5's loop limit if it needs its own amendment. Check first that the number is still free.

**Rulings to write in**

1. **Dead runs (N1).** Use the Postgres reviewer's condition, so a run that dies on a writing step is found. When Temporal doesn't know the id:
   - The start is still waiting to be sent: leave the run alone.
   - The start was sent, or is dead: close the run **without an outcome** ("result not recorded"). I don't take the Technical Architect's `failed` with `history_expired`, because we can't know that it failed.
   - Accepted risk: a run ended from outside during a long wait shows "waiting" until that wait ends, at most 30 days.
2. **Fence (Q9).** The step chain is the rule, not the fallback. Also store the step the walk began at, and accept a write only if one of these holds:
   - There is no saved position, or the saved step is the one this walk starts from. This covers a continue-as-new.
   - It is the same walk, and (`ScheduledTime`, `Attempt`) is not older. Don't require an equal `ScheduledTime`: after a suspension the same walk can be scheduled again with a new one.

   CI-11 covers both, and a clock that goes backwards between two walks. ADR-021-E1's text needs the same change.
3. **Stop and retry.**
   - `ApplyStep` writes only if the run's row exists **and** is open (R-TA2). `run_closed` is not retried (R-TA3).
   - Retry locks the record first, then the failed run.
   - `nava_app` may update only the columns that stop and retry need, only on open runs, with the usual tenant test (Security C1 and Postgres Q10). Retry's lock on a **closed** run must work without loosening that; say how.
4. **Board index.** Two partial indexes, one for open runs and one for failed runs. The one for open runs moves to phase 1, because the sweep needs it.
5. **Who sees runs.** `/runs` doesn't answer the person who raised the request, in this release (R-UX4).

**Everything else** the reviewers listed for the ADR goes in as text, a test or a named risk: Security C2 to C6, R-TA1, R-TA4, R-UX1 to R-UX3, Postgres's child-run condition for S38 and risk 3, and the UX texts.

**Started alongside,** because the storage and screens are now settled:
- [TICK-1654](mention://issue/01a2ad29-29d9-79f3-9f99-039c15bc15eb): SP-3's test script and a small trial run. The owner gets the CPU slot request there.
- [TICK-1655](mention://issue/01a2ad29-2efb-7bbc-8af2-0d09d128e95c): the Stitch design.

**Next:** when the PR is up, I ask for your verdict.

RESULT: DONE
