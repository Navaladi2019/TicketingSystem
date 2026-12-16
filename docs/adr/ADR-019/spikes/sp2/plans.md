# SP-2 plans at 800,000 records

`EXPLAIN (ANALYZE, BUFFERS)` as `nava_worker` with row-level security, straight after the seed and `VACUUM`, one session. Only the deciding statement of each step is shown; `sh bench/adr019-sp2/run.sh explain` prints all of them.

## least_open, team of 10, large tenant

```text
 Limit (actual time=15.582..15.587 rows=1 loops=1)
   Buffers: shared hit=1066 read=1
   I/O Timings: shared read=0.016
   ->  Sort (actual time=15.581..15.584 rows=1 loops=1)
         Sort Key: (count(*)), m.principal_id
         Sort Method: top-N heapsort  Memory: 25kB
         Buffers: shared hit=1066 read=1
         I/O Timings: shared read=0.016
         ->  Result (actual time=1.140..15.545 rows=10 loops=1)
               One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
               Buffers: shared hit=1063 read=1
               I/O Timings: shared read=0.016
               ->  Nested Loop (actual time=1.133..15.533 rows=10 loops=1)
                     Buffers: shared hit=1063 read=1
                     I/O Timings: shared read=0.016
                     ->  Nested Loop (actual time=1.112..15.403 rows=10 loops=1)
                           Buffers: shared hit=1033 read=1
                           I/O Timings: shared read=0.016
                           ->  Index Only Scan using group_members_pkey on group_members m (actual time=0.035..0.044 rows=10 loops=1)
                                 Index Cond: ((tenant_id = '…'::uuid) AND (group_id = '…'::uuid))
                                 Heap Fetches: 0
                                 Buffers: shared hit=2 read=1
                                 I/O Timings: shared read=0.016
                           ->  Aggregate (actual time=1.533..1.534 rows=1 loops=10)
                                 Buffers: shared hit=1031
                                 ->  Result (actual time=0.026..1.285 rows=2659 loops=10)
                                       One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
                                       Buffers: shared hit=1031
                                       ->  Index Only Scan using records_assignee_state on records r (actual time=0.021..0.952 rows=2659 loops=10)
                                             Index Cond: ((tenant_id = '…'::uuid) AND (assignee_id = m.principal_id) AND (state = 'open'::text))
                                             Heap Fetches: 977
                                             Buffers: shared hit=1031
                     ->  Index Scan using principals_tenant_id_kind_key on principals p (actual time=0.009..0.009 rows=1 loops=10)
                           Index Cond: ((tenant_id = '…'::uuid) AND (id = m.principal_id))
                           Filter: (deleted_at IS NULL)
                           Buffers: shared hit=30
 Planning:
   Buffers: shared hit=19
 Planning Time: 0.538 ms
 Execution Time: 15.644 ms
```

## least_open, team of 200, large tenant

```text
 Limit (actual time=10.891..10.898 rows=1 loops=1)
   Buffers: shared hit=1936
   ->  Sort (actual time=10.889..10.894 rows=1 loops=1)
         Sort Key: (count(*)), m.principal_id
         Sort Method: top-N heapsort  Memory: 25kB
         Buffers: shared hit=1936
         ->  Result (actual time=0.353..10.839 rows=200 loops=1)
               One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
               Buffers: shared hit=1936
               ->  Nested Loop (actual time=0.348..10.794 rows=200 loops=1)
                     Buffers: shared hit=1936
                     ->  Hash Join (actual time=0.182..0.385 rows=200 loops=1)
                           Hash Cond: (p.id = m.principal_id)
                           Buffers: shared hit=49
                           ->  Bitmap Heap Scan on principals p (actual time=0.036..0.194 rows=260 loops=1)
                                 Recheck Cond: (tenant_id = '…'::uuid)
                                 Filter: (deleted_at IS NULL)
                                 Heap Blocks: exact=39
                                 Buffers: shared hit=43
                                 ->  Bitmap Index Scan on principals_tenant_id_kind_key (actual time=0.024..0.025 rows=260 loops=1)
                                       Index Cond: (tenant_id = '…'::uuid)
                                       Buffers: shared hit=4
                           ->  Hash (actual time=0.093..0.094 rows=200 loops=1)
                                 Buckets: 1024  Batches: 1  Memory Usage: 21kB
                                 Buffers: shared hit=6
                                 ->  Index Only Scan using group_members_pkey on group_members m (actual time=0.019..0.058 rows=200 loops=1)
                                       Index Cond: ((tenant_id = '…'::uuid) AND (group_id = '…'::uuid))
                                       Heap Fetches: 0
                                       Buffers: shared hit=6
                     ->  Aggregate (actual time=0.052..0.052 rows=1 loops=200)
                           Buffers: shared hit=1887
                           ->  Result (actual time=0.005..0.041 rows=134 loops=200)
                                 One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
                                 Buffers: shared hit=1887
                                 ->  Index Only Scan using records_assignee_state on records r (actual time=0.004..0.025 rows=134 loops=200)
                                       Index Cond: ((tenant_id = '…'::uuid) AND (assignee_id = m.principal_id) AND (state = 'open'::text))
                                       Heap Fetches: 983
                                       Buffers: shared hit=1887
 Planning:
   Buffers: shared hit=9
 Planning Time: 0.428 ms
 Execution Time: 10.970 ms
```

## count, 1 link deep, ordinary record

```text
 Aggregate (actual time=0.023..0.024 rows=1 loops=1)
   Buffers: shared hit=3
   ->  Result (actual time=0.021..0.022 rows=0 loops=1)
         One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
         Buffers: shared hit=3
         ->  Nested Loop (actual time=0.016..0.016 rows=0 loops=1)
               Buffers: shared hit=3
               ->  Index Only Scan using record_links_source_type on record_links l1 (actual time=0.015..0.015 rows=0 loops=1)
                     Index Cond: ((tenant_id = '…'::uuid) AND (source_record_id = '…'::uuid) AND (link_type = 'A'::text))
                     Heap Fetches: 0
                     Buffers: shared hit=3
               ->  Index Scan using records_pkey on records r (never executed)
                     Index Cond: ((tenant_id = '…'::uuid) AND (id = l1.target_record_id))
                     Filter: (state = 'open'::text)
 Planning:
   Buffers: shared hit=13
 Planning Time: 0.396 ms
 Execution Time: 0.054 ms
```

