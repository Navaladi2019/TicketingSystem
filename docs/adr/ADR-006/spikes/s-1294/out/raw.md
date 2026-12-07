# S-1294 raw: e291a855, 2026-12-06T13:51:10Z

Rows: 400,000 incidents in tenant A (S21 kit seed). Host: see host.txt. Every time in ms, statement level (nava_app over the Unix socket, QueryExecModeExec).

## A. Diagnose: 10 ANALYZE resamples

## A cycle 1 (2026-12-06T13:51:11Z)

```
 relname | n_live_tup |         last_analyze          |       last_autoanalyze       
---------+------------+-------------------------------+------------------------------
 records |     400056 | 2026-12-06 13:51:11.721679+00 | 
 rfv_num |     400056 | 2026-12-06 13:51:11.802056+00 | 2026-12-06 13:28:18.14131+00
(2 rows)

 attname  | n_distinct | correlation | n_mcv |                                     mcv                                     |                  mcf                   
----------+------------+-------------+-------+-----------------------------------------------------------------------------+----------------------------------------
 field_id |          2 |  0.99960005 |     2 | {01a24b81-7c66-760b-8308-6d6d18cb7536,4eb25920-9b91-48c2-81ae-f59d42c986c4} | {0.99993336,6.666667e-05}
 value    |          4 |   0.4862067 |     4 | {4,3,1,2}                                                                   | {0.5059,0.47556666,0.009633333,0.0089}
(2 rows)

  attname   | correlation 
------------+-------------
 updated_at |          -1
(1 row)

  statistics_name  |                               most_common_vals                                |  most_common_freqs   
-------------------+-------------------------------------------------------------------------------+----------------------
 rfv_num_field_mcv | {{00000000-0000-4000-8000-0000000000a1,01a24b81-7c66-760b-8308-6d6d18cb7536}} | {0.9999333333333333}
(1 row)

```

### admin_p1

value estimate (field $6, value 1): planner 3854 rows, actual 3955

#### admin_p1 page: hash, 43.7 ms (planning 2.33 ms)

outer relation `entity_definitions/entity_definitions_pkey`; rfv_num node: estimate 3854 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Limit  (cost=645.21..645.33 rows=51 width=409) (actual time=23.883..23.899 rows=51 loops=1)
  Buffers: shared hit=15780 read=112
  ->  Sort  (cost=645.21..654.84 rows=3853 width=409) (actual time=23.882..23.893 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 66kB
        Buffers: shared hit=15780 read=112
        ->  Result  (cost=386.32..516.66 rows=3853 width=409) (actual time=1.638..21.804 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=15780 read=112
              ->  Hash Left Join  (cost=386.32..487.76 rows=3853 width=382) (actual time=1.628..19.722 rows=3955 loops=1)
                    Hash Cond: (r.assignment_group_id = g.id)
                    Buffers: shared hit=15780 read=112
                    ->  Nested Loop  (cost=374.98..466.30 rows=3853 width=374) (actual time=1.606..18.590 rows=3955 loops=1)
                          Buffers: shared hit=15778 read=112
                          ->  Nested Loop  (cost=374.56..459.66 rows=1 width=96) (actual time=1.583..3.058 rows=3955 loops=1)
                                Buffers: shared hit=70
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.010..0.013 rows=1 loops=1)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=2
                                ->  HashAggregate  (cost=374.41..412.95 rows=3854 width=32) (actual time=1.572..2.399 rows=3955 loops=1)
                                      Group Key: v.tenant_id, v.record_id
                                      Batches: 1  Memory Usage: 721kB
                                      Buffers: shared hit=68
                                      ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..355.14 rows=3854 width=32) (actual time=0.017..0.555 rows=3955 loops=1)
                                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                            Heap Fetches: 0
                                            Buffers: shared hit=68
                          ->  Index Scan using records_pkey on records r  (cost=0.42..6.52 rows=1 width=342) (actual time=0.003..0.003 rows=1 loops=3955)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v.record_id))
                                Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                                Buffers: shared hit=15708 read=112
                    ->  Hash  (cost=11.29..11.29 rows=3 width=40) (actual time=0.015..0.017 rows=4 loops=1)
                          Buckets: 1024  Batches: 1  Memory Usage: 9kB
                          Buffers: shared hit=2
                          ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.009..0.012 rows=4 loops=1)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=2
                                ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.006..0.007 rows=4 loops=1)
                                      Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Heap Blocks: exact=1
                                      Buffers: shared hit=2
                                      ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.003..0.003 rows=4 loops=1)
                                            Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.814 ms
Execution Time: 24.041 ms
```

#### admin_p1 count: hash, 35.2 ms (planning 0.36 ms)

outer relation `records/`; rfv_num node: estimate 3854 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=6475.50..6475.51 rows=1 width=8) (actual time=34.259..34.264 rows=1 loops=1)
  Buffers: shared hit=3374 read=827
  ->  Limit  (cost=403.33..6462.99 rows=1001 width=4) (actual time=1.564..34.139 rows=1001 loops=1)
        Buffers: shared hit=3374 read=827
        ->  Result  (cost=403.33..23727.90 rows=3853 width=4) (actual time=1.562..34.033 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=3374 read=827
              ->  Hash Semi Join  (cost=403.33..23727.90 rows=3853 width=0) (actual time=1.556..33.881 rows=1001 loops=1)
                    Hash Cond: (r.id = v.record_id)
                    Buffers: shared hit=3374 read=827
                    ->  Seq Scan on records r  (cost=0.00..22231.84 rows=399949 width=32) (actual time=0.007..20.831 rows=101380 loops=1)
                          Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                          Buffers: shared hit=3306 read=827
                    ->  Hash  (cost=355.14..355.14 rows=3854 width=32) (actual time=1.507..1.508 rows=3955 loops=1)
                          Buckets: 4096  Batches: 1  Memory Usage: 280kB
                          Buffers: shared hit=68
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..355.14 rows=3854 width=32) (actual time=0.018..0.807 rows=3955 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                Heap Fetches: 0
                                Buffers: shared hit=68
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.356 ms
Execution Time: 34.306 ms
```

### alice_p1

value estimate (field $7, value 1): planner 3854 rows, actual 3955

#### alice_p1 page: walked, 30.8 ms (planning 2.02 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 3854 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Nested Loop Left Join  (cost=2370.34..2408.34 rows=1 width=417) (actual time=18.696..18.948 rows=51 loops=1)
  Buffers: shared hit=12162 read=206
  ->  Nested Loop  (cost=2370.18..2400.15 rows=1 width=382) (actual time=18.683..18.844 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=12060 read=206
        ->  Subquery Scan on x  (cost=2366.01..2390.59 rows=1 width=350) (actual time=18.666..18.719 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=11958 read=206
              ->  Limit  (cost=2366.01..2390.32 rows=12 width=350) (actual time=18.663..18.687 rows=51 loops=1)
                    Buffers: shared hit=11958 read=206
                    ->  Merge Append  (cost=2366.01..2390.32 rows=12 width=350) (actual time=18.662..18.680 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=11958 read=206
                          ->  Limit  (cost=2364.27..2364.29 rows=10 width=350) (actual time=18.618..18.629 rows=51 loops=1)
                                Buffers: shared hit=11952 read=206
                                ->  Sort  (cost=2364.27..2364.29 rows=10 width=350) (actual time=18.618..18.624 rows=51 loops=1)
                                      Sort Key: r.updated_at DESC, r.id DESC
                                      Sort Method: top-N heapsort  Memory: 50kB
                                      Buffers: shared hit=11952 read=206
                                      ->  Result  (cost=403.75..2364.10 rows=10 width=350) (actual time=1.245..18.470 rows=203 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=11952 read=206
                                            ->  Hash Semi Join  (cost=403.75..2364.10 rows=10 width=342) (actual time=1.241..18.406 rows=203 loops=1)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=11952 read=206
                                                  ->  Index Scan using records_list_group on records r  (cost=0.42..1957.85 rows=1072 width=342) (actual time=0.014..14.535 rows=20137 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                        Buffers: shared hit=11884 read=206
                                                  ->  Hash  (cost=355.14..355.14 rows=3854 width=32) (actual time=1.208..1.209 rows=3955 loops=1)
                                                        Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                        Buffers: shared hit=68
                                                        ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..355.14 rows=3854 width=32) (actual time=0.016..0.663 rows=3955 loops=1)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                              Heap Fetches: 0
                                                              Buffers: shared hit=68
                          ->  Limit  (cost=0.86..12.92 rows=1 width=350) (actual time=0.031..0.032 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=350) (actual time=0.030..0.030 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=342) (actual time=0.021..0.021 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..8.45 rows=1 width=342) (actual time=0.020..0.020 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..12.92 rows=1 width=350) (actual time=0.010..0.011 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=350) (actual time=0.010..0.011 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=342) (actual time=0.007..0.008 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..8.45 rows=1 width=342) (actual time=0.007..0.007 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Bitmap Heap Scan on entity_definitions d  (cost=4.17..9.53 rows=2 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Recheck Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Heap Blocks: exact=51
              Buffers: shared hit=102
              ->  Bitmap Index Scan on entity_definitions_number_prefix_key  (cost=0.00..4.17 rows=2 width=0) (actual time=0.001..0.001 rows=3 loops=51)
                    Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
                    Buffers: shared hit=51
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.472 ms
Execution Time: 19.093 ms
```

#### alice_p1 count: hash, 16.0 ms (planning 1.12 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 3854 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=2390.40..2390.41 rows=1 width=8) (actual time=15.008..15.014 rows=1 loops=1)
  Buffers: shared hit=12165
  ->  Limit  (cost=403.75..2390.25 rows=12 width=4) (actual time=1.274..14.982 rows=203 loops=1)
        Buffers: shared hit=12165
        ->  Result  (cost=403.75..2390.25 rows=12 width=4) (actual time=1.273..14.943 rows=203 loops=1)
              Buffers: shared hit=12165
              ->  Append  (cost=403.75..2390.13 rows=12 width=0) (actual time=1.273..14.909 rows=203 loops=1)
                    Buffers: shared hit=12165
                    ->  Subquery Scan on "*SELECT* 1"  (cost=403.75..2364.20 rows=10 width=0) (actual time=1.272..14.848 rows=203 loops=1)
                          Buffers: shared hit=12159
                          ->  Limit  (cost=403.75..2364.10 rows=10 width=4) (actual time=1.272..14.817 rows=203 loops=1)
                                Buffers: shared hit=12159
                                ->  Result  (cost=403.75..2364.10 rows=10 width=4) (actual time=1.271..14.792 rows=203 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=12159
                                      ->  Hash Semi Join  (cost=403.75..2364.10 rows=10 width=0) (actual time=1.266..14.757 rows=203 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=12159
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1957.85 rows=1072 width=32) (actual time=0.016..11.035 rows=20137 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 20137
                                                  Buffers: shared hit=12091
                                            ->  Hash  (cost=355.14..355.14 rows=3854 width=32) (actual time=1.234..1.235 rows=3955 loops=1)
                                                  Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                  Buffers: shared hit=68
                                                  ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..355.14 rows=3854 width=32) (actual time=0.011..0.688 rows=3955 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=68
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..12.93 rows=1 width=0) (actual time=0.022..0.024 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..12.92 rows=1 width=4) (actual time=0.022..0.023 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=4) (actual time=0.020..0.021 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=0) (actual time=0.011..0.011 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..8.45 rows=1 width=32) (actual time=0.010..0.010 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..12.93 rows=1 width=0) (actual time=0.006..0.008 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..12.92 rows=1 width=4) (actual time=0.006..0.007 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=4) (actual time=0.005..0.006 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=0) (actual time=0.004..0.004 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..8.45 rows=1 width=32) (actual time=0.003..0.004 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 1.039 ms
Execution Time: 15.083 ms
```

| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1 | today | 1546 | 47.2 / 64.1 | 52.7 / 72.1 | 101.3 / 136.5 | 0 (0.0%) | |
| alice_p1 | today | 2314 | 37.3 / 49.5 | 28.6 / 38.4 | 67.6 / 89.4 | 0 (0.0%) | |

## A cycle 2 (2026-12-06T13:51:59Z)

```
 relname | n_live_tup |         last_analyze          |       last_autoanalyze       
---------+------------+-------------------------------+------------------------------
 records |     400056 | 2026-12-06 13:51:59.105497+00 | 
 rfv_num |     400056 | 2026-12-06 13:51:59.163615+00 | 2026-12-06 13:28:18.14131+00
(2 rows)

 attname  | n_distinct | correlation | n_mcv |                                     mcv                                     |                       mcf                       
----------+------------+-------------+-------+-----------------------------------------------------------------------------+-------------------------------------------------
 field_id |          2 |   0.9992001 |     2 | {01a24b81-7c66-760b-8308-6d6d18cb7536,4eb25920-9b91-48c2-81ae-f59d42c986c4} | {0.99986666,0.00013333333}
 value    |          4 |  0.47545004 |     4 | {4,3,2,1}                                                                   | {0.49623334,0.48396668,0.009933333,0.009866667}
(2 rows)

  attname   | correlation 
------------+-------------
 updated_at |          -1
(1 row)

  statistics_name  |                               most_common_vals                                |  most_common_freqs   
-------------------+-------------------------------------------------------------------------------+----------------------
 rfv_num_field_mcv | {{00000000-0000-4000-8000-0000000000a1,01a24b81-7c66-760b-8308-6d6d18cb7536}} | {0.9998666666666667}
(1 row)

```

### admin_p1

value estimate (field $6, value 1): planner 3947 rows, actual 3955

#### admin_p1 page: hash, 31.2 ms (planning 2.40 ms)

outer relation `entity_definitions/entity_definitions_pkey`; rfv_num node: estimate 3947 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Limit  (cost=661.64..661.77 rows=51 width=409) (actual time=25.121..25.138 rows=51 loops=1)
  Buffers: shared hit=15892
  ->  Sort  (cost=661.64..671.50 rows=3946 width=409) (actual time=25.119..25.132 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 66kB
        Buffers: shared hit=15892
        ->  Result  (cost=396.88..529.99 rows=3946 width=409) (actual time=1.596..23.108 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=15892
              ->  Hash Left Join  (cost=396.88..500.40 rows=3946 width=382) (actual time=1.582..21.093 rows=3955 loops=1)
                    Hash Cond: (r.assignment_group_id = g.id)
                    Buffers: shared hit=15892
                    ->  Nested Loop  (cost=385.54..478.68 rows=3946 width=374) (actual time=1.559..19.982 rows=3955 loops=1)
                          Buffers: shared hit=15890
                          ->  Nested Loop  (cost=385.11..472.07 rows=1 width=96) (actual time=1.545..3.056 rows=3955 loops=1)
                                Buffers: shared hit=70
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.014..0.016 rows=1 loops=1)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=2
                                ->  HashAggregate  (cost=384.97..424.44 rows=3947 width=32) (actual time=1.529..2.451 rows=3955 loops=1)
                                      Group Key: v.tenant_id, v.record_id
                                      Batches: 1  Memory Usage: 721kB
                                      Buffers: shared hit=68
                                      ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..365.23 rows=3947 width=32) (actual time=0.020..0.545 rows=3955 loops=1)
                                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                            Heap Fetches: 0
                                            Buffers: shared hit=68
                          ->  Index Scan using records_pkey on records r  (cost=0.42..6.49 rows=1 width=342) (actual time=0.004..0.004 rows=1 loops=3955)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v.record_id))
                                Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                                Buffers: shared hit=15820
                    ->  Hash  (cost=11.29..11.29 rows=3 width=40) (actual time=0.015..0.017 rows=4 loops=1)
                          Buckets: 1024  Batches: 1  Memory Usage: 9kB
                          Buffers: shared hit=2
                          ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.009..0.012 rows=4 loops=1)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=2
                                ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.007..0.008 rows=4 loops=1)
                                      Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Heap Blocks: exact=1
                                      Buffers: shared hit=2
                                      ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.004..0.004 rows=4 loops=1)
                                            Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.795 ms
Execution Time: 25.337 ms
```

#### admin_p1 count: hash, 35.3 ms (planning 0.36 ms)

outer relation `records/`; rfv_num node: estimate 3947 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=6344.21..6344.22 rows=1 width=8) (actual time=40.643..40.649 rows=1 loops=1)
  Buffers: shared hit=3247 read=871
  ->  Limit  (cost=414.58..6331.69 rows=1001 width=4) (actual time=1.337..40.489 rows=1001 loops=1)
        Buffers: shared hit=3247 read=871
        ->  Result  (cost=414.58..23740.19 rows=3946 width=4) (actual time=1.336..40.357 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=3247 read=871
              ->  Hash Semi Join  (cost=414.58..23740.19 rows=3946 width=0) (actual time=1.329..40.155 rows=1001 loops=1)
                    Hash Cond: (r.id = v.record_id)
                    Buffers: shared hit=3247 read=871
                    ->  Seq Scan on records r  (cost=0.00..22231.84 rows=399949 width=32) (actual time=0.009..25.199 rows=99359 loops=1)
                          Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                          Buffers: shared hit=3179 read=871
                    ->  Hash  (cost=365.23..365.23 rows=3947 width=32) (actual time=1.276..1.280 rows=3955 loops=1)
                          Buckets: 4096  Batches: 1  Memory Usage: 280kB
                          Buffers: shared hit=68
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..365.23 rows=3947 width=32) (actual time=0.018..0.708 rows=3955 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                Heap Fetches: 0
                                Buffers: shared hit=68
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.372 ms
Execution Time: 40.733 ms
```

### alice_p1

value estimate (field $7, value 1): planner 3947 rows, actual 3955

#### alice_p1 page: walked, 26.8 ms (planning 2.93 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 3947 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Nested Loop Left Join  (cost=2258.21..2296.22 rows=1 width=417) (actual time=23.088..23.434 rows=51 loops=1)
  Buffers: shared hit=12368
  ->  Nested Loop  (cost=2258.05..2288.02 rows=1 width=382) (actual time=23.070..23.279 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=12266
        ->  Subquery Scan on x  (cost=2253.88..2278.46 rows=1 width=350) (actual time=23.047..23.117 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=12164
              ->  Limit  (cost=2253.88..2278.19 rows=12 width=350) (actual time=23.043..23.075 rows=51 loops=1)
                    Buffers: shared hit=12164
                    ->  Merge Append  (cost=2253.88..2278.19 rows=12 width=350) (actual time=23.042..23.068 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=12164
                          ->  Limit  (cost=2252.14..2252.17 rows=10 width=350) (actual time=22.967..22.982 rows=51 loops=1)
                                Buffers: shared hit=12158
                                ->  Sort  (cost=2252.14..2252.17 rows=10 width=350) (actual time=22.965..22.975 rows=51 loops=1)
                                      Sort Key: r.updated_at DESC, r.id DESC
                                      Sort Method: top-N heapsort  Memory: 50kB
                                      Buffers: shared hit=12158
                                      ->  Result  (cost=415.00..2251.97 rows=10 width=350) (actual time=1.426..22.794 rows=203 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=12158
                                            ->  Hash Semi Join  (cost=415.00..2251.97 rows=10 width=342) (actual time=1.419..22.719 rows=203 loops=1)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=12158
                                                  ->  Index Scan using records_list_group on records r  (cost=0.42..1834.66 rows=1001 width=342) (actual time=0.028..17.791 rows=20137 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                        Buffers: shared hit=12090
                                                  ->  Hash  (cost=365.23..365.23 rows=3947 width=32) (actual time=1.357..1.358 rows=3955 loops=1)
                                                        Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                        Buffers: shared hit=68
                                                        ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..365.23 rows=3947 width=32) (actual time=0.027..0.745 rows=3955 loops=1)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                              Heap Fetches: 0
                                                              Buffers: shared hit=68
                          ->  Limit  (cost=0.86..12.92 rows=1 width=350) (actual time=0.059..0.061 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=350) (actual time=0.056..0.058 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=342) (actual time=0.041..0.042 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..8.45 rows=1 width=342) (actual time=0.040..0.041 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..12.92 rows=1 width=350) (actual time=0.013..0.014 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=350) (actual time=0.012..0.013 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=342) (actual time=0.009..0.009 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..8.45 rows=1 width=342) (actual time=0.008..0.008 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Bitmap Heap Scan on entity_definitions d  (cost=4.17..9.53 rows=2 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Recheck Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Heap Blocks: exact=51
              Buffers: shared hit=102
              ->  Bitmap Index Scan on entity_definitions_number_prefix_key  (cost=0.00..4.17 rows=2 width=0) (actual time=0.001..0.001 rows=3 loops=51)
                    Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
                    Buffers: shared hit=51
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.677 ms
Execution Time: 23.619 ms
```

#### alice_p1 count: hash, 17.3 ms (planning 1.14 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 3947 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=2278.27..2278.28 rows=1 width=8) (actual time=17.674..17.681 rows=1 loops=1)
  Buffers: shared hit=12165
  ->  Limit  (cost=415.00..2278.12 rows=12 width=4) (actual time=1.393..17.597 rows=203 loops=1)
        Buffers: shared hit=12165
        ->  Result  (cost=415.00..2278.12 rows=12 width=4) (actual time=1.392..17.569 rows=203 loops=1)
              Buffers: shared hit=12165
              ->  Append  (cost=415.00..2278.00 rows=12 width=0) (actual time=1.391..17.529 rows=203 loops=1)
                    Buffers: shared hit=12165
                    ->  Subquery Scan on "*SELECT* 1"  (cost=415.00..2252.07 rows=10 width=0) (actual time=1.390..17.453 rows=203 loops=1)
                          Buffers: shared hit=12159
                          ->  Limit  (cost=415.00..2251.97 rows=10 width=4) (actual time=1.389..17.416 rows=203 loops=1)
                                Buffers: shared hit=12159
                                ->  Result  (cost=415.00..2251.97 rows=10 width=4) (actual time=1.388..17.389 rows=203 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=12159
                                      ->  Hash Semi Join  (cost=415.00..2251.97 rows=10 width=0) (actual time=1.380..17.346 rows=203 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=12159
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1834.66 rows=1001 width=32) (actual time=0.021..13.128 rows=20137 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 20137
                                                  Buffers: shared hit=12091
                                            ->  Hash  (cost=365.23..365.23 rows=3947 width=32) (actual time=1.336..1.337 rows=3955 loops=1)
                                                  Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                  Buffers: shared hit=68
                                                  ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..365.23 rows=3947 width=32) (actual time=0.013..0.712 rows=3955 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=68
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..12.93 rows=1 width=0) (actual time=0.031..0.032 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..12.92 rows=1 width=4) (actual time=0.030..0.031 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=4) (actual time=0.029..0.029 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=0) (actual time=0.015..0.016 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..8.45 rows=1 width=32) (actual time=0.015..0.015 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..12.93 rows=1 width=0) (actual time=0.008..0.009 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..12.92 rows=1 width=4) (actual time=0.007..0.008 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=4) (actual time=0.006..0.006 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=0) (actual time=0.004..0.004 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..8.45 rows=1 width=32) (actual time=0.003..0.004 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 1.279 ms
Execution Time: 17.766 ms
```

| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1 | today | 1565 | 46.5 / 61.1 | 52.6 / 66.2 | 101.4 / 127.1 | 0 (0.0%) | |
| alice_p1 | today | 2230 | 38.6 / 52.6 | 29.9 / 40.9 | 70.2 / 95.6 | 0 (0.0%) | |

## A cycle 3 (2026-12-06T13:52:46Z)

```
 relname | n_live_tup |         last_analyze          |       last_autoanalyze       
---------+------------+-------------------------------+------------------------------
 records |     400056 | 2026-12-06 13:52:46.52251+00  | 
 rfv_num |     400056 | 2026-12-06 13:52:46.576949+00 | 2026-12-06 13:28:18.14131+00
(2 rows)

 attname  | n_distinct | correlation | n_mcv |                                     mcv                                     |                mcf                 
----------+------------+-------------+-------+-----------------------------------------------------------------------------+------------------------------------
 field_id |          2 |   0.9990002 |     2 | {01a24b81-7c66-760b-8308-6d6d18cb7536,4eb25920-9b91-48c2-81ae-f59d42c986c4} | {0.99983335,0.00016666666}
 value    |          4 |   0.4817957 |     4 | {4,3,2,1}                                                                   | {0.5014333,0.47936666,0.01,0.0092}
(2 rows)

  attname   | correlation 
------------+-------------
 updated_at |     -0.9998
(1 row)

  statistics_name  |                               most_common_vals                                |  most_common_freqs   
-------------------+-------------------------------------------------------------------------------+----------------------
 rfv_num_field_mcv | {{00000000-0000-4000-8000-0000000000a1,01a24b81-7c66-760b-8308-6d6d18cb7536}} | {0.9998333333333334}
(1 row)

```

### admin_p1

value estimate (field $6, value 1): planner 3680 rows, actual 3955

#### admin_p1 page: hash, 26.4 ms (planning 2.31 ms)

outer relation `entity_definitions/entity_definitions_pkey`; rfv_num node: estimate 3680 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Limit  (cost=617.39..617.52 rows=51 width=410) (actual time=21.607..21.626 rows=51 loops=1)
  Buffers: shared hit=15892
  ->  Sort  (cost=617.39..626.58 rows=3678 width=410) (actual time=21.606..21.620 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 66kB
        Buffers: shared hit=15892
        ->  Result  (cost=369.54..494.68 rows=3678 width=410) (actual time=1.602..19.802 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=15892
              ->  Hash Left Join  (cost=369.54..467.10 rows=3678 width=383) (actual time=1.591..18.039 rows=3955 loops=1)
                    Hash Cond: (r.assignment_group_id = g.id)
                    Buffers: shared hit=15892
                    ->  Nested Loop  (cost=358.19..446.09 rows=3678 width=375) (actual time=1.566..17.070 rows=3955 loops=1)
                          Buffers: shared hit=15890
                          ->  Nested Loop  (cost=357.77..439.39 rows=1 width=96) (actual time=1.550..2.801 rows=3955 loops=1)
                                Buffers: shared hit=70
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.010..0.013 rows=1 loops=1)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=2
                                ->  HashAggregate  (cost=357.62..394.42 rows=3680 width=32) (actual time=1.539..2.283 rows=3955 loops=1)
                                      Group Key: v.tenant_id, v.record_id
                                      Batches: 1  Memory Usage: 721kB
                                      Buffers: shared hit=68
                                      ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..339.22 rows=3680 width=32) (actual time=0.014..0.504 rows=3955 loops=1)
                                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                            Heap Fetches: 0
                                            Buffers: shared hit=68
                          ->  Index Scan using records_pkey on records r  (cost=0.42..6.59 rows=1 width=343) (actual time=0.003..0.003 rows=1 loops=3955)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v.record_id))
                                Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                                Buffers: shared hit=15820
                    ->  Hash  (cost=11.29..11.29 rows=3 width=40) (actual time=0.015..0.017 rows=4 loops=1)
                          Buckets: 1024  Batches: 1  Memory Usage: 9kB
                          Buffers: shared hit=2
                          ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.012..0.015 rows=4 loops=1)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=2
                                ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.007..0.009 rows=4 loops=1)
                                      Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Heap Blocks: exact=1
                                      Buffers: shared hit=2
                                      ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.004..0.004 rows=4 loops=1)
                                            Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.794 ms
Execution Time: 21.717 ms
```

#### admin_p1 count: hash, 30.8 ms (planning 0.33 ms)

outer relation `records/`; rfv_num node: estimate 3680 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=6745.13..6745.14 rows=1 width=8) (actual time=30.212..30.217 rows=1 loops=1)
  Buffers: shared hit=3370 read=819
  ->  Limit  (cost=385.24..6732.62 rows=1001 width=4) (actual time=1.155..30.103 rows=1001 loops=1)
        Buffers: shared hit=3370 read=819
        ->  Result  (cost=385.24..23707.58 rows=3678 width=4) (actual time=1.154..30.007 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=3370 read=819
              ->  Hash Semi Join  (cost=385.24..23707.58 rows=3678 width=0) (actual time=1.149..29.871 rows=1001 loops=1)
                    Hash Cond: (r.id = v.record_id)
                    Buffers: shared hit=3370 read=819
                    ->  Seq Scan on records r  (cost=0.00..22231.84 rows=399843 width=32) (actual time=0.006..18.748 rows=101064 loops=1)
                          Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                          Buffers: shared hit=3302 read=819
                    ->  Hash  (cost=339.22..339.22 rows=3680 width=32) (actual time=1.063..1.065 rows=3955 loops=1)
                          Buckets: 4096  Batches: 1  Memory Usage: 280kB
                          Buffers: shared hit=68
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..339.22 rows=3680 width=32) (actual time=0.016..0.581 rows=3955 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                Heap Fetches: 0
                                Buffers: shared hit=68
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.315 ms
Execution Time: 30.254 ms
```

### alice_p1

value estimate (field $7, value 1): planner 3680 rows, actual 3955

#### alice_p1 page: walked, 17.9 ms (planning 1.67 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 3680 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Nested Loop Left Join  (cost=2314.27..2352.28 rows=1 width=418) (actual time=16.299..16.515 rows=51 loops=1)
  Buffers: shared hit=12368
  ->  Nested Loop  (cost=2314.11..2344.08 rows=1 width=383) (actual time=16.287..16.425 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=12266
        ->  Subquery Scan on x  (cost=2309.94..2334.52 rows=1 width=351) (actual time=16.268..16.314 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=12164
              ->  Limit  (cost=2309.94..2334.25 rows=12 width=351) (actual time=16.266..16.285 rows=51 loops=1)
                    Buffers: shared hit=12164
                    ->  Merge Append  (cost=2309.94..2334.25 rows=12 width=351) (actual time=16.265..16.280 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=12164
                          ->  Limit  (cost=2308.20..2308.23 rows=10 width=351) (actual time=16.224..16.233 rows=51 loops=1)
                                Buffers: shared hit=12158
                                ->  Sort  (cost=2308.20..2308.23 rows=10 width=351) (actual time=16.223..16.228 rows=51 loops=1)
                                      Sort Key: r.updated_at DESC, r.id DESC
                                      Sort Method: top-N heapsort  Memory: 50kB
                                      Buffers: shared hit=12158
                                      ->  Result  (cost=385.66..2308.03 rows=10 width=351) (actual time=1.067..16.104 rows=203 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=12158
                                            ->  Hash Semi Join  (cost=385.66..2308.03 rows=10 width=343) (actual time=1.064..16.051 rows=203 loops=1)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=12158
                                                  ->  Index Scan using records_list_group on records r  (cost=0.42..1919.94 rows=1047 width=343) (actual time=0.012..12.653 rows=20137 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                        Buffers: shared hit=12090
                                                  ->  Hash  (cost=339.22..339.22 rows=3680 width=32) (actual time=1.036..1.037 rows=3955 loops=1)
                                                        Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                        Buffers: shared hit=68
                                                        ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..339.22 rows=3680 width=32) (actual time=0.013..0.549 rows=3955 loops=1)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                              Heap Fetches: 0
                                                              Buffers: shared hit=68
                          ->  Limit  (cost=0.86..12.92 rows=1 width=351) (actual time=0.030..0.031 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=351) (actual time=0.029..0.029 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=343) (actual time=0.021..0.021 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..8.45 rows=1 width=343) (actual time=0.020..0.020 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..12.92 rows=1 width=351) (actual time=0.009..0.010 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=351) (actual time=0.009..0.009 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=343) (actual time=0.007..0.007 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..8.45 rows=1 width=343) (actual time=0.006..0.006 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Bitmap Heap Scan on entity_definitions d  (cost=4.17..9.53 rows=2 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Recheck Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Heap Blocks: exact=51
              Buffers: shared hit=102
              ->  Bitmap Index Scan on entity_definitions_number_prefix_key  (cost=0.00..4.17 rows=2 width=0) (actual time=0.000..0.000 rows=3 loops=51)
                    Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
                    Buffers: shared hit=51
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.350 ms
Execution Time: 16.642 ms
```

#### alice_p1 count: hash, 13.3 ms (planning 0.85 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 3680 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=2334.33..2334.34 rows=1 width=8) (actual time=13.290..13.295 rows=1 loops=1)
  Buffers: shared hit=12165
  ->  Limit  (cost=385.66..2334.18 rows=12 width=4) (actual time=1.073..13.266 rows=203 loops=1)
        Buffers: shared hit=12165
        ->  Result  (cost=385.66..2334.18 rows=12 width=4) (actual time=1.072..13.243 rows=203 loops=1)
              Buffers: shared hit=12165
              ->  Append  (cost=385.66..2334.06 rows=12 width=0) (actual time=1.071..13.212 rows=203 loops=1)
                    Buffers: shared hit=12165
                    ->  Subquery Scan on "*SELECT* 1"  (cost=385.66..2308.13 rows=10 width=0) (actual time=1.071..13.155 rows=203 loops=1)
                          Buffers: shared hit=12159
                          ->  Limit  (cost=385.66..2308.03 rows=10 width=4) (actual time=1.070..13.127 rows=203 loops=1)
                                Buffers: shared hit=12159
                                ->  Result  (cost=385.66..2308.03 rows=10 width=4) (actual time=1.070..13.105 rows=203 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=12159
                                      ->  Hash Semi Join  (cost=385.66..2308.03 rows=10 width=0) (actual time=1.066..13.075 rows=203 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=12159
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1919.94 rows=1047 width=32) (actual time=0.013..9.890 rows=20137 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 20137
                                                  Buffers: shared hit=12091
                                            ->  Hash  (cost=339.22..339.22 rows=3680 width=32) (actual time=1.041..1.041 rows=3955 loops=1)
                                                  Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                  Buffers: shared hit=68
                                                  ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..339.22 rows=3680 width=32) (actual time=0.009..0.567 rows=3955 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=68
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..12.93 rows=1 width=0) (actual time=0.021..0.022 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..12.92 rows=1 width=4) (actual time=0.021..0.022 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=4) (actual time=0.019..0.020 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=0) (actual time=0.011..0.012 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..8.45 rows=1 width=32) (actual time=0.010..0.011 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..12.93 rows=1 width=0) (actual time=0.006..0.007 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..12.92 rows=1 width=4) (actual time=0.006..0.006 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=4) (actual time=0.005..0.005 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=0) (actual time=0.003..0.004 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..8.45 rows=1 width=32) (actual time=0.003..0.003 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 0.860 ms
Execution Time: 13.358 ms
```

| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1 | today | 1595 | 45.7 / 63.1 | 50.2 / 68.0 | 98.3 / 131.9 | 0 (0.0%) | |
| alice_p1 | today | 2310 | 37.0 / 50.5 | 28.6 / 39.8 | 67.6 / 92.0 | 0 (0.0%) | |

## A cycle 4 (2026-12-06T13:53:33Z)

```
 relname | n_live_tup |         last_analyze          |       last_autoanalyze       
---------+------------+-------------------------------+------------------------------
 records |     400056 | 2026-12-06 13:53:33.836544+00 | 
 rfv_num |     400056 | 2026-12-06 13:53:33.891046+00 | 2026-12-06 13:28:18.14131+00
(2 rows)

 attname  | n_distinct | correlation | n_mcv |                                     mcv                                     |                     mcf                     
----------+------------+-------------+-------+-----------------------------------------------------------------------------+---------------------------------------------
 field_id |          2 |   0.9990002 |     2 | {01a24b81-7c66-760b-8308-6d6d18cb7536,4eb25920-9b91-48c2-81ae-f59d42c986c4} | {0.99983335,0.00016666666}
 value    |          4 |   0.4765024 |     4 | {4,3,2,1}                                                                   | {0.49776667,0.4817,0.010666667,0.009866667}
(2 rows)

  attname   | correlation 
------------+-------------
 updated_at | -0.99960005
(1 row)

  statistics_name  |                               most_common_vals                                |  most_common_freqs   
-------------------+-------------------------------------------------------------------------------+----------------------
 rfv_num_field_mcv | {{00000000-0000-4000-8000-0000000000a1,01a24b81-7c66-760b-8308-6d6d18cb7536}} | {0.9998333333333334}
(1 row)

```

### admin_p1

value estimate (field $6, value 1): planner 3947 rows, actual 3955

#### admin_p1 page: hash, 25.6 ms (planning 2.19 ms)

outer relation `entity_definitions/entity_definitions_pkey`; rfv_num node: estimate 3947 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Limit  (cost=661.64..661.77 rows=51 width=409) (actual time=20.693..20.707 rows=51 loops=1)
  Buffers: shared hit=15892
  ->  Sort  (cost=661.64..671.50 rows=3946 width=409) (actual time=20.691..20.701 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 66kB
        Buffers: shared hit=15892
        ->  Result  (cost=396.88..529.99 rows=3946 width=409) (actual time=1.441..18.899 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=15892
              ->  Hash Left Join  (cost=396.88..500.40 rows=3946 width=382) (actual time=1.430..17.142 rows=3955 loops=1)
                    Hash Cond: (r.assignment_group_id = g.id)
                    Buffers: shared hit=15892
                    ->  Nested Loop  (cost=385.54..478.68 rows=3946 width=374) (actual time=1.408..16.154 rows=3955 loops=1)
                          Buffers: shared hit=15890
                          ->  Nested Loop  (cost=385.11..472.07 rows=1 width=96) (actual time=1.395..2.643 rows=3955 loops=1)
                                Buffers: shared hit=70
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.013..0.015 rows=1 loops=1)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=2
                                ->  HashAggregate  (cost=384.97..424.44 rows=3947 width=32) (actual time=1.381..2.112 rows=3955 loops=1)
                                      Group Key: v.tenant_id, v.record_id
                                      Batches: 1  Memory Usage: 721kB
                                      Buffers: shared hit=68
                                      ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..365.23 rows=3947 width=32) (actual time=0.016..0.501 rows=3955 loops=1)
                                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                            Heap Fetches: 0
                                            Buffers: shared hit=68
                          ->  Index Scan using records_pkey on records r  (cost=0.42..6.49 rows=1 width=342) (actual time=0.003..0.003 rows=1 loops=3955)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v.record_id))
                                Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                                Buffers: shared hit=15820
                    ->  Hash  (cost=11.29..11.29 rows=3 width=40) (actual time=0.015..0.018 rows=4 loops=1)
                          Buckets: 1024  Batches: 1  Memory Usage: 9kB
                          Buffers: shared hit=2
                          ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.011..0.014 rows=4 loops=1)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=2
                                ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.006..0.008 rows=4 loops=1)
                                      Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Heap Blocks: exact=1
                                      Buffers: shared hit=2
                                      ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.003..0.004 rows=4 loops=1)
                                            Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.726 ms
Execution Time: 20.848 ms
```

#### admin_p1 count: hash, 35.5 ms (planning 0.34 ms)

outer relation `records/`; rfv_num node: estimate 3947 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=6344.24..6344.25 rows=1 width=8) (actual time=32.592..32.597 rows=1 loops=1)
  Buffers: shared hit=3294 read=891
  ->  Limit  (cost=414.58..6331.73 rows=1001 width=4) (actual time=1.228..32.475 rows=1001 loops=1)
        Buffers: shared hit=3294 read=891
        ->  Result  (cost=414.58..23740.33 rows=3946 width=4) (actual time=1.227..32.369 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=3294 read=891
              ->  Hash Semi Join  (cost=414.58..23740.33 rows=3946 width=0) (actual time=1.222..32.225 rows=1001 loops=1)
                    Hash Cond: (r.id = v.record_id)
                    Buffers: shared hit=3294 read=891
                    ->  Seq Scan on records r  (cost=0.00..22231.84 rows=400003 width=32) (actual time=0.007..20.179 rows=101028 loops=1)
                          Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                          Buffers: shared hit=3226 read=891
                    ->  Hash  (cost=365.23..365.23 rows=3947 width=32) (actual time=1.200..1.202 rows=3955 loops=1)
                          Buckets: 4096  Batches: 1  Memory Usage: 280kB
                          Buffers: shared hit=68
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..365.23 rows=3947 width=32) (actual time=0.016..0.611 rows=3955 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                Heap Fetches: 0
                                Buffers: shared hit=68
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.322 ms
Execution Time: 32.637 ms
```

### alice_p1

value estimate (field $7, value 1): planner 3947 rows, actual 3955

#### alice_p1 page: walked, 20.8 ms (planning 1.78 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 3947 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Nested Loop Left Join  (cost=2287.35..2320.86 rows=1 width=417) (actual time=18.230..18.462 rows=51 loops=1)
  Buffers: shared hit=12368
  ->  Nested Loop  (cost=2287.19..2312.66 rows=1 width=382) (actual time=18.217..18.365 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=12266
        ->  Subquery Scan on x  (cost=2283.02..2303.10 rows=1 width=350) (actual time=18.199..18.248 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=12164
              ->  Limit  (cost=2283.02..2302.83 rows=12 width=350) (actual time=18.196..18.217 rows=51 loops=1)
                    Buffers: shared hit=12164
                    ->  Merge Append  (cost=2283.02..2302.83 rows=12 width=350) (actual time=18.195..18.212 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=12164
                          ->  Limit  (cost=2281.28..2281.30 rows=10 width=350) (actual time=18.148..18.157 rows=51 loops=1)
                                Buffers: shared hit=12158
                                ->  Sort  (cost=2281.28..2281.30 rows=10 width=350) (actual time=18.147..18.152 rows=51 loops=1)
                                      Sort Key: r.updated_at DESC, r.id DESC
                                      Sort Method: top-N heapsort  Memory: 50kB
                                      Buffers: shared hit=12158
                                      ->  Result  (cost=415.00..2281.11 rows=10 width=350) (actual time=1.202..18.015 rows=203 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=12158
                                            ->  Hash Semi Join  (cost=415.00..2281.11 rows=10 width=342) (actual time=1.199..17.957 rows=203 loops=1)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=12158
                                                  ->  Index Scan using records_list_group on records r  (cost=0.42..1863.74 rows=1020 width=342) (actual time=0.015..14.307 rows=20137 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                        Buffers: shared hit=12090
                                                  ->  Hash  (cost=365.23..365.23 rows=3947 width=32) (actual time=1.165..1.166 rows=3955 loops=1)
                                                        Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                        Buffers: shared hit=68
                                                        ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..365.23 rows=3947 width=32) (actual time=0.014..0.637 rows=3955 loops=1)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                              Heap Fetches: 0
                                                              Buffers: shared hit=68
                          ->  Limit  (cost=0.86..10.67 rows=1 width=350) (actual time=0.036..0.037 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..10.67 rows=1 width=350) (actual time=0.034..0.035 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..10.67 rows=1 width=342) (actual time=0.024..0.025 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=342) (actual time=0.023..0.023 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..10.68 rows=1 width=350) (actual time=0.009..0.010 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..10.68 rows=1 width=350) (actual time=0.009..0.009 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..10.68 rows=1 width=342) (actual time=0.006..0.006 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.21 rows=1 width=342) (actual time=0.006..0.006 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Bitmap Heap Scan on entity_definitions d  (cost=4.17..9.53 rows=2 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Recheck Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Heap Blocks: exact=51
              Buffers: shared hit=102
              ->  Bitmap Index Scan on entity_definitions_number_prefix_key  (cost=0.00..4.17 rows=2 width=0) (actual time=0.000..0.000 rows=3 loops=51)
                    Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
                    Buffers: shared hit=51
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.433 ms
Execution Time: 18.599 ms
```

#### alice_p1 count: hash, 14.7 ms (planning 0.92 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 3947 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=2302.91..2302.92 rows=1 width=8) (actual time=13.804..13.810 rows=1 loops=1)
  Buffers: shared hit=12165
  ->  Limit  (cost=415.00..2302.76 rows=12 width=4) (actual time=1.148..13.783 rows=203 loops=1)
        Buffers: shared hit=12165
        ->  Result  (cost=415.00..2302.76 rows=12 width=4) (actual time=1.147..13.760 rows=203 loops=1)
              Buffers: shared hit=12165
              ->  Append  (cost=415.00..2302.64 rows=12 width=0) (actual time=1.147..13.729 rows=203 loops=1)
                    Buffers: shared hit=12165
                    ->  Subquery Scan on "*SELECT* 1"  (cost=415.00..2281.21 rows=10 width=0) (actual time=1.146..13.674 rows=203 loops=1)
                          Buffers: shared hit=12159
                          ->  Limit  (cost=415.00..2281.11 rows=10 width=4) (actual time=1.145..13.645 rows=203 loops=1)
                                Buffers: shared hit=12159
                                ->  Result  (cost=415.00..2281.11 rows=10 width=4) (actual time=1.145..13.622 rows=203 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=12159
                                      ->  Hash Semi Join  (cost=415.00..2281.11 rows=10 width=0) (actual time=1.140..13.589 rows=203 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=12159
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1863.74 rows=1020 width=32) (actual time=0.015..10.254 rows=20137 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 20137
                                                  Buffers: shared hit=12091
                                            ->  Hash  (cost=365.23..365.23 rows=3947 width=32) (actual time=1.111..1.111 rows=3955 loops=1)
                                                  Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                  Buffers: shared hit=68
                                                  ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..365.23 rows=3947 width=32) (actual time=0.010..0.610 rows=3955 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=68
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..10.68 rows=1 width=0) (actual time=0.020..0.022 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..10.67 rows=1 width=4) (actual time=0.020..0.021 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..10.67 rows=1 width=4) (actual time=0.019..0.020 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..10.67 rows=1 width=0) (actual time=0.011..0.012 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=32) (actual time=0.011..0.011 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..10.69 rows=1 width=0) (actual time=0.006..0.007 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..10.68 rows=1 width=4) (actual time=0.005..0.006 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..10.68 rows=1 width=4) (actual time=0.005..0.006 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..10.68 rows=1 width=0) (actual time=0.003..0.004 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.21 rows=1 width=32) (actual time=0.003..0.004 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 0.900 ms
Execution Time: 13.874 ms
```

| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1 | today | 1556 | 47.3 / 61.3 | 52.3 / 66.7 | 102.0 / 128.6 | 0 (0.0%) | |
| alice_p1 | today | 2214 | 38.8 / 52.1 | 29.9 / 40.2 | 70.4 / 94.8 | 0 (0.0%) | |

## A cycle 5 (2026-12-06T13:54:21Z)

```
 relname | n_live_tup |         last_analyze          |       last_autoanalyze       
---------+------------+-------------------------------+------------------------------
 records |     400056 | 2026-12-06 13:54:21.616427+00 | 
 rfv_num |     400056 | 2026-12-06 13:54:21.686152+00 | 2026-12-06 13:28:18.14131+00
(2 rows)

 attname  | n_distinct | correlation | n_mcv |                                     mcv                                     |                   mcf                    
----------+------------+-------------+-------+-----------------------------------------------------------------------------+------------------------------------------
 field_id |          2 |  0.99960005 |     2 | {01a24b81-7c66-760b-8308-6d6d18cb7536,4eb25920-9b91-48c2-81ae-f59d42c986c4} | {0.99993336,6.666667e-05}
 value    |          4 |  0.48407146 |     4 | {4,3,1,2}                                                                   | {0.4965,0.4836,0.0101333335,0.009766666}
(2 rows)

  attname   | correlation 
------------+-------------
 updated_at |  -0.9994001
(1 row)

  statistics_name  |                               most_common_vals                                |  most_common_freqs   
-------------------+-------------------------------------------------------------------------------+----------------------
 rfv_num_field_mcv | {{00000000-0000-4000-8000-0000000000a1,01a24b81-7c66-760b-8308-6d6d18cb7536}} | {0.9999333333333333}
(1 row)

```

### admin_p1

value estimate (field $6, value 1): planner 4054 rows, actual 3955

#### admin_p1 page: hash, 37.6 ms (planning 3.40 ms)

outer relation `entity_definitions/entity_definitions_pkey`; rfv_num node: estimate 4054 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Limit  (cost=679.38..679.51 rows=51 width=409) (actual time=29.915..29.964 rows=51 loops=1)
  Buffers: shared hit=15892
  ->  Sort  (cost=679.38..689.52 rows=4054 width=409) (actual time=29.912..29.953 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 66kB
        Buffers: shared hit=15892
        ->  Result  (cost=407.82..544.13 rows=4054 width=409) (actual time=1.909..27.467 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=15892
              ->  Hash Left Join  (cost=407.82..513.73 rows=4054 width=382) (actual time=1.894..25.028 rows=3955 loops=1)
                    Hash Cond: (r.assignment_group_id = g.id)
                    Buffers: shared hit=15892
                    ->  Nested Loop  (cost=396.48..491.73 rows=4054 width=374) (actual time=1.864..23.672 rows=3955 loops=1)
                          Buffers: shared hit=15890
                          ->  Nested Loop  (cost=396.06..485.16 rows=1 width=96) (actual time=1.845..3.629 rows=3955 loops=1)
                                Buffers: shared hit=70
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.015..0.022 rows=1 loops=1)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=2
                                ->  HashAggregate  (cost=395.91..436.45 rows=4054 width=32) (actual time=1.829..2.914 rows=3955 loops=1)
                                      Group Key: v.tenant_id, v.record_id
                                      Batches: 1  Memory Usage: 721kB
                                      Buffers: shared hit=68
                                      ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..375.64 rows=4054 width=32) (actual time=0.021..0.634 rows=3955 loops=1)
                                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                            Heap Fetches: 0
                                            Buffers: shared hit=68
                          ->  Index Scan using records_pkey on records r  (cost=0.42..6.46 rows=1 width=342) (actual time=0.005..0.005 rows=1 loops=3955)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v.record_id))
                                Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                                Buffers: shared hit=15820
                    ->  Hash  (cost=11.29..11.29 rows=3 width=40) (actual time=0.021..0.024 rows=4 loops=1)
                          Buckets: 1024  Batches: 1  Memory Usage: 9kB
                          Buffers: shared hit=2
                          ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.014..0.017 rows=4 loops=1)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=2
                                ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.008..0.010 rows=4 loops=1)
                                      Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Heap Blocks: exact=1
                                      Buffers: shared hit=2
                                      ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.005..0.005 rows=4 loops=1)
                                            Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 1.064 ms
Execution Time: 30.190 ms
```

#### admin_p1 count: hash, 40.4 ms (planning 0.45 ms)

outer relation `records/`; rfv_num node: estimate 4054 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=6198.67..6198.68 rows=1 width=8) (actual time=41.011..41.018 rows=1 loops=1)
  Buffers: shared hit=3208 read=867
  ->  Limit  (cost=426.33..6186.15 rows=1001 width=4) (actual time=1.412..40.856 rows=1001 loops=1)
        Buffers: shared hit=3208 read=867
        ->  Result  (cost=426.33..23753.34 rows=4054 width=4) (actual time=1.411..40.722 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=3208 read=867
              ->  Hash Semi Join  (cost=426.33..23753.34 rows=4054 width=0) (actual time=1.404..40.540 rows=1001 loops=1)
                    Hash Cond: (r.id = v.record_id)
                    Buffers: shared hit=3208 read=867
                    ->  Seq Scan on records r  (cost=0.00..22231.84 rows=400029 width=32) (actual time=0.010..25.791 rows=98303 loops=1)
                          Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                          Buffers: shared hit=3140 read=867
                    ->  Hash  (cost=375.64..375.64 rows=4054 width=32) (actual time=1.379..1.382 rows=3955 loops=1)
                          Buckets: 4096  Batches: 1  Memory Usage: 280kB
                          Buffers: shared hit=68
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..375.64 rows=4054 width=32) (actual time=0.028..0.767 rows=3955 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                Heap Fetches: 0
                                Buffers: shared hit=68
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.535 ms
Execution Time: 41.076 ms
```

### alice_p1

value estimate (field $7, value 1): planner 4054 rows, actual 3955

#### alice_p1 page: walked, 21.5 ms (planning 2.06 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 4054 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Nested Loop Left Join  (cost=2356.20..2499.37 rows=1 width=417) (actual time=19.693..19.967 rows=51 loops=1)
  Buffers: shared hit=12368
  ->  Nested Loop  (cost=2356.04..2491.17 rows=1 width=382) (actual time=19.677..19.851 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=12266
        ->  Subquery Scan on x  (cost=2351.86..2481.61 rows=1 width=350) (actual time=19.644..19.702 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=12164
              ->  Limit  (cost=2351.86..2481.32 rows=13 width=350) (actual time=19.641..19.666 rows=51 loops=1)
                    Buffers: shared hit=12164
                    ->  Merge Append  (cost=2351.86..2481.32 rows=13 width=350) (actual time=19.640..19.659 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=12164
                          ->  Limit  (cost=2350.13..2350.15 rows=11 width=350) (actual time=19.596..19.607 rows=51 loops=1)
                                Buffers: shared hit=12158
                                ->  Sort  (cost=2350.13..2350.15 rows=11 width=350) (actual time=19.595..19.601 rows=51 loops=1)
                                      Sort Key: r.updated_at DESC, r.id DESC
                                      Sort Method: top-N heapsort  Memory: 50kB
                                      Buffers: shared hit=12158
                                      ->  Result  (cost=426.75..2349.94 rows=11 width=350) (actual time=1.364..19.456 rows=203 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=12158
                                            ->  Hash Semi Join  (cost=426.75..2349.94 rows=11 width=342) (actual time=1.361..19.389 rows=203 loops=1)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=12158
                                                  ->  Index Scan using records_list_group on records r  (cost=0.42..1920.73 rows=1051 width=342) (actual time=0.016..15.233 rows=20137 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                        Buffers: shared hit=12090
                                                  ->  Hash  (cost=375.64..375.64 rows=4054 width=32) (actual time=1.323..1.324 rows=3955 loops=1)
                                                        Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                        Buffers: shared hit=68
                                                        ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..375.64 rows=4054 width=32) (actual time=0.015..0.680 rows=3955 loops=1)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                              Heap Fetches: 0
                                                              Buffers: shared hit=68
                          ->  Limit  (cost=0.86..87.75 rows=1 width=350) (actual time=0.032..0.033 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..87.75 rows=1 width=350) (actual time=0.030..0.031 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..87.75 rows=1 width=342) (actual time=0.022..0.022 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..29.79 rows=13 width=342) (actual time=0.021..0.021 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..43.22 rows=1 width=350) (actual time=0.010..0.011 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..43.22 rows=1 width=350) (actual time=0.009..0.010 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..43.22 rows=1 width=342) (actual time=0.007..0.007 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..29.84 rows=3 width=342) (actual time=0.006..0.007 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Bitmap Heap Scan on entity_definitions d  (cost=4.17..9.53 rows=2 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Recheck Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Heap Blocks: exact=51
              Buffers: shared hit=102
              ->  Bitmap Index Scan on entity_definitions_number_prefix_key  (cost=0.00..4.17 rows=2 width=0) (actual time=0.001..0.001 rows=3 loops=51)
                    Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
                    Buffers: shared hit=51
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.629 ms
Execution Time: 20.122 ms
```

#### alice_p1 count: hash, 16.1 ms (planning 1.06 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 4054 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=2481.40..2481.41 rows=1 width=8) (actual time=15.765..15.772 rows=1 loops=1)
  Buffers: shared hit=12165
  ->  Limit  (cost=426.75..2481.24 rows=13 width=4) (actual time=1.291..15.738 rows=203 loops=1)
        Buffers: shared hit=12165
        ->  Result  (cost=426.75..2481.24 rows=13 width=4) (actual time=1.290..15.710 rows=203 loops=1)
              Buffers: shared hit=12165
              ->  Append  (cost=426.75..2481.11 rows=13 width=0) (actual time=1.289..15.673 rows=203 loops=1)
                    Buffers: shared hit=12165
                    ->  Subquery Scan on "*SELECT* 1"  (cost=426.75..2350.05 rows=11 width=0) (actual time=1.289..15.607 rows=203 loops=1)
                          Buffers: shared hit=12159
                          ->  Limit  (cost=426.75..2349.94 rows=11 width=4) (actual time=1.288..15.573 rows=203 loops=1)
                                Buffers: shared hit=12159
                                ->  Result  (cost=426.75..2349.94 rows=11 width=4) (actual time=1.288..15.546 rows=203 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=12159
                                      ->  Hash Semi Join  (cost=426.75..2349.94 rows=11 width=0) (actual time=1.282..15.509 rows=203 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=12159
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1920.73 rows=1051 width=32) (actual time=0.017..11.694 rows=20137 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 20137
                                                  Buffers: shared hit=12091
                                            ->  Hash  (cost=375.64..375.64 rows=4054 width=32) (actual time=1.248..1.249 rows=3955 loops=1)
                                                  Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                  Buffers: shared hit=68
                                                  ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..375.64 rows=4054 width=32) (actual time=0.011..0.683 rows=3955 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=68
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..87.76 rows=1 width=0) (actual time=0.024..0.026 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..87.75 rows=1 width=4) (actual time=0.024..0.025 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..87.75 rows=1 width=4) (actual time=0.023..0.023 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..87.75 rows=1 width=0) (actual time=0.013..0.014 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..29.79 rows=13 width=32) (actual time=0.012..0.013 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..43.23 rows=1 width=0) (actual time=0.007..0.008 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..43.22 rows=1 width=4) (actual time=0.007..0.007 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..43.22 rows=1 width=4) (actual time=0.006..0.007 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..43.22 rows=1 width=0) (actual time=0.004..0.005 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..29.84 rows=3 width=32) (actual time=0.004..0.004 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 1.135 ms
Execution Time: 15.865 ms
```

| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1 | today | 1548 | 46.8 / 61.2 | 52.5 / 69.3 | 101.8 / 129.0 | 0 (0.0%) | |
| alice_p1 | today | 2211 | 38.9 / 51.7 | 30.2 / 39.9 | 71.0 / 92.7 | 0 (0.0%) | |

## A cycle 6 (2026-12-06T13:55:09Z)

```
 relname | n_live_tup |         last_analyze          |       last_autoanalyze       
---------+------------+-------------------------------+------------------------------
 records |     400056 | 2026-12-06 13:55:09.338325+00 | 
 rfv_num |     400056 | 2026-12-06 13:55:09.401458+00 | 2026-12-06 13:28:18.14131+00
(2 rows)

 attname  | n_distinct | correlation | n_mcv |                                     mcv                                     |                   mcf                   
----------+------------+-------------+-------+-----------------------------------------------------------------------------+-----------------------------------------
 field_id |          2 |   0.9992001 |     2 | {01a24b81-7c66-760b-8308-6d6d18cb7536,4eb25920-9b91-48c2-81ae-f59d42c986c4} | {0.99986666,0.00013333333}
 value    |          4 |    0.484689 |     4 | {4,3,1,2}                                                                   | {0.4929,0.48706666,0.0101333335,0.0099}
(2 rows)

  attname   | correlation 
------------+-------------
 updated_at |     -0.9998
(1 row)

  statistics_name  |                               most_common_vals                                |  most_common_freqs   
-------------------+-------------------------------------------------------------------------------+----------------------
 rfv_num_field_mcv | {{00000000-0000-4000-8000-0000000000a1,01a24b81-7c66-760b-8308-6d6d18cb7536}} | {0.9998666666666667}
(1 row)

```

### admin_p1

value estimate (field $6, value 1): planner 4053 rows, actual 3955

#### admin_p1 page: hash, 42.4 ms (planning 4.59 ms)

outer relation `entity_definitions/entity_definitions_pkey`; rfv_num node: estimate 4053 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Limit  (cost=679.25..679.38 rows=51 width=409) (actual time=28.512..28.535 rows=51 loops=1)
  Buffers: shared hit=15892
  ->  Sort  (cost=679.25..689.38 rows=4052 width=409) (actual time=28.510..28.527 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 66kB
        Buffers: shared hit=15892
        ->  Result  (cost=407.79..544.07 rows=4052 width=409) (actual time=1.913..26.068 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=15892
              ->  Hash Left Join  (cost=407.79..513.68 rows=4052 width=382) (actual time=1.900..23.734 rows=3955 loops=1)
                    Hash Cond: (r.assignment_group_id = g.id)
                    Buffers: shared hit=15892
                    ->  Nested Loop  (cost=396.45..491.69 rows=4052 width=374) (actual time=1.872..22.457 rows=3955 loops=1)
                          Buffers: shared hit=15890
                          ->  Nested Loop  (cost=396.03..485.11 rows=1 width=96) (actual time=1.854..3.583 rows=3955 loops=1)
                                Buffers: shared hit=70
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.014..0.018 rows=1 loops=1)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=2
                                ->  HashAggregate  (cost=395.88..436.41 rows=4053 width=32) (actual time=1.838..2.876 rows=3955 loops=1)
                                      Group Key: v.tenant_id, v.record_id
                                      Batches: 1  Memory Usage: 721kB
                                      Buffers: shared hit=68
                                      ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..375.62 rows=4053 width=32) (actual time=0.020..0.630 rows=3955 loops=1)
                                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                            Heap Fetches: 0
                                            Buffers: shared hit=68
                          ->  Index Scan using records_pkey on records r  (cost=0.42..6.46 rows=1 width=342) (actual time=0.004..0.004 rows=1 loops=3955)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v.record_id))
                                Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                                Buffers: shared hit=15820
                    ->  Hash  (cost=11.29..11.29 rows=3 width=40) (actual time=0.020..0.022 rows=4 loops=1)
                          Buckets: 1024  Batches: 1  Memory Usage: 9kB
                          Buffers: shared hit=2
                          ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.014..0.017 rows=4 loops=1)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=2
                                ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.008..0.009 rows=4 loops=1)
                                      Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Heap Blocks: exact=1
                                      Buffers: shared hit=2
                                      ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.004..0.004 rows=4 loops=1)
                                            Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.811 ms
Execution Time: 28.708 ms
```

#### admin_p1 count: hash, 41.1 ms (planning 0.46 ms)

outer relation `records/`; rfv_num node: estimate 4053 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=6201.42..6201.43 rows=1 width=8) (actual time=41.102..41.107 rows=1 loops=1)
  Buffers: shared hit=3442 read=944
  ->  Limit  (cost=426.29..6188.90 rows=1001 width=4) (actual time=1.429..40.964 rows=1001 loops=1)
        Buffers: shared hit=3442 read=944
        ->  Result  (cost=426.29..23753.07 rows=4052 width=4) (actual time=1.427..40.839 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=3442 read=944
              ->  Hash Semi Join  (cost=426.29..23753.07 rows=4052 width=0) (actual time=1.421..40.665 rows=1001 loops=1)
                    Hash Cond: (r.id = v.record_id)
                    Buffers: shared hit=3442 read=944
                    ->  Seq Scan on records r  (cost=0.00..22231.84 rows=399949 width=32) (actual time=0.008..25.555 rows=107132 loops=1)
                          Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                          Buffers: shared hit=3374 read=944
                    ->  Hash  (cost=375.62..375.62 rows=4053 width=32) (actual time=1.403..1.406 rows=3955 loops=1)
                          Buckets: 4096  Batches: 1  Memory Usage: 280kB
                          Buffers: shared hit=68
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..375.62 rows=4053 width=32) (actual time=0.019..0.790 rows=3955 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                Heap Fetches: 0
                                Buffers: shared hit=68
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.392 ms
Execution Time: 41.150 ms
```

### alice_p1

value estimate (field $7, value 1): planner 4053 rows, actual 3955

#### alice_p1 page: walked, 22.8 ms (planning 2.20 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 4053 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Nested Loop Left Join  (cost=2199.40..2237.40 rows=1 width=417) (actual time=21.885..22.157 rows=51 loops=1)
  Buffers: shared hit=12368
  ->  Nested Loop  (cost=2199.24..2229.21 rows=1 width=382) (actual time=21.869..22.041 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=12266
        ->  Subquery Scan on x  (cost=2195.07..2219.65 rows=1 width=350) (actual time=21.846..21.903 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=12164
              ->  Limit  (cost=2195.07..2219.38 rows=12 width=350) (actual time=21.842..21.866 rows=51 loops=1)
                    Buffers: shared hit=12164
                    ->  Merge Append  (cost=2195.07..2219.38 rows=12 width=350) (actual time=21.841..21.860 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=12164
                          ->  Limit  (cost=2193.33..2193.35 rows=10 width=350) (actual time=21.762..21.773 rows=51 loops=1)
                                Buffers: shared hit=12158
                                ->  Sort  (cost=2193.33..2193.35 rows=10 width=350) (actual time=21.761..21.767 rows=51 loops=1)
                                      Sort Key: r.updated_at DESC, r.id DESC
                                      Sort Method: top-N heapsort  Memory: 50kB
                                      Buffers: shared hit=12158
                                      ->  Result  (cost=426.71..2193.16 rows=10 width=350) (actual time=1.412..21.580 rows=203 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=12158
                                            ->  Hash Semi Join  (cost=426.71..2193.16 rows=10 width=342) (actual time=1.408..21.505 rows=203 loops=1)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=12158
                                                  ->  Index Scan using records_list_group on records r  (cost=0.42..1764.24 rows=962 width=342) (actual time=0.016..16.851 rows=20137 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                        Buffers: shared hit=12090
                                                  ->  Hash  (cost=375.62..375.62 rows=4053 width=32) (actual time=1.370..1.370 rows=3955 loops=1)
                                                        Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                        Buffers: shared hit=68
                                                        ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..375.62 rows=4053 width=32) (actual time=0.016..0.708 rows=3955 loops=1)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                              Heap Fetches: 0
                                                              Buffers: shared hit=68
                          ->  Limit  (cost=0.86..12.92 rows=1 width=350) (actual time=0.046..0.047 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=350) (actual time=0.044..0.045 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=342) (actual time=0.032..0.033 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..8.45 rows=1 width=342) (actual time=0.031..0.031 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..12.92 rows=1 width=350) (actual time=0.030..0.031 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=350) (actual time=0.030..0.030 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=342) (actual time=0.010..0.010 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..8.45 rows=1 width=342) (actual time=0.009..0.010 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Bitmap Heap Scan on entity_definitions d  (cost=4.17..9.53 rows=2 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Recheck Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Heap Blocks: exact=51
              Buffers: shared hit=102
              ->  Bitmap Index Scan on entity_definitions_number_prefix_key  (cost=0.00..4.17 rows=2 width=0) (actual time=0.001..0.001 rows=3 loops=51)
                    Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
                    Buffers: shared hit=51
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.689 ms
Execution Time: 22.315 ms
```

#### alice_p1 count: hash, 17.7 ms (planning 1.19 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 4053 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=2219.46..2219.47 rows=1 width=8) (actual time=16.199..16.205 rows=1 loops=1)
  Buffers: shared hit=12165
  ->  Limit  (cost=426.71..2219.31 rows=12 width=4) (actual time=1.294..16.173 rows=203 loops=1)
        Buffers: shared hit=12165
        ->  Result  (cost=426.71..2219.31 rows=12 width=4) (actual time=1.293..16.147 rows=203 loops=1)
              Buffers: shared hit=12165
              ->  Append  (cost=426.71..2219.19 rows=12 width=0) (actual time=1.293..16.111 rows=203 loops=1)
                    Buffers: shared hit=12165
                    ->  Subquery Scan on "*SELECT* 1"  (cost=426.71..2193.26 rows=10 width=0) (actual time=1.292..16.043 rows=203 loops=1)
                          Buffers: shared hit=12159
                          ->  Limit  (cost=426.71..2193.16 rows=10 width=4) (actual time=1.292..16.011 rows=203 loops=1)
                                Buffers: shared hit=12159
                                ->  Result  (cost=426.71..2193.16 rows=10 width=4) (actual time=1.291..15.985 rows=203 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=12159
                                      ->  Hash Semi Join  (cost=426.71..2193.16 rows=10 width=0) (actual time=1.287..15.949 rows=203 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=12159
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1764.24 rows=962 width=32) (actual time=0.017..12.118 rows=20137 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 20137
                                                  Buffers: shared hit=12091
                                            ->  Hash  (cost=375.62..375.62 rows=4053 width=32) (actual time=1.253..1.254 rows=3955 loops=1)
                                                  Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                  Buffers: shared hit=68
                                                  ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..375.62 rows=4053 width=32) (actual time=0.012..0.662 rows=3955 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=68
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..12.93 rows=1 width=0) (actual time=0.026..0.027 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..12.92 rows=1 width=4) (actual time=0.025..0.026 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=4) (actual time=0.024..0.025 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=0) (actual time=0.015..0.015 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..8.45 rows=1 width=32) (actual time=0.013..0.014 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..12.93 rows=1 width=0) (actual time=0.007..0.008 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..12.92 rows=1 width=4) (actual time=0.006..0.007 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=4) (actual time=0.006..0.006 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=0) (actual time=0.004..0.004 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..8.45 rows=1 width=32) (actual time=0.003..0.004 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 1.007 ms
Execution Time: 16.281 ms
```

| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1 | today | 1605 | 45.4 / 60.3 | 50.9 / 65.7 | 98.1 / 127.1 | 0 (0.0%) | |
| alice_p1 | today | 2324 | 36.9 / 50.3 | 28.5 / 38.9 | 66.6 / 91.1 | 0 (0.0%) | |

## A cycle 7 (2026-12-06T13:55:57Z)

```
 relname | n_live_tup |         last_analyze          |       last_autoanalyze       
---------+------------+-------------------------------+------------------------------
 records |     400056 | 2026-12-06 13:55:57.429124+00 | 
 rfv_num |     400056 | 2026-12-06 13:55:57.494057+00 | 2026-12-06 13:28:18.14131+00
(2 rows)

 attname  | n_distinct | correlation | n_mcv |                                     mcv                                     |                   mcf                    
----------+------------+-------------+-------+-----------------------------------------------------------------------------+------------------------------------------
 field_id |          2 |   0.9992001 |     2 | {01a24b81-7c66-760b-8308-6d6d18cb7536,4eb25920-9b91-48c2-81ae-f59d42c986c4} | {0.99986666,0.00013333333}
 value    |          4 |  0.48325777 |     4 | {4,3,1,2}                                                                   | {0.4993,0.4822,0.009433334,0.0090666665}
(2 rows)

  attname   | correlation 
------------+-------------
 updated_at |  -0.9994001
(1 row)

  statistics_name  |                               most_common_vals                                |  most_common_freqs   
-------------------+-------------------------------------------------------------------------------+----------------------
 rfv_num_field_mcv | {{00000000-0000-4000-8000-0000000000a1,01a24b81-7c66-760b-8308-6d6d18cb7536}} | {0.9998666666666667}
(1 row)

```

### admin_p1

value estimate (field $6, value 1): planner 3773 rows, actual 3955

#### admin_p1 page: hash, 29.8 ms (planning 2.54 ms)

outer relation `entity_definitions/entity_definitions_pkey`; rfv_num node: estimate 3773 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Limit  (cost=633.86..633.99 rows=51 width=410) (actual time=24.565..24.584 rows=51 loops=1)
  Buffers: shared hit=15892
  ->  Sort  (cost=633.86..643.29 rows=3772 width=410) (actual time=24.564..24.578 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 66kB
        Buffers: shared hit=15892
        ->  Result  (cost=380.09..508.02 rows=3772 width=410) (actual time=1.748..22.492 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=15892
              ->  Hash Left Join  (cost=380.09..479.73 rows=3772 width=383) (actual time=1.739..20.444 rows=3955 loops=1)
                    Hash Cond: (r.assignment_group_id = g.id)
                    Buffers: shared hit=15892
                    ->  Nested Loop  (cost=368.75..458.47 rows=3772 width=375) (actual time=1.713..19.303 rows=3955 loops=1)
                          Buffers: shared hit=15890
                          ->  Nested Loop  (cost=368.33..451.81 rows=1 width=96) (actual time=1.697..3.175 rows=3955 loops=1)
                                Buffers: shared hit=70
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.010..0.013 rows=1 loops=1)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=2
                                ->  HashAggregate  (cost=368.18..405.91 rows=3773 width=32) (actual time=1.685..2.566 rows=3955 loops=1)
                                      Group Key: v.tenant_id, v.record_id
                                      Batches: 1  Memory Usage: 721kB
                                      Buffers: shared hit=68
                                      ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..349.32 rows=3773 width=32) (actual time=0.017..0.627 rows=3955 loops=1)
                                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                            Heap Fetches: 0
                                            Buffers: shared hit=68
                          ->  Index Scan using records_pkey on records r  (cost=0.42..6.55 rows=1 width=343) (actual time=0.004..0.004 rows=1 loops=3955)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v.record_id))
                                Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                                Buffers: shared hit=15820
                    ->  Hash  (cost=11.29..11.29 rows=3 width=40) (actual time=0.018..0.020 rows=4 loops=1)
                          Buckets: 1024  Batches: 1  Memory Usage: 9kB
                          Buffers: shared hit=2
                          ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.013..0.016 rows=4 loops=1)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=2
                                ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.007..0.008 rows=4 loops=1)
                                      Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Heap Blocks: exact=1
                                      Buffers: shared hit=2
                                      ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.003..0.004 rows=4 loops=1)
                                            Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.700 ms
Execution Time: 24.723 ms
```

#### admin_p1 count: hash, 34.6 ms (planning 0.36 ms)

outer relation `records/`; rfv_num node: estimate 3773 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=6598.57..6598.58 rows=1 width=8) (actual time=35.259..35.263 rows=1 loops=1)
  Buffers: shared hit=3405 read=928
  ->  Limit  (cost=396.49..6586.06 rows=1001 width=4) (actual time=1.249..35.138 rows=1001 loops=1)
        Buffers: shared hit=3405 read=928
        ->  Result  (cost=396.49..23720.23 rows=3772 width=4) (actual time=1.248..35.012 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=3405 read=928
              ->  Hash Semi Join  (cost=396.49..23720.23 rows=3772 width=0) (actual time=1.242..34.864 rows=1001 loops=1)
                    Hash Cond: (r.id = v.record_id)
                    Buffers: shared hit=3405 read=928
                    ->  Seq Scan on records r  (cost=0.00..22231.84 rows=399976 width=32) (actual time=0.006..21.721 rows=106095 loops=1)
                          Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                          Buffers: shared hit=3337 read=928
                    ->  Hash  (cost=349.32..349.32 rows=3773 width=32) (actual time=1.207..1.209 rows=3955 loops=1)
                          Buckets: 4096  Batches: 1  Memory Usage: 280kB
                          Buffers: shared hit=68
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..349.32 rows=3773 width=32) (actual time=0.017..0.645 rows=3955 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                Heap Fetches: 0
                                Buffers: shared hit=68
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.340 ms
Execution Time: 35.304 ms
```

### alice_p1

value estimate (field $7, value 1): planner 3773 rows, actual 3955

#### alice_p1 page: walked, 20.8 ms (planning 1.76 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 3773 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Nested Loop Left Join  (cost=2216.08..2254.04 rows=1 width=418) (actual time=17.804..18.044 rows=51 loops=1)
  Buffers: shared hit=12368
  ->  Nested Loop  (cost=2215.92..2245.85 rows=1 width=383) (actual time=17.791..17.943 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=12266
        ->  Subquery Scan on x  (cost=2211.75..2236.29 rows=1 width=351) (actual time=17.774..17.825 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=12164
              ->  Limit  (cost=2211.75..2236.04 rows=11 width=351) (actual time=17.771..17.793 rows=51 loops=1)
                    Buffers: shared hit=12164
                    ->  Merge Append  (cost=2211.75..2236.04 rows=11 width=351) (actual time=17.770..17.788 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=12164
                          ->  Limit  (cost=2210.01..2210.03 rows=9 width=351) (actual time=17.733..17.743 rows=51 loops=1)
                                Buffers: shared hit=12158
                                ->  Sort  (cost=2210.01..2210.03 rows=9 width=351) (actual time=17.733..17.738 rows=51 loops=1)
                                      Sort Key: r.updated_at DESC, r.id DESC
                                      Sort Method: top-N heapsort  Memory: 50kB
                                      Buffers: shared hit=12158
                                      ->  Result  (cost=396.91..2209.86 rows=9 width=351) (actual time=1.187..17.617 rows=203 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=12158
                                            ->  Hash Semi Join  (cost=396.91..2209.86 rows=9 width=343) (actual time=1.184..17.559 rows=203 loops=1)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=12158
                                                  ->  Index Scan using records_list_group on records r  (cost=0.42..1810.68 rows=988 width=343) (actual time=0.015..13.941 rows=20137 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                        Buffers: shared hit=12090
                                                  ->  Hash  (cost=349.32..349.32 rows=3773 width=32) (actual time=1.151..1.151 rows=3955 loops=1)
                                                        Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                        Buffers: shared hit=68
                                                        ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..349.32 rows=3773 width=32) (actual time=0.014..0.628 rows=3955 loops=1)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                              Heap Fetches: 0
                                                              Buffers: shared hit=68
                          ->  Limit  (cost=0.86..12.92 rows=1 width=351) (actual time=0.026..0.027 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=351) (actual time=0.025..0.026 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=343) (actual time=0.016..0.017 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..8.45 rows=1 width=343) (actual time=0.016..0.016 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..12.92 rows=1 width=351) (actual time=0.009..0.010 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=351) (actual time=0.009..0.009 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=343) (actual time=0.007..0.007 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..8.45 rows=1 width=343) (actual time=0.006..0.006 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Bitmap Heap Scan on entity_definitions d  (cost=4.17..9.53 rows=2 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Recheck Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Heap Blocks: exact=51
              Buffers: shared hit=102
              ->  Bitmap Index Scan on entity_definitions_number_prefix_key  (cost=0.00..4.17 rows=2 width=0) (actual time=0.000..0.000 rows=3 loops=51)
                    Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
                    Buffers: shared hit=51
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.415 ms
Execution Time: 18.181 ms
```

#### alice_p1 count: hash, 15.0 ms (planning 0.94 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 3773 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=2236.12..2236.13 rows=1 width=8) (actual time=14.547..14.553 rows=1 loops=1)
  Buffers: shared hit=12165
  ->  Limit  (cost=396.91..2235.98 rows=11 width=4) (actual time=1.190..14.525 rows=203 loops=1)
        Buffers: shared hit=12165
        ->  Result  (cost=396.91..2235.98 rows=11 width=4) (actual time=1.189..14.500 rows=203 loops=1)
              Buffers: shared hit=12165
              ->  Append  (cost=396.91..2235.87 rows=11 width=0) (actual time=1.189..14.467 rows=203 loops=1)
                    Buffers: shared hit=12165
                    ->  Subquery Scan on "*SELECT* 1"  (cost=396.91..2209.95 rows=9 width=0) (actual time=1.188..14.393 rows=203 loops=1)
                          Buffers: shared hit=12159
                          ->  Limit  (cost=396.91..2209.86 rows=9 width=4) (actual time=1.188..14.363 rows=203 loops=1)
                                Buffers: shared hit=12159
                                ->  Result  (cost=396.91..2209.86 rows=9 width=4) (actual time=1.187..14.338 rows=203 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=12159
                                      ->  Hash Semi Join  (cost=396.91..2209.86 rows=9 width=0) (actual time=1.183..14.304 rows=203 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=12159
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1810.68 rows=988 width=32) (actual time=0.015..10.791 rows=20137 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 20137
                                                  Buffers: shared hit=12091
                                            ->  Hash  (cost=349.32..349.32 rows=3773 width=32) (actual time=1.153..1.154 rows=3955 loops=1)
                                                  Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                  Buffers: shared hit=68
                                                  ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..349.32 rows=3773 width=32) (actual time=0.011..0.610 rows=3955 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=68
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..12.93 rows=1 width=0) (actual time=0.036..0.038 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..12.92 rows=1 width=4) (actual time=0.035..0.037 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=4) (actual time=0.034..0.036 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=0) (actual time=0.025..0.027 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..8.45 rows=1 width=32) (actual time=0.024..0.025 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..12.93 rows=1 width=0) (actual time=0.007..0.007 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..12.92 rows=1 width=4) (actual time=0.006..0.007 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=4) (actual time=0.006..0.006 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=0) (actual time=0.004..0.004 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..8.45 rows=1 width=32) (actual time=0.003..0.003 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 0.916 ms
Execution Time: 14.622 ms
```

| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1 | today | 1571 | 46.7 / 59.8 | 52.2 / 66.0 | 100.9 / 125.3 | 0 (0.0%) | |
| alice_p1 | today | 2275 | 38.1 / 50.1 | 29.0 / 38.6 | 68.7 / 90.3 | 0 (0.0%) | |

## A cycle 8 (2026-12-06T13:56:45Z)

```
 relname | n_live_tup |         last_analyze          |       last_autoanalyze       
---------+------------+-------------------------------+------------------------------
 records |     400056 | 2026-12-06 13:56:45.116611+00 | 
 rfv_num |     400056 | 2026-12-06 13:56:45.174213+00 | 2026-12-06 13:28:18.14131+00
(2 rows)

 attname  | n_distinct | correlation | n_mcv |                  mcv                   |                       mcf                       
----------+------------+-------------+-------+----------------------------------------+-------------------------------------------------
 field_id |          2 |      0.9998 |     1 | {01a24b81-7c66-760b-8308-6d6d18cb7536} | {0.9999667}
 value    |          4 |   0.4840192 |     4 | {4,3,1,2}                              | {0.49846667,0.48273334,0.009566667,0.009233333}
(2 rows)

  attname   | correlation 
------------+-------------
 updated_at |     -0.9998
(1 row)

  statistics_name  |                               most_common_vals                                |  most_common_freqs   
-------------------+-------------------------------------------------------------------------------+----------------------
 rfv_num_field_mcv | {{00000000-0000-4000-8000-0000000000a1,01a24b81-7c66-760b-8308-6d6d18cb7536}} | {0.9999666666666667}
(1 row)

```

### admin_p1

value estimate (field $6, value 1): planner 3827 rows, actual 3955

#### admin_p1 page: hash, 28.9 ms (planning 2.61 ms)

outer relation `entity_definitions/entity_definitions_pkey`; rfv_num node: estimate 3827 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Limit  (cost=642.76..642.89 rows=51 width=410) (actual time=21.487..21.500 rows=51 loops=1)
  Buffers: shared hit=15892
  ->  Sort  (cost=642.76..652.32 rows=3826 width=410) (actual time=21.486..21.495 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 66kB
        Buffers: shared hit=15892
        ->  Result  (cost=385.58..515.12 rows=3826 width=410) (actual time=1.586..19.496 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=15892
              ->  Hash Left Join  (cost=385.58..486.42 rows=3826 width=383) (actual time=1.575..17.574 rows=3955 loops=1)
                    Hash Cond: (r.assignment_group_id = g.id)
                    Buffers: shared hit=15892
                    ->  Nested Loop  (cost=374.23..465.02 rows=3826 width=375) (actual time=1.556..16.459 rows=3955 loops=1)
                          Buffers: shared hit=15890
                          ->  Nested Loop  (cost=373.81..458.37 rows=1 width=96) (actual time=1.544..2.820 rows=3955 loops=1)
                                Buffers: shared hit=70
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.009..0.011 rows=1 loops=1)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=2
                                ->  HashAggregate  (cost=373.66..411.93 rows=3827 width=32) (actual time=1.534..2.254 rows=3955 loops=1)
                                      Group Key: v.tenant_id, v.record_id
                                      Batches: 1  Memory Usage: 721kB
                                      Buffers: shared hit=68
                                      ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..354.53 rows=3827 width=32) (actual time=0.017..0.533 rows=3955 loops=1)
                                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                            Heap Fetches: 0
                                            Buffers: shared hit=68
                          ->  Index Scan using records_pkey on records r  (cost=0.42..6.53 rows=1 width=343) (actual time=0.003..0.003 rows=1 loops=3955)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v.record_id))
                                Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                                Buffers: shared hit=15820
                    ->  Hash  (cost=11.29..11.29 rows=3 width=40) (actual time=0.013..0.015 rows=4 loops=1)
                          Buckets: 1024  Batches: 1  Memory Usage: 9kB
                          Buffers: shared hit=2
                          ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.009..0.011 rows=4 loops=1)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=2
                                ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.005..0.006 rows=4 loops=1)
                                      Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Heap Blocks: exact=1
                                      Buffers: shared hit=2
                                      ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.003..0.003 rows=4 loops=1)
                                            Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.672 ms
Execution Time: 21.622 ms
```

#### admin_p1 count: hash, 34.4 ms (planning 0.42 ms)

outer relation `records/`; rfv_num node: estimate 3827 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=6517.26..6517.27 rows=1 width=8) (actual time=32.662..32.666 rows=1 loops=1)
  Buffers: shared hit=3255 read=895
  ->  Limit  (cost=402.38..6504.75 rows=1001 width=4) (actual time=1.194..32.546 rows=1001 loops=1)
        Buffers: shared hit=3255 read=895
        ->  Result  (cost=402.38..23726.72 rows=3826 width=4) (actual time=1.193..32.439 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=3255 read=895
              ->  Hash Semi Join  (cost=402.38..23726.72 rows=3826 width=0) (actual time=1.188..32.292 rows=1001 loops=1)
                    Hash Cond: (r.id = v.record_id)
                    Buffers: shared hit=3255 read=895
                    ->  Seq Scan on records r  (cost=0.00..22231.84 rows=399976 width=32) (actual time=0.007..20.180 rows=100544 loops=1)
                          Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                          Buffers: shared hit=3187 read=895
                    ->  Hash  (cost=354.53..354.53 rows=3827 width=32) (actual time=1.166..1.168 rows=3955 loops=1)
                          Buckets: 4096  Batches: 1  Memory Usage: 280kB
                          Buffers: shared hit=68
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..354.53 rows=3827 width=32) (actual time=0.016..0.624 rows=3955 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                Heap Fetches: 0
                                Buffers: shared hit=68
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.354 ms
Execution Time: 32.705 ms
```

### alice_p1

value estimate (field $7, value 1): planner 3827 rows, actual 3955

#### alice_p1 page: walked, 18.6 ms (planning 1.70 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 3827 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Nested Loop Left Join  (cost=2321.57..2359.57 rows=1 width=418) (actual time=17.028..17.259 rows=51 loops=1)
  Buffers: shared hit=12368
  ->  Nested Loop  (cost=2321.41..2351.37 rows=1 width=383) (actual time=17.018..17.164 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=12266
        ->  Subquery Scan on x  (cost=2317.23..2341.81 rows=1 width=351) (actual time=17.002..17.050 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=12164
              ->  Limit  (cost=2317.23..2341.54 rows=12 width=351) (actual time=17.000..17.020 rows=51 loops=1)
                    Buffers: shared hit=12164
                    ->  Merge Append  (cost=2317.23..2341.54 rows=12 width=351) (actual time=16.999..17.015 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=12164
                          ->  Limit  (cost=2315.50..2315.52 rows=10 width=351) (actual time=16.960..16.969 rows=51 loops=1)
                                Buffers: shared hit=12158
                                ->  Sort  (cost=2315.50..2315.52 rows=10 width=351) (actual time=16.959..16.964 rows=51 loops=1)
                                      Sort Key: r.updated_at DESC, r.id DESC
                                      Sort Method: top-N heapsort  Memory: 50kB
                                      Buffers: shared hit=12158
                                      ->  Result  (cost=402.80..2315.33 rows=10 width=351) (actual time=1.128..16.839 rows=203 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=12158
                                            ->  Hash Semi Join  (cost=402.80..2315.33 rows=10 width=343) (actual time=1.125..16.781 rows=203 loops=1)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=12158
                                                  ->  Index Scan using records_list_group on records r  (cost=0.42..1910.10 rows=1044 width=343) (actual time=0.013..13.201 rows=20137 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                        Buffers: shared hit=12090
                                                  ->  Hash  (cost=354.53..354.53 rows=3827 width=32) (actual time=1.095..1.096 rows=3955 loops=1)
                                                        Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                        Buffers: shared hit=68
                                                        ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..354.53 rows=3827 width=32) (actual time=0.012..0.592 rows=3955 loops=1)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                              Heap Fetches: 0
                                                              Buffers: shared hit=68
                          ->  Limit  (cost=0.86..12.92 rows=1 width=351) (actual time=0.027..0.028 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=351) (actual time=0.026..0.027 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=343) (actual time=0.019..0.020 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..8.45 rows=1 width=343) (actual time=0.019..0.019 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..12.92 rows=1 width=351) (actual time=0.010..0.010 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=351) (actual time=0.009..0.010 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=343) (actual time=0.007..0.007 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..8.45 rows=1 width=343) (actual time=0.006..0.007 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Bitmap Heap Scan on entity_definitions d  (cost=4.17..9.53 rows=2 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Recheck Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Heap Blocks: exact=51
              Buffers: shared hit=102
              ->  Bitmap Index Scan on entity_definitions_number_prefix_key  (cost=0.00..4.17 rows=2 width=0) (actual time=0.000..0.000 rows=3 loops=51)
                    Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
                    Buffers: shared hit=51
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.384 ms
Execution Time: 17.388 ms
```

#### alice_p1 count: hash, 13.8 ms (planning 0.90 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 3827 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=2341.62..2341.63 rows=1 width=8) (actual time=12.873..12.878 rows=1 loops=1)
  Buffers: shared hit=12165
  ->  Limit  (cost=402.80..2341.47 rows=12 width=4) (actual time=1.106..12.850 rows=203 loops=1)
        Buffers: shared hit=12165
        ->  Result  (cost=402.80..2341.47 rows=12 width=4) (actual time=1.105..12.827 rows=203 loops=1)
              Buffers: shared hit=12165
              ->  Append  (cost=402.80..2341.35 rows=12 width=0) (actual time=1.105..12.797 rows=203 loops=1)
                    Buffers: shared hit=12165
                    ->  Subquery Scan on "*SELECT* 1"  (cost=402.80..2315.43 rows=10 width=0) (actual time=1.104..12.743 rows=203 loops=1)
                          Buffers: shared hit=12159
                          ->  Limit  (cost=402.80..2315.33 rows=10 width=4) (actual time=1.104..12.713 rows=203 loops=1)
                                Buffers: shared hit=12159
                                ->  Result  (cost=402.80..2315.33 rows=10 width=4) (actual time=1.104..12.691 rows=203 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=12159
                                      ->  Hash Semi Join  (cost=402.80..2315.33 rows=10 width=0) (actual time=1.099..12.658 rows=203 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=12159
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1910.10 rows=1044 width=32) (actual time=0.014..9.366 rows=20137 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 20137
                                                  Buffers: shared hit=12091
                                            ->  Hash  (cost=354.53..354.53 rows=3827 width=32) (actual time=1.072..1.073 rows=3955 loops=1)
                                                  Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                  Buffers: shared hit=68
                                                  ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..354.53 rows=3827 width=32) (actual time=0.010..0.589 rows=3955 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=68
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..12.93 rows=1 width=0) (actual time=0.019..0.020 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..12.92 rows=1 width=4) (actual time=0.018..0.019 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=4) (actual time=0.017..0.018 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=0) (actual time=0.011..0.011 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..8.45 rows=1 width=32) (actual time=0.010..0.010 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..12.93 rows=1 width=0) (actual time=0.006..0.007 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..12.92 rows=1 width=4) (actual time=0.006..0.006 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=4) (actual time=0.005..0.006 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=0) (actual time=0.004..0.004 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..8.45 rows=1 width=32) (actual time=0.003..0.003 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 0.923 ms
Execution Time: 12.939 ms
```

| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1 | today | 1587 | 45.7 / 61.8 | 51.4 / 67.8 | 99.2 / 129.5 | 0 (0.0%) | |
| alice_p1 | today | 2381 | 36.5 / 48.0 | 27.9 / 36.9 | 66.3 / 86.7 | 0 (0.0%) | |

## A cycle 9 (2026-12-06T13:57:32Z)

```
 relname | n_live_tup |         last_analyze          |       last_autoanalyze       
---------+------------+-------------------------------+------------------------------
 records |     400056 | 2026-12-06 13:57:32.607198+00 | 
 rfv_num |     400056 | 2026-12-06 13:57:32.702515+00 | 2026-12-06 13:28:18.14131+00
(2 rows)

 attname  | n_distinct | correlation | n_mcv |                  mcv                   |                  mcf                  
----------+------------+-------------+-------+----------------------------------------+---------------------------------------
 field_id |          2 |      0.9998 |     1 | {01a24b81-7c66-760b-8308-6d6d18cb7536} | {0.9999667}
 value    |          4 |  0.48923144 |     4 | {4,3,1,2}                              | {0.4979,0.48143333,0.011,0.009666666}
(2 rows)

  attname   | correlation 
------------+-------------
 updated_at |     -0.9998
(1 row)

  statistics_name  |                               most_common_vals                                |  most_common_freqs   
-------------------+-------------------------------------------------------------------------------+----------------------
 rfv_num_field_mcv | {{00000000-0000-4000-8000-0000000000a1,01a24b81-7c66-760b-8308-6d6d18cb7536}} | {0.9999666666666667}
(1 row)

```

### admin_p1

value estimate (field $6, value 1): planner 4400 rows, actual 3955

#### admin_p1 page: hash, 46.4 ms (planning 3.42 ms)

outer relation `entity_definitions/entity_definitions_pkey`; rfv_num node: estimate 4400 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Limit  (cost=734.72..734.85 rows=51 width=409) (actual time=29.284..29.302 rows=51 loops=1)
  Buffers: shared hit=15892
  ->  Sort  (cost=734.72..745.72 rows=4399 width=409) (actual time=29.282..29.296 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 66kB
        Buffers: shared hit=15892
        ->  Result  (cost=441.34..587.96 rows=4399 width=409) (actual time=1.960..26.885 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=15892
              ->  Hash Left Join  (cost=441.34..554.97 rows=4399 width=382) (actual time=1.926..24.645 rows=3955 loops=1)
                    Hash Cond: (r.assignment_group_id = g.id)
                    Buffers: shared hit=15892
                    ->  Nested Loop  (cost=429.99..532.06 rows=4399 width=374) (actual time=1.869..23.363 rows=3955 loops=1)
                          Buffers: shared hit=15890
                          ->  Nested Loop  (cost=429.57..525.59 rows=1 width=96) (actual time=1.850..3.618 rows=3955 loops=1)
                                Buffers: shared hit=70
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.014..0.017 rows=1 loops=1)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=2
                                ->  HashAggregate  (cost=429.42..473.42 rows=4400 width=32) (actual time=1.834..2.966 rows=3955 loops=1)
                                      Group Key: v.tenant_id, v.record_id
                                      Batches: 1  Memory Usage: 721kB
                                      Buffers: shared hit=68
                                      ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..407.42 rows=4400 width=32) (actual time=0.020..0.682 rows=3955 loops=1)
                                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                            Heap Fetches: 0
                                            Buffers: shared hit=68
                          ->  Index Scan using records_pkey on records r  (cost=0.42..6.35 rows=1 width=342) (actual time=0.004..0.004 rows=1 loops=3955)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v.record_id))
                                Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                                Buffers: shared hit=15820
                    ->  Hash  (cost=11.29..11.29 rows=3 width=40) (actual time=0.047..0.049 rows=4 loops=1)
                          Buckets: 1024  Batches: 1  Memory Usage: 9kB
                          Buffers: shared hit=2
                          ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.040..0.044 rows=4 loops=1)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=2
                                ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.009..0.011 rows=4 loops=1)
                                      Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Heap Blocks: exact=1
                                      Buffers: shared hit=2
                                      ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.006..0.006 rows=4 loops=1)
                                            Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.882 ms
Execution Time: 29.471 ms
```

#### admin_p1 count: hash, 38.2 ms (planning 0.47 ms)

outer relation `records/`; rfv_num node: estimate 4400 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=5783.89..5783.90 rows=1 width=8) (actual time=39.002..39.007 rows=1 loops=1)
  Buffers: shared hit=3324 read=766
  ->  Limit  (cost=462.44..5771.38 rows=1001 width=4) (actual time=1.377..38.855 rows=1001 loops=1)
        Buffers: shared hit=3324 read=766
        ->  Result  (cost=462.44..23793.15 rows=4399 width=4) (actual time=1.376..38.729 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=3324 read=766
              ->  Hash Semi Join  (cost=462.44..23793.15 rows=4399 width=0) (actual time=1.369..38.560 rows=1001 loops=1)
                    Hash Cond: (r.id = v.record_id)
                    Buffers: shared hit=3324 read=766
                    ->  Seq Scan on records r  (cost=0.00..22231.84 rows=399976 width=32) (actual time=0.009..25.254 rows=99049 loops=1)
                          Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                          Rows Removed by Filter: 50
                          Buffers: shared hit=3256 read=766
                    ->  Hash  (cost=407.42..407.42 rows=4400 width=32) (actual time=1.345..1.347 rows=3955 loops=1)
                          Buckets: 8192  Batches: 1  Memory Usage: 312kB
                          Buffers: shared hit=68
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..407.42 rows=4400 width=32) (actual time=0.021..0.776 rows=3955 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                Heap Fetches: 0
                                Buffers: shared hit=68
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.400 ms
Execution Time: 39.052 ms
```

### alice_p1

value estimate (field $7, value 1): planner 4400 rows, actual 3955

#### alice_p1 page: walked, 23.8 ms (planning 2.40 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 4400 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Nested Loop Left Join  (cost=2337.90..2375.94 rows=1 width=417) (actual time=23.884..24.146 rows=51 loops=1)
  Buffers: shared hit=12368
  ->  Nested Loop  (cost=2337.74..2367.74 rows=1 width=382) (actual time=23.869..24.036 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=12266
        ->  Subquery Scan on x  (cost=2333.57..2358.18 rows=1 width=350) (actual time=23.846..23.903 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=12164
              ->  Limit  (cost=2333.57..2357.89 rows=13 width=350) (actual time=23.843..23.868 rows=51 loops=1)
                    Buffers: shared hit=12164
                    ->  Merge Append  (cost=2333.57..2357.89 rows=13 width=350) (actual time=23.842..23.862 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=12164
                          ->  Limit  (cost=2331.83..2331.86 rows=11 width=350) (actual time=23.782..23.793 rows=51 loops=1)
                                Buffers: shared hit=12158
                                ->  Sort  (cost=2331.83..2331.86 rows=11 width=350) (actual time=23.780..23.787 rows=51 loops=1)
                                      Sort Key: r.updated_at DESC, r.id DESC
                                      Sort Method: top-N heapsort  Memory: 50kB
                                      Buffers: shared hit=12158
                                      ->  Result  (cost=462.86..2331.64 rows=11 width=350) (actual time=1.298..23.591 rows=203 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=12158
                                            ->  Hash Semi Join  (cost=462.86..2331.64 rows=11 width=342) (actual time=1.294..23.523 rows=203 loops=1)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=12158
                                                  ->  Index Scan using records_list_group on records r  (cost=0.42..1866.40 rows=1021 width=342) (actual time=0.017..19.205 rows=20137 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                        Buffers: shared hit=12090
                                                  ->  Hash  (cost=407.42..407.42 rows=4400 width=32) (actual time=1.251..1.252 rows=3955 loops=1)
                                                        Buckets: 8192  Batches: 1  Memory Usage: 312kB
                                                        Buffers: shared hit=68
                                                        ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..407.42 rows=4400 width=32) (actual time=0.016..0.675 rows=3955 loops=1)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                              Heap Fetches: 0
                                                              Buffers: shared hit=68
                          ->  Limit  (cost=0.86..12.92 rows=1 width=350) (actual time=0.046..0.048 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=350) (actual time=0.045..0.046 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=342) (actual time=0.033..0.034 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..8.45 rows=1 width=342) (actual time=0.032..0.033 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..12.92 rows=1 width=350) (actual time=0.011..0.012 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=350) (actual time=0.010..0.011 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=342) (actual time=0.008..0.008 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..8.45 rows=1 width=342) (actual time=0.007..0.007 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Bitmap Heap Scan on entity_definitions d  (cost=4.17..9.53 rows=2 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Recheck Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Heap Blocks: exact=51
              Buffers: shared hit=102
              ->  Bitmap Index Scan on entity_definitions_number_prefix_key  (cost=0.00..4.17 rows=2 width=0) (actual time=0.001..0.001 rows=3 loops=51)
                    Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
                    Buffers: shared hit=51
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.578 ms
Execution Time: 24.304 ms
```

#### alice_p1 count: hash, 18.9 ms (planning 1.20 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 4400 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=2357.97..2357.98 rows=1 width=8) (actual time=18.187..18.194 rows=1 loops=1)
  Buffers: shared hit=12165
  ->  Limit  (cost=462.86..2357.81 rows=13 width=4) (actual time=1.337..18.156 rows=203 loops=1)
        Buffers: shared hit=12165
        ->  Result  (cost=462.86..2357.81 rows=13 width=4) (actual time=1.336..18.129 rows=203 loops=1)
              Buffers: shared hit=12165
              ->  Append  (cost=462.86..2357.68 rows=13 width=0) (actual time=1.335..18.092 rows=203 loops=1)
                    Buffers: shared hit=12165
                    ->  Subquery Scan on "*SELECT* 1"  (cost=462.86..2331.75 rows=11 width=0) (actual time=1.334..18.020 rows=203 loops=1)
                          Buffers: shared hit=12159
                          ->  Limit  (cost=462.86..2331.64 rows=11 width=4) (actual time=1.333..17.985 rows=203 loops=1)
                                Buffers: shared hit=12159
                                ->  Result  (cost=462.86..2331.64 rows=11 width=4) (actual time=1.333..17.959 rows=203 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=12159
                                      ->  Hash Semi Join  (cost=462.86..2331.64 rows=11 width=0) (actual time=1.328..17.920 rows=203 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=12159
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1866.40 rows=1021 width=32) (actual time=0.020..13.955 rows=20137 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 20137
                                                  Buffers: shared hit=12091
                                            ->  Hash  (cost=407.42..407.42 rows=4400 width=32) (actual time=1.286..1.287 rows=3955 loops=1)
                                                  Buckets: 8192  Batches: 1  Memory Usage: 312kB
                                                  Buffers: shared hit=68
                                                  ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..407.42 rows=4400 width=32) (actual time=0.012..0.716 rows=3955 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=68
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..12.93 rows=1 width=0) (actual time=0.028..0.029 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..12.92 rows=1 width=4) (actual time=0.027..0.028 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=4) (actual time=0.026..0.026 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=0) (actual time=0.015..0.015 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..8.45 rows=1 width=32) (actual time=0.014..0.014 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..12.93 rows=1 width=0) (actual time=0.007..0.009 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..12.92 rows=1 width=4) (actual time=0.007..0.007 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..12.92 rows=1 width=4) (actual time=0.006..0.007 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..12.92 rows=1 width=0) (actual time=0.004..0.004 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..8.45 rows=1 width=32) (actual time=0.003..0.003 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 1.021 ms
Execution Time: 18.268 ms
```

| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1 | today | 1658 | 45.0 / 58.3 | 48.5 / 63.8 | 95.9 / 121.2 | 0 (0.0%) | |
| alice_p1 | today | 1912 | 42.5 / 67.2 | 32.8 / 53.4 | 77.5 / 123.4 | 0 (0.0%) | |

## A cycle 10 (2026-12-06T13:58:20Z)

```
 relname | n_live_tup |         last_analyze          |       last_autoanalyze       
---------+------------+-------------------------------+------------------------------
 records |     400056 | 2026-12-06 13:58:20.770737+00 | 
 rfv_num |     400056 | 2026-12-06 13:58:20.856009+00 | 2026-12-06 13:28:18.14131+00
(2 rows)

 attname  | n_distinct | correlation | n_mcv |                                     mcv                                     |                       mcf                       
----------+------------+-------------+-------+-----------------------------------------------------------------------------+-------------------------------------------------
 field_id |          2 |  0.99840045 |     2 | {01a24b81-7c66-760b-8308-6d6d18cb7536,4eb25920-9b91-48c2-81ae-f59d42c986c4} | {0.9997333,0.00026666667}
 value    |          4 |   0.4922872 |     4 | {4,3,1,2}                                                                   | {0.49946666,0.48306668,0.009333333,0.008133333}
(2 rows)

  attname   | correlation 
------------+-------------
 updated_at |     -0.9998
(1 row)

  statistics_name  |                               most_common_vals                                |  most_common_freqs   
-------------------+-------------------------------------------------------------------------------+----------------------
 rfv_num_field_mcv | {{00000000-0000-4000-8000-0000000000a1,01a24b81-7c66-760b-8308-6d6d18cb7536}} | {0.9997333333333334}
(1 row)

```

### admin_p1

value estimate (field $6, value 1): planner 3733 rows, actual 3955

#### admin_p1 page: hash, 30.2 ms (planning 2.72 ms)

outer relation `entity_definitions/entity_definitions_pkey`; rfv_num node: estimate 3733 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Limit  (cost=626.24..626.36 rows=51 width=409) (actual time=23.612..23.627 rows=51 loops=1)
  Buffers: shared hit=15892
  ->  Sort  (cost=626.24..635.57 rows=3732 width=409) (actual time=23.610..23.620 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 66kB
        Buffers: shared hit=15892
        ->  Result  (cost=374.99..501.73 rows=3732 width=409) (actual time=1.717..21.479 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=15892
              ->  Hash Left Join  (cost=374.99..473.74 rows=3732 width=382) (actual time=1.706..19.333 rows=3955 loops=1)
                    Hash Cond: (r.assignment_group_id = g.id)
                    Buffers: shared hit=15892
                    ->  Nested Loop  (cost=363.65..452.59 rows=3732 width=374) (actual time=1.684..18.183 rows=3955 loops=1)
                          Buffers: shared hit=15890
                          ->  Nested Loop  (cost=363.23..445.91 rows=1 width=96) (actual time=1.670..3.036 rows=3955 loops=1)
                                Buffers: shared hit=70
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.012..0.014 rows=1 loops=1)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=2
                                ->  HashAggregate  (cost=363.08..400.41 rows=3733 width=32) (actual time=1.657..2.424 rows=3955 loops=1)
                                      Group Key: v.tenant_id, v.record_id
                                      Batches: 1  Memory Usage: 721kB
                                      Buffers: shared hit=68
                                      ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..344.42 rows=3733 width=32) (actual time=0.020..0.584 rows=3955 loops=1)
                                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                            Heap Fetches: 0
                                            Buffers: shared hit=68
                          ->  Index Scan using records_pkey on records r  (cost=0.42..6.57 rows=1 width=342) (actual time=0.003..0.003 rows=1 loops=3955)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v.record_id))
                                Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                                Buffers: shared hit=15820
                    ->  Hash  (cost=11.29..11.29 rows=3 width=40) (actual time=0.015..0.017 rows=4 loops=1)
                          Buckets: 1024  Batches: 1  Memory Usage: 9kB
                          Buffers: shared hit=2
                          ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.010..0.013 rows=4 loops=1)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=2
                                ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.006..0.008 rows=4 loops=1)
                                      Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Heap Blocks: exact=1
                                      Buffers: shared hit=2
                                      ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.003..0.004 rows=4 loops=1)
                                            Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.802 ms
Execution Time: 23.782 ms
```

#### admin_p1 count: hash, 34.5 ms (planning 0.38 ms)

outer relation `records/`; rfv_num node: estimate 3733 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=6659.36..6659.37 rows=1 width=8) (actual time=39.532..39.537 rows=1 loops=1)
  Buffers: shared hit=3266 read=831
  ->  Limit  (cost=391.09..6646.85 rows=1001 width=4) (actual time=1.305..39.390 rows=1001 loops=1)
        Buffers: shared hit=3266 read=831
        ->  Result  (cost=391.09..23714.25 rows=3732 width=4) (actual time=1.304..39.273 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=3266 read=831
              ->  Hash Semi Join  (cost=391.09..23714.25 rows=3732 width=0) (actual time=1.298..39.104 rows=1001 loops=1)
                    Hash Cond: (r.id = v.record_id)
                    Buffers: shared hit=3266 read=831
                    ->  Seq Scan on records r  (cost=0.00..22231.84 rows=399923 width=32) (actual time=0.008..25.022 rows=99211 loops=1)
                          Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                          Rows Removed by Filter: 50
                          Buffers: shared hit=3198 read=831
                    ->  Hash  (cost=344.42..344.42 rows=3733 width=32) (actual time=1.281..1.283 rows=3955 loops=1)
                          Buckets: 4096  Batches: 1  Memory Usage: 280kB
                          Buffers: shared hit=68
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..344.42 rows=3733 width=32) (actual time=0.018..0.686 rows=3955 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                Heap Fetches: 0
                                Buffers: shared hit=68
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.389 ms
Execution Time: 39.586 ms
```

### alice_p1

value estimate (field $7, value 1): planner 3733 rows, actual 3955

#### alice_p1 page: walked, 25.8 ms (planning 1.93 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 3733 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Nested Loop Left Join  (cost=2197.10..2230.58 rows=1 width=417) (actual time=22.249..22.513 rows=51 loops=1)
  Buffers: shared hit=12368
  ->  Nested Loop  (cost=2196.94..2222.38 rows=1 width=382) (actual time=22.234..22.401 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=12266
        ->  Subquery Scan on x  (cost=2192.77..2212.82 rows=1 width=350) (actual time=22.212..22.269 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=12164
              ->  Limit  (cost=2192.77..2212.57 rows=11 width=350) (actual time=22.209..22.234 rows=51 loops=1)
                    Buffers: shared hit=12164
                    ->  Merge Append  (cost=2192.77..2212.57 rows=11 width=350) (actual time=22.207..22.227 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=12164
                          ->  Limit  (cost=2191.03..2191.05 rows=9 width=350) (actual time=22.148..22.159 rows=51 loops=1)
                                Buffers: shared hit=12158
                                ->  Sort  (cost=2191.03..2191.05 rows=9 width=350) (actual time=22.147..22.154 rows=51 loops=1)
                                      Sort Key: r.updated_at DESC, r.id DESC
                                      Sort Method: top-N heapsort  Memory: 50kB
                                      Buffers: shared hit=12158
                                      ->  Result  (cost=391.51..2190.89 rows=9 width=350) (actual time=1.322..21.998 rows=203 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=12158
                                            ->  Hash Semi Join  (cost=391.51..2190.89 rows=9 width=342) (actual time=1.319..21.930 rows=203 loops=1)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=12158
                                                  ->  Index Scan using records_list_group on records r  (cost=0.42..1797.12 rows=981 width=342) (actual time=0.019..17.687 rows=20137 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                        Buffers: shared hit=12090
                                                  ->  Hash  (cost=344.42..344.42 rows=3733 width=32) (actual time=1.278..1.279 rows=3955 loops=1)
                                                        Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                        Buffers: shared hit=68
                                                        ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..344.42 rows=3733 width=32) (actual time=0.016..0.709 rows=3955 loops=1)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                              Heap Fetches: 0
                                                              Buffers: shared hit=68
                          ->  Limit  (cost=0.86..10.67 rows=1 width=350) (actual time=0.045..0.047 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..10.67 rows=1 width=350) (actual time=0.044..0.045 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..10.67 rows=1 width=342) (actual time=0.034..0.035 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=342) (actual time=0.033..0.033 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..10.68 rows=1 width=350) (actual time=0.012..0.013 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..10.68 rows=1 width=350) (actual time=0.011..0.012 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..10.68 rows=1 width=342) (actual time=0.008..0.009 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.21 rows=1 width=342) (actual time=0.007..0.008 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Bitmap Heap Scan on entity_definitions d  (cost=4.17..9.53 rows=2 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Recheck Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Heap Blocks: exact=51
              Buffers: shared hit=102
              ->  Bitmap Index Scan on entity_definitions_number_prefix_key  (cost=0.00..4.17 rows=2 width=0) (actual time=0.001..0.001 rows=3 loops=51)
                    Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
                    Buffers: shared hit=51
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.706 ms
Execution Time: 22.727 ms
```

#### alice_p1 count: hash, 18.7 ms (planning 1.13 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 3733 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=2212.65..2212.66 rows=1 width=8) (actual time=17.776..17.783 rows=1 loops=1)
  Buffers: shared hit=12165
  ->  Limit  (cost=391.51..2212.52 rows=11 width=4) (actual time=1.308..17.732 rows=203 loops=1)
        Buffers: shared hit=12165
        ->  Result  (cost=391.51..2212.52 rows=11 width=4) (actual time=1.307..17.705 rows=203 loops=1)
              Buffers: shared hit=12165
              ->  Append  (cost=391.51..2212.41 rows=11 width=0) (actual time=1.306..17.669 rows=203 loops=1)
                    Buffers: shared hit=12165
                    ->  Subquery Scan on "*SELECT* 1"  (cost=391.51..2190.98 rows=9 width=0) (actual time=1.306..17.594 rows=203 loops=1)
                          Buffers: shared hit=12159
                          ->  Limit  (cost=391.51..2190.89 rows=9 width=4) (actual time=1.305..17.561 rows=203 loops=1)
                                Buffers: shared hit=12159
                                ->  Result  (cost=391.51..2190.89 rows=9 width=4) (actual time=1.304..17.518 rows=203 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=12159
                                      ->  Hash Semi Join  (cost=391.51..2190.89 rows=9 width=0) (actual time=1.299..17.480 rows=203 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=12159
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1797.12 rows=981 width=32) (actual time=0.019..13.388 rows=20137 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 20137
                                                  Buffers: shared hit=12091
                                            ->  Hash  (cost=344.42..344.42 rows=3733 width=32) (actual time=1.263..1.264 rows=3955 loops=1)
                                                  Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                  Buffers: shared hit=68
                                                  ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..344.42 rows=3733 width=32) (actual time=0.012..0.670 rows=3955 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=68
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..10.68 rows=1 width=0) (actual time=0.031..0.032 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..10.67 rows=1 width=4) (actual time=0.031..0.032 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..10.67 rows=1 width=4) (actual time=0.029..0.030 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..10.67 rows=1 width=0) (actual time=0.017..0.017 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=32) (actual time=0.016..0.016 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..10.69 rows=1 width=0) (actual time=0.009..0.009 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..10.68 rows=1 width=4) (actual time=0.008..0.009 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..10.68 rows=1 width=4) (actual time=0.007..0.008 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..10.68 rows=1 width=0) (actual time=0.005..0.006 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.21 rows=1 width=32) (actual time=0.005..0.005 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..4.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 1.066 ms
Execution Time: 17.860 ms
```

| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1 | today | 1536 | 46.6 / 68.0 | 51.5 / 76.8 | 100.2 / 145.2 | 0 (0.0%) | |
| alice_p1 | today | 2222 | 39.0 / 50.8 | 29.8 / 40.5 | 70.5 / 91.9 | 0 (0.0%) | |

## B. Prototype P1-P3, k = 8001

```
SET
INSERT 0 4000
SET
 f1_rows | f1_alice_visible 
---------+------------------
    4000 |              214
(1 row)

```

## B cycle 1 (2026-12-06T13:59:09Z)

```
 relname | n_live_tup |         last_analyze          |       last_autoanalyze       
---------+------------+-------------------------------+------------------------------
 records |     400056 | 2026-12-06 13:59:09.524495+00 | 
 rfv_num |     404056 | 2026-12-06 13:59:09.610492+00 | 2026-12-06 13:28:18.14131+00
(2 rows)

 attname  | n_distinct | correlation | n_mcv |                  mcv                   |                      mcf                      
----------+------------+-------------+-------+----------------------------------------+-----------------------------------------------
 field_id |          2 |      0.9998 |     1 | {01a24b81-7c66-760b-8308-6d6d18cb7536} | {0.9999667}
 value    |          5 |    0.498723 |     5 | {4,3,101,1,2}                          | {0.4958,0.47523335,0.0106,0.0092,0.009166666}
(2 rows)

  attname   | correlation 
------------+-------------
 updated_at |     -0.9998
(1 row)

  statistics_name  |                               most_common_vals                                |  most_common_freqs   
-------------------+-------------------------------------------------------------------------------+----------------------
 rfv_num_field_mcv | {{00000000-0000-4000-8000-0000000000a1,01a24b81-7c66-760b-8308-6d6d18cb7536}} | {0.9999666666666667}
(1 row)

```

### admin_p1

value estimate (field $6, value 1): planner 3717 rows, actual 3955

#### admin_p1 page: hash, 34.8 ms (planning 2.08 ms)

outer relation `entity_definitions/entity_definitions_pkey`; rfv_num node: estimate 3717 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Limit  (cost=674.35..674.48 rows=51 width=410) (actual time=26.447..26.463 rows=51 loops=1)
  Buffers: shared hit=15894
  ->  Sort  (cost=674.35..683.65 rows=3717 width=410) (actual time=26.446..26.458 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 66kB
        Buffers: shared hit=15894
        ->  Result  (cost=424.08..550.35 rows=3717 width=410) (actual time=1.308..24.412 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=15894
              ->  Hash Left Join  (cost=424.08..522.47 rows=3717 width=383) (actual time=1.298..22.465 rows=3955 loops=1)
                    Hash Cond: (r.assignment_group_id = g.id)
                    Buffers: shared hit=15894
                    ->  Nested Loop  (cost=412.73..501.36 rows=3717 width=375) (actual time=1.277..21.401 rows=3955 loops=1)
                          Buffers: shared hit=15892
                          ->  Nested Loop  (cost=412.31..494.67 rows=1 width=96) (actual time=1.266..3.646 rows=3955 loops=1)
                                Buffers: shared hit=72
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.009..0.011 rows=1 loops=1)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=2
                                ->  HashAggregate  (cost=412.16..449.33 rows=3717 width=32) (actual time=1.255..3.069 rows=3955 loops=1)
                                      Group Key: v.tenant_id, v.record_id
                                      Batches: 1  Memory Usage: 721kB
                                      Buffers: shared hit=70
                                      ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..393.58 rows=3717 width=32) (actual time=0.016..0.437 rows=3955 loops=1)
                                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                            Heap Fetches: 2
                                            Buffers: shared hit=70
                          ->  Index Scan using records_pkey on records r  (cost=0.42..6.57 rows=1 width=343) (actual time=0.004..0.004 rows=1 loops=3955)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v.record_id))
                                Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                                Buffers: shared hit=15820
                    ->  Hash  (cost=11.29..11.29 rows=3 width=40) (actual time=0.015..0.016 rows=4 loops=1)
                          Buckets: 1024  Batches: 1  Memory Usage: 9kB
                          Buffers: shared hit=2
                          ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.011..0.013 rows=4 loops=1)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=2
                                ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.007..0.008 rows=4 loops=1)
                                      Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Heap Blocks: exact=1
                                      Buffers: shared hit=2
                                      ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.003..0.004 rows=4 loops=1)
                                            Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.573 ms
Execution Time: 26.584 ms
```

#### admin_p1 count: hash, 31.9 ms (planning 0.30 ms)

outer relation `records/`; rfv_num node: estimate 3717 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=6733.58..6733.59 rows=1 width=8) (actual time=39.582..39.586 rows=1 loops=1)
  Buffers: shared hit=2908 read=1445
  ->  Limit  (cost=440.05..6721.07 rows=1001 width=4) (actual time=1.057..39.446 rows=1001 loops=1)
        Buffers: shared hit=2908 read=1445
        ->  Result  (cost=440.05..23763.25 rows=3717 width=4) (actual time=1.057..39.326 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=2908 read=1445
              ->  Hash Semi Join  (cost=440.05..23763.25 rows=3717 width=0) (actual time=1.052..39.167 rows=1001 loops=1)
                    Hash Cond: (r.id = v.record_id)
                    Buffers: shared hit=2908 read=1445
                    ->  Seq Scan on records r  (cost=0.00..22231.84 rows=400003 width=32) (actual time=0.007..25.077 rows=106487 loops=1)
                          Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                          Buffers: shared hit=2838 read=1445
                    ->  Hash  (cost=393.58..393.58 rows=3717 width=32) (actual time=1.031..1.032 rows=3955 loops=1)
                          Buckets: 4096  Batches: 1  Memory Usage: 280kB
                          Buffers: shared hit=70
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..393.58 rows=3717 width=32) (actual time=0.017..0.571 rows=3955 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                Heap Fetches: 2
                                Buffers: shared hit=70
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.298 ms
Execution Time: 39.626 ms
```

### alice_p1

value estimate (field $7, value 1): planner 3717 rows, actual 3955

#### alice_p1 page: walked, 48.2 ms (planning 1.76 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 3717 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Nested Loop Left Join  (cost=2234.63..2276.10 rows=1 width=418) (actual time=22.820..23.113 rows=51 loops=1)
  Buffers: shared hit=12370
  ->  Nested Loop  (cost=2234.47..2267.90 rows=1 width=383) (actual time=22.804..22.989 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=12268
        ->  Subquery Scan on x  (cost=2230.29..2258.34 rows=1 width=351) (actual time=22.783..22.845 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=12166
              ->  Limit  (cost=2230.29..2258.09 rows=11 width=351) (actual time=22.779..22.807 rows=51 loops=1)
                    Buffers: shared hit=12166
                    ->  Merge Append  (cost=2230.29..2258.09 rows=11 width=351) (actual time=22.778..22.800 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=12166
                          ->  Limit  (cost=2228.55..2228.58 rows=9 width=351) (actual time=22.716..22.729 rows=51 loops=1)
                                Buffers: shared hit=12160
                                ->  Sort  (cost=2228.55..2228.58 rows=9 width=351) (actual time=22.715..22.723 rows=51 loops=1)
                                      Sort Key: r.updated_at DESC, r.id DESC
                                      Sort Method: top-N heapsort  Memory: 50kB
                                      Buffers: shared hit=12160
                                      ->  Result  (cost=440.48..2228.41 rows=9 width=351) (actual time=2.178..22.494 rows=203 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=12160
                                            ->  Hash Semi Join  (cost=440.48..2228.41 rows=9 width=343) (actual time=2.172..22.423 rows=203 loops=1)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=12160
                                                  ->  Index Scan using records_list_group on records r  (cost=0.42..1785.70 rows=976 width=343) (actual time=0.020..17.032 rows=20137 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                        Buffers: shared hit=12090
                                                  ->  Hash  (cost=393.58..393.58 rows=3717 width=32) (actual time=2.057..2.058 rows=3955 loops=1)
                                                        Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                        Buffers: shared hit=70
                                                        ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..393.58 rows=3717 width=32) (actual time=0.016..1.126 rows=3955 loops=1)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                              Heap Fetches: 2
                                                              Buffers: shared hit=70
                          ->  Limit  (cost=0.86..14.67 rows=1 width=351) (actual time=0.047..0.049 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=351) (actual time=0.045..0.047 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=343) (actual time=0.034..0.035 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=343) (actual time=0.033..0.033 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..14.68 rows=1 width=351) (actual time=0.012..0.013 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.68 rows=1 width=351) (actual time=0.011..0.012 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.68 rows=1 width=343) (actual time=0.009..0.009 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.21 rows=1 width=343) (actual time=0.008..0.009 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Bitmap Heap Scan on entity_definitions d  (cost=4.17..9.53 rows=2 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Recheck Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Heap Blocks: exact=51
              Buffers: shared hit=102
              ->  Bitmap Index Scan on entity_definitions_number_prefix_key  (cost=0.00..4.17 rows=2 width=0) (actual time=0.001..0.001 rows=3 loops=51)
                    Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
                    Buffers: shared hit=51
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.284 ms
Execution Time: 23.247 ms
```

#### alice_p1 count: hash, 18.1 ms (planning 1.40 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 3717 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=2258.17..2258.18 rows=1 width=8) (actual time=16.737..16.744 rows=1 loops=1)
  Buffers: shared hit=12167
  ->  Limit  (cost=440.48..2258.03 rows=11 width=4) (actual time=1.107..16.712 rows=203 loops=1)
        Buffers: shared hit=12167
        ->  Result  (cost=440.48..2258.03 rows=11 width=4) (actual time=1.106..16.689 rows=203 loops=1)
              Buffers: shared hit=12167
              ->  Append  (cost=440.48..2257.92 rows=11 width=0) (actual time=1.105..16.637 rows=203 loops=1)
                    Buffers: shared hit=12167
                    ->  Subquery Scan on "*SELECT* 1"  (cost=440.48..2228.50 rows=9 width=0) (actual time=1.105..16.546 rows=203 loops=1)
                          Buffers: shared hit=12161
                          ->  Limit  (cost=440.48..2228.41 rows=9 width=4) (actual time=1.104..16.516 rows=203 loops=1)
                                Buffers: shared hit=12161
                                ->  Result  (cost=440.48..2228.41 rows=9 width=4) (actual time=1.104..16.494 rows=203 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=12161
                                      ->  Hash Semi Join  (cost=440.48..2228.41 rows=9 width=0) (actual time=1.099..16.462 rows=203 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=12161
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1785.70 rows=976 width=32) (actual time=0.018..12.713 rows=20137 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 20137
                                                  Buffers: shared hit=12091
                                            ->  Hash  (cost=393.58..393.58 rows=3717 width=32) (actual time=1.066..1.066 rows=3955 loops=1)
                                                  Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                  Buffers: shared hit=70
                                                  ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..393.58 rows=3717 width=32) (actual time=0.011..0.572 rows=3955 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                        Heap Fetches: 2
                                                        Buffers: shared hit=70
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..14.68 rows=1 width=0) (actual time=0.052..0.054 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..14.67 rows=1 width=4) (actual time=0.051..0.053 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=4) (actual time=0.050..0.051 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=0) (actual time=0.018..0.019 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=32) (actual time=0.017..0.017 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..14.69 rows=1 width=0) (actual time=0.007..0.007 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..14.68 rows=1 width=4) (actual time=0.006..0.007 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.68 rows=1 width=4) (actual time=0.005..0.006 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.68 rows=1 width=0) (actual time=0.004..0.004 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.21 rows=1 width=32) (actual time=0.003..0.003 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 0.943 ms
Execution Time: 16.810 ms
```

### admin_p3

value estimate (field $6, value 3): planner 192014 rows, actual 192270

#### admin_p3 page: walked, 1.5 ms (planning 0.69 ms)

outer relation `records/records_list_updated`; rfv_num node: estimate 1 rows/loop, actual 0.00 rows/loop x 106 loops

```
Limit  (cost=5.19..84.22 rows=51 width=410) (actual time=0.132..0.593 rows=51 loops=1)
  Buffers: shared hit=333
  ->  Result  (cost=5.19..297496.08 rows=191989 width=410) (actual time=0.131..0.586 rows=51 loops=1)
        One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
        Buffers: shared hit=333
        ->  Nested Loop Left Join  (cost=5.19..296056.16 rows=191989 width=383) (actual time=0.121..0.554 rows=51 loops=1)
              Join Filter: (g.id = r.assignment_group_id)
              Rows Removed by Join Filter: 203
              Buffers: shared hit=333
              ->  Nested Loop  (cost=0.99..287406.40 rows=191989 width=375) (actual time=0.109..0.500 rows=51 loops=1)
                    Buffers: shared hit=331
                    ->  Nested Loop Semi Join  (cost=0.84..284998.37 rows=191989 width=343) (actual time=0.101..0.471 rows=51 loops=1)
                          Buffers: shared hit=329
                          ->  Index Scan using records_list_updated on records r  (cost=0.42..76029.14 rows=400003 width=343) (actual time=0.019..0.065 rows=106 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                Buffers: shared hit=10
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..0.52 rows=1 width=32) (actual time=0.004..0.004 rows=0 loops=106)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                Heap Fetches: 0
                                Buffers: shared hit=319
                    ->  Materialize  (cost=0.15..8.17 rows=1 width=64) (actual time=0.000..0.000 rows=1 loops=51)
                          Buffers: shared hit=2
                          ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.005..0.005 rows=1 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                Buffers: shared hit=2
              ->  Materialize  (cost=4.19..11.31 rows=3 width=40) (actual time=0.000..0.000 rows=4 loops=51)
                    Buffers: shared hit=2
                    ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.007..0.009 rows=4 loops=1)
                          One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                          Buffers: shared hit=2
                          ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.005..0.006 rows=4 loops=1)
                                Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Heap Blocks: exact=1
                                Buffers: shared hit=2
                                ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.003..0.003 rows=4 loops=1)
                                      Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.639 ms
Execution Time: 0.653 ms
```

#### admin_p3 count: walked, 7.0 ms (planning 0.30 ms)

outer relation `records/records_pkey`; rfv_num node: estimate 192014 rows/loop, actual 1001.00 rows/loop x 1 loops

```
Aggregate  (cost=723.09..723.10 rows=1 width=8) (actual time=3.026..3.028 rows=1 loops=1)
  Buffers: shared hit=2116
  ->  Limit  (cost=298.08..710.58 rows=1001 width=4) (actual time=0.037..2.943 rows=1001 loops=1)
        Buffers: shared hit=2116
        ->  Result  (cost=298.08..79413.13 rows=191989 width=4) (actual time=0.037..2.867 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=2116
              ->  Merge Semi Join  (cost=298.08..79413.13 rows=191989 width=0) (actual time=0.031..2.757 rows=1001 loops=1)
                    Merge Cond: (r.id = v.record_id)
                    Buffers: shared hit=2116
                    ->  Index Scan using records_pkey on records r  (cost=0.42..58446.22 rows=400003 width=32) (actual time=0.015..2.189 rows=2076 loops=1)
                          Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                          Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                          Buffers: shared hit=2094
                    ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..17657.65 rows=192014 width=32) (actual time=0.014..0.158 rows=1001 loops=1)
                          Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision))
                          Heap Fetches: 21
                          Buffers: shared hit=22
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.332 ms
Execution Time: 3.067 ms
```

### alice_p3

value estimate (field $7, value 3): planner 192014 rows, actual 192270

#### alice_p3 page: walked, 1.4 ms (planning 1.47 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 1 rows/loop, actual 0.00 rows/loop x 115 loops

```
Nested Loop Left Join  (cost=2.91..673.43 rows=1 width=418) (actual time=0.110..1.109 rows=51 loops=1)
  Buffers: shared hit=624
  ->  Nested Loop  (cost=2.75..665.23 rows=1 width=383) (actual time=0.099..0.985 rows=51 loops=1)
        Buffers: shared hit=522
        ->  Subquery Scan on x  (cost=2.60..651.71 rows=1 width=351) (actual time=0.090..0.874 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=420
              ->  Limit  (cost=2.60..650.56 rows=51 width=351) (actual time=0.089..0.829 rows=51 loops=1)
                    Buffers: shared hit=420
                    ->  Merge Append  (cost=2.60..675.97 rows=53 width=351) (actual time=0.088..0.821 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=420
                          ->  Limit  (cost=0.86..645.92 rows=51 width=351) (actual time=0.073..0.793 rows=51 loops=1)
                                Buffers: shared hit=414
                                ->  Result  (cost=0.86..5920.23 rows=468 width=351) (actual time=0.073..0.787 rows=51 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=414
                                      ->  Nested Loop Semi Join  (cost=0.86..5920.23 rows=468 width=343) (actual time=0.069..0.768 rows=51 loops=1)
                                            Buffers: shared hit=414
                                            ->  Index Scan using records_list_group on records r  (cost=0.42..1785.70 rows=976 width=343) (actual time=0.024..0.159 rows=115 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=68
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..4.23 rows=1 width=32) (actual time=0.005..0.005 rows=0 loops=115)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=346
                          ->  Limit  (cost=0.86..14.67 rows=1 width=351) (actual time=0.009..0.011 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=351) (actual time=0.009..0.010 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=343) (actual time=0.008..0.009 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=343) (actual time=0.007..0.008 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..14.68 rows=1 width=351) (actual time=0.004..0.005 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.68 rows=1 width=351) (actual time=0.004..0.005 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.68 rows=1 width=343) (actual time=0.003..0.004 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.21 rows=1 width=343) (actual time=0.002..0.003 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.16..8.18 rows=1 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.entity_definition_id))
              Buffers: shared hit=102
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.940 ms
Execution Time: 1.243 ms
```

#### alice_p3 count: walked, 15.6 ms (planning 1.00 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 1 rows/loop, actual 0.00 rows/loop x 2020 loops

```
Aggregate  (cost=5967.20..5967.21 rows=1 width=8) (actual time=9.935..9.941 rows=1 loops=1)
  Buffers: shared hit=7258
  ->  Limit  (cost=0.86..5961.33 rows=470 width=4) (actual time=0.073..9.818 rows=1001 loops=1)
        Buffers: shared hit=7258
        ->  Result  (cost=0.86..5961.33 rows=470 width=4) (actual time=0.072..9.701 rows=1001 loops=1)
              Buffers: shared hit=7258
              ->  Append  (cost=0.86..5956.63 rows=470 width=0) (actual time=0.072..9.543 rows=1001 loops=1)
                    Buffers: shared hit=7258
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.86..5924.91 rows=468 width=0) (actual time=0.071..9.412 rows=1001 loops=1)
                          Buffers: shared hit=7258
                          ->  Limit  (cost=0.86..5920.23 rows=468 width=4) (actual time=0.070..9.218 rows=1001 loops=1)
                                Buffers: shared hit=7258
                                ->  Result  (cost=0.86..5920.23 rows=468 width=4) (actual time=0.070..9.102 rows=1001 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=7258
                                      ->  Nested Loop Semi Join  (cost=0.86..5920.23 rows=468 width=0) (actual time=0.062..8.961 rows=1001 loops=1)
                                            Buffers: shared hit=7258
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1785.70 rows=976 width=32) (actual time=0.022..1.730 rows=2020 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 2020
                                                  Buffers: shared hit=1196
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..4.23 rows=1 width=32) (actual time=0.003..0.003 rows=0 loops=2020)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 1
                                                  Buffers: shared hit=6062
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..14.68 rows=1 width=0) (never executed)
                          ->  Limit  (cost=0.86..14.67 rows=1 width=4) (never executed)
                                ->  Result  (cost=0.86..14.67 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..14.69 rows=1 width=0) (never executed)
                          ->  Limit  (cost=0.86..14.68 rows=1 width=4) (never executed)
                                ->  Result  (cost=0.86..14.68 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..14.68 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.21 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 1.165 ms
Execution Time: 10.023 ms
```

### admin_p1@F1

value estimate (field $6, value 101): planner 4283 rows, actual 4000

#### admin_p1@F1 page: hash, 56.5 ms (planning 2.58 ms)

outer relation `entity_definitions/entity_definitions_pkey`; rfv_num node: estimate 4283 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Limit  (cost=766.88..767.01 rows=51 width=410) (actual time=44.408..44.440 rows=51 loops=1)
  Buffers: shared hit=19957
  ->  Sort  (cost=766.88..777.59 rows=4282 width=410) (actual time=44.404..44.428 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 68kB
        Buffers: shared hit=19957
        ->  Result  (cost=480.89..624.03 rows=4282 width=410) (actual time=6.133..41.361 rows=4000 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=19957
              ->  Hash Left Join  (cost=480.89..591.91 rows=4282 width=383) (actual time=6.097..38.379 rows=4000 loops=1)
                    Hash Cond: (r.assignment_group_id = g.id)
                    Buffers: shared hit=19957
                    ->  Nested Loop  (cost=469.55..569.32 rows=4282 width=375) (actual time=6.022..36.788 rows=4000 loops=1)
                          Buffers: shared hit=19955
                          ->  Nested Loop  (cost=469.13..562.81 rows=1 width=96) (actual time=5.977..8.519 rows=4000 loops=1)
                                Buffers: shared hit=3955
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.039..0.043 rows=1 loops=1)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=2
                                ->  HashAggregate  (cost=468.98..511.81 rows=4283 width=32) (actual time=5.934..7.704 rows=4000 loops=1)
                                      Group Key: v.tenant_id, v.record_id
                                      Batches: 1  Memory Usage: 721kB
                                      Buffers: shared hit=3953
                                      ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..447.57 rows=4283 width=32) (actual time=0.034..3.676 rows=4000 loops=1)
                                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                                            Heap Fetches: 4000
                                            Buffers: shared hit=3953
                          ->  Index Scan using records_pkey on records r  (cost=0.42..6.38 rows=1 width=343) (actual time=0.006..0.006 rows=1 loops=4000)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v.record_id))
                                Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                                Buffers: shared hit=16000
                    ->  Hash  (cost=11.29..11.29 rows=3 width=40) (actual time=0.051..0.055 rows=4 loops=1)
                          Buckets: 1024  Batches: 1  Memory Usage: 9kB
                          Buffers: shared hit=2
                          ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.042..0.046 rows=4 loops=1)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=2
                                ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.021..0.024 rows=4 loops=1)
                                      Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Heap Blocks: exact=1
                                      Buffers: shared hit=2
                                      ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.013..0.014 rows=4 loops=1)
                                            Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 1.839 ms
Execution Time: 44.819 ms
```

#### admin_p1@F1 count: hash, 143.6 ms (planning 0.70 ms)

outer relation `records/`; rfv_num node: estimate 4283 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Aggregate  (cost=5967.35..5967.36 rows=1 width=8) (actual time=4.199..4.203 rows=1 loops=1)
  Buffers: shared hit=3993
  ->  Limit  (cost=501.12..5954.83 rows=1001 width=4) (actual time=3.280..4.109 rows=1001 loops=1)
        Buffers: shared hit=3993
        ->  Result  (cost=501.12..23830.60 rows=4282 width=4) (actual time=3.278..3.995 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=3993
              ->  Hash Semi Join  (cost=501.12..23830.60 rows=4282 width=0) (actual time=3.270..3.830 rows=1001 loops=1)
                    Hash Cond: (r.id = v.record_id)
                    Buffers: shared hit=3993
                    ->  Seq Scan on records r  (cost=0.00..22231.84 rows=400003 width=32) (actual time=0.010..0.284 rows=1001 loops=1)
                          Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                          Buffers: shared hit=41
                    ->  Hash  (cost=447.57..447.57 rows=4283 width=32) (actual time=3.250..3.251 rows=4000 loops=1)
                          Buckets: 8192  Batches: 1  Memory Usage: 314kB
                          Buffers: shared hit=3952
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..447.57 rows=4283 width=32) (actual time=0.027..2.358 rows=4000 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                                Heap Fetches: 4000
                                Buffers: shared hit=3952
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.513 ms
Execution Time: 4.250 ms
```

### alice_p1@F1

value estimate (field $7, value 101): planner 4283 rows, actual 4000

#### alice_p1@F1 page: walked, 42.7 ms (planning 2.42 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 4283 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Nested Loop Left Join  (cost=2295.72..2337.23 rows=1 width=418) (actual time=23.913..24.172 rows=51 loops=1)
  Buffers: shared hit=16253
  ->  Nested Loop  (cost=2295.56..2329.03 rows=1 width=383) (actual time=23.897..24.063 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=16151
        ->  Subquery Scan on x  (cost=2291.39..2319.47 rows=1 width=351) (actual time=23.876..23.931 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=16049
              ->  Limit  (cost=2291.39..2319.20 rows=12 width=351) (actual time=23.874..23.897 rows=51 loops=1)
                    Buffers: shared hit=16049
                    ->  Merge Append  (cost=2291.39..2319.20 rows=12 width=351) (actual time=23.873..23.891 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=16049
                          ->  Limit  (cost=2289.65..2289.68 rows=10 width=351) (actual time=23.828..23.838 rows=51 loops=1)
                                Buffers: shared hit=16043
                                ->  Sort  (cost=2289.65..2289.68 rows=10 width=351) (actual time=23.828..23.833 rows=51 loops=1)
                                      Sort Key: r.updated_at DESC, r.id DESC
                                      Sort Method: top-N heapsort  Memory: 50kB
                                      Buffers: shared hit=16043
                                      ->  Result  (cost=501.54..2289.49 rows=10 width=351) (actual time=23.383..23.700 rows=214 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=16043
                                            ->  Hash Semi Join  (cost=501.54..2289.49 rows=10 width=343) (actual time=23.379..23.647 rows=214 loops=1)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=16043
                                                  ->  Index Scan using records_list_group on records r  (cost=0.42..1785.70 rows=976 width=343) (actual time=0.018..18.135 rows=20137 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                        Buffers: shared hit=12090
                                                  ->  Hash  (cost=447.57..447.57 rows=4283 width=32) (actual time=2.418..2.419 rows=4000 loops=1)
                                                        Buckets: 8192  Batches: 1  Memory Usage: 314kB
                                                        Buffers: shared hit=3953
                                                        ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..447.57 rows=4283 width=32) (actual time=0.015..1.765 rows=4000 loops=1)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                                                              Heap Fetches: 4000
                                                              Buffers: shared hit=3953
                          ->  Limit  (cost=0.86..14.67 rows=1 width=351) (actual time=0.031..0.032 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=351) (actual time=0.030..0.031 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=343) (actual time=0.022..0.022 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=343) (actual time=0.021..0.021 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..14.68 rows=1 width=351) (actual time=0.011..0.011 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.68 rows=1 width=351) (actual time=0.010..0.011 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.68 rows=1 width=343) (actual time=0.007..0.007 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.21 rows=1 width=343) (actual time=0.006..0.006 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Bitmap Heap Scan on entity_definitions d  (cost=4.17..9.53 rows=2 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Recheck Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Heap Blocks: exact=51
              Buffers: shared hit=102
              ->  Bitmap Index Scan on entity_definitions_number_prefix_key  (cost=0.00..4.17 rows=2 width=0) (actual time=0.001..0.001 rows=3 loops=51)
                    Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
                    Buffers: shared hit=51
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.593 ms
Execution Time: 24.321 ms
```

#### alice_p1@F1 count: hash, 17.8 ms (planning 1.05 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 4283 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Aggregate  (cost=2319.28..2319.29 rows=1 width=8) (actual time=16.997..17.004 rows=1 loops=1)
  Buffers: shared hit=16049
  ->  Limit  (cost=501.54..2319.13 rows=12 width=4) (actual time=16.643..16.979 rows=214 loops=1)
        Buffers: shared hit=16049
        ->  Result  (cost=501.54..2319.13 rows=12 width=4) (actual time=16.642..16.957 rows=214 loops=1)
              Buffers: shared hit=16049
              ->  Append  (cost=501.54..2319.01 rows=12 width=0) (actual time=16.641..16.928 rows=214 loops=1)
                    Buffers: shared hit=16049
                    ->  Subquery Scan on "*SELECT* 1"  (cost=501.54..2289.59 rows=10 width=0) (actual time=16.640..16.871 rows=214 loops=1)
                          Buffers: shared hit=16043
                          ->  Limit  (cost=501.54..2289.49 rows=10 width=4) (actual time=16.639..16.849 rows=214 loops=1)
                                Buffers: shared hit=16043
                                ->  Result  (cost=501.54..2289.49 rows=10 width=4) (actual time=16.638..16.831 rows=214 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=16043
                                      ->  Hash Semi Join  (cost=501.54..2289.49 rows=10 width=0) (actual time=16.632..16.801 rows=214 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=16043
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1785.70 rows=976 width=32) (actual time=0.018..12.170 rows=20137 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 20137
                                                  Buffers: shared hit=12091
                                            ->  Hash  (cost=447.57..447.57 rows=4283 width=32) (actual time=2.302..2.303 rows=4000 loops=1)
                                                  Buckets: 8192  Batches: 1  Memory Usage: 314kB
                                                  Buffers: shared hit=3952
                                                  ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..447.57 rows=4283 width=32) (actual time=0.016..1.704 rows=4000 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                                                        Heap Fetches: 4000
                                                        Buffers: shared hit=3952
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..14.68 rows=1 width=0) (actual time=0.025..0.026 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..14.67 rows=1 width=4) (actual time=0.024..0.025 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=4) (actual time=0.023..0.024 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=0) (actual time=0.014..0.015 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=32) (actual time=0.014..0.014 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..14.69 rows=1 width=0) (actual time=0.007..0.008 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..14.68 rows=1 width=4) (actual time=0.006..0.007 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.68 rows=1 width=4) (actual time=0.006..0.006 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.68 rows=1 width=0) (actual time=0.004..0.004 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.21 rows=1 width=32) (actual time=0.004..0.004 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 0.986 ms
Execution Time: 17.075 ms
```

| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1 | today | 1472 | 49.1 / 66.7 | 54.9 / 74.5 | 105.7 / 138.2 | 0 (0.0%) | |
| alice_p1 | today | 2147 | 40.1 / 52.7 | 31.0 / 40.8 | 73.0 / 95.0 | 0 (0.0%) | |
| admin_p3 | today | 13408 | 4.1 / 5.7 | 5.6 / 7.7 | 11.5 / 15.9 | 0 (0.0%) | |
| alice_p3 | today | 5685 | 7.4 / 9.9 | 18.2 / 25.3 | 27.5 / 37.3 | 0 (0.0%) | |
| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1@F1 | today | 1126 | 50.7 / 76.6 | 100.2 / 171.0 | 167.5 / 241.4 | 312 (27.7%) | |
| alice_p1@F1 | today | 2138 | 39.3 / 59.9 | 30.7 / 47.4 | 70.8 / 110.2 | 0 (0.0%) | |
### admin_p1 (P1-P3)

value estimate (field $6, value 1): planner 3717 rows, actual 3955

#### admin_p1 probe: driven, 1.7 ms (planning 0.12 ms)

outer relation `rfv_num/rfv_num_value`; rfv_num node: estimate 3717 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=440.04..440.05 rows=1 width=8) (actual time=1.569..1.570 rows=1 loops=1)
  Buffers: shared hit=70
  ->  Limit  (cost=0.42..393.58 rows=3717 width=4) (actual time=0.023..1.319 rows=3955 loops=1)
        Buffers: shared hit=70
        ->  Result  (cost=0.42..393.58 rows=3717 width=4) (actual time=0.022..1.002 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=70
              ->  Index Only Scan using rfv_num_value on rfv_num  (cost=0.42..393.58 rows=3717 width=0) (actual time=0.018..0.555 rows=3955 loops=1)
                    Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                    Heap Fetches: 2
                    Buffers: shared hit=70
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning Time: 0.098 ms
Execution Time: 1.590 ms
```

probe 3955 < k = 8001: driven page and count (P2, P3)

#### admin_p1 page: other, 68.9 ms (planning 2.42 ms)

outer relation ``; rfv_num node: estimate 3717 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Limit  (cost=31368.90..31368.91 rows=1 width=337) (actual time=71.919..71.936 rows=51 loops=1)
  Buffers: shared hit=35149 read=925
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..31251.13 rows=3717 width=439) (actual time=0.095..36.765 rows=3955 loops=1)
          Buffers: shared hit=14965 read=925
          ->  Limit  (cost=0.42..393.58 rows=3717 width=16) (actual time=0.018..1.761 rows=3955 loops=1)
                Buffers: shared hit=70
                ->  Result  (cost=0.42..393.58 rows=3717 width=16) (actual time=0.018..1.345 rows=3955 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=70
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..393.58 rows=3717 width=16) (actual time=0.016..0.804 rows=3955 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                            Heap Fetches: 2
                            Buffers: shared hit=70
          ->  Memoize  (cost=0.43..8.45 rows=1 width=439) (actual time=0.008..0.008 rows=1 loops=3955)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 3955  Evictions: 0  Overflows: 0  Memory Usage: 1562kB
                Buffers: shared hit=14895 read=925
                ->  Limit  (cost=0.42..8.44 rows=1 width=439) (actual time=0.006..0.006 rows=1 loops=3955)
                      Buffers: shared hit=14895 read=925
                      ->  Result  (cost=0.42..8.44 rows=1 width=439) (actual time=0.006..0.006 rows=1 loops=3955)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=14895 read=925
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=439) (actual time=0.005..0.005 rows=1 loops=3955)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=14895 read=925
  ->  Sort  (cost=117.77..117.78 rows=1 width=337) (actual time=71.918..71.929 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 67kB
        Buffers: shared hit=35149 read=925
        ->  Result  (cost=0.73..117.76 rows=1 width=337) (actual time=0.130..69.385 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=35149 read=925
              ->  Nested Loop Semi Join  (cost=0.73..117.75 rows=1 width=310) (actual time=0.121..66.937 rows=3955 loops=1)
                    Buffers: shared hit=35149 read=925
                    ->  Nested Loop Left Join  (cost=0.30..109.28 rows=1 width=310) (actual time=0.114..55.559 rows=3955 loops=1)
                          Buffers: shared hit=23281 read=925
                          ->  Nested Loop  (cost=0.15..101.10 rows=1 width=302) (actual time=0.110..49.194 rows=3955 loops=1)
                                Buffers: shared hit=22875 read=925
                                ->  CTE Scan on s1294_drv r  (cost=0.00..92.93 rows=1 width=270) (actual time=0.098..42.071 rows=3955 loops=1)
                                      Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=14965 read=925
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.001..0.001 rows=1 loops=3955)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=7910
                          ->  Result  (cost=0.15..8.17 rows=1 width=40) (actual time=0.001..0.001 rows=0 loops=3955)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=406
                                ->  Index Scan using groups_live_key on groups g  (cost=0.15..8.17 rows=1 width=40) (actual time=0.000..0.000 rows=0 loops=3955)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = r.assignment_group_id))
                                      Buffers: shared hit=406
                    ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.002..0.002 rows=1 loops=3955)
                          Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r.id))
                          Heap Fetches: 2
                          Buffers: shared hit=11868
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.679 ms
Execution Time: 72.591 ms
```

#### admin_p1 count: other, 10.9 ms (planning 0.41 ms)

outer relation ``; rfv_num node: estimate 3717 rows/loop, actual 1001.00 rows/loop x 1 loops

```
Aggregate  (cost=31352.54..31352.55 rows=1 width=8) (actual time=9.366..9.369 rows=1 loops=1)
  Buffers: shared hit=7030
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..31251.13 rows=3717 width=439) (actual time=0.035..6.017 rows=1001 loops=1)
          Buffers: shared hit=4025
          ->  Limit  (cost=0.42..393.58 rows=3717 width=16) (actual time=0.017..0.361 rows=1001 loops=1)
                Buffers: shared hit=21
                ->  Result  (cost=0.42..393.58 rows=3717 width=16) (actual time=0.017..0.274 rows=1001 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=21
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..393.58 rows=3717 width=16) (actual time=0.016..0.155 rows=1001 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                            Heap Fetches: 1
                            Buffers: shared hit=21
          ->  Memoize  (cost=0.43..8.45 rows=1 width=439) (actual time=0.005..0.005 rows=1 loops=1001)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 1001  Evictions: 0  Overflows: 0  Memory Usage: 396kB
                Buffers: shared hit=4004
                ->  Limit  (cost=0.42..8.44 rows=1 width=439) (actual time=0.004..0.004 rows=1 loops=1001)
                      Buffers: shared hit=4004
                      ->  Result  (cost=0.42..8.44 rows=1 width=439) (actual time=0.004..0.004 rows=1 loops=1001)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=4004
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=439) (actual time=0.003..0.003 rows=1 loops=1001)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=4004
  ->  Limit  (cost=0.43..101.40 rows=1 width=4) (actual time=0.047..9.236 rows=1001 loops=1)
        Buffers: shared hit=7030
        ->  Result  (cost=0.43..101.40 rows=1 width=4) (actual time=0.046..9.103 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=7030
              ->  Nested Loop Semi Join  (cost=0.43..101.40 rows=1 width=0) (actual time=0.042..8.942 rows=1001 loops=1)
                    Buffers: shared hit=7030
                    ->  CTE Scan on s1294_drv r  (cost=0.00..92.93 rows=1 width=32) (actual time=0.037..6.924 rows=1001 loops=1)
                          Filter: ((entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                          Buffers: shared hit=4025
                    ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.002..0.002 rows=1 loops=1001)
                          Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r.id))
                          Heap Fetches: 1
                          Buffers: shared hit=3005
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.392 ms
Execution Time: 9.455 ms
```

### alice_p1 (P1-P3)

value estimate (field $7, value 1): planner 3717 rows, actual 3955

#### alice_p1 probe: driven, 1.4 ms (planning 0.09 ms)

outer relation `rfv_num/rfv_num_value`; rfv_num node: estimate 3717 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=440.04..440.05 rows=1 width=8) (actual time=1.430..1.431 rows=1 loops=1)
  Buffers: shared hit=70
  ->  Limit  (cost=0.42..393.58 rows=3717 width=4) (actual time=0.017..1.184 rows=3955 loops=1)
        Buffers: shared hit=70
        ->  Result  (cost=0.42..393.58 rows=3717 width=4) (actual time=0.017..0.890 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=70
              ->  Index Only Scan using rfv_num_value on rfv_num  (cost=0.42..393.58 rows=3717 width=0) (actual time=0.013..0.475 rows=3955 loops=1)
                    Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                    Heap Fetches: 2
                    Buffers: shared hit=70
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning Time: 0.083 ms
Execution Time: 1.447 ms
```

probe 3955 < k = 8001: driven page and count (P2, P3)

#### alice_p1 page: other, 31.4 ms (planning 1.12 ms)

outer relation ``; rfv_num node: estimate 3717 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Nested Loop Left Join  (cost=31620.14..31633.64 rows=1 width=345) (actual time=33.623..33.861 rows=51 loops=1)
  Buffers: shared hit=16704
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..31251.13 rows=3717 width=439) (actual time=0.047..27.137 rows=3955 loops=1)
          Buffers: shared hit=15890
          ->  Limit  (cost=0.42..393.58 rows=3717 width=16) (actual time=0.026..1.580 rows=3955 loops=1)
                Buffers: shared hit=70
                ->  Result  (cost=0.42..393.58 rows=3717 width=16) (actual time=0.025..1.196 rows=3955 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=70
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..393.58 rows=3717 width=16) (actual time=0.024..0.666 rows=3955 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                            Heap Fetches: 2
                            Buffers: shared hit=70
          ->  Memoize  (cost=0.43..8.45 rows=1 width=439) (actual time=0.006..0.006 rows=1 loops=3955)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 3955  Evictions: 0  Overflows: 0  Memory Usage: 1562kB
                Buffers: shared hit=15820
                ->  Limit  (cost=0.42..8.44 rows=1 width=439) (actual time=0.004..0.004 rows=1 loops=3955)
                      Buffers: shared hit=15820
                      ->  Result  (cost=0.42..8.44 rows=1 width=439) (actual time=0.004..0.004 rows=1 loops=3955)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=15820
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=439) (actual time=0.003..0.003 rows=1 loops=3955)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=15820
  ->  Nested Loop  (cost=368.84..374.30 rows=1 width=310) (actual time=33.605..33.751 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=16602
        ->  Subquery Scan on x  (cost=364.67..364.75 rows=1 width=278) (actual time=33.578..33.623 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=16500
              ->  Limit  (cost=364.67..364.68 rows=3 width=278) (actual time=33.574..33.591 rows=51 loops=1)
                    Buffers: shared hit=16500
                    ->  Sort  (cost=364.67..364.68 rows=3 width=278) (actual time=33.573..33.585 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Sort Method: quicksort  Memory: 50kB
                          Buffers: shared hit=16500
                          ->  Append  (cost=110.70..364.65 rows=3 width=278) (actual time=32.209..33.565 rows=51 loops=1)
                                Buffers: shared hit=16500
                                ->  Limit  (cost=110.70..110.70 rows=1 width=278) (actual time=32.208..32.223 rows=51 loops=1)
                                      Buffers: shared hit=16500
                                      ->  Sort  (cost=110.70..110.70 rows=1 width=278) (actual time=32.207..32.218 rows=51 loops=1)
                                            Sort Key: r.updated_at DESC, r.id DESC
                                            Sort Method: top-N heapsort  Memory: 71kB
                                            Buffers: shared hit=16500
                                            ->  Result  (cost=0.43..110.69 rows=1 width=278) (actual time=0.114..32.046 rows=203 loops=1)
                                                  One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                                  Buffers: shared hit=16500
                                                  ->  Nested Loop Semi Join  (cost=0.43..110.69 rows=1 width=270) (actual time=0.111..31.980 rows=203 loops=1)
                                                        Buffers: shared hit=16500
                                                        ->  CTE Scan on s1294_drv r  (cost=0.00..102.22 rows=1 width=270) (actual time=0.100..31.375 rows=203 loops=1)
                                                              Filter: ((assignment_group_id IS NOT NULL) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                              Rows Removed by Filter: 3752
                                                              Buffers: shared hit=15890
                                                        ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.002..0.002 rows=1 loops=203)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r.id))
                                                              Heap Fetches: 0
                                                              Buffers: shared hit=610
                                ->  Limit  (cost=119.99..120.00 rows=1 width=278) (actual time=0.675..0.676 rows=0 loops=1)
                                      ->  Sort  (cost=119.99..120.00 rows=1 width=278) (actual time=0.673..0.675 rows=0 loops=1)
                                            Sort Key: r_1.updated_at DESC, r_1.id DESC
                                            Sort Method: quicksort  Memory: 25kB
                                            ->  Result  (cost=0.43..119.98 rows=1 width=278) (actual time=0.663..0.665 rows=0 loops=1)
                                                  One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                                  ->  Nested Loop Semi Join  (cost=0.43..119.98 rows=1 width=270) (actual time=0.661..0.662 rows=0 loops=1)
                                                        ->  CTE Scan on s1294_drv r_1  (cost=0.00..111.51 rows=1 width=270) (actual time=0.660..0.660 rows=0 loops=1)
                                                              Filter: ((requester_id IS NOT NULL) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                              Rows Removed by Filter: 3955
                                                        ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                              Heap Fetches: 0
                                ->  Limit  (cost=133.93..133.93 rows=1 width=278) (actual time=0.655..0.657 rows=0 loops=1)
                                      ->  Sort  (cost=133.93..133.93 rows=1 width=278) (actual time=0.655..0.656 rows=0 loops=1)
                                            Sort Key: r_2.updated_at DESC, r_2.id DESC
                                            Sort Method: quicksort  Memory: 25kB
                                            ->  Result  (cost=0.43..133.92 rows=1 width=278) (actual time=0.651..0.652 rows=0 loops=1)
                                                  One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                                  ->  Nested Loop Semi Join  (cost=0.43..133.92 rows=1 width=270) (actual time=0.648..0.649 rows=0 loops=1)
                                                        ->  CTE Scan on s1294_drv r_2  (cost=0.00..125.45 rows=1 width=270) (actual time=0.647..0.647 rows=0 loops=1)
                                                              Filter: ((requester_id IS NOT NULL) AND (state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                              Rows Removed by Filter: 3955
                                                        ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                              Heap Fetches: 0
        ->  Bitmap Heap Scan on entity_definitions d  (cost=4.17..9.53 rows=2 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Recheck Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Heap Blocks: exact=51
              Buffers: shared hit=102
              ->  Bitmap Index Scan on entity_definitions_number_prefix_key  (cost=0.00..4.17 rows=2 width=0) (actual time=0.001..0.001 rows=3 loops=51)
                    Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
                    Buffers: shared hit=51
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.992 ms
Execution Time: 34.118 ms
```

#### alice_p1 count: other, 30.8 ms (planning 0.58 ms)

outer relation ``; rfv_num node: estimate 3717 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=31615.83..31615.84 rows=1 width=8) (actual time=29.834..29.841 rows=1 loops=1)
  Buffers: shared hit=16500
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..31251.13 rows=3717 width=439) (actual time=0.036..24.117 rows=3955 loops=1)
          Buffers: shared hit=15890
          ->  Limit  (cost=0.42..393.58 rows=3717 width=16) (actual time=0.018..1.379 rows=3955 loops=1)
                Buffers: shared hit=70
                ->  Result  (cost=0.42..393.58 rows=3717 width=16) (actual time=0.018..1.058 rows=3955 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=70
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..393.58 rows=3717 width=16) (actual time=0.017..0.604 rows=3955 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                            Heap Fetches: 2
                            Buffers: shared hit=70
          ->  Memoize  (cost=0.43..8.45 rows=1 width=439) (actual time=0.005..0.005 rows=1 loops=3955)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 3955  Evictions: 0  Overflows: 0  Memory Usage: 1562kB
                Buffers: shared hit=15820
                ->  Limit  (cost=0.42..8.44 rows=1 width=439) (actual time=0.004..0.004 rows=1 loops=3955)
                      Buffers: shared hit=15820
                      ->  Result  (cost=0.42..8.44 rows=1 width=439) (actual time=0.004..0.004 rows=1 loops=3955)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=15820
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=439) (actual time=0.003..0.003 rows=1 loops=3955)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=15820
  ->  Limit  (cost=0.43..364.66 rows=3 width=4) (actual time=0.111..29.803 rows=203 loops=1)
        Buffers: shared hit=16500
        ->  Result  (cost=0.43..364.66 rows=3 width=4) (actual time=0.110..29.779 rows=203 loops=1)
              Buffers: shared hit=16500
              ->  Append  (cost=0.43..364.63 rows=3 width=0) (actual time=0.110..29.747 rows=203 loops=1)
                    Buffers: shared hit=16500
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.43..110.70 rows=1 width=0) (actual time=0.109..28.489 rows=203 loops=1)
                          Buffers: shared hit=16500
                          ->  Limit  (cost=0.43..110.69 rows=1 width=4) (actual time=0.109..28.459 rows=203 loops=1)
                                Buffers: shared hit=16500
                                ->  Result  (cost=0.43..110.69 rows=1 width=4) (actual time=0.109..28.434 rows=203 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=16500
                                      ->  Nested Loop Semi Join  (cost=0.43..110.69 rows=1 width=0) (actual time=0.104..28.396 rows=203 loops=1)
                                            Buffers: shared hit=16500
                                            ->  CTE Scan on s1294_drv r  (cost=0.00..102.22 rows=1 width=32) (actual time=0.098..27.944 rows=203 loops=1)
                                                  Filter: ((assignment_group_id IS NOT NULL) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                  Rows Removed by Filter: 3752
                                                  Buffers: shared hit=15890
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.002..0.002 rows=1 loops=203)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=610
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.43..119.99 rows=1 width=0) (actual time=0.614..0.615 rows=0 loops=1)
                          ->  Limit  (cost=0.43..119.98 rows=1 width=4) (actual time=0.613..0.614 rows=0 loops=1)
                                ->  Result  (cost=0.43..119.98 rows=1 width=4) (actual time=0.613..0.613 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.43..119.98 rows=1 width=0) (actual time=0.610..0.611 rows=0 loops=1)
                                            ->  CTE Scan on s1294_drv r_1  (cost=0.00..111.51 rows=1 width=32) (actual time=0.610..0.610 rows=0 loops=1)
                                                  Filter: ((requester_id IS NOT NULL) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                  Rows Removed by Filter: 3955
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.43..133.93 rows=1 width=0) (actual time=0.611..0.612 rows=0 loops=1)
                          ->  Limit  (cost=0.43..133.92 rows=1 width=4) (actual time=0.610..0.611 rows=0 loops=1)
                                ->  Result  (cost=0.43..133.92 rows=1 width=4) (actual time=0.610..0.611 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.43..133.92 rows=1 width=0) (actual time=0.608..0.609 rows=0 loops=1)
                                            ->  CTE Scan on s1294_drv r_2  (cost=0.00..125.45 rows=1 width=32) (actual time=0.608..0.608 rows=0 loops=1)
                                                  Filter: ((requester_id IS NOT NULL) AND (state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                  Rows Removed by Filter: 3955
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.619 ms
Execution Time: 29.992 ms
```

### admin_p3 (P1-P3)

value estimate (field $6, value 3): planner 192014 rows, actual 192270

#### admin_p3 probe: driven, 5.2 ms (planning 0.15 ms)

outer relation `rfv_num/`; rfv_num node: estimate 192014 rows/loop, actual 8001.00 rows/loop x 1 loops

```
Aggregate  (cost=587.97..587.98 rows=1 width=8) (actual time=4.699..4.701 rows=1 loops=1)
  Buffers: shared hit=13 read=174
  ->  Limit  (cost=0.01..487.95 rows=8001 width=4) (actual time=0.013..4.219 rows=8001 loops=1)
        Buffers: shared hit=13 read=174
        ->  Result  (cost=0.01..11709.99 rows=192014 width=4) (actual time=0.012..3.525 rows=8001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=13 read=174
              ->  Seq Scan on rfv_num  (cost=0.01..11709.99 rows=192014 width=0) (actual time=0.007..2.589 rows=8001 loops=1)
                    Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision))
                    Rows Removed by Filter: 8447
                    Buffers: shared hit=13 read=174
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning Time: 0.121 ms
Execution Time: 4.726 ms
```

probe 8001 >= k = 8001: today's page and count

#### admin_p3 page: walked, 1.2 ms (planning 0.83 ms)

outer relation `records/records_list_updated`; rfv_num node: estimate 1 rows/loop, actual 0.00 rows/loop x 106 loops

```
Limit  (cost=5.19..84.22 rows=51 width=410) (actual time=0.122..0.531 rows=51 loops=1)
  Buffers: shared hit=333
  ->  Result  (cost=5.19..297496.08 rows=191989 width=410) (actual time=0.122..0.524 rows=51 loops=1)
        One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
        Buffers: shared hit=333
        ->  Nested Loop Left Join  (cost=5.19..296056.16 rows=191989 width=383) (actual time=0.114..0.494 rows=51 loops=1)
              Join Filter: (g.id = r.assignment_group_id)
              Rows Removed by Join Filter: 203
              Buffers: shared hit=333
              ->  Nested Loop  (cost=0.99..287406.40 rows=191989 width=375) (actual time=0.102..0.436 rows=51 loops=1)
                    Buffers: shared hit=331
                    ->  Nested Loop Semi Join  (cost=0.84..284998.37 rows=191989 width=343) (actual time=0.094..0.406 rows=51 loops=1)
                          Buffers: shared hit=329
                          ->  Index Scan using records_list_updated on records r  (cost=0.42..76029.14 rows=400003 width=343) (actual time=0.017..0.061 rows=106 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                Buffers: shared hit=10
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..0.52 rows=1 width=32) (actual time=0.003..0.003 rows=0 loops=106)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                Heap Fetches: 0
                                Buffers: shared hit=319
                    ->  Materialize  (cost=0.15..8.17 rows=1 width=64) (actual time=0.000..0.000 rows=1 loops=51)
                          Buffers: shared hit=2
                          ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.004..0.005 rows=1 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                Buffers: shared hit=2
              ->  Materialize  (cost=4.19..11.31 rows=3 width=40) (actual time=0.000..0.000 rows=4 loops=51)
                    Buffers: shared hit=2
                    ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.007..0.009 rows=4 loops=1)
                          One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                          Buffers: shared hit=2
                          ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.006..0.006 rows=4 loops=1)
                                Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Heap Blocks: exact=1
                                Buffers: shared hit=2
                                ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.003..0.003 rows=4 loops=1)
                                      Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.678 ms
Execution Time: 0.586 ms
```

#### admin_p3 count: walked, 6.0 ms (planning 0.32 ms)

outer relation `records/records_pkey`; rfv_num node: estimate 192014 rows/loop, actual 1001.00 rows/loop x 1 loops

```
Aggregate  (cost=723.09..723.10 rows=1 width=8) (actual time=2.967..2.968 rows=1 loops=1)
  Buffers: shared hit=2116
  ->  Limit  (cost=298.08..710.58 rows=1001 width=4) (actual time=0.036..2.877 rows=1001 loops=1)
        Buffers: shared hit=2116
        ->  Result  (cost=298.08..79413.13 rows=191989 width=4) (actual time=0.036..2.799 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=2116
              ->  Merge Semi Join  (cost=298.08..79413.13 rows=191989 width=0) (actual time=0.030..2.685 rows=1001 loops=1)
                    Merge Cond: (r.id = v.record_id)
                    Buffers: shared hit=2116
                    ->  Index Scan using records_pkey on records r  (cost=0.42..58446.22 rows=400003 width=32) (actual time=0.015..2.112 rows=2076 loops=1)
                          Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                          Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                          Buffers: shared hit=2094
                    ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..17657.65 rows=192014 width=32) (actual time=0.014..0.166 rows=1001 loops=1)
                          Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision))
                          Heap Fetches: 21
                          Buffers: shared hit=22
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.362 ms
Execution Time: 3.004 ms
```

### alice_p3 (P1-P3)

value estimate (field $7, value 3): planner 192014 rows, actual 192270

#### alice_p3 probe: driven, 4.1 ms (planning 0.10 ms)

outer relation `rfv_num/`; rfv_num node: estimate 192014 rows/loop, actual 8001.00 rows/loop x 1 loops

```
Aggregate  (cost=587.97..587.98 rows=1 width=8) (actual time=4.254..4.255 rows=1 loops=1)
  Buffers: shared hit=12 read=178
  ->  Limit  (cost=0.01..487.95 rows=8001 width=4) (actual time=0.010..3.785 rows=8001 loops=1)
        Buffers: shared hit=12 read=178
        ->  Result  (cost=0.01..11709.99 rows=192014 width=4) (actual time=0.010..3.128 rows=8001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=12 read=178
              ->  Seq Scan on rfv_num  (cost=0.01..11709.99 rows=192014 width=0) (actual time=0.006..2.314 rows=8001 loops=1)
                    Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision))
                    Rows Removed by Filter: 8681
                    Buffers: shared hit=12 read=178
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning Time: 0.083 ms
Execution Time: 4.272 ms
```

probe 8001 >= k = 8001: today's page and count

#### alice_p3 page: walked, 1.2 ms (planning 1.35 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 1 rows/loop, actual 0.00 rows/loop x 115 loops

```
Nested Loop Left Join  (cost=2.91..673.43 rows=1 width=418) (actual time=0.069..0.689 rows=51 loops=1)
  Buffers: shared hit=624
  ->  Nested Loop  (cost=2.75..665.23 rows=1 width=383) (actual time=0.062..0.597 rows=51 loops=1)
        Buffers: shared hit=522
        ->  Subquery Scan on x  (cost=2.60..651.71 rows=1 width=351) (actual time=0.057..0.511 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=420
              ->  Limit  (cost=2.60..650.56 rows=51 width=351) (actual time=0.056..0.482 rows=51 loops=1)
                    Buffers: shared hit=420
                    ->  Merge Append  (cost=2.60..675.97 rows=53 width=351) (actual time=0.056..0.475 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=420
                          ->  Limit  (cost=0.86..645.92 rows=51 width=351) (actual time=0.044..0.456 rows=51 loops=1)
                                Buffers: shared hit=414
                                ->  Result  (cost=0.86..5920.23 rows=468 width=351) (actual time=0.044..0.451 rows=51 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=414
                                      ->  Nested Loop Semi Join  (cost=0.86..5920.23 rows=468 width=343) (actual time=0.041..0.438 rows=51 loops=1)
                                            Buffers: shared hit=414
                                            ->  Index Scan using records_list_group on records r  (cost=0.42..1785.70 rows=976 width=343) (actual time=0.014..0.094 rows=115 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=68
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..4.23 rows=1 width=32) (actual time=0.003..0.003 rows=0 loops=115)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=346
                          ->  Limit  (cost=0.86..14.67 rows=1 width=351) (actual time=0.007..0.008 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=351) (actual time=0.007..0.008 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=343) (actual time=0.006..0.007 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=343) (actual time=0.006..0.006 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..14.68 rows=1 width=351) (actual time=0.004..0.004 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.68 rows=1 width=351) (actual time=0.003..0.004 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.68 rows=1 width=343) (actual time=0.003..0.003 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.21 rows=1 width=343) (actual time=0.003..0.003 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.16..8.18 rows=1 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.entity_definition_id))
              Buffers: shared hit=102
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.247 ms
Execution Time: 0.777 ms
```

#### alice_p3 count: walked, 12.2 ms (planning 0.81 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 1 rows/loop, actual 0.00 rows/loop x 2020 loops

```
Aggregate  (cost=5967.20..5967.21 rows=1 width=8) (actual time=6.568..6.572 rows=1 loops=1)
  Buffers: shared hit=7258
  ->  Limit  (cost=0.86..5961.33 rows=470 width=4) (actual time=0.043..6.448 rows=1001 loops=1)
        Buffers: shared hit=7258
        ->  Result  (cost=0.86..5961.33 rows=470 width=4) (actual time=0.042..6.346 rows=1001 loops=1)
              Buffers: shared hit=7258
              ->  Append  (cost=0.86..5956.63 rows=470 width=0) (actual time=0.042..6.221 rows=1001 loops=1)
                    Buffers: shared hit=7258
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.86..5924.91 rows=468 width=0) (actual time=0.041..6.116 rows=1001 loops=1)
                          Buffers: shared hit=7258
                          ->  Limit  (cost=0.86..5920.23 rows=468 width=4) (actual time=0.041..5.994 rows=1001 loops=1)
                                Buffers: shared hit=7258
                                ->  Result  (cost=0.86..5920.23 rows=468 width=4) (actual time=0.040..5.910 rows=1001 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=7258
                                      ->  Nested Loop Semi Join  (cost=0.86..5920.23 rows=468 width=0) (actual time=0.036..5.800 rows=1001 loops=1)
                                            Buffers: shared hit=7258
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1785.70 rows=976 width=32) (actual time=0.014..1.040 rows=2020 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 2020
                                                  Buffers: shared hit=1196
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..4.23 rows=1 width=32) (actual time=0.002..0.002 rows=0 loops=2020)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 1
                                                  Buffers: shared hit=6062
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..14.68 rows=1 width=0) (never executed)
                          ->  Limit  (cost=0.86..14.67 rows=1 width=4) (never executed)
                                ->  Result  (cost=0.86..14.67 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..14.69 rows=1 width=0) (never executed)
                          ->  Limit  (cost=0.86..14.68 rows=1 width=4) (never executed)
                                ->  Result  (cost=0.86..14.68 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..14.68 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.21 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 0.905 ms
Execution Time: 6.627 ms
```

### admin_p1@F1 (P1-P3)

value estimate (field $6, value 101): planner 4283 rows, actual 4000

#### admin_p1@F1 probe: driven, 2.0 ms (planning 0.10 ms)

outer relation `rfv_num/rfv_num_value`; rfv_num node: estimate 4283 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Aggregate  (cost=501.10..501.11 rows=1 width=8) (actual time=2.127..2.128 rows=1 loops=1)
  Buffers: shared hit=3952
  ->  Limit  (cost=0.42..447.57 rows=4283 width=4) (actual time=0.029..1.916 rows=4000 loops=1)
        Buffers: shared hit=3952
        ->  Result  (cost=0.42..447.57 rows=4283 width=4) (actual time=0.029..1.648 rows=4000 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=3952
              ->  Index Only Scan using rfv_num_value on rfv_num  (cost=0.42..447.57 rows=4283 width=0) (actual time=0.026..1.216 rows=4000 loops=1)
                    Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                    Heap Fetches: 4000
                    Buffers: shared hit=3952
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning Time: 0.081 ms
Execution Time: 2.144 ms
```

probe 4000 < k = 8001: driven page and count (P2, P3)

#### admin_p1@F1 page: other, 53.2 ms (planning 2.00 ms)

outer relation ``; rfv_num node: estimate 4283 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Limit  (cost=36136.78..36136.78 rows=1 width=337) (actual time=45.671..45.684 rows=51 loops=1)
  Buffers: shared hit=44381
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..36004.86 rows=4283 width=439) (actual time=0.031..21.708 rows=4000 loops=1)
          Buffers: shared hit=19952
          ->  Limit  (cost=0.42..447.57 rows=4283 width=16) (actual time=0.017..2.315 rows=4000 loops=1)
                Buffers: shared hit=3952
                ->  Result  (cost=0.42..447.57 rows=4283 width=16) (actual time=0.017..2.020 rows=4000 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=3952
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..447.57 rows=4283 width=16) (actual time=0.016..1.602 rows=4000 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                            Heap Fetches: 4000
                            Buffers: shared hit=3952
          ->  Memoize  (cost=0.43..8.45 rows=1 width=439) (actual time=0.004..0.004 rows=1 loops=4000)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 4000  Evictions: 0  Overflows: 0  Memory Usage: 1582kB
                Buffers: shared hit=16000
                ->  Limit  (cost=0.42..8.44 rows=1 width=439) (actual time=0.003..0.003 rows=1 loops=4000)
                      Buffers: shared hit=16000
                      ->  Result  (cost=0.42..8.44 rows=1 width=439) (actual time=0.003..0.003 rows=1 loops=4000)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=16000
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=439) (actual time=0.002..0.002 rows=1 loops=4000)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=16000
  ->  Sort  (cost=131.92..131.92 rows=1 width=337) (actual time=45.670..45.678 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 66kB
        Buffers: shared hit=44381
        ->  Result  (cost=0.73..131.91 rows=1 width=337) (actual time=0.060..43.998 rows=4000 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=44381
              ->  Nested Loop Semi Join  (cost=0.73..131.90 rows=1 width=310) (actual time=0.052..42.293 rows=4000 loops=1)
                    Buffers: shared hit=44381
                    ->  Nested Loop Left Join  (cost=0.30..123.43 rows=1 width=310) (actual time=0.040..34.296 rows=4000 loops=1)
                          Buffers: shared hit=28380
                          ->  Nested Loop  (cost=0.15..115.25 rows=1 width=302) (actual time=0.038..30.122 rows=4000 loops=1)
                                Buffers: shared hit=27952
                                ->  CTE Scan on s1294_drv r  (cost=0.00..107.08 rows=1 width=270) (actual time=0.033..25.335 rows=4000 loops=1)
                                      Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=19952
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.001..0.001 rows=1 loops=4000)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=8000
                          ->  Result  (cost=0.15..8.17 rows=1 width=40) (actual time=0.001..0.001 rows=0 loops=4000)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=428
                                ->  Index Scan using groups_live_key on groups g  (cost=0.15..8.17 rows=1 width=40) (actual time=0.000..0.000 rows=0 loops=4000)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = r.assignment_group_id))
                                      Buffers: shared hit=428
                    ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.002..0.002 rows=1 loops=4000)
                          Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r.id))
                          Heap Fetches: 4000
                          Buffers: shared hit=16001
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.507 ms
Execution Time: 45.920 ms
```

#### admin_p1@F1 count: other, 11.8 ms (planning 0.35 ms)

outer relation ``; rfv_num node: estimate 4283 rows/loop, actual 1001.00 rows/loop x 1 loops

```
Aggregate  (cost=36120.42..36120.43 rows=1 width=8) (actual time=8.428..8.431 rows=1 loops=1)
  Buffers: shared hit=9005
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..36004.86 rows=4283 width=439) (actual time=0.034..5.423 rows=1001 loops=1)
          Buffers: shared hit=5000
          ->  Limit  (cost=0.42..447.57 rows=4283 width=16) (actual time=0.020..0.662 rows=1001 loops=1)
                Buffers: shared hit=996
                ->  Result  (cost=0.42..447.57 rows=4283 width=16) (actual time=0.020..0.589 rows=1001 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=996
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..447.57 rows=4283 width=16) (actual time=0.018..0.479 rows=1001 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                            Heap Fetches: 1001
                            Buffers: shared hit=996
          ->  Memoize  (cost=0.43..8.45 rows=1 width=439) (actual time=0.004..0.004 rows=1 loops=1001)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 1001  Evictions: 0  Overflows: 0  Memory Usage: 396kB
                Buffers: shared hit=4004
                ->  Limit  (cost=0.42..8.44 rows=1 width=439) (actual time=0.003..0.003 rows=1 loops=1001)
                      Buffers: shared hit=4004
                      ->  Result  (cost=0.42..8.44 rows=1 width=439) (actual time=0.003..0.003 rows=1 loops=1001)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=4004
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=439) (actual time=0.002..0.002 rows=1 loops=1001)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=4004
  ->  Limit  (cost=0.43..115.55 rows=1 width=4) (actual time=0.044..8.319 rows=1001 loops=1)
        Buffers: shared hit=9005
        ->  Result  (cost=0.43..115.55 rows=1 width=4) (actual time=0.044..8.216 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=9005
              ->  Nested Loop Semi Join  (cost=0.43..115.55 rows=1 width=0) (actual time=0.040..8.072 rows=1001 loops=1)
                    Buffers: shared hit=9005
                    ->  CTE Scan on s1294_drv r  (cost=0.00..107.08 rows=1 width=32) (actual time=0.036..6.175 rows=1001 loops=1)
                          Filter: ((entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                          Buffers: shared hit=5000
                    ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.002..0.002 rows=1 loops=1001)
                          Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r.id))
                          Heap Fetches: 1001
                          Buffers: shared hit=4005
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.365 ms
Execution Time: 8.519 ms
```

### alice_p1@F1 (P1-P3)

value estimate (field $7, value 101): planner 4283 rows, actual 4000

#### alice_p1@F1 probe: driven, 2.0 ms (planning 0.08 ms)

outer relation `rfv_num/rfv_num_value`; rfv_num node: estimate 4283 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Aggregate  (cost=501.10..501.11 rows=1 width=8) (actual time=1.991..1.992 rows=1 loops=1)
  Buffers: shared hit=3952
  ->  Limit  (cost=0.42..447.57 rows=4283 width=4) (actual time=0.016..1.756 rows=4000 loops=1)
        Buffers: shared hit=3952
        ->  Result  (cost=0.42..447.57 rows=4283 width=4) (actual time=0.016..1.495 rows=4000 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=3952
              ->  Index Only Scan using rfv_num_value on rfv_num  (cost=0.42..447.57 rows=4283 width=0) (actual time=0.013..1.106 rows=4000 loops=1)
                    Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                    Heap Fetches: 4000
                    Buffers: shared hit=3952
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning Time: 0.071 ms
Execution Time: 2.007 ms
```

probe 4000 < k = 8001: driven page and count (P2, P3)

#### alice_p1@F1 page: other, 27.4 ms (planning 0.96 ms)

outer relation ``; rfv_num node: estimate 4283 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Nested Loop Left Join  (cost=36425.51..36439.01 rows=1 width=345) (actual time=25.783..26.022 rows=51 loops=1)
  Buffers: shared hit=21013
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..36004.86 rows=4283 width=439) (actual time=0.036..20.944 rows=4000 loops=1)
          Buffers: shared hit=19952
          ->  Limit  (cost=0.42..447.57 rows=4283 width=16) (actual time=0.020..2.314 rows=4000 loops=1)
                Buffers: shared hit=3952
                ->  Result  (cost=0.42..447.57 rows=4283 width=16) (actual time=0.020..2.027 rows=4000 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=3952
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..447.57 rows=4283 width=16) (actual time=0.019..1.605 rows=4000 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                            Heap Fetches: 4000
                            Buffers: shared hit=3952
          ->  Memoize  (cost=0.43..8.45 rows=1 width=439) (actual time=0.004..0.004 rows=1 loops=4000)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 4000  Evictions: 0  Overflows: 0  Memory Usage: 1582kB
                Buffers: shared hit=16000
                ->  Limit  (cost=0.42..8.44 rows=1 width=439) (actual time=0.003..0.003 rows=1 loops=4000)
                      Buffers: shared hit=16000
                      ->  Result  (cost=0.42..8.44 rows=1 width=439) (actual time=0.003..0.003 rows=1 loops=4000)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=16000
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=439) (actual time=0.002..0.002 rows=1 loops=4000)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=16000
  ->  Nested Loop  (cost=420.49..425.95 rows=1 width=310) (actual time=25.769..25.914 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=20911
        ->  Subquery Scan on x  (cost=416.32..416.39 rows=1 width=278) (actual time=25.747..25.786 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=20809
              ->  Limit  (cost=416.32..416.33 rows=3 width=278) (actual time=25.743..25.755 rows=51 loops=1)
                    Buffers: shared hit=20809
                    ->  Sort  (cost=416.32..416.33 rows=3 width=278) (actual time=25.742..25.750 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Sort Method: quicksort  Memory: 50kB
                          Buffers: shared hit=20809
                          ->  Append  (cost=126.26..416.29 rows=3 width=278) (actual time=24.520..25.724 rows=51 loops=1)
                                Buffers: shared hit=20809
                                ->  Limit  (cost=126.26..126.27 rows=1 width=278) (actual time=24.519..24.531 rows=51 loops=1)
                                      Buffers: shared hit=20809
                                      ->  Sort  (cost=126.26..126.27 rows=1 width=278) (actual time=24.518..24.527 rows=51 loops=1)
                                            Sort Key: r.updated_at DESC, r.id DESC
                                            Sort Method: top-N heapsort  Memory: 66kB
                                            Buffers: shared hit=20809
                                            ->  Result  (cost=0.43..126.25 rows=1 width=278) (actual time=0.104..24.404 rows=214 loops=1)
                                                  One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                                  Buffers: shared hit=20809
                                                  ->  Nested Loop Semi Join  (cost=0.43..126.25 rows=1 width=270) (actual time=0.102..24.351 rows=214 loops=1)
                                                        Buffers: shared hit=20809
                                                        ->  CTE Scan on s1294_drv r  (cost=0.00..117.78 rows=1 width=270) (actual time=0.096..23.820 rows=214 loops=1)
                                                              Filter: ((assignment_group_id IS NOT NULL) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                              Rows Removed by Filter: 3786
                                                              Buffers: shared hit=19952
                                                        ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.002..0.002 rows=1 loops=214)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r.id))
                                                              Heap Fetches: 214
                                                              Buffers: shared hit=857
                                ->  Limit  (cost=136.97..136.97 rows=1 width=278) (actual time=0.563..0.565 rows=0 loops=1)
                                      ->  Sort  (cost=136.97..136.97 rows=1 width=278) (actual time=0.562..0.564 rows=0 loops=1)
                                            Sort Key: r_1.updated_at DESC, r_1.id DESC
                                            Sort Method: quicksort  Memory: 25kB
                                            ->  Result  (cost=0.43..136.96 rows=1 width=278) (actual time=0.557..0.559 rows=0 loops=1)
                                                  One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                                  ->  Nested Loop Semi Join  (cost=0.43..136.96 rows=1 width=270) (actual time=0.555..0.556 rows=0 loops=1)
                                                        ->  CTE Scan on s1294_drv r_1  (cost=0.00..128.49 rows=1 width=270) (actual time=0.554..0.555 rows=0 loops=1)
                                                              Filter: ((requester_id IS NOT NULL) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                              Rows Removed by Filter: 4000
                                                        ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_1.id))
                                                              Heap Fetches: 0
                                ->  Limit  (cost=153.03..153.04 rows=1 width=278) (actual time=0.620..0.621 rows=0 loops=1)
                                      ->  Sort  (cost=153.03..153.04 rows=1 width=278) (actual time=0.620..0.620 rows=0 loops=1)
                                            Sort Key: r_2.updated_at DESC, r_2.id DESC
                                            Sort Method: quicksort  Memory: 25kB
                                            ->  Result  (cost=0.43..153.02 rows=1 width=278) (actual time=0.616..0.616 rows=0 loops=1)
                                                  One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                                  ->  Nested Loop Semi Join  (cost=0.43..153.02 rows=1 width=270) (actual time=0.614..0.614 rows=0 loops=1)
                                                        ->  CTE Scan on s1294_drv r_2  (cost=0.00..144.55 rows=1 width=270) (actual time=0.613..0.613 rows=0 loops=1)
                                                              Filter: ((requester_id IS NOT NULL) AND (state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                              Rows Removed by Filter: 4000
                                                        ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_2.id))
                                                              Heap Fetches: 0
        ->  Bitmap Heap Scan on entity_definitions d  (cost=4.17..9.53 rows=2 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Recheck Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Heap Blocks: exact=51
              Buffers: shared hit=102
              ->  Bitmap Index Scan on entity_definitions_number_prefix_key  (cost=0.00..4.17 rows=2 width=0) (actual time=0.000..0.000 rows=3 loops=51)
                    Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
                    Buffers: shared hit=51
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.837 ms
Execution Time: 26.212 ms
```

#### alice_p1@F1 count: other, 26.0 ms (planning 0.52 ms)

outer relation ``; rfv_num node: estimate 4283 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Aggregate  (cost=36421.21..36421.22 rows=1 width=8) (actual time=27.088..27.102 rows=1 loops=1)
  Buffers: shared hit=20809
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..36004.86 rows=4283 width=439) (actual time=0.042..21.549 rows=4000 loops=1)
          Buffers: shared hit=19952
          ->  Limit  (cost=0.42..447.57 rows=4283 width=16) (actual time=0.022..2.486 rows=4000 loops=1)
                Buffers: shared hit=3952
                ->  Result  (cost=0.42..447.57 rows=4283 width=16) (actual time=0.022..2.156 rows=4000 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=3952
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..447.57 rows=4283 width=16) (actual time=0.021..1.734 rows=4000 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                            Heap Fetches: 4000
                            Buffers: shared hit=3952
          ->  Memoize  (cost=0.43..8.45 rows=1 width=439) (actual time=0.004..0.004 rows=1 loops=4000)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 4000  Evictions: 0  Overflows: 0  Memory Usage: 1582kB
                Buffers: shared hit=16000
                ->  Limit  (cost=0.42..8.44 rows=1 width=439) (actual time=0.003..0.003 rows=1 loops=4000)
                      Buffers: shared hit=16000
                      ->  Result  (cost=0.42..8.44 rows=1 width=439) (actual time=0.003..0.003 rows=1 loops=4000)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=16000
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=439) (actual time=0.002..0.002 rows=1 loops=4000)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=16000
  ->  Limit  (cost=0.43..416.31 rows=3 width=4) (actual time=0.130..27.060 rows=214 loops=1)
        Buffers: shared hit=20809
        ->  Result  (cost=0.43..416.31 rows=3 width=4) (actual time=0.129..27.035 rows=214 loops=1)
              Buffers: shared hit=20809
              ->  Append  (cost=0.43..416.28 rows=3 width=0) (actual time=0.129..27.003 rows=214 loops=1)
                    Buffers: shared hit=20809
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.43..126.26 rows=1 width=0) (actual time=0.128..25.058 rows=214 loops=1)
                          Buffers: shared hit=20809
                          ->  Limit  (cost=0.43..126.25 rows=1 width=4) (actual time=0.127..25.027 rows=214 loops=1)
                                Buffers: shared hit=20809
                                ->  Result  (cost=0.43..126.25 rows=1 width=4) (actual time=0.127..25.004 rows=214 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=20809
                                      ->  Nested Loop Semi Join  (cost=0.43..126.25 rows=1 width=0) (actual time=0.121..24.966 rows=214 loops=1)
                                            Buffers: shared hit=20809
                                            ->  CTE Scan on s1294_drv r  (cost=0.00..117.78 rows=1 width=32) (actual time=0.115..24.473 rows=214 loops=1)
                                                  Filter: ((assignment_group_id IS NOT NULL) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                  Rows Removed by Filter: 3786
                                                  Buffers: shared hit=19952
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.002..0.002 rows=1 loops=214)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 214
                                                  Buffers: shared hit=857
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.43..136.97 rows=1 width=0) (actual time=0.809..0.811 rows=0 loops=1)
                          ->  Limit  (cost=0.43..136.96 rows=1 width=4) (actual time=0.808..0.810 rows=0 loops=1)
                                ->  Result  (cost=0.43..136.96 rows=1 width=4) (actual time=0.806..0.808 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.43..136.96 rows=1 width=0) (actual time=0.803..0.804 rows=0 loops=1)
                                            ->  CTE Scan on s1294_drv r_1  (cost=0.00..128.49 rows=1 width=32) (actual time=0.802..0.802 rows=0 loops=1)
                                                  Filter: ((requester_id IS NOT NULL) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                  Rows Removed by Filter: 4000
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.43..153.03 rows=1 width=0) (actual time=1.099..1.101 rows=0 loops=1)
                          ->  Limit  (cost=0.43..153.02 rows=1 width=4) (actual time=1.098..1.099 rows=0 loops=1)
                                ->  Result  (cost=0.43..153.02 rows=1 width=4) (actual time=1.096..1.097 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.43..153.02 rows=1 width=0) (actual time=1.086..1.087 rows=0 loops=1)
                                            ->  CTE Scan on s1294_drv r_2  (cost=0.00..144.55 rows=1 width=32) (actual time=1.085..1.086 rows=0 loops=1)
                                                  Filter: ((requester_id IS NOT NULL) AND (state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                  Rows Removed by Filter: 4000
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.582 ms
Execution Time: 27.373 ms
```

| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1 | P1-P3 | 1180 | 106.5 / 136.7 | 23.0 / 31.7 | 135.5 / 168.8 | 0 (0.0%) | probe 2.4 / 2.8, driven 1180 of 1180 |
| alice_p1 | P1-P3 | 1164 | 66.3 / 90.1 | 63.5 / 86.6 | 134.7 / 181.5 | 0 (0.0%) | probe 2.6 / 3.3, driven 1164 of 1164 |
| admin_p3 | P1-P3 | 8343 | 4.5 / 6.3 | 6.1 / 8.4 | 18.7 / 25.4 | 0 (0.0%) | probe 6.1 / 8.2, driven 0 of 8343 |
| alice_p3 | P1-P3 | 4627 | 7.4 / 10.4 | 18.2 / 25.5 | 33.8 / 45.7 | 0 (0.0%) | probe 6.1 / 7.8, driven 0 of 4627 |
| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1@F1 | P1-P3 | 1003 | 121.2 / 175.7 | 25.6 / 35.9 | 154.6 / 215.9 | 0 (0.0%) | probe 5.2 / 6.9, driven 1003 of 1003 |
| alice_p1@F1 | P1-P3 | 1141 | 67.3 / 83.8 | 64.7 / 79.8 | 139.3 / 169.6 | 0 (0.0%) | probe 5.2 / 6.5, driven 1141 of 1141 |

## B cycle 2 (2026-12-06T14:03:44Z)

```
 relname | n_live_tup |         last_analyze          |       last_autoanalyze       
---------+------------+-------------------------------+------------------------------
 records |     400056 | 2026-12-06 14:03:44.229823+00 | 
 rfv_num |     404056 | 2026-12-06 14:03:44.303777+00 | 2026-12-06 13:28:18.14131+00
(2 rows)

 attname  | n_distinct | correlation | n_mcv |                                     mcv                                     |                     mcf                      
----------+------------+-------------+-------+-----------------------------------------------------------------------------+----------------------------------------------
 field_id |          2 |   0.9988002 |     2 | {01a24b81-7c66-760b-8308-6d6d18cb7536,4eb25920-9b91-48c2-81ae-f59d42c986c4} | {0.9998,0.0002}
 value    |          5 |  0.50707054 |     5 | {4,3,1,101,2}                                                               | {0.49486667,0.47633332,0.0097,0.0097,0.0094}
(2 rows)

  attname   | correlation 
------------+-------------
 updated_at |          -1
(1 row)

  statistics_name  |                               most_common_vals                                | most_common_freqs 
-------------------+-------------------------------------------------------------------------------+-------------------
 rfv_num_field_mcv | {{00000000-0000-4000-8000-0000000000a1,01a24b81-7c66-760b-8308-6d6d18cb7536}} | {0.9998}
(1 row)

```

### admin_p1

value estimate (field $6, value 1): planner 3919 rows, actual 3955

#### admin_p1 page: hash, 27.9 ms (planning 2.17 ms)

outer relation `entity_definitions/entity_definitions_pkey`; rfv_num node: estimate 3919 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Limit  (cost=706.54..706.67 rows=51 width=409) (actual time=21.266..21.280 rows=51 loops=1)
  Buffers: shared hit=15894
  ->  Sort  (cost=706.54..716.34 rows=3919 width=409) (actual time=21.265..21.274 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 66kB
        Buffers: shared hit=15894
        ->  Result  (cost=443.50..575.79 rows=3919 width=409) (actual time=1.551..19.284 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=15894
              ->  Hash Left Join  (cost=443.50..546.40 rows=3919 width=382) (actual time=1.540..17.401 rows=3955 loops=1)
                    Hash Cond: (r.assignment_group_id = g.id)
                    Buffers: shared hit=15894
                    ->  Nested Loop  (cost=432.16..524.76 rows=3919 width=374) (actual time=1.519..16.270 rows=3955 loops=1)
                          Buffers: shared hit=15892
                          ->  Nested Loop  (cost=431.74..518.14 rows=1 width=96) (actual time=1.507..2.748 rows=3955 loops=1)
                                Buffers: shared hit=72
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.010..0.012 rows=1 loops=1)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=2
                                ->  HashAggregate  (cost=431.59..470.78 rows=3919 width=32) (actual time=1.496..2.195 rows=3955 loops=1)
                                      Group Key: v.tenant_id, v.record_id
                                      Batches: 1  Memory Usage: 721kB
                                      Buffers: shared hit=70
                                      ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..412.00 rows=3919 width=32) (actual time=0.017..0.546 rows=3955 loops=1)
                                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                            Heap Fetches: 2
                                            Buffers: shared hit=70
                          ->  Index Scan using records_pkey on records r  (cost=0.42..6.50 rows=1 width=342) (actual time=0.003..0.003 rows=1 loops=3955)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v.record_id))
                                Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                                Buffers: shared hit=15820
                    ->  Hash  (cost=11.29..11.29 rows=3 width=40) (actual time=0.015..0.016 rows=4 loops=1)
                          Buckets: 1024  Batches: 1  Memory Usage: 9kB
                          Buffers: shared hit=2
                          ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.010..0.012 rows=4 loops=1)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=2
                                ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.006..0.007 rows=4 loops=1)
                                      Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Heap Blocks: exact=1
                                      Buffers: shared hit=2
                                      ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.003..0.003 rows=4 loops=1)
                                            Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.704 ms
Execution Time: 21.403 ms
```

#### admin_p1 count: hash, 34.8 ms (planning 0.53 ms)

outer relation `records/`; rfv_num node: estimate 3919 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=6431.38..6431.39 rows=1 width=8) (actual time=32.231..32.234 rows=1 loops=1)
  Buffers: shared hit=1396 read=2648
  ->  Limit  (cost=461.00..6418.87 rows=1001 width=4) (actual time=1.254..32.117 rows=1001 loops=1)
        Buffers: shared hit=1396 read=2648
        ->  Result  (cost=461.00..23786.58 rows=3919 width=4) (actual time=1.253..32.009 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=1396 read=2648
              ->  Hash Semi Join  (cost=461.00..23786.58 rows=3919 width=0) (actual time=1.248..31.863 rows=1001 loops=1)
                    Hash Cond: (r.id = v.record_id)
                    Buffers: shared hit=1396 read=2648
                    ->  Seq Scan on records r  (cost=0.00..22231.84 rows=400056 width=32) (actual time=0.007..20.270 rows=97492 loops=1)
                          Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                          Buffers: shared hit=1326 read=2648
                    ->  Hash  (cost=412.00..412.00 rows=3919 width=32) (actual time=1.230..1.231 rows=3955 loops=1)
                          Buckets: 4096  Batches: 1  Memory Usage: 280kB
                          Buffers: shared hit=70
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..412.00 rows=3919 width=32) (actual time=0.018..0.686 rows=3955 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                Heap Fetches: 2
                                Buffers: shared hit=70
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.336 ms
Execution Time: 32.272 ms
```

### alice_p1

value estimate (field $7, value 1): planner 3919 rows, actual 3955

#### alice_p1 page: walked, 38.8 ms (planning 1.62 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 3919 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Nested Loop Left Join  (cost=2398.84..2440.34 rows=1 width=417) (actual time=29.251..29.473 rows=51 loops=1)
  Buffers: shared hit=6821 read=5549 written=3
  ->  Nested Loop  (cost=2398.68..2432.15 rows=1 width=382) (actual time=29.238..29.379 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=6719 read=5549 written=3
        ->  Subquery Scan on x  (cost=2394.51..2422.59 rows=1 width=350) (actual time=29.222..29.269 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=6617 read=5549 written=3
              ->  Limit  (cost=2394.51..2422.32 rows=12 width=350) (actual time=29.220..29.239 rows=51 loops=1)
                    Buffers: shared hit=6617 read=5549 written=3
                    ->  Merge Append  (cost=2394.51..2422.32 rows=12 width=350) (actual time=29.219..29.234 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=6617 read=5549 written=3
                          ->  Limit  (cost=2392.77..2392.80 rows=10 width=350) (actual time=29.179..29.188 rows=51 loops=1)
                                Buffers: shared hit=6611 read=5549 written=3
                                ->  Sort  (cost=2392.77..2392.80 rows=10 width=350) (actual time=29.178..29.183 rows=51 loops=1)
                                      Sort Key: r.updated_at DESC, r.id DESC
                                      Sort Method: top-N heapsort  Memory: 50kB
                                      Buffers: shared hit=6611 read=5549 written=3
                                      ->  Result  (cost=461.42..2392.60 rows=10 width=350) (actual time=1.136..29.037 rows=203 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=6611 read=5549 written=3
                                            ->  Hash Semi Join  (cost=461.42..2392.60 rows=10 width=342) (actual time=1.132..28.968 rows=203 loops=1)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=6611 read=5549 written=3
                                                  ->  Index Scan using records_list_group on records r  (cost=0.42..1928.72 rows=1057 width=342) (actual time=0.013..25.048 rows=20137 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                        Buffers: shared hit=6541 read=5549 written=3
                                                  ->  Hash  (cost=412.00..412.00 rows=3919 width=32) (actual time=1.100..1.101 rows=3955 loops=1)
                                                        Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                        Buffers: shared hit=70
                                                        ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..412.00 rows=3919 width=32) (actual time=0.015..0.612 rows=3955 loops=1)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                              Heap Fetches: 2
                                                              Buffers: shared hit=70
                          ->  Limit  (cost=0.86..14.67 rows=1 width=350) (actual time=0.028..0.029 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=350) (actual time=0.027..0.027 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=342) (actual time=0.018..0.019 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=342) (actual time=0.018..0.018 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..14.67 rows=1 width=350) (actual time=0.009..0.010 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=350) (actual time=0.009..0.009 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=342) (actual time=0.006..0.006 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.20 rows=1 width=342) (actual time=0.006..0.006 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Bitmap Heap Scan on entity_definitions d  (cost=4.17..9.53 rows=2 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Recheck Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Heap Blocks: exact=51
              Buffers: shared hit=102
              ->  Bitmap Index Scan on entity_definitions_number_prefix_key  (cost=0.00..4.17 rows=2 width=0) (actual time=0.000..0.000 rows=3 loops=51)
                    Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
                    Buffers: shared hit=51
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.357 ms
Execution Time: 29.621 ms
```

#### alice_p1 count: hash, 13.4 ms (planning 0.92 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 3919 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=2422.40..2422.41 rows=1 width=8) (actual time=12.593..12.598 rows=1 loops=1)
  Buffers: shared hit=12167
  ->  Limit  (cost=461.42..2422.25 rows=12 width=4) (actual time=1.062..12.571 rows=203 loops=1)
        Buffers: shared hit=12167
        ->  Result  (cost=461.42..2422.25 rows=12 width=4) (actual time=1.061..12.549 rows=203 loops=1)
              Buffers: shared hit=12167
              ->  Append  (cost=461.42..2422.13 rows=12 width=0) (actual time=1.061..12.520 rows=203 loops=1)
                    Buffers: shared hit=12167
                    ->  Subquery Scan on "*SELECT* 1"  (cost=461.42..2392.70 rows=10 width=0) (actual time=1.060..12.471 rows=203 loops=1)
                          Buffers: shared hit=12161
                          ->  Limit  (cost=461.42..2392.60 rows=10 width=4) (actual time=1.060..12.445 rows=203 loops=1)
                                Buffers: shared hit=12161
                                ->  Result  (cost=461.42..2392.60 rows=10 width=4) (actual time=1.060..12.424 rows=203 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=12161
                                      ->  Hash Semi Join  (cost=461.42..2392.60 rows=10 width=0) (actual time=1.056..12.395 rows=203 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=12161
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1928.72 rows=1057 width=32) (actual time=0.013..9.239 rows=20137 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 20137
                                                  Buffers: shared hit=12091
                                            ->  Hash  (cost=412.00..412.00 rows=3919 width=32) (actual time=1.031..1.032 rows=3955 loops=1)
                                                  Buckets: 4096  Batches: 1  Memory Usage: 280kB
                                                  Buffers: shared hit=70
                                                  ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..412.00 rows=3919 width=32) (actual time=0.010..0.566 rows=3955 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                        Heap Fetches: 2
                                                        Buffers: shared hit=70
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..14.68 rows=1 width=0) (actual time=0.017..0.018 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..14.67 rows=1 width=4) (actual time=0.016..0.017 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=4) (actual time=0.016..0.016 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=0) (actual time=0.009..0.010 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=32) (actual time=0.008..0.009 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..14.68 rows=1 width=0) (actual time=0.006..0.007 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..14.67 rows=1 width=4) (actual time=0.006..0.006 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=4) (actual time=0.005..0.005 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=0) (actual time=0.003..0.004 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.20 rows=1 width=32) (actual time=0.003..0.003 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 0.832 ms
Execution Time: 12.659 ms
```

### admin_p3

value estimate (field $6, value 3): planner 192427 rows, actual 192270

#### admin_p3 page: walked, 1.1 ms (planning 0.58 ms)

outer relation `records/records_list_updated`; rfv_num node: estimate 1 rows/loop, actual 0.00 rows/loop x 106 loops

```
Limit  (cost=5.19..84.05 rows=51 width=409) (actual time=0.098..0.428 rows=51 loops=1)
  Buffers: shared hit=333
  ->  Result  (cost=5.19..297536.88 rows=192427 width=409) (actual time=0.097..0.422 rows=51 loops=1)
        One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
        Buffers: shared hit=333
        ->  Nested Loop Left Join  (cost=5.19..296093.68 rows=192427 width=382) (actual time=0.091..0.396 rows=51 loops=1)
              Join Filter: (g.id = r.assignment_group_id)
              Rows Removed by Join Filter: 203
              Buffers: shared hit=333
              ->  Nested Loop  (cost=0.99..287424.26 rows=192427 width=374) (actual time=0.081..0.346 rows=51 loops=1)
                    Buffers: shared hit=331
                    ->  Nested Loop Semi Join  (cost=0.84..285010.75 rows=192427 width=342) (actual time=0.075..0.321 rows=51 loops=1)
                          Buffers: shared hit=329
                          ->  Index Scan using records_list_updated on records r  (cost=0.42..76013.42 rows=400056 width=342) (actual time=0.012..0.050 rows=106 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                Buffers: shared hit=10
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..0.52 rows=1 width=32) (actual time=0.002..0.002 rows=0 loops=106)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                Heap Fetches: 0
                                Buffers: shared hit=319
                    ->  Materialize  (cost=0.15..8.17 rows=1 width=64) (actual time=0.000..0.000 rows=1 loops=51)
                          Buffers: shared hit=2
                          ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.003..0.004 rows=1 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                Buffers: shared hit=2
              ->  Materialize  (cost=4.19..11.31 rows=3 width=40) (actual time=0.000..0.000 rows=4 loops=51)
                    Buffers: shared hit=2
                    ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.006..0.007 rows=4 loops=1)
                          One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                          Buffers: shared hit=2
                          ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.004..0.005 rows=4 loops=1)
                                Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Heap Blocks: exact=1
                                Buffers: shared hit=2
                                ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.003..0.003 rows=4 loops=1)
                                      Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.549 ms
Execution Time: 0.485 ms
```

#### admin_p3 count: walked, 4.2 ms (planning 0.26 ms)

outer relation `records/records_pkey`; rfv_num node: estimate 192427 rows/loop, actual 1001.00 rows/loop x 1 loops

```
Aggregate  (cost=515.95..515.96 rows=1 width=8) (actual time=2.117..2.118 rows=1 loops=1)
  Buffers: shared hit=2116
  ->  Limit  (cost=91.74..503.43 rows=1001 width=4) (actual time=0.024..2.043 rows=1001 loops=1)
        Buffers: shared hit=2116
        ->  Result  (cost=91.74..79232.95 rows=192427 width=4) (actual time=0.024..1.976 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=2116
              ->  Merge Semi Join  (cost=91.74..79232.95 rows=192427 width=0) (actual time=0.020..1.879 rows=1001 loops=1)
                    Merge Cond: (r.id = v.record_id)
                    Buffers: shared hit=2116
                    ->  Index Scan using records_pkey on records r  (cost=0.42..58425.42 rows=400056 width=32) (actual time=0.010..1.417 rows=2076 loops=1)
                          Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                          Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                          Buffers: shared hit=2094
                    ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..17699.12 rows=192427 width=32) (actual time=0.009..0.128 rows=1001 loops=1)
                          Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision))
                          Heap Fetches: 21
                          Buffers: shared hit=22
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.252 ms
Execution Time: 2.141 ms
```

### alice_p3

value estimate (field $7, value 3): planner 192427 rows, actual 192270

#### alice_p3 page: walked, 1.4 ms (planning 1.29 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 1 rows/loop, actual 0.00 rows/loop x 115 loops

```
Nested Loop Left Join  (cost=2.91..669.39 rows=1 width=417) (actual time=0.077..0.747 rows=51 loops=1)
  Buffers: shared hit=624
  ->  Nested Loop  (cost=2.75..661.19 rows=1 width=382) (actual time=0.069..0.654 rows=51 loops=1)
        Buffers: shared hit=522
        ->  Subquery Scan on x  (cost=2.60..647.66 rows=1 width=350) (actual time=0.063..0.570 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=420
              ->  Limit  (cost=2.60..646.52 rows=51 width=350) (actual time=0.062..0.539 rows=51 loops=1)
                    Buffers: shared hit=420
                    ->  Merge Append  (cost=2.60..671.77 rows=53 width=350) (actual time=0.061..0.533 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=420
                          ->  Limit  (cost=0.86..641.72 rows=51 width=350) (actual time=0.050..0.513 rows=51 loops=1)
                                Buffers: shared hit=414
                                ->  Result  (cost=0.86..6384.31 rows=508 width=350) (actual time=0.049..0.508 rows=51 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=414
                                      ->  Nested Loop Semi Join  (cost=0.86..6384.31 rows=508 width=342) (actual time=0.047..0.495 rows=51 loops=1)
                                            Buffers: shared hit=414
                                            ->  Index Scan using records_list_group on records r  (cost=0.42..1928.72 rows=1057 width=342) (actual time=0.016..0.101 rows=115 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=68
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..4.21 rows=1 width=32) (actual time=0.003..0.003 rows=0 loops=115)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=346
                          ->  Limit  (cost=0.86..14.67 rows=1 width=350) (actual time=0.007..0.008 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=350) (actual time=0.007..0.008 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=342) (actual time=0.006..0.006 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=342) (actual time=0.006..0.006 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..14.67 rows=1 width=350) (actual time=0.003..0.004 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=350) (actual time=0.003..0.004 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=342) (actual time=0.002..0.003 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.20 rows=1 width=342) (actual time=0.002..0.002 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.16..8.18 rows=1 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.entity_definition_id))
              Buffers: shared hit=102
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.389 ms
Execution Time: 0.839 ms
```

#### alice_p3 count: walked, 11.2 ms (planning 0.82 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 1 rows/loop, actual 0.00 rows/loop x 2020 loops

```
Aggregate  (cost=6432.78..6432.79 rows=1 width=8) (actual time=6.589..6.595 rows=1 loops=1)
  Buffers: shared hit=7258
  ->  Limit  (cost=0.86..6426.41 rows=510 width=4) (actual time=0.043..6.501 rows=1001 loops=1)
        Buffers: shared hit=7258
        ->  Result  (cost=0.86..6426.41 rows=510 width=4) (actual time=0.042..6.410 rows=1001 loops=1)
              Buffers: shared hit=7258
              ->  Append  (cost=0.86..6421.31 rows=510 width=0) (actual time=0.042..6.265 rows=1001 loops=1)
                    Buffers: shared hit=7258
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.86..6389.39 rows=508 width=0) (actual time=0.042..6.160 rows=1001 loops=1)
                          Buffers: shared hit=7258
                          ->  Limit  (cost=0.86..6384.31 rows=508 width=4) (actual time=0.041..6.045 rows=1001 loops=1)
                                Buffers: shared hit=7258
                                ->  Result  (cost=0.86..6384.31 rows=508 width=4) (actual time=0.041..5.961 rows=1001 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=7258
                                      ->  Nested Loop Semi Join  (cost=0.86..6384.31 rows=508 width=0) (actual time=0.036..5.853 rows=1001 loops=1)
                                            Buffers: shared hit=7258
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1928.72 rows=1057 width=32) (actual time=0.014..1.039 rows=2020 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 2020
                                                  Buffers: shared hit=1196
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..4.21 rows=1 width=32) (actual time=0.002..0.002 rows=0 loops=2020)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 1
                                                  Buffers: shared hit=6062
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..14.68 rows=1 width=0) (never executed)
                          ->  Limit  (cost=0.86..14.67 rows=1 width=4) (never executed)
                                ->  Result  (cost=0.86..14.67 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..14.68 rows=1 width=0) (never executed)
                          ->  Limit  (cost=0.86..14.67 rows=1 width=4) (never executed)
                                ->  Result  (cost=0.86..14.67 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.20 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 0.869 ms
Execution Time: 6.656 ms
```

### admin_p1@F1

value estimate (field $6, value 101): planner 3919 rows, actual 4000

#### admin_p1@F1 page: hash, 33.7 ms (planning 3.56 ms)

outer relation `entity_definitions/entity_definitions_pkey`; rfv_num node: estimate 3919 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Limit  (cost=706.54..706.67 rows=51 width=409) (actual time=21.990..22.007 rows=51 loops=1)
  Buffers: shared hit=19942 read=15
  ->  Sort  (cost=706.54..716.34 rows=3919 width=409) (actual time=21.989..22.001 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 68kB
        Buffers: shared hit=19942 read=15
        ->  Result  (cost=443.50..575.79 rows=3919 width=409) (actual time=2.518..20.032 rows=4000 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=19942 read=15
              ->  Hash Left Join  (cost=443.50..546.40 rows=3919 width=382) (actual time=2.509..18.177 rows=4000 loops=1)
                    Hash Cond: (r.assignment_group_id = g.id)
                    Buffers: shared hit=19942 read=15
                    ->  Nested Loop  (cost=432.16..524.76 rows=3919 width=374) (actual time=2.486..17.121 rows=4000 loops=1)
                          Buffers: shared hit=19940 read=15
                          ->  Nested Loop  (cost=431.74..518.14 rows=1 width=96) (actual time=2.476..3.838 rows=4000 loops=1)
                                Buffers: shared hit=3955
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.009..0.012 rows=1 loops=1)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=2
                                ->  HashAggregate  (cost=431.59..470.78 rows=3919 width=32) (actual time=2.465..3.282 rows=4000 loops=1)
                                      Group Key: v.tenant_id, v.record_id
                                      Batches: 1  Memory Usage: 721kB
                                      Buffers: shared hit=3953
                                      ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..412.00 rows=3919 width=32) (actual time=0.014..1.465 rows=4000 loops=1)
                                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                                            Heap Fetches: 4000
                                            Buffers: shared hit=3953
                          ->  Index Scan using records_pkey on records r  (cost=0.42..6.50 rows=1 width=342) (actual time=0.003..0.003 rows=1 loops=4000)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v.record_id))
                                Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                                Buffers: shared hit=15985 read=15
                    ->  Hash  (cost=11.29..11.29 rows=3 width=40) (actual time=0.015..0.017 rows=4 loops=1)
                          Buckets: 1024  Batches: 1  Memory Usage: 9kB
                          Buffers: shared hit=2
                          ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.010..0.013 rows=4 loops=1)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=2
                                ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.006..0.007 rows=4 loops=1)
                                      Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Heap Blocks: exact=1
                                      Buffers: shared hit=2
                                      ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.003..0.003 rows=4 loops=1)
                                            Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.692 ms
Execution Time: 22.135 ms
```

#### admin_p1@F1 count: hash, 65.3 ms (planning 0.45 ms)

outer relation `records/`; rfv_num node: estimate 3919 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Aggregate  (cost=6431.38..6431.39 rows=1 width=8) (actual time=2.759..2.762 rows=1 loops=1)
  Buffers: shared hit=3993
  ->  Limit  (cost=461.00..6418.87 rows=1001 width=4) (actual time=2.151..2.700 rows=1001 loops=1)
        Buffers: shared hit=3993
        ->  Result  (cost=461.00..23786.58 rows=3919 width=4) (actual time=2.150..2.628 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=3993
              ->  Hash Semi Join  (cost=461.00..23786.58 rows=3919 width=0) (actual time=2.145..2.522 rows=1001 loops=1)
                    Hash Cond: (r.id = v.record_id)
                    Buffers: shared hit=3993
                    ->  Seq Scan on records r  (cost=0.00..22231.84 rows=400056 width=32) (actual time=0.007..0.191 rows=1001 loops=1)
                          Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                          Buffers: shared hit=41
                    ->  Hash  (cost=412.00..412.00 rows=3919 width=32) (actual time=2.132..2.133 rows=4000 loops=1)
                          Buckets: 4096  Batches: 1  Memory Usage: 282kB
                          Buffers: shared hit=3952
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..412.00 rows=3919 width=32) (actual time=0.021..1.588 rows=4000 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                                Heap Fetches: 4000
                                Buffers: shared hit=3952
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.336 ms
Execution Time: 2.795 ms
```

### alice_p1@F1

value estimate (field $7, value 101): planner 3919 rows, actual 4000

#### alice_p1@F1 page: walked, 34.6 ms (planning 1.83 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 3919 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Nested Loop Left Join  (cost=2398.84..2440.34 rows=1 width=417) (actual time=19.826..20.068 rows=51 loops=1)
  Buffers: shared hit=16253
  ->  Nested Loop  (cost=2398.68..2432.15 rows=1 width=382) (actual time=19.811..19.965 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=16151
        ->  Subquery Scan on x  (cost=2394.51..2422.59 rows=1 width=350) (actual time=19.790..19.842 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=16049
              ->  Limit  (cost=2394.51..2422.32 rows=12 width=350) (actual time=19.787..19.810 rows=51 loops=1)
                    Buffers: shared hit=16049
                    ->  Merge Append  (cost=2394.51..2422.32 rows=12 width=350) (actual time=19.787..19.804 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=16049
                          ->  Limit  (cost=2392.77..2392.80 rows=10 width=350) (actual time=19.749..19.759 rows=51 loops=1)
                                Buffers: shared hit=16043
                                ->  Sort  (cost=2392.77..2392.80 rows=10 width=350) (actual time=19.748..19.754 rows=51 loops=1)
                                      Sort Key: r.updated_at DESC, r.id DESC
                                      Sort Method: top-N heapsort  Memory: 50kB
                                      Buffers: shared hit=16043
                                      ->  Result  (cost=461.42..2392.60 rows=10 width=350) (actual time=19.307..19.590 rows=214 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=16043
                                            ->  Hash Semi Join  (cost=461.42..2392.60 rows=10 width=342) (actual time=19.303..19.540 rows=214 loops=1)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=16043
                                                  ->  Index Scan using records_list_group on records r  (cost=0.42..1928.72 rows=1057 width=342) (actual time=0.016..14.897 rows=20137 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                        Buffers: shared hit=12090
                                                  ->  Hash  (cost=412.00..412.00 rows=3919 width=32) (actual time=2.100..2.101 rows=4000 loops=1)
                                                        Buckets: 4096  Batches: 1  Memory Usage: 282kB
                                                        Buffers: shared hit=3953
                                                        ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..412.00 rows=3919 width=32) (actual time=0.013..1.528 rows=4000 loops=1)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                                                              Heap Fetches: 4000
                                                              Buffers: shared hit=3953
                          ->  Limit  (cost=0.86..14.67 rows=1 width=350) (actual time=0.026..0.028 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=350) (actual time=0.024..0.026 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=342) (actual time=0.015..0.017 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=342) (actual time=0.015..0.015 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..14.67 rows=1 width=350) (actual time=0.009..0.010 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=350) (actual time=0.009..0.010 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=342) (actual time=0.007..0.007 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.20 rows=1 width=342) (actual time=0.006..0.006 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Bitmap Heap Scan on entity_definitions d  (cost=4.17..9.53 rows=2 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Recheck Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Heap Blocks: exact=51
              Buffers: shared hit=102
              ->  Bitmap Index Scan on entity_definitions_number_prefix_key  (cost=0.00..4.17 rows=2 width=0) (actual time=0.000..0.000 rows=3 loops=51)
                    Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
                    Buffers: shared hit=51
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.458 ms
Execution Time: 20.210 ms
```

#### alice_p1@F1 count: hash, 16.0 ms (planning 0.96 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 3919 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Aggregate  (cost=2422.40..2422.41 rows=1 width=8) (actual time=15.595..15.600 rows=1 loops=1)
  Buffers: shared hit=16049
  ->  Limit  (cost=461.42..2422.25 rows=12 width=4) (actual time=15.262..15.577 rows=214 loops=1)
        Buffers: shared hit=16049
        ->  Result  (cost=461.42..2422.25 rows=12 width=4) (actual time=15.261..15.556 rows=214 loops=1)
              Buffers: shared hit=16049
              ->  Append  (cost=461.42..2422.13 rows=12 width=0) (actual time=15.260..15.528 rows=214 loops=1)
                    Buffers: shared hit=16049
                    ->  Subquery Scan on "*SELECT* 1"  (cost=461.42..2392.70 rows=10 width=0) (actual time=15.259..15.475 rows=214 loops=1)
                          Buffers: shared hit=16043
                          ->  Limit  (cost=461.42..2392.60 rows=10 width=4) (actual time=15.258..15.453 rows=214 loops=1)
                                Buffers: shared hit=16043
                                ->  Result  (cost=461.42..2392.60 rows=10 width=4) (actual time=15.257..15.436 rows=214 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=16043
                                      ->  Hash Semi Join  (cost=461.42..2392.60 rows=10 width=0) (actual time=15.251..15.407 rows=214 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=16043
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1928.72 rows=1057 width=32) (actual time=0.016..10.937 rows=20137 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 20137
                                                  Buffers: shared hit=12091
                                            ->  Hash  (cost=412.00..412.00 rows=3919 width=32) (actual time=2.117..2.117 rows=4000 loops=1)
                                                  Buckets: 4096  Batches: 1  Memory Usage: 282kB
                                                  Buffers: shared hit=3952
                                                  ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..412.00 rows=3919 width=32) (actual time=0.013..1.555 rows=4000 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                                                        Heap Fetches: 4000
                                                        Buffers: shared hit=3952
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..14.68 rows=1 width=0) (actual time=0.021..0.023 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..14.67 rows=1 width=4) (actual time=0.021..0.022 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=4) (actual time=0.020..0.021 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=0) (actual time=0.013..0.013 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=32) (actual time=0.011..0.011 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..14.68 rows=1 width=0) (actual time=0.006..0.007 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..14.67 rows=1 width=4) (actual time=0.006..0.006 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=4) (actual time=0.005..0.006 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=0) (actual time=0.004..0.004 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.20 rows=1 width=32) (actual time=0.003..0.004 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 0.962 ms
Execution Time: 15.666 ms
```

| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1 | today | 1543 | 47.4 / 62.2 | 52.7 / 68.1 | 102.4 / 129.6 | 0 (0.0%) | |
| alice_p1 | today | 2132 | 40.4 / 52.7 | 31.4 / 41.0 | 74.0 / 95.0 | 0 (0.0%) | |
| admin_p3 | today | 13661 | 4.0 / 5.5 | 5.5 / 7.5 | 11.3 / 15.4 | 0 (0.0%) | |
| alice_p3 | today | 5549 | 7.5 / 10.1 | 18.7 / 25.4 | 28.2 / 38.0 | 0 (0.0%) | |
| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1@F1 | today | 1168 | 47.8 / 64.5 | 53.0 / 170.9 | 119.5 / 229.5 | 352 (30.1%) | |
| alice_p1@F1 | today | 1963 | 43.3 / 62.2 | 33.6 / 49.5 | 78.7 / 112.6 | 0 (0.0%) | |
### admin_p1 (P1-P3)

value estimate (field $6, value 1): planner 3919 rows, actual 3955

#### admin_p1 probe: driven, 2.3 ms (planning 0.17 ms)

outer relation `rfv_num/rfv_num_value`; rfv_num node: estimate 3919 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=460.98..460.99 rows=1 width=8) (actual time=2.111..2.113 rows=1 loops=1)
  Buffers: shared hit=70
  ->  Limit  (cost=0.42..412.00 rows=3919 width=4) (actual time=0.040..1.781 rows=3955 loops=1)
        Buffers: shared hit=70
        ->  Result  (cost=0.42..412.00 rows=3919 width=4) (actual time=0.039..1.343 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=70
              ->  Index Only Scan using rfv_num_value on rfv_num  (cost=0.42..412.00 rows=3919 width=0) (actual time=0.031..0.747 rows=3955 loops=1)
                    Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                    Heap Fetches: 2
                    Buffers: shared hit=70
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning Time: 0.165 ms
Execution Time: 2.145 ms
```

probe 3955 < k = 8001: driven page and count (P2, P3)

#### admin_p1 page: other, 116.7 ms (planning 4.64 ms)

outer relation ``; rfv_num node: estimate 3919 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Limit  (cost=33043.72..33043.72 rows=1 width=337) (actual time=113.278..113.303 rows=51 loops=1)
  Buffers: shared hit=35039 read=1035
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..32920.90 rows=3919 width=438) (actual time=0.111..58.727 rows=3955 loops=1)
          Buffers: shared hit=14855 read=1035
          ->  Limit  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.031..2.713 rows=3955 loops=1)
                Buffers: shared hit=70
                ->  Result  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.030..2.117 rows=3955 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=70
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.028..1.268 rows=3955 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                            Heap Fetches: 2
                            Buffers: shared hit=70
          ->  Memoize  (cost=0.43..8.45 rows=1 width=438) (actual time=0.013..0.013 rows=1 loops=3955)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 3955  Evictions: 0  Overflows: 0  Memory Usage: 1562kB
                Buffers: shared hit=14785 read=1035
                ->  Limit  (cost=0.42..8.44 rows=1 width=438) (actual time=0.010..0.010 rows=1 loops=3955)
                      Buffers: shared hit=14785 read=1035
                      ->  Result  (cost=0.42..8.44 rows=1 width=438) (actual time=0.010..0.010 rows=1 loops=3955)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=14785 read=1035
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=438) (actual time=0.008..0.008 rows=1 loops=3955)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=14785 read=1035
  ->  Sort  (cost=122.82..122.83 rows=1 width=337) (actual time=113.276..113.292 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 67kB
        Buffers: shared hit=35039 read=1035
        ->  Result  (cost=0.73..122.81 rows=1 width=337) (actual time=0.153..109.503 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=35039 read=1035
              ->  Nested Loop Semi Join  (cost=0.73..122.80 rows=1 width=310) (actual time=0.139..105.593 rows=3955 loops=1)
                    Buffers: shared hit=35039 read=1035
                    ->  Nested Loop Left Join  (cost=0.30..114.33 rows=1 width=310) (actual time=0.131..88.397 rows=3955 loops=1)
                          Buffers: shared hit=23171 read=1035
                          ->  Nested Loop  (cost=0.15..106.15 rows=1 width=302) (actual time=0.125..78.929 rows=3955 loops=1)
                                Buffers: shared hit=22765 read=1035
                                ->  CTE Scan on s1294_drv r  (cost=0.00..97.98 rows=1 width=270) (actual time=0.115..66.873 rows=3955 loops=1)
                                      Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=14855 read=1035
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.002..0.002 rows=1 loops=3955)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=7910
                          ->  Result  (cost=0.15..8.17 rows=1 width=40) (actual time=0.002..0.002 rows=0 loops=3955)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=406
                                ->  Index Scan using groups_live_key on groups g  (cost=0.15..8.17 rows=1 width=40) (actual time=0.000..0.000 rows=0 loops=3955)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = r.assignment_group_id))
                                      Buffers: shared hit=406
                    ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.003..0.003 rows=1 loops=3955)
                          Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r.id))
                          Heap Fetches: 2
                          Buffers: shared hit=11868
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.868 ms
Execution Time: 113.684 ms
```

#### admin_p1 count: other, 17.5 ms (planning 0.63 ms)

outer relation ``; rfv_num node: estimate 3919 rows/loop, actual 1001.00 rows/loop x 1 loops

```
Aggregate  (cost=33027.35..33027.36 rows=1 width=8) (actual time=17.275..17.279 rows=1 loops=1)
  Buffers: shared hit=7030
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..32920.90 rows=3919 width=438) (actual time=0.076..11.527 rows=1001 loops=1)
          Buffers: shared hit=4025
          ->  Limit  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.042..0.654 rows=1001 loops=1)
                Buffers: shared hit=21
                ->  Result  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.041..0.488 rows=1001 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=21
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.038..0.295 rows=1001 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                            Heap Fetches: 1
                            Buffers: shared hit=21
          ->  Memoize  (cost=0.43..8.45 rows=1 width=438) (actual time=0.010..0.010 rows=1 loops=1001)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 1001  Evictions: 0  Overflows: 0  Memory Usage: 396kB
                Buffers: shared hit=4004
                ->  Limit  (cost=0.42..8.44 rows=1 width=438) (actual time=0.008..0.008 rows=1 loops=1001)
                      Buffers: shared hit=4004
                      ->  Result  (cost=0.42..8.44 rows=1 width=438) (actual time=0.007..0.007 rows=1 loops=1001)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=4004
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=438) (actual time=0.006..0.006 rows=1 loops=1001)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=4004
  ->  Limit  (cost=0.43..106.45 rows=1 width=4) (actual time=0.108..17.061 rows=1001 loops=1)
        Buffers: shared hit=7030
        ->  Result  (cost=0.43..106.45 rows=1 width=4) (actual time=0.107..16.873 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=7030
              ->  Nested Loop Semi Join  (cost=0.43..106.45 rows=1 width=0) (actual time=0.093..16.599 rows=1001 loops=1)
                    Buffers: shared hit=7030
                    ->  CTE Scan on s1294_drv r  (cost=0.00..97.98 rows=1 width=32) (actual time=0.080..13.106 rows=1001 loops=1)
                          Filter: ((entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                          Buffers: shared hit=4025
                    ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.003..0.003 rows=1 loops=1001)
                          Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r.id))
                          Heap Fetches: 1
                          Buffers: shared hit=3005
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.954 ms
Execution Time: 17.543 ms
```

### alice_p1 (P1-P3)

value estimate (field $7, value 1): planner 3919 rows, actual 3955

#### alice_p1 probe: driven, 2.3 ms (planning 0.15 ms)

outer relation `rfv_num/rfv_num_value`; rfv_num node: estimate 3919 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=460.98..460.99 rows=1 width=8) (actual time=2.722..2.724 rows=1 loops=1)
  Buffers: shared hit=70
  ->  Limit  (cost=0.42..412.00 rows=3919 width=4) (actual time=0.043..2.299 rows=3955 loops=1)
        Buffers: shared hit=70
        ->  Result  (cost=0.42..412.00 rows=3919 width=4) (actual time=0.041..1.820 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=70
              ->  Index Only Scan using rfv_num_value on rfv_num  (cost=0.42..412.00 rows=3919 width=0) (actual time=0.033..1.069 rows=3955 loops=1)
                    Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                    Heap Fetches: 2
                    Buffers: shared hit=70
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning Time: 0.219 ms
Execution Time: 2.787 ms
```

probe 3955 < k = 8001: driven page and count (P2, P3)

#### alice_p1 page: other, 51.0 ms (planning 1.96 ms)

outer relation ``; rfv_num node: estimate 3919 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Nested Loop  (cost=33304.32..33325.79 rows=1 width=345) (actual time=44.429..44.819 rows=51 loops=1)
  Buffers: shared hit=16704
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..32920.90 rows=3919 width=438) (actual time=0.069..36.379 rows=3955 loops=1)
          Buffers: shared hit=15890
          ->  Limit  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.034..2.059 rows=3955 loops=1)
                Buffers: shared hit=70
                ->  Result  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.034..1.555 rows=3955 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=70
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.032..0.920 rows=3955 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                            Heap Fetches: 2
                            Buffers: shared hit=70
          ->  Memoize  (cost=0.43..8.45 rows=1 width=438) (actual time=0.008..0.008 rows=1 loops=3955)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 3955  Evictions: 0  Overflows: 0  Memory Usage: 1562kB
                Buffers: shared hit=15820
                ->  Limit  (cost=0.42..8.44 rows=1 width=438) (actual time=0.006..0.006 rows=1 loops=3955)
                      Buffers: shared hit=15820
                      ->  Result  (cost=0.42..8.44 rows=1 width=438) (actual time=0.006..0.006 rows=1 loops=3955)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=15820
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=438) (actual time=0.005..0.005 rows=1 loops=3955)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=15820
  ->  Nested Loop Left Join  (cost=383.26..391.37 rows=1 width=286) (actual time=44.409..44.660 rows=51 loops=1)
        Buffers: shared hit=16602
        ->  Subquery Scan on x  (cost=383.10..383.18 rows=1 width=278) (actual time=44.387..44.447 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=16500
              ->  Limit  (cost=383.10..383.11 rows=3 width=278) (actual time=44.381..44.400 rows=51 loops=1)
                    Buffers: shared hit=16500
                    ->  Sort  (cost=383.10..383.11 rows=3 width=278) (actual time=44.379..44.391 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Sort Method: quicksort  Memory: 50kB
                          Buffers: shared hit=16500
                          ->  Append  (cost=116.25..383.08 rows=3 width=278) (actual time=42.439..44.335 rows=51 loops=1)
                                Buffers: shared hit=16500
                                ->  Limit  (cost=116.25..116.26 rows=1 width=278) (actual time=42.437..42.454 rows=51 loops=1)
                                      Buffers: shared hit=16500
                                      ->  Sort  (cost=116.25..116.26 rows=1 width=278) (actual time=42.436..42.447 rows=51 loops=1)
                                            Sort Key: r.updated_at DESC, r.id DESC
                                            Sort Method: top-N heapsort  Memory: 71kB
                                            Buffers: shared hit=16500
                                            ->  Result  (cost=0.43..116.24 rows=1 width=278) (actual time=0.162..42.229 rows=203 loops=1)
                                                  One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                                  Buffers: shared hit=16500
                                                  ->  Nested Loop Semi Join  (cost=0.43..116.24 rows=1 width=270) (actual time=0.158..42.138 rows=203 loops=1)
                                                        Buffers: shared hit=16500
                                                        ->  CTE Scan on s1294_drv r  (cost=0.00..107.77 rows=1 width=270) (actual time=0.147..41.359 rows=203 loops=1)
                                                              Filter: ((assignment_group_id IS NOT NULL) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                              Rows Removed by Filter: 3752
                                                              Buffers: shared hit=15890
                                                        ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.003..0.003 rows=1 loops=203)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r.id))
                                                              Heap Fetches: 0
                                                              Buffers: shared hit=610
                                ->  Limit  (cost=126.05..126.06 rows=1 width=278) (actual time=0.904..0.906 rows=0 loops=1)
                                      ->  Sort  (cost=126.05..126.06 rows=1 width=278) (actual time=0.901..0.903 rows=0 loops=1)
                                            Sort Key: r_1.updated_at DESC, r_1.id DESC
                                            Sort Method: quicksort  Memory: 25kB
                                            ->  Result  (cost=0.43..126.04 rows=1 width=278) (actual time=0.889..0.891 rows=0 loops=1)
                                                  One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                                  ->  Nested Loop Semi Join  (cost=0.43..126.04 rows=1 width=270) (actual time=0.885..0.886 rows=0 loops=1)
                                                        ->  CTE Scan on s1294_drv r_1  (cost=0.00..117.57 rows=1 width=270) (actual time=0.885..0.885 rows=0 loops=1)
                                                              Filter: ((requester_id IS NOT NULL) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                              Rows Removed by Filter: 3955
                                                        ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                              Heap Fetches: 0
                                ->  Limit  (cost=140.75..140.75 rows=1 width=278) (actual time=0.962..0.964 rows=0 loops=1)
                                      ->  Sort  (cost=140.75..140.75 rows=1 width=278) (actual time=0.961..0.962 rows=0 loops=1)
                                            Sort Key: r_2.updated_at DESC, r_2.id DESC
                                            Sort Method: quicksort  Memory: 25kB
                                            ->  Result  (cost=0.43..140.74 rows=1 width=278) (actual time=0.953..0.954 rows=0 loops=1)
                                                  One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                                  ->  Nested Loop Semi Join  (cost=0.43..140.74 rows=1 width=270) (actual time=0.949..0.950 rows=0 loops=1)
                                                        ->  CTE Scan on s1294_drv r_2  (cost=0.00..132.27 rows=1 width=270) (actual time=0.948..0.948 rows=0 loops=1)
                                                              Filter: ((requester_id IS NOT NULL) AND (state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                              Rows Removed by Filter: 3955
                                                        ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                              Heap Fetches: 0
        ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.003..0.003 rows=1 loops=51)
              Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
              Buffers: shared hit=102
  ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.16..8.18 rows=1 width=64) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.entity_definition_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 1.462 ms
Execution Time: 45.147 ms
```

#### alice_p1 count: other, 38.7 ms (planning 0.83 ms)

outer relation ``; rfv_num node: estimate 3919 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=33304.03..33304.04 rows=1 width=8) (actual time=36.076..36.086 rows=1 loops=1)
  Buffers: shared hit=16500
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..32920.90 rows=3919 width=438) (actual time=0.044..29.318 rows=3955 loops=1)
          Buffers: shared hit=15890
          ->  Limit  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.023..1.748 rows=3955 loops=1)
                Buffers: shared hit=70
                ->  Result  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.023..1.331 rows=3955 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=70
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.021..0.763 rows=3955 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                            Heap Fetches: 2
                            Buffers: shared hit=70
          ->  Memoize  (cost=0.43..8.45 rows=1 width=438) (actual time=0.006..0.006 rows=1 loops=3955)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 3955  Evictions: 0  Overflows: 0  Memory Usage: 1562kB
                Buffers: shared hit=15820
                ->  Limit  (cost=0.42..8.44 rows=1 width=438) (actual time=0.005..0.005 rows=1 loops=3955)
                      Buffers: shared hit=15820
                      ->  Result  (cost=0.42..8.44 rows=1 width=438) (actual time=0.005..0.005 rows=1 loops=3955)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=15820
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=438) (actual time=0.003..0.003 rows=1 loops=3955)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=15820
  ->  Limit  (cost=0.43..383.09 rows=3 width=4) (actual time=0.135..36.038 rows=203 loops=1)
        Buffers: shared hit=16500
        ->  Result  (cost=0.43..383.09 rows=3 width=4) (actual time=0.134..36.006 rows=203 loops=1)
              Buffers: shared hit=16500
              ->  Append  (cost=0.43..383.06 rows=3 width=0) (actual time=0.134..35.962 rows=203 loops=1)
                    Buffers: shared hit=16500
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.43..116.25 rows=1 width=0) (actual time=0.134..34.286 rows=203 loops=1)
                          Buffers: shared hit=16500
                          ->  Limit  (cost=0.43..116.24 rows=1 width=4) (actual time=0.133..34.244 rows=203 loops=1)
                                Buffers: shared hit=16500
                                ->  Result  (cost=0.43..116.24 rows=1 width=4) (actual time=0.133..34.213 rows=203 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=16500
                                      ->  Nested Loop Semi Join  (cost=0.43..116.24 rows=1 width=0) (actual time=0.127..34.163 rows=203 loops=1)
                                            Buffers: shared hit=16500
                                            ->  CTE Scan on s1294_drv r  (cost=0.00..107.77 rows=1 width=32) (actual time=0.120..33.553 rows=203 loops=1)
                                                  Filter: ((assignment_group_id IS NOT NULL) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                  Rows Removed by Filter: 3752
                                                  Buffers: shared hit=15890
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.002..0.002 rows=1 loops=203)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=610
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.43..126.05 rows=1 width=0) (actual time=0.824..0.825 rows=0 loops=1)
                          ->  Limit  (cost=0.43..126.04 rows=1 width=4) (actual time=0.823..0.824 rows=0 loops=1)
                                ->  Result  (cost=0.43..126.04 rows=1 width=4) (actual time=0.822..0.823 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.43..126.04 rows=1 width=0) (actual time=0.819..0.820 rows=0 loops=1)
                                            ->  CTE Scan on s1294_drv r_1  (cost=0.00..117.57 rows=1 width=32) (actual time=0.818..0.818 rows=0 loops=1)
                                                  Filter: ((requester_id IS NOT NULL) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                  Rows Removed by Filter: 3955
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.43..140.75 rows=1 width=0) (actual time=0.810..0.811 rows=0 loops=1)
                          ->  Limit  (cost=0.43..140.74 rows=1 width=4) (actual time=0.809..0.810 rows=0 loops=1)
                                ->  Result  (cost=0.43..140.74 rows=1 width=4) (actual time=0.808..0.809 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.43..140.74 rows=1 width=0) (actual time=0.804..0.804 rows=0 loops=1)
                                            ->  CTE Scan on s1294_drv r_2  (cost=0.00..132.27 rows=1 width=32) (actual time=0.803..0.803 rows=0 loops=1)
                                                  Filter: ((requester_id IS NOT NULL) AND (state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                  Rows Removed by Filter: 3955
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.797 ms
Execution Time: 36.280 ms
```

### admin_p3 (P1-P3)

value estimate (field $6, value 3): planner 192427 rows, actual 192270

#### admin_p3 probe: driven, 5.1 ms (planning 0.12 ms)

outer relation `rfv_num/`; rfv_num node: estimate 192427 rows/loop, actual 8001.00 rows/loop x 1 loops

```
Aggregate  (cost=586.92..586.93 rows=1 width=8) (actual time=5.004..5.005 rows=1 loops=1)
  Buffers: shared hit=14 read=177
  ->  Limit  (cost=0.01..486.91 rows=8001 width=4) (actual time=0.012..4.409 rows=8001 loops=1)
        Buffers: shared hit=14 read=177
        ->  Result  (cost=0.01..11709.99 rows=192427 width=4) (actual time=0.012..3.700 rows=8001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=14 read=177
              ->  Seq Scan on rfv_num  (cost=0.01..11709.99 rows=192427 width=0) (actual time=0.007..2.682 rows=8001 loops=1)
                    Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision))
                    Rows Removed by Filter: 8756
                    Buffers: shared hit=14 read=177
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning Time: 0.105 ms
Execution Time: 5.025 ms
```

probe 8001 >= k = 8001: today's page and count

#### admin_p3 page: walked, 1.3 ms (planning 0.89 ms)

outer relation `records/records_list_updated`; rfv_num node: estimate 1 rows/loop, actual 0.00 rows/loop x 106 loops

```
Limit  (cost=5.19..84.05 rows=51 width=409) (actual time=0.128..0.576 rows=51 loops=1)
  Buffers: shared hit=333
  ->  Result  (cost=5.19..297536.88 rows=192427 width=409) (actual time=0.127..0.567 rows=51 loops=1)
        One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
        Buffers: shared hit=333
        ->  Nested Loop Left Join  (cost=5.19..296093.68 rows=192427 width=382) (actual time=0.119..0.533 rows=51 loops=1)
              Join Filter: (g.id = r.assignment_group_id)
              Rows Removed by Join Filter: 203
              Buffers: shared hit=333
              ->  Nested Loop  (cost=0.99..287424.26 rows=192427 width=374) (actual time=0.105..0.465 rows=51 loops=1)
                    Buffers: shared hit=331
                    ->  Nested Loop Semi Join  (cost=0.84..285010.75 rows=192427 width=342) (actual time=0.097..0.431 rows=51 loops=1)
                          Buffers: shared hit=329
                          ->  Index Scan using records_list_updated on records r  (cost=0.42..76013.42 rows=400056 width=342) (actual time=0.015..0.068 rows=106 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                Buffers: shared hit=10
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..0.52 rows=1 width=32) (actual time=0.003..0.003 rows=0 loops=106)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                Heap Fetches: 0
                                Buffers: shared hit=319
                    ->  Materialize  (cost=0.15..8.17 rows=1 width=64) (actual time=0.000..0.000 rows=1 loops=51)
                          Buffers: shared hit=2
                          ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.004..0.005 rows=1 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                Buffers: shared hit=2
              ->  Materialize  (cost=4.19..11.31 rows=3 width=40) (actual time=0.000..0.001 rows=4 loops=51)
                    Buffers: shared hit=2
                    ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.009..0.010 rows=4 loops=1)
                          One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                          Buffers: shared hit=2
                          ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.007..0.007 rows=4 loops=1)
                                Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Heap Blocks: exact=1
                                Buffers: shared hit=2
                                ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.004..0.004 rows=4 loops=1)
                                      Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.756 ms
Execution Time: 0.635 ms
```

#### admin_p3 count: walked, 6.3 ms (planning 0.33 ms)

outer relation `records/records_pkey`; rfv_num node: estimate 192427 rows/loop, actual 1001.00 rows/loop x 1 loops

```
Aggregate  (cost=515.95..515.96 rows=1 width=8) (actual time=2.700..2.702 rows=1 loops=1)
  Buffers: shared hit=2116
  ->  Limit  (cost=91.74..503.43 rows=1001 width=4) (actual time=0.030..2.603 rows=1001 loops=1)
        Buffers: shared hit=2116
        ->  Result  (cost=91.74..79232.95 rows=192427 width=4) (actual time=0.028..2.512 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=2116
              ->  Merge Semi Join  (cost=91.74..79232.95 rows=192427 width=0) (actual time=0.025..2.386 rows=1001 loops=1)
                    Merge Cond: (r.id = v.record_id)
                    Buffers: shared hit=2116
                    ->  Index Scan using records_pkey on records r  (cost=0.42..58425.42 rows=400056 width=32) (actual time=0.012..1.748 rows=2076 loops=1)
                          Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                          Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                          Buffers: shared hit=2094
                    ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..17699.12 rows=192427 width=32) (actual time=0.011..0.166 rows=1001 loops=1)
                          Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision))
                          Heap Fetches: 21
                          Buffers: shared hit=22
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.330 ms
Execution Time: 2.734 ms
```

### alice_p3 (P1-P3)

value estimate (field $7, value 3): planner 192427 rows, actual 192270

#### alice_p3 probe: driven, 5.0 ms (planning 0.11 ms)

outer relation `rfv_num/`; rfv_num node: estimate 192427 rows/loop, actual 8001.00 rows/loop x 1 loops

```
Aggregate  (cost=586.92..586.93 rows=1 width=8) (actual time=4.435..4.436 rows=1 loops=1)
  Buffers: shared hit=11 read=177
  ->  Limit  (cost=0.01..486.91 rows=8001 width=4) (actual time=0.013..3.925 rows=8001 loops=1)
        Buffers: shared hit=11 read=177
        ->  Result  (cost=0.01..11709.99 rows=192427 width=4) (actual time=0.012..3.292 rows=8001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=11 read=177
              ->  Seq Scan on rfv_num  (cost=0.01..11709.99 rows=192427 width=0) (actual time=0.007..2.410 rows=8001 loops=1)
                    Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision))
                    Rows Removed by Filter: 8493
                    Buffers: shared hit=11 read=177
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning Time: 0.098 ms
Execution Time: 4.457 ms
```

probe 8001 >= k = 8001: today's page and count

#### alice_p3 page: walked, 1.3 ms (planning 1.50 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 1 rows/loop, actual 0.00 rows/loop x 115 loops

```
Nested Loop Left Join  (cost=2.91..669.39 rows=1 width=417) (actual time=0.085..0.833 rows=51 loops=1)
  Buffers: shared hit=624
  ->  Nested Loop  (cost=2.75..661.19 rows=1 width=382) (actual time=0.076..0.725 rows=51 loops=1)
        Buffers: shared hit=522
        ->  Subquery Scan on x  (cost=2.60..647.66 rows=1 width=350) (actual time=0.070..0.602 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=420
              ->  Limit  (cost=2.60..646.52 rows=51 width=350) (actual time=0.068..0.567 rows=51 loops=1)
                    Buffers: shared hit=420
                    ->  Merge Append  (cost=2.60..671.77 rows=53 width=350) (actual time=0.067..0.560 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=420
                          ->  Limit  (cost=0.86..641.72 rows=51 width=350) (actual time=0.056..0.539 rows=51 loops=1)
                                Buffers: shared hit=414
                                ->  Result  (cost=0.86..6384.31 rows=508 width=350) (actual time=0.056..0.533 rows=51 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=414
                                      ->  Nested Loop Semi Join  (cost=0.86..6384.31 rows=508 width=342) (actual time=0.053..0.518 rows=51 loops=1)
                                            Buffers: shared hit=414
                                            ->  Index Scan using records_list_group on records r  (cost=0.42..1928.72 rows=1057 width=342) (actual time=0.017..0.118 rows=115 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=68
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..4.21 rows=1 width=32) (actual time=0.003..0.003 rows=0 loops=115)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=346
                          ->  Limit  (cost=0.86..14.67 rows=1 width=350) (actual time=0.008..0.008 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=350) (actual time=0.007..0.008 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=342) (actual time=0.006..0.007 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=342) (actual time=0.006..0.006 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..14.67 rows=1 width=350) (actual time=0.003..0.004 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=350) (actual time=0.003..0.004 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=342) (actual time=0.002..0.003 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.20 rows=1 width=342) (actual time=0.002..0.002 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.16..8.18 rows=1 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.entity_definition_id))
              Buffers: shared hit=102
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.551 ms
Execution Time: 0.934 ms
```

#### alice_p3 count: walked, 13.6 ms (planning 0.93 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 1 rows/loop, actual 0.00 rows/loop x 2020 loops

```
Aggregate  (cost=6432.78..6432.79 rows=1 width=8) (actual time=7.646..7.652 rows=1 loops=1)
  Buffers: shared hit=7258
  ->  Limit  (cost=0.86..6426.41 rows=510 width=4) (actual time=0.053..7.540 rows=1001 loops=1)
        Buffers: shared hit=7258
        ->  Result  (cost=0.86..6426.41 rows=510 width=4) (actual time=0.052..7.422 rows=1001 loops=1)
              Buffers: shared hit=7258
              ->  Append  (cost=0.86..6421.31 rows=510 width=0) (actual time=0.052..7.279 rows=1001 loops=1)
                    Buffers: shared hit=7258
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.86..6389.39 rows=508 width=0) (actual time=0.051..7.160 rows=1001 loops=1)
                          Buffers: shared hit=7258
                          ->  Limit  (cost=0.86..6384.31 rows=508 width=4) (actual time=0.051..7.025 rows=1001 loops=1)
                                Buffers: shared hit=7258
                                ->  Result  (cost=0.86..6384.31 rows=508 width=4) (actual time=0.050..6.904 rows=1001 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=7258
                                      ->  Nested Loop Semi Join  (cost=0.86..6384.31 rows=508 width=0) (actual time=0.045..6.776 rows=1001 loops=1)
                                            Buffers: shared hit=7258
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1928.72 rows=1057 width=32) (actual time=0.018..1.240 rows=2020 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 2020
                                                  Buffers: shared hit=1196
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..4.21 rows=1 width=32) (actual time=0.002..0.002 rows=0 loops=2020)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 1
                                                  Buffers: shared hit=6062
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..14.68 rows=1 width=0) (never executed)
                          ->  Limit  (cost=0.86..14.67 rows=1 width=4) (never executed)
                                ->  Result  (cost=0.86..14.67 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..14.68 rows=1 width=0) (never executed)
                          ->  Limit  (cost=0.86..14.67 rows=1 width=4) (never executed)
                                ->  Result  (cost=0.86..14.67 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.20 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 1.034 ms
Execution Time: 7.719 ms
```

### admin_p1@F1 (P1-P3)

value estimate (field $6, value 101): planner 3919 rows, actual 4000

#### admin_p1@F1 probe: driven, 3.0 ms (planning 0.16 ms)

outer relation `rfv_num/rfv_num_value`; rfv_num node: estimate 3919 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Aggregate  (cost=460.98..460.99 rows=1 width=8) (actual time=2.884..2.885 rows=1 loops=1)
  Buffers: shared hit=3952
  ->  Limit  (cost=0.42..412.00 rows=3919 width=4) (actual time=0.066..2.597 rows=4000 loops=1)
        Buffers: shared hit=3952
        ->  Result  (cost=0.42..412.00 rows=3919 width=4) (actual time=0.065..2.224 rows=4000 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=3952
              ->  Index Only Scan using rfv_num_value on rfv_num  (cost=0.42..412.00 rows=3919 width=0) (actual time=0.059..1.703 rows=4000 loops=1)
                    Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                    Heap Fetches: 4000
                    Buffers: shared hit=3952
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning Time: 0.133 ms
Execution Time: 2.914 ms
```

probe 4000 < k = 8001: driven page and count (P2, P3)

#### admin_p1@F1 page: other, 87.1 ms (planning 3.90 ms)

outer relation ``; rfv_num node: estimate 3919 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Limit  (cost=33043.72..33043.72 rows=1 width=337) (actual time=65.970..65.987 rows=51 loops=1)
  Buffers: shared hit=44381
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..32920.90 rows=3919 width=438) (actual time=0.047..31.062 rows=4000 loops=1)
          Buffers: shared hit=19952
          ->  Limit  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.028..3.348 rows=4000 loops=1)
                Buffers: shared hit=3952
                ->  Result  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.027..2.920 rows=4000 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=3952
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.026..2.293 rows=4000 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                            Heap Fetches: 4000
                            Buffers: shared hit=3952
          ->  Memoize  (cost=0.43..8.45 rows=1 width=438) (actual time=0.006..0.006 rows=1 loops=4000)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 4000  Evictions: 0  Overflows: 0  Memory Usage: 1582kB
                Buffers: shared hit=16000
                ->  Limit  (cost=0.42..8.44 rows=1 width=438) (actual time=0.004..0.005 rows=1 loops=4000)
                      Buffers: shared hit=16000
                      ->  Result  (cost=0.42..8.44 rows=1 width=438) (actual time=0.004..0.004 rows=1 loops=4000)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=16000
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=438) (actual time=0.003..0.003 rows=1 loops=4000)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=16000
  ->  Sort  (cost=122.82..122.83 rows=1 width=337) (actual time=65.969..65.979 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 66kB
        Buffers: shared hit=44381
        ->  Result  (cost=0.73..122.81 rows=1 width=337) (actual time=0.088..63.525 rows=4000 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=44381
              ->  Nested Loop Semi Join  (cost=0.73..122.80 rows=1 width=310) (actual time=0.077..61.064 rows=4000 loops=1)
                    Buffers: shared hit=44381
                    ->  Nested Loop Left Join  (cost=0.30..114.33 rows=1 width=310) (actual time=0.060..49.374 rows=4000 loops=1)
                          Buffers: shared hit=28380
                          ->  Nested Loop  (cost=0.15..106.15 rows=1 width=302) (actual time=0.056..43.188 rows=4000 loops=1)
                                Buffers: shared hit=27952
                                ->  CTE Scan on s1294_drv r  (cost=0.00..97.98 rows=1 width=270) (actual time=0.050..36.243 rows=4000 loops=1)
                                      Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=19952
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.001..0.001 rows=1 loops=4000)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=8000
                          ->  Result  (cost=0.15..8.17 rows=1 width=40) (actual time=0.001..0.001 rows=0 loops=4000)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=428
                                ->  Index Scan using groups_live_key on groups g  (cost=0.15..8.17 rows=1 width=40) (actual time=0.000..0.000 rows=0 loops=4000)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = r.assignment_group_id))
                                      Buffers: shared hit=428
                    ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.002..0.002 rows=1 loops=4000)
                          Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r.id))
                          Heap Fetches: 4000
                          Buffers: shared hit=16001
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.730 ms
Execution Time: 66.296 ms
```

#### admin_p1@F1 count: other, 11.9 ms (planning 0.44 ms)

outer relation ``; rfv_num node: estimate 3919 rows/loop, actual 1001.00 rows/loop x 1 loops

```
Aggregate  (cost=33027.35..33027.36 rows=1 width=8) (actual time=11.015..11.019 rows=1 loops=1)
  Buffers: shared hit=9005
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..32920.90 rows=3919 width=438) (actual time=0.041..6.920 rows=1001 loops=1)
          Buffers: shared hit=5000
          ->  Limit  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.023..0.827 rows=1001 loops=1)
                Buffers: shared hit=996
                ->  Result  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.023..0.730 rows=1001 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=996
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.022..0.580 rows=1001 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                            Heap Fetches: 1001
                            Buffers: shared hit=996
          ->  Memoize  (cost=0.43..8.45 rows=1 width=438) (actual time=0.005..0.005 rows=1 loops=1001)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 1001  Evictions: 0  Overflows: 0  Memory Usage: 396kB
                Buffers: shared hit=4004
                ->  Limit  (cost=0.42..8.44 rows=1 width=438) (actual time=0.004..0.004 rows=1 loops=1001)
                      Buffers: shared hit=4004
                      ->  Result  (cost=0.42..8.44 rows=1 width=438) (actual time=0.004..0.004 rows=1 loops=1001)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=4004
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=438) (actual time=0.003..0.003 rows=1 loops=1001)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=4004
  ->  Limit  (cost=0.43..106.45 rows=1 width=4) (actual time=0.054..10.867 rows=1001 loops=1)
        Buffers: shared hit=9005
        ->  Result  (cost=0.43..106.45 rows=1 width=4) (actual time=0.053..10.725 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=9005
              ->  Nested Loop Semi Join  (cost=0.43..106.45 rows=1 width=0) (actual time=0.048..10.536 rows=1001 loops=1)
                    Buffers: shared hit=9005
                    ->  CTE Scan on s1294_drv r  (cost=0.00..97.98 rows=1 width=32) (actual time=0.044..7.941 rows=1001 loops=1)
                          Filter: ((entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                          Buffers: shared hit=5000
                    ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.002..0.002 rows=1 loops=1001)
                          Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r.id))
                          Heap Fetches: 1001
                          Buffers: shared hit=4005
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.449 ms
Execution Time: 11.148 ms
```

### alice_p1@F1 (P1-P3)

value estimate (field $7, value 101): planner 3919 rows, actual 4000

#### alice_p1@F1 probe: driven, 3.1 ms (planning 0.14 ms)

outer relation `rfv_num/rfv_num_value`; rfv_num node: estimate 3919 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Aggregate  (cost=460.98..460.99 rows=1 width=8) (actual time=2.676..2.677 rows=1 loops=1)
  Buffers: shared hit=3952
  ->  Limit  (cost=0.42..412.00 rows=3919 width=4) (actual time=0.027..2.381 rows=4000 loops=1)
        Buffers: shared hit=3952
        ->  Result  (cost=0.42..412.00 rows=3919 width=4) (actual time=0.027..2.023 rows=4000 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=3952
              ->  Index Only Scan using rfv_num_value on rfv_num  (cost=0.42..412.00 rows=3919 width=0) (actual time=0.022..1.524 rows=4000 loops=1)
                    Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                    Heap Fetches: 4000
                    Buffers: shared hit=3952
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning Time: 0.123 ms
Execution Time: 2.703 ms
```

probe 4000 < k = 8001: driven page and count (P2, P3)

#### alice_p1@F1 page: other, 38.8 ms (planning 1.45 ms)

outer relation ``; rfv_num node: estimate 3919 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Nested Loop  (cost=33304.32..33325.79 rows=1 width=345) (actual time=32.531..32.777 rows=51 loops=1)
  Buffers: shared hit=21013
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..32920.90 rows=3919 width=438) (actual time=0.047..26.313 rows=4000 loops=1)
          Buffers: shared hit=19952
          ->  Limit  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.023..2.975 rows=4000 loops=1)
                Buffers: shared hit=3952
                ->  Result  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.022..2.587 rows=4000 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=3952
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.021..2.025 rows=4000 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                            Heap Fetches: 4000
                            Buffers: shared hit=3952
          ->  Memoize  (cost=0.43..8.45 rows=1 width=438) (actual time=0.005..0.005 rows=1 loops=4000)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 4000  Evictions: 0  Overflows: 0  Memory Usage: 1582kB
                Buffers: shared hit=16000
                ->  Limit  (cost=0.42..8.44 rows=1 width=438) (actual time=0.004..0.004 rows=1 loops=4000)
                      Buffers: shared hit=16000
                      ->  Result  (cost=0.42..8.44 rows=1 width=438) (actual time=0.004..0.004 rows=1 loops=4000)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=16000
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=438) (actual time=0.003..0.003 rows=1 loops=4000)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=16000
  ->  Nested Loop Left Join  (cost=383.26..391.37 rows=1 width=286) (actual time=32.515..32.654 rows=51 loops=1)
        Buffers: shared hit=20911
        ->  Subquery Scan on x  (cost=383.10..383.18 rows=1 width=278) (actual time=32.503..32.550 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=20809
              ->  Limit  (cost=383.10..383.11 rows=3 width=278) (actual time=32.500..32.515 rows=51 loops=1)
                    Buffers: shared hit=20809
                    ->  Sort  (cost=383.10..383.11 rows=3 width=278) (actual time=32.499..32.509 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Sort Method: quicksort  Memory: 50kB
                          Buffers: shared hit=20809
                          ->  Append  (cost=116.25..383.08 rows=3 width=278) (actual time=30.983..32.478 rows=51 loops=1)
                                Buffers: shared hit=20809
                                ->  Limit  (cost=116.25..116.26 rows=1 width=278) (actual time=30.982..30.996 rows=51 loops=1)
                                      Buffers: shared hit=20809
                                      ->  Sort  (cost=116.25..116.26 rows=1 width=278) (actual time=30.982..30.991 rows=51 loops=1)
                                            Sort Key: r.updated_at DESC, r.id DESC
                                            Sort Method: top-N heapsort  Memory: 66kB
                                            Buffers: shared hit=20809
                                            ->  Result  (cost=0.43..116.24 rows=1 width=278) (actual time=0.140..30.818 rows=214 loops=1)
                                                  One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                                  Buffers: shared hit=20809
                                                  ->  Nested Loop Semi Join  (cost=0.43..116.24 rows=1 width=270) (actual time=0.137..30.744 rows=214 loops=1)
                                                        Buffers: shared hit=20809
                                                        ->  CTE Scan on s1294_drv r  (cost=0.00..107.77 rows=1 width=270) (actual time=0.127..30.080 rows=214 loops=1)
                                                              Filter: ((assignment_group_id IS NOT NULL) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                              Rows Removed by Filter: 3786
                                                              Buffers: shared hit=19952
                                                        ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.002..0.002 rows=1 loops=214)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r.id))
                                                              Heap Fetches: 214
                                                              Buffers: shared hit=857
                                ->  Limit  (cost=126.05..126.06 rows=1 width=278) (actual time=0.744..0.746 rows=0 loops=1)
                                      ->  Sort  (cost=126.05..126.06 rows=1 width=278) (actual time=0.743..0.745 rows=0 loops=1)
                                            Sort Key: r_1.updated_at DESC, r_1.id DESC
                                            Sort Method: quicksort  Memory: 25kB
                                            ->  Result  (cost=0.43..126.04 rows=1 width=278) (actual time=0.736..0.737 rows=0 loops=1)
                                                  One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                                  ->  Nested Loop Semi Join  (cost=0.43..126.04 rows=1 width=270) (actual time=0.733..0.734 rows=0 loops=1)
                                                        ->  CTE Scan on s1294_drv r_1  (cost=0.00..117.57 rows=1 width=270) (actual time=0.732..0.733 rows=0 loops=1)
                                                              Filter: ((requester_id IS NOT NULL) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                              Rows Removed by Filter: 4000
                                                        ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_1.id))
                                                              Heap Fetches: 0
                                ->  Limit  (cost=140.75..140.75 rows=1 width=278) (actual time=0.727..0.728 rows=0 loops=1)
                                      ->  Sort  (cost=140.75..140.75 rows=1 width=278) (actual time=0.726..0.727 rows=0 loops=1)
                                            Sort Key: r_2.updated_at DESC, r_2.id DESC
                                            Sort Method: quicksort  Memory: 25kB
                                            ->  Result  (cost=0.43..140.74 rows=1 width=278) (actual time=0.719..0.719 rows=0 loops=1)
                                                  One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                                  ->  Nested Loop Semi Join  (cost=0.43..140.74 rows=1 width=270) (actual time=0.715..0.716 rows=0 loops=1)
                                                        ->  CTE Scan on s1294_drv r_2  (cost=0.00..132.27 rows=1 width=270) (actual time=0.715..0.715 rows=0 loops=1)
                                                              Filter: ((requester_id IS NOT NULL) AND (state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                              Rows Removed by Filter: 4000
                                                        ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_2.id))
                                                              Heap Fetches: 0
        ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
              Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
              Buffers: shared hit=102
  ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.16..8.18 rows=1 width=64) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.entity_definition_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 1.181 ms
Execution Time: 33.009 ms
```

#### alice_p1@F1 count: other, 31.7 ms (planning 0.70 ms)

outer relation ``; rfv_num node: estimate 3919 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Aggregate  (cost=33304.03..33304.04 rows=1 width=8) (actual time=31.059..31.068 rows=1 loops=1)
  Buffers: shared hit=20809
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..32920.90 rows=3919 width=438) (actual time=0.042..25.121 rows=4000 loops=1)
          Buffers: shared hit=19952
          ->  Limit  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.024..2.813 rows=4000 loops=1)
                Buffers: shared hit=3952
                ->  Result  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.024..2.461 rows=4000 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=3952
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..412.00 rows=3919 width=16) (actual time=0.022..1.948 rows=4000 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                            Heap Fetches: 4000
                            Buffers: shared hit=3952
          ->  Memoize  (cost=0.43..8.45 rows=1 width=438) (actual time=0.005..0.005 rows=1 loops=4000)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 4000  Evictions: 0  Overflows: 0  Memory Usage: 1582kB
                Buffers: shared hit=16000
                ->  Limit  (cost=0.42..8.44 rows=1 width=438) (actual time=0.004..0.004 rows=1 loops=4000)
                      Buffers: shared hit=16000
                      ->  Result  (cost=0.42..8.44 rows=1 width=438) (actual time=0.004..0.004 rows=1 loops=4000)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=16000
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=438) (actual time=0.003..0.003 rows=1 loops=4000)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=16000
  ->  Limit  (cost=0.43..383.09 rows=3 width=4) (actual time=0.138..31.024 rows=214 loops=1)
        Buffers: shared hit=20809
        ->  Result  (cost=0.43..383.09 rows=3 width=4) (actual time=0.138..30.995 rows=214 loops=1)
              Buffers: shared hit=20809
              ->  Append  (cost=0.43..383.06 rows=3 width=0) (actual time=0.137..30.957 rows=214 loops=1)
                    Buffers: shared hit=20809
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.43..116.25 rows=1 width=0) (actual time=0.137..29.489 rows=214 loops=1)
                          Buffers: shared hit=20809
                          ->  Limit  (cost=0.43..116.24 rows=1 width=4) (actual time=0.136..29.453 rows=214 loops=1)
                                Buffers: shared hit=20809
                                ->  Result  (cost=0.43..116.24 rows=1 width=4) (actual time=0.136..29.425 rows=214 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=20809
                                      ->  Nested Loop Semi Join  (cost=0.43..116.24 rows=1 width=0) (actual time=0.131..29.379 rows=214 loops=1)
                                            Buffers: shared hit=20809
                                            ->  CTE Scan on s1294_drv r  (cost=0.00..107.77 rows=1 width=32) (actual time=0.125..28.794 rows=214 loops=1)
                                                  Filter: ((assignment_group_id IS NOT NULL) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                  Rows Removed by Filter: 3786
                                                  Buffers: shared hit=19952
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.002..0.002 rows=1 loops=214)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 214
                                                  Buffers: shared hit=857
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.43..126.05 rows=1 width=0) (actual time=0.727..0.729 rows=0 loops=1)
                          ->  Limit  (cost=0.43..126.04 rows=1 width=4) (actual time=0.727..0.728 rows=0 loops=1)
                                ->  Result  (cost=0.43..126.04 rows=1 width=4) (actual time=0.726..0.727 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.43..126.04 rows=1 width=0) (actual time=0.723..0.724 rows=0 loops=1)
                                            ->  CTE Scan on s1294_drv r_1  (cost=0.00..117.57 rows=1 width=32) (actual time=0.722..0.722 rows=0 loops=1)
                                                  Filter: ((requester_id IS NOT NULL) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                  Rows Removed by Filter: 4000
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.43..140.75 rows=1 width=0) (actual time=0.702..0.703 rows=0 loops=1)
                          ->  Limit  (cost=0.43..140.74 rows=1 width=4) (actual time=0.702..0.702 rows=0 loops=1)
                                ->  Result  (cost=0.43..140.74 rows=1 width=4) (actual time=0.700..0.701 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.43..140.74 rows=1 width=0) (actual time=0.695..0.696 rows=0 loops=1)
                                            ->  CTE Scan on s1294_drv r_2  (cost=0.00..132.27 rows=1 width=32) (actual time=0.695..0.695 rows=0 loops=1)
                                                  Filter: ((requester_id IS NOT NULL) AND (state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                  Rows Removed by Filter: 4000
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.644 ms
Execution Time: 31.243 ms
```

| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1 | P1-P3 | 1017 | 123.7 / 156.0 | 25.2 / 34.5 | 155.4 / 193.0 | 0 (0.0%) | probe 2.7 / 3.3, driven 1017 of 1017 |
| alice_p1 | P1-P3 | 1166 | 64.9 / 93.9 | 61.9 / 91.2 | 130.8 / 187.4 | 0 (0.0%) | probe 2.5 / 3.5, driven 1166 of 1166 |
| admin_p3 | P1-P3 | 9372 | 3.9 / 5.6 | 5.3 / 7.6 | 16.4 / 22.8 | 0 (0.0%) | probe 5.5 / 7.3, driven 0 of 9372 |
| alice_p3 | P1-P3 | 4780 | 7.2 / 9.8 | 17.9 / 23.9 | 32.9 / 42.1 | 0 (0.0%) | probe 5.8 / 7.3, driven 0 of 4780 |
| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1@F1 | P1-P3 | 1014 | 123.9 / 154.9 | 25.0 / 34.3 | 158.0 / 192.5 | 0 (0.0%) | probe 5.2 / 6.5, driven 1014 of 1014 |
| alice_p1@F1 | P1-P3 | 1089 | 69.6 / 90.7 | 67.3 / 87.0 | 145.0 / 183.7 | 0 (0.0%) | probe 5.4 / 6.9, driven 1089 of 1089 |

## B cycle 3 (2026-12-06T14:08:18Z)

```
 relname | n_live_tup |         last_analyze          |       last_autoanalyze       
---------+------------+-------------------------------+------------------------------
 records |     400056 | 2026-12-06 14:08:18.129815+00 | 
 rfv_num |     404056 | 2026-12-06 14:08:18.197584+00 | 2026-12-06 13:28:18.14131+00
(2 rows)

 attname  | n_distinct | correlation | n_mcv |                                     mcv                                     |                       mcf                       
----------+------------+-------------+-------+-----------------------------------------------------------------------------+-------------------------------------------------
 field_id |          2 |   0.9992001 |     2 | {01a24b81-7c66-760b-8308-6d6d18cb7536,4eb25920-9b91-48c2-81ae-f59d42c986c4} | {0.99986666,0.00013333333}
 value    |          5 |  0.49224928 |     5 | {4,3,1,101,2}                                                               | {0.4903,0.4798,0.010266666,0.0101333335,0.0095}
(2 rows)

  attname   | correlation 
------------+-------------
 updated_at |     -0.9998
(1 row)

  statistics_name  |                               most_common_vals                                |  most_common_freqs   
-------------------+-------------------------------------------------------------------------------+----------------------
 rfv_num_field_mcv | {{00000000-0000-4000-8000-0000000000a1,01a24b81-7c66-760b-8308-6d6d18cb7536}} | {0.9998666666666667}
(1 row)

```

### admin_p1

value estimate (field $6, value 1): planner 4148 rows, actual 3955

#### admin_p1 page: hash, 33.9 ms (planning 2.43 ms)

outer relation `entity_definitions/entity_definitions_pkey`; rfv_num node: estimate 4148 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Limit  (cost=746.72..746.85 rows=51 width=410) (actual time=27.920..27.941 rows=51 loops=1)
  Buffers: shared hit=15894
  ->  Sort  (cost=746.72..757.09 rows=4147 width=410) (actual time=27.919..27.934 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 66kB
        Buffers: shared hit=15894
        ->  Result  (cost=469.26..608.37 rows=4147 width=410) (actual time=1.730..25.535 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=15894
              ->  Hash Left Join  (cost=469.26..577.27 rows=4147 width=383) (actual time=1.720..23.354 rows=3955 loops=1)
                    Hash Cond: (r.assignment_group_id = g.id)
                    Buffers: shared hit=15894
                    ->  Nested Loop  (cost=457.92..555.02 rows=4147 width=375) (actual time=1.694..22.151 rows=3955 loops=1)
                          Buffers: shared hit=15892
                          ->  Nested Loop  (cost=457.49..548.47 rows=1 width=96) (actual time=1.680..3.358 rows=3955 loops=1)
                                Buffers: shared hit=72
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.010..0.013 rows=1 loops=1)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=2
                                ->  HashAggregate  (cost=457.35..498.83 rows=4148 width=32) (actual time=1.669..2.723 rows=3955 loops=1)
                                      Group Key: v.tenant_id, v.record_id
                                      Batches: 1  Memory Usage: 721kB
                                      Buffers: shared hit=70
                                      ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..436.61 rows=4148 width=32) (actual time=0.019..0.588 rows=3955 loops=1)
                                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                            Heap Fetches: 2
                                            Buffers: shared hit=70
                          ->  Index Scan using records_pkey on records r  (cost=0.42..6.43 rows=1 width=343) (actual time=0.004..0.004 rows=1 loops=3955)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v.record_id))
                                Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                                Buffers: shared hit=15820
                    ->  Hash  (cost=11.29..11.29 rows=3 width=40) (actual time=0.018..0.021 rows=4 loops=1)
                          Buckets: 1024  Batches: 1  Memory Usage: 9kB
                          Buffers: shared hit=2
                          ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.013..0.016 rows=4 loops=1)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=2
                                ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.007..0.010 rows=4 loops=1)
                                      Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Heap Blocks: exact=1
                                      Buffers: shared hit=2
                                      ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.004..0.004 rows=4 loops=1)
                                            Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.722 ms
Execution Time: 28.088 ms
```

#### admin_p1 count: hash, 40.1 ms (planning 0.38 ms)

outer relation `records/`; rfv_num node: estimate 4148 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=6131.82..6131.83 rows=1 width=8) (actual time=38.451..38.458 rows=1 loops=1)
  Buffers: shared hit=1404 read=2640
  ->  Limit  (cost=488.47..6119.31 rows=1001 width=4) (actual time=1.361..38.315 rows=1001 loops=1)
        Buffers: shared hit=1404 read=2640
        ->  Result  (cost=488.47..23816.24 rows=4147 width=4) (actual time=1.359..38.193 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=1404 read=2640
              ->  Hash Semi Join  (cost=488.47..23816.24 rows=4147 width=0) (actual time=1.353..38.029 rows=1001 loops=1)
                    Hash Cond: (r.id = v.record_id)
                    Buffers: shared hit=1404 read=2640
                    ->  Seq Scan on records r  (cost=0.00..22231.84 rows=399923 width=32) (actual time=0.009..25.251 rows=97492 loops=1)
                          Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                          Buffers: shared hit=1334 read=2640
                    ->  Hash  (cost=436.61..436.61 rows=4148 width=32) (actual time=1.325..1.328 rows=3955 loops=1)
                          Buckets: 8192  Batches: 1  Memory Usage: 312kB
                          Buffers: shared hit=70
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..436.61 rows=4148 width=32) (actual time=0.023..0.719 rows=3955 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                Heap Fetches: 2
                                Buffers: shared hit=70
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.371 ms
Execution Time: 38.507 ms
```

### alice_p1

value estimate (field $7, value 1): planner 4148 rows, actual 3955

#### alice_p1 page: walked, 47.4 ms (planning 2.04 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 4148 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Nested Loop Left Join  (cost=2445.72..2487.27 rows=1 width=418) (actual time=59.851..60.130 rows=51 loops=1)
  Buffers: shared hit=6977 read=5393 written=10
  ->  Nested Loop  (cost=2445.56..2479.07 rows=1 width=383) (actual time=59.834..60.013 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=6875 read=5393 written=10
        ->  Subquery Scan on x  (cost=2441.39..2469.52 rows=1 width=351) (actual time=59.809..59.872 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=6773 read=5393 written=10
              ->  Limit  (cost=2441.39..2469.22 rows=13 width=351) (actual time=59.806..59.836 rows=51 loops=1)
                    Buffers: shared hit=6773 read=5393 written=10
                    ->  Merge Append  (cost=2441.39..2469.22 rows=13 width=351) (actual time=59.804..59.828 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=6773 read=5393 written=10
                          ->  Limit  (cost=2439.65..2439.68 rows=11 width=351) (actual time=59.741..59.755 rows=51 loops=1)
                                Buffers: shared hit=6767 read=5393 written=10
                                ->  Sort  (cost=2439.65..2439.68 rows=11 width=351) (actual time=59.739..59.747 rows=51 loops=1)
                                      Sort Key: r.updated_at DESC, r.id DESC
                                      Sort Method: top-N heapsort  Memory: 50kB
                                      Buffers: shared hit=6767 read=5393 written=10
                                      ->  Result  (cost=488.89..2439.46 rows=11 width=351) (actual time=1.295..59.312 rows=203 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=6767 read=5393 written=10
                                            ->  Hash Semi Join  (cost=488.89..2439.46 rows=11 width=343) (actual time=1.291..59.123 rows=203 loops=1)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=6767 read=5393 written=10
                                                  ->  Index Scan using records_list_group on records r  (cost=0.42..1948.07 rows=1065 width=343) (actual time=0.019..50.997 rows=20137 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                        Buffers: shared hit=6697 read=5393 written=10
                                                  ->  Hash  (cost=436.61..436.61 rows=4148 width=32) (actual time=1.248..1.249 rows=3955 loops=1)
                                                        Buckets: 8192  Batches: 1  Memory Usage: 312kB
                                                        Buffers: shared hit=70
                                                        ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..436.61 rows=4148 width=32) (actual time=0.018..0.677 rows=3955 loops=1)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                              Heap Fetches: 2
                                                              Buffers: shared hit=70
                          ->  Limit  (cost=0.86..14.67 rows=1 width=351) (actual time=0.047..0.049 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=351) (actual time=0.045..0.046 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=343) (actual time=0.030..0.031 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=343) (actual time=0.029..0.029 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..14.68 rows=1 width=351) (actual time=0.013..0.014 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.68 rows=1 width=351) (actual time=0.012..0.013 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.68 rows=1 width=343) (actual time=0.009..0.009 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.21 rows=1 width=343) (actual time=0.008..0.008 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Bitmap Heap Scan on entity_definitions d  (cost=4.17..9.53 rows=2 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Recheck Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Heap Blocks: exact=51
              Buffers: shared hit=102
              ->  Bitmap Index Scan on entity_definitions_number_prefix_key  (cost=0.00..4.17 rows=2 width=0) (actual time=0.001..0.001 rows=3 loops=51)
                    Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
                    Buffers: shared hit=51
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.558 ms
Execution Time: 60.370 ms
```

#### alice_p1 count: hash, 23.9 ms (planning 1.88 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 4148 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=2469.30..2469.31 rows=1 width=8) (actual time=24.794..24.807 rows=1 loops=1)
  Buffers: shared hit=12167
  ->  Limit  (cost=488.89..2469.14 rows=13 width=4) (actual time=1.541..24.748 rows=203 loops=1)
        Buffers: shared hit=12167
        ->  Result  (cost=488.89..2469.14 rows=13 width=4) (actual time=1.539..24.709 rows=203 loops=1)
              Buffers: shared hit=12167
              ->  Append  (cost=488.89..2469.01 rows=13 width=0) (actual time=1.539..24.657 rows=203 loops=1)
                    Buffers: shared hit=12167
                    ->  Subquery Scan on "*SELECT* 1"  (cost=488.89..2439.57 rows=11 width=0) (actual time=1.537..24.547 rows=203 loops=1)
                          Buffers: shared hit=12161
                          ->  Limit  (cost=488.89..2439.46 rows=11 width=4) (actual time=1.536..24.499 rows=203 loops=1)
                                Buffers: shared hit=12161
                                ->  Result  (cost=488.89..2439.46 rows=11 width=4) (actual time=1.535..24.462 rows=203 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=12161
                                      ->  Hash Semi Join  (cost=488.89..2439.46 rows=11 width=0) (actual time=1.527..24.402 rows=203 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=12161
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1948.07 rows=1065 width=32) (actual time=0.026..18.819 rows=20137 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 20137
                                                  Buffers: shared hit=12091
                                            ->  Hash  (cost=436.61..436.61 rows=4148 width=32) (actual time=1.472..1.473 rows=3955 loops=1)
                                                  Buckets: 8192  Batches: 1  Memory Usage: 312kB
                                                  Buffers: shared hit=70
                                                  ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..436.61 rows=4148 width=32) (actual time=0.018..0.808 rows=3955 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                                                        Heap Fetches: 2
                                                        Buffers: shared hit=70
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..14.68 rows=1 width=0) (actual time=0.040..0.042 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..14.67 rows=1 width=4) (actual time=0.039..0.041 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=4) (actual time=0.037..0.039 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=0) (actual time=0.022..0.024 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=32) (actual time=0.021..0.021 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..14.69 rows=1 width=0) (actual time=0.018..0.020 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..14.68 rows=1 width=4) (actual time=0.015..0.017 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.68 rows=1 width=4) (actual time=0.013..0.014 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.68 rows=1 width=0) (actual time=0.010..0.011 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.21 rows=1 width=32) (actual time=0.008..0.008 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 1.479 ms
Execution Time: 24.936 ms
```

### admin_p3

value estimate (field $6, value 3): planner 193840 rows, actual 192270

#### admin_p3 page: walked, 1.4 ms (planning 0.78 ms)

outer relation `records/records_list_updated`; rfv_num node: estimate 1 rows/loop, actual 0.00 rows/loop x 106 loops

```
Limit  (cost=5.19..83.52 rows=51 width=410) (actual time=0.138..0.626 rows=51 loops=1)
  Buffers: shared hit=333
  ->  Result  (cost=5.19..297619.79 rows=193776 width=410) (actual time=0.137..0.618 rows=51 loops=1)
        One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
        Buffers: shared hit=333
        ->  Nested Loop Left Join  (cost=5.19..296166.47 rows=193776 width=383) (actual time=0.128..0.581 rows=51 loops=1)
              Join Filter: (g.id = r.assignment_group_id)
              Rows Removed by Join Filter: 203
              Buffers: shared hit=333
              ->  Nested Loop  (cost=0.99..287436.36 rows=193776 width=375) (actual time=0.115..0.515 rows=51 loops=1)
                    Buffers: shared hit=331
                    ->  Nested Loop Semi Join  (cost=0.84..285005.99 rows=193776 width=343) (actual time=0.107..0.480 rows=51 loops=1)
                          Buffers: shared hit=329
                          ->  Index Scan using records_list_updated on records r  (cost=0.42..76054.69 rows=399923 width=343) (actual time=0.018..0.069 rows=106 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                Buffers: shared hit=10
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..0.52 rows=1 width=32) (actual time=0.003..0.003 rows=0 loops=106)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                Heap Fetches: 0
                                Buffers: shared hit=319
                    ->  Materialize  (cost=0.15..8.17 rows=1 width=64) (actual time=0.000..0.000 rows=1 loops=51)
                          Buffers: shared hit=2
                          ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.005..0.006 rows=1 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                Buffers: shared hit=2
              ->  Materialize  (cost=4.19..11.31 rows=3 width=40) (actual time=0.000..0.001 rows=4 loops=51)
                    Buffers: shared hit=2
                    ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.007..0.009 rows=4 loops=1)
                          One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                          Buffers: shared hit=2
                          ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.005..0.006 rows=4 loops=1)
                                Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Heap Blocks: exact=1
                                Buffers: shared hit=2
                                ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.003..0.003 rows=4 loops=1)
                                      Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.736 ms
Execution Time: 0.686 ms
```

#### admin_p3 count: walked, 5.5 ms (planning 0.33 ms)

outer relation `records/records_pkey`; rfv_num node: estimate 193840 rows/loop, actual 1001.00 rows/loop x 1 loops

```
Aggregate  (cost=719.44..719.45 rows=1 width=8) (actual time=2.997..2.998 rows=1 loops=1)
  Buffers: shared hit=2116
  ->  Limit  (cost=298.15..706.92 rows=1001 width=4) (actual time=0.038..2.900 rows=1001 loops=1)
        Buffers: shared hit=2116
        ->  Result  (cost=298.15..79429.27 rows=193776 width=4) (actual time=0.037..2.812 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=2116
              ->  Merge Semi Join  (cost=298.15..79429.27 rows=193776 width=0) (actual time=0.031..2.685 rows=1001 loops=1)
                    Merge Cond: (r.id = v.record_id)
                    Buffers: shared hit=2116
                    ->  Index Scan using records_pkey on records r  (cost=0.42..58477.69 rows=399923 width=32) (actual time=0.015..2.068 rows=2076 loops=1)
                          Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                          Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                          Buffers: shared hit=2094
                    ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..17826.84 rows=193840 width=32) (actual time=0.014..0.174 rows=1001 loops=1)
                          Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision))
                          Heap Fetches: 21
                          Buffers: shared hit=22
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.376 ms
Execution Time: 3.034 ms
```

### alice_p3

value estimate (field $7, value 3): planner 193840 rows, actual 192270

#### alice_p3 page: walked, 1.5 ms (planning 1.56 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 1 rows/loop, actual 0.00 rows/loop x 115 loops

```
Nested Loop Left Join  (cost=2.91..664.69 rows=1 width=418) (actual time=0.086..0.857 rows=51 loops=1)
  Buffers: shared hit=624
  ->  Nested Loop  (cost=2.75..656.49 rows=1 width=383) (actual time=0.077..0.746 rows=51 loops=1)
        Buffers: shared hit=522
        ->  Subquery Scan on x  (cost=2.60..642.96 rows=1 width=351) (actual time=0.070..0.644 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=420
              ->  Limit  (cost=2.60..641.82 rows=51 width=351) (actual time=0.069..0.608 rows=51 loops=1)
                    Buffers: shared hit=420
                    ->  Merge Append  (cost=2.60..666.88 rows=53 width=351) (actual time=0.068..0.601 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=420
                          ->  Limit  (cost=0.86..636.82 rows=51 width=351) (actual time=0.055..0.579 rows=51 loops=1)
                                Buffers: shared hit=414
                                ->  Result  (cost=0.86..6435.32 rows=516 width=351) (actual time=0.055..0.573 rows=51 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=414
                                      ->  Nested Loop Semi Join  (cost=0.86..6435.32 rows=516 width=343) (actual time=0.052..0.557 rows=51 loops=1)
                                            Buffers: shared hit=414
                                            ->  Index Scan using records_list_group on records r  (cost=0.42..1948.07 rows=1065 width=343) (actual time=0.017..0.125 rows=115 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=68
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..4.20 rows=1 width=32) (actual time=0.003..0.003 rows=0 loops=115)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=346
                          ->  Limit  (cost=0.86..14.67 rows=1 width=351) (actual time=0.008..0.009 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=351) (actual time=0.008..0.009 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=343) (actual time=0.007..0.007 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=343) (actual time=0.006..0.006 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..14.68 rows=1 width=351) (actual time=0.004..0.005 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.68 rows=1 width=351) (actual time=0.003..0.004 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.68 rows=1 width=343) (actual time=0.003..0.003 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.21 rows=1 width=343) (actual time=0.003..0.003 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.16..8.18 rows=1 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.entity_definition_id))
              Buffers: shared hit=102
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.536 ms
Execution Time: 0.966 ms
```

#### alice_p3 count: walked, 13.8 ms (planning 1.02 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 1 rows/loop, actual 0.00 rows/loop x 2020 loops

```
Aggregate  (cost=6484.10..6484.11 rows=1 width=8) (actual time=11.470..11.478 rows=1 loops=1)
  Buffers: shared hit=7258
  ->  Limit  (cost=0.86..6477.63 rows=518 width=4) (actual time=0.061..11.330 rows=1001 loops=1)
        Buffers: shared hit=7258
        ->  Result  (cost=0.86..6477.63 rows=518 width=4) (actual time=0.061..11.196 rows=1001 loops=1)
              Buffers: shared hit=7258
              ->  Append  (cost=0.86..6472.45 rows=518 width=0) (actual time=0.060..10.984 rows=1001 loops=1)
                    Buffers: shared hit=7258
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.86..6440.48 rows=516 width=0) (actual time=0.059..10.833 rows=1001 loops=1)
                          Buffers: shared hit=7258
                          ->  Limit  (cost=0.86..6435.32 rows=516 width=4) (actual time=0.059..10.667 rows=1001 loops=1)
                                Buffers: shared hit=7258
                                ->  Result  (cost=0.86..6435.32 rows=516 width=4) (actual time=0.058..10.548 rows=1001 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=7258
                                      ->  Nested Loop Semi Join  (cost=0.86..6435.32 rows=516 width=0) (actual time=0.052..10.391 rows=1001 loops=1)
                                            Buffers: shared hit=7258
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1948.07 rows=1065 width=32) (actual time=0.021..1.929 rows=2020 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 2020
                                                  Buffers: shared hit=1196
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..4.20 rows=1 width=32) (actual time=0.004..0.004 rows=0 loops=2020)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 1
                                                  Buffers: shared hit=6062
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..14.68 rows=1 width=0) (never executed)
                          ->  Limit  (cost=0.86..14.67 rows=1 width=4) (never executed)
                                ->  Result  (cost=0.86..14.67 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..14.69 rows=1 width=0) (never executed)
                          ->  Limit  (cost=0.86..14.68 rows=1 width=4) (never executed)
                                ->  Result  (cost=0.86..14.68 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..14.68 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.21 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 1.059 ms
Execution Time: 11.553 ms
```

### admin_p1@F1

value estimate (field $6, value 101): planner 4094 rows, actual 4000

#### admin_p1@F1 page: hash, 40.6 ms (planning 2.73 ms)

outer relation `entity_definitions/entity_definitions_pkey`; rfv_num node: estimate 4094 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Limit  (cost=736.07..736.20 rows=51 width=410) (actual time=26.284..26.305 rows=51 loops=1)
  Buffers: shared hit=19931 read=26
  ->  Sort  (cost=736.07..746.30 rows=4093 width=410) (actual time=26.282..26.298 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 68kB
        Buffers: shared hit=19931 read=26
        ->  Result  (cost=462.02..599.52 rows=4093 width=410) (actual time=3.362..24.155 rows=4000 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=19931 read=26
              ->  Hash Left Join  (cost=462.02..568.82 rows=4093 width=383) (actual time=3.346..22.128 rows=4000 loops=1)
                    Hash Cond: (r.assignment_group_id = g.id)
                    Buffers: shared hit=19931 read=26
                    ->  Nested Loop  (cost=450.68..546.72 rows=4093 width=375) (actual time=3.291..20.942 rows=4000 loops=1)
                          Buffers: shared hit=19929 read=26
                          ->  Nested Loop  (cost=450.26..540.16 rows=1 width=96) (actual time=3.254..4.810 rows=4000 loops=1)
                                Buffers: shared hit=3955
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.013..0.017 rows=1 loops=1)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=2
                                ->  HashAggregate  (cost=450.11..491.05 rows=4094 width=32) (actual time=3.237..4.157 rows=4000 loops=1)
                                      Group Key: v.tenant_id, v.record_id
                                      Batches: 1  Memory Usage: 721kB
                                      Buffers: shared hit=3953
                                      ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..429.64 rows=4094 width=32) (actual time=0.018..1.989 rows=4000 loops=1)
                                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                                            Heap Fetches: 4000
                                            Buffers: shared hit=3953
                          ->  Index Scan using records_pkey on records r  (cost=0.42..6.44 rows=1 width=343) (actual time=0.004..0.004 rows=1 loops=4000)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v.record_id))
                                Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                                Buffers: shared hit=15974 read=26
                    ->  Hash  (cost=11.29..11.29 rows=3 width=40) (actual time=0.034..0.037 rows=4 loops=1)
                          Buckets: 1024  Batches: 1  Memory Usage: 9kB
                          Buffers: shared hit=2
                          ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.027..0.031 rows=4 loops=1)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=2
                                ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.012..0.014 rows=4 loops=1)
                                      Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Heap Blocks: exact=1
                                      Buffers: shared hit=2
                                      ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.006..0.006 rows=4 loops=1)
                                            Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.737 ms
Execution Time: 26.463 ms
```

#### admin_p1@F1 count: hash, 74.8 ms (planning 0.39 ms)

outer relation `records/`; rfv_num node: estimate 4094 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Aggregate  (cost=6198.32..6198.33 rows=1 width=8) (actual time=2.978..2.981 rows=1 loops=1)
  Buffers: shared hit=3993
  ->  Limit  (cost=480.83..6185.81 rows=1001 width=4) (actual time=2.299..2.913 rows=1001 loops=1)
        Buffers: shared hit=3993
        ->  Result  (cost=480.83..23808.00 rows=4093 width=4) (actual time=2.298..2.831 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=3993
              ->  Hash Semi Join  (cost=480.83..23808.00 rows=4093 width=0) (actual time=2.291..2.699 rows=1001 loops=1)
                    Hash Cond: (r.id = v.record_id)
                    Buffers: shared hit=3993
                    ->  Seq Scan on records r  (cost=0.00..22231.84 rows=399923 width=32) (actual time=0.007..0.213 rows=1001 loops=1)
                          Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                          Buffers: shared hit=41
                    ->  Hash  (cost=429.64..429.64 rows=4094 width=32) (actual time=2.278..2.279 rows=4000 loops=1)
                          Buckets: 4096  Batches: 1  Memory Usage: 282kB
                          Buffers: shared hit=3952
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..429.64 rows=4094 width=32) (actual time=0.022..1.687 rows=4000 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                                Heap Fetches: 4000
                                Buffers: shared hit=3952
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.360 ms
Execution Time: 3.014 ms
```

### alice_p1@F1

value estimate (field $7, value 101): planner 4094 rows, actual 4000

#### alice_p1@F1 page: walked, 32.1 ms (planning 1.87 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 4094 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Nested Loop Left Join  (cost=2438.08..2479.63 rows=1 width=418) (actual time=19.498..19.747 rows=51 loops=1)
  Buffers: shared hit=16253
  ->  Nested Loop  (cost=2437.92..2471.43 rows=1 width=383) (actual time=19.478..19.638 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=16151
        ->  Subquery Scan on x  (cost=2433.75..2461.87 rows=1 width=351) (actual time=19.459..19.512 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=16049
              ->  Limit  (cost=2433.75..2461.58 rows=13 width=351) (actual time=19.456..19.480 rows=51 loops=1)
                    Buffers: shared hit=16049
                    ->  Merge Append  (cost=2433.75..2461.58 rows=13 width=351) (actual time=19.455..19.474 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=16049
                          ->  Limit  (cost=2432.01..2432.03 rows=11 width=351) (actual time=19.425..19.436 rows=51 loops=1)
                                Buffers: shared hit=16043
                                ->  Sort  (cost=2432.01..2432.03 rows=11 width=351) (actual time=19.424..19.430 rows=51 loops=1)
                                      Sort Key: r.updated_at DESC, r.id DESC
                                      Sort Method: top-N heapsort  Memory: 50kB
                                      Buffers: shared hit=16043
                                      ->  Result  (cost=481.25..2431.82 rows=11 width=351) (actual time=19.016..19.309 rows=214 loops=1)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                            Buffers: shared hit=16043
                                            ->  Hash Semi Join  (cost=481.25..2431.82 rows=11 width=343) (actual time=19.013..19.260 rows=214 loops=1)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=16043
                                                  ->  Index Scan using records_list_group on records r  (cost=0.42..1948.07 rows=1065 width=343) (actual time=0.017..14.436 rows=20137 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                        Buffers: shared hit=12090
                                                  ->  Hash  (cost=429.64..429.64 rows=4094 width=32) (actual time=2.143..2.144 rows=4000 loops=1)
                                                        Buckets: 4096  Batches: 1  Memory Usage: 282kB
                                                        Buffers: shared hit=3953
                                                        ->  Index Only Scan Backward using rfv_num_value on rfv_num v  (cost=0.42..429.64 rows=4094 width=32) (actual time=0.012..1.557 rows=4000 loops=1)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                                                              Heap Fetches: 4000
                                                              Buffers: shared hit=3953
                          ->  Limit  (cost=0.86..14.67 rows=1 width=351) (actual time=0.021..0.022 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=351) (actual time=0.020..0.021 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=343) (actual time=0.011..0.012 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=343) (actual time=0.010..0.010 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..14.68 rows=1 width=351) (actual time=0.007..0.008 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.68 rows=1 width=351) (actual time=0.007..0.008 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.68 rows=1 width=343) (actual time=0.005..0.006 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.21 rows=1 width=343) (actual time=0.005..0.005 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Bitmap Heap Scan on entity_definitions d  (cost=4.17..9.53 rows=2 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Recheck Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Heap Blocks: exact=51
              Buffers: shared hit=102
              ->  Bitmap Index Scan on entity_definitions_number_prefix_key  (cost=0.00..4.17 rows=2 width=0) (actual time=0.001..0.001 rows=3 loops=51)
                    Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
                    Buffers: shared hit=51
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.530 ms
Execution Time: 19.886 ms
```

#### alice_p1@F1 count: hash, 16.6 ms (planning 1.17 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 4094 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Aggregate  (cost=2461.66..2461.67 rows=1 width=8) (actual time=15.759..15.764 rows=1 loops=1)
  Buffers: shared hit=16049
  ->  Limit  (cost=481.25..2461.49 rows=13 width=4) (actual time=15.419..15.740 rows=214 loops=1)
        Buffers: shared hit=16049
        ->  Result  (cost=481.25..2461.49 rows=13 width=4) (actual time=15.419..15.718 rows=214 loops=1)
              Buffers: shared hit=16049
              ->  Append  (cost=481.25..2461.36 rows=13 width=0) (actual time=15.418..15.689 rows=214 loops=1)
                    Buffers: shared hit=16049
                    ->  Subquery Scan on "*SELECT* 1"  (cost=481.25..2431.93 rows=11 width=0) (actual time=15.417..15.639 rows=214 loops=1)
                          Buffers: shared hit=16043
                          ->  Limit  (cost=481.25..2431.82 rows=11 width=4) (actual time=15.415..15.615 rows=214 loops=1)
                                Buffers: shared hit=16043
                                ->  Result  (cost=481.25..2431.82 rows=11 width=4) (actual time=15.414..15.597 rows=214 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=16043
                                      ->  Hash Semi Join  (cost=481.25..2431.82 rows=11 width=0) (actual time=15.408..15.567 rows=214 loops=1)
                                            Hash Cond: (r.id = v.record_id)
                                            Buffers: shared hit=16043
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1948.07 rows=1065 width=32) (actual time=0.019..11.026 rows=20137 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 20137
                                                  Buffers: shared hit=12091
                                            ->  Hash  (cost=429.64..429.64 rows=4094 width=32) (actual time=2.166..2.166 rows=4000 loops=1)
                                                  Buckets: 4096  Batches: 1  Memory Usage: 282kB
                                                  Buffers: shared hit=3952
                                                  ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..429.64 rows=4094 width=32) (actual time=0.016..1.582 rows=4000 loops=1)
                                                        Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                                                        Heap Fetches: 4000
                                                        Buffers: shared hit=3952
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..14.68 rows=1 width=0) (actual time=0.018..0.019 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..14.67 rows=1 width=4) (actual time=0.018..0.018 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=4) (actual time=0.017..0.018 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=0) (actual time=0.010..0.011 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=32) (actual time=0.009..0.009 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..14.69 rows=1 width=0) (actual time=0.007..0.007 rows=0 loops=1)
                          Buffers: shared hit=3
                          ->  Limit  (cost=0.86..14.68 rows=1 width=4) (actual time=0.006..0.007 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.68 rows=1 width=4) (actual time=0.006..0.006 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.68 rows=1 width=0) (actual time=0.004..0.004 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.21 rows=1 width=32) (actual time=0.004..0.004 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 1.080 ms
Execution Time: 15.838 ms
```

| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1 | today | 1292 | 54.0 / 90.8 | 57.7 / 97.5 | 113.3 / 192.3 | 0 (0.0%) | |
| alice_p1 | today | 1986 | 42.7 / 60.5 | 33.1 / 46.6 | 78.2 / 108.4 | 0 (0.0%) | |
| admin_p3 | today | 13765 | 4.0 / 5.6 | 5.4 / 7.7 | 11.2 / 15.8 | 0 (0.0%) | |
| alice_p3 | today | 5676 | 7.3 / 10.0 | 18.1 / 25.7 | 27.3 / 38.2 | 0 (0.0%) | |
| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1@F1 | today | 1211 | 49.6 / 65.2 | 32.3 / 171.0 | 91.3 / 232.7 | 364 (30.1%) | |
| alice_p1@F1 | today | 2071 | 41.4 / 55.4 | 32.6 / 43.5 | 75.7 / 99.7 | 0 (0.0%) | |
### admin_p1 (P1-P3)

value estimate (field $6, value 1): planner 4148 rows, actual 3955

#### admin_p1 probe: driven, 1.7 ms (planning 0.12 ms)

outer relation `rfv_num/rfv_num_value`; rfv_num node: estimate 4148 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=488.46..488.47 rows=1 width=8) (actual time=1.561..1.562 rows=1 loops=1)
  Buffers: shared hit=70
  ->  Limit  (cost=0.42..436.61 rows=4148 width=4) (actual time=0.020..1.312 rows=3955 loops=1)
        Buffers: shared hit=70
        ->  Result  (cost=0.42..436.61 rows=4148 width=4) (actual time=0.019..0.995 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=70
              ->  Index Only Scan using rfv_num_value on rfv_num  (cost=0.42..436.61 rows=4148 width=0) (actual time=0.016..0.526 rows=3955 loops=1)
                    Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                    Heap Fetches: 2
                    Buffers: shared hit=70
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning Time: 0.091 ms
Execution Time: 1.581 ms
```

probe 3955 < k = 8001: driven page and count (P2, P3)

#### admin_p1 page: other, 66.4 ms (planning 2.40 ms)

outer relation ``; rfv_num node: estimate 4148 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Limit  (cost=35207.23..35207.24 rows=1 width=337) (actual time=53.816..53.832 rows=51 loops=1)
  Buffers: shared hit=35140 read=934 written=2
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..35078.69 rows=4148 width=439) (actual time=0.033..27.474 rows=3955 loops=1)
          Buffers: shared hit=14956 read=934 written=2
          ->  Limit  (cost=0.42..436.61 rows=4148 width=16) (actual time=0.018..1.389 rows=3955 loops=1)
                Buffers: shared hit=70
                ->  Result  (cost=0.42..436.61 rows=4148 width=16) (actual time=0.018..1.051 rows=3955 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=70
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..436.61 rows=4148 width=16) (actual time=0.016..0.593 rows=3955 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                            Heap Fetches: 2
                            Buffers: shared hit=70
          ->  Memoize  (cost=0.43..8.45 rows=1 width=439) (actual time=0.006..0.006 rows=1 loops=3955)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 3955  Evictions: 0  Overflows: 0  Memory Usage: 1562kB
                Buffers: shared hit=14886 read=934 written=2
                ->  Limit  (cost=0.42..8.44 rows=1 width=439) (actual time=0.005..0.005 rows=1 loops=3955)
                      Buffers: shared hit=14886 read=934 written=2
                      ->  Result  (cost=0.42..8.44 rows=1 width=439) (actual time=0.004..0.004 rows=1 loops=3955)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=14886 read=934 written=2
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=439) (actual time=0.004..0.004 rows=1 loops=3955)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=14886 read=934 written=2
  ->  Sort  (cost=128.54..128.55 rows=1 width=337) (actual time=53.816..53.825 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 67kB
        Buffers: shared hit=35140 read=934 written=2
        ->  Result  (cost=0.73..128.53 rows=1 width=337) (actual time=0.065..51.916 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=35140 read=934 written=2
              ->  Nested Loop Semi Join  (cost=0.73..128.53 rows=1 width=310) (actual time=0.057..49.898 rows=3955 loops=1)
                    Buffers: shared hit=35140 read=934 written=2
                    ->  Nested Loop Left Join  (cost=0.30..120.06 rows=1 width=310) (actual time=0.044..41.693 rows=3955 loops=1)
                          Buffers: shared hit=23272 read=934 written=2
                          ->  Nested Loop  (cost=0.15..111.88 rows=1 width=302) (actual time=0.041..36.884 rows=3955 loops=1)
                                Buffers: shared hit=22866 read=934 written=2
                                ->  CTE Scan on s1294_drv r  (cost=0.00..103.70 rows=1 width=270) (actual time=0.036..31.648 rows=3955 loops=1)
                                      Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=14956 read=934 written=2
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.001..0.001 rows=1 loops=3955)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=7910
                          ->  Result  (cost=0.15..8.17 rows=1 width=40) (actual time=0.001..0.001 rows=0 loops=3955)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=406
                                ->  Index Scan using groups_live_key on groups g  (cost=0.15..8.17 rows=1 width=40) (actual time=0.000..0.000 rows=0 loops=3955)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = r.assignment_group_id))
                                      Buffers: shared hit=406
                    ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.002..0.002 rows=1 loops=3955)
                          Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r.id))
                          Heap Fetches: 2
                          Buffers: shared hit=11868
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.590 ms
Execution Time: 54.184 ms
```

#### admin_p1 count: other, 9.9 ms (planning 0.38 ms)

outer relation ``; rfv_num node: estimate 4148 rows/loop, actual 1001.00 rows/loop x 1 loops

```
Aggregate  (cost=35190.87..35190.88 rows=1 width=8) (actual time=8.552..8.554 rows=1 loops=1)
  Buffers: shared hit=7030
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..35078.69 rows=4148 width=439) (actual time=0.030..5.478 rows=1001 loops=1)
          Buffers: shared hit=4025
          ->  Limit  (cost=0.42..436.61 rows=4148 width=16) (actual time=0.016..0.337 rows=1001 loops=1)
                Buffers: shared hit=21
                ->  Result  (cost=0.42..436.61 rows=4148 width=16) (actual time=0.015..0.257 rows=1001 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=21
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..436.61 rows=4148 width=16) (actual time=0.014..0.146 rows=1001 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                            Heap Fetches: 1
                            Buffers: shared hit=21
          ->  Memoize  (cost=0.43..8.45 rows=1 width=439) (actual time=0.004..0.005 rows=1 loops=1001)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 1001  Evictions: 0  Overflows: 0  Memory Usage: 396kB
                Buffers: shared hit=4004
                ->  Limit  (cost=0.42..8.44 rows=1 width=439) (actual time=0.004..0.004 rows=1 loops=1001)
                      Buffers: shared hit=4004
                      ->  Result  (cost=0.42..8.44 rows=1 width=439) (actual time=0.003..0.003 rows=1 loops=1001)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=4004
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=439) (actual time=0.003..0.003 rows=1 loops=1001)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=4004
  ->  Limit  (cost=0.43..112.17 rows=1 width=4) (actual time=0.041..8.436 rows=1001 loops=1)
        Buffers: shared hit=7030
        ->  Result  (cost=0.43..112.17 rows=1 width=4) (actual time=0.041..8.329 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=7030
              ->  Nested Loop Semi Join  (cost=0.43..112.17 rows=1 width=0) (actual time=0.037..8.175 rows=1001 loops=1)
                    Buffers: shared hit=7030
                    ->  CTE Scan on s1294_drv r  (cost=0.00..103.70 rows=1 width=32) (actual time=0.032..6.334 rows=1001 loops=1)
                          Filter: ((entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                          Buffers: shared hit=4025
                    ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.002..0.002 rows=1 loops=1001)
                          Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r.id))
                          Heap Fetches: 1
                          Buffers: shared hit=3005
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.365 ms
Execution Time: 8.634 ms
```

### alice_p1 (P1-P3)

value estimate (field $7, value 1): planner 4148 rows, actual 3955

#### alice_p1 probe: driven, 1.4 ms (planning 0.08 ms)

outer relation `rfv_num/rfv_num_value`; rfv_num node: estimate 4148 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=488.46..488.47 rows=1 width=8) (actual time=1.398..1.398 rows=1 loops=1)
  Buffers: shared hit=70
  ->  Limit  (cost=0.42..436.61 rows=4148 width=4) (actual time=0.016..1.175 rows=3955 loops=1)
        Buffers: shared hit=70
        ->  Result  (cost=0.42..436.61 rows=4148 width=4) (actual time=0.015..0.866 rows=3955 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=70
              ->  Index Only Scan using rfv_num_value on rfv_num  (cost=0.42..436.61 rows=4148 width=0) (actual time=0.012..0.449 rows=3955 loops=1)
                    Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                    Heap Fetches: 2
                    Buffers: shared hit=70
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning Time: 0.076 ms
Execution Time: 1.414 ms
```

probe 3955 < k = 8001: driven page and count (P2, P3)

#### alice_p1 page: other, 29.6 ms (planning 1.03 ms)

outer relation ``; rfv_num node: estimate 4148 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Nested Loop Left Join  (cost=35487.02..35500.52 rows=1 width=345) (actual time=26.276..26.488 rows=51 loops=1)
  Buffers: shared hit=16704
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..35078.69 rows=4148 width=439) (actual time=0.038..21.317 rows=3955 loops=1)
          Buffers: shared hit=15890
          ->  Limit  (cost=0.42..436.61 rows=4148 width=16) (actual time=0.019..1.290 rows=3955 loops=1)
                Buffers: shared hit=70
                ->  Result  (cost=0.42..436.61 rows=4148 width=16) (actual time=0.018..0.991 rows=3955 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=70
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..436.61 rows=4148 width=16) (actual time=0.017..0.603 rows=3955 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                            Heap Fetches: 2
                            Buffers: shared hit=70
          ->  Memoize  (cost=0.43..8.45 rows=1 width=439) (actual time=0.004..0.005 rows=1 loops=3955)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 3955  Evictions: 0  Overflows: 0  Memory Usage: 1562kB
                Buffers: shared hit=15820
                ->  Limit  (cost=0.42..8.44 rows=1 width=439) (actual time=0.004..0.004 rows=1 loops=3955)
                      Buffers: shared hit=15820
                      ->  Result  (cost=0.42..8.44 rows=1 width=439) (actual time=0.003..0.003 rows=1 loops=3955)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=15820
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=439) (actual time=0.003..0.003 rows=1 loops=3955)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=15820
  ->  Nested Loop  (cost=408.17..413.63 rows=1 width=310) (actual time=26.262..26.393 rows=51 loops=1)
        Join Filter: (d.id = x.entity_definition_id)
        Buffers: shared hit=16602
        ->  Subquery Scan on x  (cost=404.00..404.07 rows=1 width=278) (actual time=26.240..26.278 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=16500
              ->  Limit  (cost=404.00..404.01 rows=3 width=278) (actual time=26.237..26.249 rows=51 loops=1)
                    Buffers: shared hit=16500
                    ->  Sort  (cost=404.00..404.01 rows=3 width=278) (actual time=26.236..26.244 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Sort Method: quicksort  Memory: 50kB
                          Buffers: shared hit=16500
                          ->  Append  (cost=122.55..403.98 rows=3 width=278) (actual time=25.010..26.207 rows=51 loops=1)
                                Buffers: shared hit=16500
                                ->  Limit  (cost=122.55..122.56 rows=1 width=278) (actual time=25.009..25.019 rows=51 loops=1)
                                      Buffers: shared hit=16500
                                      ->  Sort  (cost=122.55..122.56 rows=1 width=278) (actual time=25.008..25.015 rows=51 loops=1)
                                            Sort Key: r.updated_at DESC, r.id DESC
                                            Sort Method: top-N heapsort  Memory: 71kB
                                            Buffers: shared hit=16500
                                            ->  Result  (cost=0.43..122.54 rows=1 width=278) (actual time=0.095..24.897 rows=203 loops=1)
                                                  One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                                  Buffers: shared hit=16500
                                                  ->  Nested Loop Semi Join  (cost=0.43..122.54 rows=1 width=270) (actual time=0.092..24.845 rows=203 loops=1)
                                                        Buffers: shared hit=16500
                                                        ->  CTE Scan on s1294_drv r  (cost=0.00..114.07 rows=1 width=270) (actual time=0.085..24.387 rows=203 loops=1)
                                                              Filter: ((assignment_group_id IS NOT NULL) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                              Rows Removed by Filter: 3752
                                                              Buffers: shared hit=15890
                                                        ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.002..0.002 rows=1 loops=203)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r.id))
                                                              Heap Fetches: 0
                                                              Buffers: shared hit=610
                                ->  Limit  (cost=132.92..132.92 rows=1 width=278) (actual time=0.595..0.596 rows=0 loops=1)
                                      ->  Sort  (cost=132.92..132.92 rows=1 width=278) (actual time=0.594..0.596 rows=0 loops=1)
                                            Sort Key: r_1.updated_at DESC, r_1.id DESC
                                            Sort Method: quicksort  Memory: 25kB
                                            ->  Result  (cost=0.43..132.91 rows=1 width=278) (actual time=0.588..0.589 rows=0 loops=1)
                                                  One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                                  ->  Nested Loop Semi Join  (cost=0.43..132.91 rows=1 width=270) (actual time=0.586..0.587 rows=0 loops=1)
                                                        ->  CTE Scan on s1294_drv r_1  (cost=0.00..124.44 rows=1 width=270) (actual time=0.585..0.585 rows=0 loops=1)
                                                              Filter: ((requester_id IS NOT NULL) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                              Rows Removed by Filter: 3955
                                                        ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                              Heap Fetches: 0
                                ->  Limit  (cost=148.47..148.48 rows=1 width=278) (actual time=0.584..0.585 rows=0 loops=1)
                                      ->  Sort  (cost=148.47..148.48 rows=1 width=278) (actual time=0.583..0.584 rows=0 loops=1)
                                            Sort Key: r_2.updated_at DESC, r_2.id DESC
                                            Sort Method: quicksort  Memory: 25kB
                                            ->  Result  (cost=0.43..148.47 rows=1 width=278) (actual time=0.580..0.581 rows=0 loops=1)
                                                  One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                                  ->  Nested Loop Semi Join  (cost=0.43..148.47 rows=1 width=270) (actual time=0.576..0.577 rows=0 loops=1)
                                                        ->  CTE Scan on s1294_drv r_2  (cost=0.00..140.00 rows=1 width=270) (actual time=0.576..0.576 rows=0 loops=1)
                                                              Filter: ((requester_id IS NOT NULL) AND (state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                              Rows Removed by Filter: 3955
                                                        ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                              Heap Fetches: 0
        ->  Bitmap Heap Scan on entity_definitions d  (cost=4.17..9.53 rows=2 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Recheck Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Heap Blocks: exact=51
              Buffers: shared hit=102
              ->  Bitmap Index Scan on entity_definitions_number_prefix_key  (cost=0.00..4.17 rows=2 width=0) (actual time=0.000..0.000 rows=3 loops=51)
                    Index Cond: (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
                    Buffers: shared hit=51
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.881 ms
Execution Time: 26.680 ms
```

#### alice_p1 count: other, 26.1 ms (planning 0.55 ms)

outer relation ``; rfv_num node: estimate 4148 rows/loop, actual 3955.00 rows/loop x 1 loops

```
Aggregate  (cost=35482.71..35482.72 rows=1 width=8) (actual time=25.832..25.839 rows=1 loops=1)
  Buffers: shared hit=16500
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..35078.69 rows=4148 width=439) (actual time=0.030..21.053 rows=3955 loops=1)
          Buffers: shared hit=15890
          ->  Limit  (cost=0.42..436.61 rows=4148 width=16) (actual time=0.016..1.192 rows=3955 loops=1)
                Buffers: shared hit=70
                ->  Result  (cost=0.42..436.61 rows=4148 width=16) (actual time=0.016..0.909 rows=3955 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=70
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..436.61 rows=4148 width=16) (actual time=0.015..0.531 rows=3955 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision))
                            Heap Fetches: 2
                            Buffers: shared hit=70
          ->  Memoize  (cost=0.43..8.45 rows=1 width=439) (actual time=0.004..0.005 rows=1 loops=3955)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 3955  Evictions: 0  Overflows: 0  Memory Usage: 1562kB
                Buffers: shared hit=15820
                ->  Limit  (cost=0.42..8.44 rows=1 width=439) (actual time=0.003..0.004 rows=1 loops=3955)
                      Buffers: shared hit=15820
                      ->  Result  (cost=0.42..8.44 rows=1 width=439) (actual time=0.003..0.003 rows=1 loops=3955)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=15820
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=439) (actual time=0.003..0.003 rows=1 loops=3955)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=15820
  ->  Limit  (cost=0.43..403.99 rows=3 width=4) (actual time=0.091..25.805 rows=203 loops=1)
        Buffers: shared hit=16500
        ->  Result  (cost=0.43..403.99 rows=3 width=4) (actual time=0.090..25.782 rows=203 loops=1)
              Buffers: shared hit=16500
              ->  Append  (cost=0.43..403.96 rows=3 width=0) (actual time=0.090..25.752 rows=203 loops=1)
                    Buffers: shared hit=16500
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.43..122.55 rows=1 width=0) (actual time=0.090..24.558 rows=203 loops=1)
                          Buffers: shared hit=16500
                          ->  Limit  (cost=0.43..122.54 rows=1 width=4) (actual time=0.089..24.530 rows=203 loops=1)
                                Buffers: shared hit=16500
                                ->  Result  (cost=0.43..122.54 rows=1 width=4) (actual time=0.089..24.506 rows=203 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=16500
                                      ->  Nested Loop Semi Join  (cost=0.43..122.54 rows=1 width=0) (actual time=0.085..24.471 rows=203 loops=1)
                                            Buffers: shared hit=16500
                                            ->  CTE Scan on s1294_drv r  (cost=0.00..114.07 rows=1 width=32) (actual time=0.081..24.046 rows=203 loops=1)
                                                  Filter: ((assignment_group_id IS NOT NULL) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                  Rows Removed by Filter: 3752
                                                  Buffers: shared hit=15890
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.002..0.002 rows=1 loops=203)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=610
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.43..132.92 rows=1 width=0) (actual time=0.574..0.575 rows=0 loops=1)
                          ->  Limit  (cost=0.43..132.91 rows=1 width=4) (actual time=0.573..0.574 rows=0 loops=1)
                                ->  Result  (cost=0.43..132.91 rows=1 width=4) (actual time=0.572..0.573 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.43..132.91 rows=1 width=0) (actual time=0.571..0.571 rows=0 loops=1)
                                            ->  CTE Scan on s1294_drv r_1  (cost=0.00..124.44 rows=1 width=32) (actual time=0.570..0.570 rows=0 loops=1)
                                                  Filter: ((requester_id IS NOT NULL) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                  Rows Removed by Filter: 3955
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.43..148.47 rows=1 width=0) (actual time=0.591..0.592 rows=0 loops=1)
                          ->  Limit  (cost=0.43..148.47 rows=1 width=4) (actual time=0.590..0.591 rows=0 loops=1)
                                ->  Result  (cost=0.43..148.47 rows=1 width=4) (actual time=0.590..0.590 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.43..148.47 rows=1 width=0) (actual time=0.588..0.588 rows=0 loops=1)
                                            ->  CTE Scan on s1294_drv r_2  (cost=0.00..140.00 rows=1 width=32) (actual time=0.587..0.587 rows=0 loops=1)
                                                  Filter: ((requester_id IS NOT NULL) AND (state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                  Rows Removed by Filter: 3955
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '1'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.565 ms
Execution Time: 25.988 ms
```

### admin_p3 (P1-P3)

value estimate (field $6, value 3): planner 193840 rows, actual 192270

#### admin_p3 probe: driven, 3.9 ms (planning 0.09 ms)

outer relation `rfv_num/`; rfv_num node: estimate 193840 rows/loop, actual 8001.00 rows/loop x 1 loops

```
Aggregate  (cost=583.37..583.38 rows=1 width=8) (actual time=3.775..3.776 rows=1 loops=1)
  Buffers: shared hit=13 read=178
  ->  Limit  (cost=0.01..483.36 rows=8001 width=4) (actual time=0.009..3.348 rows=8001 loops=1)
        Buffers: shared hit=13 read=178
        ->  Result  (cost=0.01..11709.99 rows=193840 width=4) (actual time=0.008..2.819 rows=8001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=13 read=178
              ->  Seq Scan on rfv_num  (cost=0.01..11709.99 rows=193840 width=0) (actual time=0.005..2.075 rows=8001 loops=1)
                    Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision))
                    Rows Removed by Filter: 8721
                    Buffers: shared hit=13 read=178
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning Time: 0.083 ms
Execution Time: 3.792 ms
```

probe 8001 >= k = 8001: today's page and count

#### admin_p3 page: walked, 1.0 ms (planning 0.68 ms)

outer relation `records/records_list_updated`; rfv_num node: estimate 1 rows/loop, actual 0.00 rows/loop x 106 loops

```
Limit  (cost=5.19..83.52 rows=51 width=410) (actual time=0.099..0.432 rows=51 loops=1)
  Buffers: shared hit=333
  ->  Result  (cost=5.19..297619.79 rows=193776 width=410) (actual time=0.098..0.426 rows=51 loops=1)
        One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
        Buffers: shared hit=333
        ->  Nested Loop Left Join  (cost=5.19..296166.47 rows=193776 width=383) (actual time=0.092..0.401 rows=51 loops=1)
              Join Filter: (g.id = r.assignment_group_id)
              Rows Removed by Join Filter: 203
              Buffers: shared hit=333
              ->  Nested Loop  (cost=0.99..287436.36 rows=193776 width=375) (actual time=0.082..0.351 rows=51 loops=1)
                    Buffers: shared hit=331
                    ->  Nested Loop Semi Join  (cost=0.84..285005.99 rows=193776 width=343) (actual time=0.075..0.324 rows=51 loops=1)
                          Buffers: shared hit=329
                          ->  Index Scan using records_list_updated on records r  (cost=0.42..76054.69 rows=399923 width=343) (actual time=0.012..0.049 rows=106 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                Buffers: shared hit=10
                          ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..0.52 rows=1 width=32) (actual time=0.002..0.002 rows=0 loops=106)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                Heap Fetches: 0
                                Buffers: shared hit=319
                    ->  Materialize  (cost=0.15..8.17 rows=1 width=64) (actual time=0.000..0.000 rows=1 loops=51)
                          Buffers: shared hit=2
                          ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.004..0.004 rows=1 loops=1)
                                Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                Buffers: shared hit=2
              ->  Materialize  (cost=4.19..11.31 rows=3 width=40) (actual time=0.000..0.000 rows=4 loops=51)
                    Buffers: shared hit=2
                    ->  Result  (cost=4.19..11.29 rows=3 width=40) (actual time=0.006..0.007 rows=4 loops=1)
                          One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                          Buffers: shared hit=2
                          ->  Bitmap Heap Scan on groups g  (cost=4.19..11.29 rows=3 width=40) (actual time=0.005..0.005 rows=4 loops=1)
                                Recheck Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Heap Blocks: exact=1
                                Buffers: shared hit=2
                                ->  Bitmap Index Scan on groups_live_key  (cost=0.00..4.17 rows=3 width=0) (actual time=0.003..0.003 rows=4 loops=1)
                                      Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=1
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.561 ms
Execution Time: 0.476 ms
```

#### admin_p3 count: walked, 5.4 ms (planning 0.25 ms)

outer relation `records/records_pkey`; rfv_num node: estimate 193840 rows/loop, actual 1001.00 rows/loop x 1 loops

```
Aggregate  (cost=719.44..719.45 rows=1 width=8) (actual time=2.302..2.303 rows=1 loops=1)
  Buffers: shared hit=2114 read=2
  ->  Limit  (cost=298.15..706.92 rows=1001 width=4) (actual time=0.028..2.205 rows=1001 loops=1)
        Buffers: shared hit=2114 read=2
        ->  Result  (cost=298.15..79429.27 rows=193776 width=4) (actual time=0.028..2.138 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=2114 read=2
              ->  Merge Semi Join  (cost=298.15..79429.27 rows=193776 width=0) (actual time=0.024..2.041 rows=1001 loops=1)
                    Merge Cond: (r.id = v.record_id)
                    Buffers: shared hit=2114 read=2
                    ->  Index Scan using records_pkey on records r  (cost=0.42..58477.69 rows=399923 width=32) (actual time=0.012..1.567 rows=2076 loops=1)
                          Index Cond: (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid)
                          Filter: (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid)
                          Buffers: shared hit=2092 read=2
                    ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..17826.84 rows=193840 width=32) (actual time=0.010..0.132 rows=1001 loops=1)
                          Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision))
                          Heap Fetches: 21
                          Buffers: shared hit=22
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.280 ms
Execution Time: 2.329 ms
```

### alice_p3 (P1-P3)

value estimate (field $7, value 3): planner 193840 rows, actual 192270

#### alice_p3 probe: driven, 3.9 ms (planning 0.09 ms)

outer relation `rfv_num/`; rfv_num node: estimate 193840 rows/loop, actual 8001.00 rows/loop x 1 loops

```
Aggregate  (cost=583.37..583.38 rows=1 width=8) (actual time=3.868..3.869 rows=1 loops=1)
  Buffers: shared hit=1 read=187
  ->  Limit  (cost=0.01..483.36 rows=8001 width=4) (actual time=0.009..3.452 rows=8001 loops=1)
        Buffers: shared hit=1 read=187
        ->  Result  (cost=0.01..11709.99 rows=193840 width=4) (actual time=0.009..2.928 rows=8001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=1 read=187
              ->  Seq Scan on rfv_num  (cost=0.01..11709.99 rows=193840 width=0) (actual time=0.006..2.195 rows=8001 loops=1)
                    Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision))
                    Rows Removed by Filter: 8511
                    Buffers: shared hit=1 read=187
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning Time: 0.075 ms
Execution Time: 3.890 ms
```

probe 8001 >= k = 8001: today's page and count

#### alice_p3 page: walked, 1.4 ms (planning 1.30 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 1 rows/loop, actual 0.00 rows/loop x 115 loops

```
Nested Loop Left Join  (cost=2.91..664.69 rows=1 width=418) (actual time=0.080..0.881 rows=51 loops=1)
  Buffers: shared hit=624
  ->  Nested Loop  (cost=2.75..656.49 rows=1 width=383) (actual time=0.071..0.790 rows=51 loops=1)
        Buffers: shared hit=522
        ->  Subquery Scan on x  (cost=2.60..642.96 rows=1 width=351) (actual time=0.065..0.707 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=420
              ->  Limit  (cost=2.60..641.82 rows=51 width=351) (actual time=0.063..0.677 rows=51 loops=1)
                    Buffers: shared hit=420
                    ->  Merge Append  (cost=2.60..666.88 rows=53 width=351) (actual time=0.063..0.671 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Buffers: shared hit=420
                          ->  Limit  (cost=0.86..636.82 rows=51 width=351) (actual time=0.052..0.653 rows=51 loops=1)
                                Buffers: shared hit=414
                                ->  Result  (cost=0.86..6435.32 rows=516 width=351) (actual time=0.051..0.648 rows=51 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=414
                                      ->  Nested Loop Semi Join  (cost=0.86..6435.32 rows=516 width=343) (actual time=0.048..0.635 rows=51 loops=1)
                                            Buffers: shared hit=414
                                            ->  Index Scan using records_list_group on records r  (cost=0.42..1948.07 rows=1065 width=343) (actual time=0.017..0.148 rows=115 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=68
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..4.20 rows=1 width=32) (actual time=0.004..0.004 rows=0 loops=115)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 0
                                                  Buffers: shared hit=346
                          ->  Limit  (cost=0.86..14.67 rows=1 width=351) (actual time=0.007..0.008 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.67 rows=1 width=351) (actual time=0.007..0.007 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=343) (actual time=0.006..0.006 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=343) (actual time=0.006..0.006 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                          ->  Limit  (cost=0.86..14.68 rows=1 width=351) (actual time=0.003..0.004 rows=0 loops=1)
                                Buffers: shared hit=3
                                ->  Result  (cost=0.86..14.68 rows=1 width=351) (actual time=0.003..0.004 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=3
                                      ->  Nested Loop Semi Join  (cost=0.86..14.68 rows=1 width=343) (actual time=0.002..0.003 rows=0 loops=1)
                                            Buffers: shared hit=3
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.21 rows=1 width=343) (actual time=0.002..0.002 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                                  Buffers: shared hit=3
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
        ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.16..8.18 rows=1 width=64) (actual time=0.001..0.001 rows=1 loops=51)
              Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.entity_definition_id))
              Buffers: shared hit=102
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=30
Planning Time: 1.202 ms
Execution Time: 0.997 ms
```

#### alice_p3 count: walked, 15.7 ms (planning 0.89 ms)

outer relation `records/records_list_group`; rfv_num node: estimate 1 rows/loop, actual 0.00 rows/loop x 2020 loops

```
Aggregate  (cost=6484.10..6484.11 rows=1 width=8) (actual time=7.942..7.948 rows=1 loops=1)
  Buffers: shared hit=7258
  ->  Limit  (cost=0.86..6477.63 rows=518 width=4) (actual time=0.059..7.851 rows=1001 loops=1)
        Buffers: shared hit=7258
        ->  Result  (cost=0.86..6477.63 rows=518 width=4) (actual time=0.058..7.754 rows=1001 loops=1)
              Buffers: shared hit=7258
              ->  Append  (cost=0.86..6472.45 rows=518 width=0) (actual time=0.057..7.633 rows=1001 loops=1)
                    Buffers: shared hit=7258
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.86..6440.48 rows=516 width=0) (actual time=0.057..7.530 rows=1001 loops=1)
                          Buffers: shared hit=7258
                          ->  Limit  (cost=0.86..6435.32 rows=516 width=4) (actual time=0.056..7.415 rows=1001 loops=1)
                                Buffers: shared hit=7258
                                ->  Result  (cost=0.86..6435.32 rows=516 width=4) (actual time=0.056..7.333 rows=1001 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=7258
                                      ->  Nested Loop Semi Join  (cost=0.86..6435.32 rows=516 width=0) (actual time=0.051..7.226 rows=1001 loops=1)
                                            Buffers: shared hit=7258
                                            ->  Index Only Scan using records_list_group on records r  (cost=0.42..1948.07 rows=1065 width=32) (actual time=0.020..1.435 rows=2020 loops=1)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                                  Heap Fetches: 2020
                                                  Buffers: shared hit=1196
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..4.20 rows=1 width=32) (actual time=0.003..0.003 rows=0 loops=2020)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 1
                                                  Buffers: shared hit=6062
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.86..14.68 rows=1 width=0) (never executed)
                          ->  Limit  (cost=0.86..14.67 rows=1 width=4) (never executed)
                                ->  Result  (cost=0.86..14.67 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..14.67 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.42..6.20 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.86..14.69 rows=1 width=0) (never executed)
                          ->  Limit  (cost=0.86..14.68 rows=1 width=4) (never executed)
                                ->  Result  (cost=0.86..14.68 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.86..14.68 rows=1 width=0) (never executed)
                                            ->  Index Scan using records_list_requester on records r_2  (cost=0.42..6.21 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid))
                                                  Filter: ((state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)))
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=30
Planning Time: 0.861 ms
Execution Time: 8.039 ms
```

### admin_p1@F1 (P1-P3)

value estimate (field $6, value 101): planner 4094 rows, actual 4000

#### admin_p1@F1 probe: driven, 2.9 ms (planning 0.14 ms)

outer relation `rfv_num/rfv_num_value`; rfv_num node: estimate 4094 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Aggregate  (cost=480.81..480.82 rows=1 width=8) (actual time=2.818..2.819 rows=1 loops=1)
  Buffers: shared hit=3952
  ->  Limit  (cost=0.42..429.64 rows=4094 width=4) (actual time=0.031..2.541 rows=4000 loops=1)
        Buffers: shared hit=3952
        ->  Result  (cost=0.42..429.64 rows=4094 width=4) (actual time=0.030..2.180 rows=4000 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=3952
              ->  Index Only Scan using rfv_num_value on rfv_num  (cost=0.42..429.64 rows=4094 width=0) (actual time=0.024..1.684 rows=4000 loops=1)
                    Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                    Heap Fetches: 4000
                    Buffers: shared hit=3952
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning Time: 0.136 ms
Execution Time: 2.851 ms
```

probe 4000 < k = 8001: driven page and count (P2, P3)

#### admin_p1@F1 page: other, 71.0 ms (planning 2.88 ms)

outer relation ``; rfv_num node: estimate 4094 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Limit  (cost=34750.11..34750.11 rows=1 width=337) (actual time=62.286..62.304 rows=51 loops=1)
  Buffers: shared hit=44381
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..34622.91 rows=4094 width=439) (actual time=0.049..29.855 rows=4000 loops=1)
          Buffers: shared hit=19952
          ->  Limit  (cost=0.42..429.64 rows=4094 width=16) (actual time=0.027..3.294 rows=4000 loops=1)
                Buffers: shared hit=3952
                ->  Result  (cost=0.42..429.64 rows=4094 width=16) (actual time=0.027..2.899 rows=4000 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=3952
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..429.64 rows=4094 width=16) (actual time=0.025..2.291 rows=4000 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                            Heap Fetches: 4000
                            Buffers: shared hit=3952
          ->  Memoize  (cost=0.43..8.45 rows=1 width=439) (actual time=0.006..0.006 rows=1 loops=4000)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 4000  Evictions: 0  Overflows: 0  Memory Usage: 1582kB
                Buffers: shared hit=16000
                ->  Limit  (cost=0.42..8.44 rows=1 width=439) (actual time=0.004..0.004 rows=1 loops=4000)
                      Buffers: shared hit=16000
                      ->  Result  (cost=0.42..8.44 rows=1 width=439) (actual time=0.004..0.004 rows=1 loops=4000)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=16000
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=439) (actual time=0.003..0.003 rows=1 loops=4000)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=16000
  ->  Sort  (cost=127.20..127.20 rows=1 width=337) (actual time=62.285..62.296 rows=51 loops=1)
        Sort Key: r.updated_at DESC, r.id DESC
        Sort Method: top-N heapsort  Memory: 66kB
        Buffers: shared hit=44381
        ->  Result  (cost=0.73..127.19 rows=1 width=337) (actual time=0.092..59.900 rows=4000 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=44381
              ->  Nested Loop Semi Join  (cost=0.73..127.18 rows=1 width=310) (actual time=0.079..57.677 rows=4000 loops=1)
                    Buffers: shared hit=44381
                    ->  Nested Loop Left Join  (cost=0.30..118.71 rows=1 width=310) (actual time=0.062..46.873 rows=4000 loops=1)
                          Buffers: shared hit=28380
                          ->  Nested Loop  (cost=0.15..110.53 rows=1 width=302) (actual time=0.059..41.207 rows=4000 loops=1)
                                Buffers: shared hit=27952
                                ->  CTE Scan on s1294_drv r  (cost=0.00..102.35 rows=1 width=270) (actual time=0.052..34.651 rows=4000 loops=1)
                                      Filter: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=19952
                                ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.15..8.17 rows=1 width=64) (actual time=0.001..0.001 rows=1 loops=4000)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid))
                                      Buffers: shared hit=8000
                          ->  Result  (cost=0.15..8.17 rows=1 width=40) (actual time=0.001..0.001 rows=0 loops=4000)
                                One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                Buffers: shared hit=428
                                ->  Index Scan using groups_live_key on groups g  (cost=0.15..8.17 rows=1 width=40) (actual time=0.000..0.000 rows=0 loops=4000)
                                      Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = r.assignment_group_id))
                                      Buffers: shared hit=428
                    ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.002..0.002 rows=1 loops=4000)
                          Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r.id))
                          Heap Fetches: 4000
                          Buffers: shared hit=16001
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 0.678 ms
Execution Time: 62.621 ms
```

#### admin_p1@F1 count: other, 12.0 ms (planning 0.47 ms)

outer relation ``; rfv_num node: estimate 4094 rows/loop, actual 1001.00 rows/loop x 1 loops

```
Aggregate  (cost=34733.75..34733.76 rows=1 width=8) (actual time=11.553..11.557 rows=1 loops=1)
  Buffers: shared hit=9005
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..34622.91 rows=4094 width=439) (actual time=0.048..7.559 rows=1001 loops=1)
          Buffers: shared hit=5000
          ->  Limit  (cost=0.42..429.64 rows=4094 width=16) (actual time=0.028..0.848 rows=1001 loops=1)
                Buffers: shared hit=996
                ->  Result  (cost=0.42..429.64 rows=4094 width=16) (actual time=0.027..0.753 rows=1001 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=996
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..429.64 rows=4094 width=16) (actual time=0.026..0.615 rows=1001 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                            Heap Fetches: 1001
                            Buffers: shared hit=996
          ->  Memoize  (cost=0.43..8.45 rows=1 width=439) (actual time=0.006..0.006 rows=1 loops=1001)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 1001  Evictions: 0  Overflows: 0  Memory Usage: 396kB
                Buffers: shared hit=4004
                ->  Limit  (cost=0.42..8.44 rows=1 width=439) (actual time=0.005..0.005 rows=1 loops=1001)
                      Buffers: shared hit=4004
                      ->  Result  (cost=0.42..8.44 rows=1 width=439) (actual time=0.004..0.004 rows=1 loops=1001)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=4004
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=439) (actual time=0.003..0.003 rows=1 loops=1001)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=4004
  ->  Limit  (cost=0.43..110.82 rows=1 width=4) (actual time=0.064..11.405 rows=1001 loops=1)
        Buffers: shared hit=9005
        ->  Result  (cost=0.43..110.82 rows=1 width=4) (actual time=0.063..11.270 rows=1001 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=9005
              ->  Nested Loop Semi Join  (cost=0.43..110.82 rows=1 width=0) (actual time=0.056..11.083 rows=1001 loops=1)
                    Buffers: shared hit=9005
                    ->  CTE Scan on s1294_drv r  (cost=0.00..102.35 rows=1 width=32) (actual time=0.051..8.551 rows=1001 loops=1)
                          Filter: ((entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                          Buffers: shared hit=5000
                    ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.002..0.002 rows=1 loops=1001)
                          Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r.id))
                          Heap Fetches: 1001
                          Buffers: shared hit=4005
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.544 ms
Execution Time: 11.688 ms
```

### alice_p1@F1 (P1-P3)

value estimate (field $7, value 101): planner 4094 rows, actual 4000

#### alice_p1@F1 probe: driven, 2.6 ms (planning 0.11 ms)

outer relation `rfv_num/rfv_num_value`; rfv_num node: estimate 4094 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Aggregate  (cost=480.81..480.82 rows=1 width=8) (actual time=2.560..2.561 rows=1 loops=1)
  Buffers: shared hit=3952
  ->  Limit  (cost=0.42..429.64 rows=4094 width=4) (actual time=0.023..2.275 rows=4000 loops=1)
        Buffers: shared hit=3952
        ->  Result  (cost=0.42..429.64 rows=4094 width=4) (actual time=0.023..1.930 rows=4000 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
              Buffers: shared hit=3952
              ->  Index Only Scan using rfv_num_value on rfv_num  (cost=0.42..429.64 rows=4094 width=0) (actual time=0.019..1.455 rows=4000 loops=1)
                    Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                    Heap Fetches: 4000
                    Buffers: shared hit=3952
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning Time: 0.100 ms
Execution Time: 2.582 ms
```

probe 4000 < k = 8001: driven page and count (P2, P3)

#### alice_p1@F1 page: other, 40.5 ms (planning 1.26 ms)

outer relation ``; rfv_num node: estimate 4094 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Nested Loop Left Join  (cost=35022.30..35043.78 rows=1 width=345) (actual time=35.090..35.504 rows=51 loops=1)
  Buffers: shared hit=21013
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..34622.91 rows=4094 width=439) (actual time=0.080..28.258 rows=4000 loops=1)
          Buffers: shared hit=19952
          ->  Limit  (cost=0.42..429.64 rows=4094 width=16) (actual time=0.040..3.231 rows=4000 loops=1)
                Buffers: shared hit=3952
                ->  Result  (cost=0.42..429.64 rows=4094 width=16) (actual time=0.040..2.815 rows=4000 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=3952
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..429.64 rows=4094 width=16) (actual time=0.039..2.281 rows=4000 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                            Heap Fetches: 4000
                            Buffers: shared hit=3952
          ->  Memoize  (cost=0.43..8.45 rows=1 width=439) (actual time=0.005..0.006 rows=1 loops=4000)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 4000  Evictions: 0  Overflows: 0  Memory Usage: 1582kB
                Buffers: shared hit=16000
                ->  Limit  (cost=0.42..8.44 rows=1 width=439) (actual time=0.004..0.004 rows=1 loops=4000)
                      Buffers: shared hit=16000
                      ->  Result  (cost=0.42..8.44 rows=1 width=439) (actual time=0.004..0.004 rows=1 loops=4000)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=16000
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=439) (actual time=0.003..0.003 rows=1 loops=4000)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=16000
  ->  Nested Loop  (cost=399.23..412.67 rows=1 width=310) (actual time=35.067..35.315 rows=51 loops=1)
        Buffers: shared hit=20911
        ->  Subquery Scan on x  (cost=399.07..399.15 rows=1 width=278) (actual time=35.029..35.115 rows=51 loops=1)
              Filter: (x.tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)
              Buffers: shared hit=20809
              ->  Limit  (cost=399.07..399.08 rows=3 width=278) (actual time=35.020..35.052 rows=51 loops=1)
                    Buffers: shared hit=20809
                    ->  Sort  (cost=399.07..399.08 rows=3 width=278) (actual time=35.018..35.043 rows=51 loops=1)
                          Sort Key: r.updated_at DESC, r.id DESC
                          Sort Method: quicksort  Memory: 50kB
                          Buffers: shared hit=20809
                          ->  Append  (cost=121.07..399.05 rows=3 width=278) (actual time=33.167..34.987 rows=51 loops=1)
                                Buffers: shared hit=20809
                                ->  Limit  (cost=121.07..121.07 rows=1 width=278) (actual time=33.165..33.187 rows=51 loops=1)
                                      Buffers: shared hit=20809
                                      ->  Sort  (cost=121.07..121.07 rows=1 width=278) (actual time=33.164..33.179 rows=51 loops=1)
                                            Sort Key: r.updated_at DESC, r.id DESC
                                            Sort Method: top-N heapsort  Memory: 66kB
                                            Buffers: shared hit=20809
                                            ->  Result  (cost=0.43..121.06 rows=1 width=278) (actual time=0.231..33.007 rows=214 loops=1)
                                                  One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                                  Buffers: shared hit=20809
                                                  ->  Nested Loop Semi Join  (cost=0.43..121.06 rows=1 width=270) (actual time=0.226..32.929 rows=214 loops=1)
                                                        Buffers: shared hit=20809
                                                        ->  CTE Scan on s1294_drv r  (cost=0.00..112.59 rows=1 width=270) (actual time=0.215..32.250 rows=214 loops=1)
                                                              Filter: ((assignment_group_id IS NOT NULL) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                              Rows Removed by Filter: 3786
                                                              Buffers: shared hit=19952
                                                        ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.002..0.002 rows=1 loops=214)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r.id))
                                                              Heap Fetches: 214
                                                              Buffers: shared hit=857
                                ->  Limit  (cost=131.30..131.30 rows=1 width=278) (actual time=0.883..0.888 rows=0 loops=1)
                                      ->  Sort  (cost=131.30..131.30 rows=1 width=278) (actual time=0.881..0.885 rows=0 loops=1)
                                            Sort Key: r_1.updated_at DESC, r_1.id DESC
                                            Sort Method: quicksort  Memory: 25kB
                                            ->  Result  (cost=0.43..131.29 rows=1 width=278) (actual time=0.863..0.865 rows=0 loops=1)
                                                  One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                                  ->  Nested Loop Semi Join  (cost=0.43..131.29 rows=1 width=270) (actual time=0.859..0.861 rows=0 loops=1)
                                                        ->  CTE Scan on s1294_drv r_1  (cost=0.00..122.82 rows=1 width=270) (actual time=0.857..0.857 rows=0 loops=1)
                                                              Filter: ((requester_id IS NOT NULL) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                              Rows Removed by Filter: 4000
                                                        ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_1.id))
                                                              Heap Fetches: 0
                                ->  Limit  (cost=146.65..146.66 rows=1 width=278) (actual time=0.893..0.899 rows=0 loops=1)
                                      ->  Sort  (cost=146.65..146.66 rows=1 width=278) (actual time=0.892..0.897 rows=0 loops=1)
                                            Sort Key: r_2.updated_at DESC, r_2.id DESC
                                            Sort Method: quicksort  Memory: 25kB
                                            ->  Result  (cost=0.43..146.64 rows=1 width=278) (actual time=0.875..0.879 rows=0 loops=1)
                                                  One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                                  ->  Nested Loop Semi Join  (cost=0.43..146.64 rows=1 width=270) (actual time=0.869..0.871 rows=0 loops=1)
                                                        ->  CTE Scan on s1294_drv r_2  (cost=0.00..138.17 rows=1 width=270) (actual time=0.868..0.868 rows=0 loops=1)
                                                              Filter: ((requester_id IS NOT NULL) AND (state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                              Rows Removed by Filter: 4000
                                                        ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                              Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_2.id))
                                                              Heap Fetches: 0
        ->  Index Scan using entity_definitions_pkey on entity_definitions d  (cost=0.16..8.18 rows=1 width=64) (actual time=0.002..0.002 rows=1 loops=51)
              Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.entity_definition_id))
              Buffers: shared hit=102
  ->  Index Scan using groups_live_key on groups g  (cost=0.16..8.18 rows=1 width=40) (actual time=0.001..0.001 rows=1 loops=51)
        Index Cond: ((tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid) AND (id = x.assignment_group_id))
        Buffers: shared hit=102
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=10
Planning Time: 1.187 ms
Execution Time: 35.922 ms
```

#### alice_p1@F1 count: other, 36.7 ms (planning 0.76 ms)

outer relation ``; rfv_num node: estimate 4094 rows/loop, actual 4000.00 rows/loop x 1 loops

```
Aggregate  (cost=35022.01..35022.02 rows=1 width=8) (actual time=40.668..40.678 rows=1 loops=1)
  Buffers: shared hit=20809
  CTE s1294_drv
    ->  Nested Loop  (cost=0.85..34622.91 rows=4094 width=439) (actual time=0.050..33.392 rows=4000 loops=1)
          Buffers: shared hit=19952
          ->  Limit  (cost=0.42..429.64 rows=4094 width=16) (actual time=0.029..3.807 rows=4000 loops=1)
                Buffers: shared hit=3952
                ->  Result  (cost=0.42..429.64 rows=4094 width=16) (actual time=0.028..3.368 rows=4000 loops=1)
                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                      Buffers: shared hit=3952
                      ->  Index Only Scan using rfv_num_value on rfv_num v0  (cost=0.42..429.64 rows=4094 width=16) (actual time=0.027..2.785 rows=4000 loops=1)
                            Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision))
                            Heap Fetches: 4000
                            Buffers: shared hit=3952
          ->  Memoize  (cost=0.43..8.45 rows=1 width=439) (actual time=0.006..0.007 rows=1 loops=4000)
                Cache Key: v0.record_id
                Cache Mode: binary
                Hits: 0  Misses: 4000  Evictions: 0  Overflows: 0  Memory Usage: 1582kB
                Buffers: shared hit=16000
                ->  Limit  (cost=0.42..8.44 rows=1 width=439) (actual time=0.005..0.005 rows=1 loops=4000)
                      Buffers: shared hit=16000
                      ->  Result  (cost=0.42..8.44 rows=1 width=439) (actual time=0.005..0.005 rows=1 loops=4000)
                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                            Buffers: shared hit=16000
                            ->  Index Scan using records_pkey on records r1  (cost=0.42..8.44 rows=1 width=439) (actual time=0.004..0.004 rows=1 loops=4000)
                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (id = v0.record_id))
                                  Buffers: shared hit=16000
  ->  Limit  (cost=0.43..399.06 rows=3 width=4) (actual time=0.160..40.609 rows=214 loops=1)
        Buffers: shared hit=20809
        ->  Result  (cost=0.43..399.06 rows=3 width=4) (actual time=0.160..40.575 rows=214 loops=1)
              Buffers: shared hit=20809
              ->  Append  (cost=0.43..399.03 rows=3 width=0) (actual time=0.159..40.522 rows=214 loops=1)
                    Buffers: shared hit=20809
                    ->  Subquery Scan on "*SELECT* 1"  (cost=0.43..121.07 rows=1 width=0) (actual time=0.159..38.890 rows=214 loops=1)
                          Buffers: shared hit=20809
                          ->  Limit  (cost=0.43..121.06 rows=1 width=4) (actual time=0.158..38.841 rows=214 loops=1)
                                Buffers: shared hit=20809
                                ->  Result  (cost=0.43..121.06 rows=1 width=4) (actual time=0.158..38.805 rows=214 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      Buffers: shared hit=20809
                                      ->  Nested Loop Semi Join  (cost=0.43..121.06 rows=1 width=0) (actual time=0.152..38.744 rows=214 loops=1)
                                            Buffers: shared hit=20809
                                            ->  CTE Scan on s1294_drv r  (cost=0.00..112.59 rows=1 width=32) (actual time=0.146..37.890 rows=214 loops=1)
                                                  Filter: ((assignment_group_id IS NOT NULL) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (assignment_group_id = '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                  Rows Removed by Filter: 3786
                                                  Buffers: shared hit=19952
                                            ->  Index Only Scan using rfv_num_value on rfv_num v  (cost=0.42..8.45 rows=1 width=32) (actual time=0.003..0.003 rows=1 loops=214)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r.id))
                                                  Heap Fetches: 214
                                                  Buffers: shared hit=857
                    ->  Subquery Scan on "*SELECT* 2"  (cost=0.43..131.30 rows=1 width=0) (actual time=0.753..0.755 rows=0 loops=1)
                          ->  Limit  (cost=0.43..131.29 rows=1 width=4) (actual time=0.752..0.754 rows=0 loops=1)
                                ->  Result  (cost=0.43..131.29 rows=1 width=4) (actual time=0.751..0.753 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.43..131.29 rows=1 width=0) (actual time=0.749..0.750 rows=0 loops=1)
                                            ->  CTE Scan on s1294_drv r_1  (cost=0.00..122.82 rows=1 width=32) (actual time=0.748..0.748 rows=0 loops=1)
                                                  Filter: ((requester_id IS NOT NULL) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                  Rows Removed by Filter: 4000
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_1  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_1.id))
                                                  Heap Fetches: 0
                    ->  Subquery Scan on "*SELECT* 3"  (cost=0.43..146.65 rows=1 width=0) (actual time=0.798..0.799 rows=0 loops=1)
                          ->  Limit  (cost=0.43..146.64 rows=1 width=4) (actual time=0.797..0.798 rows=0 loops=1)
                                ->  Result  (cost=0.43..146.64 rows=1 width=4) (actual time=0.796..0.797 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-4000-8000-0000000000a1'::uuid)
                                      ->  Nested Loop Semi Join  (cost=0.43..146.64 rows=1 width=0) (actual time=0.793..0.793 rows=0 loops=1)
                                            ->  CTE Scan on s1294_drv r_2  (cost=0.00..138.17 rows=1 width=32) (actual time=0.792..0.792 rows=0 loops=1)
                                                  Filter: ((requester_id IS NOT NULL) AND (state = ANY ('{new}'::text[])) AND ((assignment_group_id IS NULL) OR (assignment_group_id <> '01a24b7f-5ca1-75da-babf-e826a9d9e612'::uuid)) AND ((requester_id IS NULL) OR (requester_id <> '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid)) AND (entity_definition_id = '3615a881-d1d5-4d44-af2c-a22a56c70699'::uuid) AND (requester_id = '01a24b7f-5c99-7bfa-914b-c82b8684997c'::uuid) AND (tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid))
                                                  Rows Removed by Filter: 4000
                                            ->  Index Only Scan using rfv_num_value on rfv_num v_2  (cost=0.42..8.45 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = '00000000-0000-4000-8000-0000000000a1'::uuid) AND (field_id = '01a24b81-7c66-760b-8308-6d6d18cb7536'::uuid) AND (value = '101'::double precision) AND (record_id = r_2.id))
                                                  Heap Fetches: 0
Settings: plan_cache_mode = 'force_custom_plan', jit = 'off', max_parallel_workers_per_gather = '0'
Planning:
  Buffers: shared hit=10
Planning Time: 0.711 ms
Execution Time: 40.884 ms
```

| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1 | P1-P3 | 1085 | 116.0 / 147.8 | 24.0 / 32.8 | 145.7 / 186.0 | 0 (0.0%) | probe 2.5 / 3.1, driven 1085 of 1085 |
| alice_p1 | P1-P3 | 1153 | 66.6 / 93.5 | 63.4 / 91.0 | 133.6 / 193.5 | 0 (0.0%) | probe 2.5 / 3.7, driven 1153 of 1153 |
| admin_p3 | P1-P3 | 9451 | 3.9 / 5.5 | 5.2 / 7.5 | 16.3 / 22.7 | 0 (0.0%) | probe 5.4 / 7.2, driven 0 of 9451 |
| alice_p3 | P1-P3 | 4800 | 7.2 / 9.6 | 17.9 / 23.8 | 32.8 / 42.0 | 0 (0.0%) | probe 5.8 / 7.3, driven 0 of 4800 |
| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |
|---|---|---|---|---|---|---|---|
| admin_p1@F1 | P1-P3 | 1005 | 122.9 / 165.0 | 25.0 / 34.5 | 156.7 / 203.7 | 0 (0.0%) | probe 5.1 / 6.7, driven 1005 of 1005 |
| alice_p1@F1 | P1-P3 | 1139 | 67.6 / 85.7 | 64.7 / 80.1 | 140.3 / 168.7 | 0 (0.0%) | probe 5.2 / 6.2, driven 1139 of 1139 |
