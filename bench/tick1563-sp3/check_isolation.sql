-- SP-3: tenant 1's guard, naming tenant 2's rows. Run as nava_worker, then as
-- nava_app. Every count and row count is 0; every insert is refused.
\set ON_ERROR_STOP off
\set VERBOSITY terse
\pset format unaligned
\pset tuples_only on
SELECT md5('t1')::uuid AS t1, md5('t2')::uuid AS t2, (SELECT run FROM sp3_open WHERE k = 2 AND j = 1) AS run2, (SELECT run FROM sp3_open WHERE k = 1 AND j = 1) AS run1 \gset
\echo -- no guard at all: 0 rows
SELECT 'no guard', (SELECT count(*) FROM workflow_ref), (SELECT count(*) FROM workflow_walk_log);
BEGIN;
SELECT set_config('app.tenant_id', :'t1', true) IS NOT NULL;
\echo -- reads (each 0), then an own run (4)
SELECT 'ref of tenant 2', count(*) FROM workflow_ref WHERE tenant_id = :'t2';
SELECT 'log of tenant 2', count(*) FROM workflow_walk_log WHERE tenant_id = :'t2';
SELECT 'log, run id of tenant 2 only', count(*) FROM workflow_walk_log WHERE run_id = :'run2';
SELECT 'own log', count(*) FROM workflow_walk_log WHERE tenant_id = :'t1' AND run_id = :'run1';
COMMIT;
\echo -- writes: UPDATE 0 or refused
BEGIN; SELECT set_config('app.tenant_id', :'t1', true) IS NOT NULL;
UPDATE workflow_ref SET closed_at = now() WHERE outbox_id = :'run2'; ROLLBACK;
BEGIN; SELECT set_config('app.tenant_id', :'t1', true) IS NOT NULL;
UPDATE workflow_walk_log SET steps = '{}' WHERE run_id = :'run2'; ROLLBACK;
BEGIN; SELECT set_config('app.tenant_id', :'t1', true) IS NOT NULL;
INSERT INTO workflow_walk_log (tenant_id, run_id, walk_step_id, steps) VALUES (:'t2', :'run2', gen_random_uuid(), '{}'); ROLLBACK;
\echo -- own tenant id, run of tenant 2: refused by the foreign key
BEGIN; SELECT set_config('app.tenant_id', :'t1', true) IS NOT NULL;
INSERT INTO workflow_walk_log (tenant_id, run_id, walk_step_id, steps) VALUES (:'t1', :'run2', gen_random_uuid(), '{}'); ROLLBACK;
\echo -- moving a row to tenant 2: refused
BEGIN; SELECT set_config('app.tenant_id', :'t1', true) IS NOT NULL;
UPDATE workflow_walk_log SET tenant_id = :'t2' WHERE run_id = :'run1'; ROLLBACK;
