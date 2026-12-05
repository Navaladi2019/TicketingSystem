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
Aggregate  (cost=13690.32..13690.33 rows=1 width=8) (actual time=10.165..10.174 rows=1 loops=1)
  Buffers: shared hit=7668
  ->  Limit  (cost=0.98..13677.81 rows=1001 width=4) (actual time=0.053..10.023 rows=1001 loops=1)
        Buffers: shared hit=7668
        ->  Result  (cost=0.98..14156.02 rows=1036 width=4) (actual time=0.052..9.893 rows=1001 loops=1)
              Buffers: shared hit=7668
              ->  Append  (cost=0.98..14145.66 rows=1036 width=0) (actual time=0.051..9.720 rows=1001 loops=1)
                    Buffers: shared hit=7668
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.98..12882.76 rows=1001 width=0) (actual time=0.051..9.569 rows=1001 loops=1)
                          Buffers: shared hit=7668
                          ->  Limit  (cost=0.98..12872.75 rows=1001 width=4) (actual time=0.050..9.373 rows=1001 loops=1)
                                Buffers: shared hit=7668
                                ->  Result  (cost=0.98..17501.96 rows=1361 width=4) (actual time=0.050..9.255 rows=1001 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid)
                                      Buffers: shared hit=7668
                                      ->  Nested Loop Semi Join  (cost=0.98..17501.96 rows=1361 width=0) (actual time=0.041..9.095 rows=1001 loops=1)
                                            Buffers: shared hit=7668
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.55..495.92 rows=5670 width=32) (actual time=0.026..0.731 rows=2164 loops=1)
                                                  Index Cond: ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (entity_definition_id = '01a24422-d03c-78ae-856f-73a4e80d9ce6'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=1175
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..2.99 rows=1 width=32) (actual time=0.004..0.004 rows=0 loops=2164)
                                                  Index Cond: ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (field_id = '0f09b000-1f2e-4f78-893d-3fbbc51091b1'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=6493
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..1103.05 rows=31 width=0) (never executed)
                          ->  Limit  (cost=0.86..1102.74 rows=31 width=4) (never executed)
                                ->  Result  (cost=0.86..1102.74 rows=31 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..1102.74 rows=31 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..536.17 rows=128 width=32) (never executed)
                                                  Index Cond: ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (entity_definition_id = '01a24422-d03c-78ae-856f-73a4e80d9ce6'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.42 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (field_id = '0f09b000-1f2e-4f78-893d-3fbbc51091b1'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..109.63 rows=3 width=0) (never executed)
                          ->  Limit  (cost=0.86..109.60 rows=3 width=4) (never executed)
                                ->  Result  (cost=0.86..109.60 rows=3 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..109.60 rows=3 width=0) (never executed)
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.42..56.10 rows=12 width=32) (never executed)
                                                  Index Cond: ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (entity_definition_id = '01a24422-d03c-78ae-856f-73a4e80d9ce6'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (field_id = '0f09b000-1f2e-4f78-893d-3fbbc51091b1'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 4"  (cost=36.84..45.04 rows=1 width=0) (never executed)
                          ->  Limit  (cost=36.84..45.03 rows=1 width=4) (never executed)
                                ->  Result  (cost=36.84..45.03 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid)
                                      ->  Nested Loop Semi Join  (cost=36.84..45.03 rows=1 width=0) (never executed)
                                            ->  Nested Loop  (cost=36.41..44.45 rows=1 width=48) (never executed)
                                                  ->  HashAggregate  (cost=35.98..35.99 rows=1 width=32) (never executed)
                                                        Group Key: acl_share.tenant_id, acl_share.record_id
                                                        ->  Bitmap Heap Scan on record_shares acl_share  (cost=21.48..35.98 rows=1 width=32) (never executed)
                                                              Recheck Cond: (((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              ->  BitmapOr  (cost=21.48..21.48 rows=4 width=0) (never executed)
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..17.18 rows=3 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=32) (never executed)
                                                        Index Cond: ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (id = acl_share.record_id))
                                                        Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a24422-d03c-78ae-856f-73a4e80d9ce6'::uuid) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_3  (cost=0.42..0.56 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (field_id = '0f09b000-1f2e-4f78-893d-3fbbc51091b1'::uuid) AND (value = '3'::double precision) AND (record_id = r_3.id))
                                                  Heap Fetches: 0
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=4
Planning Time: 1.402 ms
Execution Time: 10.300 ms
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
Aggregate  (cost=13690.32..13690.33 rows=1 width=8) (actual time=9.409..9.419 rows=1 loops=1)
  Buffers: shared hit=7668
  ->  Limit  (cost=0.98..13677.81 rows=1001 width=4) (actual time=0.051..9.296 rows=1001 loops=1)
        Buffers: shared hit=7668
        ->  Result  (cost=0.98..14156.02 rows=1036 width=4) (actual time=0.050..9.177 rows=1001 loops=1)
              Buffers: shared hit=7668
              ->  Append  (cost=0.98..14145.66 rows=1036 width=0) (actual time=0.050..9.020 rows=1001 loops=1)
                    Buffers: shared hit=7668
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.98..12882.76 rows=1001 width=0) (actual time=0.049..8.891 rows=1001 loops=1)
                          Buffers: shared hit=7668
                          ->  Limit  (cost=0.98..12872.75 rows=1001 width=4) (actual time=0.049..8.745 rows=1001 loops=1)
                                Buffers: shared hit=7668
                                ->  Result  (cost=0.98..17501.96 rows=1361 width=4) (actual time=0.048..8.638 rows=1001 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid)
                                      Buffers: shared hit=7668
                                      ->  Nested Loop Semi Join  (cost=0.98..17501.96 rows=1361 width=0) (actual time=0.041..8.499 rows=1001 loops=1)
                                            Buffers: shared hit=7668
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.55..495.92 rows=5670 width=32) (actual time=0.027..0.680 rows=2164 loops=1)
                                                  Index Cond: ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (entity_definition_id = '01a24422-d03c-78ae-856f-73a4e80d9ce6'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=1175
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..2.99 rows=1 width=32) (actual time=0.003..0.003 rows=0 loops=2164)
                                                  Index Cond: ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (field_id = '0f09b000-1f2e-4f78-893d-3fbbc51091b1'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=6493
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..1103.05 rows=31 width=0) (never executed)
                          ->  Limit  (cost=0.86..1102.74 rows=31 width=4) (never executed)
                                ->  Result  (cost=0.86..1102.74 rows=31 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..1102.74 rows=31 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..536.17 rows=128 width=32) (never executed)
                                                  Index Cond: ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (entity_definition_id = '01a24422-d03c-78ae-856f-73a4e80d9ce6'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.42 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (field_id = '0f09b000-1f2e-4f78-893d-3fbbc51091b1'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..109.63 rows=3 width=0) (never executed)
                          ->  Limit  (cost=0.86..109.60 rows=3 width=4) (never executed)
                                ->  Result  (cost=0.86..109.60 rows=3 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..109.60 rows=3 width=0) (never executed)
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.42..56.10 rows=12 width=32) (never executed)
                                                  Index Cond: ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (entity_definition_id = '01a24422-d03c-78ae-856f-73a4e80d9ce6'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (field_id = '0f09b000-1f2e-4f78-893d-3fbbc51091b1'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 4"  (cost=36.84..45.04 rows=1 width=0) (never executed)
                          ->  Limit  (cost=36.84..45.03 rows=1 width=4) (never executed)
                                ->  Result  (cost=36.84..45.03 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid)
                                      ->  Nested Loop Semi Join  (cost=36.84..45.03 rows=1 width=0) (never executed)
                                            ->  Nested Loop  (cost=36.41..44.45 rows=1 width=48) (never executed)
                                                  ->  HashAggregate  (cost=35.98..35.99 rows=1 width=32) (never executed)
                                                        Group Key: acl_share.tenant_id, acl_share.record_id
                                                        ->  Bitmap Heap Scan on record_shares acl_share  (cost=21.48..35.98 rows=1 width=32) (never executed)
                                                              Recheck Cond: (((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              ->  BitmapOr  (cost=21.48..21.48 rows=4 width=0) (never executed)
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..17.18 rows=3 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=32) (never executed)
                                                        Index Cond: ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (id = acl_share.record_id))
                                                        Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a24422-d03c-78ae-856f-73a4e80d9ce6'::uuid) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_3  (cost=0.42..0.56 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = 'a8d985ff-80cd-4eed-b723-08218f88ca43'::uuid) AND (field_id = '0f09b000-1f2e-4f78-893d-3fbbc51091b1'::uuid) AND (value = '3'::double precision) AND (record_id = r_3.id))
                                                  Heap Fetches: 0
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=4
Planning Time: 1.435 ms
Execution Time: 9.537 ms
```
