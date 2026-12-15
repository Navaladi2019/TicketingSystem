-- SP-2: the annex section 1 statements a publish runs to change a link
-- type's cardinality and to remove a type, for type A (links in use: the
-- foreign key refuses both) and D (no links: both succeed), in the large
-- tenant (1) and a small one (2), as nava_app. Each runs in a transaction
-- that is rolled back, so the step can be repeated. Printed: the statement's
-- time, the locks the transaction holds right after it (held until the
-- publish commits), and the plan of the foreign key's own check, which
-- PostgreSQL runs as the table owner without row-level security.
\set ON_ERROR_STOP off
\set VERBOSITY terse
\pset pager off
\timing off
SELECT md5('t1')::uuid AS t1, md5('t2')::uuid AS t2 \gset

\echo === plan of the foreign key's check (ri_triggers.c), per type and tenant
SET max_parallel_workers_per_gather = 0;
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, SUMMARY ON)
SELECT 1 FROM ONLY record_links x WHERE tenant_id = :'t1' AND link_type = 'A' AND single_source = false AND single_target = false FOR KEY SHARE OF x;
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, SUMMARY ON)
SELECT 1 FROM ONLY record_links x WHERE tenant_id = :'t1' AND link_type = 'D' AND single_source = false AND single_target = false FOR KEY SHARE OF x;
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, SUMMARY ON)
SELECT 1 FROM ONLY record_links x WHERE tenant_id = :'t2' AND link_type = 'D' AND single_source = false AND single_target = false FOR KEY SHARE OF x;
RESET max_parallel_workers_per_gather;

CREATE TEMP VIEW my_locks AS
SELECT coalesce(c.relname, l.locktype) AS object, l.mode, l.granted
  FROM pg_locks l LEFT JOIN pg_class c ON c.oid = l.relation
 WHERE l.pid = pg_backend_pid() AND l.locktype IN ('relation', 'tuple', 'transactionid')
   AND coalesce(c.relname, '') NOT LIKE 'pg\_%' AND coalesce(c.relname, '') <> 'my_locks'
 ORDER BY 1, 2;
GRANT SELECT ON my_locks TO nava_app;

\echo === tenant 1 (large)
\set t :t1
\ir publish_one.sql
\echo === tenant 2 (small)
\set t :t2
\ir publish_one.sql
