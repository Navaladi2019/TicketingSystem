# TICK-747 list plans (one run per cell, as nava_app)

### text eq 2%, ACL

```sql
SELECT x.tenant_id, x.id, x.entity_definition_id, d.key, x.version, x.schema_version, x.number, x.state,
       x.requester_id, x.assignee_id, x.assignment_group_id, x.org_unit_id, x.created_by, x.created_at, x.updated_at,
       x.data, x.causation_origin_id, coalesce(x.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false),
       x.sort_key::text FROM (
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::text COLLATE "C") AND (((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $10)
UNION ALL
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::text COLLATE "C") AND (((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $10)
UNION ALL
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::text COLLATE "C") AND (((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $10)
UNION ALL
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::text COLLATE "C") AND ((EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $6::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($7::uuid[]))))) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $10)
ORDER BY sort_key DESC NULLS FIRST, id DESC LIMIT $10
) x
JOIN entity_definitions d ON d.tenant_id = x.tenant_id AND d.id = x.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = x.tenant_id AND g.id = x.assignment_group_id
ORDER BY x.sort_key DESC NULLS FIRST, x.id DESC
```

```
Nested Loop Left Join  (cost=22408.28..23474.85 rows=1 width=1450) (actual time=35.693..35.980 rows=51 loops=1)
  Buffers: shared hit=25714
  ->  Nested Loop  (cost=22407.98..23466.52 rows=1 width=1415) (actual time=35.675..35.841 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=25561
        ->  Subquery Scan on x  (cost=22407.70..23458.21 rows=1 width=1408) (actual time=35.662..35.739 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=25408
              ->  Limit  (cost=22407.70..23457.06 rows=51 width=1408) (actual time=35.660..35.705 rows=51 loops=1)
                    Buffers: shared hit=25408
                    ->  Merge Append  (cost=22407.70..23518.79 rows=54 width=1408) (actual time=35.659..35.698 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=25408
                          ->  Limit  (cost=22360.05..22360.17 rows=51 width=1408) (actual time=34.682..34.700 rows=51 loops=1)
                                Buffers: shared hit=24599
                                ->  Sort  (cost=22360.05..22360.21 rows=67 width=1408) (actual time=34.681..34.694 rows=51 loops=1)
                                      Sort Key: r.updated_at DESC, r.id DESC
                                      Sort Method: top-N heapsort  Memory: 127kB
                                      Buffers: shared hit=24599
                                      ->  Result  (cost=737.37..22358.01 rows=67 width=1408) (actual time=3.439..34.177 rows=493 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                            Buffers: shared hit=24599
                                            ->  Hash Semi Join  (cost=737.37..22358.01 rows=67 width=1400) (actual time=3.435..34.020 rows=493 loops=1)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=24599
                                                  ->  Index Scan using records_list_group on records r  (cost=0.55..21603.46 rows=6439 width=1400) (actual time=0.024..26.623 rows=24118 loops=1)
                                                        Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                        Buffers: shared hit=24492
                                                  ->  Hash  (cost=628.14..628.14 rows=8693 width=32) (actual time=3.319..3.320 rows=7980 loops=1)
                                                        Buckets: 16384  Batches: 1  Memory Usage: 627kB
                                                        Buffers: shared hit=107
                                                        ->  Index Only Scan Backward using rfv_text_value on rfv_text v  (cost=0.55..628.14 rows=8693 width=32) (actual time=0.022..1.746 rows=7980 loops=1)
                                                              Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = 'f0fefe28-d2df-4efb-bfdc-c6344d6a2fae'::uuid) AND (value = 'v2'::text COLLATE "C"))
                                                              Heap Fetches: 0
                                                              Buffers: shared hit=107
                          ->  Limit  (cost=1.11..1008.42 rows=1 width=1408) (actual time=0.542..0.543 rows=1 loops=1)
                                Buffers: shared hit=461
                                ->  Result  (cost=1.11..1008.42 rows=1 width=1408) (actual time=0.540..0.541 rows=1 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Buffers: shared hit=461
                                      ->  Nested Loop Semi Join  (cost=1.11..1008.42 rows=1 width=1400) (actual time=0.528..0.529 rows=1 loops=1)
                                            Buffers: shared hit=461
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.55..439.56 rows=124 width=1400) (actual time=0.029..0.150 rows=90 loops=1)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  Rows Removed by Filter: 5
                                                  Buffers: shared hit=100
                                            ->  Index Only Scan using rfv_text_value on rfv_text v_1  (cost=0.55..4.58 rows=1 width=32) (actual time=0.004..0.004 rows=0 loops=90)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = 'f0fefe28-d2df-4efb-bfdc-c6344d6a2fae'::uuid) AND (value = 'v2'::text COLLATE "C") AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=361
                          ->  Limit  (cost=0.99..103.83 rows=1 width=1408) (actual time=0.328..0.329 rows=0 loops=1)
                                Buffers: shared hit=311
                                ->  Result  (cost=0.99..103.83 rows=1 width=1408) (actual time=0.327..0.327 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Buffers: shared hit=311
                                      ->  Nested Loop Semi Join  (cost=0.99..103.83 rows=1 width=1400) (actual time=0.322..0.322 rows=0 loops=1)
                                            Buffers: shared hit=311
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.42..48.77 rows=12 width=1400) (actual time=0.017..0.097 rows=61 loops=1)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                  Rows Removed by Filter: 3
                                                  Buffers: shared hit=67
                                            ->  Index Only Scan using rfv_text_value on rfv_text v_2  (cost=0.55..4.58 rows=1 width=32) (actual time=0.003..0.003 rows=0 loops=61)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = 'f0fefe28-d2df-4efb-bfdc-c6344d6a2fae'::uuid) AND (value = 'v2'::text COLLATE "C") AND (record_id = r_2.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=244
                          ->  Limit  (cost=45.51..45.51 rows=1 width=1408) (actual time=0.101..0.104 rows=0 loops=1)
                                Buffers: shared hit=37
                                ->  Sort  (cost=45.51..45.51 rows=1 width=1408) (actual time=0.101..0.103 rows=0 loops=1)
                                      Sort Key: r_3.updated_at DESC, r_3.id DESC
                                      Sort Method: quicksort  Memory: 25kB
                                      Buffers: shared hit=37
                                      ->  Result  (cost=36.97..45.50 rows=1 width=1408) (actual time=0.089..0.091 rows=0 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                            Buffers: shared hit=37
                                            ->  Nested Loop Semi Join  (cost=36.97..45.50 rows=1 width=1400) (actual time=0.087..0.089 rows=0 loops=1)
                                                  Buffers: shared hit=37
                                                  ->  Nested Loop  (cost=36.41..44.45 rows=1 width=1416) (actual time=0.056..0.070 rows=3 loops=1)
                                                        Buffers: shared hit=25
                                                        ->  HashAggregate  (cost=35.98..35.99 rows=1 width=32) (actual time=0.041..0.043 rows=3 loops=1)
                                                              Group Key: acl_share.tenant_id, acl_share.record_id
                                                              Batches: 1  Memory Usage: 24kB
                                                              Buffers: shared hit=13
                                                              ->  Bitmap Heap Scan on record_shares acl_share  (cost=21.48..35.98 rows=1 width=32) (actual time=0.030..0.034 rows=3 loops=1)
                                                                    Recheck Cond: (((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                                    Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                                    Heap Blocks: exact=3
                                                                    Buffers: shared hit=13
                                                                    ->  BitmapOr  (cost=21.48..21.48 rows=4 width=0) (actual time=0.023..0.024 rows=0 loops=1)
                                                                          Buffers: shared hit=10
                                                                          ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (actual time=0.011..0.012 rows=3 loops=1)
                                                                                Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                                                Buffers: shared hit=2
                                                                          ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..17.18 rows=3 width=0) (actual time=0.011..0.011 rows=0 loops=1)
                                                                                Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                                                Buffers: shared hit=8
                                                        ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=1400) (actual time=0.007..0.007 rows=1 loops=3)
                                                              Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (id = acl_share.record_id))
                                                              Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              Buffers: shared hit=12
                                                  ->  Index Only Scan using rfv_text_value on rfv_text v_3  (cost=0.55..1.02 rows=1 width=32) (actual time=0.006..0.006 rows=0 loops=3)
                                                        Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = 'f0fefe28-d2df-4efb-bfdc-c6344d6a2fae'::uuid) AND (value = 'v2'::text COLLATE "C") AND (record_id = r_3.id))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=12
        ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.28..8.30 rows=1 width=39) (actual time=0.001..0.001 rows=1 loops=51)
              Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=153
  ->  Index Scan using groups_live_key on groups g  (cost=0.30..8.32 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=153
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=4
Planning Time: 3.545 ms
Execution Time: 36.182 ms
```

### text eq 2%, ACL

```sql
SELECT count(*) FROM (SELECT 1 FROM ((SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::text COLLATE "C") AND (((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::text COLLATE "C") AND (((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::text COLLATE "C") AND (((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::text COLLATE "C") AND ((EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $6::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($7::uuid[]))))) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid))) LIMIT 1001)) u LIMIT 1001) c
```

