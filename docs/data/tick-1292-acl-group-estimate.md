# TICK-1292: the group ACL leaf is estimated 20× low, and that picks Alice's AND-page plan

Sources: TICK-1291 (Alice's page plan on `924f2c78`, S21 seed), TICK-1108 (list-page shapes, merged as `f76facac`), ADR-010 D5 (two-valued ACL leaves).

## Verdict

**The planner chooses the group walk because it estimates the group at 1,000 rows instead of 20,137.** The ACL renders a group grant as `(r.assignment_group_id IS NOT NULL AND r.assignment_group_id = $n)`. Per-column statistics multiply the two conjuncts as if they were independent. On the S21 seed, 95% of incidents have no group, so the non-NULL fraction (0.05) is counted twice: 400,000 × 0.05 × 0.05 = **1,000**. With 1,000 rows, a hash semi-join over the whole group looks cheaper than driving from the 556 `due_at` side rows.

**Fix (data layer only, no change to the SQL text):** one MCV statistic on `records (tenant_id, entity_definition_id, assignment_group_id)`. An MCV list evaluates every clause on its columns against each list item together, so the redundant `IS NOT NULL` is no longer counted twice. Migration `20261206140000_records_acl_group_mcv.sql`, test `TestTICK1292GroupACLEstimateAndPage`.

The page shape is unchanged (D7's single `EXISTS`, the ACL branches, RLS), and so is the ACL predicate. This is not the side-drive shape that TICK-1108 measured and that TICK-1296 routes to the Solution Architect. The planner picks the side-first plan by itself once its estimate is right.

## Evidence

### 1. The 1,000 is the double count (TICK-1291 plan, `924f2c78`, 400k, PostgreSQL 16.10, Docker 16 CPUs / 26 GB)

```
Index Scan using records_list_group on records r  (rows=1000) (actual rows=20137)
  Index Cond: (tenant_id = …) AND (entity_definition_id = …) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = …)
  Buffers: shared hit=12090                       -- about 18 of the page's 20 ms
Hash  (actual rows=556)
  Index Only Scan using rfv_ts_value on rfv_ts v  (rows=558) (actual rows=556)  Buffers: shared hit=10
Execution Time: 21.002 ms, Buffers: shared hit=12306
```

Seed: tenant `a1` holds 400,000 incidents, 20,137 of them in Alice's group (`service_desk`), and the rest with no group.

### 2. Repro at 1/10 scale (`scratch/tick-1292-acl-estimate/repro.sql`, postgres:16.10, Windows 11 laptop under Docker Desktop)

40,000 records, 5% in one group, the rest NULL. One `due_at` row per record, 0.14% before the cutoff. Only estimates, plan choice and buffers are compared. Times at this size mean nothing and are not reported.

| | Group scan estimate (true 1,977) | AND-page plan | Page buffers |
|---|---|---|---|
| Without the statistic | 96 | Hash Join: `records_list_group` (1,977 rows) ⋈ `rfv_ts_value` (42) | 1,127 |
| Same predicate minus `IS NOT NULL` (reference) | 1,964 | – | – |
| **With `records_acl_group_mcv`** | **1,993** | Nested Loop: `rfv_ts_value` (42) → `records_pkey` | **172** |

The repro shows the estimate fix and that the plan flips. The integration test asserts both at the same proportions, against the real migrations, as `nava_app` under RLS.

### 3. Expected at full scale (to be measured, see Open)

At 400k the side-first plan reads 556 `rfv_ts` ids and probes `records_pkey` 556 times. That is about 2k buffers against 12,206, which TICK-1108 puts at about 3.5 µs per side row, so about 2–3 ms against 20 ms. **Not measured yet.**

## Cost

| | |
|---|---|
| Write amplification | None. A statistic is built by `ANALYZE`, not maintained per write |
| Storage | One `pg_statistic_ext_data` row: up to 100 MCV items (default target) of 3 uuids plus frequencies, a few KB |
| `ANALYZE records` | One more statistic built from the same 30,000-row sample. The extra cost is small next to the existing per-column work (not measured) |
| Migration | `CREATE STATISTICS` takes SHARE UPDATE EXCLUSIVE: it blocks neither reads nor writes. Then a column-list `ANALYZE` (one sample) fills it now instead of waiting for autoanalyze |

## Limits

- **The MCV list holds the 100 most common `(tenant, type, group)` triples.** Triples outside it fall back to the per-column product, with the double count. The error then scales with the null fraction: 20× at 95% NULL (the S21 seed), about 1.1× at 10%. Production queues assign most tickets, so the large miss is mostly a property of the seed. The large groups, where the walk costs most, are the ones the list holds. Raising the target is the knob if a large tenant falls out of the list; it is not needed for the measured case.
- **Only the group column is covered.** `requester_id`, `assignee_id` and `org_unit_id` leaves have the same `IS NOT NULL AND` form. Their branches were 3 buffers each in the measured plan, so no statistic is added for them (fewest objects that meet the requirement).
- **Isolation:** the statistic holds values from every tenant, like the per-column statistics and the `rfv_*` MCVs (`20261127110000_field_index_tables.sql`). On PostgreSQL 16.10, `pg_stats_ext` shows a statistic's values only to roles with USAGE on the table owner, and only where row security is not active for the reader (checked with `pg_get_viewdef('pg_stats_ext')`). `nava_app` and the other runtime roles are not owners and cannot read it. The ACL predicate and RLS are unchanged.

## Access pattern

`GET /api/v1/records/incident?filter[priority][gte]=2&filter[due_at][lt]=…` as Alice (agent, row ACL = her group OR requester branches), first page (50 + 1), `updated_at DESC`, one tenant, one type. Two data filters, each a D7 `EXISTS` on its typed side table. No count runs: 25 rows fit the first page.

```mermaid
erDiagram
    records ||--o{ rfv_ts : "due_at side rows"
    records ||--o{ rfv_num : "priority side rows"
    groups ||--o{ records : "assignment_group_id (row ACL leaf)"
    records {
        uuid tenant_id PK
        uuid id PK
        uuid entity_definition_id
        uuid assignment_group_id "NULL on 95% of the S21 seed"
        timestamptz updated_at
    }
    rfv_ts {
        uuid tenant_id PK
        uuid record_id PK
        uuid field_id PK
        smallint ord PK
        timestamptz value
    }
    rfv_num {
        uuid tenant_id PK
        uuid record_id PK
        uuid field_id PK
        smallint ord PK
        float8 value
    }
```

`records_acl_group_mcv` covers `records (tenant_id, entity_definition_id, assignment_group_id)`.

## Open

- **Full-scale before/after (needs a CPU slot):** the S21 400k seed on this branch, the Alice and admin AND-cell `EXPLAIN (ANALYZE, BUFFERS)` and the kit's cell loop (8 clients, 40 req/s, 15 s), with and without the statistic (`DROP STATISTICS` / `ANALYZE` between arms, same stack).
