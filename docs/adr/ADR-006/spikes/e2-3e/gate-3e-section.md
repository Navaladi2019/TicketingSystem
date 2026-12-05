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

How window 8 was scored:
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

