# Postgres & Data Modeling Specialist, round 1

> Copied from TICK-1997, comment `01a2cf44-255f-7491-9e3d-196923603cc0`, 2027-01-01.

**The table design and the gate hold, but three points need fixing before this becomes an ADR:** a deadlock in the workflow step, a missing index, and a hash that a schema change can break. SP-1 is the right kind of test, but it has to cover more.

I read the code at `fe750b63` and ran small correctness checks on PostgreSQL 16.10 with simplified tables. I took no timings and didn't run SP-1.

## Blocking

**B1 · Lock order: two deadlocks, both reproduced** (sections 3 and 6)
- **Workflow step against a save.** `NextStep` locks the ticket first only when the step waits for `record_changed` (`internal/workerguard/position.go:200`). For `request_approval` it would lock the run, then insert the request. The foreign key then needs the ticket.
  - **Fails when:** someone saves the ticket at that moment and the save signals the same run. The save holds the ticket and wants the run, so PostgreSQL aborts one of them.
  - **Fix:** a walk that opens, replaces or closes a request locks the ticket first. With `FOR SHARE` first, the same test passed.
- **Approval against a late step attempt.** Your script locks the ticket `FOR NO KEY UPDATE`. Booking a signal through today's `EnqueueSignal` then locks it `FOR UPDATE` (`internal/outbox/outbox.go:182`), which is stronger.
  - **Fails when:** a late attempt of an earlier step holds the ticket `FOR KEY SHARE` and waits for the run (`internal/records/pipeline/wayout.go:86`).
  - **Fix:** approve and refuse lock the ticket `FOR UPDATE` from the start. That also passed.
- Your script missed both: it never opens a request from a run, and it skips the signal's ticket lock.
- **Please add:** the lock order also covers ask, withdraw, replace and expire, with a test for each against a save.
- **Would change my mind:** a `NextStep` design that never touches the ticket after it locks the run.

**B2 · No index finds a ticket's closed requests** (section 7)
- The only index on `record_id` covers pending rows. My plan for "requests of this ticket" was a sequential scan.
- **Fails when:** a ticket card shows a finished approval. It also hurts tenant removal, because each deleted ticket makes the foreign key look for its requests. The scan grows with all requests ever made, as they are kept as long as the ticket.
- **Fix:** add `(tenant_id, record_id, id DESC)`, with UUIDv7 ids. The plan then used it. It costs one more index entry per request and nothing on a ticket save.
- **Would change my mind:** another index that serves both lookups.

**B3 · A new default value voids open requests** (D5)
- **Fails when:** an administrator publishes "priority defaults to 3". The fill job writes `priority` into every ticket of that type that lacks it (ADR-009), so every open request on those tickets becomes outdated. Reassigning a ticket does the same, because every save applies the current defaults. D5 says reassigning is exempt.
- Waiting runs aren't told (R5), so they sit until time runs out.
- The last approval can also store defaults that no approver saw, so "changes the state and nothing else" isn't exact.
- **Fix:** store the names of the hashed fields with the request. When someone decides, ignore a field that wasn't there before **and** holds the current default. Anything else new still voids it.
- **Would change my mind:** D5 accepts this openly, and publishing a default warns how many open requests it voids.

## Your questions

**Q4, is the hash stable? Yes for stored data, with conditions.**
- Key order doesn't matter: `jsonb` sorts keys. I know of no upgrade that changed this text, but PostgreSQL doesn't promise it. A change would void requests, which is safe.
- `100` and `100.0` are equal as `jsonb` but give different text, so they hash differently. That is also safe, but "put the old value back and it counts again" holds only for the same spelling.
- Use the `PayloadJSON` expression, not Go's re-encoding. Store a hash format number, so that a later change is deliberate.

**Q5, one open request per ticket? Yes.** Any move changes `from_state`, so a second request would be void anyway. The index can't test the time, so an expired row keeps the slot until it is replaced. Mark the old one `replaced` and insert the new one in one transaction, under the ticket lock. The cost: nobody can ask for two target states at once.

## SP-1: right test, too narrow (`verify-by-spike`)

**Yes, its result could change more than the index.** It could change the API and the table:

| Possible result | What changes |
|---|---|
| The menu count is too slow. It must check access on every match, not just 50 | API: a capped count ("99+") or none |
| Readers with narrow access walk thousands of rows to fill a page | Sort order, paging, or a limit on rows examined |
| Excluding the requester needs the ticket row each time | A `requester_id` copy on the request. This is safe, because changing the requester voids the request |

**Settle before the run:**
- **Expired rows stay `pending`,** since no job closes them, so they pile up in the list index. I propose `(tenant_id, current_group_id, expires_at, id) WHERE state = 'pending'`, sorted by nearest deadline. The index can then skip expired rows.
- **Say what the list shows** for outdated requests and ended runs. Checking the hash for every row would mean reading every ticket, so check only the page shown and let the count be approximate.

**Add to the run:** the count, with its own limit; a reader in 1, 5 and 20 teams; 10,000 live plus 10,000 expired requests; 1 million closed ones; requests the reader already decided; one team holding most of them. Run it as `nava_app` with row security on, and save the plans. It should be one CPU slot.

## Non-blocking

- **N1:** new requests must start as `pending`, enforced in the insert policy. Otherwise either role could insert one that is already `approved`. The worker's update policy needs the matching check.
- **N2:** tenant removal must delete both tables before `groups` and `principals` too, not only before `records`.
- **N3:** the new audit subject changes a check on `audit_log`. Add it as `NOT VALID` and validate it in a second migration, as `access_change_request` did.

## Confirmed

- All keys and foreign keys start with `tenant_id`.
- The decision's primary key also serves the count per stage, so it needs no second index.
- Having no foreign key to `workflow_ref` is right, because its rows are purged.
- The worker can already read `group_members`, so it can count approvers.
- The unique-value locks add no deadlock: a move that changes only the state takes none, and a unique field can't have a default.
- Creates, and saves that keep the state, gain no statement.

RESULT: DONE
VERDICT: CHANGES (B1, B2, B3)