## least_open, team of 200, small tenant

```text
 Limit (actual time=2.166..2.170 rows=1 loops=1)
   Buffers: shared hit=649
   ->  Sort (actual time=2.164..2.168 rows=1 loops=1)
         Sort Key: (count(*)), m.principal_id
         Sort Method: top-N heapsort  Memory: 25kB
         Buffers: shared hit=649
         ->  Result (actual time=0.220..2.120 rows=200 loops=1)
               One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
               Buffers: shared hit=649
               ->  Nested Loop (actual time=0.213..2.077 rows=200 loops=1)
                     Buffers: shared hit=649
                     ->  Hash Join (actual time=0.179..0.343 rows=200 loops=1)
                           Hash Cond: (p.id = m.principal_id)
                           Buffers: shared hit=47
                           ->  Bitmap Heap Scan on principals p (actual time=0.037..0.175 rows=260 loops=1)
                                 Recheck Cond: (tenant_id = '…'::uuid)
                                 Filter: (deleted_at IS NULL)
                                 Heap Blocks: exact=39
                                 Buffers: shared hit=42
                                 ->  Bitmap Index Scan on principals_tenant_id_kind_key (actual time=0.023..0.024 rows=260 loops=1)
                                       Index Cond: (tenant_id = '…'::uuid)
                                       Buffers: shared hit=3
                           ->  Hash (actual time=0.098..0.099 rows=200 loops=1)
                                 Buckets: 1024  Batches: 1  Memory Usage: 21kB
                                 Buffers: shared hit=5
                                 ->  Index Only Scan using group_members_pkey on group_members m (actual time=0.022..0.061 rows=200 loops=1)
                                       Index Cond: ((tenant_id = '…'::uuid) AND (group_id = '…'::uuid))
                                       Heap Fetches: 0
                                       Buffers: shared hit=5
                     ->  Aggregate (actual time=0.008..0.008 rows=1 loops=200)
                           Buffers: shared hit=602
                           ->  Result (actual time=0.003..0.007 rows=15 loops=200)
                                 One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
                                 Buffers: shared hit=602
                                 ->  Index Only Scan using records_assignee_state on records r (actual time=0.002..0.004 rows=15 loops=200)
                                       Index Cond: ((tenant_id = '…'::uuid) AND (assignee_id = m.principal_id) AND (state = 'open'::text))
                                       Heap Fetches: 1
                                       Buffers: shared hit=602
 Planning:
   Buffers: shared hit=9
 Planning Time: 0.480 ms
 Execution Time: 2.237 ms
```

## exists, 2 links deep, from the target record with 10,000 links

```text
 Result (actual time=0.185..0.186 rows=1 loops=1)
   Buffers: shared hit=26
   InitPlan 1 (returns $2)
     ->  Result (actual time=0.183..0.184 rows=1 loops=1)
           One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
           Buffers: shared hit=26
           ->  Nested Loop (actual time=0.178..0.179 rows=1 loops=1)
                 Buffers: shared hit=26
                 ->  Nested Loop (actual time=0.071..0.106 rows=3 loops=1)
                       Buffers: shared hit=14
                       ->  Index Only Scan using record_links_target_type on record_links l1 (actual time=0.029..0.030 rows=3 loops=1)
                             Index Cond: ((tenant_id = '…'::uuid) AND (target_record_id = '…'::uuid) AND (link_type = 'A'::text))
                             Heap Fetches: 0
                             Buffers: shared hit=4
                       ->  Index Only Scan using record_links_target_type on record_links l2 (actual time=0.024..0.024 rows=1 loops=3)
                             Index Cond: ((tenant_id = '…'::uuid) AND (target_record_id = l1.source_record_id) AND (link_type = 'B'::text))
                             Heap Fetches: 0
                             Buffers: shared hit=10
                 ->  Index Scan using records_pkey on records r (actual time=0.024..0.024 rows=0 loops=3)
                       Index Cond: ((tenant_id = '…'::uuid) AND (id = l2.source_record_id))
                       Filter: (state = 'open'::text)
                       Rows Removed by Filter: 1
                       Buffers: shared hit=12
 Planning:
   Buffers: shared hit=11
 Planning Time: 0.668 ms
 Execution Time: 0.222 ms
```

## count, 1 link deep, from the record with 10,000 links

```text
 Aggregate (actual time=65.907..65.912 rows=1 loops=1)
   Buffers: shared hit=40196 read=8
   I/O Timings: shared read=0.278
   ->  Result (actual time=0.073..65.217 rows=2000 loops=1)
         One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
         Buffers: shared hit=40196 read=8
         I/O Timings: shared read=0.278
         ->  Nested Loop (actual time=0.067..64.757 rows=2000 loops=1)
               Buffers: shared hit=40196 read=8
               I/O Timings: shared read=0.278
               ->  Index Only Scan using record_links_source_type on record_links l1 (actual time=0.025..3.988 rows=10000 loops=1)
                     Index Cond: ((tenant_id = '…'::uuid) AND (source_record_id = '…'::uuid) AND (link_type = 'A'::text))
                     Heap Fetches: 0
                     Buffers: shared hit=125 read=8
                     I/O Timings: shared read=0.278
               ->  Index Scan using records_pkey on records r (actual time=0.006..0.006 rows=0 loops=10000)
                     Index Cond: ((tenant_id = '…'::uuid) AND (id = l1.target_record_id))
                     Filter: (state = 'open'::text)
                     Rows Removed by Filter: 1
                     Buffers: shared hit=40065
 Planning:
   Buffers: shared hit=10
 Planning Time: 0.450 ms
 Execution Time: 65.972 ms
```

## count, 2 links deep, from the target record with 10,000 links

