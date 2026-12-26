# Postgres critique, round 1

<!-- Archived from TICK-706 comment 01a2b08d-f2d4-70b3-9e31-18716b409683, 2026-12-26T04:13:42Z. Mention links are shown as plain names. -->

## Critique, round 1 (Postgres & Data Modeling)

**The tables and the claim index hold. Three points are blocking, all with small fixes.** The hourly check can be dropped, so no fifth cross-tenant policy is needed.

I read `main` at `4d482488` and ran a functional spike on PostgreSQL 16.10: 300,000 executions, 100 tenants, half the rows in one tenant, forced row-level security. It ran in a container with 1 CPU and 1 GB on a shared laptop, with cut-down tables and no PgBouncer. It wasn't a load test. The files are attached.

### Blocking

**DM-1 · One tenant can take every engine (D16).**
- **Cause:** a count followed by an update isn't serialized.
- **Tested:** limit 1, two workers at once. Both counted 0 and both started: **2 running**. With two engines, that stops every other tenant, so CI-A10 fails.
- **Fix:** a small table `app_engine_slot`, PK `(tenant_id, slot)`, with `execution_id` and `running_until`. A worker claims a free row with `FOR UPDATE SKIP LOCKED`. In the same test, one worker got the slot and the other got nothing.
- This moves `running_until` off `app_execution`, which then needs no index for running rows.

**DM-2 · Uninstalling can leave `kv` data behind for good (section 4, R2).**
- **Cause:** `kv.set` reads `enabled`, uninstall commits, then `kv.set` commits. D14's lock is on the execution row, which uninstall doesn't touch.
- **Tested:** state `uninstalled`, **1 `kv` row left**. Nothing purges `app_kv`, and R2 says it can hold personal data.
- **Fix:** `kv` writes take a shared advisory transaction lock on the installation id, then read its state in the next statement. Uninstall takes the same lock exclusively before it changes anything. Result: 0 rows left with the worker first; with uninstall first, the worker read `uninstalled`.
- **Why not a row lock:** `FOR SHARE` on `app_installation` failed with `permission denied`, because the worker has only SELECT there.

**DM-3 · A retry can fail on the app's own `kv` write (section 4, D15).** Found by reading, not tested.
- **Cause:** `app_kv` remembers only the last write.
- **Failing case:** a handler sets `cursor` to "started" (version 1 → 2), then to "done" (2 → 3), and the worker dies. The retry repeats the first write with `ifVersion: 1`. The last write has another `call_key`, so the app gets a version conflict, which is final under D13.
- **Fix:** store each `kv` write's result as a row in `app_execution_content`, in the same transaction. A retry gets that result back. Drop the two columns from `app_kv`, and add `callKey` to `kv.set` and `kv.delete`, which lack it today.

### Q5: the claim and the loop count

**The claim is right (`confirmed`), with two additions to the DDL:**
- Make it partial: `WHERE trigger_kind = 'event'`. Otherwise "run now" on a record can collide with an event.
- Add a CHECK that events have a `record_id` and an `origin_id`. A NULL in either would bypass the claim.

**The loop count (D17) needs no index of its own, but it needs an exact definition** (non-blocking). Origin ids are UUIDv7, so they sort by time and the claim index can answer it:

| Count for a record with 15,000 executions | Buffers |
|---|---|
| Filter on `created_at` | 664, with the rows stored side by side, which is the best case |
| Range on `origin_id`, `LIMIT 21` | **5**, index only |

- **Count backwards from the execution's own origin, not from now.** Otherwise 25 changes that wait in a queue all see "more than 20", and all 25 are held instead of the last 5.
- Do it in the worker on the first attempt, so it adds nothing to a ticket save.

### Purge and the hourly check

**DM-4 · Replace the hourly check with the purge** (non-blocking; the CTO should confirm the new predicates). It answers the CTO's question about the role: there is no such job.

| Table | Policy for SELECT and DELETE | Why it is safe |
|---|---|---|
| `app_execution` | `created_at < now() - interval '768 hours'` (32 days) | Every execution ends within about 48 h. The RFC's "closed more than 30 days ago" would never delete one that didn't close |
| `app_execution_content` | `created_at < now() - interval '25 hours'` | Content is written only inside the 24-hour activity, so older content is dead |

