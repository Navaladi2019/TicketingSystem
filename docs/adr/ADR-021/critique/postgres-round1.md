# Postgres & Data Modeling Specialist, round 1

Copied from TICK-1585, 2026-12-16.

**Critique round 1: data layer (§5.1, §5.4).** The customer can keep working during the copy. Two things must change first: the write stop can freeze a customer's requests (P1), and the copy and its checks must move out of the pause (B0).

I tested on a throwaway PostgreSQL 16.10 with all the repo's migrations applied. These were functional checks with no timings. The container was capped at 1 CPU and ran for a few minutes while SP-2 was busy on the same machine; it's now removed.

## B0 · `blocking` · how to fix it

**Recommendation: a trigger that logs the key of each changed row, switched on only for the customer being moved.**

1. **Start.** Set a new column `tenants.move_phase = 'copying'`, and wait for the transactions already open for that tenant (P1). `state` stays `active`, because existing policies test for exactly that value.
2. **Log.** The fence already reads the tenant's row, so it also sets a transaction-local flag, `on` or `off`. A row trigger on each logged table has `WHEN (flag IS DISTINCT FROM 'off')`. When the flag is on, it writes table name and primary key to `tenant_move_change`, in the same transaction. If the flag is missing, the write is refused, so a path that skips the fence fails instead of losing a change.
3. **Copy, then catch up.** Copy everything in key order, then work through the log. For each logged key, read the row as it is now: if it exists, replace the copy; if not, delete the copy. **That covers deletes.**
4. **Check everything before the pause.** Compare digests by key range, leaving out keys still in the log. Re-check foreign keys and the audit chain here too.
5. **Pause** only when a catch-up pass is short. Then copy the last logged keys, the unsealed audit entries and the pending outbox rows. Check only those rows and the end of the audit chain.

**Pass over the log by removing rows already applied, never by "highest id seen".** In my test, change 163 was visible before change 162, so a high-water mark would have lost 162.

**Tables that need different handling**

| Table | Handling |
|---|---|
| `audit_log` | No trigger. Sealed entries are copied up to a `seq`; unsealed ones during the pause (question 2 below) |
| `rfv_*` (field index values) | No trigger. Copy them again with their record. Index and schema jobs change them without touching the record, so those jobs must wait from the start of the copy, not only during the pause |
| `outbox`, `idempotency_keys`, `workflow_ref`, `record_counters` | Log inserts and updates (`outbox`: inserts only), not deletes. Only purge deletes here, and the new pod's purge removes the same expired rows. The digest must leave out expired rows |
| `outbox` delivery columns | The relay changes them without the fence. During the pause, re-read every row the copy still shows as pending |

**Cost on normal writes** (one ticket create, 8 statements on 7 tables; average of 20, full-page images off)

| | WAL per create | Log rows |
|---|---|---|
| Today | 5,266 bytes | 0 |
| Fence and triggers, customer not moving | 5,284 bytes | 0 |
| Same, customer being copied | 7,115 bytes (**+35%**) | 7 |

When nobody is moving, a write also pays for one shared lock, one primary-key read per transaction and one flag test per logged row. **The time this takes isn't measured.** Add the triggers to P5 in §6.

**Invariants**
- **I3:** holds. There is no `BYPASSRLS`, and the log table has the normal tenant policy. Writers need `INSERT` on it. The export role needs `SELECT` and `DELETE` on it, which is new for Security to review.
- **D28:** holds, because there is no logical decoding.
- **I8:** holds. The triggers are permanent, so a move needs no DDL. Use UUID keys, not a sequence.

**Rejected**

| Option | Why |
|---|---|
| Logical decoding | Its role needs `REPLICATION` and could read every tenant's changes |
| `updated_at` | Misses deletes, and many tables don't have it |
| The audit log as the source | Doesn't cover unaudited tables |

**What would change my mind:** SP-M3 showing that catch-up can't keep pace with a busy customer. SP-M3 should report the pause in minutes at 400,000 records with saves running.

## P1 · `blocking` · the exclusive lock can freeze a customer's requests

PostgreSQL queues new shared locks behind a waiting exclusive one. Two cases in today's code:
- **Filtered list:** the page transaction waits for a count that runs in a second transaction (`internal/records/store/list.go:273`). The move waits for the page, the count waits for the move, and the page waits for the count. PostgreSQL can't see this deadlock, because one link is in our code. I reproduced the lock part: the second transaction hung until its timeout.
- **Group sync** calls Keycloak inside its transaction, for up to 2 minutes by default (`internal/groupsync/groupsync.go:129`, `:433`). Every request for that customer would hang meanwhile, instead of getting the 503.

**Fix: never take the exclusive lock.** Commit the new phase, list the current holders of the tenant's shared lock from `pg_locks`, and wait for those to end. New transactions see the new phase and are refused at once. In my test, a runtime role could read the holders and the second transaction wasn't blocked. Also stop group sync for this tenant before the pause, and return to `copying` if the wait passes a limit (I suggest 30 s).

## Non-blocking

- **P2 · Function type.** `tenant_fence` must be `VOLATILE` PL/pgSQL, with the lock and the read as separate statements. As `STABLE`, or as one SQL statement, it still saw `active` after the move had committed `moving`. Pin this with a test.
- **P3 · Missing access.** The fence needs to read the tenant's state. `nava_worker` has no grant on `state`; `nava_groupsync`, `nava_audit_reader` and `nava_erasure` have no access to `tenants` at all. In my test the fence refused group sync until I added a policy. §5.1 lists only the relay and purge.
- **P4 · Number allocator.** "The move waits for it" isn't always true. After a timeout the create rolls back, but the allocation can still commit later (`internal/tenancy/alloc.go:57-60`). No number is used twice, but the digest could differ. Put the fence in `AllocTx`; that is safe only with P1's fix.
- **P5 · Generated columns.** `groups.live`, `org_units.live` and `record_shares.principal_id` can't be inserted. The table list must mark them.
- **P6 · Shared indexes.** The copy fills the new pod's live tables, so it loads that pod's other customers. Limit its speed, and measure the effect in SP-M3.

## Your questions (§8, question 2)

**Is the fence sound, including the batched start?** Yes, with P1 and P2 fixed. It goes in **three** places, not one: `beginSQL`, the first batch, and `AllocTx`. It must be its own statement after `set_config`, because reading `tenants` needs the tenant set. In the first batch, a refusal makes PostgreSQL skip everything after it. `firstResults.pending` becomes 3, and `FirstBatchTenant` must recognise the new statement.

**Can sealed audit entries be copied before the pause?** Yes.
- `seq` is assigned under the chain-head lock, so it has no late arrivals, and `audit_log_seq` already indexes it.
- The update trigger allows only sealing and erasure, so you're right that only erasure changes a sealed entry.
- **Condition:** erasure must be refused from the start of the copy until the switch. Otherwise the new pod would bring back erased data.

## Confirmed

- **SP-M1 passes on 16.10.** A non-superuser role with the parameter grant could insert a sealed entry with an old `txid`. Another tenant's row was still refused by row security, and `CHECK` constraints still applied. Foreign keys were not checked, as §5.4 says. Use `SET LOCAL`, so the setting can't outlive its transaction.
- `COPY FROM` is refused on tables with row security.
- The old `txid` is safe: the commit check also needs `occurred_at = now()`.
- The export policy's state test runs once per query, not once per row.

The test scripts are attached.

RESULT: DONE
VERDICT: CHANGES
