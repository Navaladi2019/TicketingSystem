# Postgres & Data Modeling Specialist, re-check

> Copied from TICK-478, comment `01a2b1d5-f277-738d-a879-a1e6555a1974`, 2026-12-26. The RFC was numbered RFC-053 then; it is RFC-055 now, and ADR-027 became ADR-030.

## Critique, round 2: Postgres & Data Modeling

**B1 to B3 are resolved. SP-1 doesn't yet measure what D3's reopening rule needs: as written, it could reopen D3 when nothing is wrong.** That takes five text changes in SP-1, which can go straight into the ADR. No new round is needed, because SP-1 blocks the scheduler story, not the ADR.

| Item | Verdict | Why |
|---|---|---|
| **B1** digest has no place | **Resolved** | A delivery has its own id, and P4 is reworded. A digest row fits R1's table without a key change |
| **B2** lease and the 10-minute wait | **Resolved** | 2-minute lease with a 60 s limit on the work before the final step, then 11 minutes from `committing`. An old attempt or a lapsed lease changes 0 rows, and the message isn't ended |
| **B3** scheduler's rights | **Resolved** | Muted and read are checked after claiming, by the worker role. The scheduler can finish a row only as `expired`, `unknown` or `cancelled` |

I re-ran the attached script on PostgreSQL 16.10 and got the same results in every case.

### SP-1 against the reopening rule

The rule is "both designs miss a mark at 1,000 tenants". Change these before the harness is written:

| # | Problem | Change |
|---|---|---|
| 1 | **The noisy-tenant mark can't be met, whatever the database does.** The quiet tenants have 99,900 mails waiting (999 × 100). If each of the 4 workers sends one mail at a time at 50 ms, that is at most 80 mails a second, so the quiet mails alone take over 20 minutes. The mark is 5 s | Keep the noisy tenant's 1 million waiting. Let the quiet tenants' mail **arrive during the run**, 20 a second in total. State how many mails a worker sends at once |
| 2 | **The poll mark is set only for 10,000 tenants,** but D3 is judged at 1,000 | Apply the 50 ms mark at both sizes |
| 3 | **"A mark" includes the inbox page,** which has nothing to do with the scheduler | Only the three claiming marks (poll, mails per second, quiet tenants) can reopen D3. A missed inbox mark changes R1's indexes |
| 4 | **One result has no row:** the index misses at 1,000, and the next-due table passes there but misses at 10,000 | R1 gets the table, D3 stands, and installs get the published limit |
| 5 | **The poll must be the whole scheduler round:** claiming, expiry and lapsed leases. The due index can't find a lapsed lease by `lease_until`. With 50,000 waiting rows, that search read the whole table (667 pages) to find 1 row | Set `due_at` to the lease end whenever `lease_until` is set, so one index serves claiming and lapsed leases (154 pages for the same row, 50 tenants). Measure the full round |

**For the harness:** run the 1,000-tenant cases first, because they decide D3. Then a slot that runs out still answers the main question. Measure the 100 mails a second with 4 workers.

Point 5 needs no new column, right or index.

VERDICT: APPROVE. B1 to B3 are closed. The five SP-1 changes go into the ADR text, and must be there before the CPU slot is requested.

RESULT: DONE
