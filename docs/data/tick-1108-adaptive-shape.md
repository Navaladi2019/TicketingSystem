# TICK-1108: does the A1-6 adaptive shape bound the list page with a row ACL?

**Status: harness ready, not run.** The run waits for a CPU slot from the owner. This page states the shapes, the chooser and the pass rule **before** any number exists. The results, plans and host notes will be added to this page after the run.

Sources: ADR-006-A1 A1-6 (spike scope), R-a, risk R-006. The 2.2–3.4 s a50 page comes from `docs/adr/ADR-006/spikes/a2-bounded-probe/a2-11/tick-1022-a2-spikes.md`.

## Access pattern

`GET /api/v1/records/{type}?filter[f]=v`: first page (50 rows plus 1), `updated_at DESC`, one tenant, one type with 400k records. One data filter on an indexed field (D7: one `EXISTS` on the typed side table). The capped count (1,001) runs only when the page is full, under `store.CountBudget` (140 ms). Tenant scoping comes from RLS on `records` and `rfv_*` plus the compiled row ACL. The spike changes neither.

## Shapes

The harness takes the real handler's `ListQuery` and filter term (test seam `WithListQuery`) and changes **only the data-filter term**. It renders every statement with the store's own `PageStatement` and `CountStatement`. The ACL predicate, its arguments, the branch split and RLS are therefore the production ones.

| Shape | Data-filter term | Plan it forces |
|---|---|---|
| today | `EXISTS (SELECT 1 FROM rfv_x v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND <cmp>)` | the planner's choice (D7) |
| walk / probe | `(SELECT true FROM rfv_x v WHERE … AND v.record_id = r.id AND <cmp> LIMIT 1) IS NOT NULL` | a SubPlan per record. PostgreSQL never pulls a scalar sublink up into a join, so the walk of `records_list_*` probes `rfv_x_pkey` once per visible record. No `enable_*`, no hint |
| side | `r.id = ANY(ARRAY(SELECT v.record_id FROM rfv_x v WHERE v.tenant_id = $1 AND <cmp>))`, one unbranched statement with the ACL as the OR of its exclusive branches | the InitPlan reads the value's side rows once, then `records_pkey`, then a top-N sort |

D7's semantics are kept. A record matches when one side row of the field meets every comparison, read under the side table's RLS. No new function is called, so CI-2 (leakproof) is untouched. The harness fails if any shape returns other page ids, or another capped count, than today's.

## Chooser (fixed before the run)

1. Estimate S, the value's side rows, from the planner: `EXPLAIN (FORMAT JSON)` of the side-table read, about 1 planning call.
2. If S ≤ T = 20,000 (5% of the type), use the **side** page and the **side** count. The cost is bounded by S lookups.
3. Otherwise, use the **walk** page and the **probe** count. The value is broad, so matches should be dense in the walk.

The harness also reports every shape's time per cell, and the oracle (the best shape per cell). A different T can then be read from the data. Any T chosen after the run is labelled as such.

## Fixtures

800k seed (P7-07), 400k-record type. Groups are independent of `updated_at`: g6 6%, g50 50%, g6b 6%, g6c 6%, rest 32%.

| Caller | Sees |
|---|---|
| open (tenant admin) | everything (no narrowing ACL) |
| a6 | g6 (6%) |
| a50 | g50 (50%) |
| m2 | g6 + g6b (2 groups, 12%) |
| m3 | g6 + g6b + g6c (3 groups, 18%) |

| Filter | Side rows | Purpose |
|---|---|---|
| `pk=2` | about 2%, independent | band (i) |
| `pk=50` | the 8,000 oldest records (2%) | anti-correlated with `updated_at` (A1-6 (3)) |
| `pk=3` | about 49%, independent | band (ii) |
| `pk=10` | about 26k, only in the rest group | value on records no agent sees: the TICK-1022 a50 page cell, at its size. S is above T, so the chooser walks. The side column shows what the other choice costs |
| `a6 pk=20` | about 15.5k: about 500 of g6, the rest invisible | narrow ACL whose count stays below the cap |
| `a50 pw=1` | about 200k, every record outside g50 | diagnostic worst case: a broad value wholly outside the ACL |

22 cells. Visibility-map states: `none` (ANALYZE only, 0% all-visible) and `vacuum`.

## Pass rule (A1-6 exit criterion)

Every cell's adaptive request ≤ 150 ms p95 at 8 clients on the reference machine, fully idle. A cell that misses is reported with the size of the miss. A cell that passes by 10% or less is provisional (A1-8).

**Prediction, stated before the run.** `a50 pw=1` should miss under every shape. The walk reads all of a50's 200k records, and the side drive reads 200k side rows. Whether (b), a promoted column, would bound that cell depends on the ACL's shape, not only on the filter. The recommendation will treat it separately from the A1-6 fixtures.

## Run

`sh scratch/tick-1108-adaptive-shape/run.sh` (Docker, Go). This starts a throwaway `postgres` at the `docs/pins.md` tag with P3-01's memory settings and records the host and container contention. Expect about 60–75 min: about 20 min of seed, then 22 cells × 2 states × (6 statements × 6 runs + 2 arms × 20 s).