```text
 Aggregate (actual time=114.452..114.455 rows=1 loops=1)
   Buffers: shared hit=70173
   ->  Sort (actual time=114.041..114.185 rows=2000 loops=1)
         Sort Key: r.id
         Sort Method: quicksort  Memory: 95kB
         Buffers: shared hit=70173
         ->  Result (actual time=0.111..113.380 rows=2000 loops=1)
               One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
               Buffers: shared hit=70173
               ->  Nested Loop (actual time=0.105..112.992 rows=2000 loops=1)
                     Buffers: shared hit=70173
                     ->  Nested Loop (actual time=0.047..50.378 rows=10000 loops=1)
                           Buffers: shared hit=30129
                           ->  Index Only Scan using record_links_target_type on record_links l1 (actual time=0.033..2.476 rows=10000 loops=1)
                                 Index Cond: ((tenant_id = '…'::uuid) AND (target_record_id = '…'::uuid) AND (link_type = 'A'::text))
                                 Heap Fetches: 0
                                 Buffers: shared hit=128
                           ->  Index Only Scan using record_links_target_type on record_links l2 (actual time=0.004..0.004 rows=1 loops=10000)
                                 Index Cond: ((tenant_id = '…'::uuid) AND (target_record_id = l1.source_record_id) AND (link_type = 'B'::text))
                                 Heap Fetches: 0
                                 Buffers: shared hit=30001
                     ->  Index Scan using records_pkey on records r (actual time=0.006..0.006 rows=0 loops=10000)
                           Index Cond: ((tenant_id = '…'::uuid) AND (id = l2.source_record_id))
                           Filter: (state = 'open'::text)
                           Rows Removed by Filter: 1
                           Buffers: shared hit=40038
 Planning:
   Buffers: shared hit=11
 Planning Time: 0.753 ms
 Execution Time: 114.514 ms
```

## publish: the foreign key's check for type D (no links), large tenant

```text
 LockRows (actual time=47.390..47.392 rows=0 loops=1)
   Buffers: shared hit=9660 read=4
   I/O Timings: shared read=0.044
   ->  Index Scan using record_links_source_type on record_links x (actual time=47.389..47.390 rows=0 loops=1)
         Index Cond: ((tenant_id = '…'::uuid) AND (link_type = 'D'::text))
         Filter: ((NOT single_source) AND (NOT single_target))
         Buffers: shared hit=9660 read=4
         I/O Timings: shared read=0.044
 Planning:
   Buffers: shared hit=1
 Planning Time: 0.073 ms
 Execution Time: 47.413 ms
(12 rows)
```

# Second run (ADR-019-A1)

Same method, straight after restoring the seed, so many pages were still read from disk.

## least_open from kept counts, team of 10, large tenant

```text
 Limit (actual time=0.864..0.868 rows=1 loops=1)
   Buffers: shared hit=63 read=31
   I/O Timings: shared read=0.391
   ->  Sort (actual time=0.861..0.864 rows=1 loops=1)
         Sort Key: (COALESCE((sum(c.n)), '0'::numeric)), (md5(((gm.principal_id)::text || '…'::text)))
         Sort Method: top-N heapsort  Memory: 25kB
         Buffers: shared hit=63 read=31
         I/O Timings: shared read=0.391
         ->  Result (actual time=0.427..0.818 rows=9 loops=1)
               One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
               Buffers: shared hit=57 read=31
               I/O Timings: shared read=0.391
               ->  Nested Loop Left Join (actual time=0.378..0.749 rows=9 loops=1)
                     Buffers: shared hit=57 read=31
                     I/O Timings: shared read=0.391
                     ->  Nested Loop Left Join (actual time=0.290..0.452 rows=9 loops=1)
                           Join Filter: (v.principal_id = gm.principal_id)
                           Rows Removed by Join Filter: 117
                           Filter: COALESCE(v.available, true)
                           Rows Removed by Filter: 1
                           Buffers: shared hit=42 read=10
                           I/O Timings: shared read=0.190
                           ->  Nested Loop (actual time=0.228..0.270 rows=10 loops=1)
                                 Buffers: shared hit=25 read=8
                                 I/O Timings: shared read=0.164
                                 ->  Index Only Scan using group_members_pkey on group_members gm (actual time=0.116..0.119 rows=10 loops=1)
                                       Index Cond: ((tenant_id = '…'::uuid) AND (group_id = '…'::uuid))
                                       Heap Fetches: 0
                                       Buffers: shared read=3
                                       I/O Timings: shared read=0.091
                                 ->  Index Scan using principals_tenant_id_kind_key on principals p (actual time=0.014..0.014 rows=1 loops=10)
                                       Index Cond: ((tenant_id = '…'::uuid) AND (id = gm.principal_id) AND (kind = 'user'::text))
                                       Filter: (enabled AND (deleted_at IS NULL))
                                       Buffers: shared hit=25 read=5
                                       I/O Timings: shared read=0.073
                           ->  Result (actual time=0.006..0.016 rows=12 loops=10)
                                 One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
                                 Buffers: shared hit=17 read=2
                                 I/O Timings: shared read=0.026
                                 ->  Seq Scan on assignment_availability v (actual time=0.004..0.013 rows=12 loops=10)
                                       Filter: (tenant_id = '…'::uuid)
                                       Rows Removed by Filter: 105
                                       Buffers: shared hit=17 read=2
                                       I/O Timings: shared read=0.026
                     ->  Aggregate (actual time=0.032..0.032 rows=1 loops=9)
                           Buffers: shared hit=15 read=21
                           I/O Timings: shared read=0.201
                           ->  Result (actual time=0.030..0.031 rows=1 loops=9)
                                 One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
                                 Buffers: shared hit=15 read=21
                                 I/O Timings: shared read=0.201
                                 ->  Index Scan using assignee_state_count_pkey on assignee_state_count c (actual time=0.029..0.029 rows=1 loops=9)
                                       Index Cond: ((tenant_id = '…'::uuid) AND (principal_id = gm.principal_id) AND (entity_definition_id = '…'::uuid))
                                       Filter: (state = ANY ('{open}'::text[]))
                                       Rows Removed by Filter: 1
                                       Buffers: shared hit=15 read=21
                                       I/O Timings: shared read=0.201
 Planning:
   Buffers: shared hit=339 read=23 dirtied=1
   I/O Timings: shared read=0.391
 Planning Time: 1.596 ms
 Execution Time: 1.077 ms
(62 rows)
```

## least_open from kept counts, team of 200, large tenant

