# TICK-1108: does the A1-6 adaptive shape bound the list page with a row ACL?

Sources: ADR-006-A1 A1-6 (spike scope), R-a, risk R-006. The 2.2–3.4 s a50 page comes from `docs/adr/ADR-006/spikes/a2-bounded-probe/a2-11/tick-1022-a2-spikes.md`.

## Verdict

**Option (a), as A1-6 specifies it, does not meet the exit criterion.** At 8 clients, the pre-stated adaptive request is within 150 ms p95 in 8 of 22 cells (`vacuum` state) and 6 of 22 (`none`). Today's SQL passes in 9 of 22 (`vacuum`).

What the adaptive shape does achieve:
- **It fixes the worst cells.** Excluding the diagnostic cell, the worst p95 falls from **1,328 ms** (today, a50 `pk=10`, the TICK-1022 page) to **305 ms**. The worst single-client request falls from 514 ms to 125 ms.
- **It regresses three cells:** a6 `pk=10`, a6 `pk=20` and m2 `pk=10`, by 106–166 ms at p95.

No shape bounds the diagnostic cell, as predicted: 675–737 ms single-client, about 2 s p95.

**Recommendation: accept as residual, and do not build (a) as written.** Details under [Recommendation](#recommendation). The page cost of a value lying outside the caller's ACL grows linearly with the value's side rows, at about 3.5 µs per row. That holds for every shape measured, and by construction it also holds for (b), a promoted column (not measured). So (b) is no fallback for this class.

**Host caveat.** The owner allotted an InstaBox for this run: 4 vCPU AMD EPYC, 8 GiB, Docker 29.8.2, with no other container running (the contention log is empty). The A1-6 reference machine is the i7-1260P with 16 CPUs. Eight clients on 4 cores saturate the CPU, so the 8-client p95 here is about 2–3× the single-client time. TICK-992 saw 2.4–2.8× on the reference machine, so the ratio is similar. Single-client times decide the shape questions below. The 8-client verdicts are this host's. A rerun on the reference machine would move the numbers, but not the per-row cost that sets the bound.

## Results (`vacuum` state: VACUUM ANALYZE, 100% all-visible)

The `none` state (ANALYZE only, 0% all-visible) has the same shape choices, with times 1–2× higher. Both states, every statement's `EXPLAIN (ANALYZE, BUFFERS, SETTINGS)`, and the median of 5 client runs are in `tick-1108-adaptive-shape/raw.md` and `plans.md.gz`.

The single-client column is server time (planning + execution) in ms. "Adaptive" is the rule fixed before the run, using the planner's estimate S est. "True S" is the same rule using the counted side rows: an oracle for the estimate, labelled as such.

| Cell | S est / true | Today 1c page + count | Adaptive pick | Adaptive 1c | Today p95 | Adaptive p95 | True-S p95 |
|---|---|---|---|---|---|---|---|
| open `pk=2` (2%) | 104,348 / 7,074 | 6 + 83 | walk+probe | 110 | 169 | **173** | 144 |
| open `pk=50` (2%, oldest) | 3,896 / 8,000 | 36 + 70 | side+side | 41 | 331 | 128 | 125 |
| open `pk=3` (49%) | 84,428 / 171,707 | 1 + 8 | walk+probe | 9 | 27 | 31 | 32 |
| a6 `pk=2` | 104,348 / 7,074 | 64 + 12 | walk+probe | 64 | 293 | **211** | **177** |
| a6 `pk=50` | 3,896 / 8,000 | 37 + 8 | side+side | 48 | 118 | **170** | **169** |
| a6 `pk=3` | 84,428 / 171,707 | 56 + 12 | walk+probe | 9 | 292 | 38 | 42 |
| a6 `pk=10` (hidden) | 13,005 / 26,359 | 39 + – | side | 92 | 104 | **237** | **590** |
| a50 `pk=2` | 104,348 / 7,074 | 8 + 19 | walk+probe | 104 | 122 | **176** | 140 |
| a50 `pk=50` | 3,896 / 8,000 | 28 + 47 | side+side | 44 | 230 | 136 | 140 |
| a50 `pk=3` | 84,428 / 171,707 | 3 + 35 | walk+probe | 8 | 152 | 36 | 35 |
| **a50 `pk=10`** (TICK-1022 cell) | 13,005 / 26,359 | **514** + – | side | 92 | **1,328** | **244** | **1,537** |
| m2 `pk=2` | 104,348 / 7,074 | 18 + 29 | walk+probe | 112 | 113 | **196** | **170** |
| m2 `pk=50` | 3,896 / 8,000 | 32 + 16 | side+side | 64 | 100 | 144 | **157** |
| m2 `pk=3` | 84,428 / 171,707 | 4 + 21 | walk+probe | 14 | 64 | 36 | 35 |
| m2 `pk=10` | 13,005 / 26,359 | 77 + – | side | 107 | 160 | **266** | **741** |
| m3 `pk=2` | 104,348 / 7,074 | 16 + 41 | walk+probe | 116 | 150 | **201** | **181** |
| m3 `pk=50` | 3,896 / 8,000 | 35 + 19 | side+side | 53 | 166 | **180** | **166** |
| m3 `pk=3` | 84,428 / 171,707 | 4 + 34 | walk+probe | 11 | 117 | 40 | 40 |
| m3 `pk=10` | 13,005 / 26,359 | 117 + – | side | 98 | 229 | **268** | **916** |
| a6 `pk=20` (count 490, below the cap) | 8,032 / 15,578 | 40 + 10 | side+side | 125 | 140 | **305** | **312** |
| a50 `pw=1` (diagnostic) | 99,638 / 199,621 | 741 + – | walk | 737 | 1,827 | **2,032** | **1,985** |

In the adaptive and true-S columns, bold misses 150 ms. "–" means the page is not full, so no count runs (first-page shortcut).

## What the cells show

1. **The side drive costs about 3.5 µs per side row and does not depend on the ACL.** One Index Only Scan on `rfv_num_value` reads the ids: 2.8 ms for 26,359 ids, 18 ms for 199,621. Then one `records_pkey` probe per id, with the ACL as a filter: 92 ms for 26k rows and 675 ms for 200k, whatever the caller sees (`plans.md.gz`, "a50 pk=10 / page side"). The page is bounded by S, the value's side rows, not by the ACL or the order of `updated_at`. That makes it the right shape for the anti-correlated value (`pk=50`: 25–38 ms against 223–829 ms for the walk) and for the hidden value up to a few thousand rows. At 8 clients on this host, p95 ≤ 150 ms needs about ≤ 55 ms single-client, which here is **S ≤ about 15k side rows**.
2. **The walk is bounded only when matches are dense in walk order.** For the broad independent value (`pk=3`) the walk is 1–6 ms. With an ACL, the pre-stated adaptive shape cuts those cells from 64–292 ms p95 to 36–40 ms, the largest gain of the spike. For a value outside the ACL, the walk reads every visible record: 232 ms (a6), 571 ms (a50). For a caller in two groups (`assignment_group_id = ANY(...)`), the walk filters `records_list_updated` over all 400,000 records of the type ("Rows Removed by Filter: 400000"). That is what today's a50 page does too (TICK-1084's scalar `=` covers one group only).
3. **The planner's side-row estimate is 2–15× off, so a chooser cannot rely on it.** `rfv_num` holds every num field of the tenant, so the statistics on `value` mix fields. `pk=2` is estimated at 104k rows because `pw=2` is on 200k other rows; the true count is 7k. Every other value comes out at about half its size. The misfire sends every `pk=2` cell to walk+probe. The probe count then takes 46–104 ms. At 8 clients it times out in up to 987 of 991 requests (total unknown). On the true count, open and a50 `pk=2` pass (140–144 ms).
4. **The count needs its own choice.** For a narrow ACL whose count stays below the cap (a6 `pk=20`, 490 matches), today's count (8 ms) beats the side count (61 ms) and the probe (48 ms). The pre-stated rule ties the count to the page choice, and that costs 165 ms p95 here. For broad values the probe stops at the cap within 6–8 ms. For values of 2% or less the side count is 2.5–6 ms (no ACL, or a50) and 22–33 ms (the 6–18% ACLs).
5. **Nothing bounds a broad value outside a broad ACL** (a50 `pw=1`: 200k side rows, 0 visible, the walk over 200k visible records). The side drive takes 675 ms, the walk 737 ms, today 741 ms. A promoted column (b) indexed on (value, `px_list_at`) still reads every row of the value to find none visible, so the same linear cost applies. Only an index that leads with the ACL column would avoid it, and the ACL is per tenant, composed and branched.