```
Aggregate  (cost=2478.11..2478.12 rows=1 width=8) (actual time=25.998..26.010 rows=1 loops=1)
  Buffers: shared hit=18596
  ->  Limit  (cost=737.37..2477.24 rows=70 width=4) (actual time=5.867..25.898 rows=499 loops=1)
        Buffers: shared hit=18596
        ->  Result  (cost=737.37..2477.24 rows=70 width=4) (actual time=5.865..25.790 rows=499 loops=1)
              Buffers: shared hit=18596
              ->  Append  (cost=737.37..2476.54 rows=70 width=0) (actual time=5.864..25.647 rows=499 loops=1)
                    Buffers: shared hit=18596
                    ->  Subquery Scan on "*SELECT* 1"  (cost=737.37..1318.41 rows=67 width=0) (actual time=5.862..22.241 rows=493 loops=1)
                          Buffers: shared hit=15787
                          ->  Limit  (cost=737.37..1317.74 rows=67 width=4) (actual time=5.861..22.116 rows=493 loops=1)
                                Buffers: shared hit=15787
                                ->  Result  (cost=737.37..1317.74 rows=67 width=4) (actual time=5.859..22.015 rows=493 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Buffers: shared hit=15787
                                      ->  Hash Semi Join  (cost=737.37..1317.74 rows=67 width=0) (actual time=5.844..21.879 rows=493 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=15787
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.55..563.19 rows=6439 width=32) (actual time=0.039..10.734 rows=24118 loops=1)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=15681
                                            ->  Hash  (cost=628.14..628.14 rows=8693 width=32) (actual time=5.735..5.736 rows=7980 loops=1)
                                                  Buckets: 16384  Batches: 1  Memory Usage: 627kB
                                                  Buffers: shared hit=106
                                                  ->  Index Only Scan using rfv_text_value on rfv_text v  (cost=0.55..628.14 rows=8693 width=32) (actual time=0.037..3.129 rows=7980 loops=1)
                                                        Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = 'f0fefe28-d2df-4efb-bfdc-c6344d6a2fae'::uuid) AND (value = 'v2'::text COLLATE "C"))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=106
                    ->  Subquery Scan on "*SELECT* 2"  (cost=1.11..1008.43 rows=1 width=0) (actual time=0.708..2.886 rows=6 loops=1)
                          Buffers: shared hit=2461
                          ->  Limit  (cost=1.11..1008.42 rows=1 width=4) (actual time=0.706..2.882 rows=6 loops=1)
                                Buffers: shared hit=2461
                                ->  Result  (cost=1.11..1008.42 rows=1 width=4) (actual time=0.703..2.878 rows=6 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Buffers: shared hit=2461
                                      ->  Nested Loop Semi Join  (cost=1.11..1008.42 rows=1 width=0) (actual time=0.687..2.861 rows=6 loops=1)
                                            Buffers: shared hit=2461
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.55..439.56 rows=124 width=32) (actual time=0.031..0.854 rows=484 loops=1)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  Rows Removed by Filter: 29
                                                  Buffers: shared hit=524
                                            ->  Index Only Scan using rfv_text_value on rfv_text v_1  (cost=0.55..4.58 rows=1 width=32) (actual time=0.004..0.004 rows=0 loops=484)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = 'f0fefe28-d2df-4efb-bfdc-c6344d6a2fae'::uuid) AND (value = 'v2'::text COLLATE "C") AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=1937
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.99..103.84 rows=1 width=0) (actual time=0.310..0.311 rows=0 loops=1)
                          Buffers: shared hit=311
                          ->  Limit  (cost=0.99..103.83 rows=1 width=4) (actual time=0.309..0.310 rows=0 loops=1)
                                Buffers: shared hit=311
                                ->  Result  (cost=0.99..103.83 rows=1 width=4) (actual time=0.308..0.308 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Buffers: shared hit=311
                                      ->  Nested Loop Semi Join  (cost=0.99..103.83 rows=1 width=0) (actual time=0.301..0.301 rows=0 loops=1)
                                            Buffers: shared hit=311
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.42..48.77 rows=12 width=32) (actual time=0.019..0.097 rows=61 loops=1)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                  Rows Removed by Filter: 3
                                                  Buffers: shared hit=67
                                            ->  Index Only Scan using rfv_text_value on rfv_text v_2  (cost=0.55..4.58 rows=1 width=32) (actual time=0.003..0.003 rows=0 loops=61)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = 'f0fefe28-d2df-4efb-bfdc-c6344d6a2fae'::uuid) AND (value = 'v2'::text COLLATE "C") AND (record_id = r_2.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=244
                    ->  Subquery Scan on "*SELECT* 4"  (cost=36.97..45.51 rows=1 width=0) (actual time=0.088..0.091 rows=0 loops=1)
                          Buffers: shared hit=37
                          ->  Limit  (cost=36.97..45.50 rows=1 width=4) (actual time=0.087..0.090 rows=0 loops=1)
                                Buffers: shared hit=37
                                ->  Result  (cost=36.97..45.50 rows=1 width=4) (actual time=0.086..0.089 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Buffers: shared hit=37
                                      ->  Nested Loop Semi Join  (cost=36.97..45.50 rows=1 width=0) (actual time=0.084..0.086 rows=0 loops=1)
                                            Buffers: shared hit=37
                                            ->  Nested Loop  (cost=36.41..44.45 rows=1 width=48) (actual time=0.055..0.071 rows=3 loops=1)
                                                  Buffers: shared hit=25
                                                  ->  HashAggregate  (cost=35.98..35.99 rows=1 width=32) (actual time=0.042..0.045 rows=3 loops=1)
                                                        Group Key: acl_share.tenant_id, acl_share.record_id
                                                        Batches: 1  Memory Usage: 24kB
                                                        Buffers: shared hit=13
                                                        ->  Bitmap Heap Scan on record_shares acl_share  (cost=21.48..35.98 rows=1 width=32) (actual time=0.030..0.035 rows=3 loops=1)
                                                              Recheck Cond: (((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              Heap Blocks: exact=3
                                                              Buffers: shared hit=13
                                                              ->  BitmapOr  (cost=21.48..21.48 rows=4 width=0) (actual time=0.022..0.023 rows=0 loops=1)
                                                                    Buffers: shared hit=10
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (actual time=0.009..0.010 rows=3 loops=1)
                                                                          Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                                          Buffers: shared hit=2
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..17.18 rows=3 width=0) (actual time=0.011..0.011 rows=0 loops=1)
                                                                          Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                                          Buffers: shared hit=8
                                                  ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=32) (actual time=0.007..0.007 rows=1 loops=3)
                                                        Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (id = acl_share.record_id))
                                                        Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                        Buffers: shared hit=12
                                            ->  Index Only Scan using rfv_text_value on rfv_text v_3  (cost=0.55..1.02 rows=1 width=32) (actual time=0.004..0.004 rows=0 loops=3)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = 'f0fefe28-d2df-4efb-bfdc-c6344d6a2fae'::uuid) AND (value = 'v2'::text COLLATE "C") AND (record_id = r_3.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=12
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=4
Planning Time: 3.590 ms
Execution Time: 26.227 ms
```

### text eq 2%, no ACL

```sql
SELECT r.tenant_id, r.id, r.entity_definition_id, d.key, r.version, r.schema_version, r.number, r.state,
       r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
       r.data, r.causation_origin_id, coalesce(r.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false),
       r.updated_at::text FROM records r
JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = r.tenant_id AND g.id = r.assignment_group_id
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $7::uuid AND v.value = $8::text COLLATE "C") ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $9
```

```
Limit  (cost=1097.32..1097.45 rows=51 width=1442) (actual time=48.765..48.780 rows=51 loops=1)
  Buffers: shared hit=32084
  ->  Sort  (cost=1097.32..1102.62 rows=2117 width=1442) (actual time=48.764..48.774 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 211kB
        Buffers: shared hit=32084
        ->  Result  (cost=817.01..1026.70 rows=2117 width=1442) (actual time=4.118..43.955 rows=7980 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
              Buffers: shared hit=32084
              ->  Hash Left Join  (cost=817.01..1010.82 rows=2117 width=1415) (actual time=4.107..40.085 rows=7980 loops=1)
                    Hash Cond: (r.assignment_group_id = g.id)
                    Buffers: shared hit=32084
                    ->  Nested Loop  (cost=672.31..860.56 rows=2117 width=1407) (actual time=3.999..37.334 rows=7980 loops=1)
                          Buffers: shared hit=32030
                          ->  Nested Loop  (cost=671.88..853.32 rows=1 width=71) (actual time=3.982..6.693 rows=7980 loops=1)
                                Buffers: shared hit=110
                                ->  Index Scan using entity_definitions_number_prefix_key on entity_definitions d  (cost=0.27..8.29 rows=1 width=39) (actual time=0.018..0.021 rows=1 loops=1)
                                      Index Cond: (tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Filter: (id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid)
                                      Buffers: shared hit=3
                                ->  HashAggregate  (cost=671.61..758.32 rows=8671 width=32) (actual time=3.962..5.520 rows=7980 loops=1)
                                      Group Key: v.tenant_id, v.record_id
                                      Batches: 1  Memory Usage: 1169kB
                                      Buffers: shared hit=107
                                      ->  Index Only Scan Backward using rfv_text_value on rfv_text v  (cost=0.55..628.14 rows=8693 width=32) (actual time=0.022..1.579 rows=7980 loops=1)
                                            Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = 'f0fefe28-d2df-4efb-bfdc-c6344d6a2fae'::uuid) AND (value = 'v2'::text COLLATE "C"))
                                            Heap Fetches: 0
                                            Buffers: shared hit=107
                          ->  Index Scan using records_pkey on records r  (cost=0.42..6.72 rows=1 width=1400) (actual time=0.003..0.003 rows=1 loops=7980)
                                Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (id = v.record_id))
                                Filter: (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid)
                                Buffers: shared hit=31920
                    ->  Hash  (cost=144.03..144.03 rows=53 width=40) (actual time=0.102..0.103 rows=53 loops=1)
                          Buckets: 1024  Batches: 1  Memory Usage: 12kB
                          Buffers: shared hit=54
                          ->  Result  (cost=4.71..144.03 rows=53 width=40) (actual time=0.022..0.093 rows=53 loops=1)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                Buffers: shared hit=54
                                ->  Bitmap Heap Scan on groups g  (cost=4.71..144.03 rows=53 width=40) (actual time=0.018..0.082 rows=53 loops=1)
                                      Recheck Cond: (tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Heap Blocks: exact=52
                                      Buffers: shared hit=54
                                      ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.68 rows=53 width=0) (actual time=0.008..0.009 rows=53 loops=1)
                                            Index Cond: (tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                            Buffers: shared hit=2
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=1
Planning Time: 1.037 ms
Execution Time: 48.900 ms
```

### text eq 2%, no ACL

```sql
SELECT count(*) FROM (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $7::uuid AND v.value = $8::text COLLATE "C") LIMIT 1001) c
```

```
Aggregate  (cost=7683.74..7683.75 rows=1 width=8) (actual time=16.983..16.985 rows=1 loops=1)
  Buffers: shared hit=32784
  ->  Limit  (cost=737.25..7671.23 rows=1001 width=4) (actual time=2.505..16.901 rows=1001 loops=1)
        Buffers: shared hit=32784
        ->  Result  (cost=737.25..15401.83 rows=2117 width=4) (actual time=2.504..16.811 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
              Buffers: shared hit=32784
              ->  Hash Semi Join  (cost=737.25..15401.83 rows=2117 width=0) (actual time=2.500..16.691 rows=1001 loops=1)
                    Hash Cond: (r.id = v.record_id)
                    Buffers: shared hit=32784
                    ->  Index Only Scan using records_list_created on records r  (cost=0.42..14106.22 rows=202890 width=32) (actual time=0.013..9.424 rows=50496 loops=1)
                          Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid))
                          Heap Fetches: 0
                          Buffers: shared hit=32678
                    ->  Hash  (cost=628.14..628.14 rows=8693 width=32) (actual time=2.426..2.426 rows=7980 loops=1)
                          Buckets: 16384  Batches: 1  Memory Usage: 627kB
                          Buffers: shared hit=106
                          ->  Index Only Scan using rfv_text_value on rfv_text v  (cost=0.55..628.14 rows=8693 width=32) (actual time=0.015..1.369 rows=7980 loops=1)
                                Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = 'f0fefe28-d2df-4efb-bfdc-c6344d6a2fae'::uuid) AND (value = 'v2'::text COLLATE "C"))
                                Heap Fetches: 0
                                Buffers: shared hit=106
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=1
Planning Time: 0.372 ms
Execution Time: 17.015 ms
```

