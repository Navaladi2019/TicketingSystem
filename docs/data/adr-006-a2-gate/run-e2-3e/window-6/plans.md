# TICK-1048 / TICK-1083 / TICK-1098 plans (EXPLAIN (ANALYZE, BUFFERS, SETTINGS) as nava_app)

### (3e) band (ii) kp = 3, agent-1 (reported only), arm A (shipped: CountBudget 170ms, workers off in the savepoint Exec)

Replayed on one connection, in `tenancy.InTenantTx` for the large tenant:

```sql
SAVEPOINT list_count; SET LOCAL statement_timeout = '170'; SET LOCAL max_parallel_workers_per_gather = 0;
-- harness addition, so that ANALYZE can finish (not a planner setting):
SET LOCAL statement_timeout = 0;
EXPLAIN (ANALYZE, BUFFERS, SETTINGS)
SELECT count(*) FROM (SELECT 1 FROM ((SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND (((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND (((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND (((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND ((EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $6::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($7::uuid[]))))) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid))) LIMIT 1001)) u LIMIT 1001) c
```

Gather: false; workers launched: false

```
Aggregate  (cost=13140.48..13140.49 rows=1 width=8) (actual time=23.474..23.487 rows=1 loops=1)
  Buffers: shared hit=7668
  ->  Limit  (cost=0.98..13127.97 rows=1001 width=4) (actual time=0.158..23.097 rows=1001 loops=1)
        Buffers: shared hit=7668
        ->  Result  (cost=0.98..13573.84 rows=1035 width=4) (actual time=0.153..22.822 rows=1001 loops=1)
              Buffers: shared hit=7668
              ->  Append  (cost=0.98..13563.49 rows=1035 width=0) (actual time=0.152..22.480 rows=1001 loops=1)
                    Buffers: shared hit=7668
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.98..12513.58 rows=1001 width=0) (actual time=0.150..22.120 rows=1001 loops=1)
                          Buffers: shared hit=7668
                          ->  Limit  (cost=0.98..12503.57 rows=1001 width=4) (actual time=0.148..21.782 rows=1001 loops=1)
                                Buffers: shared hit=7668
                                ->  Result  (cost=0.98..18823.56 rows=1507 width=4) (actual time=0.147..21.526 rows=1001 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid)
                                      Buffers: shared hit=7668
                                      ->  Nested Loop Semi Join  (cost=0.98..18823.56 rows=1507 width=0) (actual time=0.121..21.190 rows=1001 loops=1)
                                            Buffers: shared hit=7668
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.55..559.59 rows=6295 width=32) (actual time=0.086..1.689 rows=2164 loops=1)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (entity_definition_id = '01a241dd-0f7d-74a4-acfd-25725277ac4d'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=1175
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..2.89 rows=1 width=32) (actual time=0.008..0.008 rows=0 loops=2164)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (field_id = '20967a78-dd11-48d1-83f4-636dc172add5'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=6493
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..901.12 rows=30 width=0) (never executed)
                          ->  Limit  (cost=0.86..900.82 rows=30 width=4) (never executed)
                                ->  Result  (cost=0.86..900.82 rows=30 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..900.82 rows=30 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..352.07 rows=124 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (entity_definition_id = '01a241dd-0f7d-74a4-acfd-25725277ac4d'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.42 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (field_id = '20967a78-dd11-48d1-83f4-636dc172add5'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..98.57 rows=3 width=0) (never executed)
                          ->  Limit  (cost=0.86..98.54 rows=3 width=4) (never executed)
                                ->  Result  (cost=0.86..98.54 rows=3 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..98.54 rows=3 width=0) (never executed)
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.42..40.58 rows=13 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (entity_definition_id = '01a241dd-0f7d-74a4-acfd-25725277ac4d'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (field_id = '20967a78-dd11-48d1-83f4-636dc172add5'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 4"  (cost=36.84..45.04 rows=1 width=0) (never executed)
                          ->  Limit  (cost=36.84..45.03 rows=1 width=4) (never executed)
                                ->  Result  (cost=36.84..45.03 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid)
                                      ->  Nested Loop Semi Join  (cost=36.84..45.03 rows=1 width=0) (never executed)
                                            ->  Nested Loop  (cost=36.41..44.45 rows=1 width=48) (never executed)
                                                  ->  HashAggregate  (cost=35.98..35.99 rows=1 width=32) (never executed)
                                                        Group Key: acl_share.tenant_id, acl_share.record_id
                                                        ->  Bitmap Heap Scan on record_shares acl_share  (cost=21.48..35.98 rows=1 width=32) (never executed)
                                                              Recheck Cond: (((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              ->  BitmapOr  (cost=21.48..21.48 rows=4 width=0) (never executed)
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..17.18 rows=3 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=32) (never executed)
                                                        Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (id = acl_share.record_id))
                                                        Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a241dd-0f7d-74a4-acfd-25725277ac4d'::uuid) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_3  (cost=0.42..0.56 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (field_id = '20967a78-dd11-48d1-83f4-636dc172add5'::uuid) AND (value = '3'::double precision) AND (record_id = r_3.id))
                                                  Heap Fetches: 0
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=4
Planning Time: 5.576 ms
Execution Time: 24.134 ms
```

