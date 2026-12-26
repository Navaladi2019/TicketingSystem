<!-- Archived from TICK-1325 comment 01a2acba-18d6-7132-9112-1619a1d0d8ec, 2026-12-25T10:23:26Z. Mention links are shown as plain names. -->

## Re-check, round 2 (Technical Architect): RFC-049 rev 1, B1 only

**VERDICT: APPROVE.** B1 is resolved. The new wrap lock is safe if a run dies or loses its connection. There is one gap, a connection that never closes, which `nava-secrets` must bound with session timeouts. The comment gives the wording to add.

### B1: a late replica can leave a secret nobody can open

| Part asked in round 1 | Rev 1 | Resolved? |
|---|---|---|
| (a) The drop is one guarded statement | §4: one `DELETE` per secret in its own transaction. It removes an old wrap only if the **same version** already has a wrap under `$target` (`n.kek_id = $target`). That is stricter than my `<> $old` form | **Yes.** The Solution Architect's T13 and T15f show the late-replica wrap `old@v2` is kept, and a second rekey and drop clean it up |
| (b) Step 6 waits for 0 old wraps | §4 step 6: the old private half is removed only when `status` reports 0 wraps under the old `kek_id`; otherwise steps 3 to 5 repeat | **Yes** |
| (c) The late-replica case is in CI-K5 | CI-K5 lists T13 and "a late `nava-core` replica" | **Yes** |
| Part of the fix: the remaining window | Step 3 now waits until every replica reports the new `kek_id`. Step 7 destroys the offline copies only after a second `status`, a day later, still shows 0. A replica that seals with the old key after step 6 makes that one secret unopenable for now, but it can still be recovered from the offline copy | **Yes.** The "unrecoverable" outcome I described now needs a replica that reports nothing in step 3 and goes unnoticed for a day, and step 7 catches that |

### The new wrap lock (T25, T25b): what if a run dies while holding it?

**What the lock really does (Known, `rotation.sh:26`).** The lock is `pg_advisory_xact_lock(...)`, taken inside each one-secret transaction after `SET LOCAL lock_timeout = '200ms'`. So it serializes **transactions that change wraps**, not whole runs: two runs interleave secret by secret. That is enough. T25 failed because the two opposite `DELETE`s ran at once, each still seeing the other's row through its `EXISTS`. With the lock, the second `DELETE` runs only after the first commits, sees that the other wrap is gone, and deletes nothing (T25b ends with `new@v1`). §3 calls it "a lock that lets only one `nava-secrets` run change wraps at a time". Reword it to "one wrap-changing transaction at a time", so nobody later "fixes" it into a session lock.

| Failure while holding the lock | Result | K / I |
|---|---|---|
| The `nava-secrets` process crashes or is killed, and the client host stays up | Its operating system closes the socket. The server ends the session, rolls back the open transaction and releases the lock with it. At most that one secret's change is lost, and the next pass redoes it | Known (transaction-scoped advisory locks are released at commit or rollback, PostgreSQL 16 docs §13.3.5) |
| A second run waits for the lock | `lock_timeout` covers advisory lock waits too. After 200 ms it gets `55P03`, skips the secret and retries it next pass. That is safe: it slows rotation but never blocks a customer | Known (`lock_timeout` covers every lock wait) and T25b |
| **The operator host loses its network or freezes** with a transaction open (a half-open TCP connection) | The server sees no disconnect. The session stays `idle in transaction` until TCP keepalive notices, which is about 2 hours with Linux defaults. Meanwhile it holds (1) the advisory lock: every other run skips every secret, so it is safe but makes no progress; (2) the wrap it inserted, plus a `KEY SHARE` lock on that one `tenant_secret` row. A customer's `Replace` or `Delete` of **that one secret** waits on its `FOR UPDATE` for as long as its own statement or request timeout allows, then fails | Inferred (PostgreSQL lock rules; not spiked) |

**What to add to §3 (one line):** `nava-secrets` opens each session with `SET idle_in_transaction_session_timeout = '5s'` and `SET statement_timeout = '5s'`, and connects with `keepalives_idle=10`, `keepalives_interval=5` and `keepalives_count=3`. Each transaction does one guarded statement and commits, so 5 s is 25 times the lock wait and never hit in normal use. The server then ends a stuck session within about 5 s, and every lock is released with it. Add "a `nava-secrets` session killed mid-transaction while a `Replace` waits on that secret" to CI-K5.

**Smaller note:** `hashtext('nava_rekey')` is a PostgreSQL internal function, and its output isn't guaranteed to stay the same across major versions. If it changed, two `nava-secrets` builds on different PostgreSQL versions could take different locks. Use a fixed `bigint` constant named in the code.

With the timeout line above and the rewording, B1 is closed. I have no other items.