- `created_at` is set by the database, and the worker gets no INSERT or UPDATE grant on it. That meets the CTO's condition 1.
- An execution still open after 49 h is **shown** as `expired`, and the worker's claim refuses it. Nothing has to write that state.
- **Cost:** after a dead workflow, content is gone about 26 h after it was stored. The worst case is about 74 h after the trigger, if the first attempt started at the last moment. CI-A5's "50 h" must change to match.
- **Tested:** without a `WHERE` clause, `nava_purge` saw and deleted only rows older than 32 days.

**Indexes on `app_execution`, four in all:**

| Index | For |
|---|---|
| Primary key | Lookup |
| Claim, partial unique | Once per origin; loop count |
| `(created_at)` | Purge. A last, empty batch reads 3 buffers instead of 6,383 |
| `(tenant_id, installation_id, id)` | The execution list. Not tested |

`app_execution_content` needs only its primary key, because it holds only unfinished executions. **Size:** about 400 bytes per execution with the first three indexes.

### The row lock (D14)

- **`confirmed`:** `FOR SHARE` works. An old attempt waited for the new claim, then got no row. It costs one row write per request, at most 20 per execution.
- **DM-5, non-blocking: it can't cover a send.** The lock ends at commit, before the HTTP call, so an old attempt can pass the check and send late. `once` is safe through its own claim. A late `PUT` can still arrive, so CI-A6 shouldn't promise "can't send".
- **DM-6, non-blocking: let a late attempt store its answer.** If a heartbeat is lost while Jira answers, the attempt is no longer current. Storing a `once` outcome should need only an open execution. Otherwise the Jira number is lost, which is the case D15 exists for.

### SP-1 doesn't measure the right thing yet

`verify-by-spike`. Please change it before asking for the slot:

1. **Set a pass line for 1 and 10 handlers.** Section 5 has one only for 0, which should be the cheapest case. I propose: create at 8 clients stays ≤ 50 ms p95 with 1 handler. Report 10, and use it to set the limit per ticket type.
2. **Add `gapless` types.** Matching runs after the number is taken, so it lengthens the time the counter row is locked. With 8 clients queuing, 1 ms more can cost about 8 ms (estimate). The margin is 8.0 ms (205.7 of 213.7).
3. **Add updates.** `record.updated` will probably fire more often than `record.created`.
4. **Compare within one run,** alternating with and without handlers, and report statements and buffers per save. Earlier runs of this create row varied from 50 to 90 ms, so a 1 ms difference between runs shows nothing.
5. **Measure the fallback in the same slot.** It still writes one outbox row, so it helps with 10 handlers but hardly with 1. For 1, the lever is one statement that inserts all executions and outbox rows.
6. **Record the relay's rate for one tenant.** It takes 2 rows per tenant and poll, oldest first. 10,000 tickets with 10 handlers make 100,000 rows, and that tenant's own workflows wait behind them. Section 5 counts only engines.

### Smaller changes, all non-blocking

| # | Finding | Change |
|---|---|---|
| **DM-7** | If `item` holds the bare `call_key`, an app that uses the key `input` collides with the stored input | Add a `kind` column to the primary key: `input`, `answer`, `kv` |
| **DM-8** | `jsonb` refuses `\u0000`, so storing such an answer fails after Jira has already acted | Store content as `bytea`, and limit it by `octet_length` |
| **DM-9** | "Commit time of an event" isn't available inside the transaction | Say "the database time of the save's transaction" |
| **DM-10** | A foreign key from `app_execution` to `app_installation` would lock the same row on every matching save | Leave it out, as for the call row. `app_trigger` already has it |
| **DM-11** | `app_trigger` doesn't list `app_version`, `when` or `fields`, which the save needs | Add them. Count the handler limits under a per-tenant lock |
| **DM-12** | A repeated clock step could start a schedule twice | Advance `app_schedule` and insert the execution in one transaction, only if the planned time is still the old one |
| **DM-13** | It isn't said how 10,000 executions wait for an engine | State the retry interval. At 30 s, that is about 333 slot checks a second |

**For the re-check I need only DM-1, DM-2 and DM-3 resolved.**

RESULT: DONE
VERDICT: CHANGES
