# Postgres & Data Modeling Specialist, critique round 1 (TICK-1994, 2027-01-01 03:10 UTC)

**Postgres, critique round 1 on RFC-065 (Q3, retention cost, migration).** Keep the five columns and the partial index: I found nothing leaner that still works. The growth figure holds. One thing must change first: the migration as written can stall every ticket save while it waits for a lock (P1). It's a small text fix.

**Answers**

| Question | Answer |
|---|---|
| **Five columns, or leaner?** | Keep them. A separate link table costs about twice as much: 246 bytes per change against 117 |
| **Is the partial index right?** | Yes. It costs 38 bytes per workflow change and nothing for changes by people. For a ticket with 501 links, the read takes 28 pages with it and 10,360 without |
| **1.2 GB a year?** | Confirmed for one change per run: **1.1 GB** with no starter, **1.5 GB** with one. See P2 for what the figure leaves out |
| **Write path** | One more index entry and a 4-page lookup of the run's row, with no extra round trip. WAL per workflow change goes from 555 to 746 bytes (+34%), about 5 MB a day at that rate. I saw no slowdown, but the timings are too noisy to prove there is none |
| **Migration on a large table** | Adding the columns rewrites nothing: 5 ms on 200,000 rows. The risk is waiting for the lock, not the work (P1) |

## Blocking

**P1 · The migration can stop all ticket saves.** `ALTER TABLE` needs an exclusive lock. While it waits for one open transaction, every later write to `record_write_keys` queues behind it. I tested four cases:

| Case | Result |
|---|---|
| The RFC's `ALTER`, behind a 6 s transaction | An unrelated save waited **4.7 s**. With no `lock_timeout`, the wait has no limit |
| The same with `lock_timeout = '1s'` | The save waited 1.0 s, and the migration failed cleanly |
| Both tables altered in one transaction, while a step writes | **Deadlock, and PostgreSQL cancelled the workflow's write** |
| Index build interrupted, then run again | The first try leaves an invalid index. The second fails with "already exists" |

**Fix, as text in A2-1 and A2-2:**
1. Set `lock_timeout` in each `ALTER`. The repo uses 5 s, which is also how long saves can wait. I suggest 1 s and a retry.
2. Use **one migration file per table**, never `record_write_keys` and `workflow_ref` in one transaction.
3. In the index file, drop an invalid index first and use `IF NOT EXISTS`, as `20261108120100_record_write_keys_actor_key.sql` does.
4. Add the missing `VALIDATE CONSTRAINT`, in a later file. Saves go on meanwhile.

On 200,000 rows (76 MB), validating took 0.4 s and the index build 0.2 s. Both read the whole table, so I estimate 20 s and 10 s at 10 million rows.

## Non-blocking

- **P2 · Say what the 1.2 GB covers.** The 26,605 runs a day come from SP-3's generated data, not from a customer. And the link is the smaller part: a workflow's write key already takes 494 bytes and is never purged. Together that is about 4.8 GB a year today and 5.9 GB with the link.
- **P3 · Write keys become history.** Today, old keys could be purged once no retry can use them. With A2-1, a workflow's keys must stay as long as the ticket. I accept that, because the links can be copied to their own table later. Add it as a residual, with the trigger "someone wants to purge write keys".
- **P4 · Look up the run once.** I agree with the Technical Architect's F4: a missing run must never drop the key. Use one `LEFT JOIN` to `workflow_ref` instead of three subqueries. It also keeps the key, and reads 4 pages instead of about 12.
- **P5 · Tighten the `CHECK` on the starters.** It accepts arrays that contain NULL or have two dimensions. Copy the rule of `workflow_ref_starters_check`, together with the Technical Architect's F5.
- **P6 · Say how the history reads the links.** The audit reader has no rights on `record_write_keys` and shouldn't get any. So read the links as `nava_app`, **after** the audit entries and the 500-entry check. If they are read before, a change saved in between shows as "a workflow" until the next refresh.
- **P7 · The history reads more than "one index read".** It also loads each workflow version named on the page, with its whole definition and those of its starters, and checks which runs still exist. Load each version once. Give the timed run's worst-case ticket many different versions and starters, otherwise the 200 ms budget isn't really tested.

## Confirmed

- **Plans with row security on:** the link read uses the new index as `nava_app`, also with a prepared generic plan. An ordinary ticket reads 5 pages.
- **`starter_run_id`** needs no index: the page looks the starter up by its primary key. It goes when the run is purged.
- **13.6 GB for keeping runs a year:** the arithmetic is right. I didn't measure the row sizes again.
- **No design spike needed.** Nothing here could change the tables. The timed run stays `Performance pending`.

**Evidence:** PostgreSQL 16.10 in Docker (2 CPUs, 2 GB) on a 16-CPU Windows 11 machine with other containers running. I applied all 218 migrations of `main` at `fe750b6393`, then added 200,000 runs, 200,000 existing keys and 100,000 new workflow changes per variant. I dropped the table's three foreign keys to load the data. Yearly figures are multiplied from this. Scripts and output are attached.

On the re-check I will look only at P1.

RESULT: DONE
VERDICT: CHANGES