### text in (2 values) 40%, ACL

```sql
SELECT x.tenant_id, x.id, x.entity_definition_id, d.key, x.version, x.schema_version, x.number, x.state,
       x.requester_id, x.assignee_id, x.assignment_group_id, x.org_unit_id, x.created_by, x.created_at, x.updated_at,
       x.data, x.causation_origin_id, coalesce(x.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false),
       x.sort_key::text FROM (
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = ANY($9::text[])) AND (((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $10)
UNION ALL
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = ANY($9::text[])) AND (((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $10)
UNION ALL
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = ANY($9::text[])) AND (((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $10)
UNION ALL
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = ANY($9::text[])) AND ((EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $6::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($7::uuid[]))))) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $10)
ORDER BY sort_key DESC NULLS FIRST, id DESC LIMIT $10
) x
JOIN entity_definitions d ON d.tenant_id = x.tenant_id AND d.id = x.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = x.tenant_id AND g.id = x.assignment_group_id
ORDER BY x.sort_key DESC NULLS FIRST, x.id DESC
```

```
Nested Loop Left Join  (cost=49.09..13518.17 rows=1 width=1450) (actual time=0.497..4.834 rows=51 loops=1)
  Buffers: shared hit=2916
  ->  Nested Loop  (cost=48.79..13509.84 rows=1 width=1415) (actual time=0.474..4.624 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=2763
        ->  Subquery Scan on x  (cost=48.51..13501.52 rows=1 width=1408) (actual time=0.459..4.472 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=2610
              ->  Limit  (cost=48.51..13500.38 rows=51 width=1408) (actual time=0.456..4.414 rows=51 loops=1)
                    Buffers: shared hit=2610
                    ->  Merge Append  (cost=48.51..20885.72 rows=79 width=1408) (actual time=0.455..4.403 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=2610
                          ->  Limit  (cost=0.86..19199.49 rows=51 width=1408) (actual time=0.170..4.043 rows=50 loops=1)
                                Buffers: shared hit=2505
                                ->  Result  (cost=0.86..479589.99 rows=1274 width=1408) (actual time=0.170..4.033 rows=50 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Buffers: shared hit=2505
                                      ->  Nested Loop Semi Join  (cost=0.86..479589.99 rows=1274 width=1400) (actual time=0.164..4.006 rows=50 loops=1)
                                            Buffers: shared hit=2505
                                            ->  Index Scan using records_list_updated on records r  (cost=0.42..432927.94 rows=6439 width=1400) (actual time=0.088..3.020 rows=130 loops=1)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid))
                                                  Filter: ((assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  Rows Removed by Filter: 1826
                                                  Buffers: shared hit=1985
                                            ->  Index Scan using rfv_text_pkey on rfv_text v  (cost=0.43..7.24 rows=1 width=32) (actual time=0.007..0.007 rows=0 loops=130)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (record_id = r.id) AND (field_id = '78bd6aa7-cc28-4117-b23c-088c9cf69224'::uuid))
                                                  Filter: (value = ANY ('{p40a,p40b}'::text[]))
                                                  Rows Removed by Filter: 1
                                                  Buffers: shared hit=520
                          ->  Limit  (cost=0.99..1488.92 rows=25 width=1408) (actual time=0.039..0.086 rows=2 loops=1)
                                Buffers: shared hit=29
                                ->  Result  (cost=0.99..1488.92 rows=25 width=1408) (actual time=0.039..0.085 rows=2 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Buffers: shared hit=29
                                      ->  Nested Loop Semi Join  (cost=0.99..1488.92 rows=25 width=1400) (actual time=0.036..0.081 rows=2 loops=1)
                                            Buffers: shared hit=29
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.55..439.56 rows=124 width=1400) (actual time=0.019..0.027 rows=5 loops=1)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  Buffers: shared hit=9
                                            ->  Index Scan using rfv_text_pkey on rfv_text v_1  (cost=0.43..8.45 rows=1 width=32) (actual time=0.009..0.009 rows=0 loops=5)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (record_id = r_1.id) AND (field_id = '78bd6aa7-cc28-4117-b23c-088c9cf69224'::uuid))
                                                  Filter: (value = ANY ('{p40a,p40b}'::text[]))
                                                  Rows Removed by Filter: 1
                                                  Buffers: shared hit=20
                          ->  Limit  (cost=0.86..150.33 rows=2 width=1408) (actual time=0.111..0.115 rows=1 loops=1)
                                Buffers: shared hit=39
                                ->  Result  (cost=0.86..150.33 rows=2 width=1408) (actual time=0.111..0.113 rows=1 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Buffers: shared hit=39
                                      ->  Nested Loop Semi Join  (cost=0.86..150.33 rows=2 width=1400) (actual time=0.108..0.110 rows=1 loops=1)
                                            Buffers: shared hit=39
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.42..48.77 rows=12 width=1400) (actual time=0.020..0.036 rows=7 loops=1)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                  Rows Removed by Filter: 1
                                                  Buffers: shared hit=11
                                            ->  Index Scan using rfv_text_pkey on rfv_text v_2  (cost=0.43..8.45 rows=1 width=32) (actual time=0.010..0.010 rows=0 loops=7)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (record_id = r_2.id) AND (field_id = '78bd6aa7-cc28-4117-b23c-088c9cf69224'::uuid))
                                                  Filter: (value = ANY ('{p40a,p40b}'::text[]))
                                                  Rows Removed by Filter: 1
                                                  Buffers: shared hit=28
                          ->  Limit  (cost=45.75..45.75 rows=1 width=1408) (actual time=0.131..0.137 rows=1 loops=1)
                                Buffers: shared hit=37
                                ->  Sort  (cost=45.75..45.75 rows=1 width=1408) (actual time=0.131..0.136 rows=1 loops=1)
                                      Sort Key: r_3.updated_at DESC, r_3.id DESC
                                      Sort Method: quicksort  Memory: 31kB
                                      Buffers: shared hit=37
                                      ->  Result  (cost=36.85..45.74 rows=1 width=1408) (actual time=0.079..0.122 rows=3 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                            Buffers: shared hit=37
                                            ->  Nested Loop Semi Join  (cost=36.85..45.74 rows=1 width=1400) (actual time=0.077..0.118 rows=3 loops=1)
                                                  Buffers: shared hit=37
                                                  ->  Nested Loop  (cost=36.41..44.45 rows=1 width=1416) (actual time=0.060..0.082 rows=3 loops=1)
                                                        Buffers: shared hit=25
                                                        ->  HashAggregate  (cost=35.98..35.99 rows=1 width=32) (actual time=0.045..0.048 rows=3 loops=1)
                                                              Group Key: acl_share.tenant_id, acl_share.record_id
                                                              Batches: 1  Memory Usage: 24kB
                                                              Buffers: shared hit=13
                                                              ->  Bitmap Heap Scan on record_shares acl_share  (cost=21.48..35.98 rows=1 width=32) (actual time=0.033..0.039 rows=3 loops=1)
                                                                    Recheck Cond: (((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                                    Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                                    Heap Blocks: exact=3
                                                                    Buffers: shared hit=13
                                                                    ->  BitmapOr  (cost=21.48..21.48 rows=4 width=0) (actual time=0.027..0.028 rows=0 loops=1)
                                                                          Buffers: shared hit=10
                                                                          ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (actual time=0.014..0.014 rows=3 loops=1)
                                                                                Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                                                Buffers: shared hit=2
                                                                          ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..17.18 rows=3 width=0) (actual time=0.012..0.012 rows=0 loops=1)
                                                                                Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                                                Buffers: shared hit=8
                                                        ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=1400) (actual time=0.010..0.010 rows=1 loops=3)
                                                              Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (id = acl_share.record_id))
                                                              Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              Buffers: shared hit=12
                                                  ->  Index Scan using rfv_text_pkey on rfv_text v_3  (cost=0.43..1.26 rows=1 width=32) (actual time=0.011..0.011 rows=1 loops=3)
                                                        Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (record_id = r_3.id) AND (field_id = '78bd6aa7-cc28-4117-b23c-088c9cf69224'::uuid))
                                                        Filter: (value = ANY ('{p40a,p40b}'::text[]))
                                                        Buffers: shared hit=12
        ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.28..8.30 rows=1 width=39) (actual time=0.001..0.001 rows=1 loops=51)
              Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=153
  ->  Index Scan using groups_live_key on groups g  (cost=0.30..8.32 rows=1 width=40) (actual time=0.002..0.002 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=153
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=4
Planning Time: 3.458 ms
Execution Time: 5.176 ms
```

### text in (2 values) 40%, ACL

```sql
SELECT count(*) FROM (SELECT 1 FROM ((SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = ANY($9::text[])) AND (((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = ANY($9::text[])) AND (((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = ANY($9::text[])) AND (((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = ANY($9::text[])) AND ((EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $6::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($7::uuid[]))))) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid))) LIMIT 1001)) u LIMIT 1001) c
```

