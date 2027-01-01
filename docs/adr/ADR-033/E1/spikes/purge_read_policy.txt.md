# `output.txt`

````text
== 1. purge sees every row, and of tenants only three columns
 tenant_id | count
-----------+-------
         1 |  1001
         2 |     2
         3 |     1

 id |  state  | legal_hold
----+---------+------------
  1 | active  | t
  2 | active  | f
  3 | closing | f

ERROR:  permission denied for table tenants
ERROR:  permission denied for table file_objects
== 2. a delete without a filter touches only tenant 2 (B), rolled back
 tenant_id | count
-----------+-------
         2 |     1

== 3. the batch of 1,000 without the tenant rule in the query, oldest first: 0 rows deleted, B waits
 deleted
---------
       0

== 4. the same batch with the positive tenant rule in the query: B is cleaned
 tenant_id | count
-----------+-------
         2 |     1

== 5. policy on tenants missing: candidates with the positive rule, and with its negative twin
 positive | negative
----------+----------
        0 |     1003

== 6. read policy on file_objects as it should be, as nava_purge sees it in pg_policies
        policyname         | permissive |    roles     |  cmd   | qual
---------------------------+------------+--------------+--------+------
 file_objects_purge_select | PERMISSIVE | {nava_purge} | SELECT | true

== 7. read policy dropped: 0 rows, no error
 visible
---------
       0

 policies
----------
        0

== 8. read policy present but narrowed to open tenants without a hold: it exists, yet A and C look empty
 tenant_id | count
-----------+-------
         2 |     2

 policies | shows_all
----------+-----------
        1 | f

== 9. right missing: an error
ERROR:  permission denied for table file_objects
== 10. a transaction that has read file_objects blocks a change of its policy until it ends
 visible
---------
    1004

ERROR:  canceling statement due to lock timeout
CONTEXT:  while executing command on unnamed dblink connection
 policies
----------
        1

````
