# TICK-1236 plans (EXPLAIN (ANALYZE, BUFFERS) as nava_app, one run per cell)

### side: no filter, admin

```sql
SELECT r.tenant_id, r.id, r.entity_definition_id, d.key, r.version, r.schema_version, r.number, r.state,
       r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
       r.data, r.causation_origin_id, coalesce(r.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false),
       r.updated_at::text FROM records r
JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = r.tenant_id AND g.id = r.assignment_group_id
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND true ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $7
```

```
Limit  (cost=1.00..147.58 rows=51 width=1442) (actual time=0.085..0.371 rows=51 loops=1)
  Buffers: shared hit=211
  ->  Result  (cost=1.00..580668.18 rows=202032 width=1442) (actual time=0.083..0.364 rows=51 loops=1)
        One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
        Buffers: shared hit=211
        ->  Nested Loop Left Join  (cost=1.00..579152.94 rows=202032 width=1415) (actual time=0.069..0.331 rows=51 loops=1)
              Buffers: shared hit=211
              ->  Nested Loop  (cost=0.70..513120.15 rows=202032 width=1407) (actual time=0.043..0.187 rows=51 loops=1)
                    Buffers: shared hit=58
                    ->  Index Scan using records_list_updated on records r  (cost=0.42..510586.45 rows=202032 width=1400) (actual time=0.027..0.131 rows=51 loops=1)
                          Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid))
                          Buffers: shared hit=55
                    ->  Materialize  (cost=0.27..8.30 rows=1 width=39) (actual time=0.000..0.000 rows=1 loops=51)
                          Buffers: shared hit=3
                          ->  Index Scan using entity_definitions_number_prefix_key on entity_definitions d  (cost=0.27..8.29 rows=1 width=39) (actual time=0.012..0.013 rows=1 loops=1)
                                Index Cond: (tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                Filter: (id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid)
                                Buffers: shared hit=3
              ->  Result  (cost=0.29..0.32 rows=1 width=40) (actual time=0.003..0.003 rows=1 loops=51)
                    One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                    Buffers: shared hit=153
                    ->  Index Scan using groups_pkey on groups g  (cost=0.29..0.32 rows=1 width=40) (actual time=0.002..0.002 rows=1 loops=51)
                          Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (id = r.assignment_group_id))
                          Buffers: shared hit=153
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=11
Planning Time: 0.747 ms
Execution Time: 0.450 ms
```

### side: no filter, admin

```sql
SELECT count(*) FROM (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND true LIMIT 1001) c
```

```
Aggregate  (cost=78.78..78.79 rows=1 width=8) (actual time=0.910..0.912 rows=1 loops=1)
  Buffers: shared hit=13
  ->  Limit  (cost=0.42..66.27 rows=1001 width=4) (actual time=0.051..0.774 rows=1001 loops=1)
        Buffers: shared hit=13
        ->  Result  (cost=0.42..13289.06 rows=202032 width=4) (actual time=0.049..0.555 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
              Buffers: shared hit=13
              ->  Index Only Scan using records_number_key on records r  (cost=0.42..13289.06 rows=202032 width=0) (actual time=0.039..0.301 rows=1001 loops=1)
                    Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid))
                    Heap Fetches: 0
                    Buffers: shared hit=13
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=11
Planning Time: 0.415 ms
Execution Time: 0.958 ms
```

### side: priority=3, admin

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
Limit  (cost=1.42..665.75 rows=51 width=1442) (actual time=0.211..1.545 rows=51 loops=1)
  Buffers: shared hit=618
  ->  Result  (cost=1.42..658883.02 rows=50582 width=1442) (actual time=0.210..1.534 rows=51 loops=1)
        One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
        Buffers: shared hit=618
        ->  Nested Loop Left Join  (cost=1.42..658503.66 rows=50582 width=1415) (actual time=0.154..1.442 rows=51 loops=1)
              Buffers: shared hit=618
              ->  Nested Loop  (cost=1.12..641971.24 rows=50582 width=1407) (actual time=0.132..1.212 rows=51 loops=1)
                    Buffers: shared hit=465
                    ->  Nested Loop Semi Join  (cost=0.85..641330.67 rows=50582 width=1400) (actual time=0.108..1.152 rows=51 loops=1)
                          Buffers: shared hit=462
                          ->  Index Scan using records_list_updated on records r  (cost=0.42..510586.45 rows=202032 width=1400) (actual time=0.035..0.368 rows=114 loops=1)
                                Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid))
                                Buffers: shared hit=119
                          ->  Index Only Scan using rfv_text_value on rfv_text v  (cost=0.42..0.64 rows=1 width=32) (actual time=0.006..0.006 rows=0 loops=114)
                                Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (field_id = '093dca5c-8df1-4f49-b15b-1ee3fcb5c06f'::uuid) AND (value = '3'::text COLLATE "C") AND (record_id = r.id))
                                Heap Fetches: 0
                                Buffers: shared hit=343
                    ->  Materialize  (cost=0.27..8.30 rows=1 width=39) (actual time=0.001..0.001 rows=1 loops=51)
                          Buffers: shared hit=3
                          ->  Index Scan using entity_definitions_number_prefix_key on entity_definitions d  (cost=0.27..8.29 rows=1 width=39) (actual time=0.016..0.017 rows=1 loops=1)
                                Index Cond: (tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                Filter: (id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid)
                                Buffers: shared hit=3
              ->  Result  (cost=0.29..0.32 rows=1 width=40) (actual time=0.004..0.004 rows=1 loops=51)
                    One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                    Buffers: shared hit=153
                    ->  Index Scan using groups_pkey on groups g  (cost=0.29..0.32 rows=1 width=40) (actual time=0.003..0.003 rows=1 loops=51)
                          Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (id = r.assignment_group_id))
                          Buffers: shared hit=153
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=11
Planning Time: 1.171 ms
Execution Time: 1.660 ms
```

### side: priority=3, admin

```sql
SELECT count(*) FROM (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $7::uuid AND v.value = $8::text COLLATE "C") LIMIT 1001) c
```

```
Aggregate  (cost=2909.21..2909.22 rows=1 width=8) (actual time=12.210..12.213 rows=1 loops=1)
  Buffers: shared hit=7456
  ->  Limit  (cost=0.86..2896.70 rows=1001 width=4) (actual time=0.049..12.065 rows=1001 loops=1)
        Buffers: shared hit=7456
        ->  Result  (cost=0.86..146331.80 rows=50582 width=4) (actual time=0.048..11.918 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
              Buffers: shared hit=7456
              ->  Nested Loop Semi Join  (cost=0.86..146331.80 rows=50582 width=0) (actual time=0.042..11.746 rows=1001 loops=1)
                    Buffers: shared hit=7456
                    ->  Index Only Scan using records_list_created on records r  (cost=0.42..14073.06 rows=202032 width=32) (actual time=0.026..0.753 rows=2048 loops=1)
                          Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid))
                          Heap Fetches: 0
                          Buffers: shared hit=1311
                    ->  Index Only Scan using rfv_text_value on rfv_text v  (cost=0.42..0.64 rows=1 width=32) (actual time=0.005..0.005 rows=0 loops=2048)
                          Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (field_id = '093dca5c-8df1-4f49-b15b-1ee3fcb5c06f'::uuid) AND (value = '3'::text COLLATE "C") AND (record_id = r.id))
                          Heap Fetches: 0
                          Buffers: shared hit=6145
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=11
Planning Time: 0.651 ms
Execution Time: 12.259 ms
```

### at ready: no filter, admin

```sql
SELECT r.tenant_id, r.id, r.entity_definition_id, d.key, r.version, r.schema_version, r.number, r.state,
       r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
       r.data, r.causation_origin_id, coalesce(r.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false),
       r.updated_at::text FROM records r
JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = r.tenant_id AND g.id = r.assignment_group_id
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND true ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $7
```

```
Limit  (cost=1.00..156.01 rows=51 width=1442) (actual time=0.079..0.467 rows=51 loops=1)
  Buffers: shared hit=211
  ->  Result  (cost=1.00..601194.01 rows=197794 width=1442) (actual time=0.078..0.458 rows=51 loops=1)
        One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
        Buffers: shared hit=211
        ->  Nested Loop Left Join  (cost=1.00..599710.56 rows=197794 width=1415) (actual time=0.060..0.410 rows=51 loops=1)
              Buffers: shared hit=211
              ->  Nested Loop  (cost=0.70..535023.29 rows=197794 width=1407) (actual time=0.047..0.221 rows=51 loops=1)
                    Buffers: shared hit=58
                    ->  Index Scan using records_list_updated on records r  (cost=0.42..532542.57 rows=197794 width=1400) (actual time=0.031..0.175 rows=51 loops=1)
                          Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid))
                          Buffers: shared hit=55
                    ->  Materialize  (cost=0.27..8.30 rows=1 width=39) (actual time=0.000..0.000 rows=1 loops=51)
                          Buffers: shared hit=3
                          ->  Index Scan using entity_definitions_number_prefix_key on entity_definitions d  (cost=0.27..8.29 rows=1 width=39) (actual time=0.011..0.013 rows=1 loops=1)
                                Index Cond: (tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                Filter: (id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid)
                                Buffers: shared hit=3
              ->  Result  (cost=0.29..0.32 rows=1 width=40) (actual time=0.003..0.003 rows=1 loops=51)
                    One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                    Buffers: shared hit=153
                    ->  Index Scan using groups_pkey on groups g  (cost=0.29..0.32 rows=1 width=40) (actual time=0.002..0.002 rows=1 loops=51)
                          Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (id = r.assignment_group_id))
                          Buffers: shared hit=153
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=5
Planning Time: 0.510 ms
Execution Time: 0.532 ms
```

### at ready: no filter, admin

```sql
SELECT count(*) FROM (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND true LIMIT 1001) c
```

```
Aggregate  (cost=579.45..579.46 rows=1 width=8) (actual time=1.748..1.749 rows=1 loops=1)
  Buffers: shared hit=1376
  ->  Limit  (cost=0.42..566.94 rows=1001 width=4) (actual time=0.050..1.658 rows=1001 loops=1)
        Buffers: shared hit=1376
        ->  Result  (cost=0.42..111941.01 rows=197794 width=4) (actual time=0.048..1.543 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
              Buffers: shared hit=1376
              ->  Index Only Scan using records_list_created on records r  (cost=0.42..111941.01 rows=197794 width=0) (actual time=0.037..1.378 rows=1001 loops=1)
                    Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid))
                    Heap Fetches: 613
                    Buffers: shared hit=1376
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=5
Planning Time: 0.377 ms
Execution Time: 1.793 ms
```

### at ready: priority=3, admin

```sql
SELECT r.tenant_id, r.id, r.entity_definition_id, d.key, r.version, r.schema_version, r.number, r.state,
       r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
       r.data, r.causation_origin_id, coalesce(r.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false),
       r.updated_at::text FROM records r
JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = r.tenant_id AND g.id = r.assignment_group_id
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND (r.px_text_2 = $7::text COLLATE "C") ORDER BY r.px_list_at DESC NULLS FIRST, r.id DESC LIMIT $8
```

```
Limit  (cost=0.99..202.66 rows=51 width=1450) (actual time=0.088..0.426 rows=51 loops=1)
  Buffers: shared hit=210
  ->  Result  (cost=0.99..175483.01 rows=44378 width=1450) (actual time=0.087..0.418 rows=51 loops=1)
        One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
        Buffers: shared hit=210
        ->  Nested Loop Left Join  (cost=0.99..175150.17 rows=44378 width=1423) (actual time=0.075..0.377 rows=51 loops=1)
              Buffers: shared hit=210
              ->  Nested Loop  (cost=0.70..159172.28 rows=44378 width=1415) (actual time=0.059..0.202 rows=51 loops=1)
                    Buffers: shared hit=57
                    ->  Index Scan using records_px_text_2_plain on records r  (cost=0.42..158609.26 rows=44378 width=1408) (actual time=0.032..0.145 rows=51 loops=1)
                          Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (px_text_2 = '3'::text COLLATE "C"))
                          Buffers: shared hit=54
                    ->  Materialize  (cost=0.27..8.30 rows=1 width=39) (actual time=0.001..0.001 rows=1 loops=51)
                          Buffers: shared hit=3
                          ->  Index Scan using entity_definitions_number_prefix_key on entity_definitions d  (cost=0.27..8.29 rows=1 width=39) (actual time=0.023..0.024 rows=1 loops=1)
                                Index Cond: (tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                Filter: (id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid)
                                Buffers: shared hit=3
              ->  Result  (cost=0.29..0.35 rows=1 width=40) (actual time=0.003..0.003 rows=1 loops=51)
                    One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                    Buffers: shared hit=153
                    ->  Index Scan using groups_pkey on groups g  (cost=0.29..0.35 rows=1 width=40) (actual time=0.002..0.002 rows=1 loops=51)
                          Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (id = r.assignment_group_id))
                          Buffers: shared hit=153
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=5
Planning Time: 0.641 ms
Execution Time: 0.509 ms
```

### at ready: priority=3, admin

```sql
SELECT count(*) FROM (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND (r.px_text_2 = $7::text COLLATE "C") LIMIT 1001) c
```

```
Aggregate  (cost=754.73..754.74 rows=1 width=8) (actual time=1.518..1.520 rows=1 loops=1)
  Buffers: shared hit=1350
  ->  Limit  (cost=0.42..742.22 rows=1001 width=4) (actual time=0.032..1.450 rows=1001 loops=1)
        Buffers: shared hit=1350
        ->  Result  (cost=0.42..32886.85 rows=44378 width=4) (actual time=0.032..1.363 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
              Buffers: shared hit=1350
              ->  Index Only Scan using records_px_text_2_plain on records r  (cost=0.42..32886.85 rows=44378 width=0) (actual time=0.027..1.238 rows=1001 loops=1)
                    Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (px_text_2 = '3'::text COLLATE "C"))
                    Heap Fetches: 606
                    Buffers: shared hit=1350
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=5
Planning Time: 0.209 ms
Execution Time: 1.545 ms
```

### settled: no filter, admin

```sql
SELECT r.tenant_id, r.id, r.entity_definition_id, d.key, r.version, r.schema_version, r.number, r.state,
       r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
       r.data, r.causation_origin_id, coalesce(r.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false),
       r.updated_at::text FROM records r
JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = r.tenant_id AND g.id = r.assignment_group_id
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND true ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $7
```

```
Limit  (cost=1.00..156.40 rows=51 width=1442) (actual time=0.106..0.769 rows=51 loops=1)
  Buffers: shared hit=211
  ->  Result  (cost=1.00..604025.31 rows=198232 width=1442) (actual time=0.103..0.752 rows=51 loops=1)
        One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
        Buffers: shared hit=211
        ->  Nested Loop Left Join  (cost=1.00..602538.57 rows=198232 width=1415) (actual time=0.081..0.675 rows=51 loops=1)
              Buffers: shared hit=211
              ->  Nested Loop  (cost=0.70..537712.24 rows=198232 width=1407) (actual time=0.063..0.306 rows=51 loops=1)
                    Buffers: shared hit=58
                    ->  Index Scan using records_list_updated on records r  (cost=0.42..535226.04 rows=198232 width=1400) (actual time=0.042..0.230 rows=51 loops=1)
                          Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid))
                          Buffers: shared hit=55
                    ->  Materialize  (cost=0.27..8.30 rows=1 width=39) (actual time=0.000..0.001 rows=1 loops=51)
                          Buffers: shared hit=3
                          ->  Index Scan using entity_definitions_number_prefix_key on entity_definitions d  (cost=0.27..8.29 rows=1 width=39) (actual time=0.014..0.016 rows=1 loops=1)
                                Index Cond: (tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                Filter: (id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid)
                                Buffers: shared hit=3
              ->  Result  (cost=0.29..0.32 rows=1 width=40) (actual time=0.006..0.006 rows=1 loops=51)
                    One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                    Buffers: shared hit=153
                    ->  Index Scan using groups_pkey on groups g  (cost=0.29..0.32 rows=1 width=40) (actual time=0.004..0.004 rows=1 loops=51)
                          Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (id = r.assignment_group_id))
                          Buffers: shared hit=153
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=5
Planning Time: 0.819 ms
Execution Time: 0.863 ms
```

### settled: no filter, admin

```sql
SELECT count(*) FROM (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND true LIMIT 1001) c
```

```
Aggregate  (cost=85.17..85.18 rows=1 width=8) (actual time=0.443..0.444 rows=1 loops=1)
  Buffers: shared hit=761
  ->  Limit  (cost=0.42..72.66 rows=1001 width=4) (actual time=0.030..0.389 rows=1001 loops=1)
        Buffers: shared hit=761
        ->  Result  (cost=0.42..14305.06 rows=198232 width=4) (actual time=0.029..0.323 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
              Buffers: shared hit=761
              ->  Index Only Scan using records_list_created on records r  (cost=0.42..14305.06 rows=198232 width=0) (actual time=0.022..0.226 rows=1001 loops=1)
                    Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid))
                    Heap Fetches: 0
                    Buffers: shared hit=761
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=5
Planning Time: 0.196 ms
Execution Time: 0.467 ms
```

### settled: priority=3, admin

```sql
SELECT r.tenant_id, r.id, r.entity_definition_id, d.key, r.version, r.schema_version, r.number, r.state,
       r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
       r.data, r.causation_origin_id, coalesce(r.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false),
       r.updated_at::text FROM records r
JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = r.tenant_id AND g.id = r.assignment_group_id
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND (r.px_text_2 = $7::text COLLATE "C") ORDER BY r.px_list_at DESC NULLS FIRST, r.id DESC LIMIT $8
```

```
Limit  (cost=0.99..201.27 rows=51 width=1450) (actual time=0.098..0.476 rows=51 loops=1)
  Buffers: shared hit=210
  ->  Result  (cost=0.99..192485.31 rows=49016 width=1450) (actual time=0.096..0.444 rows=51 loops=1)
        One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
        Buffers: shared hit=210
        ->  Nested Loop Left Join  (cost=0.99..192117.69 rows=49016 width=1423) (actual time=0.080..0.398 rows=51 loops=1)
              Buffers: shared hit=210
              ->  Nested Loop  (cost=0.70..174667.23 rows=49016 width=1415) (actual time=0.065..0.215 rows=51 loops=1)
                    Buffers: shared hit=57
                    ->  Index Scan using records_px_text_2_plain on records r  (cost=0.42..174046.23 rows=49016 width=1408) (actual time=0.032..0.152 rows=51 loops=1)
                          Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (px_text_2 = '3'::text COLLATE "C"))
                          Buffers: shared hit=54
                    ->  Materialize  (cost=0.27..8.30 rows=1 width=39) (actual time=0.001..0.001 rows=1 loops=51)
                          Buffers: shared hit=3
                          ->  Index Scan using entity_definitions_number_prefix_key on entity_definitions d  (cost=0.27..8.29 rows=1 width=39) (actual time=0.010..0.011 rows=1 loops=1)
                                Index Cond: (tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                Filter: (id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid)
                                Buffers: shared hit=3
              ->  Result  (cost=0.29..0.35 rows=1 width=40) (actual time=0.003..0.003 rows=1 loops=51)
                    One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                    Buffers: shared hit=153
                    ->  Index Scan using groups_pkey on groups g  (cost=0.29..0.35 rows=1 width=40) (actual time=0.002..0.002 rows=1 loops=51)
                          Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (id = r.assignment_group_id))
                          Buffers: shared hit=153
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=5
Planning Time: 0.535 ms
Execution Time: 0.585 ms
```

### settled: priority=3, admin

```sql
SELECT count(*) FROM (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND (r.px_text_2 = $7::text COLLATE "C") LIMIT 1001) c
```

```
Aggregate  (cost=91.01..91.02 rows=1 width=8) (actual time=1.133..1.136 rows=1 loops=1)
  Buffers: shared hit=744
  ->  Limit  (cost=0.42..78.49 rows=1001 width=4) (actual time=0.075..1.011 rows=1001 loops=1)
        Buffers: shared hit=744
        ->  Result  (cost=0.42..3823.28 rows=49016 width=4) (actual time=0.073..0.857 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
              Buffers: shared hit=744
              ->  Index Only Scan using records_px_text_2_plain on records r  (cost=0.42..3823.28 rows=49016 width=0) (actual time=0.060..0.629 rows=1001 loops=1)
                    Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (px_text_2 = '3'::text COLLATE "C"))
                    Heap Fetches: 0
                    Buffers: shared hit=744
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=5
Planning Time: 0.553 ms
Execution Time: 1.216 ms
```

### gate: no filter, a6

```sql
SELECT x.tenant_id, x.id, x.entity_definition_id, d.key, x.version, x.schema_version, x.number, x.state,
       x.requester_id, x.assignee_id, x.assignment_group_id, x.org_unit_id, x.created_by, x.created_at, x.updated_at,
       x.data, x.causation_origin_id, coalesce(x.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false),
       x.sort_key::text FROM (
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND true AND (((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $8)
UNION ALL
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND true AND (((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $8)
UNION ALL
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND true AND (((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $8)
UNION ALL
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND true AND ((EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $6::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($7::uuid[]))))) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $8)
ORDER BY sort_key DESC NULLS FIRST, id DESC LIMIT $8
) x
JOIN entity_definitions d ON d.tenant_id = x.tenant_id AND d.id = x.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = x.tenant_id AND g.id = x.assignment_group_id
ORDER BY x.sort_key DESC NULLS FIRST, x.id DESC
```

```
Nested Loop Left Join  (cost=46.63..2311.32 rows=1 width=1450) (actual time=0.284..1.708 rows=51 loops=1)
  Buffers: shared hit=1148
  ->  Nested Loop  (cost=46.33..2302.98 rows=1 width=1415) (actual time=0.268..1.565 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=995
        ->  Subquery Scan on x  (cost=46.05..2294.67 rows=1 width=1408) (actual time=0.256..1.480 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=842
              ->  Limit  (cost=46.05..2293.52 rows=51 width=1408) (actual time=0.255..1.452 rows=51 loops=1)
                    Buffers: shared hit=842
                    ->  Merge Append  (cost=46.05..5113.88 rows=115 width=1408) (actual time=0.254..1.446 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=842
                          ->  Limit  (cost=0.42..4800.68 rows=51 width=1408) (actual time=0.107..1.285 rows=50 loops=1)
                                Buffers: shared hit=806
                                ->  Result  (cost=0.42..536217.20 rows=5697 width=1408) (actual time=0.107..1.280 rows=50 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                      Buffers: shared hit=806
                                      ->  Index Scan using records_list_updated on records r  (cost=0.42..536217.20 rows=5697 width=1400) (actual time=0.104..1.267 rows=50 loops=1)
                                            Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid))
                                            Filter: ((assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                            Rows Removed by Filter: 737
                                            Buffers: shared hit=806
                          ->  Limit  (cost=0.55..211.25 rows=51 width=1408) (actual time=0.029..0.032 rows=2 loops=1)
                                Buffers: shared hit=6
                                ->  Result  (cost=0.55..397.15 rows=96 width=1408) (actual time=0.029..0.032 rows=2 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                      Buffers: shared hit=6
                                      ->  Index Scan using records_list_requester on records r_1  (cost=0.55..397.15 rows=96 width=1400) (actual time=0.028..0.030 rows=2 loops=1)
                                            Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                            Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                            Buffers: shared hit=6
                          ->  Limit  (cost=0.55..55.70 rows=12 width=1408) (actual time=0.022..0.023 rows=1 loops=1)
                                Buffers: shared hit=5
                                ->  Result  (cost=0.55..55.70 rows=12 width=1408) (actual time=0.022..0.022 rows=1 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                      Buffers: shared hit=5
                                      ->  Index Scan using records_list_assignee on records r_2  (cost=0.55..55.70 rows=12 width=1400) (actual time=0.021..0.021 rows=1 loops=1)
                                            Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                            Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                            Buffers: shared hit=5
                          ->  Limit  (cost=44.48..44.49 rows=1 width=1408) (actual time=0.093..0.097 rows=1 loops=1)
                                Buffers: shared hit=25
                                ->  Sort  (cost=44.48..44.49 rows=1 width=1408) (actual time=0.093..0.096 rows=1 loops=1)
                                      Sort Key: r_3.updated_at DESC, r_3.id DESC
                                      Sort Method: quicksort  Memory: 31kB
                                      Buffers: shared hit=25
                                      ->  Result  (cost=36.42..44.47 rows=1 width=1408) (actual time=0.058..0.078 rows=3 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                            Buffers: shared hit=25
                                            ->  Nested Loop  (cost=36.42..44.47 rows=1 width=1400) (actual time=0.057..0.076 rows=3 loops=1)
                                                  Buffers: shared hit=25
                                                  ->  HashAggregate  (cost=35.98..35.99 rows=1 width=32) (actual time=0.041..0.044 rows=3 loops=1)
                                                        Group Key: acl_share.tenant_id, acl_share.record_id
                                                        Batches: 1  Memory Usage: 24kB
                                                        Buffers: shared hit=13
                                                        ->  Bitmap Heap Scan on record_shares acl_share  (cost=21.48..35.98 rows=1 width=32) (actual time=0.031..0.038 rows=3 loops=1)
                                                              Recheck Cond: (((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                              Heap Blocks: exact=3
                                                              Buffers: shared hit=13
                                                              ->  BitmapOr  (cost=21.48..21.48 rows=4 width=0) (actual time=0.025..0.027 rows=0 loops=1)
                                                                    Buffers: shared hit=10
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (actual time=0.013..0.013 rows=3 loops=1)
                                                                          Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                                          Buffers: shared hit=2
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..17.18 rows=3 width=0) (actual time=0.012..0.012 rows=0 loops=1)
                                                                          Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                                                          Buffers: shared hit=8
                                                  ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=1400) (actual time=0.010..0.010 rows=1 loops=3)
                                                        Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (id = acl_share.record_id))
                                                        Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                        Buffers: shared hit=12
        ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.28..8.30 rows=1 width=39) (actual time=0.001..0.001 rows=1 loops=51)
              Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=153
  ->  Index Scan using groups_live_key on groups g  (cost=0.30..8.32 rows=1 width=40) (actual time=0.002..0.002 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=153
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=20
Planning Time: 1.854 ms
Execution Time: 1.844 ms
```

### gate: no filter, a6

```sql
SELECT count(*) FROM (SELECT 1 FROM ((SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND true AND (((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND true AND (((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND true AND (((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND true AND ((EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $6::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($7::uuid[]))))) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid))) LIMIT 1001)) u LIMIT 1001) c
```

```
Aggregate  (cost=567.72..567.73 rows=1 width=8) (actual time=0.802..0.805 rows=1 loops=1)
  Buffers: shared hit=752
  ->  Limit  (cost=0.55..555.21 rows=1001 width=4) (actual time=0.041..0.739 rows=1001 loops=1)
        Buffers: shared hit=752
        ->  Result  (cost=0.55..615.60 rows=1110 width=4) (actual time=0.040..0.667 rows=1001 loops=1)
              Buffers: shared hit=752
              ->  Append  (cost=0.55..604.50 rows=1110 width=0) (actual time=0.039..0.571 rows=1001 loops=1)
                    Buffers: shared hit=752
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.55..100.53 rows=1001 width=0) (actual time=0.039..0.504 rows=1001 loops=1)
                          Buffers: shared hit=752
                          ->  Limit  (cost=0.55..90.52 rows=1001 width=4) (actual time=0.038..0.428 rows=1001 loops=1)
                                Buffers: shared hit=752
                                ->  Result  (cost=0.55..512.61 rows=5697 width=4) (actual time=0.038..0.348 rows=1001 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                      Buffers: shared hit=752
                                      ->  Index Only Scan using records_list_group on records r  (cost=0.55..512.61 rows=5697 width=0) (actual time=0.031..0.256 rows=1001 loops=1)
                                            Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                            Heap Fetches: 0
                                            Buffers: shared hit=752
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.55..398.11 rows=96 width=0) (never executed)
                          ->  Limit  (cost=0.55..397.15 rows=96 width=4) (never executed)
                                ->  Result  (cost=0.55..397.15 rows=96 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                      ->  Index Scan using records_list_requester on records r_1  (cost=0.55..397.15 rows=96 width=0) (never executed)
                                            Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                            Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.55..55.82 rows=12 width=0) (never executed)
                          ->  Limit  (cost=0.55..55.70 rows=12 width=4) (never executed)
                                ->  Result  (cost=0.55..55.70 rows=12 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                      ->  Index Scan using records_list_assignee on records r_2  (cost=0.55..55.70 rows=12 width=0) (never executed)
                                            Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                            Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                    ->  Subquery Scan on "*SELECT* 4"  (cost=36.42..44.48 rows=1 width=0) (never executed)
                          ->  Limit  (cost=36.42..44.47 rows=1 width=4) (never executed)
                                ->  Result  (cost=36.42..44.47 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                      ->  Nested Loop  (cost=36.42..44.47 rows=1 width=0) (never executed)
                                            ->  HashAggregate  (cost=35.98..35.99 rows=1 width=32) (never executed)
                                                  Group Key: acl_share.tenant_id, acl_share.record_id
                                                  ->  Bitmap Heap Scan on record_shares acl_share  (cost=21.48..35.98 rows=1 width=32) (never executed)
                                                        Recheck Cond: (((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                        Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
                                                        ->  BitmapOr  (cost=21.48..21.48 rows=4 width=0) (never executed)
                                                              ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (never executed)
                                                                    Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                              ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..17.18 rows=3 width=0) (never executed)
                                                                    Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[])))
                                            ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (id = acl_share.record_id))
                                                  Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,2f067c2d-b39a-c447-6bd8-6f26d53e8105,e43d6642-9bbe-05be-b6a6-8d3a87bf4141}'::uuid[]))))
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=20
Planning Time: 2.275 ms
Execution Time: 0.948 ms
```

### gate: no filter, a26

```sql
SELECT x.tenant_id, x.id, x.entity_definition_id, d.key, x.version, x.schema_version, x.number, x.state,
       x.requester_id, x.assignee_id, x.assignment_group_id, x.org_unit_id, x.created_by, x.created_at, x.updated_at,
       x.data, x.causation_origin_id, coalesce(x.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false),
       x.sort_key::text FROM (
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND true AND (((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $8)
UNION ALL
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND true AND (((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $8)
UNION ALL
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND true AND (((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $8)
UNION ALL
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND true AND ((EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $6::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($7::uuid[]))))) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid))) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $8)
ORDER BY sort_key DESC NULLS FIRST, id DESC LIMIT $8
) x
JOIN entity_definitions d ON d.tenant_id = x.tenant_id AND d.id = x.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = x.tenant_id AND g.id = x.assignment_group_id
ORDER BY x.sort_key DESC NULLS FIRST, x.id DESC
```

```
Nested Loop Left Join  (cost=114.22..748.62 rows=1 width=1450) (actual time=0.339..1.219 rows=51 loops=1)
  Buffers: shared hit=606
  ->  Nested Loop  (cost=113.92..740.28 rows=1 width=1415) (actual time=0.311..1.026 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=453
        ->  Subquery Scan on x  (cost=113.64..731.97 rows=1 width=1408) (actual time=0.292..0.895 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=300
              ->  Limit  (cost=113.64..730.82 rows=51 width=1408) (actual time=0.289..0.853 rows=51 loops=1)
                    Buffers: shared hit=300
                    ->  Merge Append  (cost=113.64..1493.22 rows=114 width=1408) (actual time=0.288..0.845 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=300
                          ->  Limit  (cost=0.46..1090.68 rows=51 width=1408) (actual time=0.053..0.596 rows=51 loops=1)
                                Buffers: shared hit=245
                                ->  Result  (cost=0.46..536217.24 rows=25084 width=1408) (actual time=0.053..0.589 rows=51 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                      Buffers: shared hit=245
                                      ->  Index Scan using records_list_updated on records r  (cost=0.46..536217.24 rows=25084 width=1400) (actual time=0.047..0.569 rows=51 loops=1)
                                            Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid))
                                            Filter: ((assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[])))
                                            Rows Removed by Filter: 186
                                            Buffers: shared hit=245
                          ->  Limit  (cost=0.59..233.08 rows=51 width=1408) (actual time=0.028..0.030 rows=1 loops=1)
                                Buffers: shared hit=5
                                ->  Result  (cost=0.59..397.19 rows=87 width=1408) (actual time=0.028..0.029 rows=1 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                      Buffers: shared hit=5
                                      ->  Index Scan using records_list_requester on records r_1  (cost=0.59..397.19 rows=87 width=1400) (actual time=0.026..0.026 rows=1 loops=1)
                                            Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                            Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[])))
                                            Buffers: shared hit=5
                          ->  Limit  (cost=0.59..55.74 rows=11 width=1408) (actual time=0.038..0.039 rows=1 loops=1)
                                Buffers: shared hit=5
                                ->  Result  (cost=0.59..55.74 rows=11 width=1408) (actual time=0.038..0.039 rows=1 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                      Buffers: shared hit=5
                                      ->  Index Scan using records_list_assignee on records r_2  (cost=0.59..55.74 rows=11 width=1400) (actual time=0.037..0.037 rows=1 loops=1)
                                            Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                            Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[]))))
                                            Buffers: shared hit=5
                          ->  Limit  (cost=111.97..111.98 rows=1 width=1408) (actual time=0.164..0.167 rows=1 loops=1)
                                Buffers: shared hit=45
                                ->  Sort  (cost=111.97..111.98 rows=1 width=1408) (actual time=0.164..0.166 rows=1 loops=1)
                                      Sort Key: r_3.updated_at DESC, r_3.id DESC
                                      Sort Method: quicksort  Memory: 29kB
                                      Buffers: shared hit=45
                                      ->  Result  (cost=103.91..111.96 rows=1 width=1408) (actual time=0.123..0.154 rows=2 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                            Buffers: shared hit=45
                                            ->  Nested Loop  (cost=103.91..111.96 rows=1 width=1400) (actual time=0.121..0.151 rows=2 loops=1)
                                                  Buffers: shared hit=45
                                                  ->  HashAggregate  (cost=103.44..103.45 rows=1 width=32) (actual time=0.096..0.099 rows=3 loops=1)
                                                        Group Key: acl_share.tenant_id, acl_share.record_id
                                                        Batches: 1  Memory Usage: 24kB
                                                        Buffers: shared hit=33
                                                        ->  Bitmap Heap Scan on record_shares acl_share  (cost=60.46..103.43 rows=1 width=32) (actual time=0.082..0.089 rows=3 loops=1)
                                                              Recheck Cond: (((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[]))))
                                                              Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[]))))
                                                              Heap Blocks: exact=3
                                                              Buffers: shared hit=33
                                                              ->  BitmapOr  (cost=60.43..60.43 rows=13 width=0) (actual time=0.074..0.075 rows=0 loops=1)
                                                                    Buffers: shared hit=30
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (actual time=0.016..0.017 rows=3 loops=1)
                                                                          Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                                          Buffers: shared hit=2
                                                                    ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..56.13 rows=12 width=0) (actual time=0.056..0.056 rows=0 loops=1)
                                                                          Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[])))
                                                                          Buffers: shared hit=28
                                                  ->  Index Scan using records_pkey on records r_3  (cost=0.46..8.49 rows=1 width=1400) (actual time=0.015..0.015 rows=1 loops=3)
                                                        Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (id = acl_share.record_id))
                                                        Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[]))))
                                                        Rows Removed by Filter: 0
                                                        Buffers: shared hit=12
        ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.28..8.30 rows=1 width=39) (actual time=0.001..0.001 rows=1 loops=51)
              Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=153
  ->  Index Scan using groups_live_key on groups g  (cost=0.30..8.32 rows=1 width=40) (actual time=0.002..0.002 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=153
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=20
Planning Time: 1.400 ms
Execution Time: 1.408 ms
```

### gate: no filter, a26

```sql
SELECT count(*) FROM (SELECT 1 FROM ((SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND true AND (((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND true AND (((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND true AND (((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND true AND ((EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $6::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($7::uuid[]))))) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid))) LIMIT 1001)) u LIMIT 1001) c
```

```
Aggregate  (cost=633.27..633.28 rows=1 width=8) (actual time=0.855..0.857 rows=1 loops=1)
  Buffers: shared hit=752
  ->  Limit  (cost=0.55..620.76 rows=1001 width=4) (actual time=0.032..0.787 rows=1001 loops=1)
        Buffers: shared hit=752
        ->  Result  (cost=0.55..682.10 rows=1100 width=4) (actual time=0.031..0.708 rows=1001 loops=1)
              Buffers: shared hit=752
              ->  Append  (cost=0.55..671.10 rows=1100 width=0) (actual time=0.031..0.602 rows=1001 loops=1)
                    Buffers: shared hit=752
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.55..99.72 rows=1001 width=0) (actual time=0.030..0.531 rows=1001 loops=1)
                          Buffers: shared hit=752
                          ->  Limit  (cost=0.55..89.71 rows=1001 width=4) (actual time=0.029..0.449 rows=1001 loops=1)
                                Buffers: shared hit=752
                                ->  Result  (cost=0.55..2234.86 rows=25084 width=4) (actual time=0.029..0.383 rows=1001 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                      Buffers: shared hit=752
                                      ->  Index Only Scan using records_list_group on records r  (cost=0.55..2234.86 rows=25084 width=0) (actual time=0.024..0.285 rows=1001 loops=1)
                                            Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[])))
                                            Heap Fetches: 0
                                            Buffers: shared hit=752
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.59..398.06 rows=87 width=0) (never executed)
                          ->  Limit  (cost=0.59..397.19 rows=87 width=4) (never executed)
                                ->  Result  (cost=0.59..397.19 rows=87 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                      ->  Index Scan using records_list_requester on records r_1  (cost=0.59..397.19 rows=87 width=0) (never executed)
                                            Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                            Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[])))
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.59..55.85 rows=11 width=0) (never executed)
                          ->  Limit  (cost=0.59..55.74 rows=11 width=4) (never executed)
                                ->  Result  (cost=0.59..55.74 rows=11 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                      ->  Index Scan using records_list_assignee on records r_2  (cost=0.59..55.74 rows=11 width=0) (never executed)
                                            Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                            Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[]))))
                    ->  Subquery Scan on "*SELECT* 4"  (cost=103.91..111.97 rows=1 width=0) (never executed)
                          ->  Limit  (cost=103.91..111.96 rows=1 width=4) (never executed)
                                ->  Result  (cost=103.91..111.96 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                      ->  Nested Loop  (cost=103.91..111.96 rows=1 width=0) (never executed)
                                            ->  HashAggregate  (cost=103.44..103.45 rows=1 width=32) (never executed)
                                                  Group Key: acl_share.tenant_id, acl_share.record_id
                                                  ->  Bitmap Heap Scan on record_shares acl_share  (cost=60.46..103.43 rows=1 width=32) (never executed)
                                                        Recheck Cond: (((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[]))))
                                                        Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[]))))
                                                        ->  BitmapOr  (cost=60.43..60.43 rows=13 width=0) (never executed)
                                                              ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (never executed)
                                                                    Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                              ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..56.13 rows=12 width=0) (never executed)
                                                                    Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[])))
                                            ->  Index Scan using records_pkey on records r_3  (cost=0.46..8.49 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (id = acl_share.record_id))
                                                  Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[]))))
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=20
Planning Time: 0.870 ms
Execution Time: 0.948 ms
```

### gate: no filter, no ACL

```sql
SELECT r.tenant_id, r.id, r.entity_definition_id, d.key, r.version, r.schema_version, r.number, r.state,
       r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
       r.data, r.causation_origin_id, coalesce(r.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false),
       r.updated_at::text FROM records r
JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = r.tenant_id AND g.id = r.assignment_group_id
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND true ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $7
```

```
Limit  (cost=1.00..156.40 rows=51 width=1442) (actual time=0.071..0.326 rows=51 loops=1)
  Buffers: shared hit=211
  ->  Result  (cost=1.00..604025.31 rows=198232 width=1442) (actual time=0.069..0.319 rows=51 loops=1)
        One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
        Buffers: shared hit=211
        ->  Nested Loop Left Join  (cost=1.00..602538.57 rows=198232 width=1415) (actual time=0.049..0.282 rows=51 loops=1)
              Buffers: shared hit=211
              ->  Nested Loop  (cost=0.70..537712.24 rows=198232 width=1407) (actual time=0.040..0.163 rows=51 loops=1)
                    Buffers: shared hit=58
                    ->  Index Scan using records_list_updated on records r  (cost=0.42..535226.04 rows=198232 width=1400) (actual time=0.029..0.134 rows=51 loops=1)
                          Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid))
                          Buffers: shared hit=55
                    ->  Materialize  (cost=0.27..8.30 rows=1 width=39) (actual time=0.000..0.000 rows=1 loops=51)
                          Buffers: shared hit=3
                          ->  Index Scan using entity_definitions_number_prefix_key on entity_definitions d  (cost=0.27..8.29 rows=1 width=39) (actual time=0.008..0.009 rows=1 loops=1)
                                Index Cond: (tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                Filter: (id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid)
                                Buffers: shared hit=3
              ->  Result  (cost=0.29..0.32 rows=1 width=40) (actual time=0.002..0.002 rows=1 loops=51)
                    One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                    Buffers: shared hit=153
                    ->  Index Scan using groups_pkey on groups g  (cost=0.29..0.32 rows=1 width=40) (actual time=0.002..0.002 rows=1 loops=51)
                          Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (id = r.assignment_group_id))
                          Buffers: shared hit=153
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=5
Planning Time: 1.054 ms
Execution Time: 0.420 ms
```

### gate: no filter, no ACL

```sql
SELECT count(*) FROM (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND true LIMIT 1001) c
```

```
Aggregate  (cost=85.17..85.18 rows=1 width=8) (actual time=1.159..1.162 rows=1 loops=1)
  Buffers: shared hit=761
  ->  Limit  (cost=0.42..72.66 rows=1001 width=4) (actual time=0.053..1.023 rows=1001 loops=1)
        Buffers: shared hit=761
        ->  Result  (cost=0.42..14305.06 rows=198232 width=4) (actual time=0.051..0.853 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
              Buffers: shared hit=761
              ->  Index Only Scan using records_list_created on records r  (cost=0.42..14305.06 rows=198232 width=0) (actual time=0.039..0.604 rows=1001 loops=1)
                    Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid))
                    Heap Fetches: 0
                    Buffers: shared hit=761
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=5
Planning Time: 0.405 ms
Execution Time: 1.214 ms
```

### text eq 10% (tier v10), a26

```sql
SELECT x.tenant_id, x.id, x.entity_definition_id, d.key, x.version, x.schema_version, x.number, x.state,
       x.requester_id, x.assignee_id, x.assignment_group_id, x.org_unit_id, x.created_by, x.created_at, x.updated_at,
       x.data, x.causation_origin_id, coalesce(x.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false),
       x.sort_key::text FROM (
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (r.px_text_1 = $8::text COLLATE "C") AND (((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) ORDER BY r.px_list_at DESC NULLS FIRST, r.id DESC LIMIT $9)
UNION ALL
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (r.px_text_1 = $8::text COLLATE "C") AND (((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) ORDER BY r.px_list_at DESC NULLS FIRST, r.id DESC LIMIT $9)
UNION ALL
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (r.px_text_1 = $8::text COLLATE "C") AND (((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid))) ORDER BY r.px_list_at DESC NULLS FIRST, r.id DESC LIMIT $9)
UNION ALL
(SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.updated_at AS sort_key FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (r.px_text_1 = $8::text COLLATE "C") AND ((EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $6::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($7::uuid[]))))) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid))) ORDER BY r.px_list_at DESC NULLS FIRST, r.id DESC LIMIT $9)
ORDER BY sort_key DESC NULLS FIRST, id DESC LIMIT $9
) x
JOIN entity_definitions d ON d.tenant_id = x.tenant_id AND d.id = x.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = x.tenant_id AND g.id = x.assignment_group_id
ORDER BY x.sort_key DESC NULLS FIRST, x.id DESC
```

```
Nested Loop Left Join  (cost=2138.32..2155.66 rows=1 width=1450) (actual time=2.117..2.420 rows=51 loops=1)
  Buffers: shared hit=1148
  ->  Nested Loop  (cost=2138.02..2147.33 rows=1 width=1415) (actual time=2.098..2.254 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=995
        ->  Subquery Scan on x  (cost=2137.74..2139.02 rows=1 width=1408) (actual time=2.085..2.137 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=842
              ->  Limit  (cost=2137.74..2137.87 rows=51 width=1408) (actual time=2.083..2.100 rows=51 loops=1)
                    Buffers: shared hit=842
                    ->  Sort  (cost=2137.74..2137.88 rows=57 width=1408) (actual time=2.082..2.094 rows=51 loops=1)
                          Sort Key: "*SELECT* 1_1".sort_key DESC, "*SELECT* 1_1".id DESC
                          Sort Method: quicksort  Memory: 207kB
                          Buffers: shared hit=842
                          ->  Append  (cost=0.46..2136.08 rows=57 width=1408) (actual time=0.039..1.974 rows=91 loops=1)
                                Buffers: shared hit=842
                                ->  Subquery Scan on "*SELECT* 1_1"  (cost=0.46..1570.48 rows=51 width=1408) (actual time=0.038..0.500 rows=51 loops=1)
                                      Buffers: shared hit=205
                                      ->  Limit  (cost=0.46..1569.97 rows=51 width=1416) (actual time=0.037..0.485 rows=51 loops=1)
                                            Buffers: shared hit=205
                                            ->  Result  (cost=0.46..37207.19 rows=1209 width=1416) (actual time=0.037..0.479 rows=51 loops=1)
                                                  One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                                  Buffers: shared hit=205
                                                  ->  Index Scan using records_px_text_1_plain on records r  (cost=0.46..37207.19 rows=1209 width=1408) (actual time=0.034..0.462 rows=51 loops=1)
                                                        Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (px_text_1 = 'v10'::text COLLATE "C"))
                                                        Filter: ((assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[])))
                                                        Rows Removed by Filter: 149
                                                        Buffers: shared hit=205
                                ->  Subquery Scan on "*SELECT* 2"  (cost=397.48..397.53 rows=4 width=1408) (actual time=1.176..1.197 rows=34 loops=1)
                                      Buffers: shared hit=524
                                      ->  Limit  (cost=397.48..397.49 rows=4 width=1416) (actual time=1.174..1.181 rows=34 loops=1)
                                            Buffers: shared hit=524
                                            ->  Sort  (cost=397.48..397.49 rows=4 width=1416) (actual time=1.173..1.177 rows=34 loops=1)
                                                  Sort Key: r_1.px_list_at DESC, r_1.id DESC
                                                  Sort Method: quicksort  Memory: 93kB
                                                  Buffers: shared hit=524
                                                  ->  Result  (cost=0.59..397.44 rows=4 width=1416) (actual time=0.036..1.037 rows=34 loops=1)
                                                        One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                                        Buffers: shared hit=524
                                                        ->  Index Scan using records_list_requester on records r_1  (cost=0.59..397.44 rows=4 width=1408) (actual time=0.033..1.023 rows=34 loops=1)
                                                              Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                              Filter: ((px_text_1 = 'v10'::text COLLATE "C") AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[]))))
                                                              Rows Removed by Filter: 479
                                                              Buffers: shared hit=524
                                ->  Subquery Scan on "*SELECT* 3"  (cost=55.78..55.80 rows=1 width=1408) (actual time=0.147..0.151 rows=6 loops=1)
                                      Buffers: shared hit=68
                                      ->  Limit  (cost=55.78..55.79 rows=1 width=1416) (actual time=0.146..0.148 rows=6 loops=1)
                                            Buffers: shared hit=68
                                            ->  Sort  (cost=55.78..55.79 rows=1 width=1416) (actual time=0.145..0.146 rows=6 loops=1)
                                                  Sort Key: r_2.px_list_at DESC, r_2.id DESC
                                                  Sort Method: quicksort  Memory: 37kB
                                                  Buffers: shared hit=68
                                                  ->  Result  (cost=0.59..55.77 rows=1 width=1416) (actual time=0.072..0.130 rows=6 loops=1)
                                                        One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                                        Buffers: shared hit=68
                                                        ->  Index Scan using records_list_assignee on records r_2  (cost=0.59..55.77 rows=1 width=1408) (actual time=0.068..0.124 rows=6 loops=1)
                                                              Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                              Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (px_text_1 = 'v10'::text COLLATE "C") AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[]))))
                                                              Rows Removed by Filter: 58
                                                              Buffers: shared hit=68
                                ->  Subquery Scan on "*SELECT* 4"  (cost=111.97..111.99 rows=1 width=1408) (actual time=0.110..0.113 rows=0 loops=1)
                                      Buffers: shared hit=45
                                      ->  Limit  (cost=111.97..111.98 rows=1 width=1416) (actual time=0.110..0.112 rows=0 loops=1)
                                            Buffers: shared hit=45
                                            ->  Sort  (cost=111.97..111.98 rows=1 width=1416) (actual time=0.109..0.111 rows=0 loops=1)
                                                  Sort Key: r_3.px_list_at DESC, r_3.id DESC
                                                  Sort Method: quicksort  Memory: 25kB
                                                  Buffers: shared hit=45
                                                  ->  Result  (cost=103.91..111.96 rows=1 width=1416) (actual time=0.106..0.108 rows=0 loops=1)
                                                        One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                                        Buffers: shared hit=45
                                                        ->  Nested Loop  (cost=103.91..111.96 rows=1 width=1408) (actual time=0.105..0.106 rows=0 loops=1)
                                                              Buffers: shared hit=45
                                                              ->  HashAggregate  (cost=103.44..103.45 rows=1 width=32) (actual time=0.073..0.074 rows=3 loops=1)
                                                                    Group Key: acl_share.tenant_id, acl_share.record_id
                                                                    Batches: 1  Memory Usage: 24kB
                                                                    Buffers: shared hit=33
                                                                    ->  Bitmap Heap Scan on record_shares acl_share  (cost=60.46..103.43 rows=1 width=32) (actual time=0.062..0.068 rows=3 loops=1)
                                                                          Recheck Cond: (((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[]))))
                                                                          Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[]))))
                                                                          Heap Blocks: exact=3
                                                                          Buffers: shared hit=33
                                                                          ->  BitmapOr  (cost=60.43..60.43 rows=13 width=0) (actual time=0.054..0.055 rows=0 loops=1)
                                                                                Buffers: shared hit=30
                                                                                ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (actual time=0.013..0.013 rows=3 loops=1)
                                                                                      Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                                                      Buffers: shared hit=2
                                                                                ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..56.13 rows=12 width=0) (actual time=0.040..0.040 rows=0 loops=1)
                                                                                      Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[])))
                                                                                      Buffers: shared hit=28
                                                              ->  Index Scan using records_pkey on records r_3  (cost=0.46..8.50 rows=1 width=1408) (actual time=0.009..0.009 rows=0 loops=3)
                                                                    Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (id = acl_share.record_id))
                                                                    Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (px_text_1 = 'v10'::text COLLATE "C") AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[]))))
                                                                    Rows Removed by Filter: 1
                                                                    Buffers: shared hit=12
        ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.28..8.30 rows=1 width=39) (actual time=0.001..0.001 rows=1 loops=51)
              Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=153
  ->  Index Scan using groups_live_key on groups g  (cost=0.30..8.32 rows=1 width=40) (actual time=0.002..0.002 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=153
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=20
Planning Time: 1.743 ms
Execution Time: 2.582 ms
```

### text eq 10% (tier v10), a26

```sql
SELECT count(*) FROM (SELECT 1 FROM ((SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (r.px_text_1 = $8::text COLLATE "C") AND (((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (r.px_text_1 = $8::text COLLATE "C") AND (((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (r.px_text_1 = $8::text COLLATE "C") AND (((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (r.px_text_1 = $8::text COLLATE "C") AND ((EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $6::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($7::uuid[]))))) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid))) LIMIT 1001)) u LIMIT 1001) c
```

```
Aggregate  (cost=723.75..723.76 rows=1 width=8) (actual time=1.178..1.181 rows=1 loops=1)
  Buffers: shared hit=746
  ->  Limit  (cost=0.42..711.24 rows=1001 width=4) (actual time=0.033..1.083 rows=1001 loops=1)
        Buffers: shared hit=746
        ->  Result  (cost=0.42..715.50 rows=1007 width=4) (actual time=0.033..0.974 rows=1001 loops=1)
              Buffers: shared hit=746
              ->  Append  (cost=0.42..705.43 rows=1007 width=0) (actual time=0.032..0.826 rows=1001 loops=1)
                    Buffers: shared hit=746
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.42..135.17 rows=1001 width=0) (actual time=0.032..0.727 rows=1001 loops=1)
                          Buffers: shared hit=746
                          ->  Limit  (cost=0.42..125.16 rows=1001 width=4) (actual time=0.031..0.613 rows=1001 loops=1)
                                Buffers: shared hit=746
                                ->  Result  (cost=0.42..151.07 rows=1209 width=4) (actual time=0.031..0.522 rows=1001 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                      Buffers: shared hit=746
                                      ->  Index Only Scan using records_px_text_1_grp on records r  (cost=0.42..151.07 rows=1209 width=0) (actual time=0.026..0.385 rows=1001 loops=1)
                                            Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (px_text_1 = 'v10'::text COLLATE "C") AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[])))
                                            Heap Fetches: 0
                                            Buffers: shared hit=746
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.59..397.48 rows=4 width=0) (never executed)
                          ->  Limit  (cost=0.59..397.44 rows=4 width=4) (never executed)
                                ->  Result  (cost=0.59..397.44 rows=4 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                      ->  Index Scan using records_list_requester on records r_1  (cost=0.59..397.44 rows=4 width=0) (never executed)
                                            Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                            Filter: ((px_text_1 = 'v10'::text COLLATE "C") AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[]))))
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.59..55.78 rows=1 width=0) (never executed)
                          ->  Limit  (cost=0.59..55.77 rows=1 width=4) (never executed)
                                ->  Result  (cost=0.59..55.77 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                      ->  Index Scan using records_list_assignee on records r_2  (cost=0.59..55.77 rows=1 width=0) (never executed)
                                            Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                            Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (px_text_1 = 'v10'::text COLLATE "C") AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[]))))
                    ->  Subquery Scan on "*SELECT* 4"  (cost=103.91..111.97 rows=1 width=0) (never executed)
                          ->  Limit  (cost=103.91..111.96 rows=1 width=4) (never executed)
                                ->  Result  (cost=103.91..111.96 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                      ->  Nested Loop  (cost=103.91..111.96 rows=1 width=0) (never executed)
                                            ->  HashAggregate  (cost=103.44..103.45 rows=1 width=32) (never executed)
                                                  Group Key: acl_share.tenant_id, acl_share.record_id
                                                  ->  Bitmap Heap Scan on record_shares acl_share  (cost=60.46..103.43 rows=1 width=32) (never executed)
                                                        Recheck Cond: (((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[]))))
                                                        Filter: (((principal_kind = 'user'::text) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[]))))
                                                        ->  BitmapOr  (cost=60.43..60.43 rows=13 width=0) (never executed)
                                                              ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (never executed)
                                                                    Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid))
                                                              ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..56.13 rows=12 width=0) (never executed)
                                                                    Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[])))
                                            ->  Index Scan using records_pkey on records r_3  (cost=0.46..8.50 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (id = acl_share.record_id))
                                                  Filter: (((requester_id IS NULL) OR (requester_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '59fb22d0-8db4-ebf3-0411-bc5e59f13344'::uuid)) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (px_text_1 = 'v10'::text COLLATE "C") AND ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,969c31f2-d8fe-635a-5a2d-95d39e4e7489,3832b035-38e3-c5dd-ff19-06633840e6e6,42a4e205-033a-0571-9528-b4862c070617,3380ce13-07ca-f993-be7f-051e91a24557,0177f8b5-83ff-1f47-1ebb-c8eb08e44ef7,2f067c2d-b39a-c447-6bd8-6f26d53e8105,7e4b428f-5e9c-b350-5822-954af8729d3a,bc877580-07cd-8d87-e29c-e7008bd74f9e,b4867584-2d37-1b65-7e62-c7eb8682704e,d6fbf387-c222-9213-ed7c-a51046a0fa35,e43d6642-9bbe-05be-b6a6-8d3a87bf4141,60544299-50cd-24ce-634e-edc6cc80d735,9cedca87-6355-9ae5-590f-e07dcb7ecb8f}'::uuid[]))))
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=20
Planning Time: 1.301 ms
Execution Time: 1.265 ms
```

### pk anti-correlated 2% (pk 40, 8,000 oldest), no ACL

```sql
SELECT r.tenant_id, r.id, r.entity_definition_id, d.key, r.version, r.schema_version, r.number, r.state,
       r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
       r.data, r.causation_origin_id, coalesce(r.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false),
       r.updated_at::text FROM records r
JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = r.tenant_id AND g.id = r.assignment_group_id
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND (r.px_num_2 = $7::double precision) ORDER BY r.px_list_at DESC NULLS FIRST, r.id DESC LIMIT $8
```

```
Limit  (cost=5.42..254.38 rows=51 width=1450) (actual time=0.217..1.254 rows=51 loops=1)
  Buffers: shared hit=112
  ->  Result  (cost=5.42..9812.39 rows=2009 width=1450) (actual time=0.215..1.239 rows=51 loops=1)
        One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
        Buffers: shared hit=112
        ->  Nested Loop Left Join  (cost=5.42..9797.32 rows=2009 width=1423) (actual time=0.189..1.159 rows=51 loops=1)
              Join Filter: (g.id = r.assignment_group_id)
              Rows Removed by Join Filter: 1415
              Buffers: shared hit=112
              ->  Nested Loop  (cost=0.70..8055.99 rows=2009 width=1415) (actual time=0.061..0.298 rows=51 loops=1)
                    Buffers: shared hit=58
                    ->  Index Scan using records_px_num_2_plain on records r  (cost=0.42..8022.59 rows=2009 width=1408) (actual time=0.039..0.221 rows=51 loops=1)
                          Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (px_num_2 = '40'::double precision))
                          Buffers: shared hit=55
                    ->  Materialize  (cost=0.27..8.30 rows=1 width=39) (actual time=0.000..0.001 rows=1 loops=51)
                          Buffers: shared hit=3
                          ->  Index Scan using entity_definitions_number_prefix_key on entity_definitions d  (cost=0.27..8.29 rows=1 width=39) (actual time=0.015..0.017 rows=1 loops=1)
                                Index Cond: (tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                Filter: (id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid)
                                Buffers: shared hit=3
              ->  Materialize  (cost=4.71..144.29 rows=53 width=40) (actual time=0.001..0.009 rows=29 loops=51)
                    Buffers: shared hit=54
                    ->  Result  (cost=4.71..144.03 rows=53 width=40) (actual time=0.055..0.275 rows=53 loops=1)
                          One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                          Buffers: shared hit=54
                          ->  Bitmap Heap Scan on groups g  (cost=4.71..144.03 rows=53 width=40) (actual time=0.051..0.254 rows=53 loops=1)
                                Recheck Cond: (tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                Heap Blocks: exact=52
                                Buffers: shared hit=54
                                ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.68 rows=53 width=0) (actual time=0.031..0.031 rows=53 loops=1)
                                      Index Cond: (tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
                                      Buffers: shared hit=2
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=5
Planning Time: 0.803 ms
Execution Time: 1.375 ms
```

### pk anti-correlated 2% (pk 40, 8,000 oldest), no ACL

```sql
SELECT count(*) FROM (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) OR (r.assignee_id IS NOT NULL AND r.assignee_id = $4::uuid) OR EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $5::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($6::uuid[]))))) OR true) AND (r.px_num_2 = $7::double precision) LIMIT 1001) c
```

```
Aggregate  (cost=129.13..129.14 rows=1 width=8) (actual time=1.190..1.192 rows=1 loops=1)
  Buffers: shared hit=768
  ->  Limit  (cost=0.42..116.62 rows=1001 width=4) (actual time=0.050..1.052 rows=1001 loops=1)
        Buffers: shared hit=768
        ->  Result  (cost=0.42..233.63 rows=2009 width=4) (actual time=0.048..0.876 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid)
              Buffers: shared hit=768
              ->  Index Only Scan using records_px_num_2_plain on records r  (cost=0.42..233.63 rows=2009 width=0) (actual time=0.037..0.624 rows=1001 loops=1)
                    Index Cond: ((tenant_id = '92413777-f90e-4396-ba41-b16bcde80d22'::uuid) AND (entity_definition_id = '01a23bf0-b2e3-7ec6-9b18-8f49895d6e66'::uuid) AND (px_num_2 = '40'::double precision))
                    Heap Fetches: 0
                    Buffers: shared hit=768
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=5
Planning Time: 0.323 ms
Execution Time: 1.241 ms
```
