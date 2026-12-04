# TICK-1048 / TICK-1083 / TICK-1098 plans (EXPLAIN (ANALYZE, BUFFERS, SETTINGS) as nava_app)

### Cell parallel-A, unbudgeted count: a50, pw = 1 (enable_nestloop = off)

```sql
SELECT count(*) FROM (SELECT 1 FROM ((SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND (((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND (((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND (((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::double precision) AND ((EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $6::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($7::uuid[]))))) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid))) LIMIT 1001)) u LIMIT 1001) c
```

```
Aggregate  (cost=373577.98..373577.99 rows=1 width=8) (actual time=762.865..795.197 rows=1 loops=1)
  Buffers: shared hit=143907, temp read=14071 written=14204
  I/O Timings: temp read=39.303 write=195.194
  ->  Limit  (cost=31692.79..373565.47 rows=1001 width=4) (actual time=394.829..795.125 rows=100 loops=1)
        Buffers: shared hit=143907, temp read=14071 written=14204
        I/O Timings: temp read=39.303 write=195.194
        ->  Result  (cost=31692.79..376639.25 rows=1010 width=4) (actual time=394.827..795.091 rows=100 loops=1)
              Buffers: shared hit=143907, temp read=14071 written=14204
              I/O Timings: temp read=39.303 write=195.194
              ->  Append  (cost=31692.79..376629.15 rows=1010 width=0) (actual time=394.825..795.034 rows=100 loops=1)
                    Buffers: shared hit=143907, temp read=14071 written=14204
                    I/O Timings: temp read=39.303 write=195.194
                    ->  Subquery Scan on "*SELECT* 1"  (cost=31692.79..32163.50 rows=1001 width=0) (actual time=394.823..473.721 rows=100 loops=1)
                          Buffers: shared hit=126744, temp read=7677 written=7772
                          I/O Timings: temp read=24.457 write=81.982
                          ->  Limit  (cost=31692.79..32153.49 rows=1001 width=4) (actual time=394.821..473.670 rows=100 loops=1)
                                Buffers: shared hit=126744, temp read=7677 written=7772
                                I/O Timings: temp read=24.457 write=81.982
                                ->  Gather  (cost=31692.79..40026.73 rows=18108 width=4) (actual time=394.820..473.639 rows=100 loops=1)
                                      Workers Planned: 2
                                      Workers Launched: 2
                                      Buffers: shared hit=126744, temp read=7677 written=7772
                                      I/O Timings: temp read=24.457 write=81.982
                                      ->  Result  (cost=30692.79..37215.93 rows=7545 width=4) (actual time=398.425..444.620 rows=33 loops=3)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid)
                                            Buffers: shared hit=126744, temp read=7677 written=7772
                                            I/O Timings: temp read=24.457 write=81.982
                                            ->  Parallel Hash Semi Join  (cost=30692.79..37215.93 rows=7545 width=0) (actual time=398.405..444.570 rows=33 loops=3)
                                                  Hash Cond: (r.id = v.record_id)
                                                  Buffers: shared hit=126744, temp read=7677 written=7772
                                                  I/O Timings: temp read=24.457 write=81.982
                                                  ->  Parallel Index Only Scan using records_list_group on records r  (cost=0.55..5162.00 rows=19933 width=32) (actual time=0.278..79.232 rows=66793 loops=3)
                                                        Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (entity_definition_id = '01a24231-f06e-7c43-b707-e93aa1e273b6'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,b898d491-ab60-4bde-b6a5-84807e26276d}'::uuid[])))
                                                        Heap Fetches: 0
                                                        Buffers: shared hit=109612
                                                  ->  Parallel Hash  (cost=28029.47..28029.47 rows=137661 width=32) (actual time=276.317..276.318 rows=234155 loops=3)
                                                        Buckets: 131072 (originally 131072)  Batches: 8 (originally 4)  Memory Usage: 6592kB
                                                        Buffers: shared hit=17074, temp read=2481 written=6448
                                                        I/O Timings: temp read=7.892 write=66.253
                                                        ->  Parallel Seq Scan on rfv_num v  (cost=0.00..28029.47 rows=137661 width=32) (actual time=67.144..149.529 rows=234155 loops=3)
                                                              Filter: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (field_id = '2b736bcb-1531-4226-88bc-e0dbd5cf3299'::uuid) AND (value = '1'::double precision))
                                                              Rows Removed by Filter: 266667
                                                              Buffers: shared hit=17074
                    ->  Subquery Scan on "*SELECT* 2"  (cost=49756.52..52065.83 rows=5 width=0) (actual time=0.065..0.072 rows=0 loops=1)
                          Buffers: shared hit=4
                          ->  Limit  (cost=49756.52..52065.78 rows=5 width=4) (actual time=0.064..0.070 rows=0 loops=1)
                                Buffers: shared hit=4
                                ->  Result  (cost=49756.52..52065.78 rows=5 width=4) (actual time=0.062..0.068 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid)
                                      Buffers: shared hit=4
                                      ->  Hash Semi Join  (cost=49756.52..52065.78 rows=5 width=0) (actual time=0.045..0.050 rows=0 loops=1)
                                            Hash Cond: (r_1.id = v_1.record_id)
                                            Buffers: shared hit=4
                                            ->  Index Scan using records_list_requester on records r_1  (cost=0.55..48.70 rows=12 width=32) (actual time=0.043..0.044 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (entity_definition_id = '01a24231-f06e-7c43-b707-e93aa1e273b6'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = 'de5ea696-fe1f-4ac2-8693-8bdd17228e6b'::uuid))
                                                  Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,b898d491-ab60-4bde-b6a5-84807e26276d}'::uuid[])))
                                                  Buffers: shared hit=4
                                            ->  Hash  (cost=43367.12..43367.12 rows=330387 width=32) (never executed)
                                                  ->  Seq Scan on rfv_num v_1  (cost=0.00..43367.12 rows=330387 width=32) (never executed)
                                                        Filter: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (field_id = '2b736bcb-1531-4226-88bc-e0dbd5cf3299'::uuid) AND (value = '1'::double precision))
                    ->  Subquery Scan on "*SELECT* 3"  (cost=49756.52..52057.40 rows=3 width=0) (actual time=0.024..0.028 rows=0 loops=1)
                          Buffers: shared hit=4
                          ->  Limit  (cost=49756.52..52057.37 rows=3 width=4) (actual time=0.023..0.027 rows=0 loops=1)
                                Buffers: shared hit=4
                                ->  Result  (cost=49756.52..52057.37 rows=3 width=4) (actual time=0.022..0.025 rows=0 loops=1)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid)
                                      Buffers: shared hit=4
                                      ->  Hash Semi Join  (cost=49756.52..52057.37 rows=3 width=0) (actual time=0.018..0.020 rows=0 loops=1)
                                            Hash Cond: (r_2.id = v_2.record_id)
                                            Buffers: shared hit=4
                                            ->  Index Scan using records_list_assignee on records r_2  (cost=0.55..40.33 rows=9 width=32) (actual time=0.017..0.017 rows=0 loops=1)
                                                  Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (entity_definition_id = '01a24231-f06e-7c43-b707-e93aa1e273b6'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = 'de5ea696-fe1f-4ac2-8693-8bdd17228e6b'::uuid))
                                                  Filter: (((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,b898d491-ab60-4bde-b6a5-84807e26276d}'::uuid[]))) AND ((requester_id IS NULL) OR (requester_id <> 'de5ea696-fe1f-4ac2-8693-8bdd17228e6b'::uuid)))
                                                  Buffers: shared hit=4
                                            ->  Hash  (cost=43367.12..43367.12 rows=330387 width=32) (never executed)
                                                  ->  Seq Scan on rfv_num v_2  (cost=0.00..43367.12 rows=330387 width=32) (never executed)
                                                        Filter: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (field_id = '2b736bcb-1531-4226-88bc-e0dbd5cf3299'::uuid) AND (value = '1'::double precision))
                    ->  Subquery Scan on "*SELECT* 4"  (cost=31716.17..240337.37 rows=1 width=0) (actual time=307.190..321.171 rows=0 loops=1)
                          Buffers: shared hit=17155, temp read=6394 written=6432
                          I/O Timings: temp read=14.846 write=113.213
                          ->  Limit  (cost=31716.17..240337.36 rows=1 width=4) (actual time=307.186..321.166 rows=0 loops=1)
                                Buffers: shared hit=17155, temp read=6394 written=6432
                                I/O Timings: temp read=14.846 write=113.213
                                ->  Gather  (cost=31716.17..240337.36 rows=1 width=4) (actual time=307.184..321.162 rows=0 loops=1)
                                      Workers Planned: 2
                                      Workers Launched: 2
                                      Buffers: shared hit=17155, temp read=6394 written=6432
                                      I/O Timings: temp read=14.846 write=113.213
                                      ->  Result  (cost=30716.17..239337.26 rows=1 width=4) (actual time=297.565..297.577 rows=0 loops=3)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid)
                                            Buffers: shared hit=17155, temp read=6394 written=6432
                                            I/O Timings: temp read=14.846 write=113.213
                                            ->  Parallel Hash Semi Join  (cost=30716.17..239337.26 rows=1 width=0) (actual time=297.553..297.564 rows=0 loops=3)
                                                  Hash Cond: (r_3.id = v_3.record_id)
                                                  Buffers: shared hit=17155, temp read=6394 written=6432
                                                  I/O Timings: temp read=14.846 write=113.213
                                                  ->  Hash Semi Join  (cost=23.93..207701.01 rows=1 width=48) (actual time=0.109..0.115 rows=0 loops=3)
                                                        Hash Cond: (r_3.id = acl_share.record_id)
                                                        Buffers: shared hit=23
                                                        ->  Parallel Seq Scan on records r_3  (cost=0.00..207531.50 rows=55461 width=32) (actual time=0.033..0.034 rows=1 loops=3)
                                                              Filter: (((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,b898d491-ab60-4bde-b6a5-84807e26276d}'::uuid[]))) AND ((requester_id IS NULL) OR (requester_id <> 'de5ea696-fe1f-4ac2-8693-8bdd17228e6b'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> 'de5ea696-fe1f-4ac2-8693-8bdd17228e6b'::uuid)) AND (tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (entity_definition_id = '01a24231-f06e-7c43-b707-e93aa1e273b6'::uuid))
                                                              Rows Removed by Filter: 0
                                                              Buffers: shared hit=3
                                                        ->  Hash  (cost=23.92..23.92 rows=1 width=32) (actual time=0.046..0.050 rows=0 loops=3)
                                                              Buckets: 1024  Batches: 1  Memory Usage: 8kB
                                                              Buffers: shared hit=20
                                                              ->  Bitmap Heap Scan on record_shares acl_share  (cost=12.89..23.92 rows=1 width=32) (actual time=0.046..0.048 rows=0 loops=3)
                                                                    Recheck Cond: (((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (principal_id = 'de5ea696-fe1f-4ac2-8693-8bdd17228e6b'::uuid)) OR ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,b898d491-ab60-4bde-b6a5-84807e26276d}'::uuid[]))))
                                                                    Filter: (((principal_kind = 'user'::text) AND (principal_id = 'de5ea696-fe1f-4ac2-8693-8bdd17228e6b'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,b898d491-ab60-4bde-b6a5-84807e26276d}'::uuid[]))))
                                                                    Buffers: shared hit=20
                                                                    ->  BitmapOr  (cost=12.89..12.89 rows=3 width=0) (actual time=0.043..0.045 rows=0 loops=3)
                                                                          Buffers: shared hit=20
                                                                          ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (actual time=0.028..0.028 rows=0 loops=3)
                                                                                Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (principal_id = 'de5ea696-fe1f-4ac2-8693-8bdd17228e6b'::uuid))
                                                                                Buffers: shared hit=8
                                                                          ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..8.59 rows=2 width=0) (actual time=0.013..0.014 rows=0 loops=3)
                                                                                Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,b898d491-ab60-4bde-b6a5-84807e26276d}'::uuid[])))
                                                                                Buffers: shared hit=12
                                                  ->  Parallel Hash  (cost=28029.47..28029.47 rows=137661 width=32) (actual time=245.301..245.302 rows=234155 loops=3)
                                                        Buckets: 131072 (originally 131072)  Batches: 8 (originally 4)  Memory Usage: 6592kB
                                                        Buffers: shared hit=17074, temp read=2481 written=6432
                                                        I/O Timings: temp read=5.203 write=113.213
                                                        ->  Parallel Seq Scan on rfv_num v_3  (cost=0.00..28029.47 rows=137661 width=32) (actual time=44.670..116.813 rows=234155 loops=3)
                                                              Filter: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (field_id = '2b736bcb-1531-4226-88bc-e0dbd5cf3299'::uuid) AND (value = '1'::double precision))
                                                              Rows Removed by Filter: 266667
                                                              Buffers: shared hit=17074
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off', enable_nestloop = 'off'
Planning:
  Buffers: shared hit=4
Planning Time: 2.727 ms
Execution Time: 795.394 ms
```

