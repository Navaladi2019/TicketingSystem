# ADR-006-E3 E3-2: SP-4 delete-tail diagnostic (recorded, not scored)

TICK-1213. Recorded only: this run scores nothing and does not gate T1 (E3-2). Raw files in this folder:
- `e3-2-raw.md`: the harness report, with per-cell and per-second tables and every delete over 40 ms.
- `e3-2-docker-stats.txt`: `docker stats`, sampled back to back.
- `e3-2-hostcpu.txt`: Windows host counters every second (`scratch/field-index-measured/hostsample.ps1`).
- `e3-2-pglog.txt`: the server log, with `log_checkpoints`, `log_autovacuum_min_duration=0` and `log_lock_waits`.
- `e3-2.host`: host details.

## Run

| Item | Value |
| --- | --- |
| When | 2026-11-29, 18:02–18:51Z, one uninterrupted run. The host was released by the workspace owner. The 14:49Z attempt died after 29 of 30 cells; it is discarded and not used here |
| Commit | `2fbd3071` (PR #999). `NAVA_PERF_SP4_DIAG=1`, `NAVA_PERF_CONTENTION_SECONDS=0`, no quick mode |
| Host | Windows 11 (26300), Docker 29.9.3 on WSL2: 16 vCPU, 24.5 GiB. PostgreSQL 16.10, P3-01 memory settings, `fsync=on`, `synchronous_commit=on` |
| Data | 800k seed, 400k in the large type, churned heap as in SP-4. 8 clients |
| Cells | delete (6,400 per cell) and 2a promoted-field update (30 s per cell). 5 alternating reps of D7 / group / group + plain = 30 cells, 0 errors |
| Other containers | `multica-*` only, each ≤ 4.5% CPU in every sample during the cells |
| Transport floor | p50 0.58 ms, p95 1.30 ms |

## Delete (line 3 shape: p95 ≤ 1.15 × D7 mean)

| Arm | p95 per rep, ms (1–5) | mean | ratio to D7 | median | high cells (> 44.3 ms) |
| --- | --- | --- | --- | --- | --- |
| D7 | 41.7, 25.9, 25.9, 23.8, **75.4** | 38.5 | 1.000 | 25.9 | 1 |
| group | 22.7, 27.3, 22.5, 22.4, 26.4 | 24.3 | 0.630 | 22.7 | 0 |
| group + plain | 24.6, **61.0**, 23.1, 22.3, 25.6 | 31.3 | 0.813 | 24.6 | 1 |

**This time the tail hit D7 too.** There were two high cells: one D7 (rep 5) and one slot cell (group + plain, rep 2). Only 1 of the 10 slot cells is high.

## The two high cells line up with host disk saturation

Host `% Disk Time` (Windows `PhysicalDisk(_Total)`), per cell:

| Cell | mean | max | seconds ≥ 300% |
| --- | --- | --- | --- |
| group + plain delete rep 2 (high) | 365 | 825 | 5 of 10 |
| D7 delete rep 5 (high) | 267 | 648 | 3 of 11 |
| the other 13 delete cells | 7–47 | ≤ 131 | 0 |
| the 15 update cells | 5–141 | ≤ 250 | 0 |

- **Only two cells in the run have any second at ≥ 300% disk time, and they are the two high delete cells.**
- **Inside those cells, latency rises when the disk saturates.** In group + plain rep 2, per-second p95 is 18–29 ms until 18:34:48. From 18:34:49 it is 56–132 ms, with one op at 1,833.6 ms at 18:34:59, while disk time sits at 496–825%. In D7 rep 5, p95 is 16–28 ms, then 41–138 ms from 18:46:35, with ops of 429.8 ms and 818.9 ms.
- **The slow deletes wait on WAL flushes.** Across all 2,421 deletes over 40 ms, the sampled `nava_app` waits are `LWLock:WALWrite` 12,675 and `IO:WALSync` 2,333, against `Client:ClientRead` 202 and `LWLock:LockManager` 62. In other words, commits wait for `fsync` of WAL.
- **It is not a checkpoint phase.** The checkpointer was spreading writes (`CheckpointWriteDelay`, 270 s per checkpoint) through every cell, clean and high alike. None started or completed inside a high cell.
- **It is not vacuum.** No autovacuum ran on `records` or `audit_log` during a high cell. Only `idempotency_keys` was vacuumed, for less than 1 s at 18:34:45, four seconds before the stall began and while latency was still normal.
- **It is not another container.** `multica-*` stayed at 0.1–4.4% CPU throughout.
- **Inferred:** CPU use by the WSL VM (`vmmemwsl`) *fell* during the stalls, from about 450% to 90–190%, while disk time rose. So the database was doing less work, not more. That points to disk contention from outside the database. The top host processes in those seconds include `wabpoes`, `MsMpEng` (Defender), `SearchIndexer` and `System`. The counters do not identify which process drove the disk.

## 2a, promoted-field update (5 reps)

| Arm | p95 per rep, ms (1–5) | mean | ratio to D7 |
| --- | --- | --- | --- |
| D7 | 111.7, 112.8, 123.3, 114.2, 110.9 | 114.6 | 1.000 |
| group | 103.7, 143.9, 101.9, 121.3, 112.8 | 116.7 | 1.019 |
| group + plain | 103.3, 106.2, 141.3, 101.9, 107.7 | 112.1 | **0.978** |

The marginal cost of the plain index over group only is −4.6 ms p95 (within noise) and −6.0 kB WAL per op. The TA's proposed E3-4(d) threshold is 1.265, so with the plain index 2a is well inside it. SP-4's 1.207 is not reproduced.

## Against E3-2's reopen trigger

- **Rev 0 trigger** (≥ 2 of 10 slot cells high while D7 stays clean): **does not fire.** One slot cell is high, and D7 has a high cell too.
- **The TA's proposed rev 1 trigger** (≥ 2 slot cells high, the slot share ≥ 2 × D7's, and no shared or external cause): **does not fire.** One slot cell is high against one D7 cell, and both sit inside a host disk burst outside the database.

Reading (recorded, not scored): the ~49 ms delete cells in SP-4 match a host-level WAL-`fsync` stall that hits any arm. They are not a delete-path cost of the slot design. Nothing here changes T1.

One minor note: the SIGHUP that turned the logging on also logged `shared_buffers cannot be changed without restarting`. That is expected, because the container starts with `-c shared_buffers`. The logging parameters were applied, as the log shows.
