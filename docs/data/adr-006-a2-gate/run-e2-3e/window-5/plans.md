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
Aggregate  (cost=13513.36..13513.37 rows=1 width=8) (actual time=13.461..13.471 rows=1 loops=1)
  Buffers: shared hit=7668
  ->  Limit  (cost=0.98..13500.85 rows=1001 width=4) (actual time=0.061..13.320 rows=1001 loops=1)
        Buffers: shared hit=7668
        ->  Result  (cost=0.98..13986.35 rows=1037 width=4) (actual time=0.060..13.181 rows=1001 loops=1)
              Buffers: shared hit=7668
              ->  Append  (cost=0.98..13975.98 rows=1037 width=0) (actual time=0.059..12.999 rows=1001 loops=1)
                    Buffers: shared hit=7668
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.98..12694.96 rows=1001 width=0) (actual time=0.058..12.844 rows=1001 loops=1)
                          Buffers: shared hit=7668
                          ->  Limit  (cost=0.98..12684.95 rows=1001 width=4) (actual time=0.058..12.625 rows=1001 loops=1)
                                Buffers: shared hit=7668
                                ->  Result  (cost=0.98..18260.33 rows=1441 width=4) (actual time=0.057..12.502 rows=1001 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid)
                                      Buffers: shared hit=7668
                                      ->  Nested Loop Semi Join  (cost=0.98..18260.33 rows=1441 width=0) (actual time=0.048..12.341 rows=1001 loops=1)
                                            Buffers: shared hit=7668
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.55..536.79 rows=6023 width=32) (actual time=0.031..0.918 rows=2164 loops=1)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (entity_definition_id = '01a23cfa-305b-79fd-b2dc-14e9c11694e4'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=1175
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..2.93 rows=1 width=32) (actual time=0.005..0.005 rows=0 loops=2164)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (field_id = '2a40827d-6156-4b76-9317-43910a5c8cd7'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=6493
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..1123.41 rows=32 width=0) (never executed)
                          ->  Limit  (cost=0.86..1123.09 rows=32 width=4) (never executed)
                                ->  Result  (cost=0.86..1123.09 rows=32 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..1123.09 rows=32 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..534.23 rows=133 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (entity_definition_id = '01a23cfa-305b-79fd-b2dc-14e9c11694e4'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.42 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (field_id = '2a40827d-6156-4b76-9317-43910a5c8cd7'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..107.38 rows=3 width=0) (never executed)
                          ->  Limit  (cost=0.86..107.35 rows=3 width=4) (never executed)
                                ->  Result  (cost=0.86..107.35 rows=3 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..107.35 rows=3 width=0) (never executed)
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.42..53.85 rows=12 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (entity_definition_id = '01a23cfa-305b-79fd-b2dc-14e9c11694e4'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (field_id = '2a40827d-6156-4b76-9317-43910a5c8cd7'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 4"  (cost=36.84..45.05 rows=1 width=0) (never executed)
                          ->  Limit  (cost=36.84..45.04 rows=1 width=4) (never executed)
                                ->  Result  (cost=36.84..45.04 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid)
                                      ->  Nested Loop Semi Join  (cost=36.84..45.04 rows=1 width=0) (never executed)
                                            ->  Nested Loop  (cost=36.41..44.45 rows=1 width=48) (never executed)
                                                  ->  HashAggregate  (cost=35.98..35.99 rows=1 width=32) (never executed)
                                                        Group Key: acl_share.tenant_id, acl_share.record_id
                                                        ->  Bitmap Heap Scan on record_shares acl_share  (cost=21.48..35.98 rows=1 width=32) (never executed)
                                                              Recheck Cond: (((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              ->  BitmapOr  (cost=21.48..21.48 rows=4 width=0) (never executed)
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..17.18 rows=3 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=32) (never executed)
                                                        Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (id = acl_share.record_id))
                                                        Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a23cfa-305b-79fd-b2dc-14e9c11694e4'::uuid) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_3  (cost=0.42..0.56 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (field_id = '2a40827d-6156-4b76-9317-43910a5c8cd7'::uuid) AND (value = '3'::double precision) AND (record_id = r_3.id))
                                                  Heap Fetches: 0
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=4
Planning Time: 1.564 ms
Execution Time: 13.616 ms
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
Aggregate  (cost=13513.36..13513.37 rows=1 width=8) (actual time=16.344..16.358 rows=1 loops=1)
  Buffers: shared hit=7668
  ->  Limit  (cost=0.98..13500.85 rows=1001 width=4) (actual time=0.088..16.166 rows=1001 loops=1)
        Buffers: shared hit=7668
        ->  Result  (cost=0.98..13986.35 rows=1037 width=4) (actual time=0.085..15.995 rows=1001 loops=1)
              Buffers: shared hit=7668
              ->  Append  (cost=0.98..13975.98 rows=1037 width=0) (actual time=0.085..15.716 rows=1001 loops=1)
                    Buffers: shared hit=7668
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.98..12694.96 rows=1001 width=0) (actual time=0.084..15.463 rows=1001 loops=1)
                          Buffers: shared hit=7668
                          ->  Limit  (cost=0.98..12684.95 rows=1001 width=4) (actual time=0.083..15.249 rows=1001 loops=1)
                                Buffers: shared hit=7668
                                ->  Result  (cost=0.98..18260.33 rows=1441 width=4) (actual time=0.083..15.101 rows=1001 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid)
                                      Buffers: shared hit=7668
                                      ->  Nested Loop Semi Join  (cost=0.98..18260.33 rows=1441 width=0) (actual time=0.071..14.824 rows=1001 loops=1)
                                            Buffers: shared hit=7668
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.55..536.79 rows=6023 width=32) (actual time=0.048..1.131 rows=2164 loops=1)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (entity_definition_id = '01a23cfa-305b-79fd-b2dc-14e9c11694e4'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=1175
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..2.93 rows=1 width=32) (actual time=0.006..0.006 rows=0 loops=2164)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (field_id = '2a40827d-6156-4b76-9317-43910a5c8cd7'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=6493
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..1123.41 rows=32 width=0) (never executed)
                          ->  Limit  (cost=0.86..1123.09 rows=32 width=4) (never executed)
                                ->  Result  (cost=0.86..1123.09 rows=32 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..1123.09 rows=32 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..534.23 rows=133 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (entity_definition_id = '01a23cfa-305b-79fd-b2dc-14e9c11694e4'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.42 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (field_id = '2a40827d-6156-4b76-9317-43910a5c8cd7'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..107.38 rows=3 width=0) (never executed)
                          ->  Limit  (cost=0.86..107.35 rows=3 width=4) (never executed)
                                ->  Result  (cost=0.86..107.35 rows=3 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..107.35 rows=3 width=0) (never executed)
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.42..53.85 rows=12 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (entity_definition_id = '01a23cfa-305b-79fd-b2dc-14e9c11694e4'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (field_id = '2a40827d-6156-4b76-9317-43910a5c8cd7'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 4"  (cost=36.84..45.05 rows=1 width=0) (never executed)
                          ->  Limit  (cost=36.84..45.04 rows=1 width=4) (never executed)
                                ->  Result  (cost=36.84..45.04 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid)
                                      ->  Nested Loop Semi Join  (cost=36.84..45.04 rows=1 width=0) (never executed)
                                            ->  Nested Loop  (cost=36.41..44.45 rows=1 width=48) (never executed)
                                                  ->  HashAggregate  (cost=35.98..35.99 rows=1 width=32) (never executed)
                                                        Group Key: acl_share.tenant_id, acl_share.record_id
                                                        ->  Bitmap Heap Scan on record_shares acl_share  (cost=21.48..35.98 rows=1 width=32) (never executed)
                                                              Recheck Cond: (((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              ->  BitmapOr  (cost=21.48..21.48 rows=4 width=0) (never executed)
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..17.18 rows=3 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=32) (never executed)
                                                        Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (id = acl_share.record_id))
                                                        Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a23cfa-305b-79fd-b2dc-14e9c11694e4'::uuid) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_3  (cost=0.42..0.56 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (field_id = '2a40827d-6156-4b76-9317-43910a5c8cd7'::uuid) AND (value = '3'::double precision) AND (record_id = r_3.id))
                                                  Heap Fetches: 0
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=4
Planning Time: 3.040 ms
Execution Time: 16.549 ms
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
Aggregate  (cost=27034.51..27034.52 rows=1 width=8) (actual time=98.863..98.870 rows=1 loops=1)
  Buffers: shared hit=9221, temp written=516
  I/O Timings: temp write=2.592
  ->  Limit  (cost=25662.33..27022.00 rows=1001 width=4) (actual time=96.278..98.790 rows=1001 loops=1)
        Buffers: shared hit=9221, temp written=516
        I/O Timings: temp write=2.592
        ->  Result  (cost=25662.33..27026.07 rows=1004 width=4) (actual time=96.277..98.706 rows=1001 loops=1)
              Buffers: shared hit=9221, temp written=516
              I/O Timings: temp write=2.592
              ->  Append  (cost=25662.33..27016.03 rows=1004 width=0) (actual time=96.277..98.585 rows=1001 loops=1)
                    Buffers: shared hit=9221, temp written=516
                    I/O Timings: temp write=2.592
                    ->  Subquery Scan on "*SELECT* 1"  (cost=25662.33..26682.84 rows=1001 width=0) (actual time=96.275..98.498 rows=1001 loops=1)
                          Buffers: shared hit=9221, temp written=516
                          I/O Timings: temp write=2.592
                          ->  Limit  (cost=25662.33..26672.83 rows=1001 width=4) (actual time=96.274..98.415 rows=1001 loops=1)
                                Buffers: shared hit=9221, temp written=516
                                I/O Timings: temp write=2.592
                                ->  Result  (cost=25662.33..31475.96 rows=5759 width=4) (actual time=96.273..98.346 rows=1001 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid)
                                      Buffers: shared hit=9221, temp written=516
                                      I/O Timings: temp write=2.592
                                      ->  Hash Semi Join  (cost=25662.33..31475.96 rows=5759 width=0) (actual time=96.266..98.246 rows=1001 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=9221, temp written=516
                                            I/O Timings: temp write=2.592
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.55..5592.45 rows=49094 width=32) (actual time=0.044..0.829 rows=4044 loops=1)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (entity_definition_id = '01a23cfa-305b-79fd-b2dc-14e9c11694e4'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,71e0a984-ff70-4f73-beba-6a67aa863923}'::uuid[])))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=2075
                                            ->  Hash  (cost=24490.07..24490.07 rows=93736 width=32) (actual time=96.124..96.125 rows=155850 loops=1)
                                                  Buckets: 131072 (originally 131072)  Batches: 2 (originally 1)  Memory Usage: 7169kB
                                                  Buffers: shared hit=7146, temp written=494
                                                  I/O Timings: temp write=2.467
                                                  ->  Bitmap Heap Scan on rfv_num v  (cost=5775.69..24490.07 rows=93736 width=32) (actual time=19.032..52.983 rows=155850 loops=1)
                                                        Recheck Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (field_id = 'd8ab6931-6e70-4768-83a7-46a4aac2c618'::uuid) AND (value = '3'::double precision))
                                                        Heap Blocks: exact=4546
                                                        Buffers: shared hit=7146
                                                        ->  Bitmap Index Scan on rfv_num_value  (cost=0.00..5752.25 rows=93736 width=0) (actual time=17.636..17.636 rows=155850 loops=1)
                                                              Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (field_id = 'd8ab6931-6e70-4768-83a7-46a4aac2c618'::uuid) AND (value = '3'::double precision))
                                                              Buffers: shared hit=2600
                    ->  Subquery Scan on "*SELECT* 2"  (cost=1.11..159.71 rows=1 width=0) (never executed)
                          ->  Limit  (cost=1.11..159.70 rows=1 width=4) (never executed)
                                ->  Result  (cost=1.11..159.70 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid)
                                      ->  Nested Loop Semi Join  (cost=1.11..159.70 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.55..68.64 rows=12 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (entity_definition_id = '01a23cfa-305b-79fd-b2dc-14e9c11694e4'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = 'd8746dd0-b442-4d86-aeeb-fc021497d544'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,71e0a984-ff70-4f73-beba-6a67aa863923}'::uuid[])))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.55..7.58 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (field_id = 'd8ab6931-6e70-4768-83a7-46a4aac2c618'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=1.11..134.56 rows=1 width=0) (never executed)
                          ->  Limit  (cost=1.11..134.55 rows=1 width=4) (never executed)
                                ->  Result  (cost=1.11..134.55 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid)
                                      ->  Nested Loop Semi Join  (cost=1.11..134.55 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.55..56.66 rows=10 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (entity_definition_id = '01a23cfa-305b-79fd-b2dc-14e9c11694e4'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = 'd8746dd0-b442-4d86-aeeb-fc021497d544'::uuid))
                                                  Filter: (((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,71e0a984-ff70-4f73-beba-6a67aa863923}'::uuid[]))) AND ((requester_id IS NULL) OR (requester_id <> 'd8746dd0-b442-4d86-aeeb-fc021497d544'::uuid)))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.55..7.78 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (field_id = 'd8ab6931-6e70-4768-83a7-46a4aac2c618'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 4"  (cost=24.79..33.91 rows=1 width=0) (never executed)
                          ->  Limit  (cost=24.79..33.90 rows=1 width=4) (never executed)
                                ->  Result  (cost=24.79..33.90 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid)
                                      ->  Nested Loop Semi Join  (cost=24.79..33.90 rows=1 width=0) (never executed)
                                            ->  Nested Loop  (cost=24.35..32.39 rows=1 width=48) (never executed)
                                                  ->  HashAggregate  (cost=23.92..23.93 rows=1 width=32) (never executed)
                                                        Group Key: acl_share.tenant_id, acl_share.record_id
                                                        ->  Bitmap Heap Scan on record_shares acl_share  (cost=12.89..23.92 rows=1 width=32) (never executed)
                                                              Recheck Cond: (((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (principal_id = 'd8746dd0-b442-4d86-aeeb-fc021497d544'::uuid)) OR ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,71e0a984-ff70-4f73-beba-6a67aa863923}'::uuid[]))))
                                                              Filter: (((principal_kind = 'user'::text) AND (principal_id = 'd8746dd0-b442-4d86-aeeb-fc021497d544'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,71e0a984-ff70-4f73-beba-6a67aa863923}'::uuid[]))))
                                                              ->  BitmapOr  (cost=12.89..12.89 rows=3 width=0) (never executed)
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (principal_id = 'd8746dd0-b442-4d86-aeeb-fc021497d544'::uuid))
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..8.59 rows=2 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,71e0a984-ff70-4f73-beba-6a67aa863923}'::uuid[])))
                                                  ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=32) (never executed)
                                                        Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (id = acl_share.record_id))
                                                        Filter: (((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,71e0a984-ff70-4f73-beba-6a67aa863923}'::uuid[]))) AND ((requester_id IS NULL) OR (requester_id <> 'd8746dd0-b442-4d86-aeeb-fc021497d544'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> 'd8746dd0-b442-4d86-aeeb-fc021497d544'::uuid)) AND (entity_definition_id = '01a23cfa-305b-79fd-b2dc-14e9c11694e4'::uuid))
                                            ->  Index Scan using rfv_num_pkey on rfv_num v_3  (cost=0.43..1.49 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (record_id = r_3.id) AND (field_id = 'd8ab6931-6e70-4768-83a7-46a4aac2c618'::uuid))
                                                  Filter: (value = '3'::double precision)
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=4
Planning Time: 1.729 ms
Execution Time: 100.151 ms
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
Aggregate  (cost=26420.34..26420.35 rows=1 width=8) (actual time=54.614..61.737 rows=1 loops=1)
  Buffers: shared hit=9509
  ->  Limit  (cost=25021.95..26407.82 rows=1001 width=4) (actual time=52.677..61.662 rows=1001 loops=1)
        Buffers: shared hit=9509
        ->  Result  (cost=25021.95..26411.98 rows=1004 width=4) (actual time=52.676..61.579 rows=1001 loops=1)
              Buffers: shared hit=9509
              ->  Append  (cost=25021.95..26401.94 rows=1004 width=0) (actual time=52.675..61.468 rows=1001 loops=1)
                    Buffers: shared hit=9509
                    ->  Subquery Scan on "*SELECT* 1"  (cost=25021.95..26068.74 rows=1001 width=0) (actual time=52.674..61.380 rows=1001 loops=1)
                          Buffers: shared hit=9509
                          ->  Limit  (cost=25021.95..26058.73 rows=1001 width=4) (actual time=52.673..61.283 rows=1001 loops=1)
                                Buffers: shared hit=9509
                                ->  Gather  (cost=25021.95..30986.77 rows=5759 width=4) (actual time=52.672..61.210 rows=1001 loops=1)
                                      Workers Planned: 2
                                      Workers Launched: 2
                                      Buffers: shared hit=9509
                                      ->  Result  (cost=24021.95..29410.87 rows=2400 width=4) (actual time=48.354..50.106 rows=732 loops=3)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid)
                                            Buffers: shared hit=9509
                                            ->  Parallel Hash Semi Join  (cost=24021.95..29410.87 rows=2400 width=0) (actual time=48.346..50.021 rows=732 loops=3)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=9509
                                                  ->  Parallel Index Only Scan using records_list_group on records r  (cost=0.55..5306.07 rows=20456 width=32) (actual time=0.164..0.951 rows=1496 loops=3)
                                                        Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (entity_definition_id = '01a23cfa-305b-79fd-b2dc-14e9c11694e4'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,71e0a984-ff70-4f73-beba-6a67aa863923}'::uuid[])))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=2305
                                                  ->  Parallel Hash  (cost=23533.18..23533.18 rows=39057 width=32) (actual time=47.694..47.695 rows=51950 loops=3)
                                                        Buckets: 262144 (originally 131072)  Batches: 1 (originally 1)  Memory Usage: 0kB
                                                        Buffers: shared hit=7146
                                                        ->  Parallel Bitmap Heap Scan on rfv_num v  (cost=5775.69..23533.18 rows=39057 width=32) (actual time=8.504..25.786 rows=51950 loops=3)
                                                              Recheck Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (field_id = 'd8ab6931-6e70-4768-83a7-46a4aac2c618'::uuid) AND (value = '3'::double precision))
                                                              Heap Blocks: exact=1710
                                                              Buffers: shared hit=7146
                                                              ->  Bitmap Index Scan on rfv_num_value  (cost=0.00..5752.25 rows=93736 width=0) (actual time=11.237..11.237 rows=155850 loops=1)
                                                                    Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (field_id = 'd8ab6931-6e70-4768-83a7-46a4aac2c618'::uuid) AND (value = '3'::double precision))
                                                                    Buffers: shared hit=2600
                    ->  Subquery Scan on "*SELECT* 2"  (cost=1.11..159.71 rows=1 width=0) (never executed)
                          ->  Limit  (cost=1.11..159.70 rows=1 width=4) (never executed)
                                ->  Result  (cost=1.11..159.70 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid)
                                      ->  Nested Loop Semi Join  (cost=1.11..159.70 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.55..68.64 rows=12 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (entity_definition_id = '01a23cfa-305b-79fd-b2dc-14e9c11694e4'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = 'd8746dd0-b442-4d86-aeeb-fc021497d544'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,71e0a984-ff70-4f73-beba-6a67aa863923}'::uuid[])))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.55..7.58 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (field_id = 'd8ab6931-6e70-4768-83a7-46a4aac2c618'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=1.11..134.56 rows=1 width=0) (never executed)
                          ->  Limit  (cost=1.11..134.55 rows=1 width=4) (never executed)
                                ->  Result  (cost=1.11..134.55 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid)
                                      ->  Nested Loop Semi Join  (cost=1.11..134.55 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.55..56.66 rows=10 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (entity_definition_id = '01a23cfa-305b-79fd-b2dc-14e9c11694e4'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = 'd8746dd0-b442-4d86-aeeb-fc021497d544'::uuid))
                                                  Filter: (((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,71e0a984-ff70-4f73-beba-6a67aa863923}'::uuid[]))) AND ((requester_id IS NULL) OR (requester_id <> 'd8746dd0-b442-4d86-aeeb-fc021497d544'::uuid)))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.55..7.78 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (field_id = 'd8ab6931-6e70-4768-83a7-46a4aac2c618'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 4"  (cost=24.79..33.91 rows=1 width=0) (never executed)
                          ->  Limit  (cost=24.79..33.90 rows=1 width=4) (never executed)
                                ->  Result  (cost=24.79..33.90 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid)
                                      ->  Nested Loop Semi Join  (cost=24.79..33.90 rows=1 width=0) (never executed)
                                            ->  Nested Loop  (cost=24.35..32.39 rows=1 width=48) (never executed)
                                                  ->  HashAggregate  (cost=23.92..23.93 rows=1 width=32) (never executed)
                                                        Group Key: acl_share.tenant_id, acl_share.record_id
                                                        ->  Bitmap Heap Scan on record_shares acl_share  (cost=12.89..23.92 rows=1 width=32) (never executed)
                                                              Recheck Cond: (((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (principal_id = 'd8746dd0-b442-4d86-aeeb-fc021497d544'::uuid)) OR ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,71e0a984-ff70-4f73-beba-6a67aa863923}'::uuid[]))))
                                                              Filter: (((principal_kind = 'user'::text) AND (principal_id = 'd8746dd0-b442-4d86-aeeb-fc021497d544'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,71e0a984-ff70-4f73-beba-6a67aa863923}'::uuid[]))))
                                                              ->  BitmapOr  (cost=12.89..12.89 rows=3 width=0) (never executed)
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (principal_id = 'd8746dd0-b442-4d86-aeeb-fc021497d544'::uuid))
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..8.59 rows=2 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,71e0a984-ff70-4f73-beba-6a67aa863923}'::uuid[])))
                                                  ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=32) (never executed)
                                                        Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (id = acl_share.record_id))
                                                        Filter: (((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,71e0a984-ff70-4f73-beba-6a67aa863923}'::uuid[]))) AND ((requester_id IS NULL) OR (requester_id <> 'd8746dd0-b442-4d86-aeeb-fc021497d544'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> 'd8746dd0-b442-4d86-aeeb-fc021497d544'::uuid)) AND (entity_definition_id = '01a23cfa-305b-79fd-b2dc-14e9c11694e4'::uuid))
                                            ->  Index Scan using rfv_num_pkey on rfv_num v_3  (cost=0.43..1.49 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '5a2324e8-3c89-4fdd-acf5-473dd49a624e'::uuid) AND (record_id = r_3.id) AND (field_id = 'd8ab6931-6e70-4768-83a7-46a4aac2c618'::uuid))
                                                  Filter: (value = '3'::double precision)
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=4
Planning Time: 1.370 ms
Execution Time: 61.879 ms
```
