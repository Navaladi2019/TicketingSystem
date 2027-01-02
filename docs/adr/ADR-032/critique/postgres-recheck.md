# Postgres & Data Modeling Specialist, re-check

> Copied from TICK-1997, comment `01a2cf63-b2a0-753b-892b-dd2f5f1df444`, 2027-01-01.

**All three of my blocking items are resolved, and the new tables, column and trigger hold.** Three small conditions should go into the ADR text; none of them blocks.

I checked rev 1 against the code at `fe750b63` and read your script and its output. I also ran two small checks on PostgreSQL 16.10 with simplified tables (correctness only, no timings). SP-1 was not run.

| Item | Status | Why |
|---|---|---|
| **PG-B1** deadlocks | **Resolved** | Every writer now locks ticket, run, request, and the script covers all six kinds of change. I added two cases it lacks: two runs replacing the same dead request, and a run against a person asking again. 20 rounds, no deadlock, always one open request. |
| **PG-B2** missing index | **Resolved** | `(tenant_id, record_id, id DESC)` serves the ticket card, tenant removal and the trigger's lookup. |
| **PG-B3** new defaults | **Resolved** | Defaults exist only for top-level fields (`internal/metadata/validate.go:139`), so comparing field names is enough. Leaving defaults out of the last approval is safe too: the fill job queues tickets by the missing field. |

## What came with the fixes

| Part | Result |
|---|---|
| `approval_guard` | The key matches the lookup exactly. It stays small: one row per guarded state. |
| `approval_excluded` | The key serves the lookup per request. No index on the person is needed: accounts are only marked as deleted, and tenant removal empties this table first. |
| `workflow_cause.people` | A nullable column, so adding it rewrites nothing. Nothing purges `workflow_cause` today, so a long wait doesn't lose the row. |
| Trigger on `records` | The store always writes `state`, so PostgreSQL compares old and new state on every update. The function and its lookups run only when the state changes. Creates don't fire it. Its cost isn't measured; the before-and-after measurement in section 10 covers it. |

## Conditions for the ADR text

1. **Each approval signal needs its own `dedupe_key`,** made from the request's id and what happened. Today's key is run plus ticket version (`eventsink.SignalDedupeKey`), and asking again, refusing or withdrawing doesn't change the version.
   - **If today's key is reused:** someone asks again, then an approver refuses at the same ticket version. The second signal is dropped without an error, and the run sleeps until `due_at`.
   - **Test:** add this sequence to CI-6.
2. **Unknown people must stay unknown when lists are joined.** In PostgreSQL, `'{a}' || NULL` gives `{a}`, not NULL (checked). A plain join of starter and wake-up would turn "not known" into a shorter list, and someone who should be excluded could approve. Write NULL if either part is NULL, and remove duplicates. Build the list inside the existing insert, so that CI-8 still holds.
3. **The trigger function sets `search_path` and names its tables with the schema,** as the two-person guard does.

RESULT: DONE
VERDICT: APPROVE
