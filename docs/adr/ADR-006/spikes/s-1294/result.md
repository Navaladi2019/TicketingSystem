# S-1294 result: band (i) plans do not flip; H1 and H2 rejected (RFC-027 §6, row 3)

**Decision-rule row hit: row 3.** Plans and timings are stable, and all ≤ 350 ms, so H1 and H2 are rejected. This goes back to TICK-1294 with A's data. Separately, B's prototype misses its exit bar (details below).

## Setup

- **Stack:** the S21 kit's fresh stack (`run-kit.sh`, PASS), 400,000 incidents in tenant A, priority and due_at backfilled. Build `924f2c78` store code; the harness commits only touch `docs/adr/ADR-006/spikes/s-1294/` (the replayer is `replay/`, built by `run.sh` from a copy inside the root module). `nava-worker` was stopped.
- **Host:** PostgreSQL 16.10 in the Docker VM: 16 CPUs, 26 GB, WSL2. `shared_buffers=128MB`, `work_mem=4MB`, `fsync=off` (the kit's compose).
- **Idle host:** `nava-s24` was stopped (see `out/slot.txt`). A and B ran 13:50–14:12Z. `out/contention.txt` lists every running container every 10 s in that window, and none is `nava-it-*`. That no `go test` or lint process ran on the Windows host during A and B is my statement as operator: I checked the process list before the run started (13:50Z), and no artifact records it for the window.
- **How it was measured:** statement level. The SQL nava-core ran was captured from the statement log and replayed as `nava_app` over the Unix socket, in `QueryExecModeExec`.
- **Loops:** 8 clients, unpaced, 20 s per cell after a 2 s warm-up. Each request runs the page, then the count under `SAVEPOINT; SET LOCAL statement_timeout='170'; max_parallel_workers_per_gather=0`.

The loops are unpaced, which is heavier than the kit's 40 req/s Bruno cells. Compare their numbers with each other, not with the kit's client p95.

## A. Ten `ANALYZE records, rfv_num` resamples (today's statements)

| | 10 cycles |
|---|---|
| `value = 1` planner estimate vs actual | 3,680–4,400 vs 3,955 |
| admin page plan | **the same in all 10**: driven (`rfv_num_value` → HashAggregate → `records_pkey` → top-51 sort). EXPLAIN 25.6–46.4 ms |
| admin count plan | **the same in all 10**: Hash Semi Join over a seq scan of `records`, which reads about **101,380 records** to reach the 1,001 cap. EXPLAIN 30.8–41.1 ms |
| admin loop: page p95 / count p95 / request p50 / request p95 | 58.3–68.0 / 63.8–76.8 / 95.9–102.0 / **121.2–145.2** ms, 57014 0% |
| Alice page / count plan | the same in all 10: page walks `records_list_group`; count is a hash join over `records_list_group`. 17.9–30.8 / 13.3–18.9 ms |
| Alice loop: request p50 / request p95 | 66.3–77.5 / **86.7–123.4** ms, 57014 0% |

- **H1** (the plan flips between resamples) does not hold. The estimate moves by ±10%, and neither plan changes.
- **H2** (the page phase varies) does not hold either. The admin page p95 stays between 58 and 68 ms.

The walked-cost plan H1 describes (about 100k records read for the count) is real, but it runs on every stack. It is not a flip. Its cost depends on the physical order of `records`, which the kit's deterministic seed makes identical on every stack.

## B. P1–P3 prototype vs today (3 more resamples, k = 8,001)

Request p95 is the range over the 3 cycles. With P1–P3 it includes the probe.

| cell | today: page p95 / count p95 / request p95, 57014 | P1–P3: page p95 / count p95 / request p95, 57014 |
|---|---|---|
| admin p=1 | 62–91 / 68–98 / 130–192, 0% | 137–156 / 32–35 / **169–193**, 0% |
| Alice p=1 (narrow ACL, 203 rows, under the cap) | 53–61 / 41–47 / 95–108, 0% | 90–94 / 87–91 / **182–194**, 0% |
| admin F1 (anti-correlated with `updated_at`) | 65–77 / **171** / 230–241, **27.7–30.1%** | 155–176 / 34–36 / **192–216**, 0% |
| Alice F1 (anti-correlated, under the cap) | 55–62 / 43–50 / 100–113, 0% | 84–91 / 80–87 / **169–184**, 0% |
| S21-19 admin p=3 (band ii) | 5.5–5.7 / 7.5–7.7 / 15.4–15.9, 0% | 5.5–6.3 / 7.5–8.4 / 22.7–25.4, 0% (probe ≥ k, so today's shape runs) |
| S21-19 Alice p=3 (≥ 40% with ACL) | 9.9–10.1 / 25.3–25.7 / 37.3–38.2, 0% | 9.6–10.4 / 23.8–25.5 / 42.0–45.7, 0% (probe ≥ k) |

**B's exit criterion:**
- **Band (i) ≤ 150 ms p95 in every fixture: FAIL.** P1–P3 runs 169–216 ms.
- **S21-19 no worse: PASS** for page and count. The request costs 5–8 ms more, which is the probe.
- **0% `unknown` in band (i): PASS.**

**What B shows:**
1. **The anti-correlated fixture breaks today's count.** F1's matches sit physically last, so the seq-scan count reaches the 170 ms budget on 28–30% of admin requests. P2's driven count fixes this: count p95 34–36 ms, 0% `unknown`.
2. **P2 is worse when a narrow ACL already has an index.** Alice's count goes from 41–50 to 80–91 ms p95: about 4,000 primary-key lookups with the ACL applied after, instead of today's walk of `records_list_group`.
3. **P3, as prototyped, roughly doubles the page.** Today's page already drives from `rfv_num_value`. P3 adds a `MATERIALIZED` copy of about 4,000 full rows before the top-51 sort. A plain derived table was worse still: the planner rescanned it once per outer row, 3,955 × 3,955, which took 13 s in the smoke run.

## What this leaves for TICK-1294

- **Not reproduced:** run 10's admin `priority=1` reading (client p50 243 ms, p95 406 ms). At statement level, under heavier load than the kit applies, the whole database request is p50 96–102 ms and p95 121–145 ms, on every resample.
- **Ruled out:**
  - the plan choice (10 resamples);
  - `rfv_num` visibility: run 10 had 99.7% of pages all-visible, against 91% for run 9 (`visibility.txt` in `e2-red-5` and `e2-green-2`).
- **Where the missing time is:** outside the SQL plan, in the path between nava-core, PgBouncer and PostgreSQL, or in state that is specific to that stack. That matches the RFC's H3.
- **A design point in its own right:** today's admin count reads up to about 101k records in physical order. An anti-correlated value already pushes it past the budget. Only P2 is worth building, for terms with no narrowing ACL index, and only if TICK-1294 wants that robustness. P3 is not worth building in this form. That call belongs to the Solution Architect.

## Files

`out/raw.md` holds every plan and table. `out/summary.tsv` has one line per measurement. Its `shape` column is a heuristic from the replayer: `hash` means the outermost join is a hash join, whatever relation drives it; otherwise it names the first relation on the outer side (`rfv_num` gives `driven`, `records` gives `walked`; `other` covers neither, for example a CTE scan). It names the outermost join, not the driving relation, so read the plans in `raw.md` for that. Admin's count, tagged `hash`, is a Hash Semi Join whose probe side is a seq scan of `records`. `out/cells.json` is the captured SQL. `out/host.txt`, `out/contention.txt` and `out/slot.txt` record the host and the slot (what was stopped and restored).
