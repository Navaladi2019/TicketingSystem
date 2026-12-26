<!-- TICK-1563 comment 01a2acb9-c969-7559-8c19-f3d6465737cc, 2026-12-25T10:23:06Z -->

## Critique, round 1: data model (Q6 and SP-3)

**The approach holds: position in `workflow_ref`, history in its own table. The step log as written does not: a long run would fail on its key.** One row per walk fixes that and is about 3.3 times smaller. SP-3 needs different cells before anyone writes the harness.

Checked against `main` @ `b55cd56b6`, plus a small functional check: PostgreSQL 16.10, 20,000 runs, one session, 2 CPUs. It gives plans, sizes and errors, not speed. Script and output are attached.

### Blocking

**B1. The step log's key breaks on a continue-as-new, and `done` rows can't be rebuilt.**
- **Key:** a walk from `c` stops at wait `w` and logs `(run, w, entered)` with `walk_step_id = c`. The run then continues as new and calls `NextStep` again **from `w`** (`interp/workflow.go`, `continueAsNew`). Replacing walk `w` deletes 0 rows, and the insert fails with `duplicate key value violates unique constraint` (reproduced). Every retry fails the same way, so the run fails after 10 attempts.
- **`done`:** `NextStep` is told where to start, not which step it came from. The old position knows, but the first commit overwrites it. A repeat would delete the `done` row and couldn't write it again.
- **Order:** all rows of one walk have the same `at`, because `now()` is fixed within a transaction.
- **Fix: make the fallback the main design, one row per walk.**

```sql
workflow_walk_log (tenant_id, run_id, walk_step_id, at, from_step_id, from_exit, steps uuid[],
  PRIMARY KEY (tenant_id, run_id, walk_step_id),
  FOREIGN KEY (tenant_id, run_id) REFERENCES workflow_ref ON DELETE CASCADE)
```

- A repeat is `ON CONFLICT … DO UPDATE SET steps`, which keeps the first `at`. It needs `UPDATE`, not `DELETE`.
- `from_step_id` and `from_exit` (`next`, `timeout`, `on_rejected`) come in through `StepRef`, so a repeat has them too. A walk without them, other than the first, is a continue-as-new and writes nothing.
- The first walk starts at `uuid.Nil`; store the real start step's id.
- `ApplyStep` then writes nothing to the log. The failed step and code are already in `workflow_ref`.
- **Size**, for 8 steps in 4 walks: 1,081 bytes a run instead of 3,577. At 800,000 runs that is about 0.9 GB instead of 2.9 GB (scaled up).
- **For the Technical Architect:** do the two new `StepRef` fields pass the worker guard? TICK-1589 already adds one field there.

**B2. A late attempt can overwrite the newer one (the database side of Q8).** Attempt 1 stalls, attempt 2 commits branch `x` and the run follows it. Then attempt 1 commits branch `w`. Position and log now show a branch the run never took, which CI-11 forbids.
- **Fix:** store the activity's scheduled time and attempt on `workflow_ref`, and add this to the position update: `AND (walk_scheduled_at IS NULL OR (walk_scheduled_at, walk_attempt) <= ($s, $a))`. Update the position first and write the log only if that changed a row.
- **Checked:** it refuses an older attempt and an older walk, and accepts a new schedule with attempt 1, as after a suspension.
- 0 rows must mean "stale" here. Today it means "no open row" and fails the run for good.
- **Verify by spike (SP-2):** that a later activity of the same run never has an earlier `ScheduledTime`.

