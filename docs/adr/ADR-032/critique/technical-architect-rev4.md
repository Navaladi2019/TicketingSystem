# Technical Architect, check of rev 4

> Copied from TICK-1997, comment `01a2d16c-b85c-7899-a956-9801c5dacb2f`, 2027-01-01.

## ADR-032, revised: Technical Architect check (parts marked New)

**One blocking fault, with the text that fixes it. Everything else I was asked to check holds.**
- **D7:** the save that ends a request as `moved_away` locks the run before it takes the ticket lock that booking the signal needs. That brings back the deadlock from PG-B1. I reproduced it: **7 deadlocks in 10 rounds**, and 0 with the fix. If the fix below goes in word for word, I don't need another round.
- **The port** fits the tenant's own logic, under three conditions for the design that adds it.
- **D8 in the worker** and **the shared trigger function** are sound. Two details need a line in the text.

I read PR #1675 at `f1ee8b10`, ADR-034 in PR #1684, and the code at `fe750b63`.

| Item | Verdict | Evidence | K/I |
|---|---|---|---|
| **D7** `moved_away` in the save that moves the ticket | **blocking** | See below | Known (run) |
| **D8** `from_state` and the ways out in the worker | **confirmed sound** | The check runs in `NextStep` under the ticket lock, with "already in the target state" first. "The row's state is read before the clock" means a replaced request or a `moved_away` leaves by `on_error`, never by `on_timeout`, even after the deadline. Each approval signal has its own `dedupe_key`, so a second signal at the same ticket version is no longer dropped (today's key is the run plus the version, `eventsink.SignalDedupeKey`). The pick happens in `NextStep` (the activity), and ties are broken in SQL (`md5(...)`), so workflow code stays deterministic and recorded runs replay unchanged. | Known (reading) |
| **D16** pick lock in the worker | **confirmed sound** | A tenant advisory lock is taken last, in the transaction, and released on rollback. A retried `NextStep` gets the same request through E3, so it doesn't pick twice. Whether a busy tenant has to wait is the Postgres specialist's question. | Known + Inferred |
| **Port:** does the tenant's own logic fit? | **confirmed sound, with 3 conditions for that later design** | See below | Inferred |
| **Shared trigger** `records_state_guard` | **confirmed sound, 2 details to write down** | The two proofs fit together. The last approval on a limited arrow writes `move_checked_version` and `applied_version`, both equal to the new version, and ADR-034 checks the opener for the limit. The details are below. | Known |

### D7: the deadlock, and the fix

**The failing case.** Run A waits at `request_approval`. A late attempt of one of A's earlier steps holds the ticket `FOR KEY SHARE` and then waits for A's `workflow_ref` row (`internal/records/pipeline/wayout.go:86`, the same pattern as PG-B1). At the same moment, someone saves a move of the ticket away:
1. The `UPDATE records` takes `FOR NO KEY UPDATE`, which doesn't conflict with `KEY SHARE`, so it goes through.
2. D7, as written, then locks A's run, then the request.
3. Booking the signal takes the ticket `FOR UPDATE` (`internal/outbox/outbox.go:182`, `lockRecordSQL`), and that waits for the late attempt's `KEY SHARE`.
4. The late attempt waits for A's run, which the save holds. **Deadlock.**

The existing event sink avoids this only because it takes the ticket `FOR UPDATE` **before** it touches any `workflow_ref` (the comment at `outbox.go:176-179`). D7 reverses that order. It runs in every save that leaves a state, including workflow saves in the worker, so it isn't an API-only path.

**Measured** on PostgreSQL 16.10 (docker `postgres:16.10`, x86_64), with stand-in tables and the same lock statements, one late attempt against one save, 10 rounds each:

```
== rev3 (D7 as written), 10 rounds
      7 save: ERROR:  deadlock detected
      7 end: waiting v1 pending
      3 end: elsewhere v2 moved_away
== fix (ticket FOR UPDATE before the run), 10 rounds
     10 end: elsewhere v2 moved_away
```

PostgreSQL resolves it by aborting the save, so nothing inconsistent is committed. But a user's edit fails and must be repeated, and a workflow step goes into activity retry. CI-12's "no deadlock" would fail.

**Replace the first bullet of RFC-066 section 6, "The ticket leaves the state", with this text:**

> - **The save that changes the state ends the request** as `moved_away`, in its own transaction, and books the signal. After the ticket's row is updated, and **before** it reads the pending request, it locks the ticket `FOR UPDATE` (the lock that booking the signal takes anyway, `outbox.lockRecordSQL`). Only then does it lock the request's run, then the request. So the ticket's strongest lock always comes before any run lock, as in the event sink.

**Add to CI-12:** "a save that moves the ticket away, against a late attempt of an earlier step of the waiting run: no deadlock".

**Add to the ADR's line "Lock order for every writer":** "A save that ends a request locks the ticket `FOR UPDATE` before the run."

That extra lock costs nothing when the type has no approval rule, because then the second read isn't sent and the lock isn't taken. When a request exists, the signal takes this lock anyway.

<details><summary>How to rerun (sh + docker, about 30 s)</summary>

```sh
C=ta-d7-pg; docker run -d --name $C -e POSTGRES_PASSWORD=x postgres:16.10
q(){ docker exec -i $C psql -U postgres -qAtX -v ON_ERROR_STOP=1 "$@" 2>&1; }
q -c "CREATE TABLE records(id int PRIMARY KEY, state text, version int);
CREATE TABLE workflow_ref(id int PRIMARY KEY, record_id int REFERENCES records, signal_seq int DEFAULT 0);
CREATE TABLE approval_request(id int PRIMARY KEY, record_id int REFERENCES records, run_id int, state text);"
# each round: reset one ticket (v1, 'waiting'), run 10, pending request 100; then in parallel:
# late attempt: BEGIN; SELECT 1 FROM records WHERE id=1 FOR KEY SHARE; SELECT pg_sleep(0.4);
#               UPDATE workflow_ref SET signal_seq=signal_seq WHERE id=10; COMMIT;
# save (0.1 s later), rev3: UPDATE records SET state='elsewhere',version=version+1 WHERE id=1;
#   SELECT 1 FROM workflow_ref WHERE id=10 FOR NO KEY UPDATE; UPDATE approval_request SET state='moved_away' WHERE id=100;
#   SELECT 1 FROM records WHERE id=1 FOR UPDATE; UPDATE workflow_ref SET signal_seq=signal_seq+1 WHERE id=10; COMMIT;
# save, fix: the same, with "SELECT 1 FROM records WHERE id=1 FOR UPDATE" moved right after the UPDATE of records.
```
</details>

### The port: does the tenant's own logic fit?
**Yes, in shape.** `Later` exists, the app answers after the commit, a missing or invalid answer falls back to the whole team, and no table has to change. The app only picks who is asked first, never who may approve, so a bad adapter costs time and nothing else. Three conditions for the design that adds the fourth adapter; none applies to this version:
1. **Check the answer again when it arrives,** under the ticket lock, against candidates worked out **then**, not the list sent to the app. Between sending and answering, a person can leave the team, be excluded, or lose the right to read the ticket.
2. **Bind the answer to the request and the stage,** and accept it only while the request is `pending` and at that stage, and only once (first valid answer wins). A late answer for stage 1 must not set who is asked for stage 2.
3. **Keep `tx` out of what the app adapter sees.** `Pick(ctx, tx, Ask)` lets an adapter write anything the role can. Built-in adapters are fine with that. If the interface stays shared, make `Pick` read-only and have the core write `approval_turn` from what `Answer` returns. *(Simplification; non-blocking.)*

### The shared trigger: two details to write into the text (non-blocking)
- **The order of the checks** must be fixed, so the same save always gets the same error: tenant, then closed arrow (403), then arrow not checked (retryable), then not approved (409).
- **"Retryable" must be answered with a 5xx** (for example 503). The idempotency layer stores every answer below 500 (`internal/platform/idempotency/idempotency.go:626`, `storable`). If "retryable" were a 409, a client repeating `:approve` with the same `Idempotency-Key` would get the stored refusal back for 24 hours, not a new try.
- The migration from ADR-034 D5 that replaces the function must keep the approval check. Run CI-10 against the function as it stands after **both** migrations.

VERDICT: CHANGES REQUIRED, one item. D7's lock order deadlocks, reproduced 7 of 10. If the text above goes in word for word (the section 6 bullet, the CI-12 case and the line on lock order), this is APPROVED without another round. D8, D16 in the worker, the port and the shared trigger hold; the trigger needs the two written details above.
