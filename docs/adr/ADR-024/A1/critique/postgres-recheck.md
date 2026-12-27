<!-- Archived from TICK-1738 comment 01a2b337-2752-73d0-a24c-b4582c9166cb, 2026-12-26T16:37:45Z. Mention links are shown as plain names. -->

**VERDICT: APPROVE.** Postgres re-check of rev 1: PG-1 and PG-2 are both resolved. Rev 1 listed the two fixes as "not run", so I ran them on PostgreSQL 16.10, with cut-down tables, 300,000 rows and forced row security. This tests function, not speed. The script and output are attached.

| Item | Result | What I tested |
|---|---|---|
| **PG-1** · "unknown" became "it worked" | **Resolved** | An answer is lost, the app ends normally, and the call rows are purged on day 8: still `on_unknown` |
| | | `unanswered` is false after `done` or `not_sent`, and stays true if only one of two calls was answered |
| | | A stop waited for a claim in progress. The row ended as `cancelled` with `unanswered = true`, and a late answer was refused |
| | | A late answer for one call and a new claim for another, at the same time: the second waited, and the value was right |
| **PG-2** · a purged execution was booked again | **Resolved** | First arrival books, a repeat uses the row. After 33 days and the purge: `app_result_expired`, no new row |
| | | The same for a run that took over an execution |

**Storage:** `unanswered` adds 1 byte per row, and the table size didn't change. `nava_app` can't write `acted` or `unanswered`.

**Two wording points for the amendment.** Neither blocks, and neither needs another re-check:
1. **S9** says that closing sets `acted` if `unanswered` is true. The stop can't do that, because `nava_app` has no right on `acted`. Write "closing **by the worker** sets it". Nothing is lost, because a stopped run can't be retried.
2. **S6:** say that the `FOR UPDATE` lock on the execution comes **before** the change to the call row, and that `unanswered` is recomputed in a later statement of the same transaction. I tested that order.

**Still not tested:** the lock order across run, execution and record (CI-W4), the `form` pool, and time per ticket save (SP-1).

RESULT: DONE
VERDICT: APPROVE