### Cell parallel-B, unbudgeted count: a6, three broad fields (server settings)

```sql
SELECT count(*) FROM (SELECT 1 FROM ((SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_bool v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::boolean) AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $10::uuid AND v.value = $11::double precision) AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $12::uuid AND v.value = $13::text COLLATE "C") AND (((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_bool v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::boolean) AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $10::uuid AND v.value = $11::double precision) AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $12::uuid AND v.value = $13::text COLLATE "C") AND (((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_bool v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::boolean) AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $10::uuid AND v.value = $11::double precision) AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $12::uuid AND v.value = $13::text COLLATE "C") AND (((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid)) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_bool v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $8::uuid AND v.value = $9::boolean) AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $10::uuid AND v.value = $11::double precision) AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $12::uuid AND v.value = $13::text COLLATE "C") AND ((EXISTS (SELECT 1 FROM record_shares acl_share WHERE acl_share.tenant_id = r.tenant_id AND acl_share.record_id = r.id AND ((acl_share.principal_kind = 'user' AND acl_share.principal_id = $6::uuid) OR (acl_share.principal_kind = 'group' AND acl_share.principal_id = ANY($7::uuid[]))))) AND NOT ((r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($3::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $4::uuid)) AND NOT ((r.assignee_id IS NOT NULL AND r.assignee_id = $5::uuid))) LIMIT 1001)) u LIMIT 1001) c
```

