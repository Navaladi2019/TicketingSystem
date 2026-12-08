# Region access at 800k: `org_unit_id = ANY(S)` (SP-1, S31 rerun)

Scope: TICK-932, PLAN-011 P11-01, ADR-010 D7 and R1. The question: on the
P3-36 800k bench, does the support-agent incident list (`sort=-updated_at`,
first page) stay at or under the 150 ms p95 list budget
(`docs/quality/acl-perf-800k.md:16`, 146.2 ms today, so 3.8 ms of headroom)
when the read predicate gains D7's leaf
`org_unit_id IS NOT NULL AND org_unit_id = ANY($S)`, for |S| = 10, 100, 1,000
and 10,000?

## Rerun after A3 (TICK-1105, ADR-010-A3 A3-9 and A4-10, scored per A2-11)

**PASS. A2-R6: closed** (Solution Architect, 2026-11-29). Every scored row
passes p95 against 150 ms for both personas. The worst is 124.73 ms (wide
m = 0, agents). The ticket-at-root row passes under the Solution Architect's
reading of the 1 ms band, which is one-sided. The pair is valid: no void, no
gated attempt, and the ORDER check is OK in both logs.

A3-R1 fired on two cells (`bench_conc` 10,111 and wide m = 0, agents). The
Solution Architect accepts it as a margin residual, with no α change and no
amendment. A3-R2 trigger 2 did not fire. See "Rulings" below.

### Window, commits and gates

- **Window:** 2026-11-28 23:22Z to 2026-11-29 01:01Z, inside the CTO's
  reservation to 02:30Z. The A2 control ran 23:22:49Z to 00:11:41Z, then
  `main` ran 00:11:41Z to 01:01:27Z.
- **Commits:**
  - `main` run: PR #955 head `80aa1b768cf42d7195593c0a9906ea7cd4cf1b69`.
    It merges `main` `6a406fe71b076e77c8e113cb433906f4f9ed6552` and makes
    one test-only rename, `perfTypeBody()` → `perfTypeBodyWith("")` (CTO
    approval, TICK-1105 comment 01a22471).
  - A2 control: `e4926808`, with the same `records_perf_*_test.go`,
    `testdata/perfplan` and `bench/acl-perf/run.sh` copied in.