```text
 Limit (actual time=3.245..3.249 rows=1 loops=1)
   Buffers: shared hit=665 read=146
   I/O Timings: shared read=1.109
   ->  Sort (actual time=3.244..3.248 rows=1 loops=1)
         Sort Key: (COALESCE((sum(c.n)), '0'::numeric)), (md5(((gm.principal_id)::text || '…'::text)))
         Sort Method: top-N heapsort  Memory: 25kB
         Buffers: shared hit=665 read=146
         I/O Timings: shared read=1.109
         ->  Result (actual time=0.386..3.185 rows=190 loops=1)
               One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
               Buffers: shared hit=665 read=146
               I/O Timings: shared read=1.109
               ->  Nested Loop Left Join (actual time=0.363..2.775 rows=190 loops=1)
                     Buffers: shared hit=665 read=146
                     I/O Timings: shared read=1.109
                     ->  Hash Left Join (actual time=0.329..0.860 rows=190 loops=1)
                           Hash Cond: (gm.principal_id = v.principal_id)
                           Filter: COALESCE(v.available, true)
                           Rows Removed by Filter: 10
                           Buffers: shared hit=7 read=45
                           I/O Timings: shared read=0.323
                           ->  Hash Join (actual time=0.287..0.760 rows=200 loops=1)
                                 Hash Cond: (p.id = gm.principal_id)
                                 Buffers: shared hit=5 read=45
                                 I/O Timings: shared read=0.323
                                 ->  Bitmap Heap Scan on principals p (actual time=0.047..0.549 rows=261 loops=1)
                                       Recheck Cond: (tenant_id = '…'::uuid)
                                       Filter: (enabled AND (deleted_at IS NULL) AND (kind = 'user'::text))
                                       Heap Blocks: exact=40
                                       Buffers: shared hit=3 read=41
                                       I/O Timings: shared read=0.297
                                       ->  Bitmap Index Scan on principals_keycloak_user_key (actual time=0.037..0.037 rows=261 loops=1)
                                             Index Cond: (tenant_id = '…'::uuid)
                                             Buffers: shared read=4
                                             I/O Timings: shared read=0.014
                                 ->  Hash (actual time=0.118..0.119 rows=200 loops=1)
                                       Buckets: 1024  Batches: 1  Memory Usage: 21kB
                                       Buffers: shared hit=2 read=4
                                       I/O Timings: shared read=0.027
                                       ->  Index Only Scan using group_members_pkey on group_members gm (actual time=0.035..0.078 rows=200 loops=1)
                                             Index Cond: ((tenant_id = '…'::uuid) AND (group_id = '…'::uuid))
                                             Heap Fetches: 0
                                             Buffers: shared hit=2 read=4
                                             I/O Timings: shared read=0.027
                           ->  Hash (actual time=0.025..0.026 rows=13 loops=1)
                                 Buckets: 1024  Batches: 1  Memory Usage: 9kB
                                 Buffers: shared hit=2
                                 ->  Result (actual time=0.007..0.020 rows=13 loops=1)
                                       One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
                                       Buffers: shared hit=2
                                       ->  Seq Scan on assignment_availability v (actual time=0.004..0.014 rows=13 loops=1)
                                             Filter: (tenant_id = '…'::uuid)
                                             Rows Removed by Filter: 117
                                             Buffers: shared hit=2
                     ->  Aggregate (actual time=0.010..0.010 rows=1 loops=190)
                           Buffers: shared hit=658 read=101
                           I/O Timings: shared read=0.786
                           ->  Result (actual time=0.009..0.009 rows=1 loops=190)
                                 One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
                                 Buffers: shared hit=658 read=101
                                 I/O Timings: shared read=0.786
                                 ->  Index Scan using assignee_state_count_pkey on assignee_state_count c (actual time=0.008..0.008 rows=1 loops=190)
                                       Index Cond: ((tenant_id = '…'::uuid) AND (principal_id = gm.principal_id) AND (entity_definition_id = '…'::uuid))
                                       Filter: (state = ANY ('{open}'::text[]))
                                       Rows Removed by Filter: 1
                                       Buffers: shared hit=658 read=101
                                       I/O Timings: shared read=0.786
 Planning Time: 0.366 ms
 Execution Time: 3.321 ms
(69 rows)
```

## the record update with the count trigger

```text
 Update on records (actual time=5.052..5.053 rows=0 loops=1)
   Buffers: shared hit=422 read=92 dirtied=12
   I/O Timings: shared read=1.013
   ->  Result (actual time=0.022..0.024 rows=1 loops=1)
         One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
         Buffers: shared hit=4
         ->  Index Scan using records_pkey on records (actual time=0.014..0.016 rows=1 loops=1)
               Index Cond: ((tenant_id = '…'::uuid) AND (id = '…'::uuid))
               Filter: (version = '1'::bigint)
               Buffers: shared hit=4
 Planning:
   Buffers: shared hit=19 read=1
   I/O Timings: shared read=0.051
 Planning Time: 0.293 ms
 Trigger for constraint records_assignee_fkey: time=0.210 calls=1
 Trigger records_assignee_count_upd: time=0.647 calls=1
 Trigger records_field_values_sync: time=0.496 calls=1
 Trigger records_px_slots_sync: time=4.109 calls=1
 Execution Time: 6.551 ms
(19 rows)
```

## workflow, 10,000 links, count, 1 link deep

```text
 Result (actual time=0.901..0.903 rows=1 loops=1)
   Buffers: shared read=17
   I/O Timings: shared read=0.246
   CTE l1
     ->  Limit (actual time=0.101..0.622 rows=1001 loops=1)
           Buffers: shared read=17
           I/O Timings: shared read=0.246
           ->  Result (actual time=0.101..0.539 rows=1001 loops=1)
                 One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
                 Buffers: shared read=17
                 I/O Timings: shared read=0.246
                 ->  Index Only Scan using record_links_source_type on record_links (actual time=0.097..0.435 rows=1001 loops=1)
                       Index Cond: ((tenant_id = '…'::uuid) AND (source_record_id = '…'::uuid) AND (link_type = 'A'::text))
                       Heap Fetches: 0
                       Buffers: shared read=17
                       I/O Timings: shared read=0.246
   InitPlan 2 (returns $1)
     ->  Aggregate (actual time=0.899..0.899 rows=1 loops=1)
           Buffers: shared read=17
           I/O Timings: shared read=0.246
           ->  CTE Scan on l1 (actual time=0.103..0.832 rows=1001 loops=1)
                 Buffers: shared read=17
                 I/O Timings: shared read=0.246
   InitPlan 3 (returns $3)
     ->  Aggregate (never executed)
           ->  Sort (never executed)
                 Sort Key: r.id
                 ->  Result (never executed)
                       One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
                       ->  Nested Loop (never executed)
                             ->  CTE Scan on l1 l1_1 (never executed)
                             ->  Index Scan using records_pkey on records r (never executed)
                                   Index Cond: ((tenant_id = '…'::uuid) AND (id = l1_1.id))
                                   Filter: (state = 'open'::text)
 Planning:
   Buffers: shared hit=145 read=10 dirtied=2
   I/O Timings: shared read=0.143
 Planning Time: 0.833 ms
 Execution Time: 0.954 ms
(39 rows)
```