```
Aggregate  (cost=17756.05..17756.06 rows=1 width=8) (actual time=90.543..90.554 rows=1 loops=1)
  Buffers: shared hit=5127, temp written=526
  I/O Timings: temp write=3.802
  ->  Limit  (cost=14693.40..17743.54 rows=1001 width=4) (actual time=85.998..90.426 rows=1001 loops=1)
        Buffers: shared hit=5127, temp written=526
        I/O Timings: temp write=3.802
        ->  Result  (cost=14693.40..17828.86 rows=1029 width=4) (actual time=85.997..90.291 rows=1001 loops=1)
              Buffers: shared hit=5127, temp written=526
              I/O Timings: temp write=3.802
              ->  Append  (cost=14693.40..17818.57 rows=1029 width=0) (actual time=85.996..90.116 rows=1001 loops=1)
                    Buffers: shared hit=5127, temp written=526
                    I/O Timings: temp write=3.802
                    ->  Subquery Scan on "*SELECT* 1"  (cost=14693.40..16128.15 rows=1001 width=0) (actual time=85.995..89.973 rows=1001 loops=1)
                          Buffers: shared hit=5127, temp written=526
                          I/O Timings: temp write=3.802
                          ->  Limit  (cost=14693.40..16118.14 rows=1001 width=4) (actual time=85.994..89.824 rows=1001 loops=1)
                                Buffers: shared hit=5127, temp written=526
                                I/O Timings: temp write=3.802
                                ->  Result  (cost=14693.40..16506.71 rows=1274 width=4) (actual time=85.993..89.714 rows=1001 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Buffers: shared hit=5127, temp written=526
                                      I/O Timings: temp write=3.802
                                      ->  Hash Semi Join  (cost=14693.40..16506.71 rows=1274 width=0) (actual time=85.982..89.536 rows=1001 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=5127, temp written=526
                                            I/O Timings: temp write=3.802
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.55..563.19 rows=6439 width=32) (actual time=0.026..1.686 rows=4791 loops=1)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=3117
                                            ->  Hash  (cost=11503.50..11503.50 rows=164907 width=32) (actual time=85.763..85.765 rows=160142 loops=1)
                                                  Buckets: 131072  Batches: 2  Memory Usage: 6000kB
                                                  Buffers: shared hit=2010, temp written=511
                                                  I/O Timings: temp write=3.661
                                                  ->  Index Only Scan using rfv_text_value on rfv_text v  (cost=0.55..11503.50 rows=164907 width=32) (actual time=0.032..39.458 rows=160142 loops=1)
                                                        Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = '78bd6aa7-cc28-4117-b23c-088c9cf69224'::uuid) AND (value = ANY ('{p40a,p40b}'::text[])))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=2010
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.99..1489.17 rows=25 width=0) (never executed)
                          ->  Limit  (cost=0.99..1488.92 rows=25 width=4) (never executed)
                                ->  Result  (cost=0.99..1488.92 rows=25 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.99..1488.92 rows=25 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.55..439.56 rows=124 width=32) (never executed)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                            ->  Index Scan using rfv_text_pkey on rfv_text v_1  (cost=0.43..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (record_id = r_1.id) AND (field_id = '78bd6aa7-cc28-4117-b23c-088c9cf69224'::uuid))
                                                  Filter: (value = ANY ('{p40a,p40b}'::text[]))
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..150.35 rows=2 width=0) (never executed)
                          ->  Limit  (cost=0.86..150.33 rows=2 width=4) (never executed)
                                ->  Result  (cost=0.86..150.33 rows=2 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..150.33 rows=2 width=0) (never executed)
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.42..48.77 rows=12 width=32) (never executed)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                            ->  Index Scan using rfv_text_pkey on rfv_text v_2  (cost=0.43..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (record_id = r_2.id) AND (field_id = '78bd6aa7-cc28-4117-b23c-088c9cf69224'::uuid))
                                                  Filter: (value = ANY ('{p40a,p40b}'::text[]))
                    ->  Subquery Scan on "*SELECT* 4"  (cost=36.85..45.75 rows=1 width=0) (never executed)
                          ->  Limit  (cost=36.85..45.74 rows=1 width=4) (never executed)
                                ->  Result  (cost=36.85..45.74 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      ->  Nested Loop Semi Join  (cost=36.85..45.74 rows=1 width=0) (never executed)
                                            ->  Nested Loop  (cost=36.41..44.45 rows=1 width=48) (never executed)
                                                  ->  HashAggregate  (cost=35.98..35.99 rows=1 width=32) (never executed)
                                                        Group Key: acl_share.tenant_id, acl_share.record_id
                                                        ->  Bitmap Heap Scan on record_shares acl_share  (cost=21.48..35.98 rows=1 width=32) (never executed)
                                                              Recheck Cond: (((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              ->  BitmapOr  (cost=21.48..21.48 rows=4 width=0) (never executed)
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..17.18 rows=3 width=0) (never executed)
                                                                          Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=32) (never executed)
                                                        Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (id = acl_share.record_id))
                                                        Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                            ->  Index Scan using rfv_text_pkey on rfv_text v_3  (cost=0.43..1.26 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (record_id = r_3.id) AND (field_id = '78bd6aa7-cc28-4117-b23c-088c9cf69224'::uuid))
                                                  Filter: (value = ANY ('{p40a,p40b}'::text[]))
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=4
Planning Time: 2.401 ms
Execution Time: 91.668 ms
```

### text in (2 values) 40%, no ACL

```sql
SELECT r.tenant_id, r.id, r.entity_definition_id, d.key, r.version, r.schema_version, r.number, r.state,
       r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
       r.data, r.causation_origin_id, coalesce(r.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false),
       r.updated_at::text FROM records r
JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = r.tenant_id AND g.id = r.assignment_group_id
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $7::uuid AND v.value = ANY($8::text[])) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $9
```

```
Limit  (cost=1.43..868.50 rows=51 width=1442) (actual time=0.091..1.096 rows=51 loops=1)
  Buffers: shared hit=681
  ->  Result  (cost=1.43..682674.99 rows=40154 width=1442) (actual time=0.090..1.087 rows=51 loops=1)
        One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
        Buffers: shared hit=681
        ->  Nested Loop Left Join  (cost=1.43..682373.83 rows=40154 width=1415) (actual time=0.078..1.044 rows=51 loops=1)
              Buffers: shared hit=681
              ->  Nested Loop  (cost=1.12..669248.97 rows=40154 width=1407) (actual time=0.065..0.846 rows=51 loops=1)
                    Buffers: shared hit=528
                    ->  Nested Loop Semi Join  (cost=0.85..668738.75 rows=40154 width=1400) (actual time=0.055..0.804 rows=51 loops=1)
                          Buffers: shared hit=525
                          ->  Index Scan using records_list_updated on records r  (cost=0.42..431913.49 rows=202890 width=1400) (actual time=0.022..0.187 rows=104 loops=1)
                                Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid))
                                Buffers: shared hit=109
                          ->  Index Scan using rfv_text_pkey on rfv_text v  (cost=0.43..1.17 rows=1 width=32) (actual time=0.005..0.005 rows=0 loops=104)
                                Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (record_id = r.id) AND (field_id = '78bd6aa7-cc28-4117-b23c-088c9cf69224'::uuid))
                                Filter: (value = ANY ('{p40a,p40b}'::text[]))
                                Rows Removed by Filter: 1
                                Buffers: shared hit=416
                    ->  Materialize  (cost=0.27..8.30 rows=1 width=39) (actual time=0.000..0.000 rows=1 loops=51)
                          Buffers: shared hit=3
                          ->  Index Scan using entity_definitions_number_prefix_key on entity_definitions d  (cost=0.27..8.29 rows=1 width=39) (actual time=0.007..0.008 rows=1 loops=1)
                                Index Cond: (tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                Filter: (id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid)
                                Buffers: shared hit=3
              ->  Result  (cost=0.29..0.32 rows=1 width=40) (actual time=0.003..0.003 rows=1 loops=51)
                    One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                    Buffers: shared hit=153
                    ->  Index Scan using groups_pkey on groups g  (cost=0.29..0.32 rows=1 width=40) (actual time=0.002..0.002 rows=1 loops=51)
                          Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (id = r.assignment_group_id))
                          Buffers: shared hit=153
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=1
Planning Time: 0.877 ms
Execution Time: 1.157 ms
```

### text in (2 values) 40%, no ACL

```sql
SELECT count(*) FROM (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $7::uuid AND v.value = ANY($8::text[])) LIMIT 1001) c
```

```
Aggregate  (cost=6309.40..6309.41 rows=1 width=8) (actual time=11.972..11.975 rows=1 loops=1)
  Buffers: shared hit=11007
  ->  Limit  (cost=0.86..6296.89 rows=1001 width=4) (actual time=0.059..11.839 rows=1001 loops=1)
        Buffers: shared hit=11007
        ->  Result  (cost=0.86..252558.86 rows=40154 width=4) (actual time=0.058..11.662 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
              Buffers: shared hit=11007
              ->  Nested Loop Semi Join  (cost=0.86..252558.86 rows=40154 width=0) (actual time=0.053..11.498 rows=1001 loops=1)
                    Buffers: shared hit=11007
                    ->  Index Only Scan using records_list_created on records r  (cost=0.42..14106.22 rows=202890 width=32) (actual time=0.018..0.696 rows=2372 loops=1)
                          Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid))
                          Heap Fetches: 0
                          Buffers: shared hit=1519
                    ->  Index Scan using rfv_text_pkey on rfv_text v  (cost=0.43..1.17 rows=1 width=32) (actual time=0.004..0.004 rows=0 loops=2372)
                          Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (record_id = r.id) AND (field_id = '78bd6aa7-cc28-4117-b23c-088c9cf69224'::uuid))
                          Filter: (value = ANY ('{p40a,p40b}'::text[]))
                          Rows Removed by Filter: 1
                          Buffers: shared hit=9488
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=1
Planning Time: 0.475 ms
Execution Time: 12.010 ms
```

### text in (2 values) 0.25%, ACL

```sql
SELECT x.tenant_id, x.id, x.entity_definition_id, d.key, x.version, x.schema_version, x.number, x.state,
       x.requester_id, x.assignee_id, x.assignment_group_id, x.org_unit_id, x.created_by, x.created_at, x.updated_at,
       x.data, x.causation_origin_id, coalesce(x.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false),
       x.sort_key::text FROM (
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = ANY($9::text[])) AND (((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $10)
UNION ALL
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = ANY($9::text[])) AND (((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $10)
UNION ALL
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = ANY($9::text[])) AND (((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $10)
UNION ALL
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = ANY($9::text[])) AND ((EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $6::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($7::uuid[]))))) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $10)
ORDER BY sort_key DESC NULLS FIRST, id DESC LIMIT $10
) x
JOIN entity_definitions d ON d.tenant_id = x.tenant_id AND d.id = x.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = x.tenant_id AND g.id = x.assignment_group_id
ORDER BY x.sort_key DESC NULLS FIRST, x.id DESC
```

