# S21 kit rerun at ADR-006-E2's budget (TICK-1099, T-E2-3)

ADR-006-E2 asks for the A2-8 (7) rerun: the ≥ 40% ACL cell (`S21-19`, `filter[priority]=3` as `agent@tenant-a`, "Alice") within 350 ms p95 on two consecutive valid fresh stacks, recording its `unknown` share.

- **Build:** `TICK-1159/s21c-e2` at `924f2c785bd7dc654fc2808cb7ac2382a7f48842` (#1040 and #863 merged).
- **Budget:** `CountBudget` = 170 ms (`internal/records/store/list.go:148`), serial count arm (workers off). The override seam (`WithCountArm`) is set only from `export_test.go`, never in the stack.
- **Command:** `sh docs/acceptance/S21/tools/run-kit.sh`, each run on a fresh stack (`docker compose down -v`).
- **CPU slot:** owner, 2026-12-06 04:12 UTC.
- **Host:** 16 CPUs, 26 GB RAM, Docker 29.9.3.
- **Start conditions:**
  - Before run 1, I removed 13 orphaned `nava-it-754433518` containers (`nava.ci.owner=none`, 11 h old, no client connections, no `go` processes). `host-check.txt` reads `quiet` for every run.
  - The idle `nava-s24` acceptance stack (TICK-804, done; not this task's) stayed up on its own ports. It is listed under "other containers" in each `build.txt`.
  - S21 ran as `nava-s21` on ports 28080, 28081, 25080 and 29091, set in a local `.env`.

## Result: not met

The task needs two consecutive green runs. Over two CPU slots there were five runs and only one was green (run 2). Runs 1–3 used slot 1 (04:12 UTC); runs 4–5 used slot 2 (05:44 UTC). I stopped slot 2 after run 5: with two reds in that slot, a third run could no longer give two consecutive greens.

**`nava-s24`:** the idle TICK-804 stack (23 containers) was up for every run. Neither slot stopped it. `nava-s24-at-start.txt` in `e2-red-3/` and `e2-red-4/` lists it.

| Run | Folder | Start (UTC) | Kit | Validity | Failed D13 cells |
|---|---|---|---|---|---|
| 1 | `e2-red-1/` | 04:14 | FAILED | VOID (admin no-filter control 104 ms > 80) | Alice AND filter: p95 201 > 150 |
| 2 | `e2-green-1/` | 04:47 | PASS | VALID | none |
| 3 | `e2-red-2/` | 05:09 | FAILED | VALID | admin `priority=1`: p95 377 > 350; Alice AND filter: p95 234 > 150 |
| 4 | `e2-red-3/` | 05:45 | FAILED | VALID | admin AND filter: p95 188 > 150; Alice AND filter: p95 184 > 150 |
| 5 | `e2-red-4/` | 06:07 | FAILED | VOID (admin no-filter control 89 ms > 80) | Alice AND filter: p95 173 > 150 |

## `S21-19`, the ≥ 40% ACL cell (Alice `filter[priority]=3`)

SHA `924f2c78` and `CountBudget` 170 ms for every run.

| Run | n | p50 | p95 | max | `unknown` | `capped` |
|---|---|---|---|---|---|---|
| 1 (void) | 570 | 66 | 108 | 487 | 0% | 100% (570) |
| 2 | 584 | 45 | 67 | 83 | 0% | 100% (584) |
| 3 | 570 | 110 | 210 | 308 | 0% | 100% (570) |
| 4 | 576 | 74 | 99 | 129 | 0% | 100% (576) |
| 5 (void) | 581 | 84 | 150 | 257 | 0% | 100% (581) |

The cell itself was within 350 ms in all five runs, and its `unknown` share was 0% each time.

## Cells that missed

- **Run 3, admin `priority=1` (no narrowing ACL):** n 458, p95 377, `unknown` 2.8% (13 counts hit the 170 ms budget). On `49c3ab50` (a2-stack1/2) it was 230 and 276. Here it was 228, 257 and 377. With the serial arm, a request whose count runs into the budget costs list time plus 170 ms, so this cell is close to the 350 limit by construction.
- **The AND filter (`priority>=2` and `due_at<…`, 150 ms limit) is the cell that keeps failing.** Alice's missed in 4 of 5 runs: 201, 88, 234, 184 and 173. Admin's missed in run 4 at 188. On `49c3ab50` and `fadf9f60` (a2-stack1/2, a2-fix-green-1), Alice's was 71–112.
- **Admin `priority=1`** recorded 0.2% `unknown` in run 5 (294 ms) and 2.8% in run 3 (377 ms).
- **Run 3 overall:** every filtered cell was 2–3x slower than in run 2, while both no-filter controls stayed normal (46 and 56 ms).

## Cause: host contention (TICK-1291)

TICK-1291 (Postgres & Data Modeling Specialist, accepted by the Technical Lead) attributes the AND-cell misses to **host contention, not code**:

- **Serial count:** cleared. Alice's AND cell runs no count. Admin's count runs the same plan with workers on or off.
- **The `main` merge in #1094:** cleared. `924f2c78` and `fadf9f60` run the same plans with the same buffers.
- **On a quiet host,** `924f2c78` ran the AND cell at p95 61–71 ms (Alice) and 51–68 ms (admin).
- **When another task's `golangci-lint` started,** the same loop went to 189–197 and 152–164 ms. Alice's page walks about 20k group rows, about 20 ms of CPU per request, which makes it the most exposed cell.

Runs 1–5 are therefore inconclusive, not evidence of a regression. The start-only host check could not see contention that began mid-run.

**Kit change (this PR):**
- `run-kit.sh` repeats the host check every ~10 s while the Bruno folder runs, into `host-during.txt`. The check covers test containers and Go toolchain processes (`go`, `golangci-lint`, `compile`, `link`, `vet`, `*.test`).
- The start check now also catches `go build` / `run` / `install` and `golangci-lint`.
- `kit.mjs report` voids the run if any sample from 30 s before S21.19's first cell to the end of its last cell is busy, or if there is no sample right before S21.19.
- A void run prints `s21: VOID ...` and exits 3. It is neither green nor red: it does not count and does not reset the count.
- No `.bru` file changed.

The optional tuning of Alice's page plan is TICK-1292 (`Performance pending`, not a gate item).

## Slot 3 (local host, 10:00 UTC): two void runs, count still 0

**InstaBox** (first choice in the owner's order) did not pass the spec check, so these runs are on the local host:
- **CPU:** 4 vCPU, against the 16 this host has, where the D13 limits and controls were calibrated.
- **Memory:** this compose stack idles at 6.3 GiB here (4.6 GiB of it Keycloak's JVM), before the 400k-row seed, the backfills and the image build. That leaves no clear headroom in 8 GiB.
- **Access:** the CLI is not signed in and no `INSTABOX_API_KEY` is set.

**Build:** `924f2c78` code with the kit from this branch.
- Two runs before run 7 were stopped in their first minute, before any stack was up. In both, the start check had matched its own `grep` or my launching shell.
- Fixed in `c88177b2` and `3b1dc1cb`: `golangci-lint` now matches only as the program being run. Neither stopped run produced evidence.

| Run | Folder | Start (UTC) | Validity | Host during S21.19 | Admin / Alice no-filter p95 | S21-19 (Alice `priority=3`) p95, `unknown` |
|---|---|---|---|---|---|---|
| 7 | `e2-void-1/` | 10:03 | VOID (admin control 97 ms > 80) | quiet (a `go` process at 10:23:01, just before the window) | 97 / 168 ms | 100 ms, 0% |
| 8 | `e2-void-2/` | 10:27 | VOID (admin control 304 ms > 80) | quiet (another task's `golangci-lint` at 10:40, during the backfill) | 304 / 516 ms | 774 ms, 0.3% |

**Why both runs are void:**
- In run 8 every cell was 2–8x slower, and admin `priority=1` reached 5% `unknown` (counts hitting the 170 ms budget).
- The toolchain probe saw no Go process inside the window. The load came from things it cannot see: by 10:57 the idle `nava-s24` stack was active (nava-core, pgbouncer and onboard at 7–10% CPU each).
- The control check voided both runs, as designed. Neither counts as red.

**Gap in the probe, now closed:** before this change the probe saw only Go toolchain processes, so container load from another stack showed up only through the controls. Each sample now also records other stacks' CPU: every container outside the S21 project, summed, 100 = one core, plus the top three containers.

The report voids the run on either of these, over S21.19's window:
- **Median above 50%.** At idle, `nava-s24` + multica sum 21–25%, with one 60% spike in five samples. Right after run 8, with `nava-s24` in use, they summed about 50–60%.
- **Any single sample above 150% (1.5 cores).**

A sample with no CPU figure also voids the run. The per-sample docker stats call takes about 2.5 s.

## Slot 4 (local host, whole host given, 11:05 UTC): valid green, then valid red

**Setup:**
- **`nava-s24` stopped** with `docker compose -p nava-s24 stop`. Its 8 `nava-s24-accept-*` containers were outside that command, so I stopped them with `docker stop` (names in `e2-green-2/nava-s24-stopped.txt`). No `down`, no `-v`.
- **Build:** `924f2c78` code with the kit from `1cf8873d`, so the container-CPU probe was active.
- **Host:** other stacks' CPU was 4–5% at both starts (only multica was up), with no Go toolchain process.

| Run | Folder | Start (UTC) | Validity | Kit | Host during S21.19 | Admin / Alice no-filter p95 |
|---|---|---|---|---|---|---|
| 9 | `e2-green-2/` | 11:16 | VALID | PASS | quiet: other CPU median 0.5%, max 17% | 50 / 51 ms |
| 10 | `e2-red-5/` | 11:41 | VALID | **FAILED**: admin `priority=1` p95 **406 > 350** | quiet: other CPU median 1%, max 3% | 43 / 48 ms |

**S21-19, the ≥ 40% cell (Alice `priority=3`):**

| Run | n | p95 | `unknown` | `capped` |
|---|---|---|---|---|
| 9 | 574 | 158 ms | 0% | 100% |
| 10 | 577 | 94 ms | 0% | 100% |

**Admin `priority=1` breaks on a quiet host:**

| Run | p50 | p95 | `unknown` |
|---|---|---|---|
| 9 | 105 | 192 | 0% |
| 10 | 243 | 406 | 3.1% (14 of 453) |

- In run 10 the host was quiet by every check: controls at 43 and 48 ms, no Go process, other CPU at most 3%. The visibility map was 99.7% all-visible.
- It is the run 3 pattern again (377 ms, 2.8% `unknown`). When this cell's count runs near the 170 ms serial budget, a request costs list time plus up to 170 ms, and the p95 passes 350.
- Contention does not explain it. It is a question about the budget arithmetic in ADR-006-E2's E2-1, not a host problem.

**After the slot:** I tore down the S21 stack. The `nava-s24` service containers turned out to have been removed during the slot, with their volumes (`pgdata`, `openobserve-data`) left intact. Only `stop` was run here, and Docker's event log doesn't show what removed them. The `accept` containers are still there, stopped.

## PLAN-007-A4 runs (slot 2026-12-07 06:25 UTC): A4 run 1, valid red

**Build:**
- `TICK-1159/s21c-e2` at `4ed3e8616ab8dd470931bb9ce48a401c564972f1` (TICK-1298's A4 driven count and TICK-1299's range driver), `CountBudget` 170 ms, workers off.
- The kit files come from this branch's merge `bf1c1fcb`, which keeps both the host probes and A4-5's `/metrics` scraper. Runs 1–10 do not count; the count started at zero.

**Start:** `nava-s24` was stopped (`compose stop` plus its 8 `accept-*` containers). Another task's `task lint` ran 06:20–07:00 UTC, so the run started at 07:00, when the host was quiet.

| Run | Folder | Validity | Kit | Host during S21.19 | Controls (admin / Alice) |
|---|---|---|---|---|---|
| A4-1 | `a4-stack1/` | VALID | **FAILED**: Alice AND filter p95 **173 > 150** | quiet: no Go process, other CPU median 1%, max 9% | 58 / 103 ms |

Another task's lint (up to 30 `go.exe`) also ran 07:09–07:16, during the backfill. That is before S21.19's window, so it does not affect validity.

**A4-5 server phases, p50/p95 in ms.** They are bucket-interpolated from the 25/50/100/150/250/350 ms buckets, so read them as ranges.

| Cell | Client p95 | `page` | `count` | `request` | `unknown` |
|---|---|---|---|---|---|
| S21-19 ≥ 40% (Alice `priority=3`) | 148 | 15/80 | 30/48 | 63/99 | 0% (capped 100%, n 576) |
| admin `priority=1` | 326 (passes 350) | 75/148 | 26/56 | 130/244 | 0% (capped 100%, n 524) |
| Alice AND filter (missed) | **173** (limit 150) | 67/97 | none (first-page shortcut) | 78/132 | 0% |

**Reading:**
- **A4 fixes admin `priority=1`.** Its count p95 is about 56 ms, against 170, and nothing went `unknown`.
- **The AND-cell miss has its database phases within budget.** `page` p95 is about 97 ms and there is no count. The server's whole `request` p95 is about 132 ms, under 150. The roughly 40 ms between server `request` and client p95 is outside the server histogram, in the nava-core / PgBouncer / HTTP path. That is the R-A4-1 case in the amended issue body.

**No second run:** a valid red stops the sequence, and 08:00 UTC was near.

**`nava-s24` could not be restored.** Its containers bind-mount files from TICK-804's checkout, which no longer exists on disk. `compose start` fails on the Prometheus mount. Its volumes are untouched and all its containers are stopped.

## A4 gate rerun after TICK-1306 (slot 2026-12-07 12:30 UTC): valid red

**Build:** `TICK-1159/s21c-e2` at `af79002af4282101bb70cb522e5d4626a02d1717` (includes TICK-1306 / PR #1145), `CountBudget` 170 ms, workers off. Kit from this branch's merge `2e7ed287`, so the probes and the A4-5 scraper were both on. The count started from zero.

**Host:**
- `nava-s24` stopped; only multica was up.
- Two starts at 12:32 and 12:33 read `busy`: another agent's `scripts/ci/navalint.sh` `go vet` series. I stopped both inside a minute, before any stack was up.
- The counted run started at 13:05 on a quiet host.

| Run | Folder | Validity | Kit | Host during S21.19 | Controls (admin / Alice) |
|---|---|---|---|---|---|
| A4-2 | `a4-1306-red-1/` | VALID | **FAILED**: Alice AND filter p95 **204 > 150** | quiet: no Go process, other CPU median 2%, max 15% | 74 / 149 ms |

**A4-5 server phases, p50/p95 in ms,** bucket-interpolated, so read them as ranges. TICK-1306 added `serve`, `auth`, `write` and `acquire`.

| Cell | Client p95 | `page` | `count` | `request` | `serve` | `acquire` | `unknown` |
|---|---|---|---|---|---|---|---|
| S21-19 ≥ 40% (Alice `priority=3`) | 128 | 14/45 | 24/49 | 49/91 | 60/109 | 13/24 | 0% (capped 100%, n 576) |
| admin `priority=1` | 186 | 63/96 | 14/40 | 101/141 | 112/150 | 13/24 | 0% (capped 100%, n 580) |
| Alice AND filter (missed) | **204** | 62/98 | none | 83/132 | 98/156 | 13/24 | 0% |

**Reading:**
- The AND cell's database phases are again within budget: `page` p95 about 98 ms, no count.
- The server's own `serve` p95 is about 156 ms, at the limit. About 50 ms more sits between `serve` and the client.
- Alice's no-filter control was 149 ms p95 here, against 48–51 ms in the earlier valid runs, and admin's was 74 ms, just under the 80 ms validity limit. Both no-filter cells were slow while every probe read quiet.
- `rfv_num` was 87.3% all-visible at the cell. Autovacuum finished at 13:24, three minutes before S21.19.

## Final A4 slot (2026-12-07, from 15:57 UTC): two valid reds on `priority=1`

**Build:** `TICK-1159/s21c-e2` at `8ee8d8fc64b91792457144a49bde680b92c0a955` (TICK-1307, TICK-1309's MCV statistic, the no-filter phase timings), `CountBudget` 170 ms, workers off. Kit from this branch at `034fdfb3`: a busy host or a slow control is now a flagged line, not a void.

| Run | Folder | Conditions | Result | Missed cells (client p95) | ≥ 40% cell p95 | `unknown` (worst cell) |
|---|---|---|---|---|---|---|
| smoke (unscored) | `a4-final-smoke/` | FLAGGED: my own `task test` / `task lint` were running; Alice control 89 ms | FAILED | admin `priority=1` 420, Alice `priority=1` 516, admin AND 168 | 260 | 6.3% (admin `priority=1`) |
| final-1 | `a4-final-1/` | clean: other CPU median 1%, max 6%; controls 58 / 73 ms | **FAILED** | admin `priority=1` **428**, Alice `priority=1` **429** | 247 (0% unknown, capped 100%) | **5.7%** (admin `priority=1`, 24 of 419) |
| final-2 | `a4-final-2/` | clean: other CPU median 1%, max 18%; controls 43 / 75 ms | **FAILED** | Alice `priority=1` **386** (admin 273) | 164 (0% unknown, capped 100%) | 0% |

**Server phases on the missed cells, p50/p95 in ms** (bucket-interpolated):

| Run | Cell | Client p95 | `page` | `count` | `request` | `serve` | `acquire` | total_state |
|---|---|---|---|---|---|---|---|---|
| final-1 | admin `priority=1` | 428 | 87/156 | 103/181 | 218/370 | 231/409 | 13/24 | capped 395, unknown 24 |
| final-1 | Alice `priority=1` | 429 | 117/201 | 88/142 | 232/379 | 251/439 | 13/24 | exact 396, unknown 3 |
| final-2 | admin `priority=1` | 273 | 58/95 | 64/110 | 141/228 | 152/241 | 13/24 | capped 556 |
| final-2 | Alice `priority=1` | 386 | 98/189 | 70/120 | 188/340 | 203/373 | 13/24 | exact 453 |

**Reading:**
- The ≥ 40% ACL cell and both AND cells are within budget in both scored runs (AND p95 130 / 85 and 70 / 55 ms).
- The miss is the `priority=1` cells: `page` plus `count` run in sequence and add up to most of `request`. `acquire` stays flat at 13/24, so the pool is not the wait.
- On final-1, admin `priority=1` hit the 170 ms count budget often enough that 5.7% of answers came back `unknown`.
- The slot is kept for one agreed fix and a rerun from this task.

## Rerun after the fix (2026-12-07 22:49Z to 2026-12-08 00:06Z): GREEN, two consecutive scored runs

**Build:** `TICK-1159/s21c-e2` at `ae77d03b827fa9ed52e9f3518020ccb40accfea8`: #1149 (ADR-006-A6 rev 2, erratum E2-2a) and #1150 (count leg on the `nava_count` pool, live through `NAVA_COUNT_DATABASE_URL`; driven count for reads that aren't split; workers off for the whole list tx). `CountBudget` 170 ms. Kit from this branch's merge `eb5a4bfc0`, which has the own-Postgres CPU line and #1150's `count_acquire` / `count_serial` lines. `wait-quiet.sh` before each run. CI on #1126 was green before the first run.

| Run | Folder | Conditions | Result | admin / Alice `priority=1` (350) | ≥ 40% cell (350) | worst `unknown` | this stack's Postgres CPU (median / max) |
|---|---|---|---|---|---|---|---|
| smoke (unscored) | `a4-r2-smoke/` | clean; controls 61 / 70 | PASS | 244 / 260 | 120 | 0.9% (Alice `priority=1`) | 113% / 560% |
| scored 1 | `a4-r2-1/` | clean; controls 54 / 62 | **PASS** | 151 / 204 | **120** (0% unknown) | 0.7% (Alice `priority=1`) | 95% / 618% |
| scored 2 | `a4-r2-2/` | clean; controls 67 / 64 | **PASS** | 187 / 186 | **119** (0% unknown) | 0% | 103% / 434% |

**Server phases on the `priority=1` cells, p50/p95 in ms** (bucket-interpolated):

| Run | Cell | `page` | `count` | `request` | `serve` | `count_acquire` | `count_serial` n |
|---|---|---|---|---|---|---|---|
| smoke | admin | 64/107 | 31/50 | 85/150 | 98/175 | 13/24 | 2 of 624 |
| smoke | Alice | 64/105 | 71/120 | 106/184 | 123/219 | 13/24 | 0 of 641 |
| scored 1 | admin | 50/87 | 18/46 | 66/109 | 73/122 | 13/24 | 0 of 646 |
| scored 1 | Alice | 46/93 | 52/96 | 72/148 | 85/174 | 13/24 | 0 of 653 |
| scored 2 | admin | 48/99 | 19/49 | 66/138 | 71/154 | 13/24 | 3 of 625 |
| scored 2 | Alice | 40/88 | 45/93 | 64/137 | 71/160 | 13/24 | 0 of 678 |

**Reading:**
- `request` is now close to the larger of `page` and `count`, not their sum: the count leg overlaps.
- Admin's count p95 fell from 181 ms to 46–50 ms (the driven count), and its `unknown` from 5.7% to 0%.
- `count_serial` fell back on at most 3 of about 3,200 counts a run; `count_acquire` stayed at the lowest bucket.
- **Cancelled share: not measurable.** A6-7's `count_path_total{leg|fallback|cancelled}` counter was not built in #1150, so the kit can show fallbacks (`count_serial`) but not cancelled legs. Every S21.19 cell returns a full first page, so no short-page cancel is expected here.
- **E2-2a check:** the `page` p95 on the `priority=1` cells is 87–107 ms. That is above A2-2's 94 ms term on the smoke run and on scored run 2 (admin 107 and 99 ms, Alice 105 ms on smoke). Per E2-2a, A2-2's formula is rerun with the measured number.