- **A2-4 (TICK-739, ADR-006-A2) is in `main`.** It merged on 2026-11-28
  (PR #979). See the wide cells below for its effect.
- **Pre-flight:**
  - Power: on AC (`BatteryStatus = 2`, 69%).
  - Wake lock: PID 33320, 23:17:29Z to 01:01:41Z.
  - Host: only the `multica-*` containers were running, so none were
    stopped. The Multica daemon reported 1 running task (this one).
  - The container sampler logged **no foreign container** in either run.
- **Step 9, the floor probe (23:17 to 23:22Z):** `PROBE PASS`. The median
  of the 30 window p50s was 1.07 ms (min 0.66, max 1.11, gate 3 ms).
- **Floor gate per attempt:** 1-client `SELECT 1` p50 stayed between 0.57
  and 1.99 ms, before and after every attempt in both runs (gate 3 ms).
  The 8-client floor at seed was 0.57 ms p50 for the control and 1.07 ms for
  `main`.
- **Void rules (`gaps.py`):** both runs had 0 gaps over 30 s and 0
  `docker ps` timeouts. ORDER OK: the wide setup is on log line 92, after
  the last TICK-1037 result on line 91, in both logs.
- **Attempts:** all 68 attempts were first attempts with `gated=""`, so
  nothing was re-run.
- **Method:** unchanged from TICK-1037. `NAVA_PERF_SECONDS=60
  NAVA_PERF_ONLY='^region:' sh bench/acl-perf/run.sh`, `postgres:16.10`,
  P3-01's settings, one client, each row paired with the plain agent
  request, the floor and base-tail gates.

Raw region reports: `acl-perf-region/tick1105-region-main.md` and
`acl-perf-region/tick1105-region-control.md`. Probe and gate output:
`acl-perf-region/tick1105-gates.md`. The full raw reports (every plan) and
the logs are attached to TICK-1105.

### Rows (handler p95 in ms, worst persona scored against 150 ms)

"Shape" is the `main` run's `authz_under_list_shape_total`. The control's
shape follows in brackets.

| Row | `main` agents | `main` count-only | Control agents / count-only | Shape `main` (control) | Verdict |
| --- | --- | --- | --- | --- | --- |
| area (10) | 57.42 | 49.64 | 48.34 / 45.02 | c3 (c3) | pass |
| district (101) | 64.11 | 65.60 | 57.80 / 58.18 | c3 (c3) | pass |
| region (1,011) | 54.47 | 53.60 | 47.84 / 48.56 | walk (walk) | pass |
| root (10,111), ticket | 52.85 | 50.97 | 61.12 / 78.73 | walk (walk) | pass; see the 1 ms check |
| district hot | 52.59 | 56.04 | 57.05 / 54.74 | walk (walk) | pass |
| district thin | 55.94 | 56.36 | 54.74 / 55.42 | c3 (c3) | pass |
| uniform m = 1,001 | 59.66 | 58.21 | 60.36 / 54.72 | c3 (c3) | pass |
| uniform m = 3,000 | 64.90 | 68.30 | 62.12 / 64.87 | c3 (c3) | pass |
| uniform m = 4,500 | 56.75 | 64.30 | 56.28 / 63.93 | walk (walk) | pass |
| uniform m = 10,000 | 53.29 | 57.86 | 56.19 / 59.35 | walk (walk) | pass |
| `bench_rare` at root | 49.58 | 48.94 | 51.38 / 50.84 | walk (walk) | pass |
| **`bench_conc` 9,099 (m = 0), A3-9** | **78.71** | **62.05** | 89.97 / 97.29 | **records** (c3) | **pass** |
| **`bench_conc` 10,111 (root), A3-9** | **63.45** | **73.67** | 55.30 / 60.29 | **records** (walk) | **pass**; A3-R1 trigger |
| `bench_conc` 9,099, state=new (info) | 66.75 | 47.23 | 112.55 / 101.56 | records (c3) | info |
| `bench_conc` 10,111, state=new (info) | 71.16 | 68.82 | 98.31 / 93.23 | records (walk) | info |
| **wide 250k, m = 0, A3-R2** | **124.73** | **100.08** | 92.54 / 99.50 | **records** (c3) | **pass**; A3-R1 (agents) |
| **wide 250k, m = 500, A4-10** | **63.35** | **102.96** | 99.62 / 119.86 | **records** (c3) | **pass** |

The harness labels the `bench_conc` 10,111 row "info", which is TICK-1037's
label. A3-9 adds it as a scored row, so it is scored here.

Every A3 row ran as shape R (`records`), and every TICK-1037 row kept its A2
shape.

### Ticket at root under the selector (A3-9, A3-2 step 3)

Net median (row p50 minus the paired base p50):

| Persona | `main` | Control | Δ |
| --- | --- | --- | --- |
| agents | +11.45 | +14.24 | −2.79 |
| count-only | +11.70 | +17.90 | −6.20 |

- **Pass (ruling 2).** The gap is outside 1 ms, but `main` is faster than
  the control, not slower. A closure count that A3-2 step 3 forbids would add time, so a
  faster `main` does not suggest one ran.
- The control's count-only attempt had a heavier paired base: p50 37.94 ms
  (n = 631), against about 25 ms in the neighbouring rows.
- The Solution Architect ruled the band one-sided (ruling 2 below), so the
  row passes.

### Wide cells: A4-10 items (Solution Architect's ruling, 2026-11-27)

CC is the A2 control's count from the same window.

| Cell | Count, `main` (R) | Count, control (CC) | Regional arm's plan | `Index Cond` starts with `tenant_id` | Rows read vs N̂_e |
| --- | --- | --- | --- | --- | --- |
| m = 0, agents | 0.959 ms | 0.836 ms | Bitmap Heap Scan on `records` (bitmap index `records_number_key`) | yes | 0 of 33,366 |
| m = 0, count-only | **no count: A2-4 in `main`** | 24.812 ms | n/a | n/a | n/a |
| m = 500, agents | 0.787 ms | 0.929 ms | Bitmap Heap Scan on `records` (`records_number_key`) | yes | 0 of 33,366 |
| m = 500, count-only | 36.256 ms | 101.996 ms | Bitmap Heap Scan on `records` (`records_number_key`) | yes | 33,366 of 33,366 |

- **No count plan for m = 0 count-only (A4-10, second sentence; CTO
  condition 2).** The region-only caller's first page holds the whole
  result, so A2-4 skips the count. The cell is still timed and scored:
  100.08 ms, pass.
- **m = 0, agents.** This persona's first page is full, so A2-4 does not
  apply and the count runs. Its regional arm reads 0 rows.
- **The plan is not an Index Only Scan of `records_list_updated`.** That is
  the case A4-R5 expects for a negated arm.
- **Tenant and type bound.** `records_number_key` is
  `UNIQUE (tenant_id, entity_definition_id, number)`, so the read stays
  inside the caller's tenant and type. There is no Seq Scan on `records`,
  and no cell reads more than N̂_e rows.
- **Plan class compared with the control.** The control's regional arm was
  `Index Scan using records_org_unit`. In 27 Nov's smoke run it was
  `Index Scan using records_number_key`. The A4-R5 row of the ruling covers
  both.

### Rulings (Solution Architect, 2026-11-29)

The Solution Architect read these from the traced per-statement tables in
the raw reports (TICK-1105 comment 01a224d8-5a42).

1. **A3-R1 fired, and is accepted as margin, with no α change and no
   amendment.** It fired on two R cells under N̂_e/|S| = 3.3:
   - `bench_conc` 10,111 (ratio 1.98): +13.4 ms worst-persona p95 over A2.
     A2's P3 stops after 97 units at root, while R's folded probe counts
     all 10,111.
   - wide m = 0, agents (ratio 33,366 / 10,111 = 3.2999): +32.2 ms. With
     0 regional matches, the R page walks the scattered heap until the other
     arm fills the page.

   At the same ratio, R is cheaper at m = 500, by 36 / 17 ms. It is also
   cheaper for `bench_conc` 9,099. The selector has neither m nor P3's
   branch when it chooses, so lowering α or asking P3 first would lose those
   wins.

   **Restated residual:** "R can cost up to +32 ms p95 over A2 at
   N̂_e/|S| < 3.3 when the regional arm matches nothing on a scattered heap
   (wide m = 0, agents: 124.73 ms), or when A2 would take W0 (bench_conc
   root: +13 ms). It is cheaper elsewhere." It re-triggers only if an R row
   goes over 150 ms (AC 4).
2. **Ticket at root, the 1 ms check: pass.** In the `main` run, statement 7
   of this row is the plain P3 count, not the folded probe, so A3-2 step 3
   skipped the closure count as designed. The 1 ms band is one-sided: it
   catches time a closure count would add, and a faster `main` meets it.
   The gap comes from the control's count-only attempt, which ran on a
   heavier base (`BEGIN` 2.86 vs 1.73 ms p50).
3. **A3-R2 trigger 2: not triggered.** "Slower than CC" is judged on the
   traced per-statement p50 over the run. For wide m = 0 agents, that is
   3.73 ms for R (n = 430) against 4.02 ms for CC (n = 559). The 0.959 vs
   0.836 ms gap came from one EXPLAIN of a count that reads 0 rows. The plan
   is A4-R5, bounded by tenant and type, with no Seq Scan.

### Routing

- **AC 2: PASS. A2-R6: closed** (Solution Architect, 2026-11-29). A3-9's
  rows pass, and ticket at root passes per ruling 2. A3-R1 and A3-R2 are
  separate residuals and never gated A2-R6. The cost A2-R6 tracked falls:
  - at 9,099 units, from +47.6 / +62.2 ms Δp95 to +36.1 / +24.0 ms;
  - with `state=new`, from +78 ms to +30.3 ms.
- **A3-R1 (AC 3), two cells, reported to the Solution Architect:**
  - `bench_conc` 10,111 (ratio 1.98): p95 63.45 vs 55.30 ms (agents) and
    73.67 vs 60.29 ms (count-only);
  - wide m = 0, agents (ratio 3.2999): p95 124.73 vs 92.54 ms.

  Both are accepted as a margin residual (ruling 1).
- **A3-R2 trigger 2:** not triggered (ruling 3).
- **No FAIL under AC 4.** No row is over 150 ms. Nothing goes to the
  Technical Lead, and no code or α changed. The closest row is wide m = 0,
  agents, 25.3 ms under the budget.

## Filtered region lists (TICK-1101, information only)

**All rows clean, every row under 150 ms.** The worst is the branch-only
list at root, at 102.93 ms p95 (agents). The filter narrows the page, but
not the work: under shape R, the regional arm still reads every record of
the type (20,000), and only then keeps the 215 that match the branch. It
reads every unit of S once, from the closure. The cost follows the type's
size, not |S| and not the filter's matches.

### Run (2026-12-02, 07:49 to 08:17Z, PR #1023 at `96e07a1e`)

- **Commit.** `96e07a1e` is the harness, merged with `main` `993d2afa`.
- **Host:**
  - Pre-flight `docker ps` showed only the `multica-*` containers. The
    TICK-1224 kit stack had been torn down.
  - Power on AC, with a wake lock for the whole run.
  - The 10 s container sampler logged no foreign container in 163 samples,
    and its longest gap was 11 s.
- **Gates.** All 16 attempts were first attempts with `gated=""`:
  - floor p50 0.58 to 1.61 ms (gate 3 ms);
  - base p95/p50 1.58 to 1.94 (gate 2.0). The highest is the root
    `state=new` agents row.
- **Setup.** 9 min 18 s. `regionBranchCheck`: the field is ready, with
  20,000 side rows and 215 on `ou-9103`. N̂_e = 20,000 and K\* = 1,000.
- **Raw report.** `acl-perf-region/tick1101-region-run.md` holds the rows
  and the plan summary. The full raw report (every plan) and the log are
  attached to TICK-1101.

### Rows (handler p95 in ms, 1 client, information only)

All four existing `bench_conc` rows ran in the same window as the reference.
Every row ran as shape R (`records`).

| Row | Agents | Count-only | Agents base / Δ | Count-only base / Δ |
| --- | --- | --- | --- | --- |
| 9,099, no filter | 76.31 | 60.01 | 43.65 / +32.66 | 37.83 / +22.18 |
| 10,111, no filter | 59.04 | 60.71 | 39.59 / +19.46 | 38.75 / +21.96 |
| 9,099, `state=new` | 52.51 | 37.93 | 32.08 / +20.43 | 32.36 / +5.57 |
| 10,111, `state=new` | 71.52 | 54.44 | 38.17 / +33.35 | 33.16 / +21.28 |
| **9,099, branch + `state=new`** | **51.08** | **47.66** | 30.88 / +20.19 | 29.95 / +17.71 |
| **10,111, branch + `state=new`** | **52.55** | **50.59** | 29.57 / +22.98 | 30.04 / +20.55 |
| **9,099, branch** | **65.20** | **63.39** | 36.01 / +29.19 | 36.21 / +27.18 |
| **10,111, branch** | **102.93** | **95.77** | 42.63 / +60.30 | 41.10 / +54.67 |

### Do the probe and the count still visit every unit of S with a filter?

Known, from the captured plans:

- **Probe (statement 8, R's folded probe): yes, once, and it never reads
  `records`.** It counts S from the closure: `loops=9` × 1,011 rows at
  9,099 units, and 10,111 rows at root. Its records branch is
  `never executed`. It takes no filter (A2-6 requirement 1), so its cost
  is the same with or without one: 3.3 to 4.3 ms.
- **Page and count: every unit of S once, as a hashed subplan.** The
  regional arm reads the closure in one Index Only Scan (9,099 or 10,111
  rows) and tests each record against that hash. There is no per-unit
  `records_org_unit` walk (A2's CC had `loops=9099`).
- **Where the records side starts:**
  - **branch + `state=new`:** a bitmap on `records_list_state` (982
    rows), then a semi-join to the 215 `rfv_text` matches. The page runs
    in 3.8 to 6.6 ms. The first page holds the whole result, so A2-4
    skips the count.
  - **branch only:** a bitmap on `records_number_key` for **every record
    of the type** (20,000 rows, 3,334 heap blocks), then a Hash Semi Join
    to the 215 `rfv_text` rows. The page takes 10.3 to 14.7 ms. At root,
    the 215 matches fill more than a page, so the count runs as well and
    repeats the same 20,000-row read (13.3 to 13.7 ms). That is why it
    is the slowest row.
  - At 9,099 units, the type has no record in S (m = 0). The branch-only
    page still reads all 20,000 rows to find none; the count is skipped.
- **The plan never starts from the filter.** No plan drives from the 215
  `rfv_text` rows into `records_pkey`. The planner prefers the
  type-wide bitmap scan, then hashes the side table.

**Inferred:**

- A selective data filter does not shorten the regional arm. It costs
  N̂_e (the type's records), not m and not the matches. On this type
  that is 20,000 rows, about 11 ms per statement. A type with 400k
  records and a selective data filter would read 400k rows, twice when
  the count runs. That is not measured here.
- Adding a fixed-column filter (`state`) gives the planner a narrower
  bitmap, so branch + state is the cheapest filtered row.

### Method (fixed before the run)

- **Question.** How long does a `bench_conc` list take once it is filtered
  by branch and state, or by branch only? Do the probe and CC still visit
  every unit of S when a filter is present?
- **Filter.** `branch` is a text property on `bench_conc`, flagged
  `x-nava-filterable` (ADR-006). It names the branch the record sits in
  (`ou-<pre>`). The filter value is `ou-9103`, the first branch of
  district pre 9101, about 222 of the 20,000 records. So
  `filter[branch]=ou-9103` compiles to the D7 `EXISTS` on `rfv_text`.
  `filter[state]=new` stays the fixed column, as in TICK-1037.
- **Setup.** The type's create registers the field as `backfilling`.
  There is no worker here, so the setup copies the side rows with
  `record_field_coerce` and marks the field `ready`, as the backfill
  would. `regionBranchCheck` stops the run unless the field is ready,
  every `bench_conc` record has a side row, and `ou-9103` matches. That
  rules out timing a 422 or an empty filter. `rfv_text` is vacuumed and
  analysed with `records`.
- **Rows.** Each row runs for both personas (agents and count-only):
  - `bench_conc`, regions 0–8 (9,099 units), branch + `state=new`
  - `bench_conc` at root (10,111 units), branch + `state=new`
  - `bench_conc`, regions 0–8, branch only
  - `bench_conc` at root, branch only

  They run after the existing `bench_conc` rows. The rows already in the
  harness keep their statements, because none of them filters on `branch`.
- **Gates.** Same as TICK-1037: the floor gate, the base-tail gate
  (`perfBaseTailGate = 2.0`), the container watch, and up to 3 attempts
  per row. The rows are unscored and gate nothing.
- **Reported per row:** p95 for each persona, the paired base and Δ, the
  shape (`authz_under_list_shape_total`), and each statement's plan from
  the raw report. The plans answer the question: the probe's and the
  count's `loops` on the closure and on `records_org_unit` (or the R
  count), against |S|.
- **Command:**
  `NAVA_PERF_SECONDS=60 NAVA_PERF_ONLY='^region: bench_conc' sh bench/acl-perf/run.sh`.

## S31 rerun after A2 (TICK-1037, R1 per ADR-010-A2 A2-11)

**R1: PASS.** Every row passes for both personas under the rules fixed
before the `bench_conc` rerun (TICK-1091 item 1). The rerun's clean attempts
are 70.08 ms (agents) and 82.69 ms (count-only) p95, against 150 ms. The
earlier 161.57 ms attempt (paired base tail 3.2× its median) is void under
the base-tail gate and stays on record below.

The other rows pass for both personas, at most 87.29 ms p95 (the
region-only caller at region size). The A2-R1 cells (m ≈ K\*: uniform
m = 3,000 / 4,500) pass at 79.92 / 86.83 and 65.65 / 76.71 ms. Their
verdicts stand (Technical Architect, TICK-1091).

### `bench_conc` rerun (bench slot 4, 2026-11-22, PR #846 at `7b9f587c`)

- **Start.** The first start, at 12:30:40Z, was **refused** by the
  run-level floor gate: p50 4.15 ms > 3 ms. Another task was running the
  full `go test -race ./...` suite on the host, with no container. No
  numbers were taken. I reran it at 12:45:54Z, once that suite had finished
  and CPU was at 4%. Pre-flight `docker ps` both times showed `multica-*`
  only.
- **Clean on the first attempt, every row.** Floor p50 0.54 to 0.93 ms,
  base p95/p50 1.31 to 1.39 (gate 2.0), and no foreign container.
  Setup took 11 min 1 s.

| Row (p95, ms) | Agents | Count-only | Agents base p95 / Δ | Count-only base p95 / Δ | Verdict |
| --- | --- | --- | --- | --- | --- |
| **`bench_conc`, regions 0–8 (9,099)** | **70.08** | **82.69** | 22.51 / +47.57 | 20.46 / +62.23 | **pass** |
| `bench_conc` at root (10,111), info | 33.14 | 41.40 | 21.48 / +11.65 | 25.12 / +16.28 | info |
| `bench_conc`, regions 0–8, `state=new`, info | 101.09 | 92.91 | 23.09 / +78.00 | 22.01 / +70.90 | info |
| `bench_conc` at root, `state=new`, info | 88.84 | 86.74 | 21.63 / +67.21 | 22.19 / +64.55 | info |

- **Do the probe and CC still visit every unit of S with a filter?** Known,
  from the captured plans (`acl-perf-region/tick1037-region-run2-bench-conc.md`
  for the times; the raw report, attached to TICK-1037, for the plans):
  - **Probe (P3):** it takes no filter, so its cost doesn't change
    (19.7 → 20.0 ms p50 at 9,099 units).
    - At regions 0–8 it visits every unit: closure `loops=9`, 1,011 rows
      each; `records_org_unit` `loops=9099`.
    - At root it stops after 97 units, because it reaches its K\* + 1
      cap in district pre 9101.
  - **CC count: yes, it walks every unit, and the filter does not shorten
    the walk.**
    - At regions 0–8 the region branch runs `records_org_unit`
      `loops=9099`.
    - At root it is `loops=10111`, with the state test applied to each
      record found. Its time goes from 21.6 to 43.0 ms p50.
  - **The page:** its region term is the C3 walk at 9,099 units
    (18.6 ms p50) and the W0 `EXISTS` at root (10.8 ms p50).
  - **Inferred:** a selective filter makes the region-only count do more
    work at a large S, not less: +67 ms Δp95 at root with `state=new`,
    against +12 ms without it. Every such row stays under 150 ms here, with
    49 ms margin or more. This is A2-R6's shape: the cost follows the units
    of S, not the records that match.
- **What the earlier attempt was:** the same row now passes at 70.08 ms on a
  quiet host. That fits TICK-1091's reading that the 161.57 ms attempt was
  host noise.

The rules below were fixed before the rerun, so before any number existed:

- **Gate added** (`perfBaseTailGate = 2.0`, `gateReason`): a region attempt is
  void if its paired base p95/p50 > 2.0. The floor gate only sees an
  attempt's start and end, and this gate catches host noise in between. The
  other 26 attempts had a ratio of 1.34 to 1.65, so applied retroactively the
  gate voids none of them.
- **A clean attempt** has the floor gate, the base-tail gate and the
  container watch all green. Each row gets up to 3 attempts.
- **Outcome:**
  - **R1 FAIL confirmed** if any clean agents or count-only attempt has a
    p95 > 150 ms.
  - **Pass** if every clean attempt is ≤ 150 ms.
  - **Inconclusive** if a row has no clean attempt in 3. Then host
    availability goes to the CTO, and the row is not scored.
- **Command:**
  `NAVA_PERF_SECONDS=60 NAVA_PERF_ONLY='^region: bench_conc' sh bench/acl-perf/run.sh`.
  The same selector runs the information-only rows below.
- **Information-only rows** (Technical Lead, 2026-11-22). They are
  unscored and change neither R1 nor the rules above. They keep every gate
  and its re-runs. Both personas run each one, and the raw report EXPLAINs
  each row's statements.
  - `bench_conc` at root (10,111 units), unfiltered (TICK-1091 optional
    item).
  - `bench_conc` with `filter[state]=new`, at 9,099 and at 10,111 units:
    the usual open-ticket list. `state` is a fixed column, so the filter
    lands in the count and the page.
- **Known, from the code** (`authz.ProbeStatement`, `internal/authz/shape.go`):
  the probe takes no request filter, by design (A2-6 requirement 1). With a
  filter present, it still visits the units of S. The count and the page
  get the filter in their `WHERE` (`records_list.go`, `pl.where`). Whether
  CC still visits every unit with the filter is for the plans to show.
- **Not built: the state + branch filter rows.** A branch filter needs
  ADR-006's `x-nava-filterable` field indexes, which are on that story's
  branches (TICK-739, TICK-743, TICK-1022) but not on `main` or
  `TICK-946/in-my-region`. `records.org_unit_id` is not a list filter
  (`metadata.ColumnOrgUnitID` maps to no property). The only branch filter
  possible here would be a `data` filter, which is not the path the
  question is about.

**Step 0: three clean passes (55.48, 128.25, 175.47 ms p95). No two agree
within 5 ms.** The median is 128.25 ms, used for the information-only
Δ below.

**Known:** on this host the 8-client P3-36 row moves by 120 ms between
passes, and every gate passes on all three: floor ≤ 1.67 ms, no foreign
container. It is not a stable baseline here.

**Inferred:** the load is outside Docker. Windows Defender (`MsMpEng`)
had the most CPU time on the host. This is not profiled. The paired 1-client
base inside each region row (27 to 63 ms p95) is the comparable reference,
and the verdict does not depend on either baseline.

### Scored run (2026-11-22, 07:56 to 08:39 UTC, PR #846 at `c5483ec1`)

- **Host.** The P3-36 reference host, freed by the human (Technical Lead,
  07:47Z). Pre-flight `docker ps` at 07:47:54Z: `buildx_buildkit_nava-ci0`
  (idle) and `multica-*` only. The run started its own database alone, and
  the 10 s container sampler saw no `nava-it-` / `nava-ci-` /
  `nava-aclperf-` container in 246 samples.
- **Method:** as reviewed in TICK-1087 (METHOD: OK at `c5483ec1`).
  `NAVA_PERF_SECONDS=60 NAVA_PERF_ONLY='^region:' sh bench/acl-perf/run.sh`.
  Each row is 1 client, paired, with a floor gate at the start and end of
  every attempt. Region setup took 10 min 59 s.
- **K\* per set** (A2-9, from the refresher's N̂_e, page 51). The shape is
  **predicted** from m and K\*, not read from the probe:

| Set | Type | \|S\| | m | N̂_e | K\* | Predicted shape |
| --- | --- | --- | --- | --- | --- | --- |
| area / district | ticket | 10 / 101 | 220 / 3,379 | 400,000 | 3,613 | C3 |
| region / root | ticket | 1,011 / 10,111 | 37,930 / 380,048 | 400,000 | 3,613 | W0 |
| district hot / thin | ticket | 101 | 22,996 / 600 | 400,000 | 3,613 | W0 / C3 |
| uniform m = 1,001 / 3,000 | ticket | 101 | as named | 400,000 | 3,613 | C3 |
| uniform m = 4,500 / 10,000 | ticket | 101 | as named | 400,000 | 3,613 | W0 |
| `bench_rare` at root | bench_rare | 10,111 | 500 | 500 | 1,000 | A2-5a (rare: W0, no probe) |
| `bench_conc`, regions 0–8 | bench_conc | 9,099 | 0 | 20,000 | 1,000 | C3 |

- **Rows**: handler p95 in ms, scored against 150 ms. "Base" is the paired
  plain agent request from the same client. "Δ vs Step 0" is the worst
  persona's p95 minus 128.25 ms. Both deltas are for information only.

| Set | Agents p95 | Count-only p95 | Agents base p95 / Δ | Count-only base p95 / Δ | Δ vs Step 0 | Verdict |
| --- | --- | --- | --- | --- | --- | --- |
| area (10) | 68.26 | 72.32 | 51.12 / +17.14 | 52.83 / +19.49 | −55.9 | pass |
| district (101) | 85.94 | 86.62 | 52.02 / +33.91 | 52.86 / +33.76 | −41.6 | pass |
| region (1,011) | 67.56 (attempt 2) | 81.90 (attempt 3) | 50.73 / +16.83 | 59.41 / +22.49 | −46.4 | pass |
| root (10,111) | 79.54 | 68.62 | 57.83 / +21.71 | 49.98 / +18.63 | −48.7 | pass |
| district hot | 65.21 | 64.46 | 48.68 / +16.54 | 47.98 / +16.48 | −63.0 | pass |
| district thin | 64.68 | 65.49 | 46.65 / +18.04 | 47.05 / +18.45 | −62.8 | pass |
| uniform m = 1,001 | 66.44 | 67.76 | 44.94 / +21.50 | 47.31 / +20.44 | −60.5 | pass |
| uniform m = 3,000 | 79.92 | 86.83 | 47.61 / +32.31 | 52.57 / +34.27 | −41.4 | pass |
| uniform m = 4,500 | 65.65 | 76.71 | 47.82 / +17.83 | 47.89 / +28.82 | −51.5 | pass |
| uniform m = 10,000 | 64.51 | 63.48 | 46.91 / +17.60 | 40.57 / +22.91 | −63.7 | pass |
| `bench_rare` at root | 44.98 | 40.84 | 29.84 / +15.14 | 27.26 / +13.58 | −83.3 | pass |
| `bench_conc`, regions 0–8 (9,099), run 1 | ~~161.57~~ void (base p95/p50 3.20 > 2.0, TICK-1091) | 123.53 | 87.33 / +74.24 | 44.65 / +78.87 | n/a | void; see rerun |
| **`bench_conc`, regions 0–8 (9,099), rerun** | **70.08** | **82.69** | 22.51 / +47.57 | 20.46 / +62.23 | −45.6 | **pass** |

The 161.57 ms attempt stays in the record, void under TICK-1091's base-tail
gate (Technical Architect, 2026-11-22 08:46Z). It is neither deleted nor
patched. Voided attempts (the floor gate, re-run by the harness): region (agents)
attempt 1, with an end floor of 6.75 ms; region (count-only) attempts 1 and
2, with floors of 3.19 and 3.21 ms. They are not scored. Every row and gate
line is in `acl-perf-region/tick1037-region-run1.md`. The full raw report
(1.4 MB, every plan) is attached to TICK-1037.

**What `bench_conc` shows.** Diagnostic only: the score above stands.

- **Known: the cost is A2-R6's.** All of it is in the region statements.
  - The probe takes 20.4 / 39.2 ms (p50 / p95) and the page 20.8 / 44.0 ms
    for the agents.
  - The region-only caller also pays the CC count: 28.3 / 37.4 ms.
  - Each of these visits all 9,099 units of S for a type with no record
    there.
  - The median cost is +40.9 ms for the agents and +68.3 ms for the
    region-only caller. That is the same order as X3's +93.9 ms on the probe
    harness.
- **Known: the agents attempt was also noisier than the count-only one.**
  - Even `BEGIN` and `commit` ran at an 8 to 9 ms p95, against about 4 ms in
    the count-only row, and the paired base's p95 was 87.33 ms against
    40 to 60 ms elsewhere.
  - The gate passed, so the attempt is scored as it is (A2-11: no other
    basis).
- **Inferred:** without that noise, the agents row would sit near the
  count-only row's 123.53 ms. That is still a small margin at 9,099 units,
  for a cost that grows at about 10 µs per unit of S.
- **Not tested here:** `bench_conc` at the certified 10,111 units (root).

**Routing:** R1 passes, so the R1 trigger on S31 (TICK-946) is withdrawn.
A2-R6 stands as a **cost**:
- +47.6 / +62.2 ms Δp95 at 9,099 units;
- up to +78 ms with a state filter;
- the closest clean row is 49 ms under budget.

It goes to the CTO as a margin risk, not as a measured R1 fail. This is not
a groupsync refusal (A2-7).

### Step 0: baseline passes (agent list, `sort=-updated_at`, no `under` leaf)

Windows from the CTO: 2026-11-22, 02:40 to 04:10 UTC (passes 1 and 2) and
the second one, opened early at 07:47 UTC (passes 3 and 4) (TICK-1037). Each pass is the unchanged P3-36 handler row: a fresh 800k seed,
8 clients, 20 s, behind the transport floor gate and the TICK-1040 container
watch.

```
NAVA_PERF_ONLY='^agent list, sort=-updated_at$' sh bench/acl-perf/run.sh
```

| Pass | Start (UTC) | Floor p50 / p95 | n | p50 | **p95** | Host during the pass | Status |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | 02:41:28 | 1.05 / 1.64 | 3,451 | 44.88 | **55.48** | Only the allowed containers: `buildx_buildkit_nava-ci0` (idle), `multica-*` | **clean** |
| 2 | 02:44:54 | 1.64 / 2.27 | 2,956 / 3,963 | 51.34 / 43.25 | 76.17 / 65.74 | `nava-it-pg-68222908` (02:46), `nava-it-pg-118522456` (02:51), each with `-pgb-pooled` / `-pgb-noprep` sidecars, from another task's `scripts/ci/test-integration.sh` | **void** (CTO terms: a new `nava-*` container during a pass voids it) |
| 3 | 07:47:59 | 1.19 / 2.37 | 1,933 | 77.22 | **128.25** | Only the allowed containers (pre-flight 07:47:54Z) | **clean** |
| 4 | 07:52:35 | 1.67 / 2.57 | 1,921 | 70.32 | **175.47** | Only the allowed containers | **clean** |

- **Pass 2 is not scored**, its second attempt included. The harness gated
  attempt 1 and waited for the containers before attempt 2. The CTO's terms
  void the whole pass, so the 65.74 ms is not patched in.
- Passes 1 and 3 differ by more than 5 ms, so pass 4 ran. All three clean
  passes stand, and none is dropped.
- Code: `TICK-946/in-my-region` at `7e1055ca` (TICK-1036 and TICK-1071 merged).
- Raw: `acl-perf-region/tick1037-baseline-pass1.md` to `-pass4.md` (header,
  plans, container samples). Passes 3 and 4 ran at `c5483ec1`, where the
  P3-36 row is unchanged.

### Region rows through the handler (method, for review before scoring)

A2-11 scores the **handler** p95 with a region policy. Before TICK-1037 no
harness measured that: `TestRecordsACLPerf800k` had no org tree or `under`
policy, `bench/acl-perf/region/main.go` is database-only (and calls the
deleted `authz.ExpandUnder`), and the crossover `sp1x` is the probe harness.
TICK-1037 adds the "region:" rows to the P3-36 handler test
(`internal/server/records_perf_region_integration_test.go`). They run after
every other row, so the Step 0 baseline row is untouched.

- **Timed request.** `GET /api/v1/records/<type>?sort=-updated_at` through
  `server.NewHandler`. `ResolveUnder`, the estimate read, the P3 probe
  (`ChooseListShapes`), the count and the page all run inside it.
- **Data**, on the P3-36 seed, large tenant. The SQL is ported from the
  bench harnesses, so the sets are the crossover cells':
  - the SP-1 tree (10,111 units) in `org_units`, every live path in
    `org_unit_closure`, and `records.org_unit_id` = the requester's primary
    branch (5% NULL);
  - SP-1c's district hot and thin, SP-1e's uniform m = 1,001 / 3,000 /
    10,000 and sp1x's m = 4,500;
  - `bench_rare` (500 records, one per random branch) and `bench_conc`
    (20,000 in district pre 9101). Here they are real entity types made
    through the API, not copied definitions.
  - SP-1e's "district mixed" is not built: it isn't one of TICK-1037's sets.
  - Then `VACUUM FULL`, `ANALYZE`, `pg_prewarm` and `CHECKPOINT`, as in
    region.sql.
- **N̂_e and K\*.** One cycle of the TICK-1071 refresher
  (`estimates.Refresher`), as `nava_worker`. The job lists tenants from
  `tenant_identity_binding`, which the P3-36 seed leaves empty, so every perf
  tenant gets a binding first, as a live tenant has. Each row logs |S|, m,
  N̂_e, K\* and the A2-5 shape.
- **Policy.** The P3-36 document in format 2, plus a last policy `regional`:
  `all[member_of regional, under {of: caller}]`, on `ticket`, `bench_rare`
  and `bench_conc`. Last is TICK-951's worst branch position.
  ReadBranchBound is 6.
- **Personas.** Both are in the regional group. Each row puts them in the
  set's units (`org_unit_members`).
  - **agents:** the 200 P3-36 agents (desk, mine, regional); the desk branch
    fills the page.
  - **count-only:** a principal whose only grant is `regional`. No record
    names it, and nothing is shared with it.
- **Paired, 1 client.** Each scored request alternates with its base: the
  same P3-36 agent and path without the regional group, so `regional` folds
  away (no `under` leaf, no probe). The base p95 is reported beside the row,
  for information only. The TICK-1040 container watch is P3-36's. The floor
  gate is P3-36's 3 ms p50, but measured per region attempt: a 1-client
  `SELECT 1` floor just before and just after each attempt (as the crossover
  cells gated each chunk at its start and end). Either p50 over 3 ms voids
  the attempt, which reruns under the 3-attempt rule. Both values are in the
  region report's Floor column (TICK-1087 item 1). The run-level 8-client
  floor still runs once before every row.
- **Pass:** every row, both personas, p95 ≤ 150 ms. Verdict on the worst
  persona.

**Smoke check, not scored** (2026-11-22, 03:17 to 03:40 UTC; 2 s per row;
container watch off locally; TICK-1084's `nava-it-*` containers were up).
Every row ran and returned 200. The sets match the crossover cells:

| Set | \|S\| | m | N̂_e | K\* | Shape |
| --- | --- | --- | --- | --- | --- |
| area / district / region / root | 10 / 101 / 1,011 / 10,111 | 220 / 3,379 / 37,930 / 380,048 | 400,000 | 3,613 | C3 / C3 / W0 / W0 |
| district hot / thin | 101 | 22,996 / 600 | 400,000 | 3,613 | W0 / C3 |
| uniform m = 1,001 / 3,000 / 4,500 / 10,000 | 101 | as named | 400,000 | 3,613 | C3 / C3 / W0 / W0 |
| `bench_rare` at root | 10,111 | 500 | 500 | 1,000 | A2-5a (rare, no probe) |
| `bench_conc`, regions 0–8 | 9,099 | 0 | 20,000 | 1,000 | C3 |

Its latencies (n ≈ 10 per row, contended host) are not recorded as results.
The scored run is in the CTO's second window: 2026-11-22, 08:00 to 10:00
UTC. It runs Step 0's remaining pass(es) first, on the unchanged P3-36 row,
then:

```
NAVA_PERF_SECONDS=30 NAVA_PERF_ONLY='^region:' sh bench/acl-perf/run.sh
```

That takes about 2 min of seed, 17 min of region setup and 24 rows × ~35 s.
The paired table goes to `bin/acl-perf-800k-raw-region.md`.

## S31 rerun on the real schema (TICK-951 P11-18, 2026-11-21)

**R1: FAIL, confirmed on the real migration, index and expansion.** On S31's
story branch, the region leaf costs **+94.4 ms p95 for a 1,011-unit region**
when set S comes from the runtime's own `authz.ExpandUnder` in the request.
At |S| = 10,000 it costs **+199.9 ms p95**. These are 1-client deltas against
a baseline measured in the same run. Projected onto the 146.2 ms handler p95,
that is about 241 ms and 346 ms. Even the database work alone is over the
150 ms budget: 156.9 ms and 262.4 ms p95. Under ADR-010 R1 this is the
trigger, and it goes on S31 (TICK-946). The fallback decision is still open:
SP-1b (TICK-969) tested the closure table, and the Solution Architect's
option (i), SP-1c, has not run.

What changed from SP-1:

- **Schema.** `records.org_unit_id`, its FK and the partial index
  `records_org_unit (tenant_id, org_unit_id) WHERE org_unit_id IS NOT NULL`
  now come from S31's migrations (TICK-947), not from `region.sql`. The bench
  indexes are dropped. There is no R1-index phase, since SP-1 and SP-1b showed
  the planner does not use that index where it would matter.
- **Leaf.** The region branch is the same text `authz.CompileRead` renders,
  `(r.org_unit_id IS NOT NULL AND r.org_unit_id = ANY($n::uuid[]))`. The
  harness checks this on every expanded request.
- **Expansion.** The new "ExpandUnder + list" rows run `authz.ExpandUnder` for
  `{"under": {"of": [root]}}` inside the request transaction, then the count
  and page with the S it returns. That is the list handler's order of work.
  The "|S| = k" rows bind the first k units, as SP-1 did, so the two runs
  compare.

### 1 client, 10 s per row (scored by delta)

ms per request. Baseline is the 4-branch list with no region leaf, from the
same run: p50 37.5, p95 62.4.

| Row | Units in S | n | p50 | **p95** | Δp50 / **Δp95** | SP-1 Δp95 (plain) |
| --- | --- | --- | --- | --- | --- | --- |
| \|S\| = 10, bound | 10 | 316 | 30.5 | 48.6 | −7.0 / −13.9 | +2.7 |
| \|S\| = 100, bound | 100 | 234 | 38.0 | 75.3 | +0.6 / +12.9 | +0.8 |
| \|S\| = 1,000, bound | 1,000 | 185 | 51.2 | 91.4 | +13.7 / **+29.0** | +7.7 |
| \|S\| = 10,000, bound | 10,000 | 53 | 193.0 | **262.4** | +155.5 / **+199.9** | +157.6 |
| ExpandUnder + list, area 0/0/0 | 10 | 243 | 38.0 | 62.2 | +0.5 / −0.3 | n/a |
| ExpandUnder + list, district 0/0 | 101 | 180 | 53.8 | 84.3 | +16.3 / **+21.8** | n/a |
| ExpandUnder + list, region 0 | 1,011 | 108 | 83.5 | **156.9** | +46.0 / **+94.4** | n/a |
| ExpandUnder + list, root | 10,111: refused | 51 | 179.4 | **304.8** | +141.9 / **+242.3** | n/a |

ExpandUnder alone (BEGIN, set_config, ExpandUnder, COMMIT; floor 13.4 p50,
25.9 p95):

| Subtree | Units | p50 | p95 |
| --- | --- | --- | --- |
| area 0/0/0 | 10 | 12.9 | 24.9 |
| district 0/0 | 101 | 19.8 | 41.3 |
| region 0 | 1,011 | 41.4 | 120.0 |
| root | 10,111: refused | 222.3 | 321.7 |

### 8 clients, 20 s per row (not scored)

The floor was 5.9 ms p50 and 14.3 ms p95, against P3-36's 3 ms gate. The
P3-36 handler run refused to measure (`host busy: transport floor p50 5.29 ms
> 3 ms gate`). The |S| = 100 row is an outlier: 831 ms p95 with n = 451,
while its plan executes in 3.3 ms. That points to a contention spike during
that row, not a plan change.

| Row | n | p50 | p95 |
| --- | --- | --- | --- |
| baseline | 4,095 | 35.6 | 63.6 |
| \|S\| = 10 / 100 / 1,000 / 10,000, bound | 2,303 / 451 / 1,472 / 372 | 61.0 / 312.0 / 98.5 / 365.3 | 132.8 / 831.2 / 196.0 / 1,171.5 |
| ExpandUnder + list, area / district / region / root | 2,790 / 2,363 / 1,333 / 241 | 53.4 / 63.4 / 110.7 / 615.8 | 83.4 / 102.0 / 197.4 / 967.2 |
| ExpandUnder alone, area / district / region / root | 5,809 / 3,785 / 1,432 / 346 | 19.4 / 31.9 / 86.6 / 432.9 | 42.7 / 60.2 / 189.7 / 624.1 |

### What the rerun adds to SP-1 and SP-1b

1. **Plans: no change.** In every bound row (EXPLAIN of agent 1) each of the five branches keeps its own
   index scan under the `Merge Append`. The region branch walks
   `records_list_updated` with a filter, and the page executes in 3 to 4 ms
   at every |S|. As in SP-1, the time goes to planning and binding S, not to
   reading rows. The partial index changes nothing here.
2. **The real expansion is the larger cost below 10,000 units.** At region
   size, ExpandUnder alone is 120 ms p95 against SP-1's 28.9 ms for D7's
   bare walk. The real query also walks each seed's ancestors to drop
   tombstoned branches, and it returns `(caller, root, id)` rows instead of
   a count. (Known: these numbers. Inferred, not profiled: the extra cost is
   the walk up and shipping 1,011 rows to Go.) After subtracting the floor,
   H1 (≤ 5 ms p95) holds only at area size: about +15 ms at district size and
   +94 ms at region size.
3. **A refusal is not cheap (Breaks under load).** A caller whose subtree is
   over `authz.MaxUnderSet` is refused only after the whole walk: 10,111 rows
   reach Go, then `ExpandUnder` counts them. That costs 304.8 ms p95 for a 500
   response. A walk capped at `MaxUnderSet + 1` rows would refuse at once.
   This is routed to the `under` leaf's owner (TICK-950) as a finding. It
   does not change R1.

### Known gaps

- **The host was busier than in SP-1.** Its transport floor was 13.4 ms p50
  in the 1-client pass, against SP-1's 5.8 ms. The `nava` dev stack (13
  containers), another task's integration container (`nava-t1022-it-1108`),
  `buildx_buildkit_nava-ci0` and `multica-*` were up. That is outside P3-36's
  allow-list. They are not this run's containers, so they were not stopped.
  Absolute values are not scored. The verdict uses deltas, and the rows that
  decide it (+94 ms and +200 ms p95) are far above the noise.
  The negative deltas at 10 units are that noise.
- **One pass per row, not paired.** SP-1b's paired method would tighten the
  small deltas. It cannot change the verdict.
- **Database work only.** The handler measurement was refused by its floor
  gate, so the projection adds deltas to P3-36's 146.2 ms.

Raw reports (every plan): `bin/acl-perf-region-real-raw.md` (8 clients) and
`bin/acl-perf-region-real-1c-raw.md` (1 client). Both are attached to
TICK-951, not committed.

## SP-1 verdict (2026-11-15, bench schema)

**R1: FAIL at |S| = 10,000 with both indexes.** The region leaf adds about
136 ms p50 and 158 ms p95 per list request, even with one client. Projected
onto the 146.2 ms handler p95, that is about 300 ms, twice the budget. R1's
fallback index does not help, because the time is not spent scanning rows.

| |S| | Verdict | Why |
| --- | --- | --- |
| 10, 100 | **holds** | The added cost is within noise (≤ 3 ms p95, one client). The region branch reads ≤ 950 index entries. |
| 1,000 | **not settled; marginal** | +7.7 ms p95 with one client, against 3.8 ms of headroom. This host was contended, so the difference cannot be scored. An idle-host re-run decides it. |
| 10,000 | **fails** | +158 ms p95 with one client. Planning `= ANY(<10,000 uuids>)` costs 15–36 ms per statement, and the list runs two statements. Binding the 10,000-element array twice adds more. Execution stays under 3 ms. |

Under R1, this result triggers the closure-table fallback (ADR-010 option D).
S31 waits for a design decision. That decision belongs to the Solution
Architect. The measurement below suggests two cheaper candidates to check by
spike first: see "Implications".

## Results

### 8 clients, 20 s per row (the P3-36 load)

ms per request. A request is the list's database work: `BEGIN`,
`set_config('app.tenant_id')`, count, page, `COMMIT`.

| |S| | Index | n | p50 | **p95** | p99 | Region-branch plan (page) | Region branch: rows read / removed | Page exec / plan (ms, single EXPLAIN) |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| none (baseline, 4 branches) | plain | 1411 | 82.5 | **306.7** | 436.6 | n/a | n/a | 3.7 / 1.6 |
| 10 | plain | 1443 | 96.4 | **219.7** | 369.7 | Index Scan `records_bench_org_unit` + top-N sort | 220 / 10 | 3.3 / 3.4 |
| 100 | plain | 1497 | 95.0 | **193.7** | 276.4 | Index Scan `records_list_updated`, ordered, filter | 949 / 943 | 5.2 / 3.2 |
| 1,000 | plain | 1285 | 112.7 | **228.3** | 301.2 | Index Scan `records_list_updated`, ordered, filter | 329 / 298 | 2.7 / 6.8 |
| 10,000 | plain | 374 | 419.4 | **615.6** | 674.7 | Index Scan `records_list_updated`, ordered, filter | 52 / 2 | 2.9 / **36.0** |
| 10 | plain + R1 | 2397 | 62.8 | **99.4** | 125.2 | Index Scan `records_bench_org_unit_updated` + top-N sort | 220 / 10 | 5.7 / 3.5 |
| 100 | plain + R1 | 2116 | 70.4 | **114.8** | 212.6 | Index Scan `records_list_updated` (R1 not chosen) | 949 / 943 | 6.0 / 4.2 |
| 1,000 | plain + R1 | 1807 | 83.4 | **136.5** | 173.5 | Index Scan `records_list_updated` (R1 not chosen) | 329 / 298 | 3.3 / 16.6 |
| 10,000 | plain + R1 | 402 | 393.8 | **516.1** | 579.3 | Index Scan `records_list_updated` (R1 not chosen) | 52 / 2 | 5.5 / **35.9** |

**Index per branch: yes, in every row.** Each of the five branches has its
own index scan under one `Merge Append`. No row fell back to a sequential
scan or to one sort over the whole tenant. The count statement never runs the
region branch: the desk branch alone already returns its 1,001 rows.

**This table is contended and is not scored.** The host's transport floor
(`BEGIN`, `set_config`, `COMMIT`) was 9.0 ms p50 and 30.0 ms p95 here. The
P3-36 gate allows 3 ms p50. The baseline p95 of 306.7 ms is therefore twice
the 146.2 ms of the scored P3-36 run. The "plain + R1" rows ran later, in a
quieter window, which is why even |S| = 10 looks faster there. Only the
|S| = 10,000 rows stand far above the noise.

### 1 client, 10 s per row (cost per request, no queueing)

| |S| | Index | n | p50 | **p95** | Δ p50 / Δ p95 vs baseline |
| --- | --- | --- | --- | --- | --- |
| none (baseline) | plain | 324 | 29.8 | **47.5** | n/a |
| 10 | plain | 336 | 27.2 | **50.2** | −2.6 / +2.7 |
| 100 | plain | 318 | 29.7 | **48.3** | −0.1 / +0.8 |
| 1,000 | plain | 250 | 38.7 | **55.2** | +8.9 / +7.7 |
| 10,000 | plain | 61 | 166.0 | **205.1** | **+136.2 / +157.6** |
| 10 | plain + R1 | 343 | 28.1 | **42.8** | −1.7 / −4.7 |
| 100 | plain + R1 | 304 | 31.3 | **47.5** | +1.5 / 0.0 |
| 1,000 | plain + R1 | 233 | 41.4 | **64.2** | +11.7 / +16.6 |
| 10,000 | plain + R1 | 60 | 161.4 | **235.1** | **+131.6 / +187.6** |

Transport floor in this pass: 5.8 ms p50, 10.1 ms p95.

### Subtree expansion (D7's recursive query alone)

ms per request: `BEGIN`, `set_config`, the recursive query over `org_units`, `COMMIT`.

| Subtree root | Units | 8 clients p50 / p95 | 1 client p50 / p95 |
| --- | --- | --- | --- |
| area | 10 | 12.0 / 23.3 | 10.9 / 20.4 |
| district | 101 | 16.7 / 37.1 | 16.2 / 31.7 |
| region | 1,011 | 22.2 / 41.6 | 15.9 / 28.9 |
| root | 10,111 | 79.6 / 102.4 | 33.5 / 50.8 |

After subtracting the floor (5.8 / 10.1 ms with one client), the expansion
costs about 28 ms p50 and 41 ms p95 at about 10,000 units. RFC-022 §7
assumed at most 5 ms p95 (hypothesis H1). **H1 fails above about 100 units**,
before any list runs. (Known: these numbers. Inferred: the cost is the
recursive CTE's per-level index lookups. It was not profiled.)

### Where the |S| = 10,000 time goes

Each statement was planned alone with `EXPLAIN (SUMMARY)`, on a minimal
query: one branch, `ORDER BY updated_at DESC, id DESC LIMIT 51`.

| Leaf rendering | Planning time |
| --- | --- |
| `org_unit_id = ANY('<10,000 uuids>'::uuid[])` (D7 as written) | 15.1, 18.4, 19.5, 24.1 ms (4 runs) |
| same, 1,000 uuids | 1.8, 2.0 ms |
| same, 10,000 uuids, column statistics off (`SET STATISTICS 0`) | 17.3 ms |
| `org_unit_id = ANY((SELECT $S)::uuid[])` (initplan, values hidden from the planner) | 0.24 ms |
| `org_unit_id IN (SELECT unnest($S))` | 0.41 ms |

- **Known:**
  - Planning time grows with |S|, roughly linearly (about 10× from 1,000 to 10,000). Inside the full five-branch page and count statements it is 36 ms each.
  - Column statistics do not change it, so the cost is not the MCV selectivity loop.
  - `plan_cache_mode = force_custom_plan` (db-roles) replans every request.
- **Inferred, not profiled:**
  - The rest of the +136 ms p50 is the bind and transfer of the 10,000-element `uuid[]` in each of the two statements, plus executor setup of the array.

## Implications for the design (for the Solution Architect)

1. **D7's 10,000-id cap is above what the list budget allows.** With D7 as
   written, the most |S| that measurably fits is between 100 and 1,000. 1,000
   is marginal against 3.8 ms of headroom.
2. **R1's index `(tenant_id, org_unit_id, updated_at DESC, id DESC)` is not
   the remedy.** The planner chooses it only at |S| = 10, where the plain
   index is already fine. Execution is under 6 ms in every row.
3. **Run a short spike before the closure table.** Two renderings cut
   planning to under 0.5 ms:
   - `ANY((SELECT $S)::uuid[])`
   - `IN (SELECT unnest($S))`

   Both keep "the plan resolves the caller, the row test sees only the row"
   (no second table in the predicate). Both are unmeasured end to end:
   - they still bind 10,000 ids twice;
   - the initplan form hides the values from the planner, which can change
     the plan choice. For example, it may pick the bitmap path at
     |S| = 10,000, which would read about 375k rows.

   A closure-table join avoids binding S entirely, but it still pays for the
   expansion (about 41 ms p95 at about 10,000 units).
4. **Expansion H1 (≤ 5 ms p95) fails.** If S stays in the design, cache the
   subtree per (tenant, org-tree version) or store the closure.

## Setup

- **Code:** harness at `main` `c276a374`.
  - Seed: the unchanged P3-36 harness (`TestRecordsACLPerf800k`), run with `BENCH_KEEP=1 NAVA_PERF_ONLY='^agent list, sort=-updated_at$'`.
  - That run's own handler measurement was refused by its floor gate: `FLOOR … p50=8.18 ms > 3 ms gate; no numbers taken`. This report therefore has no same-day handler p95.
- **Data:** P3-36's shape, 800,000 records. The large tenant has 400,000 records, 5,000 users and 50 groups. No runtime code was changed.
- **Region data:** bench database only, `bench/acl-perf/region/region.sql`. It is not a migration.
  - The large tenant's tree is 1 root → 10 regions → 10 districts each → 10 areas each → 9 branches each, 10,111 units in all. Subtree sizes: area 10, district 101, region 1,011, root 10,111.
  - Each user's primary unit is a branch (leaf), chosen by md5 hash. 5% of users have no unit.
  - `records.org_unit_id` is the requester's primary unit (ADR-010 D8). 19,952 of the 400,000 records (5.0%) are NULL. The requester skew (r3²) makes units uneven: n_distinct is 3,254 over 9,000 leaves.
  - After the `UPDATE`, `VACUUM FULL records` rewrote the table, then `VACUUM (ANALYZE)` and `CHECKPOINT` ran, and every relation was `pg_prewarm`ed again before each index phase. The baseline was measured after this rewrite, on the same table.
- **S_k:** the first k units, in pre-order, of the subtree under one node.
  - |S| = 10: area 0/0/0, the whole subtree, 220 records.
  - |S| = 100: district 0/0, first 100 of its 101 units, 3,243 records.
  - |S| = 1,000: region 0, first 1,000 of its 1,011 units, 37,768 records.
  - |S| = 10,000: root, first 10,000 of its 10,111 units, 375,367 records (94%).
- **SQL:** the count and page statements are the handler's own, as captured in `docs/quality/acl-perf-800k/final-2026-11-09-full.md` ("agent list, sort=-updated_at").
  - The bench adds `pf_regional_view` (`all[is_regional_mgr, in_my_region]`, with `is_regional_mgr` folded to `true`) as a fifth `authz.ReadBranches` branch.
  - That branch is last, so it carries `AND NOT` of the four earlier branches, including `NOT EXISTS (record_shares …)`. That is the worst position.
  - The list runs as `nava_app` in the tenant transaction, with `QueryExecModeExec` and `plan_cache_mode = force_custom_plan`. The 200 P3-36 agents take turns.
- **Indexes:**
  - "plain" is `records (tenant_id, org_unit_id)`, D7's index.
  - "plain + R1" adds `(tenant_id, org_unit_id, updated_at DESC, id DESC)`.
- **Method:** P3-36's. 8 clients, 20 s per row, a warm-up of each request (one pass over the 200 agents), one run per row, nearest-rank percentiles (the same `pct` as `records_perf_integration_test.go:1271`). A second pass used 1 client, 10 s per row.
- **Machine:** the P3-36 reference host. Windows 11, i7-1260P, Docker 29.9.2 on WSL2 (kernel 5.15.167.4), VM with 16 CPUs and 24.5 GiB.
  - `postgres:16.10` with P3-36's settings: `shared_buffers=2GB`, `effective_cache_size=6GB`, `max_wal_size=8GB`, `track_io_timing=on`.
  - **Not idle:** another task's 12-container `nava-s18` stack, plus `buildx_buildkit_nava-ci0` and `multica-*`, were up during the whole run. That is outside P3-36's allow-list.
- **Date:** 2026-11-15, 16:40–17:40 UTC.

## Known gaps

- **The host was contended**, so no row is scored against 150 ms on its
  absolute value. The verdict uses the delta against a baseline measured in
  the same database and on the same host. At |S| = 10,000 that delta (+136 ms
  p50 and +158 ms p95 with one client) is far larger than the noise.
- **Database work only, not through the handler.** The handler does not have
  the leaf yet (S31), so these numbers leave out the handler's three small
  lookups and its Go time. Those are the same with or without the leaf.
- **One S per size, all the 200 agents' worst branch position.**

## Reproduce

```
sh bench/acl-perf/region/run.sh          # about 20 minutes: seed, region.sql, the 8-client pass
SP1_PG=<kept container> SP1_CLIENTS=1 SP1_SECONDS=10 sh bench/acl-perf/region/run.sh   # the 1-client pass
```

S31 rerun on the real schema (TICK-951): the same commands with `SP1_INDEX=real`, for example `SP1_INDEX=real sh bench/acl-perf/region/run.sh`, then `SP1_PG=<kept container> SP1_INDEX=real SP1_CLIENTS=1 SP1_SECONDS=10 sh bench/acl-perf/region/run.sh`. Run them from the story branch, so the seed carries S31's migrations.

It needs Docker and Go. It is not in CI. The raw reports, with every plan,
go to `bin/acl-perf-region-raw.md`. The container is kept. Remove it with
`docker rm -f <name>`.

## Selective data filter after ADR-010-A5 (TICK-1244, 2026-12-07)

`main` at `5eaf6f1e8` (TICK-1303, driver F). One type, `bench_conc`, at 200,000 and 400,000 records; `filter[branch]=ou-9103` matches 215 at both sizes. 1 client, handler p95 in ms. Information only: these rows are not scored by the harness.

Host: InstaBox, 4 vCPU / 8 GB, `postgres:16.10` with `shared_buffers=1536MB`, `effective_cache_size=5GB`, `--shm-size=2g` (lower than `bench/acl-perf/run.sh`, for the box's memory). Not the reference host: do not compare these figures with the rows above.

Command, per size: `NAVA_PERF_REGION_CONC=<size> NAVA_PERF_REGION_BRANCH_CAP=215 NAVA_PERF_ONLY='bench_conc' sh bench/acl-perf/run.sh`.

| Row (agents / count-only persona) | 200k | 400k |
| --- | --- | --- |
| root, branch | 18.3 / 14.4 | 18.2 / 13.4 |
| root, branch, admin list | 6.7 | 6.0 |
| regions 0-8, branch | 28.4 / 25.0 | 24.7 / 21.9 |
| root, branch + state=new | 10.3 / 10.2 | 10.2 / 9.7 |
| regions 0-8, branch + state=new | 25.9 / 24.6 | 20.6 / 19.4 |
| root, state=new | 15.4 / 17.7 | 14.2 / 33.3 |
| regions 0-8, state=new | 40.6 / 23.6 | 31.7 / 24.8 |
| root, unfiltered | 10.2 / 10.0 | 10.9 / 10.9 |
| regions 0-8, unfiltered | 27.4 / 23.1 | 31.8 / 27.6 |

Before A5, the root branch row read 136.0 / 131.3 ms at 200k (same box class, another box).

Plans of the root branch row at both sizes: the region count arm reads `rfv_text_value` (215 rows) and then `records_pkey` (215 probes); no unit loop. The count-only persona's count reads 2,601 buffers and the admin list's 866 to 867, at both sizes. The agents persona's count is not independent of the type size: its group-policy arm (`records_list_group`, unchanged by A5) reads the agent's group records, 12,084 at 200k and 24,118 at 400k (4.2 and 5.6 ms for the whole statement). The probe statement reads about 12,500 records at both sizes (its `$mcap` bound).
