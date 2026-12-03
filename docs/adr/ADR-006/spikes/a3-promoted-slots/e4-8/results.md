# E4-8: the two unscored equality cells on the shipped slot indexes, and the post-ready window

TICK-1236, ADR-006-E4 E4-8, Performance pending (tuning evidence, not a gate). This was run in the owner's CPU slot on 2026-12-03 from 12:44 to 13:01 UTC.

## Setup

| Item | Value |
| --- | --- |
| Commit | `a86c29e2` (`main`, after the S21d merge) plus this harness |
| Harness | `sh scratch/field-index-measured/e48.sh`: `TestFieldIndexPerf800k`, phase `e48` |
| Data | 800k records, one 400k ticket type, 8 clients, 20 s per cell, real handler, as `nava_app` under forced RLS with `plan_cache_mode = force_custom_plan` |
| Indexes | T1's migrations as shipped: `records_px_<s>_grp` and `_plain`, key `(..., px_<s>[, assignment_group_id], px_list_at DESC, id DESC)`, partial on `px_<s> IS NOT NULL` |
| List SQL | `main`'s own `slotTerm` (A3-6), with no scratch hook |
| Promotion | pk to slot 2, tier to slot 3, then priority to slot 4. Each is a keyset sweep of 400 batches of 1,000 rows, one transaction per batch, as a column-list UPDATE of the `px_*` columns, followed by state `ready`, with autovacuum on. pk's value comes from TICK-1039's fixture, because pk is not in `data`. |
| PostgreSQL | 16.10 in Docker. `shared_buffers` 2.5 GB, `work_mem` 4 MB, `random_page_cost` 4, `jit` off, fsync on |
| Host | Windows 11 (MINGW64_NT-10.0-26300), Docker 29.9.3, WSL2 VM with 16 CPUs and 24.5 GiB |
| Other containers | Only the platform's `multica-*` containers. A `nava-s21b-*` stack came up at 12:37Z, so the start waited until it left at 12:43Z. |
| Transport floor | `SELECT 1` with 8 clients: p50 1.16 ms, p95 2.58 ms |

## Host gate: FAILS, so nothing is scored

On the settled table, TICK-1205's gate requires each no-filter control to have p95 ≤ 80.3 ms:

| Control | p95 ms | p50 ms | Page server ms |
| --- | --- | --- | --- |
| a6 | **125.7** | 76.9 | 3.7 |
| a26 (reported, not gated) | 131.4 | 78.3 | 2.8 |
| no ACL | **109.7** | 53.9 | 1.5 |

The controls' plans read 51 rows in 1.5–3.7 ms of server time, so the extra ~100 ms is in the request path, not in PostgreSQL. This is the offset T9 recorded on this host (108.5 ms then); TICK-1009 measured 46–52 ms here on 2026-11-28. Under the issue's rule, the cells below are recorded but not scored.

## The two cells (A3-7 line: 150 ms)

| Cell | p95 ms | p50 ms | n | Page server ms | Slot scan | T9 on the old key |
| --- | --- | --- | --- | --- | --- | --- |
| `text eq` 10% (tier v10, 39,642 rows), a26 | 122.3 | 62.8 | 2196 | 4.3 | `records_px_text_1_plain`, returned 51 (51 + 149 filtered = 200 visited) | 168.9; read 10,278 |
| pk anti-correlated 2% (pk 40, the 8,000 oldest), no ACL | 131.2 | 61.8 | 2237 | 2.2 | `records_px_num_2_plain`, returned 51, 0 filtered | 155.4; read 8,000 |

- **Plans.** Both cells now walk the slot index in `px_list_at DESC` order and stop at the page (51 rows). Under T9's old key they had to read every visible match and then sort. The `px_list_at` key removes that sort for equality.
- **a26 rows.** The planner chose `_plain`, not `_grp`, and filtered on the ACL's 13 groups: it visited 200 index entries for 51 rows. That is over the issue's expected ≤ 102, but it took 0.46 ms. The other three ACL branches read 34, 6 and 0 rows. The total page is 2.1 ms execution plus 1.7 ms planning.
- **Reading.** Both cells come in under 150 ms even on a host whose controls are about 2× the gate, with 2–4 ms in PostgreSQL. A quieter host can only lower the p95, so this is a pass on a slower host. T9 called that kind of result robust, but the gate rule still marks these cells unscored.

## Item 3: the window right after `ready` (TICK-1248)

`records` when priority's sweep reached `ready`: 74,453 dead tuples (the kit had about 75k), autovacuum 5 times and autoanalyze 7 times during the sweeps. The last autoanalyze ran during priority's sweep.

| Cell (admin) | At `ready`: p95 / p50 ms | Page server ms | After `VACUUM (ANALYZE) records`: p95 / p50 ms | Page server ms |
| --- | --- | --- | --- | --- |
| No filter | 93.3 / 42.3 | 1.0 | 104.5 / 59.7 | 1.7 |
| `priority=3` (200,015 rows, slot 4) | 102.9 / 52.5 | 1.1 | 149.9 / 77.8 | 1.1 |
| For reference, the side-table twin before the sweeps | 107.8 (no filter), 112.4 (`priority=3`) | 1.2 / 2.8 | | |

- At `ready` and after settling, the plans are the same: `records_px_text_2_plain` returns 51 rows, with 0.5–0.6 ms execution. Only the estimate moved (44,378 rows before the ANALYZE, 49,016 after) and it did not change the plan.
- **This harness does not reproduce kit run 3's gap** (slot 89 / 291 ms against side 47 / 60 ms). With 74k dead tuples and partly stale statistics, PostgreSQL still serves the `priority=3` page in about 1 ms. The p95 differences above are request-path noise of the same size as the gate failure.
- **No fix task is proposed.** An `ANALYZE records` before the flip to `ready` would not change these plans. The kit's gap is outside this plan: its stack has pgbouncer, the full services and 20 autovacuum runs. If it shows up again, the next step is to capture the kit's own `EXPLAIN (ANALYZE, BUFFERS)` at `ready`, not to change the sweep.

## Storage

After the three promotions and `VACUUM (ANALYZE)`, `records` is 1,574 MB heap and 1,202 MB indexes (1,250 / 764 MB before). Slot index sizes (400k rows each):

| Index | Size |
| --- | --- |
| `records_px_num_2_grp` | 88 MB |
| `records_px_num_2_plain` | 73 MB |
| `records_px_text_1_grp` | 58 MB |
| `records_px_text_1_plain` | 48 MB |
| `records_px_text_2_grp` | 52 MB |
| `records_px_text_2_plain` | 43 MB |

## Files

`raw.md` (the run's report), `explain.md` (every cell's statements and plans), `host.txt`, `contention.txt` (other containers' CPU every 10 s).
