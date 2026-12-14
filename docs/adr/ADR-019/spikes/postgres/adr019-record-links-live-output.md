# adr019-record-links-live-output

Archived spike file for ADR-019 (TICK-1558). Kept as Markdown so the docs-only CI rule applies.

~~~~text
NOTICE:  schema "public" already exists, skipping
 existing_links |                                                       version                                                        
----------------+----------------------------------------------------------------------------------------------------------------------
          59700 | PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
(1 row)

=== M1 expand, as nava_migrator, one transaction
Time: 0.205 ms
Time: 0.195 ms
Time: 0.330 ms
Time: 25.496 ms
Time: 0.303 ms
Time: 0.210 ms
Time: 0.356 ms
Time: 0.799 ms
Time: 0.374 ms
Time: 0.381 ms
Time: 0.344 ms
Time: 0.359 ms
Time: 6.403 ms
Time: 0.320 ms
Time: 0.339 ms
Time: 0.390 ms
Time: 0.477 ms
Time: 0.469 ms
Time: 10.383 ms
=== M2 new indexes, online
Time: 0.256 ms
Time: 169.166 ms
Time: 171.110 ms
Time: 150.140 ms
Time: 32.083 ms
Time: 34.061 ms
=== M3 drop replaced indexes, validate checks
Time: 11.672 ms
Time: 12.689 ms
Time: 14.214 ms
Time: 14.119 ms
Time: 10.482 ms
Time: 13.733 ms
Time: 0.514 ms
 not_rewritten 
---------------
 t
(1 row)

 rows_unchanged 
----------------
 t
(1 row)

               conname                | convalidated 
--------------------------------------+--------------
 record_links_audit_commit_check      | t
 record_links_created_by_fkey         | t
 record_links_created_by_system_check | t
 record_links_creator_check           | t
 record_links_pkey                    | t
 record_links_self_check              | t
 record_links_source_fkey             | t
 record_links_target_fkey             | t
 record_links_type_fkey               | t
 record_links_type_flags_check        | t
(10 rows)

=== C1 relates_to, INSERT as the code on main writes it (no new columns): ok
=== C2 relates_to reversed: must fail (record_links_relates_to_pair)
ERROR:  duplicate key value violates unique constraint "record_links_relates_to_pair"
=== C3 directed A->B then B->A: both ok; repeat A->B: no row
 ab | ba 
----+----
 t  | t
(1 row)

 repeat_wrote 
--------------
 f
(1 row)

=== C4 covers: first parent ok, exact repeat no row, second parent fails
 first 
-------
 t
(1 row)

 repeat_wrote 
--------------
 f
(1 row)

ERROR:  duplicate key value violates unique constraint "record_links_single_source"
=== C5 wrong flag, missing flags, half flags, flags on relates_to, unknown type: all must fail
ERROR:  insert or update on table "record_links" violates foreign key constraint "record_links_type_fkey"
ERROR:  new row for relation "record_links" violates check constraint "record_links_type_flags_check"
ERROR:  new row for relation "record_links" violates check constraint "record_links_type_flags_check"
ERROR:  new row for relation "record_links" violates check constraint "record_links_type_flags_check"
ERROR:  insert or update on table "record_links" violates foreign key constraint "record_links_type_fkey"
=== C6 cardinality change or removal while links exist: must fail; a type with no links: ok
ERROR:  update or delete on table "record_link_types" violates foreign key constraint "record_links_type_fkey" on table "record_links"
ERROR:  update or delete on table "record_link_types" violates foreign key constraint "record_links_type_fkey" on table "record_links"
=== C7 tenant defines relates_to: must fail
ERROR:  new row for relation "record_link_types" violates check constraint "record_link_types_key_check"
=== C8 workflow write ok; unknown system word, both creators, no creator: must fail
 wf 
----
 t
(1 row)

ERROR:  new row for relation "record_links" violates check constraint "record_links_created_by_system_check"
ERROR:  new row for relation "record_links" violates check constraint "record_links_creator_check"
ERROR:  new row for relation "record_links" violates check constraint "record_links_creator_check"
=== C9 unlink with no audit entry: must fail at commit; with one: ok
ERROR:  audit_missing: record_links record_link f27290d3-895d-4adb-8f88-8abbc4d9de22 written without an audit entry in this transaction
=== C10 worker sees no other tenant
 other_tenant 
--------------
            0
(1 row)

=== Q1 ListLinks as on main
                                                                                                                                                  QUERY PLAN                                                                                                                                                  
--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------
 Limit (actual rows=6 loops=1)
   Buffers: shared hit=10
   ->  Sort (actual rows=6 loops=1)
         Sort Key: created_at, id
         Sort Method: quicksort  Memory: 25kB
         Buffers: shared hit=10
         ->  Result (actual rows=6 loops=1)
               One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-0000-0000-00000000000a'::uuid)
               Buffers: shared hit=10
               ->  Bitmap Heap Scan on record_links (actual rows=6 loops=1)
                     Recheck Cond: (((tenant_id = '00000000-0000-0000-0000-00000000000a'::uuid) AND (source_record_id = 'f1c15925-8841-1002-af34-0cbaedd6fc33'::uuid)) OR ((tenant_id = '00000000-0000-0000-0000-00000000000a'::uuid) AND (target_record_id = 'f1c15925-8841-1002-af34-0cbaedd6fc33'::uuid)))
                     Heap Blocks: exact=4
                     Buffers: shared hit=10
                     ->  BitmapOr (actual rows=0 loops=1)
                           Buffers: shared hit=6
                           ->  Bitmap Index Scan on record_links_source_type (actual rows=3 loops=1)
                                 Index Cond: ((tenant_id = '00000000-0000-0000-0000-00000000000a'::uuid) AND (source_record_id = 'f1c15925-8841-1002-af34-0cbaedd6fc33'::uuid))
                                 Buffers: shared hit=3
                           ->  Bitmap Index Scan on record_links_target_type (actual rows=3 loops=1)
                                 Index Cond: ((tenant_id = '00000000-0000-0000-0000-00000000000a'::uuid) AND (target_record_id = 'f1c15925-8841-1002-af34-0cbaedd6fc33'::uuid))
                                 Buffers: shared hit=3
 Planning:
   Buffers: shared hit=18