## reader, exactly 5,000 links read, 2 links deep

```text
 Result (actual time=78.386..78.407 rows=1 loops=1)
   Buffers: shared hit=19642 read=3374
   I/O Timings: shared read=33.748
   CTE l1
     ->  Limit (actual time=0.109..0.544 rows=1000 loops=1)
           Buffers: shared hit=3 read=12
           I/O Timings: shared read=0.194
           ->  Result (actual time=0.108..0.467 rows=1000 loops=1)
                 One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
                 Buffers: shared hit=3 read=12
                 I/O Timings: shared read=0.194
                 ->  Index Only Scan using record_links_source_type on record_links (actual time=0.103..0.366 rows=1000 loops=1)
                       Index Cond: ((tenant_id = '…'::uuid) AND (source_record_id = '…'::uuid) AND (link_type = 'A'::text))
                       Heap Fetches: 0
                       Buffers: shared hit=3 read=12
                       I/O Timings: shared read=0.194
   CTE v1
     ->  Limit (actual time=0.183..7.339 rows=1000 loops=1)
           Buffers: shared hit=3914 read=86
           I/O Timings: shared read=1.181
           InitPlan 2 (returns $1)
             ->  Aggregate (actual time=0.136..0.138 rows=1 loops=1)
                   ->  CTE Scan on l1 (actual time=0.000..0.078 rows=1000 loops=1)
           ->  Result (actual time=0.182..7.213 rows=1000 loops=1)
                 One-Time Filter: ($1 <= 5000)
                 Buffers: shared hit=3914 read=86
                 I/O Timings: shared read=1.181
                 ->  Nested Loop (actual time=0.045..6.921 rows=1000 loops=1)
                       Buffers: shared hit=3914 read=86
                       I/O Timings: shared read=1.181
                       ->  CTE Scan on l1 l1_1 (actual time=0.000..0.130 rows=1000 loops=1)
                       ->  Result (actual time=0.006..0.006 rows=1 loops=1000)
                             One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
                             Buffers: shared hit=3914 read=86
                             I/O Timings: shared read=1.181
                             ->  Index Scan using records_pkey on records r (actual time=0.005..0.005 rows=1 loops=1000)
                                   Index Cond: ((tenant_id = '…'::uuid) AND (id = l1_1.id))
                                   Filter: (((requester_id IS NOT NULL) AND (requester_id = ANY ('{0014cb0f-e847-4973-e3bd-2b244c4df27d}'::uuid[]))) OR ((assignee_id IS NOT NULL) AND (assignee_id = ANY ('{0014cb0f-e847-4973-e3bd-2b244c4df27d}'::uuid[]))) OR ((assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{}'::uuid[]))))
                                   Buffers: shared hit=3914 read=86
                                   I/O Timings: shared read=1.181
   CTE l2
     ->  Limit (actual time=0.344..15.999 rows=4000 loops=1)
           Buffers: shared hit=2151 read=850
           I/O Timings: shared read=9.071
           InitPlan 4 (returns $4)
             ->  Aggregate (actual time=0.154..0.155 rows=1 loops=1)
                   ->  CTE Scan on v1 (actual time=0.001..0.095 rows=1000 loops=1)
           InitPlan 5 (returns $5)
             ->  Aggregate (actual time=0.135..0.136 rows=1 loops=1)
                   ->  CTE Scan on l1 l1_2 (actual time=0.000..0.077 rows=1000 loops=1)
           ->  Result (actual time=0.207..15.419 rows=4000 loops=1)
                 One-Time Filter: (($4 <= 1000) AND ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid))
                 Buffers: shared hit=2151 read=850
                 I/O Timings: shared read=9.071
                 ->  Nested Loop (actual time=0.049..14.738 rows=4000 loops=1)
                       Buffers: shared hit=2151 read=850
                       I/O Timings: shared read=9.071
                       ->  CTE Scan on v1 v1_1 (actual time=0.001..0.176 rows=1000 loops=1)
                       ->  Index Only Scan using record_links_source_type on record_links l (actual time=0.013..0.014 rows=4 loops=1000)
                             Index Cond: ((tenant_id = '…'::uuid) AND (source_record_id = v1_1.id) AND (link_type = 'B'::text))
                             Heap Fetches: 0
                             Buffers: shared hit=2151 read=850
                             I/O Timings: shared read=9.071
   CTE v2
     ->  Limit (actual time=2.540..51.861 rows=100 loops=1)
           Buffers: shared hit=13574 read=2426
           I/O Timings: shared read=23.302
           InitPlan 7 (returns $8)
             ->  Aggregate (actual time=0.143..0.144 rows=1 loops=1)
                   ->  CTE Scan on l1 l1_3 (actual time=0.001..0.083 rows=1000 loops=1)
           InitPlan 8 (returns $9)
             ->  Aggregate (actual time=0.559..0.559 rows=1 loops=1)
                   ->  CTE Scan on l2 (actual time=0.001..0.330 rows=4000 loops=1)
           ->  Result (actual time=2.538..51.814 rows=100 loops=1)
                 One-Time Filter: (($8 + $9) <= 5000)
                 Buffers: shared hit=13574 read=2426
                 I/O Timings: shared read=23.302
                 ->  Nested Loop (actual time=1.833..51.074 rows=100 loops=1)
                       Buffers: shared hit=13574 read=2426
                       I/O Timings: shared read=23.302
                       ->  CTE Scan on l2 l2_1 (actual time=0.001..0.759 rows=4000 loops=1)
                       ->  Result (actual time=0.012..0.012 rows=0 loops=4000)
                             One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
                             Buffers: shared hit=13574 read=2426
                             I/O Timings: shared read=23.302
                             ->  Index Scan using records_pkey on records r_1 (actual time=0.011..0.011 rows=0 loops=4000)
                                   Index Cond: ((tenant_id = '…'::uuid) AND (id = l2_1.id))
                                   Filter: (((requester_id IS NOT NULL) AND (requester_id = ANY ('{0014cb0f-e847-4973-e3bd-2b244c4df27d}'::uuid[]))) OR ((assignee_id IS NOT NULL) AND (assignee_id = ANY ('{0014cb0f-e847-4973-e3bd-2b244c4df27d}'::uuid[]))) OR ((assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{}'::uuid[]))))
                                   Rows Removed by Filter: 1
                                   Buffers: shared hit=13574 read=2426
                                   I/O Timings: shared read=23.302
   InitPlan 10 (returns $12)
     ->  Aggregate (actual time=0.803..0.804 rows=1 loops=1)
           Buffers: shared hit=3 read=12
           I/O Timings: shared read=0.194
           ->  CTE Scan on l1 l1_4 (actual time=0.112..0.739 rows=1000 loops=1)
                 Buffers: shared hit=3 read=12
                 I/O Timings: shared read=0.194
   InitPlan 11 (returns $13)
     ->  Aggregate (actual time=7.801..7.801 rows=1 loops=1)
           Buffers: shared hit=3914 read=86
           I/O Timings: shared read=1.181
           ->  CTE Scan on v1 v1_2 (actual time=0.185..7.664 rows=1000 loops=1)
                 Buffers: shared hit=3914 read=86
                 I/O Timings: shared read=1.181
   InitPlan 12 (returns $14)
     ->  Aggregate (actual time=0.139..0.140 rows=1 loops=1)
           ->  CTE Scan on l1 l1_5 (actual time=0.000..0.080 rows=1000 loops=1)
   InitPlan 13 (returns $15)
     ->  Aggregate (actual time=17.560..17.561 rows=1 loops=1)
           Buffers: shared hit=2151 read=850
           I/O Timings: shared read=9.071
           ->  CTE Scan on l2 l2_2 (actual time=0.346..17.165 rows=4000 loops=1)
                 Buffers: shared hit=2151 read=850
                 I/O Timings: shared read=9.071
   InitPlan 14 (returns $16)
     ->  Aggregate (actual time=52.010..52.010 rows=1 loops=1)
           Buffers: shared hit=13574 read=2426
           I/O Timings: shared read=23.302
           ->  CTE Scan on v2 (actual time=2.544..51.942 rows=100 loops=1)
                 Buffers: shared hit=13574 read=2426
                 I/O Timings: shared read=23.302
   InitPlan 15 (returns $17)
     ->  Aggregate (actual time=0.056..0.057 rows=1 loops=1)
           ->  Sort (actual time=0.040..0.045 rows=100 loops=1)
                 Sort Key: v2_1.id
                 Sort Method: quicksort  Memory: 29kB
                 ->  CTE Scan on v2 v2_1 (actual time=0.000..0.009 rows=100 loops=1)
 Planning:
   Buffers: shared hit=20
 Planning Time: 1.810 ms
 Execution Time: 78.677 ms
(132 rows)
```