## Recommendation

| Option | Evidence | Call |
|---|---|---|
| (a) as A1-6 specifies it | 14/22 cells over 150 ms p95 (`vacuum`). It rests on a planner estimate that is 2–15× off on shared side tables | **Do not build as written** |
| (b) promoted column per field | Not measured. Ordering within the value fixes the anti-correlated and broad cases by construction. The hidden-value page still reads every row of the value (point 5) | **Not a fallback for this class** |
| **Accept as residual** | Outside the ACL, the page grows at about 3.5 µs per side row in every shape. That is under 150 ms p95 only to about 15k rows here | **Recommended**. R-a gains a third band, below |

Proposed residual text for the triad (ADR-006 R-a, a data-filter list with a narrowing row ACL): *"A value whose side rows mostly lie outside the caller's ACL costs about 3.5 µs per side row on the page (TICK-1108, a 4 vCPU host). Under 150 ms p95 up to about 15k side rows, about 250 ms at 26k, about 2 s at 200k. No shape bounds it, (b) included. Performance only, no isolation effect."*

If the triad still wants the 1.3 s TICK-1022 page under the 350 ms band (244 ms p95 here), the measured candidate is narrower than A1-6 (a):
- **Page:** side when S, counted exactly, is ≤ about 30k. Otherwise walk.
- **Count:** today's statement when the ACL is narrow. Probe when the walk filled the page. Side otherwise.
- **Estimate:** S needs a correct estimate. The planner's is unusable (point 3). A multi-column MCV statistic on `(field_id, value)` per side table would supply one: 4 statistics objects, with no per-tenant DDL. That is not measured and would be its own spike.

