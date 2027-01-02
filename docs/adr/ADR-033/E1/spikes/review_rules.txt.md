# `review_rules.txt`

````text
== A. as designed: both tenants seen, may_delete = t
 tenants_seen
--------------
 {1,2}

 may_delete
------------
 t

== B1. policy narrowed after the first query of the transaction, READ COMMITTED: must be f
 first_query
-------------
           2

 other_session
---------------
 ALTER POLICY

 tenants_seen
--------------
 {2}

 may_delete
------------
 f

== B2. the same, REPEATABLE READ: tenant 1 is missing, pg_policies still says true; the isolation level makes it f
 first_query
-------------
           2

 other_session
---------------
 ALTER POLICY

 tenants_seen
--------------
 {2}

 may_delete
------------
 f

 qual
------
 true

== C. FOR SHARE hides the held tenant although the read policy is true: so a plain SELECT is part of the rule
 tenant_id
-----------
         2

== D. a restrictive policy for nava_purge, for a role it belongs to, and for PUBLIC: each must be f
 tenants_seen
--------------
 {2}

 may_delete
------------
 f

 tenants_seen
--------------
 {2}

 may_delete
------------
 f

 tenants_seen
--------------
 {2}

 may_delete
------------
 f

== D2. read policy dropped: must be f
 tenants_seen
--------------


 may_delete
------------
 f

== E. an upload of 23:59 whose attempts fail after midnight, and one that fails at most 10 times on its day
 held_new_id
-------------
 f

 next_put_is_404
-----------------
 t

 not_held_new_id
-----------------
 f

 upload | new_ids_after_20_failures
--------+---------------------------
      3 |                         9
      4 |                         9

== F. 100,000 doomed rows of held tenant 1, one of tenant 2: rows read past, by age and by tenant
                                      QUERY PLAN
--------------------------------------------------------------------------------------
 Limit (actual rows=1 loops=1)
   Buffers: shared hit=723
   ->  Nested Loop (actual rows=1 loops=1)
         Buffers: shared hit=723
         ->  Index Scan using by_age on file_objects f (actual rows=100001 loops=1)
               Filter: (state = 'doomed'::text)
               Buffers: shared hit=717
         ->  Memoize (actual rows=0 loops=100001)
               Cache Key: f.tenant_id
               Cache Mode: logical
               Hits: 99999  Misses: 2  Evictions: 0  Overflows: 0  Memory Usage: 1kB
               Buffers: shared hit=6
               ->  Index Scan using tenants_pkey on tenants t (actual rows=0 loops=2)
                     Index Cond: (id = f.tenant_id)
                     Filter: ((NOT legal_hold) AND (state = 'active'::text))
                     Rows Removed by Filter: 0
                     Buffers: shared hit=6
 Planning:
   Buffers: shared hit=63

                                           QUERY PLAN
-------------------------------------------------------------------------------------------------
 Limit (actual rows=1 loops=1)
   Buffers: shared hit=2003 read=2
   ->  Nested Loop (actual rows=1 loops=1)
         Buffers: shared hit=2003 read=2
         ->  Seq Scan on tenants t (actual rows=999 loops=1)
               Filter: ((NOT legal_hold) AND (state = 'active'::text))
               Rows Removed by Filter: 1
               Buffers: shared hit=6
         ->  Limit (actual rows=0 loops=999)
               Buffers: shared hit=1997 read=2
               ->  Index Scan using doomed_by_tenant on file_objects f (actual rows=0 loops=999)
                     Index Cond: (tenant_id = t.id)
                     Buffers: shared hit=1997 read=2
 Planning:
   Buffers: shared hit=28
````