### (3e) band (ii) kp = 3, agent-1 (reported only), arm B (WithCountArm(140 ms, true): server settings)

Replayed on one connection, in `tenancy.InTenantTx` for the large tenant:

```sql
SAVEPOINT list_count; SET LOCAL statement_timeout = '140';
-- harness addition, so that ANALYZE can finish (not a planner setting):
SET LOCAL statement_timeout = 0;
EXPLAIN (ANALYZE, BUFFERS, SETTINGS)
SELECT count(*) FROM (SELECT 1 FROM ((SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND (((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND (((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND (((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND ((EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $6::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($7::uuid[]))))) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid))) LIMIT 1001)) u LIMIT 1001) c
```

Gather: false; workers launched: false

```
Aggregate  (cost=13140.48..13140.49 rows=1 width=8) (actual time=23.475..23.487 rows=1 loops=1)
  Buffers: shared hit=7668
  ->  Limit  (cost=0.98..13127.97 rows=1001 width=4) (actual time=0.100..23.160 rows=1001 loops=1)
        Buffers: shared hit=7668
        ->  Result  (cost=0.98..13573.84 rows=1035 width=4) (actual time=0.098..22.886 rows=1001 loops=1)
              Buffers: shared hit=7668
              ->  Append  (cost=0.98..13563.49 rows=1035 width=0) (actual time=0.097..22.526 rows=1001 loops=1)
                    Buffers: shared hit=7668
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.98..12513.58 rows=1001 width=0) (actual time=0.096..22.215 rows=1001 loops=1)
                          Buffers: shared hit=7668
                          ->  Limit  (cost=0.98..12503.57 rows=1001 width=4) (actual time=0.094..21.807 rows=1001 loops=1)
                                Buffers: shared hit=7668
                                ->  Result  (cost=0.98..18823.56 rows=1507 width=4) (actual time=0.093..21.506 rows=1001 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid)
                                      Buffers: shared hit=7668
                                      ->  Nested Loop Semi Join  (cost=0.98..18823.56 rows=1507 width=0) (actual time=0.076..21.032 rows=1001 loops=1)
                                            Buffers: shared hit=7668
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.55..559.59 rows=6295 width=32) (actual time=0.050..1.799 rows=2164 loops=1)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (entity_definition_id = '01a241dd-0f7d-74a4-acfd-25725277ac4d'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=1175
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..2.89 rows=1 width=32) (actual time=0.008..0.008 rows=0 loops=2164)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (field_id = '20967a78-dd11-48d1-83f4-636dc172add5'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=6493
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..901.12 rows=30 width=0) (never executed)
                          ->  Limit  (cost=0.86..900.82 rows=30 width=4) (never executed)
                                ->  Result  (cost=0.86..900.82 rows=30 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..900.82 rows=30 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..352.07 rows=124 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (entity_definition_id = '01a241dd-0f7d-74a4-acfd-25725277ac4d'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.42 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (field_id = '20967a78-dd11-48d1-83f4-636dc172add5'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..98.57 rows=3 width=0) (never executed)
                          ->  Limit  (cost=0.86..98.54 rows=3 width=4) (never executed)
                                ->  Result  (cost=0.86..98.54 rows=3 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..98.54 rows=3 width=0) (never executed)
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.42..40.58 rows=13 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (entity_definition_id = '01a241dd-0f7d-74a4-acfd-25725277ac4d'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (field_id = '20967a78-dd11-48d1-83f4-636dc172add5'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 4"  (cost=36.84..45.04 rows=1 width=0) (never executed)
                          ->  Limit  (cost=36.84..45.03 rows=1 width=4) (never executed)
                                ->  Result  (cost=36.84..45.03 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid)
                                      ->  Nested Loop Semi Join  (cost=36.84..45.03 rows=1 width=0) (never executed)
                                            ->  Nested Loop  (cost=36.41..44.45 rows=1 width=48) (never executed)
                                                  ->  HashAggregate  (cost=35.98..35.99 rows=1 width=32) (never executed)
                                                        Group Key: acl_share.tenant_id, acl_share.record_id
                                                        ->  Bitmap Heap Scan on record_shares acl_share  (cost=21.48..35.98 rows=1 width=32) (never executed)
                                                              Recheck Cond: (((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              ->  BitmapOr  (cost=21.48..21.48 rows=4 width=0) (never executed)
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..17.18 rows=3 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=32) (never executed)
                                                        Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (id = acl_share.record_id))
                                                        Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a241dd-0f7d-74a4-acfd-25725277ac4d'::uuid) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_3  (cost=0.42..0.56 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (field_id = '20967a78-dd11-48d1-83f4-636dc172add5'::uuid) AND (value = '3'::double precision) AND (record_id = r_3.id))
                                                  Heap Fetches: 0
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=4
Planning Time: 3.783 ms
Execution Time: 23.782 ms
```