```
Nested Loop Left Join  (cost=10026.03..10192.05 rows=1 width=1450) (actual time=6.516..6.745 rows=51 loops=1)
  Buffers: shared hit=5068
  ->  Nested Loop  (cost=10025.73..10183.71 rows=1 width=1415) (actual time=6.502..6.632 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=4915
        ->  Subquery Scan on x  (cost=10025.45..10175.40 rows=1 width=1408) (actual time=6.492..6.550 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=4762
              ->  Limit  (cost=10025.45..10175.13 rows=12 width=1408) (actual time=6.490..6.523 rows=51 loops=1)
                    Buffers: shared hit=4762
                    ->  Merge Append  (cost=10025.45..10175.13 rows=12 width=1408) (actual time=6.489..6.518 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=4762
                          ->  Limit  (cost=9433.54..9433.56 rows=9 width=1408) (actual time=5.069..5.081 rows=51 loops=1)
                                Buffers: shared hit=3869
                                ->  Sort  (cost=9433.54..9433.56 rows=9 width=1408) (actual time=5.068..5.077 rows=51 loops=1)
                                      Sort Key: r.updated_at DESC, r.id DESC
                                      Sort Method: quicksort  Memory: 167kB
                                      Buffers: shared hit=3869
                                      ->  Result  (cost=97.17..9433.39 rows=9 width=1408) (actual time=0.617..5.000 rows=71 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                            Buffers: shared hit=3869
                                            ->  Nested Loop  (cost=97.17..9433.39 rows=9 width=1400) (actual time=0.612..4.977 rows=71 loops=1)
                                                  Buffers: shared hit=3869
                                                  ->  HashAggregate  (cost=96.73..108.23 rows=1150 width=32) (actual time=0.459..0.626 rows=962 loops=1)
                                                        Group Key: v.tenant_id, v.record_id
                                                        Batches: 1  Memory Usage: 193kB
                                                        Buffers: shared hit=21
                                                        ->  Index Only Scan using rfv_text_value on rfv_text v  (cost=0.55..90.98 rows=1150 width=32) (actual time=0.034..0.204 rows=962 loops=1)
                                                              Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = '78bd6aa7-cc28-4117-b23c-088c9cf69224'::uuid) AND (value = ANY ('{p025a,p025b}'::text[])))
                                                              Heap Fetches: 0
                                                              Buffers: shared hit=21
                                                  ->  Index Scan using records_pkey on records r  (cost=0.42..8.11 rows=1 width=1400) (actual time=0.004..0.004 rows=0 loops=962)
                                                        Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (id = v.record_id))
                                                        Filter: ((assignment_group_id IS NOT NULL) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                        Rows Removed by Filter: 1
                                                        Buffers: shared hit=3848
                          ->  Limit  (cost=545.26..545.27 rows=1 width=1408) (actual time=0.947..0.948 rows=1 loops=1)
                                Buffers: shared hit=545
                                ->  Sort  (cost=545.26..545.27 rows=1 width=1408) (actual time=0.946..0.947 rows=1 loops=1)
                                      Sort Key: r_1.updated_at DESC, r_1.id DESC
                                      Sort Method: quicksort  Memory: 27kB
                                      Buffers: shared hit=545
                                      ->  Result  (cost=105.92..545.25 rows=1 width=1408) (actual time=0.874..0.942 rows=1 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                            Buffers: shared hit=545
                                            ->  Hash Semi Join  (cost=105.92..545.25 rows=1 width=1400) (actual time=0.869..0.937 rows=1 loops=1)
                                                  Hash Cond: (r_1.id = v_1.record_id)
                                                  Buffers: shared hit=545
                                                  ->  Index Scan using records_list_requester on records r_1  (cost=0.55..439.56 rows=124 width=1400) (actual time=0.011..0.596 rows=484 loops=1)
                                                        Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                        Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                        Rows Removed by Filter: 29
                                                        Buffers: shared hit=524
                                                  ->  Hash  (cost=90.98..90.98 rows=1150 width=32) (actual time=0.292..0.292 rows=962 loops=1)
                                                        Buckets: 2048  Batches: 1  Memory Usage: 77kB
                                                        Buffers: shared hit=21
                                                        ->  Index Only Scan using rfv_text_value on rfv_text v_1  (cost=0.55..90.98 rows=1150 width=32) (actual time=0.017..0.169 rows=962 loops=1)
                                                              Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = '78bd6aa7-cc28-4117-b23c-088c9cf69224'::uuid) AND (value = ANY ('{p025a,p025b}'::text[])))
                                                              Heap Fetches: 0
                                                              Buffers: shared hit=21
                          ->  Limit  (cost=0.86..150.33 rows=1 width=1408) (actual time=0.390..0.391 rows=0 loops=1)
                                Buffers: shared hit=311
                                ->  Result  (cost=0.86..150.33 rows=1 width=1408) (actual time=0.389..0.390 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Buffers: shared hit=311
                                      ->  Nested Loop Semi Join  (cost=0.86..150.33 rows=1 width=1400) (actual time=0.386..0.387 rows=0 loops=1)
                                            Buffers: shared hit=311
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.42..48.77 rows=12 width=1400) (actual time=0.013..0.081 rows=61 loops=1)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                  Rows Removed by Filter: 3
                                                  Buffers: shared hit=67
                                            ->  Index Scan using rfv_text_pkey on rfv_text v_2  (cost=0.43..8.45 rows=1 width=32) (actual time=0.005..0.005 rows=0 loops=61)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (record_id = r_2.id) AND (field_id = '78bd6aa7-cc28-4117-b23c-088c9cf69224'::uuid))
                                                  Filter: (value = ANY ('{p025a,p025b}'::text[]))
                                                  Rows Removed by Filter: 1
                                                  Buffers: shared hit=244
                          ->  Limit  (cost=45.75..45.75 rows=1 width=1408) (actual time=0.079..0.081 rows=0 loops=1)
                                Buffers: shared hit=37
                                ->  Sort  (cost=45.75..45.75 rows=1 width=1408) (actual time=0.079..0.080 rows=0 loops=1)
                                      Sort Key: r_3.updated_at DESC, r_3.id DESC
                                      Sort Method: quicksort  Memory: 25kB
                                      Buffers: shared hit=37
                                      ->  Result  (cost=36.85..45.74 rows=1 width=1408) (actual time=0.073..0.074 rows=0 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                            Buffers: shared hit=37
                                            ->  Nested Loop Semi Join  (cost=36.85..45.74 rows=1 width=1400) (actual time=0.071..0.072 rows=0 loops=1)
                                                  Buffers: shared hit=37
                                                  ->  Nested Loop  (cost=36.41..44.45 rows=1 width=1416) (actual time=0.042..0.053 rows=3 loops=1)
                                                        Buffers: shared hit=25
                                                        ->  HashAggregate  (cost=35.98..35.99 rows=1 width=32) (actual time=0.031..0.033 rows=3 loops=1)
                                                              Group Key: acl_share.tenant_id, acl_share.record_id
                                                              Batches: 1  Memory Usage: 24kB
                                                              Buffers: shared hit=13
                                                              ->  Bitmap Heap Scan on record_shares acl_share  (cost=21.48..35.98 rows=1 width=32) (actual time=0.025..0.028 rows=3 loops=1)
                                                                    Recheck Cond: (((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                                    Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                                    Heap Blocks: exact=3
                                                                    Buffers: shared hit=13
                                                                    ->  BitmapOr  (cost=21.48..21.48 rows=4 width=0) (actual time=0.019..0.020 rows=0 loops=1)
                                                                          Buffers: shared hit=10
                                                                          ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (actual time=0.010..0.010 rows=3 loops=1)
                                                                                Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                                                Buffers: shared hit=2
                                                                          ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..17.18 rows=3 width=0) (actual time=0.008..0.008 rows=0 loops=1)
                                                                                Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                                                Buffers: shared hit=8
                                                        ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=1400) (actual time=0.006..0.006 rows=1 loops=3)
                                                              Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (id = acl_share.record_id))
                                                              Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              Buffers: shared hit=12
                                                  ->  Index Scan using rfv_text_pkey on rfv_text v_3  (cost=0.43..1.26 rows=1 width=32) (actual time=0.006..0.006 rows=0 loops=3)
                                                        Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (record_id = r_3.id) AND (field_id = '78bd6aa7-cc28-4117-b23c-088c9cf69224'::uuid))
                                                        Filter: (value = ANY ('{p025a,p025b}'::text[]))
                                                        Rows Removed by Filter: 1
                                                        Buffers: shared hit=12
        ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.28..8.30 rows=1 width=39) (actual time=0.001..0.001 rows=1 loops=51)
              Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=153
  ->  Index Scan using groups_live_key on groups g  (cost=0.30..8.32 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=153
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=4
Planning Time: 3.224 ms
Execution Time: 6.969 ms
```

### text in (2 values) 0.25%, ACL

```sql
SELECT count(*) FROM (SELECT 1 FROM ((SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = ANY($9::text[])) AND (((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = ANY($9::text[])) AND (((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = ANY($9::text[])) AND (((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = ANY($9::text[])) AND ((EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $6::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($7::uuid[]))))) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid))) LIMIT 1001)) u LIMIT 1001) c
```