That candidate changes D7's single `EXISTS`, so it is a Solution Architect amendment, not a data-layer change.

## Access pattern

`GET /api/v1/records/{type}?filter[f]=v`: first page (50 rows plus 1), `updated_at DESC`, one tenant, one type with 400k records. One data filter on an indexed field (D7: one `EXISTS` on the typed side table). The capped count (1,001) runs only when the page is full, under `store.CountBudget` (140 ms). Tenant scoping comes from RLS on `records` and `rfv_*` plus the compiled row ACL. The spike changes neither.

```mermaid
erDiagram
    records ||--o{ rfv_num : "side rows (tenant_id, record_id, field_id)"
    record_index_fields ||--o{ rfv_num : "field_id"
    groups ||--o{ records : "assignment_group_id (row ACL)"
    records {
        uuid tenant_id PK
        uuid id PK
        uuid entity_definition_id
        uuid assignment_group_id
        timestamptz updated_at
    }
    rfv_num {
        uuid tenant_id PK
        uuid record_id PK
        uuid field_id PK
        int ord PK
        float8 value
    }
```

The side drive reads `rfv_num_value` for the value's ids, then probes `records_pkey`. The walk reads `records_list_updated` (or a branch's index) and probes the side table's primary key per record.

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

**As run (2026-12-06):** on the InstaBox, with `BENCH_PGDATA=/data/home/t1108-pgdata PG_MAX_WAL_SIZE=2GB` (the box has a 20 GiB disk; neither setting changes a read plan), at commit `50a29c73`. The seed took 40 s and the whole run 48 min. Host notes are in `tick-1108-adaptive-shape/host.txt` and container contention in `contention.txt` (none). Two harness bugs were fixed before the measured run, both caught by its own checks: driverless count entries were rejected, and the side shape's OR of branches lacked parentheses, which the page-id equivalence check caught.

`sh scratch/tick-1108-adaptive-shape/run.sh` (Docker, Go). This starts a throwaway `postgres` at the `docs/pins.md` tag with P3-01's memory settings and records the host and container contention. Expect about 60–75 min: about 20 min of seed, then 22 cells × 2 states × (6 statements × 6 runs + 2 arms × 20 s).
