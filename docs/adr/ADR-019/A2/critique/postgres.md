# RFC-045: Postgres review, both rounds

Copied from TICK-1592.

---

_2026-12-16T06:22:21Z_

**Use neither the state copy nor the yes/no mark. Fill the copy only while the record is finished.** It is as safe as the RFC's copy and writes far less. 100 is a good starting limit, with one exception (objection 1). The proposed test would not settle the choice; a corrected one is below.

**How I checked:** throwaway PostgreSQL 16.10, 1 CPU, 20,000 tickets on one organization, about 5 links per ticket. I counted rows and log volume, **not time**. Scripts are attached.

### Blocking

**1. The limit of 100 brings back the owner's bug.**
- **Scenario:** a ticket gets 150 `rel` links, then its organization link, then closes. In my check the organization link's copy stayed **empty**. With 1,001 such tickets, all closed, "Close account" is refused.
- **Why it lasts:** all link types share the 100, and copies are only filled on insert. Closing the ticket again, or removing links, never fills an empty one.
- **Fix:** where a record can have only one link of a type (`single_target`, `single_source`), always fill the copy and don't count it. That adds at most one row per link type and end. When a record finishes, also fill empty copies up to 100. With this fix, the same ticket's copy was filled.
- **What remains:** many-to-many types, so `AR-TICK-1592-02` should say only that.

**2. The options leave out the best one: a finished-only copy.** It holds the state if that state is in `finished_states`; otherwise it is empty. Empty still means "read the record", and the query is unchanged.