```
Aggregate  (cost=1427.34..1427.35 rows=1 width=8) (actual time=8.682..8.692 rows=1 loops=1)
  Buffers: shared hit=16595
  ->  Limit  (cost=105.92..1427.19 rows=12 width=4) (actual time=0.402..8.680 rows=72 loops=1)
        Buffers: shared hit=16595
        ->  Result  (cost=105.92..1427.19 rows=12 width=4) (actual time=0.401..8.671 rows=72 loops=1)
              Buffers: shared hit=16595
              ->  Append  (cost=105.92..1427.07 rows=12 width=0) (actual time=0.401..8.658 rows=72 loops=1)
                    Buffers: shared hit=16595
                    ->  Subquery Scan on "*SELECT* 1"  (cost=105.92..685.66 rows=9 width=0) (actual time=0.400..7.289 rows=71 loops=1)
                          Buffers: shared hit=15702
                          ->  Limit  (cost=105.92..685.57 rows=9 width=4) (actual time=0.400..7.278 rows=71 loops=1)
                                Buffers: shared hit=15702
                                ->  Result  (cost=105.92..685.57 rows=9 width=4) (actual time=0.399..7.270 rows=71 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Buffers: shared hit=15702
                                      ->  Hash Semi Join  (cost=105.92..685.57 rows=9 width=0) (actual time=0.394..7.254 rows=71 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=15702
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.55..563.19 rows=6439 width=32) (actual time=0.042..4.919 rows=24118 loops=1)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=15681
                                            ->  Hash  (cost=90.98..90.98 rows=1150 width=32) (actual time=0.296..0.297 rows=962 loops=1)
                                                  Buckets: 2048  Batches: 1  Memory Usage: 77kB
                                                  Buffers: shared hit=21
                                                  ->  Index Only Scan using rfv_text_value on rfv_text v  (cost=0.55..90.98 rows=1150 width=32) (actual time=0.021..0.175 rows=962 loops=1)
                                                        Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = '78bd6aa7-cc28-4117-b23c-088c9cf69224'::uuid) AND (value = ANY ('{p025a,p025b}'::text[])))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=21
                    ->  Subquery Scan on "*SELECT* 2"  (cost=105.92..545.26 rows=1 width=0) (actual time=0.846..0.896 rows=1 loops=1)
                          Buffers: shared hit=545
                          ->  Limit  (cost=105.92..545.25 rows=1 width=4) (actual time=0.845..0.895 rows=1 loops=1)
                                Buffers: shared hit=545
                                ->  Result  (cost=105.92..545.25 rows=1 width=4) (actual time=0.844..0.893 rows=1 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Buffers: shared hit=545
                                      ->  Hash Semi Join  (cost=105.92..545.25 rows=1 width=0) (actual time=0.837..0.886 rows=1 loops=1)
                                            Hash Cond: (r_1.id = v_1.record_id)
                                            Buffers: shared hit=545
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.55..439.56 rows=124 width=32) (actual time=0.015..0.554 rows=484 loops=1)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  Rows Removed by Filter: 29
                                                  Buffers: shared hit=524
                                            ->  Hash  (cost=90.98..90.98 rows=1150 width=32) (actual time=0.283..0.283 rows=962 loops=1)
                                                  Buckets: 2048  Batches: 1  Memory Usage: 77kB
                                                  Buffers: shared hit=21
                                                  ->  Index Only Scan using rfv_text_value on rfv_text v_1  (cost=0.55..90.98 rows=1150 width=32) (actual time=0.016..0.163 rows=962 loops=1)
                                                        Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = '78bd6aa7-cc28-4117-b23c-088c9cf69224'::uuid) AND (value = ANY ('{p025a,p025b}'::text[])))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=21
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..150.34 rows=1 width=0) (actual time=0.389..0.391 rows=0 loops=1)
                          Buffers: shared hit=311
                          ->  Limit  (cost=0.86..150.33 rows=1 width=4) (actual time=0.388..0.390 rows=0 loops=1)
                                Buffers: shared hit=311
                                ->  Result  (cost=0.86..150.33 rows=1 width=4) (actual time=0.388..0.389 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Buffers: shared hit=311
                                      ->  Nested Loop Semi Join  (cost=0.86..150.33 rows=1 width=0) (actual time=0.383..0.384 rows=0 loops=1)
                                            Buffers: shared hit=311
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.42..48.77 rows=12 width=32) (actual time=0.012..0.077 rows=61 loops=1)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                  Rows Removed by Filter: 3
                                                  Buffers: shared hit=67
                                            ->  Index Scan using rfv_text_pkey on rfv_text v_2  (cost=0.43..8.45 rows=1 width=32) (actual time=0.005..0.005 rows=0 loops=61)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (record_id = r_2.id) AND (field_id = '78bd6aa7-cc28-4117-b23c-088c9cf69224'::uuid))
                                                  Filter: (value = ANY ('{p025a,p025b}'::text[]))
                                                  Rows Removed by Filter: 1
                                                  Buffers: shared hit=244
                    ->  Subquery Scan on "*SELECT* 4"  (cost=36.85..45.75 rows=1 width=0) (actual time=0.068..0.070 rows=0 loops=1)
                          Buffers: shared hit=37
                          ->  Limit  (cost=36.85..45.74 rows=1 width=4) (actual time=0.067..0.069 rows=0 loops=1)
                                Buffers: shared hit=37
                                ->  Result  (cost=36.85..45.74 rows=1 width=4) (actual time=0.067..0.068 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Buffers: shared hit=37
                                      ->  Nested Loop Semi Join  (cost=36.85..45.74 rows=1 width=0) (actual time=0.064..0.066 rows=0 loops=1)
                                            Buffers: shared hit=37
                                            ->  Nested Loop  (cost=36.41..44.45 rows=1 width=48) (actual time=0.039..0.050 rows=3 loops=1)
                                                  Buffers: shared hit=25
                                                  ->  HashAggregate  (cost=35.98..35.99 rows=1 width=32) (actual time=0.031..0.032 rows=3 loops=1)
                                                        Group Key: acl_share.tenant_id, acl_share.record_id
                                                        Batches: 1  Memory Usage: 24kB
                                                        Buffers: shared hit=13
                                                        ->  Bitmap Heap Scan on record_shares acl_share  (cost=21.48..35.98 rows=1 width=32) (actual time=0.022..0.025 rows=3 loops=1)
                                                              Recheck Cond: (((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              Heap Blocks: exact=3
                                                              Buffers: shared hit=13
                                                              ->  BitmapOr  (cost=21.48..21.48 rows=4 width=0) (actual time=0.015..0.016 rows=0 loops=1)
                                                                    Buffers: shared hit=10
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (actual time=0.007..0.007 rows=3 loops=1)
                                                                          Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                                          Buffers: shared hit=2
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..17.18 rows=3 width=0) (actual time=0.007..0.007 rows=0 loops=1)
                                                                          Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                                          Buffers: shared hit=8
                                                  ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=32) (actual time=0.005..0.005 rows=1 loops=3)
                                                        Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (id = acl_share.record_id))
                                                        Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                        Buffers: shared hit=12
                                            ->  Index Scan using rfv_text_pkey on rfv_text v_3  (cost=0.43..1.26 rows=1 width=32) (actual time=0.005..0.005 rows=0 loops=3)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (record_id = r_3.id) AND (field_id = '78bd6aa7-cc28-4117-b23c-088c9cf69224'::uuid))
                                                  Filter: (value = ANY ('{p025a,p025b}'::text[]))
                                                  Rows Removed by Filter: 1
                                                  Buffers: shared hit=12
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=4
Planning Time: 2.078 ms
Execution Time: 8.793 ms
```

### text in (2 values) 0.25%, no ACL

```sql
SELECT r.tenant_id, r.id, r.entity_definition_id, d.key, r.version, r.schema_version, r.number, r.state,
       r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
       r.data, r.causation_origin_id, coalesce(r.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false),
       r.updated_at::text FROM records r
JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = r.tenant_id AND g.id = r.assignment_group_id
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $7::uuid AND v.value = ANY($8::text[])) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $9
```

```
Limit  (cost=239.19..239.32 rows=51 width=1442) (actual time=18.278..18.308 rows=51 loops=1)
  Buffers: shared hit=6758
  ->  Sort  (cost=239.19..239.89 rows=280 width=1442) (actual time=18.275..18.295 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 207kB
        Buffers: shared hit=6758
        ->  Result  (cost=97.73..229.85 rows=280 width=1442) (actual time=0.933..16.947 rows=962 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
              Buffers: shared hit=6758
              ->  Nested Loop Left Join  (cost=97.73..227.75 rows=280 width=1415) (actual time=0.910..15.809 rows=962 loops=1)
                    Buffers: shared hit=6758
                    ->  Nested Loop  (cost=97.43..136.21 rows=280 width=1407) (actual time=0.891..10.653 rows=962 loops=1)
                          Buffers: shared hit=3872
                          ->  Nested Loop  (cost=97.00..128.02 rows=1 width=71) (actual time=0.867..1.614 rows=962 loops=1)
                                Buffers: shared hit=24
                                ->  Index Scan using entity_definitions_number_prefix_key on entity_definitions d  (cost=0.27..8.29 rows=1 width=39) (actual time=0.028..0.032 rows=1 loops=1)
                                      Index Cond: (tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Filter: (id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid)
                                      Buffers: shared hit=3
                                ->  HashAggregate  (cost=96.73..108.23 rows=1150 width=32) (actual time=0.836..1.262 rows=962 loops=1)
                                      Group Key: v.tenant_id, v.record_id
                                      Batches: 1  Memory Usage: 193kB
                                      Buffers: shared hit=21
                                      ->  Index Only Scan using rfv_text_value on rfv_text v  (cost=0.55..90.98 rows=1150 width=32) (actual time=0.047..0.350 rows=962 loops=1)
                                            Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = '78bd6aa7-cc28-4117-b23c-088c9cf69224'::uuid) AND (value = ANY ('{p025a,p025b}'::text[])))
                                            Heap Fetches: 0
                                            Buffers: shared hit=21
                          ->  Index Scan using records_pkey on records r  (cost=0.42..8.10 rows=1 width=1400) (actual time=0.008..0.008 rows=1 loops=962)
                                Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (id = v.record_id))
                                Filter: (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid)
                                Buffers: shared hit=3848
                    ->  Result  (cost=0.29..0.32 rows=1 width=40) (actual time=0.004..0.004 rows=1 loops=962)
                          One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                          Buffers: shared hit=2886
                          ->  Index Scan using groups_pkey on groups g  (cost=0.29..0.32 rows=1 width=40) (actual time=0.003..0.003 rows=1 loops=962)
                                Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (id = r.assignment_group_id))
                                Buffers: shared hit=2886
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=1
Planning Time: 1.666 ms
Execution Time: 18.460 ms
```

### text in (2 values) 0.25%, no ACL

```sql
SELECT count(*) FROM (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $7::uuid AND v.value = ANY($8::text[])) LIMIT 1001) c
```

```
Aggregate  (cost=9426.66..9426.67 rows=1 width=8) (actual time=9.560..9.564 rows=1 loops=1)
  Buffers: shared hit=3869
  ->  Limit  (cost=97.17..9423.16 rows=280 width=4) (actual time=0.945..9.258 rows=962 loops=1)
        Buffers: shared hit=3869
        ->  Result  (cost=97.17..9423.16 rows=280 width=4) (actual time=0.943..9.026 rows=962 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
              Buffers: shared hit=3869
              ->  Nested Loop  (cost=97.17..9423.16 rows=280 width=0) (actual time=0.932..8.750 rows=962 loops=1)
                    Buffers: shared hit=3869
                    ->  HashAggregate  (cost=96.73..108.23 rows=1150 width=32) (actual time=0.904..1.272 rows=962 loops=1)
                          Group Key: v.tenant_id, v.record_id
                          Batches: 1  Memory Usage: 193kB
                          Buffers: shared hit=21
                          ->  Index Only Scan using rfv_text_value on rfv_text v  (cost=0.55..90.98 rows=1150 width=32) (actual time=0.055..0.418 rows=962 loops=1)
                                Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = '78bd6aa7-cc28-4117-b23c-088c9cf69224'::uuid) AND (value = ANY ('{p025a,p025b}'::text[])))
                                Heap Fetches: 0
                                Buffers: shared hit=21
                    ->  Index Scan using records_pkey on records r  (cost=0.42..8.10 rows=1 width=32) (actual time=0.007..0.007 rows=1 loops=962)
                          Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (id = v.record_id))
                          Filter: (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid)
                          Buffers: shared hit=3848
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=1
Planning Time: 0.891 ms
Execution Time: 9.656 ms
```

### bool eq 0.25%, ACL

```sql
SELECT x.tenant_id, x.id, x.entity_definition_id, d.key, x.version, x.schema_version, x.number, x.state,
       x.requester_id, x.assignee_id, x.assignment_group_id, x.org_unit_id, x.created_by, x.created_at, x.updated_at,
       x.data, x.causation_origin_id, coalesce(x.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false),
       x.sort_key::text FROM (
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_bool v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::boolean) AND (((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $10)
UNION ALL
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_bool v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::boolean) AND (((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $10)
UNION ALL
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_bool v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::boolean) AND (((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $10)
UNION ALL
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_bool v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::boolean) AND ((EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $6::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($7::uuid[]))))) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $10)
ORDER BY sort_key DESC NULLS FIRST, id DESC LIMIT $10
) x
JOIN entity_definitions d ON d.tenant_id = x.tenant_id AND d.id = x.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = x.tenant_id AND g.id = x.assignment_group_id
ORDER BY x.sort_key DESC NULLS FIRST, x.id DESC
```