```
Aggregate  (cost=10667.95..10667.96 rows=1 width=8) (actual time=201.515..217.849 rows=1 loops=1)
  Buffers: shared hit=61527
  ->  Limit  (cost=8666.49..10665.93 rows=162 width=4) (actual time=115.321..217.526 rows=1001 loops=1)
        Buffers: shared hit=61527
        ->  Result  (cost=8666.49..10665.93 rows=162 width=4) (actual time=115.319..217.308 rows=1001 loops=1)
              Buffers: shared hit=61527
              ->  Append  (cost=8666.49..10664.31 rows=162 width=0) (actual time=115.317..217.008 rows=1001 loops=1)
                    Buffers: shared hit=61527
                    ->  Subquery Scan on "*SELECT* 1"  (cost=8666.49..10328.15 rows=159 width=0) (actual time=115.315..216.751 rows=1001 loops=1)
                          Buffers: shared hit=61527
                          ->  Limit  (cost=8666.49..10326.56 rows=159 width=4) (actual time=115.313..216.468 rows=1001 loops=1)
                                Buffers: shared hit=61527
                                ->  Gather  (cost=8666.49..10326.56 rows=159 width=4) (actual time=115.312..216.253 rows=1001 loops=1)
                                      Workers Planned: 1
                                      Workers Launched: 1
                                      Buffers: shared hit=61527
                                      ->  Result  (cost=7666.49..9310.66 rows=94 width=4) (actual time=110.942..195.945 rows=824 loops=2)
                                            One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid)
                                            Buffers: shared hit=61527
                                            ->  Nested Loop Semi Join  (cost=7666.49..9310.66 rows=94 width=0) (actual time=110.925..195.524 rows=824 loops=2)
                                                  Buffers: shared hit=61527
                                                  ->  Nested Loop Semi Join  (cost=7666.05..8841.06 rows=401 width=64) (actual time=110.862..166.327 rows=2042 loops=2)
                                                        Buffers: shared hit=45194
                                                        ->  Parallel Hash Semi Join  (cost=7665.62..8350.25 rows=804 width=48) (actual time=110.750..127.887 rows=4080 loops=2)
                                                              Hash Cond: (r.id = v.record_id)
                                                              Buffers: shared hit=12553
                                                              ->  Parallel Index Only Scan using records_list_group_state on records r  (cost=0.55..667.75 rows=3230 width=32) (actual time=0.073..5.758 rows=8064 loops=2)
                                                                    Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (entity_definition_id = '01a24231-f06e-7c43-b707-e93aa1e273b6'::uuid) AND (assignment_group_id IS NOT NULL) AND (assignment_group_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,b1bfe99c-7949-40e0-a5d9-5996fcb25c1a}'::uuid[])))
                                                                    Heap Fetches: 0
                                                                    Buffers: shared hit=8400
                                                              ->  Parallel Hash  (cost=6624.00..6624.00 rows=83286 width=32) (actual time=109.592..109.593 rows=99944 loops=2)
                                                                    Buckets: 262144  Batches: 1  Memory Usage: 0kB
                                                                    Buffers: shared hit=4124
                                                                    ->  Parallel Seq Scan on rfv_bool v  (cost=0.00..6624.00 rows=83286 width=32) (actual time=0.023..52.216 rows=99944 loops=2)
                                                                          Filter: (value AND (tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (field_id = '08566480-de32-4b98-8085-2ea3ee6f02ba'::uuid))
                                                                          Rows Removed by Filter: 100056
                                                                          Buffers: shared hit=4124
                                                        ->  Index Scan using rfv_text_pkey on rfv_text v_2  (cost=0.42..0.61 rows=1 width=32) (actual time=0.009..0.009 rows=1 loops=8160)
                                                              Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (record_id = v.record_id) AND (field_id = '6cfd77cf-724e-4393-8f38-99c727a7cf61'::uuid))
                                                              Filter: (value = 'x'::text COLLATE "C")
                                                              Rows Removed by Filter: 0
                                                              Buffers: shared hit=32641
                                                  ->  Index Scan using rfv_num_pkey on rfv_num v_1  (cost=0.43..1.16 rows=1 width=32) (actual time=0.014..0.014 rows=0 loops=4083)
                                                        Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (record_id = v.record_id) AND (field_id = '6a686a55-f96d-4f63-b422-45fee698d80f'::uuid))
                                                        Filter: (value = '3'::double precision)
                                                        Rows Removed by Filter: 1
                                                        Buffers: shared hit=16333
                    ->  Subquery Scan on "*SELECT* 2"  (cost=1.96..167.61 rows=1 width=0) (never executed)
                          ->  Limit  (cost=1.96..167.60 rows=1 width=4) (never executed)
                                ->  Result  (cost=1.96..167.60 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid)
                                      ->  Nested Loop Semi Join  (cost=1.96..167.60 rows=1 width=0) (never executed)
                                            Join Filter: (r_1.id = v_3.record_id)
                                            ->  Nested Loop Semi Join  (cost=1.52..166.98 rows=1 width=64) (never executed)
                                                  Join Filter: (r_1.id = v_5.record_id)
                                                  ->  Nested Loop Semi Join  (cost=1.10..165.38 rows=2 width=48) (never executed)
                                                        ->  Index Scan using records_list_requester on records r_1  (cost=0.55..48.70 rows=15 width=32) (never executed)
                                                              Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (entity_definition_id = '01a24231-f06e-7c43-b707-e93aa1e273b6'::uuid) AND (requester_id IS NOT NULL) AND (requester_id = '56b688dd-6826-4ff9-90ec-444e1184b012'::uuid))
                                                              Filter: ((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,b1bfe99c-7949-40e0-a5d9-5996fcb25c1a}'::uuid[])))
                                                        ->  Index Only Scan using rfv_num_value on rfv_num v_4  (cost=0.55..7.78 rows=1 width=32) (never executed)
                                                              Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (field_id = '6a686a55-f96d-4f63-b422-45fee698d80f'::uuid) AND (value = '3'::double precision) AND (record_id = r_1.id))
                                                              Heap Fetches: 0
                                                  ->  Index Scan using rfv_text_pkey on rfv_text v_5  (cost=0.42..0.78 rows=1 width=32) (never executed)
                                                        Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (record_id = v_4.record_id) AND (field_id = '6cfd77cf-724e-4393-8f38-99c727a7cf61'::uuid))
                                                        Filter: (value = 'x'::text COLLATE "C")
                                            ->  Index Scan using rfv_bool_pkey on rfv_bool v_3  (cost=0.42..0.60 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (record_id = v_5.record_id) AND (field_id = '08566480-de32-4b98-8085-2ea3ee6f02ba'::uuid))
                                                  Filter: value
                    ->  Subquery Scan on "*SELECT* 3"  (cost=1.96..132.70 rows=1 width=0) (never executed)
                          ->  Limit  (cost=1.96..132.69 rows=1 width=4) (never executed)
                                ->  Result  (cost=1.96..132.69 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid)
                                      ->  Nested Loop Semi Join  (cost=1.96..132.69 rows=1 width=0) (never executed)
                                            Join Filter: (r_2.id = v_6.record_id)
                                            ->  Nested Loop Semi Join  (cost=1.52..132.07 rows=1 width=64) (never executed)
                                                  Join Filter: (r_2.id = v_8.record_id)
                                                  ->  Nested Loop Semi Join  (cost=1.10..131.27 rows=1 width=48) (never executed)
                                                        ->  Index Scan using records_list_assignee on records r_2  (cost=0.55..40.33 rows=12 width=32) (never executed)
                                                              Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (entity_definition_id = '01a24231-f06e-7c43-b707-e93aa1e273b6'::uuid) AND (assignee_id IS NOT NULL) AND (assignee_id = '56b688dd-6826-4ff9-90ec-444e1184b012'::uuid))
                                                              Filter: (((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,b1bfe99c-7949-40e0-a5d9-5996fcb25c1a}'::uuid[]))) AND ((requester_id IS NULL) OR (requester_id <> '56b688dd-6826-4ff9-90ec-444e1184b012'::uuid)))
                                                        ->  Index Only Scan using rfv_num_value on rfv_num v_7  (cost=0.55..7.58 rows=1 width=32) (never executed)
                                                              Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (field_id = '6a686a55-f96d-4f63-b422-45fee698d80f'::uuid) AND (value = '3'::double precision) AND (record_id = r_2.id))
                                                              Heap Fetches: 0
                                                  ->  Index Scan using rfv_text_pkey on rfv_text v_8  (cost=0.42..0.78 rows=1 width=32) (never executed)
                                                        Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (record_id = v_7.record_id) AND (field_id = '6cfd77cf-724e-4393-8f38-99c727a7cf61'::uuid))
                                                        Filter: (value = 'x'::text COLLATE "C")
                                            ->  Index Scan using rfv_bool_pkey on rfv_bool v_6  (cost=0.42..0.60 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (record_id = v_8.record_id) AND (field_id = '08566480-de32-4b98-8085-2ea3ee6f02ba'::uuid))
                                                  Filter: value
                    ->  Subquery Scan on "*SELECT* 4"  (cost=25.63..35.04 rows=1 width=0) (never executed)
                          ->  Limit  (cost=25.63..35.03 rows=1 width=4) (never executed)
                                ->  Result  (cost=25.63..35.03 rows=1 width=4) (never executed)
                                      One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid)
                                      ->  Nested Loop Semi Join  (cost=25.63..35.03 rows=1 width=0) (never executed)
                                            ->  Nested Loop Semi Join  (cost=25.19..33.84 rows=1 width=80) (never executed)
                                                  Join Filter: (r_3.id = v_9.record_id)
                                                  ->  Nested Loop Semi Join  (cost=24.77..33.23 rows=1 width=64) (never executed)
                                                        ->  Nested Loop  (cost=24.35..32.39 rows=1 width=48) (never executed)
                                                              ->  HashAggregate  (cost=23.92..23.93 rows=1 width=32) (never executed)
                                                                    Group Key: acl_share.tenant_id, acl_share.record_id
                                                                    ->  Bitmap Heap Scan on record_shares acl_share  (cost=12.89..23.92 rows=1 width=32) (never executed)
                                                                          Recheck Cond: (((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (principal_id = '56b688dd-6826-4ff9-90ec-444e1184b012'::uuid)) OR ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,b1bfe99c-7949-40e0-a5d9-5996fcb25c1a}'::uuid[]))))
                                                                          Filter: (((principal_kind = 'user'::text) AND (principal_id = '56b688dd-6826-4ff9-90ec-444e1184b012'::uuid)) OR ((principal_kind = 'group'::text) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,b1bfe99c-7949-40e0-a5d9-5996fcb25c1a}'::uuid[]))))
                                                                          ->  BitmapOr  (cost=12.89..12.89 rows=3 width=0) (never executed)
                                                                                ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..4.29 rows=1 width=0) (never executed)
                                                                                      Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (principal_id = '56b688dd-6826-4ff9-90ec-444e1184b012'::uuid))
                                                                                ->  Bitmap Index Scan on record_shares_principal  (cost=0.00..8.59 rows=2 width=0) (never executed)
                                                                                      Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (principal_id = ANY ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,b1bfe99c-7949-40e0-a5d9-5996fcb25c1a}'::uuid[])))
                                                              ->  Index Scan using records_pkey on records r_3  (cost=0.42..8.46 rows=1 width=32) (never executed)
                                                                    Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (id = acl_share.record_id))
                                                                    Filter: (((assignment_group_id IS NULL) OR (assignment_group_id <> ALL ('{9e8a3462-a1b0-3ab1-93b3-a00e99528d30,b1bfe99c-7949-40e0-a5d9-5996fcb25c1a}'::uuid[]))) AND ((requester_id IS NULL) OR (requester_id <> '56b688dd-6826-4ff9-90ec-444e1184b012'::uuid)) AND ((assignee_id IS NULL) OR (assignee_id <> '56b688dd-6826-4ff9-90ec-444e1184b012'::uuid)) AND (entity_definition_id = '01a24231-f06e-7c43-b707-e93aa1e273b6'::uuid))
                                                        ->  Index Scan using rfv_text_pkey on rfv_text v_11  (cost=0.42..0.63 rows=1 width=32) (never executed)
                                                              Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (record_id = r_3.id) AND (field_id = '6cfd77cf-724e-4393-8f38-99c727a7cf61'::uuid))
                                                              Filter: (value = 'x'::text COLLATE "C")
                                                  ->  Index Scan using rfv_bool_pkey on rfv_bool v_9  (cost=0.42..0.60 rows=1 width=32) (never executed)
                                                        Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (record_id = v_11.record_id) AND (field_id = '08566480-de32-4b98-8085-2ea3ee6f02ba'::uuid))
                                                        Filter: value
                                            ->  Index Scan using rfv_num_pkey on rfv_num v_10  (cost=0.43..1.16 rows=1 width=32) (never executed)
                                                  Index Cond: ((tenant_id = 'e6d3c374-8aea-4ab0-8824-7c263a25dbac'::uuid) AND (record_id = v_9.record_id) AND (field_id = '6a686a55-f96d-4f63-b422-45fee698d80f'::uuid))
                                                  Filter: (value = '3'::double precision)
Settings: effective_cache_size = '6GB', plan_cache_mode = 'force_custom_plan', jit = 'off'
Planning:
  Buffers: shared hit=4
Planning Time: 9.179 ms
Execution Time: 218.139 ms
```
