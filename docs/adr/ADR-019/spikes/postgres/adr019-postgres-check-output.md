# adr019-postgres-check-output

Archived spike file for ADR-019 (TICK-1558). Kept as Markdown so the docs-only CI rule applies.

~~~~text
                                                       version                                                        
----------------------------------------------------------------------------------------------------------------------
 PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
(1 row)

              set_config              
--------------------------------------
 00000000-0000-0000-0000-00000000000a
(1 row)

=== P1 side table
                                                                                                                                                QUERY PLAN                                                                                                                                                 
-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------
 Limit (actual rows=28 loops=1)
   Buffers: shared hit=5
   ->  Sort (actual rows=28 loops=1)
         Sort Key: v.value, v.record_id
         Sort Method: quicksort  Memory: 26kB
         Buffers: shared hit=5
         ->  Result (actual rows=28 loops=1)
               One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-0000-0000-00000000000a'::uuid)
               Buffers: shared hit=5
               ->  Hash Right Anti Join (actual rows=28 loops=1)
                     Hash Cond: ((f.record_id = v.record_id) AND (f.due_value = ((v.value AT TIME ZONE 'UTC'::text))::date))
                     Buffers: shared hit=5
                     ->  Result (actual rows=56 loops=1)
                           One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-0000-0000-00000000000a'::uuid)
                           Buffers: shared hit=1
                           ->  Seq Scan on fired f (actual rows=56 loops=1)
                                 Filter: ((tenant_id = '00000000-0000-0000-0000-00000000000a'::uuid) AND (definition_id = '00000000-0000-0000-0000-0000000000d1'::uuid))
                                 Buffers: shared hit=1
                     ->  Hash (actual rows=84 loops=1)
                           Buckets: 1024  Batches: 1  Memory Usage: 14kB
                           Buffers: shared hit=4
                           ->  Index Only Scan using rfv_ts_value on rfv_ts v (actual rows=84 loops=1)
                                 Index Cond: ((tenant_id = '00000000-0000-0000-0000-00000000000a'::uuid) AND (field_id = '00000000-0000-0000-0000-0000000000f1'::uuid) AND (value >= '2027-06-01 00:00:00+00'::timestamp with time zone) AND (value < '2027-06-04 00:00:00+00'::timestamp with time zone))
                                 Heap Fetches: 0
                                 Buffers: shared hit=4
 Planning:
   Buffers: shared hit=129
 Planning Time: 0.333 ms
 Execution Time: 0.107 ms
(29 rows)

=== P2 promoted slot
                                                                                                                                                        QUERY PLAN                                                                                                                                                         
---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------
 Limit (actual rows=28 loops=1)
   Buffers: shared hit=6
   ->  Sort (actual rows=28 loops=1)
         Sort Key: r.px_ts_1, r.id
         Sort Method: quicksort  Memory: 26kB
         Buffers: shared hit=6
         ->  Result (actual rows=28 loops=1)
               One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-0000-0000-00000000000a'::uuid)
               Buffers: shared hit=6
               ->  Hash Right Anti Join (actual rows=28 loops=1)
                     Hash Cond: ((f.record_id = r.id) AND (f.due_value = ((r.px_ts_1 AT TIME ZONE 'UTC'::text))::date))
                     Buffers: shared hit=6
                     ->  Result (actual rows=56 loops=1)
                           One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-0000-0000-00000000000a'::uuid)
                           Buffers: shared hit=1
                           ->  Seq Scan on fired f (actual rows=56 loops=1)
                                 Filter: ((tenant_id = '00000000-0000-0000-0000-00000000000a'::uuid) AND (definition_id = '00000000-0000-0000-0000-0000000000d1'::uuid))
                                 Buffers: shared hit=1
                     ->  Hash (actual rows=84 loops=1)
                           Buckets: 1024  Batches: 1  Memory Usage: 14kB
                           Buffers: shared hit=5
                           ->  Index Only Scan using records_px_ts_1_plain on records r (actual rows=84 loops=1)
                                 Index Cond: ((tenant_id = '00000000-0000-0000-0000-00000000000a'::uuid) AND (entity_definition_id = '00000000-0000-0000-0000-0000000000e1'::uuid) AND (px_ts_1 >= '2027-06-01 00:00:00+00'::timestamp with time zone) AND (px_ts_1 < '2027-06-04 00:00:00+00'::timestamp with time zone))
                                 Heap Fetches: 0
                                 Buffers: shared hit=5
 Planning:
   Buffers: shared hit=35
 Planning Time: 0.226 ms
 Execution Time: 0.098 ms
(29 rows)

=== P3 wrong form: expression on the column
                                                                                                                                             QUERY PLAN                                                                                                                                             
----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------
 Result (actual rows=84 loops=1)
   One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-0000-0000-00000000000a'::uuid)
   Buffers: shared hit=228
   ->  Seq Scan on rfv_ts v (actual rows=84 loops=1)
         Filter: ((tenant_id = '00000000-0000-0000-0000-00000000000a'::uuid) AND (field_id = '00000000-0000-0000-0000-0000000000f1'::uuid) AND ((((value AT TIME ZONE 'UTC'::text))::date - 30) >= '2027-05-02'::date) AND ((((value AT TIME ZONE 'UTC'::text))::date - 30) <= '2027-05-04'::date))
         Rows Removed by Filter: 19916
         Buffers: shared hit=228
 Planning Time: 0.043 ms
 Execution Time: 3.384 ms
