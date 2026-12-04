# TICK-1048 / TICK-1083 / TICK-1098 plans (EXPLAIN (ANALYZE, BUFFERS, SETTINGS) as nava_app)

### Cell parallel-A, unbudgeted count: a50, pw = 1 (enable_nestloop = off)

```sql
SELECT count(*) FROM (SELECT 1 FROM ((SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND (((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND (((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND (((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND ((EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $6::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($7::uuid[]))))) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid))) LIMIT 1001)) u LIMIT 1001) c
```

```
Aggregate  (cost=373032.63..373032.64 rows=1 width=8) (actual time=829.571..868.642 rows=1 loops=1)
  Buffers: shared hit=143946, temp read=14069 written=14192
  I/O Timings: temp read=46.868 write=172.305
  ->  Limit  (cost=31662.75..373020.11 rows=1001 width=4) (actual time=447.368..868.506 rows=100 loops=1)
        Buffers: shared hit=143946, temp read=14069 written=14192
        I/O Timings: temp read=46.868 write=172.305
        ->  Result  (cost=31662.75..376430.28 rows=1011 width=4) (actual time=447.366..868.472 rows=100 loops=1)
              Buffers: shared hit=143946, temp read=14069 written=14192
              I/O Timings: temp read=46.868 write=172.305
              ->  Append  (cost=31662.75..376420.17 rows=1011 width=0) (actual time=447.365..868.420 rows=100 loops=1)
                    Buffers: shared hit=143946, temp read=14069 written=14192
                    I/O Timings: temp read=46.868 write=172.305
                    ->  Subquery Scan on "*SELECT* 1"  (cost=31662.75..32123.35 rows=1001 width=0) (actual time=447.363..513.677 rows=100 loops=1)
                          Buffers: shared hit=126783, temp read=7671 written=7756
                          I/O Timings: temp read=25.215 write=100.230
                          ->  Limit  (cost=31662.75..32113.34 rows=1001 width=4) (actual time=447.360..513.624 rows=100 loops=1)
                                Buffers: shared hit=126783, temp read=7671 written=7756
                                I/O Timings: temp read=25.215 write=100.230
                                ->  Gather  (cost=31662.75..40537.22 rows=19715 width=4) (actual time=447.359..513.591 rows=100 loops=1)
                                      Workers Planned: 2
                                      Workers Launched: 2
                                      Buffers: shared hit=126783, temp read=7671 written=7756
                                      I/O Timings: temp read=25.215 write=100.230
                                      ->  Result  (cost=30662.75..37565.72 rows=8215 width=4) (actual time=434.282..481.510 rows=33 loops=3)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '8f0f55b4-c920-4cd2-ac97-49d1a48b4604'::uuid)
                                            Buffers: shared hit=126783, temp read=7671 written=7756
                                            I/O Timings: temp read=25.215 write=100.230
                                            ->  Parallel Hash Semi Join  (cost=30662.75..37565.72 rows=8215 width=0) (actual time=434.264..481.458 rows=33 loops=3)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=126783, temp read=7671 written=7756
                                                  I/O Timings: temp read=25.215 write=100.230
                                                  ->  Parallel Index Only Scan using records_list_group on records r  (cost=0.55..5520.73 rows=21383 width=32) (actual time=0.196..85.695 rows=66793 loops=3)
                                                        Index Cond: ((tenant_id = '8f0f55b4-c920-4cd2-ac97-49d1a48b4604'::uuid) AND (entity_definition_id = '01a24226-359b-774b-82af-bb733e7350eb'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,1ac5587c-a798-462b-b51f-455011b9607d}'::uuid[])))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=109651
                                                  ->  Parallel Hash  (cost=28029.47..28029.47 rows=136138 width=32) (actual time=305.117..305.120 rows=234155 loops=3)
                                                        Buckets: 131072 (originally 131072)  Batches: 8 (originally 4)  Memory Usage: 6592kB
                                                        Buffers: shared hit=17074, temp read=2475 written=6432
                                                        I/O Timings: temp read=8.253 write=83.318
                                                        ->  Parallel Seq Scan on rfv_num v  (cost=0.00..28029.47 rows=136138 width=32) (actual time=59.113..155.400 rows=234155 loops=3)
                                                              Filter: ((tenant_id = '8f0f55b4-c920-4cd2-ac97-49d1a48b4604'::uuid) AND (field_id = '84322ca0-3525-4b6b-8590-7086c69b9d70'::uuid) AND (value = '1'::double precision))
                                                              Rows Removed by Filter: 266667
                                                              Buffers: shared hit=17074
                    ->  Subquery Scan on "*SELECT* 2"  (cost=49685.83..51989.27 rows=5 width=0) (actual time=0.085..0.091 rows=0 loops=1)
                          Buffers: shared hit=4
                          ->  Limit  (cost=49685.83..51989.22 rows=5 width=4) (actual time=0.083..0.088 rows=0 loops=1)
                                Buffers: shared hit=4
                                ->  Result  (cost=49685.83..51989.22 rows=5 width=4) (actual time=0.079..0.084 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '8f0f55b4-c920-4cd2-ac97-49d1a48b4604'::uuid)
                                      Buffers: shared hit=4
                                      ->  Hash Semi Join  (cost=49685.83..51989.22 rows=5 width=0) (actual time=0.059..0.063 rows=0 loops=1)
                                            Hash Cond: (r_1.id = v_1.record_id)
                                            Buffers: shared hit=4
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.55..67.83 rows=12 width=32) (actual time=0.058..0.058 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '8f0f55b4-c920-4cd2-ac97-49d1a48b4604'::uuid) AND (entity_definition_id = '01a24226-359b-774b-82af-bb733e7350eb'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '4521b93b-0d9b-48f6-8e27-c05a2e703f52'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,1ac5587c-a798-462b-b51f-455011b9607d}'::uuid[])))
                                                  Buffers: shared hit=4
                                            ->  Hash  (cost=43367.12..43367.12 rows=326732 width=32) (never executed)
                                                  ->  Seq Scan on rfv_num v_1  (cost=0.00..43367.12 rows=326732 width=32) (never executed)
                                                        Filter: ((tenant_id = '8f0f55b4-c920-4cd2-ac97-49d1a48b4604'::uuid) AND (field_id = '84322ca0-3525-4b6b-8590-7086c69b9d70'::uuid) AND (value = '1'::double precision))
                    ->  Subquery Scan on "*SELECT* 3"  (cost=49685.83..51977.44 rows=4 width=0) (actual time=0.034..0.036 rows=0 loops=1)
                          Buffers: shared hit=4
                          ->  Limit  (cost=49685.83..51977.40 rows=4 width=4) (actual time=0.033..0.035 rows=0 loops=1)
                                Buffers: shared hit=4
                                ->  Result  (cost=49685.83..51977.40 rows=4 width=4) (actual time=0.032..0.034 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '8f0f55b4-c920-4cd2-ac97-49d1a48b4604'::uuid)
                                      Buffers: shared hit=4
                                      ->  Hash Semi Join  (cost=49685.83..51977.40 rows=4 width=0) (actual time=0.027..0.028 rows=0 loops=1)
                                            Hash Cond: (r_2.id = v_2.record_id)
                                            Buffers: shared hit=4
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.55..56.02 rows=10 width=32) (actual time=0.026..0.026 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = '8f0f55b4-c920-4cd2-ac97-49d1a48b4604'::uuid) AND (entity_definition_id = '01a24226-359b-774b-82af-bb733e7350eb'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '4521b93b-0d9b-48f6-8e27-c05a2e703f52'::uuid))
                                                  Filter: (((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,1ac5587c-a798-462b-b51f-455011b9607d}'::uuid[]))) AND ((requester_id IS NULL) OR (requester_id <> '4521b93b-0d9b-48f6-8e27-c05a2e703f52'::uuid)))
                                                  Buffers: shared hit=4
                                            ->  Hash  (cost=43367.12..43367.12 rows=326732 width=32) (never executed)
                                                  ->  Seq Scan on rfv_num v_2  (cost=0.00..43367.12 rows=326732 width=32) (never executed)
                                                        Filter: ((tenant_id = '8f0f55b4-c920-4cd2-ac97-49d1a48b4604'::uuid) AND (field_id = '84322ca0-3525-4b6b-8590-7086c69b9d70'::uuid) AND (value = '1'::double precision))
                    ->  Subquery Scan on "*SELECT* 4"  (cost=31686.13..240325.05 rows=1 width=0) (actual time=338.599..354.559 rows=0 loops=1)
                          Buffers: shared hit=17155, temp read=6398 written=6436
                          I/O Timings: temp read=21.653 write=72.075
                          ->  Limit  (cost=31686.13..240325.04 rows=1 width=4) (actual time=338.595..354.553 rows=0 loops=1)
                                Buffers: shared hit=17155, temp read=6398 written=6436
                                I/O Timings: temp read=21.653 write=72.075
                                ->  Gather  (cost=31686.13..240325.04 rows=1 width=4) (actual time=338.591..354.546 rows=0 loops=1)
                                      Workers Planned: 2
                                      Workers Launched: 2
                                      Buffers: shared hit=17155, temp read=6398 written=6436
                                      I/O Timings: temp read=21.653 write=72.075
                                      ->  Result  (cost=30686.13..239324.94 rows=1 width=4) (actual time=327.320..327.334 rows=0 loops=3)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '8f0f55b4-c920-4cd2-ac97-49d1a48b4604'::uuid)
                                            Buffers: shared hit=17155, temp read=6398 written=6436
                                            I/O Timings: temp read=21.653 write=72.075
                                            ->  Parallel Hash Semi Join  (cost=30686.13..239324.94 rows=1 width=0) (actual time=327.301..327.313 rows=0 loops=3)
                                                  Hash Cond: (r_3.id = v_3.record_id)
                                                  Buffers: shared hit=17155, temp read=6398 written=6436
                                                  I/O Timings: temp read=21.653 write=72.075
                                                  ->  Hash Semi Join  (cost=23.93..207729.73 rows=1 width=48) (actual time=0.178..0.185 rows=0 loops=3)
                                                        Hash Cond: (r_3.id = acl_share.record_id)
                                                        Buffers: shared hit=23
                                                        ->  Parallel Seq Scan on records r_3  (cost=0.00..207555.12 rows=57402 width=32) (actual time=0.060..0.061 rows=1 loops=3)
                                                              Filter: (((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,1ac5587c-a798-462b-b51f-455011b9607d}'::uuid[]))) AND ((requester_id IS NULL) OR (requester_id <> '4521b93b-0d9b-48f6-8e27-c05a2e703f52'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '4521b93b-0d9b-48f6-8e27-c05a2e703f52'::uuid)) AND (tenant_id = '8f0f55b4-c920-4cd2-ac97-49d1a48b4604'::uuid) AND (entity_definition_id = '01a24226-359b-774b-82af-bb733e7350eb'::uuid))
                                                              Rows Removed by Filter: 0
                                                              Buffers: shared hit=3
                                                        ->  Hash  (cost=23.92..23.92 rows=1 width=32) (actual time=0.097..0.102 rows=0 loops=3)
                                                              Buckets: 1024  Batches: 1  Memory Usage: 8kB
                                                              Buffers: shared hit=20
                                                              ->  Bitmap Heap Scan on record_shares acl_share  (cost=12.89..23.92 rows=1 width=32) (actual time=0.095..0.099 rows=0 loops=3)
                                                                    Recheck Cond: (((tenant_id = '8f0f55b4-c920-4cd2-ac97-49d1a48b4604'::uuid) AND (principal_id = '4521b93b-0d9b-48f6-8e27-c05a2e703f52'::uuid)) OR ((tenant_id = '8f0f55b4-c920-4cd2-ac97-49d1a48b4604'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,1ac5587c-a798-462b-b51f-455011b9607d}'::uuid[]))))
                                                                    Filter: (((principal_kind = 'user'::text) AND (principal_id = '4521b93b-0d9b-48f6-8e27-c05a2e703f52'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,1ac5587c-a798-462b-b51f-455011b9607d}'::uuid[]))))
                                                                    Buffers: shared hit=20
                                                                    ->  BitmapOr  (cost=12.89..12.89 rows=3 width=0) (actual time=0.092..0.094 rows=0 loops=3)
                                                                          Buffers: shared hit=20
                                                                          ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (actual time=0.070..0.070 rows=0 loops=3)
                                                                                Index Cond: ((tenant_id = '8f0f55b4-c920-4cd2-ac97-49d1a48b4604'::uuid) AND (principal_id = '4521b93b-0d9b-48f6-8e27-c05a2e703f52'::uuid))
                                                                                Buffers: shared hit=8
                                                                          ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..8.59 rows=2 width=0) (actual time=0.020..0.020 rows=0 loops=3)
                                                                                Index Cond: ((tenant_id = '8f0f55b4-c920-4cd2-ac97-49d1a48b4604'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,1ac5587c-a798-462b-b51f-455011b9607d}'::uuid[])))
                                                                                Buffers: shared hit=12
                                                  ->  Parallel Hash  (cost=28029.47..28029.47 rows=136138 width=32) (actual time=274.943..274.945 rows=234155 loops=3)
                                                        Buckets: 131072 (originally 131072)  Batches: 8 (originally 4)  Memory Usage: 6592kB
                                                        Buffers: shared hit=17074, temp read=2484 written=6436
                                                        I/O Timings: temp read=7.348 write=72.075
                                                        ->  Parallel Seq Scan on rfv_num v_3  (cost=0.00..28029.47 rows=136138 width=32) (actual time=49.124..140.485 rows=234155 loops=3)
                                                              Filter: ((tenant_id = '8f0f55b4-c920-4cd2-ac97-49d1a48b4604'::uuid) AND (field_id = '84322ca0-3525-4b6b-8590-7086c69b9d70'::uuid) AND (value = '1'::double precision))
                                                              Rows Removed by Filter: 266667
                                                              Buffers: shared hit=17074
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off', enable_nestloop = 'off'
Planning:
  Buffers: shared hit=4
Planning Time: 2.750 ms
Execution Time: 868.950 ms
```
