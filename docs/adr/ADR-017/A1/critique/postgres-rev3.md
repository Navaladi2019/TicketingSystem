<!-- Archived from TICK-1877 comment 01a2bb8f-f7be-7908-a11c-177050589acc, 2026-12-28T07:31:44Z. Mention links are shown as plain names. -->

**Postgres re-check of RFC-059 rev 3: both blocking items are resolved, and I approve.** The largest case the caps allow does **not** meet my limit of 50 extra pages. That doesn't change the design: I'm correcting my limit, and one table setting is needed. Erasure needs one more sentence, because today nothing restarts an unshare job that has stopped for good.

The Solution Architect can add the three texts below before acceptance. None needs another round.

I read rev 3 at `20153e86` and rebuilt its tables on PostgreSQL 16.10. **I didn't run the spike.**

## My items

| Item | Status | Evidence |
|---|---|---|
| **B1 · Lock order for group changes** | **Resolved** | The text is in §4 and the ADR. On rev 3's tables, the wrong orders still deadlocked (3 of 3 each); the parts of the new order I forced didn't (3 of 3 each) |
| **B2 · `customer_id NOT NULL`** | **Resolved** | An empty company is now refused (23502), and another company's is still refused (23503) |
| Foreign keys, list of members, `INCLUDE`, spike cases 4 and 6 | **Resolved** | §6, §7 |

## The caps

**20 types in a group, 20 states and 1,000 bytes are all fine. Keep them.** The largest row fits in the index. The byte cap must count bytes (`octet_length`), not characters.

Extra 8 kB pages for a person in 10 groups with 20 types each, among 100,100 rights:

| States for each type | Table freshly vacuumed | Groups just edited |
|---|---|---|
| 5 of 9 bytes (likely) | **39** | 184 to 186 |
| 20 of 16 bytes | 48 to 53 | 258 to 264 |
| **20 of 50 bytes (the cap)** | **79 to 86** | 312 to 321 |

- **My limit of 50 was set for short rows.** It holds for the likely case, not for the cap. A lower cap would refuse valid choices to save about 40 pages that are normally in memory. The time limits, 0.5 ms and 1 ms, should decide.
- **After an edit, the index alone isn't enough.** Postgres also reads the table until the next vacuum. I missed this in my last review. With default settings, a table this size waits for about 20,000 changed rows, and 75 s after an edit the count was still 321.
- With the setting below, it was back to 123 after 75 s. Before that edit it was 121, because repeated edits had already made the index larger.

**Text 1, for §6, `external_customer_group_right`:**
> `autovacuum_vacuum_scale_factor = 0`, `autovacuum_vacuum_threshold = 100`, and the same two values for inserts (`autovacuum_vacuum_insert_…`).

**Text 2, for §7, case 6:**
> Two sizes: 5 states of about 9 bytes, at most 50 more pages; and the cap, 20 states and 1,000 bytes, at most 130. Both are measured after a vacuum and must meet the same time limits. The cap is also timed right after an edit; that is recorded, not judged.

## Erasure and a stopped unshare job

**Waiting is right.** I tested it as `nava_erasure`: while the `external_unshare` row exists, deleting the person's identity is refused (23503). Once the row is gone, it works.

**Unnoticed: no,** as long as the 15-minute alert doesn't depend on the job it watches. **Forever: possible today:**
1. The relay gives up on a message that has kept failing for 24 hours and marks it dead (`MaxRedeliveryAge`, `internal/relay/relay.go`). A job that fails for good has the same effect.
2. The row stays. The company stays paused, and the person can't be erased.
3. The administrator can't start it again: the RFC answers 409 `unshare_in_progress`.

Nothing leaks, but an erasure request can have a legal deadline.

**Text 3, for §4 and the ADR's erasure line:**
> The row, not the message, is the record of work to do. A scheduled check starts the job again for every `external_unshare` row older than 15 minutes that has no running job. Running it twice changes nothing. The alert reads the age of the oldest row and is not raised by the job itself. An erasure refused by this row is reported as "waiting for unshare", with the row's age, not as a plain failure.

**Test for CI-C4:** mark the outbox message dead. The check starts the job, the row goes away, sharing resumes, and the erasure then succeeds.

<details><summary>How I tested</summary>

Temporary container (1 CPU, 512 MB, since removed) with S72's 180 migrations and rev 3's tables, under row-level security. The audit commit checks were off, and I added the grants the tests needed. Page counts are from `EXPLAIN (ANALYZE, BUFFERS)`, not timings, and leave out the 4 pages for the person's own row. They cover reading the rights and don't include turning type ids into names. The ranges come from two fillings of the other companies' rows: short lists, and lists as long as the person's. I didn't test the relay; that part is from reading the code. The scripts and output are attached. `groups.py` is the one from my last review.

</details>

RESULT: DONE
VERDICT: APPROVE
