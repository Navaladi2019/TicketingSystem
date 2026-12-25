<!-- TICK-1563 comment 01a2ad27-8abf-7cda-b6cb-0e8bbd9a795f, 2026-12-25T12:22:59Z -->

## Re-check, revision 1: data model

**B1 to B4 are resolved, and stop (D11) is safe in the database. One new blocking item: the hourly sweep misses some dead runs for good.** The fix is one condition, written out below, so you can rule on it without another review.

I ran a small functional check on PostgreSQL 16.10 (20,000 runs, not a benchmark). Script and output are attached.

### My round 1 items

| Item | Result |
|---|---|
| **B1** · log key | **Resolved.** I walked the "when a row is written" table through a repeat, a continue-as-new and a retry. Each gives one row per walk |
| **B2** · late attempt | **Resolved,** if Q9 confirms `ScheduledTime`. If the fallback is used, it must also accept a continue-as-new, where the saved step **is** the step the walk starts at |
| **B3** · board index | **Resolved.** I'd now change my own index condition: see risk 1 |
| **B4** · SP-3 | **Resolved,** with the two corrections below |

### Blocking, new part

**N1. The sweep never finds a run that died on a writing step (D7).**
- **Mechanism:** it takes open rows "with no saved position, or whose wait ended over an hour ago". A run on `update_record` has a position and **no wait**, so neither half matches.
- **Fails when:** the database is down long enough for `ApplyStep` to use up its attempts, and then the closing activity fails too. TICK-1589 allows for that case. The same happens if an operator terminates the run at that step. The run shows "running" for good and is never purged. R8's "up to 30 days" is wrong for it.
- **Checked:** for such a row, the RFC's condition finds 0 rows and this one finds 1:

```sql
closed_at IS NULL AND COALESCE(wait_until, walk_scheduled_at, created_at) < now() - interval '1 hour'
```

- **Also say what "Temporal doesn't know this id" means.** If the start row is still waiting to be sent, leave the run alone. Otherwise close it without an outcome ("result not recorded").
- **Test:** add both cases to CI-14.
- **What would change my mind:** another path that closes such a run.

### Q10: stop, in the database

**Safe as written.** I ran both orders in two sessions:
- **Step first:** stop waited, and finished only after the step's commit. The write stands.
- **Stop first:** the step waited, then found no open row. No write.

`FOR SHARE` is the right lock, because `FOR KEY SHARE` wouldn't block the stop. Four additions to the text, none blocking:

1. **Retry must lock the record first, then the failed run.** D9 checks the run "under its lock", and the start then locks the record. A late `ApplyStep` takes them the other way round. I reproduced `deadlock detected`. Nothing is corrupted, but the admin gets an error.
2. **Child runs:** lock the parent, then look for its children in a **second** statement. Whatever starts a child must first read the parent `FOR SHARE` and refuse if it is closed. Otherwise a child that is just starting survives the stop. No child runs exist yet, so make this an acceptance condition of S38.
3. **Rights:** `nava_app` can't update `closed_at` or `outcome` today. Grant those columns, with a policy that also requires `closed_at IS NULL`, so the API can never reopen or change a closed run. TICK-1345's `signal_seq` update fits the same policy.
4. **The closed check** belongs right after the record lock, and before the write.

### SP-3: 15 cells

**The count, the 45 minutes and the data shape are right.** Two corrections:

1. **The failed-run cells can't run "on the index chosen for the counts above",** because the choice is made after the run. With the separate index in risk 1, they are the same for both choices, so there are still 15 cells.
2. **A capped count can mislead the limited reader.** It reads 1,000 runs, of which they may see 20. SP-3 should also report how many of the read runs were visible. The screen must say "not all counted", not "20+".

I agree that `ApplyStep`'s new read needs no timed cell. I'll report its plan, pages and WAL from the 20,000-record run, because `FOR SHARE` also writes to the row. **About 3 hours** stays an estimate until that run.

### Risks to record (parts already reviewed, not blocking)

1. **Use two partial indexes instead of one with `OR`.** With the RFC's index, counting 400 failed runs also read the 6,000 open ones: 721 pages instead of 405.
   - **Open runs:** `WHERE closed_at IS NULL`; SP-3 still chooses with or without `step_id`.
   - **Failed runs:** `(tenant_id, definition_id, outbox_id) WHERE outcome = 'failed'`.
   - A run is in at most one of them, so the number of entries stays the same. I also tried `outcome` inside the key, but then the cards need a sort.
2. **The index on open runs is needed in phase 1,** not phase 3. The sweep needs it, or it reads all of a tenant's runs every hour.
3. **Runs open at the upgrade** get their first log row in the middle. If the first row doesn't start at the start step and the run isn't a retry, the page should say "earlier steps not recorded".

### The other new decisions
- **D12:** reading the result from the saved `end` step works, because the position includes that step. No new column is needed.
- **D13 to D15:** nothing to add from the data side.
- **ADR-021-E1:** correct as proposed.

VERDICT: CHANGES (N1 only)
RESULT: DONE