### (3e) a50, pk = 3, arm A (shipped: CountBudget 170ms, workers off in the savepoint Exec)

Replayed on one connection, in `tenancy.InTenantTx` for the large tenant:

```sql
SAVEPOINT list_count; SET LOCAL statement_timeout = '170'; SET LOCAL max_parallel_workers_per_gather = 0;
-- harness addition, so that ANALYZE can finish (not a planner setting):
SET LOCAL statement_timeout = 0;
EXPLAIN (ANALYZE, BUFFERS, SETTINGS)
SELECT count(*) FROM (SELECT 1 FROM ((SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND (((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND (((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND (((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND ((EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $6::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($7::uuid[]))))) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid))) LIMIT 1001)) u LIMIT 1001) c
```

Gather: false; workers launched: false

```
Aggregate  (cost=26739.85..26739.86 rows=1 width=8) (actual time=86.521..86.532 rows=1 loops=1)
  Buffers: shared hit=9211, temp written=516
  I/O Timings: temp write=3.942
  ->  Limit  (cost=25347.67..26727.34 rows=1001 width=4) (actual time=83.409..86.436 rows=1001 loops=1)
        Buffers: shared hit=9211, temp written=516
        I/O Timings: temp write=3.942
        ->  Result  (cost=25347.67..26731.47 rows=1004 width=4) (actual time=83.408..86.337 rows=1001 loops=1)
              Buffers: shared hit=9211, temp written=516
              I/O Timings: temp write=3.942
              ->  Append  (cost=25347.67..26721.43 rows=1004 width=0) (actual time=83.407..86.207 rows=1001 loops=1)
                    Buffers: shared hit=9211, temp written=516
                    I/O Timings: temp write=3.942
                    ->  Subquery Scan on "*SELECT* 1"  (cost=25347.67..26402.56 rows=1001 width=0) (actual time=83.405..86.103 rows=1001 loops=1)
                          Buffers: shared hit=9211, temp written=516
                          I/O Timings: temp write=3.942
                          ->  Limit  (cost=25347.67..26392.55 rows=1001 width=4) (actual time=83.404..86.003 rows=1001 loops=1)
                                Buffers: shared hit=9211, temp written=516
                                I/O Timings: temp write=3.942
                                ->  Result  (cost=25347.67..31377.88 rows=5777 width=4) (actual time=83.403..85.922 rows=1001 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid)
                                      Buffers: shared hit=9211, temp written=516
                                      I/O Timings: temp write=3.942
                                      ->  Hash Semi Join  (cost=25347.67..31377.88 rows=5777 width=0) (actual time=83.394..85.803 rows=1001 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=9211, temp written=516
                                            I/O Timings: temp write=3.942
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.55..5803.00 rows=51276 width=32) (actual time=0.029..0.951 rows=4044 loops=1)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (entity_definition_id = '01a241dd-0f7d-74a4-acfd-25725277ac4d'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,d3316394-e189-4d56-bb80-615b9ac937e0}'::uuid[])))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=2065
                                            ->  Hash  (cost=24217.12..24217.12 rows=90399 width=32) (actual time=83.277..83.278 rows=155850 loops=1)
                                                  Buckets: 131072 (originally 131072)  Batches: 2 (originally 1)  Memory Usage: 7169kB
                                                  Buffers: shared hit=7146, temp written=494
                                                  I/O Timings: temp write=3.811
                                                  ->  Bitmap Heap Scan on rfv_num v  (cost=5561.14..24217.12 rows=90399 width=32) (actual time=10.086..39.894 rows=155850 loops=1)
                                                        Recheck Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (field_id = '1cfd7b98-c53c-4a99-bc34-56d4f22021d3'::uuid) AND (value = '3'::double precision))
                                                        Heap Blocks: exact=4546
                                                        Buffers: shared hit=7146
                                                        ->  Bitmap Index Scan on rfv_num_value  (cost=0.00..5538.54 rows=90399 width=0) (actual time=9.250..9.250 rows=155850 loops=1)
                                                              Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (field_id = '1cfd7b98-c53c-4a99-bc34-56d4f22021d3'::uuid) AND (value = '3'::double precision))
                                                              Buffers: shared hit=2600
                    ->  Subquery Scan on "*SELECT* 2"  (cost=1.11..151.71 rows=1 width=0) (never executed)
                          ->  Limit  (cost=1.11..151.70 rows=1 width=4) (never executed)
                                ->  Result  (cost=1.11..151.70 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid)
                                      ->  Nested Loop Semi Join  (cost=1.11..151.70 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.55..60.64 rows=12 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (entity_definition_id = '01a241dd-0f7d-74a4-acfd-25725277ac4d'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '9ebfec7d-dda2-4739-88ed-8056f3193beb'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,d3316394-e189-4d56-bb80-615b9ac937e0}'::uuid[])))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.55..7.58 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (field_id = '1cfd7b98-c53c-4a99-bc34-56d4f22021d3'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=1.11..128.24 rows=1 width=0) (never executed)
                          ->  Limit  (cost=1.11..128.23 rows=1 width=4) (never executed)
                                ->  Result  (cost=1.11..128.23 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid)
                                      ->  Nested Loop Semi Join  (cost=1.11..128.23 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.55..50.35 rows=10 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (entity_definition_id = '01a241dd-0f7d-74a4-acfd-25725277ac4d'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '9ebfec7d-dda2-4739-88ed-8056f3193beb'::uuid))
                                                  Filter: (((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,d3316394-e189-4d56-bb80-615b9ac937e0}'::uuid[]))) AND ((requester_id IS NULL) OR (requester_id <> '9ebfec7d-dda2-4739-88ed-8056f3193beb'::uuid)))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.55..7.78 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (field_id = '1cfd7b98-c53c-4a99-bc34-56d4f22021d3'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 4"  (cost=24.79..33.90 rows=1 width=0) (never executed)
                          ->  Limit  (cost=24.79..33.89 rows=1 width=4) (never executed)
                                ->  Result  (cost=24.79..33.89 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid)
                                      ->  Nested Loop Semi Join  (cost=24.79..33.89 rows=1 width=0) (never executed)
                                            ->  Nested Loop  (cost=24.35..32.39 rows=1 width=48) (never executed)
                                                  ->  HashAggregate  (cost=23.92..23.93 rows=1 width=32) (never executed)
                                                        Group Key: acl_share.tenant_id, acl_share.record_id
                                                        ->  Bitmap Heap Scan on record_shares acl_share  (cost=12.89..23.92 rows=1 width=32) (never executed)
                                                              Recheck Cond: (((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (principal_id = '9ebfec7d-dda2-4739-88ed-8056f3193beb'::uuid)) OR ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,d3316394-e189-4d56-bb80-615b9ac937e0}'::uuid[]))))
                                                              Filter: (((principal_kind = 'user'::text) AND (principal_id = '9ebfec7d-dda2-4739-88ed-8056f3193beb'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,d3316394-e189-4d56-bb80-615b9ac937e0}'::uuid[]))))
                                                              ->  BitmapOr  (cost=12.89..12.89 rows=3 width=0) (never executed)
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (principal_id = '9ebfec7d-dda2-4739-88ed-8056f3193beb'::uuid))
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..8.59 rows=2 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,d3316394-e189-4d56-bb80-615b9ac937e0}'::uuid[])))
                                                  ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=32) (never executed)
                                                        Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (id = acl_share.record_id))
                                                        Filter: (((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,d3316394-e189-4d56-bb80-615b9ac937e0}'::uuid[]))) AND ((requester_id IS NULL) OR (requester_id <> '9ebfec7d-dda2-4739-88ed-8056f3193beb'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '9ebfec7d-dda2-4739-88ed-8056f3193beb'::uuid)) AND (entity_definition_id = '01a241dd-0f7d-74a4-acfd-25725277ac4d'::uuid))
                                            ->  Index Scan using rfv_num_pkey on rfv_num v_3  (cost=0.43..1.48 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (record_id = r_3.id) AND (field_id = '1cfd7b98-c53c-4a99-bc34-56d4f22021d3'::uuid))
                                                  Filter: (value = '3'::double precision)
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=4
Planning Time: 1.252 ms
Execution Time: 87.298 ms
```