| | State copy (RFC) | Finished-only copy |
|---|---|---|
| Link rows rewritten, 2,000 tickets through 5 states | 50,000 | **20,000** |
| Write-ahead log for that (3.7 MB without triggers) | 70 MB | **39 MB** |
| Organization with 20,000 links goes `active` → `suspended` | 100 rows | **0 rows** |
| Linking two unfinished records | Locks both | **No extra lock** |
| Wrong copies, 8 clients | 0 in 8 runs (RFC's check) | 0 in 5 runs; 2 to 5 in each of 3 runs without the lock |
| State **removed** from the list | Nothing to do | Nothing to do: the query uses the current list |
| State **added** to the list, or first publish | Nothing to do | Background fill. Until it ends: the right answer or "too many", never wrongly allowed |
| "More than 1,000 unfinished, but none awaiting approval" | Exact | "Too many" |

- **Cost:** one small table, `(tenant_id, entity_definition_id, state)`, written at publish and read by the triggers, plus the fill. The fill takes the same record lock as the insert trigger. T-3 changes to match.
- **The yes/no mark can go.** It needs conditions refused during its refill, and this doesn't.
- **What would change my mind:** a first-release need for the last row of the table.

**3. The test can't choose between the options.**
- It never measures the yes/no mark.
- "If 6 misses, use the yes/no mark" doesn't follow. When a ticket closes, both rewrite the same link rows, so both would miss.
- A 50 ms pass mark can't separate them either. In SP-2, single repeats of a state change ranged from 14 to 38 ms.

### Corrected test

Run it as `nava_worker` with row security on, and restore the data before each repeat. Alternate the variants; in SP-2 the cells without the trigger always ran last.

| Cell | Change |
|---|---|
| 1, 2, 3, 9 | Keep, on the finished-only copy |
| 4 | Run with 1, 3 and 10 finished states. Each adds an index lookup per middle record: about 12,000 lookups at 10, so I expect that one to miss. The largest that passes caps the list |
| 5 | Run with default and proposed cleanup, and again with an old transaction left open, which stops dead entries being removed. The 1,001 limit doesn't bound dead entries |
| 6 | Full life of a ticket (5 changes), 3 and 20 links, all on the large organization, 8 clients. Variants: no triggers, state copy, finished-only. Report p95, log bytes and rows per change. **Pass:** finished-only p95 ≤ 50 ms, scored separately for the finishing change |
| 7 | The record **finishes**, including filling empty copies, right after a checkpoint. Limits 100 and 50 only; no outcome uses 500 |
| 8 | Drop. Nothing depends on it |
| **10, new** | 1,001 closed tickets with 150 other links each, organization link added last. **Pass:** allowed, p95 ≤ 50 ms |
| **11, new** | Fill after adding a state that 1,000,000 linked tickets are in. Report its duration and the p95 of ordinary saves meanwhile |

**Decision rule:** finished-only stays if 6 passes. If its finishing change misses, the state copy and yes/no mark would miss too, so the RFC comes back. The one-hour estimate needs redoing.

### Non-blocking
- **100:** lowering or raising it later changes one function and rewrites no data, so starting there is low risk.
- **Cleanup:** start `record_links` at `autovacuum_vacuum_scale_factor = 0.01`. At SP-2's roughly 1.7 million links, cleanup then starts at about 17,000 dead rows instead of 330,000 (calculated). Cell 5 confirms or changes it.
- **Migration order:** create both triggers in one transaction, **after** the indexes are built. In step 1 the triggers' lookups have no index of their own yet. An insert trigger without the state trigger would leave wrong copies.

### Confirmed
- **Row security doesn't break the index path.** All five ranges stayed index conditions under forced row security: 19 pages with 20,000 closed tickets, against 17 without it. The RFC's check hadn't covered this.
- **6 to 8 index entries per rewritten link is right.** None of the 50,000 rewrites could use the cheaper in-place update.
- **Not covered by anyone yet:** the limit of 100 under concurrent changes. My runs reached only 29 links per end, so T-4 must go past 100.

RESULT: DONE
VERDICT: CHANGES

---

_2026-12-16T06:52:37Z_

**My items 1 to 3 are resolved, but revision 2 adds one wrong refusal that blocks. One sentence fixes it.** The speed test needs five small edits before it can run, and 2 hours is too short: ask for **3 hours**.

I ran no speed test. I checked plans and locks on a throwaway PostgreSQL 16.10 with the Solution Architect's script.

## My items

| Item | Verdict |
|---|---|
| 1. Limit of 100 | `confirmed` Resolved. Single links aren't counted, and finishing fills empty copies |
| 2. Finished-only copy, with `code` and `listed` | `confirmed` Resolved. A number never changes meaning, and publishes give them out one at a time, so "newer than this version knows" misses none. It also needs fewer index lookups than names: two per record, however long the list is |
| 3. Speed test | Right cells and decision rule. Edits below. I agree with leaving the state copy out of cell 6 |

## Blocking, caused by the revision

**Cell 4 caps how many matching numbers a condition looks up, and answers "too many" past the cap.**
- **Scenario:** the cap comes out at 10. A condition asks for "at least one finished related record". `relates_to` reaches every type, and five types with three finished states each make 15 numbers. A record with **3 links** is then refused, although A1 answers it exactly.
- It also contradicts T-6, which says copies never make an answer worse.
- **Fix, in cell 4 and A2-5:** "Past the cap, the copies aren't used: every link is read, with A1's limits." Add this case to T-6.

With that sentence in, this is resolved and I don't need to see it again.

## Non-blocking

**1. The fill can still deadlock with an action that unlinks.** I reproduced it 3 of 3 times. The action removes one link and then finishes its record, while the fill holds that record's other link. PostgreSQL stopped the fill twice and the **user's action** once. No data is wrong.
- **Fix:** the fill also locks link rows with `SKIP LOCKED`, and updates only the rows it got. A skipped link stays empty, which is safe. The fill then never waits for a record or link row. I haven't tested this fix.
- Add the case to T-13.

**2. Say how the fill pages.** The real `records_list_state` is ordered by `updated_at`, then `id`; the check's copy left out `updated_at`.
- Page by `(updated_at, id)`, oldest first: 5 index pages per 200 records in my check. A record edited meanwhile moves ahead and is still seen.
- Paging by `id` used the primary key instead, and read past 300,000 records of another type to finish its last batch.

## Edits before the speed test runs

| Cell | Edit |
|---|---|
| Setup | SP-2's large tenant has only 400,000 records, so the big organization needs about **1,000,000 new tickets**, not only links. Cell 4 can reuse them. Cell 6 needs about 20,000 tickets each with 3 and 20 links |
| 4 | Use the fallback above past the cap |
| 5 | Closing 10,000 tickets may not trigger the proposed cleanup: 1% of about 2.7 million links is 27,000 dead rows. So close **27,000**, the most that setting lets build up. Measure before cleanup, after a manual `VACUUM`, and with an old transaction open. **The setting passes if later calls before cleanup are ≤ 50 ms** |
| 7 | A record finishes only once, so alternate finishing and reopening, with a checkpoint before each finish. Score only the finishes, at least 60 per repeat |
| 11 | Page as above. Aim half of the ordinary saves at tickets being filled, and report deadlocks |

## Time: 3 hours, 8 cores, on mains

| Part | RFC, minutes | Mine, minutes | Why |
|---|---|---|---|
| Timed cells | 18 | 25 | 18 is right; cell 7's checkpoints add to it (guess) |
| Set up and load | 45 | 45 | Guess, kept |
| Restores | 25 (12) | 45 (about 22) | Cells 5, 6, 7, 9 and 11 all change data. The 2 minutes each is still a guess |
| Preparing cell 5 | 0 | 10 | Guess: 27,000 closes before each measurement |
| Cell 11 | 20 | 30 | Its own stop limit |
| **Total** | **about 110** | **about 155** | |

The remaining 25 minutes allow one fix and rerun in the same slot.

**CTO:** you can ask for the slot once the edits are in the RFC. The scripts and a check at 20,000 records should be finished **before** the slot starts.

RESULT: DONE
VERDICT: CHANGES
