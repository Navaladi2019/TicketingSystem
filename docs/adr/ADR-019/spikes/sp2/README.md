# SP-2: rule speed at 800,000 records

**In one line:** link conditions on ordinary records and the date sweep are fast enough; `round_robin` on one shared cursor, `least_open` in a large tenant and conditions on a record with 10,000 links are not.

**Verdict: FAIL** (TICK-1583, ADR-019 R2, `AR-TICK-1558-02`). Cells over 50 ms: `round_robin` (both tenants), `least_open` with all three teams (large tenant), and all eight cells from the 10,000-link record. The other 21 scored cells pass. The sweep passes.

> **This is the first run.** [ADR-019-A1](https://github.com/Navaladi2019/TicketingSystem/pull/1315) changes the design because of it. The second run is [prepared below](#second-run-prepared-not-yet-measured); these FAIL rows stay.

## What misses, and why

| Miss | p95 | Cause | Measured fix or split | p95 then |
|---|---|---|---|---|
| `round_robin`, 8 clients on one cursor | 149 ms large, 109 ms small | Queueing. D9 locks the cursor row first and holds it through the commit (about 6 ms here), so one rule does at most about 100 assignments a second | No change, a rule per client | 24 / 21 ms |
| | | | Claim the position in a short transaction of its own (changes D9) | 52 / 48 ms |
| `least_open`, large tenant, any team size | 66 to 84 ms | Work. It counts every open record of the team: about 27,000 index entries, 11 to 16 ms alone, more under 8 clients | Keep a count per person (`assignee_open_count`, new table) | 28 to 47 ms |
| 10,000 links, `count` | 346 to 699 ms | Work. It reads all 10,000 links and their records: 40,000 to 70,000 pages | Stop at the number the condition compares with, 1 client | 8 to 11 ms (was 41 to 80) |
| 10,000 links, `exists` | 81 to 90 ms | Queueing. All 8 clients lock the same record. The same test on a record with **no** hub takes 62 ms | No change, 1 client | 8 to 10 ms |

## Decisions needed

1. **`round_robin`:** recommended: keep D9 and state a limit of about 100 assignments a second per rule. The claim transaction gains little, costs a table and a commit, and still misses in the large tenant.
2. **`least_open`:** recommended: `assignee_open_count (tenant_id, principal_id, open_count)`, updated as the last statement before commit. It replaces the index `records_assignee_state` that this spike had to add. **Cost:** every write that changes an assignee or opens or closes a record must update it, and changing which states count as open needs a recount. Each extra writer is a place for it to drift. The 10-person team at 47 ms is close to the limit.
3. **`linked` count:** recommended: stop early at the compared number. No table changes.
4. **`linked` when nothing matches:** early stop doesn't help, since every link is read. 2 links deep from the 10,000-link record: 73 to 77 ms with 1 client. Reading at most 1,000 links per level gives 12 to 17 ms. Someone must decide what a step does past that bound.
5. **The 10,000-link cells:** 8 clients on one record can't pass, whatever the condition costs: 62 ms is the lock queue. Recommended: score them with one client.

**Unaffected:** the annex section 1 link tables and their five indexes, and the sweep's tables.

## Scored cells

p95 of three 20 s repeats after 10 s of warm-up, 8 clients, as `nava_worker`. Large tenant 400,000 records, small 44,444.

| Cell | Tenant | p95 of each repeat (ms) | Median p95 (ms) | tps | Limit 50 ms |
|---|---|---|---|---|---|
| fixed | large | 25.20 / 19.06 / 32.59 | 25.20 | 416 / 504 / 309 | PASS |
| round_robin | large | 186.40 / 93.21 / 149.36 | 149.36 | 57 / 108 / 100 | **FAIL** |
| least_open team1 | large | 68.95 / 67.14 / 69.35 | 68.95 | 145 / 150 / 159 | **FAIL** |
| least_open team2 | large | 68.57 / 64.99 / 66.01 | 66.01 | 142 / 147 / 147 | **FAIL** |
| least_open team3 | large | 83.94 / 86.95 / 78.15 | 83.94 | 115 / 117 / 122 | **FAIL** |
| linked exists 1 src | large | 25.93 / 25.20 / 32.49 | 25.93 | 388 / 419 / 354 | PASS |
| linked exists 1 tgt | large | 25.49 / 22.08 / 29.00 | 25.49 | 383 / 453 / 420 | PASS |
| linked exists 2 src | large | 25.92 / 21.38 / 22.18 | 22.18 | 377 / 457 / 441 | PASS |
| linked exists 2 tgt | large | 26.40 / 43.95 / 31.73 | 31.73 | 373 / 275 / 382 | PASS |
| linked count 1 src | large | 37.90 / 22.42 / 20.88 | 22.42 | 323 / 436 / 467 | PASS |
| linked count 1 tgt | large | 24.36 / 21.67 / 20.70 | 21.67 | 404 / 455 / 479 | PASS |
| linked count 2 src | large | 26.38 / 33.04 / 32.79 | 32.79 | 380 / 370 / 366 | PASS |
| linked count 2 tgt | large | 31.04 / 22.59 / 20.89 | 22.59 | 354 / 436 / 457 | PASS |
| fixed | small | 23.48 / 32.75 / 67.55 | 32.75 | 427 / 386 / 270 | PASS |
| round_robin | small | 109.29 / 110.00 / 81.35 | 109.29 | 88 / 107 / 115 | **FAIL** |
| least_open team1 | small | 85.00 / 35.57 / 28.75 | 35.57 | 171 / 312 / 343 | PASS |
| least_open team2 | small | 39.80 / 51.73 / 28.20 | 39.80 | 273 / 247 / 346 | PASS |
| least_open team3 | small | 43.05 / 38.28 / 50.28 | 43.05 | 242 / 263 / 192 | PASS |
| linked exists 1 src | small | 30.13 / 28.46 / 22.84 | 28.46 | 383 / 439 / 430 | PASS |
| linked exists 1 tgt | small | 25.33 / 32.40 / 44.09 | 32.40 | 394 / 369 / 289 | PASS |
| linked exists 2 src | small | 36.84 / 20.68 / 24.86 | 24.86 | 243 / 476 / 399 | PASS |
| linked exists 2 tgt | small | 28.12 / 22.48 / 23.39 | 23.39 | 367 / 429 / 416 | PASS |
| linked count 1 src | small | 27.59 / 30.70 / 44.45 | 30.70 | 368 / 388 / 299 | PASS |
| linked count 1 tgt | small | 51.27 / 21.31 / 22.44 | 22.44 | 280 / 466 / 441 | PASS |
| linked count 2 src | small | 26.43 / 32.49 / 22.02 | 26.43 | 390 / 349 / 443 | PASS |
| linked count 2 tgt | small | 29.02 / 23.19 / 23.98 | 23.98 | 416 / 441 / 412 | PASS |
| 10,000 links: exists 1 src | large | 80.85 / 87.67 / 75.68 | 80.85 | 121 / 114 / 126 | **FAIL** |
| 10,000 links: exists 1 tgt | large | 81.35 / 319.81 / 77.38 | 81.35 | 122 / 45 / 126 | **FAIL** |
| 10,000 links: exists 2 src | large | 81.45 / 94.18 / 85.89 | 85.89 | 121 / 106 / 114 | **FAIL** |
| 10,000 links: exists 2 tgt | large | 123.86 / 90.31 / 80.94 | 90.31 | 112 / 111 / 117 | **FAIL** |
| 10,000 links: count 1 src | large | 357.67 / 396.88 / 412.54 | 396.88 | 27 / 24 / 24 | **FAIL** |
| 10,000 links: count 1 tgt | large | 345.58 / 557.12 / 310.71 | 345.58 | 27 / 25 / 29 | **FAIL** |
| 10,000 links: count 2 src | large | 579.18 / 705.68 / 698.53 | 698.53 | 16 / 14 / 15 | **FAIL** |
| 10,000 links: count 2 tgt | large | 694.99 / 803.89 / 687.51 | 694.99 | 13 / 11 / 13 | **FAIL** |

`src` / `tgt`: the step's record is the source / target of the first link. team1, 2, 3: 10, 50, 200 people.

## Reported, not scored

| Cell | Result |
|---|---|
| `round_robin`, 50 clients on one cursor | p95 1,410 ms large, 1,426 ms small; 101 assignments a second |
| Sweep day, 10,000 due records on `rfv_ts` | 68 s, all settled (limit 50 minutes); 6.8 ms a record |
| Sweep day, 10,000 due records on `px_ts_1` | 82 s, all settled; 8.2 ms a record |
| The same day swept twice | 0 fired |
| Publish, type D (no links): change cardinality / remove | 36 / 34 ms large, 15 / 15 ms small |
| Publish, type A (links in use): change cardinality / remove | refused in 1.4 / 0.5 ms large, 14 / 6 ms small |

**Locks at publish:** a row lock on the one `record_link_types` row, held until the publish commits, so only new links of that type wait. On `record_links` only `RowShareLock`, which doesn't block reads or writes. The check for D reads the tenant's whole slice of `record_links_source_type` (47 ms). No index led by `link_type` is needed.

### Cause and candidate cells

1 client: 3 s of warm-up, 10 s a repeat. `existsnone`: no linked record matches, on a field without an index. `countcap`: stops at 11 rows. `walkcap`: as `existsnone`, reading at most 1,001 links per level.

| Cell | Tenant | p95 of each repeat (ms) | Median p95 (ms) | tps | Limit 50 ms |
|---|---|---|---|---|---|
| least_open team1, 1 client | large | 13.17 / 12.30 / 20.25 | 13.17 | 95 / 98 / 74 | PASS |
| least_open team2, 1 client | large | 17.61 / 13.84 / 12.89 | 13.84 | 75 / 90 / 94 | PASS |
| least_open team3, 1 client | large | 16.10 / 18.52 / 14.69 | 16.10 | 76 / 67 / 82 | PASS |
| round_robin, a rule per client | large | 23.86 / 27.64 / 22.00 | 23.86 | 435 / 321 / 445 | PASS |
| round_robin, a rule per client | small | 23.63 / 21.49 / 20.41 | 21.49 | 422 / 441 / 458 | PASS |
| fixed, 8 clients on one ordinary record | large | 60.24 / 66.53 / 62.29 | 62.29 | 165 / 147 / 152 | **FAIL** |
| fixed, 1 client | large | 8.06 / 9.15 / 8.71 | 8.71 | 156 / 141 / 152 | PASS |
| 10,000 links: exists 1 src, 1 client | large | 9.12 / 8.66 / 11.50 | 9.12 | 148 / 141 / 116 | PASS |
| 10,000 links: exists 1 tgt, 1 client | large | 8.91 / 8.28 / 8.14 | 8.28 | 153 / 154 / 146 | PASS |
| 10,000 links: exists 2 src, 1 client | large | 8.16 / 10.25 / 10.71 | 10.25 | 149 / 135 / 123 | PASS |
| 10,000 links: exists 2 tgt, 1 client | large | 9.49 / 8.79 / 13.36 | 9.49 | 142 / 149 / 109 | PASS |
| 10,000 links: count 1 src, 1 client | large | 41.62 / 34.69 / 44.52 | 41.62 | 27 / 33 / 27 | PASS |
| 10,000 links: count 1 tgt, 1 client | large | 44.60 / 41.23 / 38.29 | 41.23 | 28 / 32 / 29 | PASS |
| 10,000 links: count 2 src, 1 client | large | 65.31 / 64.64 / 61.13 | 64.64 | 18 / 18 / 18 | **FAIL** |
| 10,000 links: count 2 tgt, 1 client | large | 87.60 / 74.97 / 80.01 | 80.01 | 14 / 15 / 14 | **FAIL** |
| 10,000 links: countcap 1 src, 1 client | large | 8.52 / 8.09 / 8.46 | 8.46 | 143 / 154 / 147 | PASS |
| 10,000 links: countcap 1 tgt, 1 client | large | 12.02 / 8.56 / 8.12 | 8.56 | 120 / 147 / 149 | PASS |
| 10,000 links: countcap 2 src, 1 client | large | 13.02 / 10.45 / 10.88 | 10.88 | 87 / 127 / 128 | PASS |
| 10,000 links: countcap 2 tgt, 1 client | large | 9.99 / 9.82 / 9.33 | 9.82 | 126 / 133 / 139 | PASS |
| 10,000 links: existsnone 1 src, 1 client | large | 37.84 / 53.91 / 39.67 | 39.67 | 29 / 24 / 30 | PASS |
| 10,000 links: existsnone 1 tgt, 1 client | large | 45.73 / 42.90 / 37.02 | 42.90 | 28 / 28 / 31 | PASS |
| 10,000 links: existsnone 2 src, 1 client | large | 65.25 / 73.28 / 74.36 | 73.28 | 17 / 15 / 16 | **FAIL** |
| 10,000 links: existsnone 2 tgt, 1 client | large | 72.21 / 88.88 / 77.42 | 77.42 | 15 / 13 / 15 | **FAIL** |
| 10,000 links: walkcap 1 src, 1 client | large | 11.65 / 14.70 / 11.49 | 11.65 | 109 / 83 / 106 | PASS |
| 10,000 links: walkcap 1 tgt, 1 client | large | 12.36 / 14.38 / 12.40 | 12.40 | 99 / 90 / 98 | PASS |
| 10,000 links: walkcap 2 src, 1 client | large | 16.38 / 22.42 / 16.01 | 16.38 | 77 / 71 / 78 | PASS |
| 10,000 links: walkcap 2 tgt, 1 client | large | 16.56 / 19.11 / 17.12 | 17.12 | 70 / 68 / 68 | PASS |

Candidates, measured as the scored cells are:

| Cell | Tenant | p95 of each repeat (ms) | Median p95 (ms) | tps | Limit 50 ms |
|---|---|---|---|---|---|
| round_robin_claim | large | 97.03 / 52.08 / 48.73 | 52.08 | 179 / 274 / 278 | **FAIL** |
| least_open_counter team1 | large | 35.45 / 47.04 / 56.00 | 47.04 | 392 / 356 / 336 | PASS |
| least_open_counter team2 | large | 31.90 / 27.65 / 26.85 | 27.65 | 397 / 421 / 429 | PASS |
| least_open_counter team3 | large | 45.75 / 26.45 / 53.45 | 45.75 | 325 / 438 / 329 | PASS |
| round_robin_claim | small | 65.35 / 47.31 / 48.00 | 48.00 | 239 / 284 / 284 | PASS |
| least_open_counter team1 | small | 36.23 / 29.17 / 29.93 | 29.93 | 371 / 418 / 404 | PASS |
| least_open_counter team2 | small | 34.37 / 27.51 / 29.74 | 29.74 | 366 / 420 / 391 | PASS |
| least_open_counter team3 | small | 39.51 / 64.12 / 45.47 | 45.47 | 332 / 327 / 347 | PASS |

After each candidate repeat: every claimed position distinct, the cursor equal to the number of claims, and the kept counts equal to the seed plus the steps run.

## Method

- **Host:** laptop, Intel i7-1260P (16 threads), 24 GB for the Docker VM (WSL2, kernel 5.15), NVMe. `postgres:16.10`: `shared_buffers` 2 GB, `effective_cache_size` 6 GB, `max_wal_size` 8 GB, `work_mem` 4 MB, `jit` off, `fsync` and `synchronous_commit` on.
- **Noisy host, flagged.** The local stack and desktop apps ran alongside; the CPU clock moved between about 58% and 82%. A fixed CPU probe took 0.67 to 1.20 s, and one flush (`fdatasync`) 1 to 4 ms, with one reading of 15 ms. Single repeats jump (320 ms in one `exists` cell); medians are stable.
- **Data:** as the brief says. Every repeat starts from a copy of the seed, because the cells move open records to one team.
- **Correctness,** at 20,000 and 800,000 records: one key run twice writes once; 50 clients on one cursor took 1,000 distinct positions, 5 per person; tenant 1's step left tenant 2's rows unchanged.
- **Plans at 20,000:** one whole-tenant read found and fixed. `least_open` read 37,399 pages (59 ms); with `records_assignee_state (tenant_id, assignee_id, state)` 461 pages (3.2 ms). The index is 6 MB at 800,000 records. Its write cost was not measured.
- **Not used:** a first run on mains stopped in repeat 2 of 3 and had no restore between repeats. It misses the same cells, plus the small tenant's teams of 10 and 50 on two-repeat medians of 56 and 60 ms. A second run was on battery at about 30% clock and overlapped another, so it was discarded.
- **Sweep driver changed after its timed run:** it now opens transactions with `tenancy.InTenantTx`, as the lint gate requires; the statements are the same, but the page read is no longer `REPEATABLE READ`. Checked at 20,000 records only: 250 due, 250 fired, 5 ms a record, and a second sweep fires nothing.
- **Not measured:** the Go activity itself (the SQL runs from `pgbench` over a local socket, so the network to the database is not included), and the counter's cost on other write paths.

Reproduce: `sh bench/adr019-sp2/run.sh setup seed check sweep cells rr50 publish split fixes`. Raw lines: [results.txt](results.txt). Plans: [plans.md](plans.md).

## Second run: prepared, not yet measured

It scores the cells of ADR-019-A1, "Second SP-2 run: what must pass". No timed cell has run; every cell was started once for 1 second at 20,000 records to show that it works.

**Fixed before the run:**
- **Scored order of writes:** the record update, with its count trigger, then audit, key and outbox, as the write pipeline does it. The count rows stay locked through those statements. The same step with the record update last is also measured, **reported only**.
- **Total links a person or an AI may read:** 5,000, 10,000 and 20,000. A refusal past the limit is cheap, because links are counted before any record is read. So each limit also gets a cell that reads **exactly** that many links and answers. A limit passes only if both cells do, and the limit becomes the largest that passes.
- **To notice the limit, one link more than it is read:** 1,001 per level, and the limit plus 1 in total. No record is read for it.
- **Reader's filter:** requester, assignee or one of three groups, in the form `internal/authz/plan.go` renders. A policy with regions or shares costs more and isn't measured.
- **The large tenant gets about 63,000 more links** for these cells, and 5% of people are switched off.

**Correctness, at 20,000 records plus a check tenant of 36,000: 29 of 29 checks pass.**

| Check | Result |
|---|---|
| 50 tickets at once, ten equally busy people, 20 bursts | Most for one person: 12 (limit 15); 7 to 9 in 17 of the bursts |
| 10,000 links of which 3 match at the second level | "Too many", for `exists` and `count` |
| Exactly 1,000 links / 1,001 links | Exact answer / "too many", also when a match was found |
| One record reached by two paths | Counted once |
| 3 visible and 10,000 hidden links; 3 visible and 2,000 hidden at the second level | Same answer as with only the 3 |
| Exactly at the total limit / one link past it | Exact answer / refused |
| Mixed creates, reassignments, state changes and deletes, 20 clients | 0 wrong counts |
| Three recounts during those writes | 0 wrong counts |
| Counts damaged on purpose, then repaired | Damage seen, then 0 wrong counts |
| Other tenants' counts after all of it | Unchanged |
| People switched off, 800 assignments | Never chosen |
| One key run twice; 950 turns over 190 available people | Writes once; 5 turns each |

**Plans at 20,000 records:** one whole-table read found and fixed. With a limit of 20,000 the planner preferred to scan `records` for a reader's filter. The query now forces one primary key lookup per link.

Run it, in a CPU slot: `SP2_ID=a1 SP2_NO_CANDIDATE=1 BENCH_KEEP=1 sh bench/adr019-sp2/run.sh setup seed a1base a1fill a1explain a1cells`. Steps and SQL: `a1.sh`, `gen_a1.sh` and `06_a1_migration.sql` to `09_a1_check_tenant.sql` in `bench/adr019-sp2/`.