(9 rows)

=== links
-- L1 ADR shape: a wrong flag gives one child two parents (both inserts succeed)
 parents 
---------
       2
(1 row)

 count 
-------
 47760
(1 row)

-- L2 from the to end, many_to_many, ADR indexes
              set_config              
--------------------------------------
 00000000-0000-0000-0000-00000000000a
(1 row)

                                                                                QUERY PLAN                                                                                 
---------------------------------------------------------------------------------------------------------------------------------------------------------------------------
 Result (actual rows=3 loops=1)
   One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-0000-0000-00000000000a'::uuid)
   Buffers: shared hit=543
   ->  Seq Scan on record_links (actual rows=3 loops=1)
         Filter: ((tenant_id = '00000000-0000-0000-0000-00000000000a'::uuid) AND (link_type = 'affects'::text) AND (to_id = 'f1c15925-8841-1002-af34-0cbaedd6fc33'::uuid))
         Rows Removed by Filter: 47757
         Buffers: shared hit=543
 Planning:
   Buffers: shared hit=10
 Planning Time: 0.202 ms
 Execution Time: 7.639 ms
(11 rows)

-- L2b from the from end, no link type
                                                                 QUERY PLAN                                                                 
--------------------------------------------------------------------------------------------------------------------------------------------
 Result (actual rows=3 loops=1)
   One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-0000-0000-00000000000a'::uuid)
   Buffers: shared hit=543
   ->  Seq Scan on record_links (actual rows=3 loops=1)
         Filter: ((tenant_id = '00000000-0000-0000-0000-00000000000a'::uuid) AND (from_id = 'f1c15925-8841-1002-af34-0cbaedd6fc33'::uuid))
         Rows Removed by Filter: 47757
         Buffers: shared hit=543
 Planning:
   Buffers: shared hit=1
 Planning Time: 0.173 ms
 Execution Time: 6.097 ms
(11 rows)

  heap   |   pk    
---------+---------
 4344 kB | 4882432
(1 row)

-- L3 proposed keys + registry FK
              set_config              
--------------------------------------
 00000000-0000-0000-0000-00000000000a
(1 row)

                                                                                  QUERY PLAN                                                                                   
-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------
 Result (actual rows=3 loops=1)
   One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-0000-0000-00000000000a'::uuid)
   Buffers: shared hit=1 read=3
   ->  Index Only Scan using record_links_to on record_links (actual rows=3 loops=1)
         Index Cond: ((tenant_id = '00000000-0000-0000-0000-00000000000a'::uuid) AND (to_id = 'f1c15925-8841-1002-af34-0cbaedd6fc33'::uuid) AND (link_type = 'affects'::text))
         Heap Fetches: 0
         Buffers: shared hit=1 read=3
 Planning:
   Buffers: shared hit=17
 Planning Time: 0.211 ms
 Execution Time: 0.051 ms
(11 rows)

                                                                  QUERY PLAN                                                                   
-----------------------------------------------------------------------------------------------------------------------------------------------
 Result (actual rows=3 loops=1)
   One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-0000-0000-00000000000a'::uuid)
   Buffers: shared hit=1 read=3
   ->  Index Only Scan using record_links_pkey on record_links (actual rows=3 loops=1)
         Index Cond: ((tenant_id = '00000000-0000-0000-0000-00000000000a'::uuid) AND (from_id = 'f1c15925-8841-1002-af34-0cbaedd6fc33'::uuid))
         Heap Fetches: 0
         Buffers: shared hit=1 read=3
 Planning:
   Buffers: shared hit=1
 Planning Time: 0.131 ms
 Execution Time: 0.053 ms
(11 rows)

-- L4 wrong flag: must fail
-- L5 right flag, then second parent: first ok, second fails
ERROR:  insert or update on table "record_links" violates foreign key constraint "record_links_type_fkey"
DETAIL:  Key (tenant_id, link_type, single_from, single_to)=(00000000-0000-0000-0000-00000000000a, covers, f, f) is not present in table "record_link_types".
-- L6 change cardinality or remove type while links exist: both must fail
ERROR:  duplicate key value violates unique constraint "record_links_single_from"
DETAIL:  Key (tenant_id, link_type, to_id)=(00000000-0000-0000-0000-00000000000a, covers, c81e728d-9d4c-2f63-6f06-7f89cc14862c) already exists.
ERROR:  update or delete on table "record_link_types" violates foreign key constraint "record_links_type_fkey" on table "record_links"
DETAIL:  Key (tenant_id, key, single_from, single_to)=(00000000-0000-0000-0000-00000000000a, covers, t, f) is still referenced from table "record_links".
ERROR:  update or delete on table "record_link_types" violates foreign key constraint "record_links_type_fkey" on table "record_links"
DETAIL:  Key (tenant_id, key, single_from, single_to)=(00000000-0000-0000-0000-00000000000a, affects, f, f) is still referenced from table "record_links".
-- L7 no links left: change succeeds
         relname          |  bytes  | per_link 
--------------------------+---------+----------
 record_links_single_from |   16384 |      0.3
 record_links_single_to   |    8192 |      0.2
 record_links             | 4448256 |     93.1
 record_links_pkey        | 3719168 |     77.9
 record_links_to          | 3719168 |     77.9
(5 rows)

=== fired size, 100k rows
        heap_b        |        pk_b         
----------------------+---------------------
 109.2812800000000000 | 98.7955200000000000
(1 row)


~~~~