(23 rows)

=== Q2 typed lookup from each end
                                                                                         QUERY PLAN                                                                                          
---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------
 Result (actual rows=3 loops=1)
   One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-0000-0000-00000000000a'::uuid)
   Buffers: shared hit=4
   ->  Index Only Scan using record_links_source_type on record_links (actual rows=3 loops=1)
         Index Cond: ((tenant_id = '00000000-0000-0000-0000-00000000000a'::uuid) AND (source_record_id = 'f1c15925-8841-1002-af34-0cbaedd6fc33'::uuid) AND (link_type = 'relates_to'::text))
         Heap Fetches: 0
         Buffers: shared hit=4
 Planning:
   Buffers: shared hit=1
(9 rows)

                                                                                         QUERY PLAN                                                                                          
---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------
 Result (actual rows=3 loops=1)
   One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-0000-0000-00000000000a'::uuid)
   Buffers: shared hit=4
   ->  Index Only Scan using record_links_target_type on record_links (actual rows=3 loops=1)
         Index Cond: ((tenant_id = '00000000-0000-0000-0000-00000000000a'::uuid) AND (target_record_id = 'f1c15925-8841-1002-af34-0cbaedd6fc33'::uuid) AND (link_type = 'relates_to'::text))
         Heap Fetches: 0
         Buffers: shared hit=4
 Planning:
   Buffers: shared hit=1
(9 rows)

=== Q3 pair lookup as on main (LinkBetween)
                                                                                                                                                                                                                                                       QUERY PLAN                                                                                                                                                                                                                                                       
------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------
 Result (actual rows=1 loops=1)
   One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-0000-0000-00000000000a'::uuid)
   Buffers: shared hit=7
   ->  Bitmap Heap Scan on record_links (actual rows=1 loops=1)
         Recheck Cond: (((tenant_id = '00000000-0000-0000-0000-00000000000a'::uuid) AND (target_record_id = '72da7fd6-d130-2c0a-159f-6436d01e9eb0'::uuid) AND (link_type = 'relates_to'::text) AND (source_record_id = 'f1c15925-8841-1002-af34-0cbaedd6fc33'::uuid)) OR ((tenant_id = '00000000-0000-0000-0000-00000000000a'::uuid) AND (target_record_id = 'f1c15925-8841-1002-af34-0cbaedd6fc33'::uuid) AND (link_type = 'relates_to'::text) AND (source_record_id = '72da7fd6-d130-2c0a-159f-6436d01e9eb0'::uuid)))
         Heap Blocks: exact=1
         Buffers: shared hit=7
         ->  BitmapOr (actual rows=0 loops=1)
               Buffers: shared hit=6
               ->  Bitmap Index Scan on record_links_target_type (actual rows=1 loops=1)
                     Index Cond: ((tenant_id = '00000000-0000-0000-0000-00000000000a'::uuid) AND (target_record_id = '72da7fd6-d130-2c0a-159f-6436d01e9eb0'::uuid) AND (link_type = 'relates_to'::text) AND (source_record_id = 'f1c15925-8841-1002-af34-0cbaedd6fc33'::uuid))
                     Buffers: shared hit=3
               ->  Bitmap Index Scan on record_links_target_type (actual rows=0 loops=1)
                     Index Cond: ((tenant_id = '00000000-0000-0000-0000-00000000000a'::uuid) AND (target_record_id = 'f1c15925-8841-1002-af34-0cbaedd6fc33'::uuid) AND (link_type = 'relates_to'::text) AND (source_record_id = '72da7fd6-d130-2c0a-159f-6436d01e9eb0'::uuid))
                     Buffers: shared hit=3
 Planning:
   Buffers: shared hit=1
(17 rows)

           relname            | bytes_per_link 
------------------------------+----------------
 record_links                 |            134
 record_links_pkey            |             69
 record_links_relates_to_pair |             68
 record_links_single_source   |              0
 record_links_single_target   |              0
 record_links_source_type     |             86
 record_links_target_type     |             86
(7 rows)

=== R1 race: uncommitted link of type covers2, then a cardinality change in a second session (lock_timeout 1s): must wait, not slip past
 held 
------
 t
(1 row)

 pg_sleep 
----------
 
(1 row)

o lock timeout
CONTEXT:  while updating tuple (0,6) in relation "record_link_types"
-- after the link commits:
ERROR:  update or delete on table "record_link_types" violates foreign key constraint "record_links_type_fkey" on table "record_links"
DETAIL:  Key (tenant_id, key, single_source, single_target)=(00000000-0000-0000-0000-00000000000a, race, f, f) is still referenced from table "record_links".

~~~~