## reader, past the limit of 5,000

```text
 Result (actual time=11.360..11.380 rows=1 loops=1)
   Buffers: shared hit=4371 read=149
   I/O Timings: shared read=1.566
   CTE l1
     ->  Limit (actual time=0.041..0.493 rows=1000 loops=1)
           Buffers: shared hit=3 read=13
           I/O Timings: shared read=0.140
           ->  Result (actual time=0.041..0.417 rows=1000 loops=1)
                 One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
                 Buffers: shared hit=3 read=13
                 I/O Timings: shared read=0.140
                 ->  Index Only Scan using record_links_source_type on record_links (actual time=0.037..0.319 rows=1000 loops=1)
                       Index Cond: ((tenant_id = '…'::uuid) AND (source_record_id = '…'::uuid) AND (link_type = 'A'::text))
                       Heap Fetches: 0
                       Buffers: shared hit=3 read=13
                       I/O Timings: shared read=0.140
   CTE v1
     ->  Limit (actual time=0.160..4.747 rows=1000 loops=1)
           Buffers: shared hit=3998 read=2
           I/O Timings: shared read=0.045
           InitPlan 2 (returns $1)
             ->  Aggregate (actual time=0.139..0.141 rows=1 loops=1)
                   ->  CTE Scan on l1 (actual time=0.000..0.079 rows=1000 loops=1)
           ->  Result (actual time=0.160..4.635 rows=1000 loops=1)
                 One-Time Filter: ($1 <= 5000)
                 Buffers: shared hit=3998 read=2
                 I/O Timings: shared read=0.045
                 ->  Nested Loop (actual time=0.020..4.358 rows=1000 loops=1)
                       Buffers: shared hit=3998 read=2
                       I/O Timings: shared read=0.045
                       ->  CTE Scan on l1 l1_1 (actual time=0.000..0.099 rows=1000 loops=1)
                       ->  Result (actual time=0.004..0.004 rows=1 loops=1000)
                             One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
                             Buffers: shared hit=3998 read=2
                             I/O Timings: shared read=0.045
                             ->  Index Scan using records_pkey on records r (actual time=0.003..0.003 rows=1 loops=1000)
                                   Index Cond: ((tenant_id = '…'::uuid) AND (id = l1_1.id))
                                   Filter: (((requester_id IS NOT NULL) AND (requester_id = ANY ('{0014cb0f-e847-4973-e3bd-2b244c4df27d}'::uuid[]))) OR ((assignee_id IS NOT NULL) AND (assignee_id = ANY ('{0014cb0f-e847-4973-e3bd-2b244c4df27d}'::uuid[]))) OR ((assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{}'::uuid[]))))
                                   Buffers: shared hit=3998 read=2
                                   I/O Timings: shared read=0.045
   CTE l2
     ->  Limit (actual time=0.299..4.191 rows=4001 loops=1)
           Buffers: shared hit=370 read=134
           I/O Timings: shared read=1.381
           InitPlan 4 (returns $4)
             ->  Aggregate (actual time=0.140..0.141 rows=1 loops=1)
                   ->  CTE Scan on v1 (actual time=0.000..0.080 rows=1000 loops=1)
           InitPlan 5 (returns $5)
             ->  Aggregate (actual time=0.136..0.137 rows=1 loops=1)
                   ->  CTE Scan on l1 l1_2 (actual time=0.000..0.077 rows=1000 loops=1)
           ->  Result (actual time=0.161..3.726 rows=4001 loops=1)
                 One-Time Filter: (($4 <= 1000) AND ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid))
                 Buffers: shared hit=370 read=134
                 I/O Timings: shared read=1.381
                 ->  Nested Loop (actual time=0.017..3.189 rows=4001 loops=1)
                       Buffers: shared hit=370 read=134
                       I/O Timings: shared read=1.381
                       ->  CTE Scan on v1 v1_1 (actual time=0.000..0.025 rows=167 loops=1)
                       ->  Index Only Scan using record_links_source_type on record_links l (actual time=0.014..0.016 rows=24 loops=167)
                             Index Cond: ((tenant_id = '…'::uuid) AND (source_record_id = v1_1.id) AND (link_type = 'B'::text))
                             Heap Fetches: 0
                             Buffers: shared hit=370 read=134
                             I/O Timings: shared read=1.381
   CTE v2
     ->  Limit (never executed)
           InitPlan 7 (returns $8)
             ->  Aggregate (never executed)
                   ->  CTE Scan on l1 l1_3 (never executed)
           InitPlan 8 (returns $9)
             ->  Aggregate (never executed)
                   ->  CTE Scan on l2 (never executed)
           ->  Result (never executed)
                 One-Time Filter: (($8 + $9) <= 5000)
                 ->  Nested Loop (never executed)
                       ->  CTE Scan on l2 l2_1 (never executed)
                       ->  Result (never executed)
                             One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
                             ->  Index Scan using records_pkey on records r_1 (never executed)
                                   Index Cond: ((tenant_id = '…'::uuid) AND (id = l2_1.id))
                                   Filter: (((requester_id IS NOT NULL) AND (requester_id = ANY ('{0014cb0f-e847-4973-e3bd-2b244c4df27d}'::uuid[]))) OR ((assignee_id IS NOT NULL) AND (assignee_id = ANY ('{0014cb0f-e847-4973-e3bd-2b244c4df27d}'::uuid[]))) OR ((assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{}'::uuid[]))))
   InitPlan 10 (returns $12)
     ->  Aggregate (actual time=0.749..0.750 rows=1 loops=1)
           Buffers: shared hit=3 read=13
           I/O Timings: shared read=0.140
           ->  CTE Scan on l1 l1_4 (actual time=0.043..0.687 rows=1000 loops=1)
                 Buffers: shared hit=3 read=13
                 I/O Timings: shared read=0.140
   InitPlan 11 (returns $13)
     ->  Aggregate (actual time=5.103..5.104 rows=1 loops=1)
           Buffers: shared hit=3998 read=2
           I/O Timings: shared read=0.045
           ->  CTE Scan on v1 v1_2 (actual time=0.161..4.996 rows=1000 loops=1)
                 Buffers: shared hit=3998 read=2
                 I/O Timings: shared read=0.045
   InitPlan 12 (returns $14)
     ->  Aggregate (actual time=0.162..0.162 rows=1 loops=1)
           ->  CTE Scan on l1 l1_5 (actual time=0.000..0.079 rows=1000 loops=1)
   InitPlan 13 (returns $15)
     ->  Aggregate (actual time=5.337..5.338 rows=1 loops=1)
           Buffers: shared hit=370 read=134
           I/O Timings: shared read=1.381
           ->  CTE Scan on l2 l2_2 (actual time=0.300..5.075 rows=4001 loops=1)
                 Buffers: shared hit=370 read=134
                 I/O Timings: shared read=1.381
   InitPlan 14 (returns $16)
     ->  Aggregate (never executed)
           ->  CTE Scan on v2 (never executed)
   InitPlan 15 (returns $17)
     ->  Aggregate (never executed)
           ->  Sort (never executed)
                 Sort Key: v2_1.id
                 ->  CTE Scan on v2 v2_1 (never executed)
 Planning:
   Buffers: shared hit=20
 Planning Time: 0.803 ms
 Execution Time: 11.567 ms
(116 rows)
```

