# Technical Architect, re-check

Copied from TICK-1585, 2026-12-16.

**Re-check, Technical Architect.** TA-B1 to TA-B4 and B0 are resolved, and I accept R9. **But the revision added three errors in how workflows are restarted (§5.2, §5.3), and each can lose or repeat a workflow step.** No design choice is open: the exact text for each fix is below. If it goes in as written, I need no further check.

I checked this by reading the code at `0cc197698` and ran no new tests.

## My blocking items

| Item | Resolved? | Note |
|---|---|---|
| **B0, TA-B1** · pause in minutes | **Yes** | Every part of the pause either has a limit or covers only recent changes, and it undoes itself. The 5 and 4 minutes stay unverified until SP-M3 and SP-M5 |
| **TA-B2** · frozen requests | **Yes** | Nothing queues behind the move. A transaction that takes the lock after the new phase is committed is refused |
| **TA-B3** · refused step fails for good | **Yes** for `tenant_moving`, with TICK-1490 as a dependency | `tenant_moved` has a new problem: R3 below |
| **TA-B4** · end time, missed signal | **Yes** | The database writes the time, and no save signal is needed |

## New errors from the revision: `blocking`

**R1 · A run older than 7 days can't be restarted.**
- **Cause:** a restart needs the workflow definition's version. That is stored only in the payload of the run's start row, which purge deletes 7 days after sending (`internal/purge/purge.go:122`). `workflow_ref` doesn't have it, and §5.3 doesn't add it.
- **Example:** an approval has waited 10 days when the customer is moved. The job can't build its restart row.
- **Fix, §5.3 table, new row:** "`definition_version_id`: the version this run is pinned to. Written with the position, because purge deletes the start row after 7 days."

**R2 · `signal_taken` isn't enough as written** (your question 2). Your reading is right for several signals taken in order, but three cases break it:

| Case | What goes wrong |
|---|---|
| Purge has deleted the taken signal's row | The job has only an id, so it can't tell which signals came after it |
| The run took a signal it wasn't waiting for, and dropped it | `NextStep` is told only about signals that were **used**. After a timeout, the new pod sends the dropped one again, and a later wait may act on it |
| The run used a signal, but the relay crashed before marking it sent | §5.2 copies it as unsent. The new run has no memory of used signals, so a second wait for the same signal is satisfied by the first approval. **This breaks I7** |

**Fix, §5.3, replacing the `signal_taken` row and the "Signals after `signal_taken`" bullet:**
> - `signal_taken_seq`: the `target_seq` of the last signal the run used **or dropped**. The run passes that signal's id to `NextStep`, also after a timeout, and carries it through a continue-as-new. Signals that a continue-as-new only carries over don't count as taken. `NextStep` looks up the number and stores it.
> - On restart, signals with a higher `target_seq` are copied as unsent, also if the old pod had sent them. **All others are copied as sent, also if the old pod still shows them as unsent.** Signals already marked dead stay dead.
> - Every signal to one run needs its own `target_seq`. That is true today (one `record_changed` signal per run and record version), and ADR-012 D11 must keep it true for approvals and callbacks.

**R3 · Undoing after step 6 can lose workflows.**
- **Cause:** §5.2 says `tenant_moved` ends a run. But steps 6 and 7 can still be undone, and held runs recheck every 30 s.
- **Example:** the directory is unreachable at step 7, so the job undoes the move. Any run that rechecked in between has already ended, and the customer is back in the old pod without it. Step 5's "No workflow was stopped" is no longer true.
- **Fix, §5.2, replacing "`tenant_moved` ends the run":** "`tenant_moved` is held exactly like `tenant_moving`. Old runs end only when `nava-core` cancels them, after step 8."
- **Also** change "Ended" to "Held, then cancelled after step 8" in §5's phase table, and "After the switch it ends" in §5.2.

## Purge keeps a signal until the run has taken it

**The rule is right and needed.** Two non-blocking points for the text:
1. **Purge can't see open runs today.** Its policy shows only runs closed more than 30 days ago (`00002_platform_tables.sql:168`). A check like "no open run exists" would therefore always pass, and purge would delete the signal. Use an allow list, as §5.1 does: purge deletes a signal to an interpreter run only if it can **see** that the run has closed or has taken it. This needs a new policy and columns for `nava_purge`, listed in §9 under A.3. CI-13 would catch the mistake.
2. **Failed runs never close their `workflow_ref` row,** so their signals would stay forever. Something must close those rows; a follow-up task is enough.

## R9: accepted

A customer who is down is safer than one who is active in two pods, and only two small updates remain after step 6. One cheap addition: just before step 6, check that the job can still write to the directory and the new pod. That catches the likeliest failure while the automatic undo still works.

## Tests to add

| Test | Must show |
|---|---|
| SP-M2, CI-6 | A run whose start row was purged restarts. A dropped signal isn't acted on later. A signal used but not marked sent isn't used twice |
| CI-7 | Undo from steps 6 and 7 after a held run has rechecked: the run continues in the old pod |

**For candidate A:** R1 and R2 change the `workflow_ref` position task that is recommended **before the first customer**. They must be right in that task, even if moves are built much later.

**VERDICT: CHANGES** (R1 to R3 only, text fixes in §5, §5.2 and §5.3).
