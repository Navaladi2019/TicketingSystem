# ADR-006-A2 A2-8 (2), (2a), (3a): budget check and S-A2-cancel (TICK-1048, TICK-1083)

Scope: PLAN-007-A2 T-A2-4. The run used the T-A2-2 code (TICK-1046, PR #827,
head `bc81fe34`) with `CountBudget` = 200 ms in force. Harness:
`internal/server/records_a2_gate_perf_integration_test.go` (`TestA2Gate`, tags
`integration perf`, not in CI). Runner: `scratch/tick-1048-a2-gate/run.sh`.
Raw output: `docs/data/adr-006-a2-gate/run-N/`. TICK-1083 (T-A2-4b) added the
spill-then-cancel and parallel-plan cells: see
[its section](#tick-1083-t-a2-4b-spill-then-cancel-and-parallel-plan-cells).

## (3e) serial-count check (TICK-1098, ADR-006-E2 E2-4)

## (3e) verdict: PASS (window 8, 2026-12-05, with `a50` carried over from window 7)

| Cell | Window, harness head | Arm A `unknown` (pA) | Arm B `unknown` (pB) | Margin, limit pB + margin | Arm A whole-request p95 | Plan check | Cell |
| --- | --- | --- | --- | --- | --- | --- | --- |
| band (ii) `kp = 3`, agents | 8 (2026-12-05 02:56–03:09Z), `78995ef5`, `NAVA_E3_CELLS=band2` | 0 of 2,540 (0.0000) | 0 of 2,311 (0.0000) | 0.0100, 0.0100 | **132.3 ms** (limit 350) | (reported only) no `Gather` in either arm | **PASS** |
| `a50, pk = 3` | 7 (2026-12-04 17:06–17:21Z), `b7bd6ad8`, carried over | 823 of 989 (0.8322) | 944 of 1,009 (0.9356) | 0.0284, 0.9639 | 285.2 ms (not gated) | no `Gather` under A; under B a `Gather` that launched workers, peak 7 | **PASS** |

- **Overall:** `e3Verdict` gave **(3e) PASS**, on the carried `a50` line plus window 8's band (ii) line. Neither cell has an arm-A failure or an INCONCLUSIVE reason.
- **Code under test in both windows:** T-E2-1 on `bdbf14e7` (S21c), with the same seed recipe. Window 8's harness differs from window 7's only in band (ii)'s gate path (ruling (c); the Technical Architect approved `78995ef5` on the carry-over).
- **(3a) leak check:** PASS in window 8. `pg_ls_tmpdir()` listed 0 files after the run and 60 s later. Band (ii) doesn't spill (`temp_files` +0), so the spill reading is window 7's: 1,530 temp files (3.96 GB) over the blocks, with 0 files left afterwards.

**(3e) INCONCLUSIVE, window 7 (2026-12-04 17:06–17:21Z, quiet host).**
- **`a50, pk = 3` passes:** arm A answered `unknown` 83.2% of the time (n 989)
  against arm B's 93.6% (n 1,009). Arm A has no `Gather`; arm B has a
  `Gather` and peaked at 7 workers.
- **Band (ii) was void at calibration.** Its control did not settle. With
  PostgreSQL quiet and the floor passing on 5 of 6 readings, its p50 rose
  from 30.0 ms to 47–56 ms after the first reading, and no three readings
  in a row came within 1.15x. The verdict rule makes a void cell
  INCONCLUSIVE, so (3e) has no verdict yet (see "Window 7" below).

### Band (ii) gate deviation, window 8 on (2026-12-04)

The Technical Architect's ruling (c) on TICK-1098, quoted verbatim:

> (3e) band (ii), window 8 on: the (2a) control gate is not applied. The control readings are printed, not gated. Basis: window 7, on a quiet host with PostgreSQL idle in all 6 readings (no autovacuum, checkpoint or disk reads), showed the control drifting from p50 30 to 47–56 ms. Host load can only raise arm A's latency, so a p95 ≤ 350 ms cannot be a false PASS, and the floor gate (p50 ≤ 3 ms) still guards against a false FAIL. Band (ii) has read 0% `unknown` in both arms in every window, so it does not contribute to the share comparison. `a50, pk = 3` keeps the calibrated control gate (window 7: 98.9 ms). Ruled by the Technical Architect, 2026-12-04.

How the next run is scored:
- **Run mode:** `NAVA_E3_CELLS=band2` runs band (ii) alone, with the same seed
  and settle as window 7.
- **Band (ii) gating:** no calibration. Every block is gated on the floor
  only, before and after, with up to 2 reruns. The `host()` control readings
  are printed, not gated. A block that fails the floor three times makes the
  cell INCONCLUSIVE (host). That is the only way left for it to void.
- **The `a50, pk = 3` cell is carried over from window 7, not rerun:**
  - window 7 ran 2026-12-04 17:06–17:21Z, on harness `b7bd6ad8` and T-E2-1
    on `bdbf14e7`;
  - pA 0.8322 (n 989), pB 0.9356 (n 1,009), no errors;
  - no `Gather` under arm A; a `Gather` under arm B that launched workers,
    peak 7.

  `e3Verdict` gets these inputs together with the new band (ii) ones and is
  unchanged. `raw.md` prints both cells' lines.
- **Conditions for the carry-over.** Breaking any one voids `a50`:
  - the code under test stays T-E2-1 on `bdbf14e7`;
  - the seed recipe stays the same;
  - the harness diff since `b7bd6ad8` is band (ii)'s gate path only.

  The harness head of the band (ii) window will be recorded here with its
  result.

In window 6 the floor gate failed on 11 of 12 calibration readings. Other agents' `go`
and `golangci-lint` work was running on the Windows host during the slot,
and PostgreSQL itself was quiet (see "Window 6" below). In window 5 the
host was idle, but the fixed 80.3 ms control gate failed anyway. That led
to the per-cell calibrated gate (see "Control gate deviation").

### Control gate deviation, (3e) only (2026-12-03)

The Technical Architect ruled this on TICK-1098 on 2026-12-03 ("RULED:
accept, with three changes"). It replaces A2-8 (2a)'s fixed control gate
(1.1 x P3-36's 73 ms = 80.3 ms) for (3e) only. The (2) budget check is not
rerun. The pass line, ABBA, the verdict rule and the plan checks are
unchanged. The Solution Architect can fold this into the next ADR-006
erratum.

- **Why: the evidence is window 5's own readings.** On an idle host (floor
  0.55–1.13 ms, all passing), the `a50` control read 78.1, 80.5, 85.6, 79.9
  and 80.6 ms: a 1.10x spread sitting on 80.3. A gate that an idle host fails
  half the time measures the code, not the host. Band (ii)'s readings drifted
  94 → 143 → 128 → 182 → 182 → 117 ms, and its control n fell from 2,351 to
  1,008.
- **Per-cell calibration.** Before block 1 of each cell, take control-only
  readings: the same `host()` control, 8 clients, 15 s. Stop when three in a
  row have max/min <= 1.15 and all three floors pass, or after 6 readings.
  The cell's control gate is 1.1 x the median of the three. The cell is void
  (INCONCLUSIVE, host) if no stable three come up, or if the median is over
  150 ms. That cap is a sanity check with no measurement behind it.
  `raw.md` prints every reading, the chosen three and the gate. Each cell is
  calibrated separately because the fixture shrinks the agents' view between
  the two cells.
- **The floor gate is unchanged** (`SELECT 1` p50 <= 3 ms), and it judges
  every reading, calibration included. A failed floor breaks a run of three.
- **Band (ii) settle:** `CHECKPOINT`, then wait until no autovacuum worker
  runs on the database (at most 5 minutes), then 60 s. After that, the
  stability rule decides.
- **Recorded at every gate reading:**
  - the autovacuum workers on the database;
  - the checkpointer and bgwriter deltas;
  - the `pg_stat_io` deltas for client backends.

  PostgreSQL 16 has no `pg_stat_checkpointer` (it is new in 17). It keeps the
  checkpointer's counters in `pg_stat_bgwriter`, so the harness reads them
  from there. The counters flush up to about 10 s late, so a reading's deltas
  can include the end of the step before it.
- **Smoke mode** runs these paths too: 2 s readings, the settle capped at
  30 s + 5 s, a void calibration recorded and ignored.
- **Window 5's band (ii) readings would have voided that cell at calibration,
  before any block ran.** The ruling counts that as a finding about the seed,
  not the host.

Harness: `TestA2Gate` with `NAVA_PERF_SPIKE_CELLS=serial`
(`internal/server/records_e2_serial_perf_integration_test.go`). Runner:
`scratch/tick-1098-e2-3e/run.sh`. Raw output:
`docs/data/adr-006-a2-gate/run-e2-3e/window-N/`. Code: windows 1–4 ran on
T-E2-1 (TICK-1097) at `d814a15b`. Window 5 ran on its re-land on S21c
(PR #1040, `TICK-1159/s21c-e2` at `bdbf14e7`), with the harness at `43f981ce`.
PostgreSQL 16.10 in Docker 29.9.2–29.9.3 (WSL2 VM:
16 CPUs, 24.5 GiB), P3-01's memory settings, server parallel settings
`max_parallel_workers_per_gather = 2`, `max_parallel_workers = 8`,
`max_worker_processes = 8`. Seed: P3-36's 800k records (400k on the large
tenant) plus the kit's `kp`.

- **Arm A:** the shipped handler (`CountBudget` 170 ms; the savepoint `Exec`
  adds `SET LOCAL max_parallel_workers_per_gather = 0`). **Arm B:**
  `WithCountArm(140 ms, true)` (server settings). Both run on the harness's
  pool with no `gateCountTracer`, so no setting is forced.
- **Blocks:** 8 clients x 15 s, A, B, B, A. Each cell is its own ABBA: band
  (ii) runs before the S-A2-cancel fixture, which reassigns every large-tenant
  record, and `a50, pk = 3` runs after it. The (2a) gate runs before and after
  each block; adjacent blocks share the reading between them. A failed block
  is rerun up to twice. `parallel worker` backends are sampled every 50 ms.
- **Band (ii) deviates from the task's wording:** `filter[kp]=3` (48% of the
  type) over P3-36's agents (about 6% visible each), not Alice's default ACL.
  It is the stand-in (2) uses, and the Technical Architect accepted it for
  (3e) on 2026-11-23. No cell has a one-group caller. Right after the cell,
  `agent-1`'s count plan is recorded for both arms; it is reported only.
- **Verdict rule** (`e3Verdict`, tested by `TestE3Verdict`; the Technical
  Architect's rulings on TICK-1098, 2026-11-23). It is read in this order:
  - **FAIL:** a `Gather` under arm A; arm A's band (ii) p95 over 350 ms; 5 or
    more non-200 answers in arm A with none in arm B, on a cell that isn't
    void; or an `unknown` share over the margin on a cell that has no
    INCONCLUSIVE reason of its own, whatever the other cell says.
  - **INCONCLUSIVE:** a void cell (host gates); an arm with no samples; any
    other non-200 answer; no `Gather` in arm B's `a50` plan although workers
    ran; or arm B's `a50` launching no workers (plan and peak 0). A share over
    the margin on such a cell is noted and not scored.
  - **PASS** otherwise.
  - Under an INCONCLUSIVE, the report says which kind it is. "Sole reason: arm
    B launched no workers" is the only kind E2-4's bounded-tail argument can
    rest on, and only when both runs read so. Every other kind needs another
    run and keeps the merge gate closed.
  - Non-200 answers are counted per arm over the pooled blocks. `raw.md` holds
    the status and body of the first 3 per arm and cell. E2-4 doesn't mention
    errors: this is a harness rule.

| Window (UTC) | What happened |
| --- | --- |
| 1 (11-22 17:38-17:49) | Ran to the end. **INCONCLUSIVE (host):** block 1 (arm A) of both cells failed the control gate on all 3 tries. Control p95 before / after, ms (gate 80.3): band (ii) 131.8 / 125.4, 117.4 / 110.2, 136.6 / 139.4; `a50` 744.3 / 167.6, 174.9 / 97.1, 108.7 / 100.8. The floor also failed on `a50` tries 1 and 2 |
| 2 (11-22 17:52) | Lost. Docker and the WSL VM stopped answering at about 17:58, during the steps after the seed, and stayed down until 02:37. The cause is not known; this bench was writing its seed at the time |
| 3 (11-23 02:47) | Lost. At 02:50:17 something outside the run force-removed the container together with its volume (`docker events`; `run.sh` removed no volumes then) |
| 4 (11-23 02:52) | Lost. The Docker daemon was restarted at about 02:54, before the test connected |
| 5 (12-03 17:35, owner's CPU slot) | Ran to the end in 13.5 min. **INCONCLUSIVE (host gates):** block 1 (arm A) of both cells failed on all 3 tries. Band (ii) control p95 94.2–182.3 ms; `a50` control p95 78.1–85.6 ms (2 of 5 readings pass). No arm-A check failed |
| 6 (12-04 16:21, owner's CPU slot; calibrated gate, `b7bd6ad8`) | Ran to the end in 17 min, after a clean smoke run. **INCONCLUSIVE (host): both cells void at calibration**, with no stable three in 6 readings. The floor failed on 11 of 12 readings (p50 up to 17.19 ms). Other agents' `go` (up to 24 processes) and `golangci-lint` ran on the host. No block ran |
| 7 (12-04 17:06, owner's CPU slot, other sessions idle; `b7bd6ad8`) | Ran to the end in 15 min. **INCONCLUSIVE: band (ii) void at calibration** (control 82.7–99.8 ms, not stationary). **`a50` PASS:** calibrated at 98.9 ms; all 4 blocks pooled (block 4 after one rerun); pA 0.8322 against pB 0.9356 |
| 8 (12-05 02:56, owner's CPU slot; `78995ef5`, `NAVA_E3_CELLS=band2`) | Ran to the end in 12.5 min, after a clean `band2` smoke run. **(3e) PASS.** Band (ii) was floor-gated only, and all 4 blocks pooled (block 1 after one floor rerun): 0% `unknown` in both arms, arm A p95 132.3 ms. `a50` was carried over from window 7 |

### Window 8 (2026-12-05, band (ii) only, floor-gated)

**Host:** at the start (02:56Z) host CPU was 29%, with no other `go`,
`golangci-lint`, `task` or test process and only the `multica-*` containers
(`snapshot-0256.txt`). `contention.txt` shows only this run's own `go` and
`server.test` throughout, and the Docker VM's load stayed at 0.47–3.62. The
smoke run before it (02:46–02:56Z, `NAVA_E3_SMOKE=1 NAVA_E3_CELLS=band2`,
in `window-8/smoke/`) exited 0 with no verdict words.

**Run mode:** `NAVA_E3_CELLS=band2`. `host.txt` shows only
`NAVA_PERF_SPIKE_CELLS=serial`, because `run.sh` does not yet echo
`NAVA_E3_CELLS`; that is deferred to the PR #863 review. The S-A2-cancel
fixture still ran in this mode (also deferred); band (ii) runs before it,
so it doesn't affect the cell. The seed took 3 min 4 s. Band (ii) settled
with CHECKPOINT 49 ms, no autovacuum to wait for, then 60 s.

Gate readings: the floor is gated (p50 <= 3 ms); the control is printed and
not gated.

| Block (arm) | Try | Floor p50 before / after, ms | Control p95 / p50 after, ms | Gates |
| --- | --- | --- | --- | --- |
| 1 (A) | 1 | **3.19** / 1.08 | 98.7 / 56.9 (before: 110.5 / 58.8) | floor FAIL before, rerun |
| 1 (A) | 2 | 1.08 / 1.61 | 100.0 / 55.8 | pass |
| 2 (B) | 1 | 1.61 / 1.59 | 91.5 / 52.9 | pass |
| 3 (B) | 1 | 1.59 / 1.63 | 92.4 / 53.8 | pass |
| 4 (A) | 1 | 1.63 / 0.59 | 95.6 / 53.1 | pass |

Each block's before-reading is the previous reading (the shared gate).
Block 1 used one rerun, the other blocks none.

| Arm | n (200) | non-200 | `unknown` | Count phase p95 / p99, ms | Whole request p50 / p95, ms | Peak parallel workers |
| --- | --- | --- | --- | --- | --- | --- |
| A (170 ms, workers off) | 2,540 | 0 | 0 | 49.0 / 61.5 | 89.2 / **132.3** | 0 |
| B (140 ms, server settings) | 2,311 | 0 | 0 | 50.7 / 69.9 | 95.6 / 149.0 | 0 |

- **Band (ii) line:** pA 0.0000 <= pB 0.0000 + max(1 point, 2 x SE 0) =
  0.0100, and arm A's p95 is 132.3 ms against 350 ms. **PASS.**
- **The `agent-1` plan (reported only):** no `Gather` in either arm.

### Window 7 (2026-12-04, quiet host)

At the start (17:06Z) host CPU was 17%, with no `go`, `golangci-lint` or
`task` process and only the `multica-*` containers (`snapshot-1706.txt`).
`contention.txt` shows only this run's own `go` and `server.test` throughout.
The Docker VM's load stayed at or below 3.47. The seed took 3 min 1 s. Band
(ii) settled with CHECKPOINT 56 ms, no autovacuum to wait for, then 60 s.

Calibration readings. The PostgreSQL counters are deltas over each reading;
the checkpointer's come from `pg_stat_bgwriter`:

| Cell | Reading | Floor p50, ms | Control p95 / p50, ms | Control n | Autovacuum | Checkpoints timed / req | buffers_alloc | Client-backend reads (read_time) | Client-backend hits |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| band (ii) | 1 | 0.68 | 86.2 / 30.0 | 2,937 | none / none | 0 / 0 | 0 | 0 (0.0 ms) | 5,128,251 |
| band (ii) | 2 | 1.74 | 99.8 / 50.3 | 2,175 | none / none | 0 / 0 | 0 | 0 (0.0 ms) | 4,003,086 |
| band (ii) | 3 | **3.26** | 96.3 / 53.4 | 2,025 | none / none | 0 / 0 | 0 | 0 (0.0 ms) | 3,689,012 |
| band (ii) | 4 | 1.19 | 82.7 / 46.9 | 2,361 | none / none | 0 / 0 | 0 | 0 (0.0 ms) | 4,247,396 |
| band (ii) | 5 | 2.38 | 95.4 / 55.7 | 1,973 | none / none | 0 / 0 | 0 | 0 (0.0 ms) | 3,570,739 |
| band (ii) | 6 | 1.66 | 98.8 / 55.0 | 1,956 | none / none | 0 / 0 | 0 | 0 (0.0 ms) | 3,566,163 |
| `a50` | 1 | 2.26 | 89.2 / 53.3 | 2,108 | none / none | 0 / 0 | 5,940 | 21,000 (231.4 ms) | 1,497,942 |
| `a50` | 2 | 2.36 | 91.6 / 52.6 | 2,097 | none / none | 0 / 0 | 33 | 0 (0.0 ms) | 1,329,283 |
| `a50` | 3 | 1.73 | 89.9 / 50.1 | 2,189 | none / none | 0 / 0 | 0 | 0 (0.0 ms) | 1,387,817 |

- **Band (ii): void, control not stationary.** Its runs of three came out at
  1.158 (readings 1–3, just over 1.15), then readings 3's floor (3.26 ms)
  broke two runs, then 1.195 (readings 4–6).
  - PostgreSQL was quiet in every reading: no autovacuum, no checkpoint, no
    disk read.
  - The floor passed on 5 of 6 readings.
  - The control's p50 was 30.0 ms in reading 1 and 47–56 ms after it, with
    the hits per reading falling from 5.1 M to 3.6 M.

  Inferred, not shown: the agents' no-filter list slows down in the first
  minutes after the seed, the settle and the field flag, for a reason the
  recorded counters don't see. That is a finding about the seed, as the
  ruling put it, not about the host.
- **`a50`:** stable at once (readings 1–3, max/min 1.027), median 89.9 ms,
  cell gate 98.9 ms.
  - Block gates (after-readings): 93.1, 91.8, 89.8 ms. Block 4 try 1 read
    107.8 ms (FAIL); try 2 read 91.6 before and 86.3 after.
  - Pooled:

| Arm | n (200) | non-200 | `unknown` | Count phase p95 / p99, ms | Whole request p50 / p95, ms | Peak parallel workers |
| --- | --- | --- | --- | --- | --- | --- |
| A (170 ms, workers off) | 989 | 0 | 823 (83.22%) | 194.5 / 211.7 | 242.6 / 285.2 | 0 |
| B (140 ms, server settings) | 1,009 | 0 | 944 (93.56%) | 197.0 / 218.6 | 230.5 / 310.4 | 7 |

  - Pass line: pA 0.8322 <= pB 0.9356 + max(1 point, 2 x SE 0.0142) =
    0.9639. **PASS.**
  - Plan check: no `Gather` under arm A; a `Gather` with workers launched
    under arm B.
- **(3a) leak reading:** `pg_ls_tmpdir()` listed 0 files after the run and
  60 s later. `temp_files` rose by 1,530 (3.96 GB) over the blocks, so the
  reading covered blocks that spilled.

### Window 6 (2026-12-04, calibrated gate)

The smoke run came first, at 16:04Z (`window-6/smoke/`, exit 0). It ran
every new path: the settle step, both calibrations (2 s readings, recorded
and ignored), the per-reading counters, the blocks and the plan checks. No
fix was needed.

Calibration readings of the scored run. The floor gate is 3 ms. The
PostgreSQL counters are deltas over each reading, from `raw.md`. The
checkpointer counters come from `pg_stat_bgwriter` (PostgreSQL 16):

| Cell | Reading | Floor p50, ms | Control p95 / p50, ms | Control n | Autovacuum (start / end) | Checkpoints timed / req, buffers_checkpoint | buffers_alloc | Client-backend reads (read_time) | Client-backend hits |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| band (ii) | 1 | **17.19** | 965.2 / 364.1 | 274 | none / none | 0 / 0, 0 | 0 | 0 (0.0 ms) | 589,259 |
| band (ii) | 2 | **8.44** | 230.1 / 117.1 | 901 | none / none | 0 / 0, 0 | 0 | 0 (0.0 ms) | 1,651,916 |
| band (ii) | 3 | **4.79** | 126.2 / 76.3 | 1,442 | none / none | 0 / 0, 0 | 0 | 0 (0.0 ms) | 2,616,662 |
| band (ii) | 4 | **7.07** | 235.9 / 81.8 | 1,064 | none / none | 0 / 0, 0 | 0 | 0 (0.0 ms) | 1,924,690 |
| band (ii) | 5 | **4.92** | 117.7 / 65.4 | 1,625 | none / none | 0 / 0, 0 | 0 | 0 (0.0 ms) | 3,004,082 |
| band (ii) | 6 | **4.09** | 181.2 / 80.1 | 1,260 | none / none | 0 / 0, 0 | 0 | 0 (0.0 ms) | 2,364,429 |
| `a50` | 1 | **6.41** | 177.6 / 73.6 | 1,331 | none / none | 0 / 0, 0 | 3,828 | 6,997 (110.2 ms) | 937,524 |
| `a50` | 2 | **4.47** | 180.5 / 66.8 | 1,373 | none / none | 0 / 0, 0 | 14 | 0 (0.0 ms) | 928,955 |
| `a50` | 3 | **3.07** | 141.8 / 63.8 | 1,577 | none / none | 0 / 0, 0 | 20 | 0 (0.0 ms) | 998,685 |
| `a50` | 4 | 1.66 | 144.5 / 72.3 | 1,410 | none / none | 0 / 0, 0 | 4 | 0 (0.0 ms) | 913,784 |
| `a50` | 5 | **3.23** | 174.2 / 83.2 | 1,265 | none / none | 0 / 0, 0 | 0 | 4 (0.3 ms) | 815,693 |
| `a50` | 6 | **3.61** | 224.2 / 92.8 | 1,076 | none / none | 0 / 0, 0 | 0 | 0 (0.0 ms) | 722,596 |

- **PostgreSQL was quiet in every reading:**
  - no autovacuum worker, and no checkpoint;
  - no client-backend disk reads except `a50`'s first reading;
  - band (ii) settled at once (CHECKPOINT 55 ms, no autovacuum to wait for, then 60 s).

  So this window's slow and unstable control is not autovacuum, checkpoints
  or cache misses.
- **The host was busy.**
  - Windows host CPU was 48% at 16:21Z and 73% at 16:31Z (`snapshot-1631.txt`).
  - `contention.txt` shows other agents' `go` processes (2 to 24) and one
    `golangci-lint` from 16:26Z.
  - The Docker VM's own load stayed at 0.4–3.9, and the only containers
    were this run's and `multica-*`.
  - The floor (`SELECT 1` from the Windows-side test binary into the VM)
    is the reading that failed. The seed took 5 min 19 s, against 2 min
    18 s in window 5.
- **Unchanged and passing:**
  - plan check on `a50, pk = 3`: no `Gather` under arm A, a `Gather` with
    workers launched under arm B;
  - the `agent-1` plan (reported only): no `Gather` in either arm;
  - (3a) leak reading: `pg_ls_tmpdir()` listed 0 files after the run and
    60 s later. No block ran, so `temp_files` saw no spill this time.

### Window 5 (2026-12-03, S21c base)

A smoke run on the same base at 17:24Z (`NAVA_E3_SMOKE=1`, 10.5 min, outputs
not kept in the repo) ran every step with no errors and no verdict words. It
was the first run to see the per-block `temp_files` counter above 0.

Gate readings of the scored run, in order (control p95 gate 80.3 ms, floor
p50 gate 3 ms):

| Cell | Reading | Floor p50, ms | Control p95, ms | Control p50, ms |
| --- | --- | --- | --- | --- |
| band (ii) | try 1 before / after | 2.17 / 1.09 | **94.2 / 143.5** | 43.2 / 75.5 |
| band (ii) | try 2 before / after | **3.14 / 4.50** | **127.8 / 181.5** | 66.6 / 110.7 |
| band (ii) | try 3 before / after | 1.92 / 1.12 | **182.3 / 116.7** | 104.5 / 61.2 |
| `a50` | try 1 before / after | 0.67 / 1.10 | 78.1 / **80.5** | 31.0 / 31.6 |
| `a50` | try 2 before / after | 1.13 / 1.06 | **85.6** / 79.9 | 38.5 / 33.9 |
| `a50` | try 3 after | 0.55 | **80.6** | 31.4 |

- **The host was idle apart from this run.** The Docker VM's 1-minute load
  stayed between 0.6 and 3.1 on 16 CPUs. The eight `nava-s19-accept-*`
  containers (not ours, left running) peaked at 1.2% CPU, and `multica-*` at
  9.4%. No other `go`, `golangci-lint` or test process ran on the Windows
  host (`contention.txt`). Host CPU read 19% at the start and 3% at 17:44Z
  (`snapshot-1744.txt`).
- **So the gate did not catch other work here.** The `a50` controls sit on
  the line (78–86 ms against 80.3). The band (ii) controls, taken right after
  the seed, `VACUUM (ANALYZE)` and the field flag, ran 43–111 ms at the p50.
  That is about twice the `a50` cell's p50 under the same conditions. Why is
  not known: nothing recorded autovacuum or checkpoint activity then.
- **The gate is P3-36's** (1.1 x 73 ms), measured on the list path before
  S21c. On this base, an idle control p95 near 80 ms may be the code rather
  than the host. Changing the gate is the Technical Architect's call, not the
  harness's. The run follows the task's rule as written.
- **Checks that don't depend on the gates:**
  - Plan check on `a50, pk = 3`: arm A has no `Gather`; arm B has a `Gather`
    with workers launched.
  - The `agent-1` plan (reported only) has no `Gather` in either arm.
  - (3a) leak reading: `pg_ls_tmpdir()` listed 0 files after the run and 60 s
    later. `temp_files` rose by 3,430 (7.7 GB) over the blocks alone, so the
    reading covered blocks that spilled.
- **Not evidence:** the void `a50` arm A blocks answered `unknown` 142 / 652,
  135 / 633 and 168 / 597 times. Arm B never ran.

In window 1 no other container was running besides `multica-*`, and the VM's
load stayed between 0.1 and 3.5 on 16 CPUs. Near its end another session's
`golangci-lint` was running on the Windows host, outside Docker. Whether that
explains the whole window is not known: nothing sampled the host then. Since
window 2 `run.sh` records host-side `go` / `golangci-lint` / test processes.

Window 1 did run the checks that don't depend on timing:

- **Plan check on `a50, pk = 3`** (`window-1/plans.md`): arm A **no
  `Gather`**, arm B **a `Gather` with 2 workers launched**, as expected. One
  EXPLAIN (ANALYZE) each: 66.7 ms and 49.9 ms, on a host that failed its gates.
- **(3a) leak reading (E2-3):** `pg_ls_tmpdir()` listed 0 files after the run
  and 60 s later. Arm A's count spills (`temp written=516` pages, hash join in
  2 batches). `temp_files` rose by 1,665, but that window's reading also took
  in the gate traffic, so the figure is not the cell's. The harness now reads
  it around each block.
- The void arm A `a50` blocks answered `unknown` 200 / 446, 481 / 492 and
  254 / 509 times. Not evidence for the share: the host failed and arm B never
  ran. Window 1's samples were not kept (the CSV held pooled blocks only; it
  now holds every try).

```sh
sh scratch/tick-1098-e2-3e/run.sh     # about 20-35 min on a quiet host (estimate: settle and calibration add up to about 10 min)
NAVA_E3_SMOKE=1 sh scratch/tick-1098-e2-3e/run.sh   # every step, 2 s blocks, gates ignored, no verdict
```

## Verdict: PASS (runs 2 and 4, 2026-11-21 22:33–22:49Z, the Technical Lead's bench window)

| Gate | Rule | Result | Status |
| --- | --- | --- | --- |
| (2a) host rule | floor p50 ≤ 3 ms and no-filter control p95 ≤ 80.3 ms, before and after | floor 0.54 / 1.11 ms; control p95 **47.4 / 44.4 ms** (n = 3,282 / 3,176) | **Pass**, attempt 1 |
| (2) non-count p95, band (ii) | ≤ 94 ms | **50.7 ms** (n = 2,787, p50 42.1, p99 57.8); agent-1 alone 49.2 ms | **PASS, final** (passes by 46%). A2-2's formula is not rerun; `CountBudget` stays 200 ms |
| (3a) S-A2-cancel | count phase ≤ 215 ms at p99; every answer 200 + `unknown`; a further statement; no temp growth (since E2-3: no `pg_ls_tmpdir()` file after the run and 60 s later) | p99 **205.5 ms (+5.5)** single-client, **211.0 ms (+11.0)** at 8 clients; 300 of 300 answered 200 + `unknown` + `total: null` + 50 items; every request ran `commit` after `ROLLBACK TO`; temp_files 22 / temp_bytes 239,756,336 before, after and 60 s after | **PASS** |

The host was idle for the window. `docker ps` showed only the bench database,
`buildx_buildkit_nava-ci0` and `multica-*`; other containers used a median
0.65% and at most 14.6% of one core (`run-2/contention.txt`). Run 2 measured
(2a) and (2) and then stopped: on the idle host no fixture count exceeded the
budget (slowest 70.2 ms, `run-2/raw.md`), so (3a) had no slow plan. Run 3
added the anti-correlated field `pw` (115.8 ms, still under). Run 4 made `pw`
multi-valued (four values per invisible record) and scored (3a)
(`NAVA_PERF_GATE_ATTEMPTS=0`, floor 1.08 ms before the spike).

### Run 2: band (ii), count skipped, 8 clients, 15 s

| | p50 | p95 | p99 | n |
| --- | --- | --- | --- | --- |
| control before (agent list, no filter) | 38.0 | 47.4 | | 3,282 |
| **band (ii) `filter[kp]=3`, count skipped (agents)** | 42.1 | **50.7** | 57.8 | 2,787 |
| band (ii), count skipped (agent-1 alone) | | 49.2 | | 2,875 |
| band (ii) with the budgeted count (reported only) | 64.8 | 75.9 | | 1,824 |
| control after | 36.7 | 44.4 | | 3,176 |

P3-36's control read 73 ms when it was scored; the same handler reads 44–47 ms
here (QA's TICK-946 baseline on the same idle host: 59.12 ms on its own
scenario). The non-count request runs 7 statements; its page statement took
11.4 ms in the captured request, the other six 1.7–1.9 ms each
(`run-2/raw.md`, plans in `run-2/plans.md`). Raw samples:
`run-2/band-samples.txt`.

### Run 4: S-A2-cancel

Cell: **a50, `filter[pw]=1`**. `pw` is 1 on four side rows (`ord` 0–3) of
each of the 176k records that neither a6 nor a50 sees (704k rows), and on 100
records a50 sees and 100 a6 sees. So the first page is full (50 of 100) and the
count must find all 100, past the 1001 cap's early stop. Unbudgeted plain
count: 442.8 / 452.6 / 462.1 ms (EXPLAIN median 472.4). Visibility-map state
`none` for `pw`'s pages. Plans: `run-4/plans.md`.

| Run | n | 200 + `unknown` + `total: null` + 50 items | `commit` after `ROLLBACK TO` | count phase p50 / p95 / p99 / max ms | p99 overshoot |
| --- | --- | --- | --- | --- | --- |
| 1 client | 100 | 100 | 100 | 203.8 / 205.0 / 205.5 / 205.6 | **+5.5 ms** |
| 8 clients | 200 | 200 | 200 | 207.7 / 209.2 / 211.0 / 212.6 | **+11.0 ms** |

| Run | count statement p50 / p99 / max ms | statement overshoot p99 | two round trips p50 / p99 ms |
| --- | --- | --- | --- |
| 1 client | 201.4 / 202.6 / 202.6 | +2.6 ms | 2.4 / 3.6 |
| 8 clients | 202.7 / 205.0 / 207.0 | +5.0 ms | 4.9 / 7.7 |

The cancel itself costs 2.6–5.0 ms at p99. Most of the remainder is the two
round trips A2-2 already budgets (6 ms). At 8 clients the round trips reach
7.7 ms at p99, so the phase lands at +11.0, inside the 15 ms margin. **No extra
A2-2 term is needed.** The cell's client latency is 615 ms p50 single-client
and 1,301 ms at 8 clients: that is the anti-correlated page walk (A2-9, the
R-a track), not the count, which is capped at the budget.

## TICK-1083 (T-A2-4b): spill-then-cancel and parallel-plan cells

Scope: the Technical Architect's two non-blocking findings on TICK-1082.
S-A2-cancel's "no extra A2-2 term" claim was checked for two more cases: a
cancel that has already spilled to temp files, and a cancel that waits for
parallel workers to shut down. Same harness and seed as run 4, on a fresh
`postgres:16.10` with `NAVA_PERF_GATE_ATTEMPTS=0`. Raw output: `run-5/` and
`run-6/`.

### Run 6 (2026-11-22 10:09–10:23Z): spill FAIL confirmed; parallel FAIL by a wide margin, but a host gate flagged it

Fresh `postgres:16.10` (commit `7de2a4a8`), i7-1260P, WSL2 Docker VM with 16
vCPUs and 24.5 GiB, P3-36's 800k-record seed (seeded in 2m4s), `CountBudget`
200 ms. `NAVA_PERF_GATE_ATTEMPTS=0 NAVA_PERF_SPIKE_CELLS=spill,parallel`. Only
`multica-*` containers ran beside the bench database (`run-6/host.txt`). The
VM load average peaked at 6.5 of 16 CPUs, from the spike's own workers
(`run-6/contention.txt`).

| Cell | Pick (first `UNION ALL` branch) | count phase p99, 1 client (n = 100) / 8 clients (n = 200) | 200 + `unknown` + `commit` after `ROLLBACK TO` | `pgsql_tmp` after the run / 60 s later | Host gates before / after | Status |
| --- | --- | --- | --- | --- | --- | --- |
| `spill` | a50 `pw = 1 and pk < 5`, `work_mem = 64kB`, no parallel, nested loops and merge joins off; plain median 1,318.1 ms; hash join, 512 batches | **219.0 (+19.0) / 227.8 (+27.8) ms** | 300 / 300 | empty / empty (`pg_ls_tmpdir()` 0 files, `base/pgsql_tmp` 0 entries, 0 parallel workers). It spilled: 78,537 temp files, 2.59 GB during the spike | pass (floor 0.63, control p95 72.1) / pass (1.65, 79.1) | **FAIL**, confirms run 5 |
| `parallel` | a50 `pw = 1`, nested loops off; plain median 578.1 ms; `Gather` with 2 workers launched, running 325–407 ms under EXPLAIN, over a Parallel Hash Semi Join whose shared hash spills (8 batches) | **239.5 (+39.5) / 271.2 (+71.2) ms** | 300 / 300 | empty / empty, 0 parallel workers. 7,352 temp files, 7.95 GB during the spike | **fail** (floor 2.21, control p95 80.6 against 80.3) / **fail** (1.26, 84.3) | **FAIL, gate-flagged**: the harness scores it INCONCLUSIVE |

| Cell | Run | count phase p50 / p95 / p99 / max ms | count statement p50 / p99 / max ms | two round trips p50 / p99 ms | harness `SET LOCAL` p50 / p99 ms (left out) |
| --- | --- | --- | --- | --- | --- |
| spill | 1 client | 210.5 / 214.9 / 219.0 / 222.9 | 207.6 / 214.1 / 214.3 | 2.8 / 8.1 | 2.27 / 3.74 (both runs) |
| spill | 8 clients | 220.3 / 226.2 / 227.8 / 229.1 | 214.6 / 222.6 / 224.0 | 5.4 / 9.0 | |
| parallel | 1 client | 232.6 / 238.7 / 239.5 / 261.6 | 229.1 / 236.6 / 258.1 | 3.3 / 5.1 | 2.36 / 9.41 (both runs) |
| parallel | 8 clients | 234.6 / 252.5 / 271.2 / 274.2 | 226.9 / 260.7 / 267.5 | 6.9 / 24.7 | |

What run 6 shows:

- **Spill, two runs, both FAIL.** Run 5 gave +16.1 / +45.9 ms, run 6 gives
  +19.0 / +27.8 ms. Run 6's host gates passed on both sides of the cell. The
  extra cost is systematic, as in run 5: the single-client count statement's
  p50 is 207.6 ms (run 5: 208.2 ms; `base`, run 5: 201.6 ms). The 8-client
  tail varies between runs (+27.8 against +45.9 ms).
- **Parallel: the claim fails here too, and by more.** The single-client
  count statement's **p50** is 229.1 ms, 29 ms over the budget on every
  cancel, not only in the tail. The pick's `Gather` runs while its workers
  are still building a shared Parallel Hash that spills, so the cancel
  waits for two workers to stop and drop the shared temp files. That is
  parallel shutdown and a spill together. The host gates failed narrowly:
  control p95 80.6 ms before (0.4% over 80.3) and 84.3 ms after (5% over).
  A 0.3–4 ms drift in the no-filter control can't produce a 29 ms shift at
  the median, so I read the FAIL as real. The 8-client figure (+71.2 ms) is
  the less certain of the two.
- **The cancel path holds in both cells.** Every request answered 200 +
  `unknown` + `total: null` + 50 items and ran `commit` after `ROLLBACK TO`.
  No `pgsql_tmp` file or parallel worker was left after the run or 60 s
  later.

**For the Solution Architect (the ticket's fail rule): the extra A2-2 term.**
The term is the count phase's p99 overshoot at 8 clients, less the 6 ms of
round trips A2-2 already budgets. A single count either spills or runs in
parallel (or both, as the parallel pick does), so the terms don't add up:
the larger one applies.

| Basis | 8-client p99 overshoot | Extra term | A2-2: 350 − 94 − 6 − 35 − term | `CountBudget` (rounded down to 10 ms) |
| --- | --- | --- | --- | --- |
| spill, run 6 | +27.8 ms | +22 ms | 193 | 190 ms |
| spill, worst of runs 5 and 6 | +45.9 ms | +40 ms | 175 | 170 ms |
| parallel, run 6 (gate-flagged) | +71.2 ms | +66 ms | 149 | 140 ms |

The spill shape needs settings forced on this seed: `work_mem = 64kB`, no
parallel, and nested loops and merge joins off. At 64 kB its hash has 512
batches, far more than a 4 MB spill of the same hash, so the spill rows are
an upper bound for that shape. The parallel shape needs no forcing. Under
the server's settings, run 6's `a6, three broad fields` count (plain median
208.6 ms) has a launched `Gather` in branch 1 that is still running at
1.25 × the budget (`run-6/raw.md`, cell parallel). The measured pick forced
only `enable_nestloop = off`, and its shared Parallel Hash spilled at the
server's `work_mem` (4 MB). So the parallel row is the one that applies, and
the release trigger's "production count with a `Gather`" holds on the bench
seed. Before the 140 ms row is adopted, a parallel-only rerun with clean
gates (`NAVA_PERF_SPIKE_CELLS=parallel`, about 10 minutes) settles the
8-client figure.

### Run 5 verdict: spill FAIL (one run, measured); parallel INCONCLUSIVE (not validly measured)

| Cell | Rule | Result | Status |
| --- | --- | --- | --- |
| `base` (run 4's cell, rerun as the control) | count phase p99 ≤ 215 ms | p99 **206.4 ms (+6.4)** single-client, **213.6 ms (+13.6)** at 8 clients; 300 of 300 answered 200 + `unknown` + `total: null` + 50 items, then `commit` | **PASS**: it reproduces run 4 (+5.5 / +11.0) |
| `spill`: hash join, `work_mem = 64kB`, spilling when the budget expires | count phase p99 ≤ 215 ms; 200 + `unknown`; a further statement; no `pgsql_tmp` files after the run or 60 s later | p99 **216.1 ms (+16.1)** single-client, **245.9 ms (+45.9)** at 8 clients. 300 of 300 answered 200 + `unknown` + `total: null` + 50 items, then `commit`. `pg_ls_tmpdir()` and `base/pgsql_tmp` were empty after the run and 60 s later. No parallel worker was left. The spill happened: 75,207 temp files and 2.08 GB were written during the spike | **FAIL** on the overshoot. The cancel path and the leak check pass |
| `parallel`: a `Gather` running when the budget expires | as (3a) | p99 +26.8 ms single-client, +195.6 ms at 8 clients, but **the cell did not test the claim** (see below) | **INCONCLUSIVE**: rerun |

**For the Solution Architect (the ticket's fail rule):** the spill cell's
overshoot is an extra A2-2 term. The count phase's p99 overshoot at 8 clients
is 45.9 ms. A2-2 already budgets the two round trips in it (6 ms), so the extra
term is **40 ms** (39.9 rounded up). A2-2 rerun with it: 350 − 94 − 6 − 35 −
40 = 175, rounded down to 10 ms, gives **`CountBudget` = 170 ms**. Two caveats
belong with that number:

- **One run.** The cell's host was clean by the VM load average. P3-36's gate
  before the spike passed (floor 0.60 ms, control p95 60.3 ms), and so did the
  floor just before the cell (1.15 ms). The gate after the spike failed, but
  that was a `buildx` build that started at 04:38:55, five minutes after the
  spill cell had finished. A confirmation run (run 6) was started at 05:17 and
  stopped at 05:27: the S21 fresh stack came back up and was busy, and its
  acceptance measurement must not share the host with a bench.
- **The spill needs forced plans on this seed.** Under the server's settings
  no count both spills and runs past 200 ms here. The spill cell needs
  `work_mem = 64kB`, no parallel, and nested loops and merge joins off before
  the planner picks a hash join over the side table. A production count
  spills only if its hash exceeds `work_mem` (4 MB). The release trigger
  (any production count plan with a hash spill in the R-a track) decides
  whether 170 ms is needed.

**Why a spilled cancel is slower** (an explanation, not measured phase by
phase): the first branch hashes 702k `rfv_num` rows into 512 batches. In
`run-5/plans.md` the build runs from 67 to 290 ms under EXPLAIN, so the
cancel lands mid-build with the batch files open. The abort then closes and
unlinks them: on average 250 files and 6.9 MB per request. The cost shows at
the median, not only in the tail. The single-client count statement takes
208.2 ms at p50, against 201.6 ms in `base`. That is a systematic +6.6 ms on
every cancel. At 8 clients, eight such spills write through WSL2's virtual
disk at once, and the p99 of the statement alone reaches 232.1 ms.

| Cell | Run | n | count phase p50 / p95 / p99 / max ms | p99 overshoot | count statement p50 / p99 / max ms | two round trips p50 / p99 ms |
| --- | --- | --- | --- | --- | --- | --- |
| base | 1 client | 100 | 204.5 / 205.7 / 206.4 / 206.9 | +6.4 | 201.6 / 203.0 / 204.7 | 2.7 / 4.7 |
| base | 8 clients | 200 | 208.6 / 211.3 / 213.6 / 214.4 | +13.6 | 203.1 / 206.4 / 207.7 | 5.3 / 8.5 |
| spill | 1 client | 100 | 211.0 / 214.6 / 216.1 / 217.3 | **+16.1** | 208.2 / 213.4 / 215.6 | 2.6 / 4.2 |
| spill | 8 clients | 200 | 222.4 / 235.1 / 245.9 / 251.9 | **+45.9** | 215.0 / 232.1 / 242.8 | 6.9 / 23.0 |

The spill cell's `SET LOCAL` (the harness's, see below) took 2.56 ms at p50
and 9.36 ms at p99. It is left out of the count phase above.

**Why the parallel cell is inconclusive.** Its pick was a50 `pw = 1` and
`pk < 5` with `enable_nestloop = off`, plain median 2,562.8 ms. The harness then
asked only for "a launched `Gather` somewhere in the plan". In that plan the
`Gather` sits in a later `UNION ALL` branch, and the first branch, the one
running at 200 ms, is a serial Merge Semi Join. So the cancel never waited
for workers. Separately, the 8-client half overlapped the `buildx` build
(six `go build`s, VM load average 288). The harness now requires a launched
`Gather` **in the first branch** with an EXPLAIN total ≥ 1.25 × the budget.
On run 5's plans that criterion selects a50 `pw = 1` with `enable_nestloop =
off`: a Parallel Hash Semi Join whose `Gather` runs 479–582 ms. That is the
candidate a rerun should pick.

### What the harness does now

- **Three cells** (`NAVA_PERF_SPIKE_CELLS`, default `base,spill,parallel`).
  Each picks from its own candidate list the slowest plain (no EXPLAIN)
  median among the candidates whose plan has the cell's shape in the first
  `UNION ALL` branch. `spill` needs a hash join with temp writes there;
  `parallel` needs a launched `Gather` there, still running at 1.25 × the
  budget.
- **The cell's settings cover the count statement alone.** The harness sends
  `SET LOCAL …` on the same connection right after the handler's `SAVEPOINT
  list_count`, through a wrapping pgx tracer (`gateCountTracer`, test file
  only, no production change). `ROLLBACK TO` ends the settings, so the page
  statement runs on the server's settings. The extra round trip is timed and
  left out of the count phase. A first try set the settings as pool startup
  parameters instead. The page walk then spilled too (94 GB of temp writes in
  one spike, on a host Defender was loading), so that try was discarded and
  is not reported.
- **Leak check (reworded by ADR-006-E2 E2-3, TICK-1098):** "`pg_ls_tmpdir()`
  lists no `pgsql_tmp` files after the run, and none 60 s later." Any file at
  either reading is a FAIL line in `raw.md` and fails the cell, on every cell.
  `pg_stat_database.temp_files` / `temp_bytes` are spill context only: they
  prove a spill happened, never a leak, and feed no verdict. The
  `pg_ls_dir('base/pgsql_tmp')` listing (which also shows a parallel hash's
  shared fileset directories, skipped by `pg_ls_tmpdir()`) and the count of
  `parallel worker` backends are reported and gate nothing. Before TICK-1098
  the harness gated the spill cell on `temp_files` rising and on the listing,
  and every cell on the worker count.
- **Host gates around each cell** (P3-36's floor and control, before and
  after). The sampler in `run.sh` also records the Docker VM's load average:
  a `buildx` build runs in BuildKit's own containers, which `docker stats`
  does not list. That is how run 5's late contention was found. Run 5's
  `raw.md` came from the version before these last two changes (one gate pair
  around the whole spike, and "a `Gather` anywhere").

Rerun the two new cells (about 20 minutes on an idle host, no `nava-*`
stack up):

```sh
NAVA_PERF_GATE_ATTEMPTS=0 NAVA_PERF_SPIKE_CELLS=spill,parallel sh scratch/tick-1048-a2-gate/run.sh
```

## Run 1 (2026-11-21 12:45Z, contended host): inconclusive, kept as history

| Gate | Rule | Result | Status |
| --- | --- | --- | --- |
| (2a) host rule | floor p50 ≤ 3 ms and no-filter control p95 ≤ 80.3 ms, before and after | **Failed on both attempts**: control p95 172.9 / 408.0 ms (attempt 1) and 242.5 / 168.7 ms (attempt 2); floor 1.90 / 14.13 and 5.39 / 4.47 ms | **Inconclusive.** Stopped after two attempts (Technical Lead's rule). |
| (2) non-count p95, band (ii) | ≤ 94 ms | 198.6 ms (attempt 1), 139.5 ms (attempt 2), on a host that failed its gates | **Inconclusive**: not used in A2-2's formula. Rerun on an idle host. |
| (3a) S-A2-cancel | count phase ≤ 215 ms at p99; every answer 200 + `unknown`; a further statement; no temp growth | p99 299.3 ms single-client (+99.3), 655.3 ms at 8 clients (+455.3); 67 of 100 single-client answers `unknown`, 33 `capped`; 200 of 200 at 8 clients `unknown`; every request ran `commit` after `ROLLBACK TO`; temp_files 17 / temp_bytes 200,074,288 before, after and 60 s after | **Measured FAIL on a contended host.** The cell is also too close to the budget (see below). Rerun on an idle host. |

These numbers are not a ruling on the 94 ms or on the 15 ms overshoot term.
The host was busy for the whole run. The owner's `nava` stack (12
containers) and another agent's integration databases (`nava-it-pg-*`,
`nava-it-pgb-*`) were up. Their `docker stats` CPU summed to a median of 64% of
one core, a p95 of 225% and a maximum of 584% (`run-1/contention.txt`, 72
samples). The transport floor was 8.11 ms just before the spike. P3-36's
control read 72.5–73.5 ms on an idle host and 90.7–215.9 ms p50 here.

## Setup

- Host: Windows 11, 12th Gen Intel Core i7-1260P, Docker 29.9.2 on WSL2
  (kernel 5.15.167.4), VM with 16 CPUs and 24.5 GiB. A fresh `postgres:16.10`
  container with P3-01's settings (`shared_buffers = 2GB`,
  `effective_cache_size = 6GB`, `fsync = on`, `jit = off`). `nava_app` runs
  with `plan_cache_mode = force_custom_plan`. No PgBouncer: the handler's own
  pool, as in P3-36. The server runs in-process, so `WithSkipCount` works
  (D-7A2-7). Latency is client-side, at the harness.
- Data: P3-36's seed (800,000 records, one tenant with 400,000 tickets and 399
  tenants with about 1,000 each). It is used so that P3-36's control reads on
  P3-36's data. The S21 kit's shape sits on top: a num field `kp`, flagged
  `ready`, at the kit's priority distribution. It came out as 3,976 / 4,081 /
  191,830 / 200,113 records for values 1 / 2 / 3 / 4 (1 / 1 / 48 / 50%).
- ACL: the agent is P3-36's agent (the agents group plus 3 of 50 assignment
  groups, about 6% of the type; agent-1 sees 11,551 records with `kp = 3`). The
  kit's Alice sees about 5% through one group. That is the one deviation from
  the kit's shape, and it is a little stricter.
- (2) cell: `GET /api/v1/records/ticket?filter[kp]=3`, 8 clients for 15 s,
  round-robin over P3-36's 200 agents (also run as agent-1 alone), with the
  count skipped by `WithSkipCount`. Each attempt first takes the floor (`SELECT
  1`, 8 × 200) and the control (agent list with no filter, 8 clients, 15 s),
  then takes both again after the cell.

```mermaid
erDiagram
    records ||--o{ rfv_num : "kp (kit priority), pk (PR #812)"
    records ||--o{ rfv_text : "pt"
    records ||--o{ rfv_bool : "pb"
    record_index_fields ||--o{ rfv_num : "kp, pk: ready"
    records {
        uuid tenant_id PK
        uuid id PK
        uuid assignment_group_id "ACL: desk rule, 3 of 50 groups (6%)"
        jsonb data "kp 1/1/48/50%"
    }
    record_index_fields {
        uuid tenant_id PK
        uuid id PK
        text field_key "kp, pk, pt, pb"
        text state "ready"
    }
    rfv_num {
        uuid tenant_id PK
        uuid field_id PK
        uuid record_id PK
        float8 value "kp 400k rows (vacuumed), pk 400k rows (not vacuumed)"
    }
```

### Run 1: (2) band (ii), count skipped: 8 clients, 15 s, ms

| Attempt | Host before (floor p50 / control p95) | Host after | Non-count p50 / p95 / p99 (agents) | p95, agent-1 alone | With the budgeted count, p50 / p95 (reported only) |
| --- | --- | --- | --- | --- | --- |
| 1 | 1.90 / **172.9** | **14.13** / **408.0** | 107.1 / 198.6 / 265.2 (n = 1,014) | 210.6 | 225.9 / 665.5 |
| 2 | **5.39** / **242.5** | **4.47** / **168.7** | 80.3 / 139.5 / 167.0 (n = 1,370) | 144.1 | 199.5 / 325.3 |

Bold marks a failed gate. Raw samples: `run-1/band-samples.txt`. With the
count skipped, a request runs 7 statements and no count: BEGIN + tenant, type,
definition, ACL, registry, page, commit (`run-1/raw.md`). The page statement
took 17.2 ms server-side in the captured request. Its plan is in
`run-1/plans.md`.

### Run 1: (3a) S-A2-cancel

Fixture: PR #812's (A2-11). a6 sees 24,055 records (6%) and a50 sees 200,379
(50%). The side rows `pk`, `pt`, `pb` were not vacuumed and autovacuum was
off. `pk` uses `rfv_num`, whose `kp` half was already vacuumed, so the table
reads 50% all-visible. `pk`'s own pages were never vacuumed. Each count was
timed unbudgeted first (EXPLAIN (ANALYZE, BUFFERS), 3 runs, median):

| Candidate | Unbudgeted count, median ms |
| --- | --- |
| a6, pk = 3 (broad, 6% ACL) | **591.5** (spike cell) |
| a6, pk = 3 + pt = x + pb = true | 501.1 |
| a6, pk = 20 (partly correlated) | 86.7 |
| a50, pk = 3 | 34.4 |
| a6, pk = 10 (anti-correlated, 0 visible) | no count: the first page is empty (A2-4 shortcut) |

The pk = 10 cell named in the task never reaches a count on the T-A2-2 code.
The shortcut answers it exactly with no count statement. The spike therefore
used the slowest count that does run. Its plan is a Parallel Hash Semi Join
that builds a hash of `rfv_num` (78k rows per worker) and stops at the
`LIMIT 1001` cap (`run-1/plans.md`).

| Run | n | 200 + `unknown` + `total: null` + 50 items | `commit` after `ROLLBACK TO` | count phase p50 / p95 / p99 / max ms | p99 overshoot | client p50 / p95 ms |
| --- | --- | --- | --- | --- | --- | --- |
| 1 client | 100 | 67 (33 answered `capped`: their count finished inside the budget, p50 165.9 ms, max 200.9 ms) | 100 | 234.0 / 291.9 / 299.3 / 465.1 | **+99.3** | 289.5 / 470.9 |
| 8 clients | 200 | 200 | 200 | 295.7 / 469.0 / 655.3 / 1,192.6 | **+455.3** | 502.7 / 835.2 |

The count phase splits into the count statement and the two round trips
around it. These figures come from `run-1/spike-samples.csv`, and cover only
the `unknown` answers:

| Run | count statement p50 / p99 / max ms | two round trips p50 / p99 ms |
| --- | --- | --- |
| 1 client | 236.9 / 412.8 / 412.8 | 8.9 / 52.3 |
| 8 clients | 260.2 / 511.0 / 1,158.0 | 31.8 / 196.4 |

What this run shows, and what it doesn't:

- **The failure path held on every request:** 300 of 300 answered 200 with
  50 items. No response was a 5xx. Each budget overrun gave `total: null` /
  `unknown`. The transaction committed after `ROLLBACK TO`. Temp files did not
  grow (0 bytes across the run and the 60 s after).
- **The overshoot is not measured on a valid host.** The two round trips alone
  took 8.9 ms at the p50 single-client. A2-2 assumes 3 ms each. The count
  statement ran to 237 ms at the p50 against a 200 ms timeout. That 37 ms
  mixes the cancel latency with the scheduling delay of a busy VM. These
  figures can't be used as the extra A2-2 term.
- **The cell is too close to the budget.** Without EXPLAIN's per-row timing,
  this count takes about 166–201 ms. One single-client request in three
  finished inside the budget. On an idle host most would, and "every answer
  `unknown`" would fail for the wrong reason. The harness now times each
  candidate plainly, adds a heavier candidate (`pk < 5`, 78% of the side
  rows) and picks on the plain median. It also reports the split shown above.

## Rerun

On an idle host (no `nava-*`, `nava-it-*` or bench containers, no other agent runs):

```sh
sh scratch/tick-1048-a2-gate/run.sh                               # (2), (2a) and (3a), about 15 min idle
NAVA_PERF_GATE_ATTEMPTS=0 sh scratch/tick-1048-a2-gate/run.sh     # (3a) only, about 6 min
```

The spike picks the candidate with the slowest plain count. Since run 4 that
is a50 `pw = 1`, the multi-valued anti-correlated fixture. `NAVA_PERF_OUT`
sets the report path; samples, plans, host and contention files are written
beside it.