## reader, exactly 20,000 links read, 2 links deep

```text
 Result (actual time=115.275..115.296 rows=1 loops=1)
   Buffers: shared hit=81615 read=1412
   I/O Timings: shared read=10.895
   CTE l1
     ->  Limit (actual time=0.065..0.420 rows=1000 loops=1)
           Buffers: shared hit=3 read=14
           I/O Timings: shared read=0.073
           ->  Result (actual time=0.063..0.346 rows=1000 loops=1)
                 One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
                 Buffers: shared hit=3 read=14
                 I/O Timings: shared read=0.073
                 ->  Index Only Scan using record_links_source_type on record_links (actual time=0.058..0.251 rows=1000 loops=1)
                       Index Cond: ((tenant_id = '…'::uuid) AND (source_record_id = '…'::uuid) AND (link_type = 'A'::text))
                       Heap Fetches: 0
                       Buffers: shared hit=3 read=14
                       I/O Timings: shared read=0.073
   CTE v1
     ->  Limit (actual time=0.158..4.559 rows=1000 loops=1)
           Buffers: shared hit=4000
           InitPlan 2 (returns $1)
             ->  Aggregate (actual time=0.131..0.132 rows=1 loops=1)
                   ->  CTE Scan on l1 (actual time=0.000..0.074 rows=1000 loops=1)
           ->  Result (actual time=0.157..4.451 rows=1000 loops=1)
                 One-Time Filter: ($1 <= 20000)
                 Buffers: shared hit=4000
                 ->  Nested Loop (actual time=0.025..4.169 rows=1000 loops=1)
                       Buffers: shared hit=4000
                       ->  CTE Scan on l1 l1_1 (actual time=0.000..0.098 rows=1000 loops=1)
                       ->  Result (actual time=0.004..0.004 rows=1 loops=1000)
                             One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
                             Buffers: shared hit=4000
                             ->  Index Scan using records_pkey on records r (actual time=0.003..0.003 rows=1 loops=1000)
                                   Index Cond: ((tenant_id = '…'::uuid) AND (id = l1_1.id))
                                   Filter: (((requester_id IS NOT NULL) AND (requester_id = ANY ('{0014cb0f-e847-4973-e3bd-2b244c4df27d}'::uuid[]))) OR ((assignee_id IS NOT NULL) AND (assignee_id = ANY ('{0014cb0f-e847-4973-e3bd-2b244c4df27d}'::uuid[]))) OR ((assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{}'::uuid[]))))
                                   Buffers: shared hit=4000
   CTE l2
     ->  Limit (actual time=0.299..16.547 rows=19000 loops=1)
           Buffers: shared hit=2255 read=755
           I/O Timings: shared read=4.999
           InitPlan 4 (returns $4)
             ->  Aggregate (actual time=0.132..0.133 rows=1 loops=1)
                   ->  CTE Scan on v1 (actual time=0.000..0.076 rows=1000 loops=1)
           InitPlan 5 (returns $5)
             ->  Aggregate (actual time=0.131..0.132 rows=1 loops=1)
                   ->  CTE Scan on l1 l1_2 (actual time=0.000..0.075 rows=1000 loops=1)
           ->  Result (actual time=0.166..14.949 rows=19000 loops=1)
                 One-Time Filter: (($4 <= 1000) AND ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid))
                 Buffers: shared hit=2255 read=755
                 I/O Timings: shared read=4.999
                 ->  Nested Loop (actual time=0.031..12.995 rows=19000 loops=1)
                       Buffers: shared hit=2255 read=755
                       I/O Timings: shared read=4.999
                       ->  CTE Scan on v1 v1_1 (actual time=0.000..0.122 rows=1000 loops=1)
                       ->  Index Only Scan using record_links_source_type on record_links l (actual time=0.009..0.011 rows=19 loops=1000)
                             Index Cond: ((tenant_id = '…'::uuid) AND (source_record_id = v1_1.id) AND (link_type = 'B'::text))
                             Heap Fetches: 0
                             Buffers: shared hit=2255 read=755
                             I/O Timings: shared read=4.999
   CTE v2
     ->  Limit (actual time=3.818..87.581 rows=100 loops=1)
           Buffers: shared hit=75357 read=643
           I/O Timings: shared read=5.824
           InitPlan 7 (returns $8)
             ->  Aggregate (actual time=0.140..0.141 rows=1 loops=1)
                   ->  CTE Scan on l1 l1_3 (actual time=0.000..0.082 rows=1000 loops=1)
           InitPlan 8 (returns $9)
             ->  Aggregate (actual time=2.564..2.565 rows=1 loops=1)
                   ->  CTE Scan on l2 (actual time=0.000..1.503 rows=19000 loops=1)
           ->  Result (actual time=3.816..87.542 rows=100 loops=1)
                 One-Time Filter: (($8 + $9) <= 20000)
                 Buffers: shared hit=75357 read=643
                 I/O Timings: shared read=5.824
                 ->  Nested Loop (actual time=1.107..84.800 rows=100 loops=1)
                       Buffers: shared hit=75357 read=643
                       I/O Timings: shared read=5.824
                       ->  CTE Scan on l2 l2_1 (actual time=0.001..2.072 rows=19000 loops=1)
                       ->  Result (actual time=0.004..0.004 rows=0 loops=19000)
                             One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '…'::uuid)
                             Buffers: shared hit=75357 read=643
                             I/O Timings: shared read=5.824
                             ->  Index Scan using records_pkey on records r_1 (actual time=0.004..0.004 rows=0 loops=19000)
                                   Index Cond: ((tenant_id = '…'::uuid) AND (id = l2_1.id))
                                   Filter: (((requester_id IS NOT NULL) AND (requester_id = ANY ('{0014cb0f-e847-4973-e3bd-2b244c4df27d}'::uuid[]))) OR ((assignee_id IS NOT NULL) AND (assignee_id = ANY ('{0014cb0f-e847-4973-e3bd-2b244c4df27d}'::uuid[]))) OR ((assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{}'::uuid[]))))
                                   Rows Removed by Filter: 1
                                   Buffers: shared hit=75357 read=643
                                   I/O Timings: shared read=5.824
   InitPlan 10 (returns $12)
     ->  Aggregate (actual time=0.698..0.699 rows=1 loops=1)
           Buffers: shared hit=3 read=14
           I/O Timings: shared read=0.073
           ->  CTE Scan on l1 l1_4 (actual time=0.068..0.637 rows=1000 loops=1)
                 Buffers: shared hit=3 read=14
                 I/O Timings: shared read=0.073
   InitPlan 11 (returns $13)
     ->  Aggregate (actual time=4.903..4.904 rows=1 loops=1)
           Buffers: shared hit=4000
           ->  CTE Scan on v1 v1_2 (actual time=0.159..4.799 rows=1000 loops=1)
                 Buffers: shared hit=4000
   InitPlan 12 (returns $14)
     ->  Aggregate (actual time=0.133..0.134 rows=1 loops=1)
           ->  CTE Scan on l1 l1_5 (actual time=0.000..0.077 rows=1000 loops=1)
   InitPlan 13 (returns $15)
     ->  Aggregate (actual time=21.763..21.764 rows=1 loops=1)
           Buffers: shared hit=2255 read=755
           I/O Timings: shared read=4.999
           ->  CTE Scan on l2 l2_2 (actual time=0.300..20.581 rows=19000 loops=1)
                 Buffers: shared hit=2255 read=755
                 I/O Timings: shared read=4.999
   InitPlan 14 (returns $16)
     ->  Aggregate (actual time=87.713..87.714 rows=1 loops=1)
           Buffers: shared hit=75357 read=643
           I/O Timings: shared read=5.824
           ->  CTE Scan on v2 (actual time=3.821..87.655 rows=100 loops=1)
                 Buffers: shared hit=75357 read=643
                 I/O Timings: shared read=5.824
   InitPlan 15 (returns $17)
     ->  Aggregate (actual time=0.050..0.050 rows=1 loops=1)
           ->  Sort (actual time=0.036..0.040 rows=100 loops=1)
                 Sort Key: v2_1.id
                 Sort Method: quicksort  Memory: 29kB
                 ->  CTE Scan on v2 v2_1 (actual time=0.000..0.008 rows=100 loops=1)
 Planning:
   Buffers: shared hit=20
 Planning Time: 0.993 ms
 Execution Time: 115.748 ms
(125 rows)
```
