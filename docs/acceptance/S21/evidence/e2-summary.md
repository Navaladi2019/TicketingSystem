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

The task needs two consecutive green runs. It got one green run between two red runs.

| Run | Folder | Start (UTC) | Kit | Validity | Failed D13 cells |
|---|---|---|---|---|---|
| 1 | `e2-red-1/` | 04:14 | FAILED | VOID (admin no-filter control 104 ms > 80) | Alice AND filter: p95 201 > 150 |
| 2 | `e2-green-1/` | 04:47 | PASS | VALID | none |
| 3 | `e2-red-2/` | 05:09 | FAILED | VALID | admin `priority=1`: p95 377 > 350; Alice AND filter: p95 234 > 150 |

## `S21-19`, the ≥ 40% ACL cell (Alice `filter[priority]=3`)

SHA `924f2c78` and `CountBudget` 170 ms for every run.

| Run | n | p50 | p95 | max | `unknown` | `capped` |
|---|---|---|---|---|---|---|
| 1 (void) | 570 | 66 | 108 | 487 | 0% | 100% (570) |
| 2 | 584 | 45 | 67 | 83 | 0% | 100% (584) |
| 3 | 570 | 110 | 210 | 308 | 0% | 100% (570) |

The cell itself was within 350 ms in all three runs, and its `unknown` share was 0% each time.

## Cells that missed

- **Run 3, admin `priority=1` (no narrowing ACL):** n 458, p95 377, `unknown` 2.8% (13 counts hit the 170 ms budget). On `49c3ab50` (a2-stack1/2) it was 230 and 276. Here it was 228, 257 and 377. With the serial arm, a request whose count runs into the budget costs list time plus 170 ms, so this cell is close to the 350 limit by construction.
- **Runs 1 and 3, Alice AND filter (150 ms limit):** p95 201 and 234. Run 2 had 88, and earlier A2 runs had 71–112.
- **Run 3 overall:** every filtered cell was 2–3x slower than in run 2, while both no-filter controls stayed normal (46 and 56 ms).
