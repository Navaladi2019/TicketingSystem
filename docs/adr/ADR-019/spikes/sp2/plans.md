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