### (3e) a50, pk = 3, arm B (WithCountArm(140 ms, true): server settings)

Replayed on one connection, in `tenancy.InTenantTx` for the large tenant:

```sql
SAVEPOINT list_count; SET LOCAL statement_timeout = '140';
-- harness addition, so that ANALYZE can finish (not a planner setting):
SET LOCAL statement_timeout = 0;
EXPLAIN (ANALYZE, BUFFERS, SETTINGS)
SELECT count(*) FROM (SELECT 1 FROM ((SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND (((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND (((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND (((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND ((EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $6::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($7::uuid[]))))) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid))) LIMIT 1001)) u LIMIT 1001) c
```

Gather: true; workers launched: true

```
Aggregate  (cost=26181.48..26181.49 rows=1 width=8) (actual time=56.011..65.581 rows=1 loops=1)
  Buffers: shared hit=9374
  ->  Limit  (cost=24765.69..26168.97 rows=1001 width=4) (actual time=53.822..65.492 rows=1001 loops=1)
        Buffers: shared hit=9374
        ->  Result  (cost=24765.69..26173.17 rows=1004 width=4) (actual time=53.821..65.394 rows=1001 loops=1)
              Buffers: shared hit=9374
              ->  Append  (cost=24765.69..26163.13 rows=1004 width=0) (actual time=53.821..65.238 rows=1001 loops=1)
                    Buffers: shared hit=9374
                    ->  Subquery Scan on "*SELECT* 1"  (cost=24765.69..25844.26 rows=1001 width=0) (actual time=53.819..65.117 rows=1001 loops=1)
                          Buffers: shared hit=9374
                          ->  Limit  (cost=24765.69..25834.25 rows=1001 width=4) (actual time=53.818..64.990 rows=1001 loops=1)
                                Buffers: shared hit=9374
                                ->  Gather  (cost=24765.69..30932.60 rows=5777 width=4) (actual time=53.817..64.901 rows=1001 loops=1)
                                      Workers Planned: 2
                                      Workers Launched: 2
                                      Buffers: shared hit=9374
                                      ->  Result  (cost=23765.69..29354.90 rows=2407 width=4) (actual time=50.232..52.049 rows=701 loops=3)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid)
                                            Buffers: shared hit=9374
                                            ->  Parallel Hash Semi Join  (cost=23765.69..29354.90 rows=2407 width=0) (actual time=50.221..51.942 rows=701 loops=3)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=9374
                                                  ->  Parallel Index Only Scan using records_list_group on records r  (cost=0.55..5503.89 rows=21365 width=32) (actual time=0.062..0.878 rows=1422 loops=3)
                                                        Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (entity_definition_id = '01a241dd-0f7d-74a4-acfd-25725277ac4d'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,d3316394-e189-4d56-bb80-615b9ac937e0}'::uuid[])))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=2170
                                                  ->  Parallel Hash  (cost=23294.30..23294.30 rows=37666 width=32) (actual time=49.706..49.708 rows=51950 loops=3)
                                                        Buckets: 262144 (originally 131072)  Batches: 1 (originally 1)  Memory Usage: 0kB
                                                        Buffers: shared hit=7146
                                                        ->  Parallel Bitmap Heap Scan on rfv_num v  (cost=5561.14..23294.30 rows=37666 width=32) (actual time=9.995..26.707 rows=51950 loops=3)
                                                              Recheck Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (field_id = '1cfd7b98-c53c-4a99-bc34-56d4f22021d3'::uuid) AND (value = '3'::double precision))
                                                              Heap Blocks: exact=1652
                                                              Buffers: shared hit=7146
                                                              ->  Bitmap Index Scan on rfv_num_value  (cost=0.00..5538.54 rows=90399 width=0) (actual time=11.887..11.888 rows=155850 loops=1)
                                                                    Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (field_id = '1cfd7b98-c53c-4a99-bc34-56d4f22021d3'::uuid) AND (value = '3'::double precision))
                                                                    Buffers: shared hit=2600
                    ->  Subquery Scan on "*SELECT* 2"  (cost=1.11..151.71 rows=1 width=0) (never executed)
                          ->  Limit  (cost=1.11..151.70 rows=1 width=4) (never executed)
                                ->  Result  (cost=1.11..151.70 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid)
                                      ->  Nested Loop Semi Join  (cost=1.11..151.70 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.55..60.64 rows=12 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (entity_definition_id = '01a241dd-0f7d-74a4-acfd-25725277ac4d'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '9ebfec7d-dda2-4739-88ed-8056f3193beb'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,d3316394-e189-4d56-bb80-615b9ac937e0}'::uuid[])))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.55..7.58 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (field_id = '1cfd7b98-c53c-4a99-bc34-56d4f22021d3'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=1.11..128.24 rows=1 width=0) (never executed)
                          ->  Limit  (cost=1.11..128.23 rows=1 width=4) (never executed)
                                ->  Result  (cost=1.11..128.23 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid)
                                      ->  Nested Loop Semi Join  (cost=1.11..128.23 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.55..50.35 rows=10 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (entity_definition_id = '01a241dd-0f7d-74a4-acfd-25725277ac4d'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '9ebfec7d-dda2-4739-88ed-8056f3193beb'::uuid))
                                                  Filter: (((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,d3316394-e189-4d56-bb80-615b9ac937e0}'::uuid[]))) AND ((requester_id IS NULL) OR (requester_id <> '9ebfec7d-dda2-4739-88ed-8056f3193beb'::uuid)))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.55..7.78 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (field_id = '1cfd7b98-c53c-4a99-bc34-56d4f22021d3'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 4"  (cost=24.79..33.90 rows=1 width=0) (never executed)
                          ->  Limit  (cost=24.79..33.89 rows=1 width=4) (never executed)
                                ->  Result  (cost=24.79..33.89 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid)
                                      ->  Nested Loop Semi Join  (cost=24.79..33.89 rows=1 width=0) (never executed)
                                            ->  Nested Loop  (cost=24.35..32.39 rows=1 width=48) (never executed)
                                                  ->  HashAggregate  (cost=23.92..23.93 rows=1 width=32) (never executed)
                                                        Group Key: acl_share.tenant_id, acl_share.record_id
                                                        ->  Bitmap Heap Scan on record_shares acl_share  (cost=12.89..23.92 rows=1 width=32) (never executed)
                                                              Recheck Cond: (((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (principal_id = '9ebfec7d-dda2-4739-88ed-8056f3193beb'::uuid)) OR ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,d3316394-e189-4d56-bb80-615b9ac937e0}'::uuid[]))))
                                                              Filter: (((principal_kind = 'user'::text) AND (principal_id = '9ebfec7d-dda2-4739-88ed-8056f3193beb'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,d3316394-e189-4d56-bb80-615b9ac937e0}'::uuid[]))))
                                                              ->  BitmapOr  (cost=12.89..12.89 rows=3 width=0) (never executed)
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (principal_id = '9ebfec7d-dda2-4739-88ed-8056f3193beb'::uuid))
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..8.59 rows=2 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,d3316394-e189-4d56-bb80-615b9ac937e0}'::uuid[])))
                                                  ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=32) (never executed)
                                                        Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (id = acl_share.record_id))
                                                        Filter: (((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,d3316394-e189-4d56-bb80-615b9ac937e0}'::uuid[]))) AND ((requester_id IS NULL) OR (requester_id <> '9ebfec7d-dda2-4739-88ed-8056f3193beb'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '9ebfec7d-dda2-4739-88ed-8056f3193beb'::uuid)) AND (entity_definition_id = '01a241dd-0f7d-74a4-acfd-25725277ac4d'::uuid))
                                            ->  Index Scan using rfv_num_pkey on rfv_num v_3  (cost=0.43..1.48 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '0fc625fd-c55d-44d0-9b03-6ff263f7ba0c'::uuid) AND (record_id = r_3.id) AND (field_id = '1cfd7b98-c53c-4a99-bc34-56d4f22021d3'::uuid))
                                                  Filter: (value = '3'::double precision)
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=4
Planning Time: 1.828 ms
Execution Time: 65.712 ms
```