```
Nested Loop Left Join  (cost=8127.84..8247.18 rows=1 width=1450) (actual time=6.519..6.808 rows=51 loops=1)
  Buffers: shared hit=4892
  ->  Nested Loop  (cost=8127.54..8238.85 rows=1 width=1415) (actual time=6.502..6.665 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=4739
        ->  Subquery Scan on x  (cost=8127.26..8230.53 rows=1 width=1408) (actual time=6.491..6.563 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=4586
              ->  Limit  (cost=8127.26..8230.31 rows=10 width=1408) (actual time=6.488..6.529 rows=51 loops=1)
                    Buffers: shared hit=4586
                    ->  Merge Append  (cost=8127.26..8230.31 rows=10 width=1408) (actual time=6.487..6.523 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=4586
                          ->  Limit  (cost=7559.83..7559.85 rows=7 width=1408) (actual time=5.037..5.053 rows=50 loops=1)
                                Buffers: shared hit=3697
                                ->  Sort  (cost=7559.83..7559.85 rows=7 width=1408) (actual time=5.036..5.047 rows=50 loops=1)
                                      Sort Key: r.updated_at DESC, r.id DESC
                                      Sort Method: quicksort  Memory: 151kB
                                      Buffers: shared hit=3697
                                      ->  Result  (cost=74.13..7559.74 rows=7 width=1408) (actual time=0.533..4.904 rows=63 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                            Buffers: shared hit=3697
                                            ->  Nested Loop  (cost=74.13..7559.74 rows=7 width=1400) (actual time=0.528..4.879 rows=63 loops=1)
                                                  Buffers: shared hit=3697
                                                  ->  HashAggregate  (cost=73.69..82.83 rows=914 width=32) (actual time=0.440..0.588 rows=920 loops=1)
                                                        Group Key: v.tenant_id, v.record_id
                                                        Batches: 1  Memory Usage: 169kB
                                                        Buffers: shared hit=17
                                                        ->  Index Only Scan Backward using rfv_bool_value on rfv_bool v  (cost=0.56..69.12 rows=914 width=32) (actual time=0.036..0.169 rows=920 loops=1)
                                                              Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = 'f0ca5687-199f-41ce-afc7-5923437200e7'::uuid) AND (value = true))
                                                              Heap Fetches: 0
                                                              Buffers: shared hit=17
                                                  ->  Index Scan using records_pkey on records r  (cost=0.42..8.18 rows=1 width=1400) (actual time=0.004..0.004 rows=0 loops=920)
                                                        Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (id = v.record_id))
                                                        Filter: ((assignment_group_id IS NOT NULL) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                        Rows Removed by Filter: 1
                                                        Buffers: shared hit=3680
                          ->  Limit  (cost=520.45..520.46 rows=1 width=1408) (actual time=1.091..1.093 rows=1 loops=1)
                                Buffers: shared hit=541
                                ->  Sort  (cost=520.45..520.46 rows=1 width=1408) (actual time=1.090..1.091 rows=1 loops=1)
                                      Sort Key: r_1.updated_at DESC, r_1.id DESC
                                      Sort Method: quicksort  Memory: 27kB
                                      Buffers: shared hit=541
                                      ->  Result  (cost=81.11..520.44 rows=1 width=1408) (actual time=0.868..1.084 rows=1 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                            Buffers: shared hit=541
                                            ->  Hash Semi Join  (cost=81.11..520.44 rows=1 width=1400) (actual time=0.863..1.078 rows=1 loops=1)
                                                  Hash Cond: (r_1.id = v_1.record_id)
                                                  Buffers: shared hit=541
                                                  ->  Index Scan using records_list_requester on records r_1  (cost=0.55..439.56 rows=124 width=1400) (actual time=0.016..0.661 rows=484 loops=1)
                                                        Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                        Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                        Rows Removed by Filter: 29
                                                        Buffers: shared hit=524
                                                  ->  Hash  (cost=69.12..69.12 rows=914 width=32) (actual time=0.348..0.349 rows=920 loops=1)
                                                        Buckets: 1024  Batches: 1  Memory Usage: 66kB
                                                        Buffers: shared hit=17
                                                        ->  Index Only Scan Backward using rfv_bool_value on rfv_bool v_1  (cost=0.56..69.12 rows=914 width=32) (actual time=0.027..0.182 rows=920 loops=1)
                                                              Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = 'f0ca5687-199f-41ce-afc7-5923437200e7'::uuid) AND (value = true))
                                                              Heap Fetches: 0
                                                              Buffers: shared hit=17
                          ->  Limit  (cost=0.99..103.86 rows=1 width=1408) (actual time=0.259..0.260 rows=0 loops=1)
                                Buffers: shared hit=311
                                ->  Result  (cost=0.99..103.86 rows=1 width=1408) (actual time=0.258..0.259 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Buffers: shared hit=311
                                      ->  Nested Loop Semi Join  (cost=0.99..103.86 rows=1 width=1400) (actual time=0.253..0.254 rows=0 loops=1)
                                            Buffers: shared hit=311
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.42..48.77 rows=12 width=1400) (actual time=0.022..0.096 rows=61 loops=1)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                  Rows Removed by Filter: 3
                                                  Buffers: shared hit=67
                                            ->  Index Only Scan using rfv_bool_value on rfv_bool v_2  (cost=0.56..4.58 rows=1 width=32) (actual time=0.002..0.002 rows=0 loops=61)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = 'f0ca5687-199f-41ce-afc7-5923437200e7'::uuid) AND (value = true) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=244
                          ->  Limit  (cost=45.95..45.95 rows=1 width=1408) (actual time=0.095..0.098 rows=0 loops=1)
                                Buffers: shared hit=37
                                ->  Sort  (cost=45.95..45.95 rows=1 width=1408) (actual time=0.095..0.097 rows=0 loops=1)
                                      Sort Key: r_3.updated_at DESC, r_3.id DESC
                                      Sort Method: quicksort  Memory: 25kB
                                      Buffers: shared hit=37
                                      ->  Result  (cost=36.98..45.94 rows=1 width=1408) (actual time=0.090..0.092 rows=0 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                            Buffers: shared hit=37
                                            ->  Nested Loop Semi Join  (cost=36.98..45.94 rows=1 width=1400) (actual time=0.088..0.090 rows=0 loops=1)
                                                  Buffers: shared hit=37
                                                  ->  Nested Loop  (cost=36.41..44.45 rows=1 width=1416) (actual time=0.063..0.077 rows=3 loops=1)
                                                        Buffers: shared hit=25
                                                        ->  HashAggregate  (cost=35.98..35.99 rows=1 width=32) (actual time=0.050..0.052 rows=3 loops=1)
                                                              Group Key: acl_share.tenant_id, acl_share.record_id
                                                              Batches: 1  Memory Usage: 24kB
                                                              Buffers: shared hit=13
                                                              ->  Bitmap Heap Scan on record_shares acl_share  (cost=21.48..35.98 rows=1 width=32) (actual time=0.032..0.037 rows=3 loops=1)
                                                                    Recheck Cond: (((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                                    Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                                    Heap Blocks: exact=3
                                                                    Buffers: shared hit=13
                                                                    ->  BitmapOr  (cost=21.48..21.48 rows=4 width=0) (actual time=0.025..0.026 rows=0 loops=1)
                                                                          Buffers: shared hit=10
                                                                          ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (actual time=0.015..0.016 rows=3 loops=1)
                                                                                Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                                                Buffers: shared hit=2
                                                                          ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..17.18 rows=3 width=0) (actual time=0.009..0.010 rows=0 loops=1)
                                                                                Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                                                Buffers: shared hit=8
                                                        ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=1400) (actual time=0.007..0.007 rows=1 loops=3)
                                                              Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (id = acl_share.record_id))
                                                              Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              Buffers: shared hit=12
                                                  ->  Index Only Scan using rfv_bool_value on rfv_bool v_3  (cost=0.56..1.46 rows=1 width=32) (actual time=0.004..0.004 rows=0 loops=3)
                                                        Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = 'f0ca5687-199f-41ce-afc7-5923437200e7'::uuid) AND (value = true) AND (record_id = r_3.id))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=12
        ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.28..8.30 rows=1 width=39) (actual time=0.001..0.001 rows=1 loops=51)
              Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=153
  ->  Index Scan using groups_live_key on groups g  (cost=0.30..8.32 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=153
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=4
Planning Time: 8.513 ms
Execution Time: 7.130 ms
```

### bool eq 0.25%, ACL

```sql
SELECT count(*) FROM (SELECT 1 FROM ((SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_bool v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::boolean) AND (((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_bool v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::boolean) AND (((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_bool v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::boolean) AND (((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_bool v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::boolean) AND ((EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $6::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($7::uuid[]))))) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid))) LIMIT 1001)) u LIMIT 1001) c
```

