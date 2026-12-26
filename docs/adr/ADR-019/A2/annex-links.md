# ADR-019-A2 annex: the links part in detail, and its speed test (set aside)

> **Set aside on 2026-12-16; don't build it, and don't run the speed test.** The owner chose option B on TICK-1583: links are postponed. The text is kept as it was reviewed and is older than ADR-019-A3. The amendment says [when it restarts, and what must be settled first](../../ADR-019-A2-unfinished-links-and-load.md#links-part-set-aside). Nothing in S81 or S82 depends on it.

This annex holds the detail behind the **links part** of [ADR-019-A2](../../ADR-019-A2-unfinished-links-and-load.md). The amendment decides; if the two differ, it wins. Codes are explained there; **p95** = 95% of calls are faster than this. **Nothing here is built unless links restart and the speed test below passes.**

## Tables and rights

**`finished_states (tenant_id, entity_definition_id, state, code, listed)`**: primary key on the first three, unique `(tenant_id, code)`, foreign key to the record type.

| tenant | type | state | code | listed |
|---|---|---|---|---|
| Acme | ticket | closed | 1 | yes |
| Acme | ticket | resolved | 2 | yes |
| Acme | site | closed | 3 | no |

- **Publishing writes it** while it holds the lock on the draft, so two publishes can't give out the same number. Taking a state off the list sets `listed` to no. A record's type never changes, so a number stays true for as long as the record is in that state.
- **`listed` decides only whether a trigger fills a copy.** What a condition skips is decided by the condition's own ontology version (A2-5).
- **Each published ontology version stores the highest `code`** given out so far. If it is empty, no copy is skipped for that version.
- **The index lookups don't grow with the list.** There are two per record looked from (empty copies, and numbers newer than the version knows), plus one for each number that can match, up to the cap.

| Table | `nava_app` | `nava_worker` |
|---|---|---|
| `record_links` | adds update on `source_code`, `target_code` only | the same |
| `finished_states` | select, insert, update of `listed` only | select |

**Policies:** `record_links` needs **select and update** policies for **both** roles. Without the select policy an update changes nothing and reports success. The trigger can't see that; only A2-T4 can. `finished_states` has forced row security and one policy per command.

**Audit:** copies and `finished_states` are derived data, exempt like the `px_*` columns. The ontology publish itself is audited.

## Indexes on `record_links` (changes annex section 1 of ADR-019)

| Index | Change |
|---|---|
| `record_links_source_type` (unique), `…_relates_to_pair`, `…_single_source`, `…_single_target` | None |
| `record_links_target_type` | Becomes `record_links_from_target (tenant_id, target_record_id, link_type, source_code, source_record_id)` |
| `record_links_from_source (tenant_id, source_record_id, link_type, target_code, target_record_id)` | New |
| `record_links_own_source (tenant_id, source_record_id) WHERE source_code IS NOT NULL` | New: finds the copies to update |
| `record_links_own_target (tenant_id, target_record_id) WHERE target_code IS NOT NULL` | New: the same, other end |

**Migration order:** columns and `finished_states` in step 1. The **eight** indexes in step 2. Both triggers, with their grants and policies, in **one** transaction in step 3, after the indexes exist. Until then copies are empty.

**Cleanup:** `autovacuum_vacuum_scale_factor = 0.01` on `record_links`. Dead entries are then removed after about 1% of the table has changed, which is 27,000 rows at 2.7 million links. Cell 5 confirms or changes it.

## What a state change costs

Changing a copy rewrites the link row and adds an entry to 6 to 8 indexes. **Time isn't measured.**

| Change | Link rows updated |
|---|---|
| Ticket with 3 links moves between unfinished states | 0 |
| Ticket with 3 links finishes, or is reopened | 3 |
| Record with 10,000 links moves between unfinished states | 0 |
| Record with 10,000 links finishes, or is reopened | About 100 per end, plus one for each single-link type |
| Any save that keeps the state | 0, and no extra work |

## Two things at once

| What happens together | Result |
|---|---|
| A finished ticket is reopened while a link to it is added | The reopening waits for the link, then empties its copy |
| A ticket finishes before a link added at the same moment is committed | Neither sees the other. The copy stays empty |
| Both ends of one link finish | Each fills its own column. The second waits for the row, then keeps the first one's value |
| Two records joined by several links finish | Both take the links in id order, so there is no deadlock |
| Two actions each link to the other's record | No deadlock, because steps 2 and 4 don't conflict |
| Two actions each **unlink** from the other's record | Can deadlock (`AR-TICK-1592-04`) |
| An action unlinks and then finishes its record, while the fill works on the same records | No deadlock: the fill skips every record or link row that it can't lock at once |
| A ticket is reopened while its account is being closed | **Neither waits.** The condition is true when it's read, as A1-5 already accepts (`AR-TICK-1592-01`) |
| A trigger reads the list while a publish changes it | It doesn't wait. It uses the last committed list. At worst a copy stays empty, or is filled for a state just taken off, which is still exact |
| *Only if a "create" edit is ever added:* a new and an existing record both want one record's only parent slot, with the same assignee and state | Deadlock, 3 of 3 runs by the Technical Architect. Acceptable, because one of the two must be refused anyway |

The wait in `internal/workerguard/cause.go:128` uses `FOR SHARE`, which still conflicts with `FOR NO KEY UPDATE`, as it must.

## When an administrator changes the list

| Event | Links touched | What conditions answer |
|---|---|---|
| A state is **taken off** the list | None | Right at once, or "too many". Its copies stay, and are now candidates |
| A state is **added**, or a type gets its first list | The fill writes the empty copies | Until it ends: the right answer or "too many". Never wrongly allowed |
| A workflow's `action` step is pinned to an older version (D9) | None | It uses that version's list and highest number |
| An old server adds a link during the upgrade | The trigger runs in the database | The copy is right or empty |

**The fill job**
- **Start:** the publish transaction writes an outbox row (I6) when a state becomes listed. It runs as a worker job, as `internal/schemabackfill` does, so it starts after the publish is committed. At a tenant's first publish after S84 ships, every state already on a list counts as newly listed.
- **Pages:** it reads that type's records in that state by `(updated_at, id)`, **oldest first**, from the existing index `records_list_state`, 200 at a time, one transaction each. A record edited meanwhile moves ahead and is still seen. Paging by `id` used the primary key instead and read past 300,000 records of another type (Postgres review).
- **Locks:** the records in id order, `FOR SHARE SKIP LOCKED`. Then **all** their link rows in id order, `FOR NO KEY UPDATE SKIP LOCKED`. It updates only the rows it got, so it waits for no record and no link row.
- **End:** it goes over skipped records and links again, up to five passes. What is still held then stays empty. Running it twice changes nothing (I7). An operator can start it again for one tenant.
- **Rights:** it runs as `nava_worker` inside the tenant's transaction, under row security, through the same checked code as the trigger (A2-11). That code takes "skip" as a setting that only the fill uses. No `FORCE` is lifted and no table is locked.
- **Old `relates_to` links** are filled the same way when a tenant first publishes a list.

## Tested, without timing

A throwaway PostgreSQL 16.10, forced row security, whole-number ids. Scripts and output are in `spikes/`, next to this file.

| Check | Result |
|---|---|
| **Both reviewers' fill case,** fill waits for link rows | **Deadlock, 3 of 3** |
| **The same, fill uses `SKIP LOCKED`** | **0 of 9** |
| With `SKIP LOCKED`: removing the other link; and the fill first | 0 of 3 each. 0 wrong copies in every run |
| 8 clients mixing state changes, links, unlinks, list changes and fills, 3 runs each way | Fill waits: 7 deadlocks. Fill skips: 0. No wrong copy in either. The script runs two fill pages in one transaction and several fills at once, which the design doesn't do, so the 7 says nothing about how often it would happen |
| Fill by `(updated_at, id)`: 1,000 records in pages of 200, one edited meanwhile | All 1,000 copies filled, in 5 pages, from `records_list_state` |
| 11 other two-session cases, 3 rounds each, with the revision 2 script | 0 deadlocks, 0 wrong copies |
| A link added to a finished ticket while it's reopened, **without** the lock | Wrong copy, 3 of 3. So this works as a fixed CI test |
| Both ends of one link reopened at once (Technical Architect) | State trigger waits: 0 of 3 wrong. State trigger skips: wrong copy, 3 of 3. This is A2-T4 (c) |
| "No unfinished ticket" with 20,000 finished | 8 index pages read, and no record |
| An organization with 20,001 links finishes | 100 link rows updated |
| Security: two tenants with the same record ids and numbers | No path between them |

## Speed test

**Not run.** The owner cancelled its preparation when links were postponed. At a restart it needs a CPU slot from the owner. Label: `Design spike`. It decides whether this design is fast enough. It doesn't decide correctness.

**Before the slot starts:** the scripts are finished, and have run once on 20,000 records.

**Setup:** SP-2's data and harness (800,000 records). Its large tenant has only 400,000, so also load one organization with about **1,000,000 new tickets**, linked to it. Cell 4 can reuse them. Cell 6 needs about 20,000 tickets with 3 links each and 20,000 with 20. Cell 10 needs its own records. Run as `nava_worker` with row security on, except the reader's cells, which run as `nava_app`. Restore the data before each repeat and alternate the variants. Three repeats.

| # | Cell | Clients | Pass |
|---|---|---|---|
| 1 | 1,000,000 finished, none unfinished: workflow, and reader | 1 | Allowed; p95 ≤ 50 ms |
| 2 | The same with one unfinished | 1 | Found; p95 ≤ 50 ms |
| 3 | 1,001 unfinished among 1,000,000 | 1 | "Too many"; p95 ≤ 50 ms |
| 4 | Two levels: 1,000 middle records with 1,000 finished links each, with 0, 3 and 10 numbers that can match | 1 | Exact; p95 ≤ 50 ms. The largest that passes becomes the cap in A2-5. Past the cap, the copies aren't used: every link is read, with A1's limits |
| 5 | Right after closing **27,000** tickets, the most the proposed cleanup lets build up. Measured before cleanup, after a manual `VACUUM`, and with an old transaction left open | 1 | First call reported. The setting passes if later calls **before cleanup** have p95 ≤ 50 ms. The open transaction is reported |
| 6 | A ticket's full life, 5 changes, with 3 and with 20 links, all on the large organization, with and without the triggers | 8 | p95 ≤ 50 ms with them, **and** the finishing change scored by itself. Log bytes and rows per change reported |
| 7 | A record with 10,000 links: finishing and reopening in turn, with a checkpoint before each finish. Empty copies included. Limits 100 and 50 | 1 | Only the finishes are scored, at least 60 per repeat; p95 ≤ 50 ms. The limit becomes 100, or 50 if 100 misses |
| 9 | 8 clients run actions that change state **and** add a ticket to one organization, while a ninth edits it | 8 + 1 | p95 ≤ 50 ms. Longest wait, deadlocks and empty copies reported |
| 10 | 1,001 finished tickets with 150 other links each, the organization link added last | 1 | Allowed; p95 ≤ 50 ms |
| 11 | Fill, paging as above, after adding a state that 1,000,000 linked tickets are in, once. **Half of the ordinary saves hit tickets being filled** | 8 saving | Duration, deadlocks, and p95 of the ordinary saves, reported |

There is no cell 8; the Postgres review dropped it.

**Decision rule**
- **Cell 6 passes:** the design stays.
- **Cell 6's finishing change misses, cell 7 misses at both limits, or cell 4 misses with 0 numbers:** the links part comes back for a new design, and S83 keeps waiting.
- **Cells 1, 2, 3, 5, 9 or 10 miss:** fix the query, the locks or the cleanup setting in the same task and slot.

**Time: 3 hours, 8 cores, laptop on mains** (the Postgres review's estimate)

| Part | Minutes | Basis |
|---|---|---|
| Timed cells | 25 | 18 calculated from SP-2's settings; the rest, for cell 7's checkpoints, is a guess |
| Set up and load | 45 | Guess |
| Restoring the data, about 22 times | 45 | Guess, 2 minutes each |
| Preparing cell 5 | 10 | Guess |
| Cell 11 | 30 | Its stop limit; report how far it got |
| **Total** | **about 155** | The remaining 25 allow one fix and rerun |
