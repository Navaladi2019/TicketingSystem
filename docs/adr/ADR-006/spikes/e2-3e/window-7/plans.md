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
Aggregate  (cost=13164.80..13164.81 rows=1 width=8) (actual time=10.155..10.169 rows=1 loops=1)
  Buffers: shared hit=7668
  ->  Limit  (cost=0.98..13152.29 rows=1001 width=4) (actual time=0.049..10.046 rows=1001 loops=1)
        Buffers: shared hit=7668
        ->  Result  (cost=0.98..13651.54 rows=1039 width=4) (actual time=0.048..9.928 rows=1001 loops=1)
              Buffers: shared hit=7668
              ->  Append  (cost=0.98..13641.15 rows=1039 width=0) (actual time=0.048..9.780 rows=1001 loops=1)
                    Buffers: shared hit=7668
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.98..12497.48 rows=1001 width=0) (actual time=0.047..9.644 rows=1001 loops=1)
                          Buffers: shared hit=7668
                          ->  Limit  (cost=0.98..12487.47 rows=1001 width=4) (actual time=0.047..9.501 rows=1001 loops=1)
                                Buffers: shared hit=7668
                                ->  Result  (cost=0.98..18786.85 rows=1506 width=4) (actual time=0.046..9.400 rows=1001 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid)
                                      Buffers: shared hit=7668
                                      ->  Nested Loop Semi Join  (cost=0.98..18786.85 rows=1506 width=0) (actual time=0.039..9.262 rows=1001 loops=1)
                                            Buffers: shared hit=7668
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.55..559.11 rows=6277 width=32) (actual time=0.026..0.696 rows=2164 loops=1)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (entity_definition_id = '01a24205-fb0b-75ed-8500-e0a735ab9887'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=1175
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..2.89 rows=1 width=32) (actual time=0.004..0.004 rows=0 loops=2164)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (field_id = 'b8e0a1be-979e-4614-b796-a1d0ad0bb34e'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=6493
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..1000.87 rows=34 width=0) (never executed)
                          ->  Limit  (cost=0.86..1000.53 rows=34 width=4) (never executed)
                                ->  Result  (cost=0.86..1000.53 rows=34 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..1000.53 rows=34 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..380.47 rows=140 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (entity_definition_id = '01a24205-fb0b-75ed-8500-e0a735ab9887'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.42 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (field_id = 'b8e0a1be-979e-4614-b796-a1d0ad0bb34e'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..92.56 rows=3 width=0) (never executed)
                          ->  Limit  (cost=0.86..92.53 rows=3 width=4) (never executed)
                                ->  Result  (cost=0.86..92.53 rows=3 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..92.53 rows=3 width=0) (never executed)
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.42..39.03 rows=12 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (entity_definition_id = '01a24205-fb0b-75ed-8500-e0a735ab9887'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (field_id = 'b8e0a1be-979e-4614-b796-a1d0ad0bb34e'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 4"  (cost=36.84..45.05 rows=1 width=0) (never executed)
                          ->  Limit  (cost=36.84..45.04 rows=1 width=4) (never executed)
                                ->  Result  (cost=36.84..45.04 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid)
                                      ->  Nested Loop Semi Join  (cost=36.84..45.04 rows=1 width=0) (never executed)
                                            ->  Nested Loop  (cost=36.41..44.45 rows=1 width=48) (never executed)
                                                  ->  HashAggregate  (cost=35.98..35.99 rows=1 width=32) (never executed)
                                                        Group Key: acl_share.tenant_id, acl_share.record_id
                                                        ->  Bitmap Heap Scan on record_shares acl_share  (cost=21.48..35.98 rows=1 width=32) (never executed)
                                                              Recheck Cond: (((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              ->  BitmapOr  (cost=21.48..21.48 rows=4 width=0) (never executed)
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..17.18 rows=3 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=32) (never executed)
                                                        Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (id = acl_share.record_id))
                                                        Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a24205-fb0b-75ed-8500-e0a735ab9887'::uuid) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_3  (cost=0.42..0.56 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (field_id = 'b8e0a1be-979e-4614-b796-a1d0ad0bb34e'::uuid) AND (value = '3'::double precision) AND (record_id = r_3.id))
                                                  Heap Fetches: 0
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=4
Planning Time: 1.050 ms
Execution Time: 10.281 ms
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
Aggregate  (cost=13164.80..13164.81 rows=1 width=8) (actual time=13.346..13.356 rows=1 loops=1)
  Buffers: shared hit=7668
  ->  Limit  (cost=0.98..13152.29 rows=1001 width=4) (actual time=0.090..13.175 rows=1001 loops=1)
        Buffers: shared hit=7668
        ->  Result  (cost=0.98..13651.54 rows=1039 width=4) (actual time=0.089..13.005 rows=1001 loops=1)
              Buffers: shared hit=7668
              ->  Append  (cost=0.98..13641.15 rows=1039 width=0) (actual time=0.088..12.786 rows=1001 loops=1)
                    Buffers: shared hit=7668
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.98..12497.48 rows=1001 width=0) (actual time=0.087..12.598 rows=1001 loops=1)
                          Buffers: shared hit=7668
                          ->  Limit  (cost=0.98..12487.47 rows=1001 width=4) (actual time=0.085..12.385 rows=1001 loops=1)
                                Buffers: shared hit=7668
                                ->  Result  (cost=0.98..18786.85 rows=1506 width=4) (actual time=0.084..12.212 rows=1001 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid)
                                      Buffers: shared hit=7668
                                      ->  Nested Loop Semi Join  (cost=0.98..18786.85 rows=1506 width=0) (actual time=0.071..11.975 rows=1001 loops=1)
                                            Buffers: shared hit=7668
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.55..559.11 rows=6277 width=32) (actual time=0.047..0.959 rows=2164 loops=1)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (entity_definition_id = '01a24205-fb0b-75ed-8500-e0a735ab9887'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=1175
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..2.89 rows=1 width=32) (actual time=0.005..0.005 rows=0 loops=2164)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (field_id = 'b8e0a1be-979e-4614-b796-a1d0ad0bb34e'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=6493
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..1000.87 rows=34 width=0) (never executed)
                          ->  Limit  (cost=0.86..1000.53 rows=34 width=4) (never executed)
                                ->  Result  (cost=0.86..1000.53 rows=34 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..1000.53 rows=34 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..380.47 rows=140 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (entity_definition_id = '01a24205-fb0b-75ed-8500-e0a735ab9887'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.42 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (field_id = 'b8e0a1be-979e-4614-b796-a1d0ad0bb34e'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..92.56 rows=3 width=0) (never executed)
                          ->  Limit  (cost=0.86..92.53 rows=3 width=4) (never executed)
                                ->  Result  (cost=0.86..92.53 rows=3 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..92.53 rows=3 width=0) (never executed)
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.42..39.03 rows=12 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (entity_definition_id = '01a24205-fb0b-75ed-8500-e0a735ab9887'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (field_id = 'b8e0a1be-979e-4614-b796-a1d0ad0bb34e'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 4"  (cost=36.84..45.05 rows=1 width=0) (never executed)
                          ->  Limit  (cost=36.84..45.04 rows=1 width=4) (never executed)
                                ->  Result  (cost=36.84..45.04 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid)
                                      ->  Nested Loop Semi Join  (cost=36.84..45.04 rows=1 width=0) (never executed)
                                            ->  Nested Loop  (cost=36.41..44.45 rows=1 width=48) (never executed)
                                                  ->  HashAggregate  (cost=35.98..35.99 rows=1 width=32) (never executed)
                                                        Group Key: acl_share.tenant_id, acl_share.record_id
                                                        ->  Bitmap Heap Scan on record_shares acl_share  (cost=21.48..35.98 rows=1 width=32) (never executed)
                                                              Recheck Cond: (((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              ->  BitmapOr  (cost=21.48..21.48 rows=4 width=0) (never executed)
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..17.18 rows=3 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=32) (never executed)
                                                        Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (id = acl_share.record_id))
                                                        Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a24205-fb0b-75ed-8500-e0a735ab9887'::uuid) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_3  (cost=0.42..0.56 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (field_id = 'b8e0a1be-979e-4614-b796-a1d0ad0bb34e'::uuid) AND (value = '3'::double precision) AND (record_id = r_3.id))
                                                  Heap Fetches: 0
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=4
Planning Time: 3.317 ms
Execution Time: 13.576 ms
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
Aggregate  (cost=28143.92..28143.93 rows=1 width=8) (actual time=89.727..89.739 rows=1 loops=1)
  Buffers: shared hit=9216, temp written=516
  I/O Timings: temp write=3.553
  ->  Limit  (cost=26766.73..28131.41 rows=1001 width=4) (actual time=86.290..89.634 rows=1001 loops=1)
        Buffers: shared hit=9216, temp written=516
        I/O Timings: temp write=3.553
        ->  Result  (cost=26766.73..28135.50 rows=1004 width=4) (actual time=86.289..89.520 rows=1001 loops=1)
              Buffers: shared hit=9216, temp written=516
              I/O Timings: temp write=3.553
              ->  Append  (cost=26766.73..28125.46 rows=1004 width=0) (actual time=86.288..89.378 rows=1001 loops=1)
                    Buffers: shared hit=9216, temp written=516
                    I/O Timings: temp write=3.553
                    ->  Subquery Scan on "*SELECT* 1"  (cost=26766.73..27811.46 rows=1001 width=0) (actual time=86.286..89.235 rows=1001 loops=1)
                          Buffers: shared hit=9216, temp written=516
                          I/O Timings: temp write=3.553
                          ->  Limit  (cost=26766.73..27801.45 rows=1001 width=4) (actual time=86.285..89.123 rows=1001 loops=1)
                                Buffers: shared hit=9216, temp written=516
                                I/O Timings: temp write=3.553
                                ->  Result  (cost=26766.73..32810.70 rows=5847 width=4) (actual time=86.284..89.032 rows=1001 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid)
                                      Buffers: shared hit=9216, temp written=516
                                      I/O Timings: temp write=3.553
                                      ->  Hash Semi Join  (cost=26766.73..32810.70 rows=5847 width=0) (actual time=86.273..88.897 rows=1001 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=9216, temp written=516
                                            I/O Timings: temp write=3.553
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.55..5816.71 rows=50865 width=32) (actual time=0.042..1.055 rows=4044 loops=1)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (entity_definition_id = '01a24205-fb0b-75ed-8500-e0a735ab9887'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,e3dcdb1d-d2b5-4ca7-b72b-513a9b28711c}'::uuid[])))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=2070
                                            ->  Hash  (cost=25620.08..25620.08 rows=91687 width=32) (actual time=86.093..86.095 rows=155850 loops=1)
                                                  Buckets: 131072 (originally 131072)  Batches: 2 (originally 1)  Memory Usage: 7169kB
                                                  Buffers: shared hit=7146, temp written=494
                                                  I/O Timings: temp write=3.326
                                                  ->  Bitmap Heap Scan on rfv_num v  (cost=6941.56..25620.08 rows=91687 width=32) (actual time=11.727..43.270 rows=155850 loops=1)
                                                        Recheck Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (field_id = '990154a2-4381-4b80-a693-09f3d8a8b137'::uuid) AND (value = '3'::double precision))
                                                        Heap Blocks: exact=4546
                                                        Buffers: shared hit=7146
                                                        ->  Bitmap Index Scan on rfv_num_value  (cost=0.00..6918.64 rows=91687 width=0) (actual time=10.944..10.944 rows=155850 loops=1)
                                                              Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (field_id = '990154a2-4381-4b80-a693-09f3d8a8b137'::uuid) AND (value = '3'::double precision))
                                                              Buffers: shared hit=2600
                    ->  Subquery Scan on "*SELECT* 2"  (cost=1.11..148.98 rows=1 width=0) (never executed)
                          ->  Limit  (cost=1.11..148.97 rows=1 width=4) (never executed)
                                ->  Result  (cost=1.11..148.97 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid)
                                      ->  Nested Loop Semi Join  (cost=1.11..148.97 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.55..57.91 rows=12 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (entity_definition_id = '01a24205-fb0b-75ed-8500-e0a735ab9887'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = 'f98831e7-8c0c-42e8-b85b-d6a5eddc4bb9'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,e3dcdb1d-d2b5-4ca7-b72b-513a9b28711c}'::uuid[])))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.55..7.58 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (field_id = '990154a2-4381-4b80-a693-09f3d8a8b137'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=1.11..126.09 rows=1 width=0) (never executed)
                          ->  Limit  (cost=1.11..126.08 rows=1 width=4) (never executed)
                                ->  Result  (cost=1.11..126.08 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid)
                                      ->  Nested Loop Semi Join  (cost=1.11..126.08 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.55..48.19 rows=10 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (entity_definition_id = '01a24205-fb0b-75ed-8500-e0a735ab9887'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = 'f98831e7-8c0c-42e8-b85b-d6a5eddc4bb9'::uuid))
                                                  Filter: (((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,e3dcdb1d-d2b5-4ca7-b72b-513a9b28711c}'::uuid[]))) AND ((requester_id IS NULL) OR (requester_id <> 'f98831e7-8c0c-42e8-b85b-d6a5eddc4bb9'::uuid)))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.55..7.78 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (field_id = '990154a2-4381-4b80-a693-09f3d8a8b137'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 4"  (cost=24.79..33.91 rows=1 width=0) (never executed)
                          ->  Limit  (cost=24.79..33.90 rows=1 width=4) (never executed)
                                ->  Result  (cost=24.79..33.90 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid)
                                      ->  Nested Loop Semi Join  (cost=24.79..33.90 rows=1 width=0) (never executed)
                                            ->  Nested Loop  (cost=24.35..32.39 rows=1 width=48) (never executed)
                                                  ->  HashAggregate  (cost=23.92..23.93 rows=1 width=32) (never executed)
                                                        Group Key: acl_share.tenant_id, acl_share.record_id
                                                        ->  Bitmap Heap Scan on record_shares acl_share  (cost=12.89..23.92 rows=1 width=32) (never executed)
                                                              Recheck Cond: (((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (principal_id = 'f98831e7-8c0c-42e8-b85b-d6a5eddc4bb9'::uuid)) OR ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,e3dcdb1d-d2b5-4ca7-b72b-513a9b28711c}'::uuid[]))))
                                                              Filter: (((principal_kind = 'user'::text) AND (principal_id = 'f98831e7-8c0c-42e8-b85b-d6a5eddc4bb9'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,e3dcdb1d-d2b5-4ca7-b72b-513a9b28711c}'::uuid[]))))
                                                              ->  BitmapOr  (cost=12.89..12.89 rows=3 width=0) (never executed)
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (principal_id = 'f98831e7-8c0c-42e8-b85b-d6a5eddc4bb9'::uuid))
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..8.59 rows=2 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,e3dcdb1d-d2b5-4ca7-b72b-513a9b28711c}'::uuid[])))
                                                  ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=32) (never executed)
                                                        Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (id = acl_share.record_id))
                                                        Filter: (((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,e3dcdb1d-d2b5-4ca7-b72b-513a9b28711c}'::uuid[]))) AND ((requester_id IS NULL) OR (requester_id <> 'f98831e7-8c0c-42e8-b85b-d6a5eddc4bb9'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> 'f98831e7-8c0c-42e8-b85b-d6a5eddc4bb9'::uuid)) AND (entity_definition_id = '01a24205-fb0b-75ed-8500-e0a735ab9887'::uuid))
                                            ->  Index Scan using rfv_num_pkey on rfv_num v_3  (cost=0.43..1.49 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (record_id = r_3.id) AND (field_id = '990154a2-4381-4b80-a693-09f3d8a8b137'::uuid))
                                                  Filter: (value = '3'::double precision)
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=4
Planning Time: 1.490 ms
Execution Time: 91.189 ms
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
Aggregate  (cost=27564.32..27564.33 rows=1 width=8) (actual time=49.857..55.098 rows=1 loops=1)
  Buffers: shared hit=9305
  ->  Limit  (cost=26162.21..27551.81 rows=1001 width=4) (actual time=47.905..55.012 rows=1001 loops=1)
        Buffers: shared hit=9305
        ->  Result  (cost=26162.21..27555.97 rows=1004 width=4) (actual time=47.903..54.919 rows=1001 loops=1)
              Buffers: shared hit=9305
              ->  Append  (cost=26162.21..27545.93 rows=1004 width=0) (actual time=47.902..54.793 rows=1001 loops=1)
                    Buffers: shared hit=9305
                    ->  Subquery Scan on "*SELECT* 1"  (cost=26162.21..27231.93 rows=1001 width=0) (actual time=47.901..54.693 rows=1001 loops=1)
                          Buffers: shared hit=9305
                          ->  Limit  (cost=26162.21..27221.92 rows=1001 width=4) (actual time=47.900..54.583 rows=1001 loops=1)
                                Buffers: shared hit=9305
                                ->  Gather  (cost=26162.21..32352.14 rows=5847 width=4) (actual time=47.899..54.499 rows=1001 loops=1)
                                      Workers Planned: 2
                                      Workers Launched: 2
                                      Buffers: shared hit=9305
                                      ->  Result  (cost=25162.21..30767.44 rows=2436 width=4) (actual time=44.271..45.967 rows=675 loops=3)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid)
                                            Buffers: shared hit=9305
                                            ->  Parallel Hash Semi Join  (cost=25162.21..30767.44 rows=2436 width=0) (actual time=44.264..45.876 rows=675 loops=3)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=9305
                                                  ->  Parallel Index Only Scan using records_list_group on records r  (cost=0.55..5520.00 rows=21194 width=32) (actual time=0.104..0.844 rows=1371 loops=3)
                                                        Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (entity_definition_id = '01a24205-fb0b-75ed-8500-e0a735ab9887'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,e3dcdb1d-d2b5-4ca7-b72b-513a9b28711c}'::uuid[])))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=2101
                                                  ->  Parallel Hash  (cost=24684.11..24684.11 rows=38203 width=32) (actual time=43.712..43.713 rows=51950 loops=3)
                                                        Buckets: 262144 (originally 131072)  Batches: 1 (originally 1)  Memory Usage: 0kB
                                                        Buffers: shared hit=7146
                                                        ->  Parallel Bitmap Heap Scan on rfv_num v  (cost=6941.56..24684.11 rows=38203 width=32) (actual time=9.696..24.954 rows=51950 loops=3)
                                                              Recheck Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (field_id = '990154a2-4381-4b80-a693-09f3d8a8b137'::uuid) AND (value = '3'::double precision))
                                                              Heap Blocks: exact=1729
                                                              Buffers: shared hit=7146
                                                              ->  Bitmap Index Scan on rfv_num_value  (cost=0.00..6918.64 rows=91687 width=0) (actual time=11.484..11.484 rows=155850 loops=1)
                                                                    Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (field_id = '990154a2-4381-4b80-a693-09f3d8a8b137'::uuid) AND (value = '3'::double precision))
                                                                    Buffers: shared hit=2600
                    ->  Subquery Scan on "*SELECT* 2"  (cost=1.11..148.98 rows=1 width=0) (never executed)
                          ->  Limit  (cost=1.11..148.97 rows=1 width=4) (never executed)
                                ->  Result  (cost=1.11..148.97 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid)
                                      ->  Nested Loop Semi Join  (cost=1.11..148.97 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.55..57.91 rows=12 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (entity_definition_id = '01a24205-fb0b-75ed-8500-e0a735ab9887'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = 'f98831e7-8c0c-42e8-b85b-d6a5eddc4bb9'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,e3dcdb1d-d2b5-4ca7-b72b-513a9b28711c}'::uuid[])))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.55..7.58 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (field_id = '990154a2-4381-4b80-a693-09f3d8a8b137'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=1.11..126.09 rows=1 width=0) (never executed)
                          ->  Limit  (cost=1.11..126.08 rows=1 width=4) (never executed)
                                ->  Result  (cost=1.11..126.08 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid)
                                      ->  Nested Loop Semi Join  (cost=1.11..126.08 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.55..48.19 rows=10 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (entity_definition_id = '01a24205-fb0b-75ed-8500-e0a735ab9887'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = 'f98831e7-8c0c-42e8-b85b-d6a5eddc4bb9'::uuid))
                                                  Filter: (((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,e3dcdb1d-d2b5-4ca7-b72b-513a9b28711c}'::uuid[]))) AND ((requester_id IS NULL) OR (requester_id <> 'f98831e7-8c0c-42e8-b85b-d6a5eddc4bb9'::uuid)))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.55..7.78 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (field_id = '990154a2-4381-4b80-a693-09f3d8a8b137'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 4"  (cost=24.79..33.91 rows=1 width=0) (never executed)
                          ->  Limit  (cost=24.79..33.90 rows=1 width=4) (never executed)
                                ->  Result  (cost=24.79..33.90 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid)
                                      ->  Nested Loop Semi Join  (cost=24.79..33.90 rows=1 width=0) (never executed)
                                            ->  Nested Loop  (cost=24.35..32.39 rows=1 width=48) (never executed)
                                                  ->  HashAggregate  (cost=23.92..23.93 rows=1 width=32) (never executed)
                                                        Group Key: acl_share.tenant_id, acl_share.record_id
                                                        ->  Bitmap Heap Scan on record_shares acl_share  (cost=12.89..23.92 rows=1 width=32) (never executed)
                                                              Recheck Cond: (((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (principal_id = 'f98831e7-8c0c-42e8-b85b-d6a5eddc4bb9'::uuid)) OR ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,e3dcdb1d-d2b5-4ca7-b72b-513a9b28711c}'::uuid[]))))
                                                              Filter: (((principal_kind = 'user'::text) AND (principal_id = 'f98831e7-8c0c-42e8-b85b-d6a5eddc4bb9'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,e3dcdb1d-d2b5-4ca7-b72b-513a9b28711c}'::uuid[]))))
                                                              ->  BitmapOr  (cost=12.89..12.89 rows=3 width=0) (never executed)
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (principal_id = 'f98831e7-8c0c-42e8-b85b-d6a5eddc4bb9'::uuid))
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..8.59 rows=2 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,e3dcdb1d-d2b5-4ca7-b72b-513a9b28711c}'::uuid[])))
                                                  ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=32) (never executed)
                                                        Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (id = acl_share.record_id))
                                                        Filter: (((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,e3dcdb1d-d2b5-4ca7-b72b-513a9b28711c}'::uuid[]))) AND ((requester_id IS NULL) OR (requester_id <> 'f98831e7-8c0c-42e8-b85b-d6a5eddc4bb9'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> 'f98831e7-8c0c-42e8-b85b-d6a5eddc4bb9'::uuid)) AND (entity_definition_id = '01a24205-fb0b-75ed-8500-e0a735ab9887'::uuid))
                                            ->  Index Scan using rfv_num_pkey on rfv_num v_3  (cost=0.43..1.49 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '06fc1824-d4af-4499-9fa1-7826ef3b2951'::uuid) AND (record_id = r_3.id) AND (field_id = '990154a2-4381-4b80-a693-09f3d8a8b137'::uuid))
                                                  Filter: (value = '3'::double precision)
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=4
Planning Time: 2.202 ms
Execution Time: 55.251 ms
```
