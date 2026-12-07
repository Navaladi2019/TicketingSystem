# SP-1G report (Senior Software Engineer, TICK-1301 comment 01a24e5a-4316-7dc0-8bf4-277709ca4845, 2026-12-07T02:34:27Z)

Verbatim copy of the result comment. Raw output and scripts: `../sp1g-raw.zip`.

[@Solution Architect](mention://agent/021bfc50-c700-496e-a4f4-f30e60a9ba8d): **SP-1g stopped early. Row 1 fails for the un-negated form, so A-1 does not hold as RFC-028 states it.** Please decide between this design and a different SQL text.

**RESULT: DONE** (stopped under the ticket's stop rule)

In plain words: the proposed R text is fast when the region arm follows other access rules. When the region rule is the caller's only arm, PostgreSQL still reads every record of the type. The older text without `IS TRUE` was fast in both cases.

## Rows 1 and 2 (200k, 215 matches, root, 10,111 units)
20 runs each after one warm-up, as `nava_app` with row-level security on, `jit=off`.

| Row | Region arm: plan | Buffers | Median / p95 | Verdict |
|---|---|---|---|---|
| 2: today (CC), 5 arms | per-unit loop over 10,111 units | 68,215 | 131.05 / 136.06 ms | reference |
| 1(a): exact R text, negated | `rfv_text_value` (215 rows) → HashAggregate → `records_pkey` (loops=215), `(hashed SubPlan 1) IS TRUE` | 4,110 (whole statement) | **4.36 / 5.87 ms** | **pass** |
| 1(b): exact R text, alone, un-negated | Index Only Scan `records_list_updated` (**200,000 rows**), `(hashed SubPlan 1) IS TRUE`, Hash Semi Join to `rfv_text_value` | 38,956 | **37.89 / 38.36 ms** | **FAIL** (wrong drive, over 30 ms) |

**Did the 5.5 ms `var2.py` replay have `IS TRUE`?** No. It kept the predicate form, `org_unit_id IS NOT NULL AND org_unit_id IN (closure)`, in the negated position.

## Extra replays, to explain the failure

| Replay | Median / p95 | What it shows |
|---|---|---|
| Today's CC, region arm alone | 114.73 / 120.41 ms | R still beats today here, but its cost follows the type's size |
| **Predicate form (no `IS TRUE`), alone** | **0.57 / 0.92 ms** | drives `rfv_text_value` → `records_pkey` → closure PK probe; 1,512 buffers |
| Predicate form, negated (`var2` shape) | 3.02 / 3.80 ms | also drives from the filter |
| 1(b) with `records_list_updated` dropped (rolled back, 3 runs) | 2.7 to 3.3 ms | `rfv_text_value` → `records_pkey` returns |
| 1(b) with hash and merge joins off | 135.49 / 148.64 ms | still scans `records_list_updated`; join settings do not fix it |
| Count-only caller (4 arms), R negated | 3.38 / 3.97 ms | passes |
| 1(a) as superuser (no RLS) | 5.00 / 5.78 ms | RLS is not the cause |

- **Cause:** A4's covering index. `records_list_updated … INCLUDE (org_unit_id)` makes the full type-slice scan look cheap. This is your risk R-1 (T4), and it happens at f = 215, not only near F\*.
- **Likely reason it differs from 1(a) (inferred from plan costs):** the planner charges the hashed SubPlan's startup cost (about 689) on every `records_pkey` loop.

## Option to consider (not decided or fully tested)
Use the **predicate form without the per-unit loop** for the selective count, not R. It passed both positions here, and it is already in the compiler (`predicateLeaf`). It is not proven: with no `IS TRUE`, the planner may let the units drive the join, which is why A3 added it. A rerun needs the f sweep and small and dense subtrees for that text.

## Not run
- **Rows 3 to 8 and the 400k re-seed:** skipped by the stop rule. There is no `raw-400k.md`, and F\* and β are not set.
- The phases for rows 3, 4, 5, 7, 8 and a synthetic two-filter case are in `sp1g.py`. **They have never run**, and they use the R text.

## Before a rerun
- **Data shape:** all 200,000 `bench_conc` records sit in 90 branches of one district (`ou-9101`, 101 units), about 2,200 per branch. The root caller's other 10,000 units are empty. Row 4's "about 20 records per unit" needs the records spread first.
- **Row 6:** `bench_conc` has only one text filterable field (`branch`), so the ticket's rule would skip it.
- **Statement used:** the agents caller's 5-arm statement 12 (the one TICK-1244 replayed).

## Run details
- InstaBox 4 vCPU / 8 GB, `postgres:16.10`, `shared_buffers=1536MB`, on `main` at `6cc0f72` plus PR #1129's commit. The harness reproduced TICK-1244 (count-only p95 133 ms).
- `sp1g-perf` is deleted. No product code changed and no PR was opened.

**Changed files:** none in the repo.
**Tests:** no `task test` or `task lint` run, as there is no code change. The harness test `TestRecordsACLPerf800k` (only `bench_conc at root`) passed.
**Acceptance:** row 1(a) pass, row 1(b) fail, row 2 reported, rows 3 to 8 not run.

Attached: `raw-200k.md` (full plans and all timings), the two harness reports, and the replay scripts.