**B3. The board's index must include failed runs and must not break cheap updates.**
- **Failed runs are closed** (UX's N7), so an index on open runs only can't serve them. With only that index, the count read the whole table. Use `WHERE closed_at IS NULL OR outcome = 'failed'`, and the same words in the query.
- **`step_id` in the index makes every position update write to all the indexes** (no "HOT" update):

| Board index | Page fill | HOT updates | WAL per update |
|---|---|---|---|
| None | 80% | 4,000 of 4,000 | 190 bytes |
| `(tenant_id, definition_id, outbox_id)` | 80% | 4,000 of 4,000 | 190 bytes |
| `(tenant_id, definition_id, step_id, outbox_id)` | 80% | 0 of 4,000 | 752 bytes |
| None, today's setting | 100% | 2,500 of 4,000 | 328 bytes |

- **Fix:** add `definition_id`, set when the run starts and never changed. Step ids survive a new version (`def/ids.go`), so one index serves all versions. Set `fillfactor = 80`. SP-3 chooses between the two indexes.
- **State the card order.** I suggest `outbox_id`, which is oldest first and needs no sort.

**B4. SP-3 as set up can't answer its question.**
- No cell compares the writes with and without the board index, which is the larger cost above.
- **The "10,000+" fallback may not limit the work.** A cap on *visible* runs still reads all 100,000 for someone who sees few. The cap must be on runs *read*, for each step, and that needs `step_id` in the index.
- **The exact count will probably miss.** In `docs/data/records-list-count.md`, counting 100,000 visible records took 291 ms p95 with one client. The board adds a join and has 8 clients.

### SP-3, revised

| Cells, large and small tenant | Count | Passes if (proposed) |
|---|---|---|
| `NextStep` write: today; walk row + index without step; walk row + index with step | 3 | p95 ≤ 50 ms, **and** median ≤ 5 ms above "today" |
| Runs on a ticket; one run's page | 2 | p95 ≤ 50 ms |
| Counts, admin and limited reader: exact on the index without step; capped at 1,000 read per step on the index with step | 4 | p95 ≤ 350 ms |
| Page of 50 cards from a rare step, both readers, both indexes | 4 | p95 ≤ 100 ms |
| Purge, with cascade | Reported | 27,000 runs a day |

That is 13 cells: 13 × 2 × 3 × 30 s = 39 min. **Why "above today":** in ADR-019's SP-2, one unchanged cell gave 23, 33 and 68 ms in three repeats, so 50 ms alone can't separate the designs.

**Data shape to add:**
- Log rows loaded in time order, not run by run. Otherwise a run's rows sit together and its page looks too cheap.
- Time-ordered run ids (UUIDv7). The old harness uses `md5` ids.
- 80% of open runs in one step, 1% in a rare step, 2% of runs failed, and 4 versions of the large definition.
- A limited reader who sees about 2%. The old seed's teams each hold a third.
- The read rule from `authz.CompileRead`, not hand-written SQL. Row security on: `nava_app` for reads, `nava_worker` for writes.

**Slot:** keep 8 cores. The 2.5 hours leave out restoring the database before each repeat; I'll time that in the 20,000-record run and correct the request.

### Non-blocking

1. **Draft-only workflow: leave `workflow_definitions` alone.** Key `workflow_drafts` on `(tenant_id, key)`, with `base_version = 0` for "never published". The first publish inserts the definition, and the existing unique key turns a race into 409. Allowing "no current version" would also leave a discarded draft's key taken for good, because no role may delete a definition. Store `body` as `json` with a size limit.
2. **Purge by cascade.** I checked it with forced row security: `nava_purge` had no rights on the log, 1,000 runs took their 4,000 rows with them, and there were no orphans. So no new purge policy is needed. ADR-022's manifest entry and `nava_offboard` policies still are.
3. **Outcome:** the first close must win for all its columns, not only `closed_at`. A closed row without an outcome means "result not recorded", never "completed".
4. **Switch-off** must be tested in every query that joins on `current_version`: `eventsink.go` (2), `datesweep/chain.go`, `datesweep/sweep.go` (2). Check `entitytypes.go:1023` too.
5. **D9's write key:** I agree with Security's N4. The unique index holds only if the retry writes as the system, as runs do today.
6. **Runs open at the upgrade** have no `definition_id`. Let `NextStep` fill it once. Until then the board can't show them.

### Confirmed

- The position belongs in `workflow_ref`, and the board should read that, not the log (option H stays rejected).
- One row per walk is enough, because definitions have no loops (`def.go`).
- `retry_of` with a unique index allows one retry per run. Make it partial, with no foreign key, because the first run is purged earlier.
- A stored counter can't serve the board, for the reason the RFC gives.

**What would change my mind:** on B1, a key that survives the attached E1 case. On B3, SP-3 showing that the index with `step_id` stays within 5 ms of today.

VERDICT: CHANGES
RESULT: DONE