```
Aggregate  (cost=1331.37..1331.38 rows=1 width=8) (actual time=10.119..10.128 rows=1 loops=1)
  Buffers: shared hit=16585
  ->  Limit  (cost=81.11..1331.24 rows=10 width=4) (actual time=0.411..10.115 rows=64 loops=1)
        Buffers: shared hit=16585
        ->  Result  (cost=81.11..1331.24 rows=10 width=4) (actual time=0.410..10.106 rows=64 loops=1)
              Buffers: shared hit=16585
              ->  Append  (cost=81.11..1331.14 rows=10 width=0) (actual time=0.410..10.093 rows=64 loops=1)
                    Buffers: shared hit=16585
                    ->  Subquery Scan on "*SELECT* 1"  (cost=81.11..660.82 rows=7 width=0) (actual time=0.409..8.736 rows=63 loops=1)
                          Buffers: shared hit=15697
                          ->  Limit  (cost=81.11..660.75 rows=7 width=4) (actual time=0.409..8.724 rows=63 loops=1)
                                Buffers: shared hit=15697
                                ->  Result  (cost=81.11..660.75 rows=7 width=4) (actual time=0.408..8.714 rows=63 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Buffers: shared hit=15697
                                      ->  Hash Semi Join  (cost=81.11..660.75 rows=7 width=0) (actual time=0.403..8.686 rows=63 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=15697
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.55..563.19 rows=6439 width=32) (actual time=0.024..5.741 rows=24118 loops=1)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=15681
                                            ->  Hash  (cost=69.12..69.12 rows=914 width=32) (actual time=0.348..0.348 rows=920 loops=1)
                                                  Buckets: 1024  Batches: 1  Memory Usage: 66kB
                                                  Buffers: shared hit=16
                                                  ->  Index Only Scan using rfv_bool_value on rfv_bool v  (cost=0.56..69.12 rows=914 width=32) (actual time=0.022..0.182 rows=920 loops=1)
                                                        Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = 'f0ca5687-199f-41ce-afc7-5923437200e7'::uuid) AND (value = true))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=16
                    ->  Subquery Scan on "*SELECT* 2"  (cost=81.11..520.45 rows=1 width=0) (actual time=0.850..1.022 rows=1 loops=1)
                          Buffers: shared hit=540
                          ->  Limit  (cost=81.11..520.44 rows=1 width=4) (actual time=0.849..1.021 rows=1 loops=1)
                                Buffers: shared hit=540
                                ->  Result  (cost=81.11..520.44 rows=1 width=4) (actual time=0.848..1.020 rows=1 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Buffers: shared hit=540
                                      ->  Hash Semi Join  (cost=81.11..520.44 rows=1 width=0) (actual time=0.844..1.014 rows=1 loops=1)
                                            Hash Cond: (r_1.id = v_1.record_id)
                                            Buffers: shared hit=540
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.55..439.56 rows=124 width=32) (actual time=0.023..0.594 rows=484 loops=1)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                  Rows Removed by Filter: 29
                                                  Buffers: shared hit=524
                                            ->  Hash  (cost=69.12..69.12 rows=914 width=32) (actual time=0.350..0.350 rows=920 loops=1)
                                                  Buckets: 1024  Batches: 1  Memory Usage: 66kB
                                                  Buffers: shared hit=16
                                                  ->  Index Only Scan using rfv_bool_value on rfv_bool v_1  (cost=0.56..69.12 rows=914 width=32) (actual time=0.019..0.187 rows=920 loops=1)
                                                        Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = 'f0ca5687-199f-41ce-afc7-5923437200e7'::uuid) AND (value = true))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=16
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.99..103.87 rows=1 width=0) (actual time=0.238..0.238 rows=0 loops=1)
                          Buffers: shared hit=311
                          ->  Limit  (cost=0.99..103.86 rows=1 width=4) (actual time=0.237..0.238 rows=0 loops=1)
                                Buffers: shared hit=311
                                ->  Result  (cost=0.99..103.86 rows=1 width=4) (actual time=0.236..0.237 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Buffers: shared hit=311
                                      ->  Nested Loop Semi Join  (cost=0.99..103.86 rows=1 width=0) (actual time=0.232..0.233 rows=0 loops=1)
                                            Buffers: shared hit=311
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.42..48.77 rows=12 width=32) (actual time=0.017..0.082 rows=61 loops=1)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                  Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                  Rows Removed by Filter: 3
                                                  Buffers: shared hit=67
                                            ->  Index Only Scan using rfv_bool_value on rfv_bool v_2  (cost=0.56..4.58 rows=1 width=32) (actual time=0.002..0.002 rows=0 loops=61)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = 'f0ca5687-199f-41ce-afc7-5923437200e7'::uuid) AND (value = true) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=244
                    ->  Subquery Scan on "*SELECT* 4"  (cost=36.98..45.95 rows=1 width=0) (actual time=0.081..0.083 rows=0 loops=1)
                          Buffers: shared hit=37
                          ->  Limit  (cost=36.98..45.94 rows=1 width=4) (actual time=0.080..0.082 rows=0 loops=1)
                                Buffers: shared hit=37
                                ->  Result  (cost=36.98..45.94 rows=1 width=4) (actual time=0.080..0.082 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Buffers: shared hit=37
                                      ->  Nested Loop Semi Join  (cost=36.98..45.94 rows=1 width=0) (actual time=0.078..0.080 rows=0 loops=1)
                                            Buffers: shared hit=37
                                            ->  Nested Loop  (cost=36.41..44.45 rows=1 width=48) (actual time=0.050..0.063 rows=3 loops=1)
                                                  Buffers: shared hit=25
                                                  ->  HashAggregate  (cost=35.98..35.99 rows=1 width=32) (actual time=0.037..0.038 rows=3 loops=1)
                                                        Group Key: acl_share.tenant_id, acl_share.record_id
                                                        Batches: 1  Memory Usage: 24kB
                                                        Buffers: shared hit=13
                                                        ->  Bitmap Heap Scan on record_shares acl_share  (cost=21.48..35.98 rows=1 width=32) (actual time=0.029..0.032 rows=3 loops=1)
                                                              Recheck Cond: (((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              Heap Blocks: exact=3
                                                              Buffers: shared hit=13
                                                              ->  BitmapOr  (cost=21.48..21.48 rows=4 width=0) (actual time=0.023..0.023 rows=0 loops=1)
                                                                    Buffers: shared hit=10
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (actual time=0.013..0.013 rows=3 loops=1)
                                                                          Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                                          Buffers: shared hit=2
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..17.18 rows=3 width=0) (actual time=0.009..0.009 rows=0 loops=1)
                                                                          Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                                          Buffers: shared hit=8
                                                  ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=32) (actual time=0.007..0.007 rows=1 loops=3)
                                                        Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (id = acl_share.record_id))
                                                        Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                        Buffers: shared hit=12
                                            ->  Index Only Scan using rfv_bool_value on rfv_bool v_3  (cost=0.56..1.46 rows=1 width=32) (actual time=0.004..0.004 rows=0 loops=3)
                                                  Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = 'f0ca5687-199f-41ce-afc7-5923437200e7'::uuid) AND (value = true) AND (record_id = r_3.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=12
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=4
Planning Time: 4.089 ms
Execution Time: 10.254 ms
```

### bool eq 0.25%, no ACL

```sql
SELECT r.tenant_id, r.id, r.entity_definition_id, d.key, r.version, r.schema_version, r.number, r.state,
       r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
       r.data, r.causation_origin_id, coalesce(r.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false),
       r.updated_at::text FROM records r
JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = r.tenant_id AND g.id = r.assignment_group_id
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND EXISTS (SELECT 1 FROM rfv_bool v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $7::uuid AND v.value = $8::boolean) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $9
```

```
Limit  (cost=193.83..193.96 rows=51 width=1442) (actual time=8.631..8.643 rows=51 loops=1)
  Buffers: shared hit=6460
  ->  Sort  (cost=193.83..194.41 rows=232 width=1442) (actual time=8.630..8.638 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 193kB
        Buffers: shared hit=6460
        ->  Result  (cost=74.69..186.09 rows=232 width=1442) (actual time=0.440..7.988 rows=920 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
              Buffers: shared hit=6460
              ->  Nested Loop Left Join  (cost=74.69..184.35 rows=232 width=1415) (actual time=0.431..7.480 rows=920 loops=1)
                    Buffers: shared hit=6460
                    ->  Nested Loop  (cost=74.39..108.50 rows=232 width=1407) (actual time=0.420..5.123 rows=920 loops=1)
                          Buffers: shared hit=3700
                          ->  Nested Loop  (cost=73.96..100.26 rows=1 width=71) (actual time=0.406..0.722 rows=920 loops=1)
                                Buffers: shared hit=20
                                ->  Index Scan using entity_definitions_number_prefix_key on entity_definitions d  (cost=0.27..8.29 rows=1 width=39) (actual time=0.013..0.015 rows=1 loops=1)
                                      Index Cond: (tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                                      Filter: (id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid)
                                      Buffers: shared hit=3
                                ->  HashAggregate  (cost=73.69..82.83 rows=914 width=32) (actual time=0.392..0.562 rows=920 loops=1)
                                      Group Key: v.tenant_id, v.record_id
                                      Batches: 1  Memory Usage: 169kB
                                      Buffers: shared hit=17
                                      ->  Index Only Scan Backward using rfv_bool_value on rfv_bool v  (cost=0.56..69.12 rows=914 width=32) (actual time=0.021..0.141 rows=920 loops=1)
                                            Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = 'f0ca5687-199f-41ce-afc7-5923437200e7'::uuid) AND (value = true))
                                            Heap Fetches: 0
                                            Buffers: shared hit=17
                          ->  Index Scan using records_pkey on records r  (cost=0.42..8.17 rows=1 width=1400) (actual time=0.004..0.004 rows=1 loops=920)
                                Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (id = v.record_id))
                                Filter: (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid)
                                Buffers: shared hit=3680
                    ->  Result  (cost=0.29..0.32 rows=1 width=40) (actual time=0.002..0.002 rows=1 loops=920)
                          One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
                          Buffers: shared hit=2760
                          ->  Index Scan using groups_pkey on groups g  (cost=0.29..0.32 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=920)
                                Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (id = r.assignment_group_id))
                                Buffers: shared hit=2760
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=1
Planning Time: 1.523 ms
Execution Time: 8.726 ms
```

### bool eq 0.25%, no ACL

```sql
SELECT count(*) FROM (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND EXISTS (SELECT 1 FROM rfv_bool v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $7::uuid AND v.value = $8::boolean) LIMIT 1001) c
```

```
Aggregate  (cost=7556.21..7556.22 rows=1 width=8) (actual time=4.710..4.712 rows=1 loops=1)
  Buffers: shared hit=3696
  ->  Limit  (cost=74.13..7553.31 rows=232 width=4) (actual time=0.342..4.614 rows=920 loops=1)
        Buffers: shared hit=3696
        ->  Result  (cost=74.13..7553.31 rows=232 width=4) (actual time=0.342..4.506 rows=920 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid)
              Buffers: shared hit=3696
              ->  Nested Loop  (cost=74.13..7553.31 rows=232 width=0) (actual time=0.337..4.379 rows=920 loops=1)
                    Buffers: shared hit=3696
                    ->  HashAggregate  (cost=73.69..82.83 rows=914 width=32) (actual time=0.326..0.477 rows=920 loops=1)
                          Group Key: v.tenant_id, v.record_id
                          Batches: 1  Memory Usage: 169kB
                          Buffers: shared hit=16
                          ->  Index Only Scan using rfv_bool_value on rfv_bool v  (cost=0.56..69.12 rows=914 width=32) (actual time=0.021..0.127 rows=920 loops=1)
                                Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (field_id = 'f0ca5687-199f-41ce-afc7-5923437200e7'::uuid) AND (value = true))
                                Heap Fetches: 0
                                Buffers: shared hit=16
                    ->  Index Scan using records_pkey on records r  (cost=0.42..8.17 rows=1 width=32) (actual time=0.004..0.004 rows=1 loops=920)
                          Index Cond: ((tenant_id = 'f36c0e24-cc4e-4d0f-a4d5-b417a1fe9374'::uuid) AND (id = v.record_id))
                          Filter: (entity_definition_id = '01a235e0-5dfb-7550-a387-fdfc50b6c068'::uuid)
                          Buffers: shared hit=3680
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=1
Planning Time: 0.623 ms
Execution Time: 4.753 ms
```
