-- SP-2 check 3: as nava_worker with tenant 1's guard, every ApplyStep and
-- sweep statement that names tenant 2's rows reads, locks and writes nothing.
-- Each expected row count is 0; each write must be refused or touch 0 rows.
\set ON_ERROR_STOP off
\set VERBOSITY terse
SELECT md5('t1')::uuid AS t1, md5('t2')::uuid AS t2 \gset
BEGIN;
SET LOCAL ROLE nava_worker;
SELECT set_config('app.tenant_id', :'t1', true) IS NOT NULL AS guard_tenant_1;
\echo -- reads naming tenant 2 (each 0)
SELECT 'records' AS what, count(*) FROM records WHERE tenant_id = :'t2'
UNION ALL SELECT 'record lock, tenant 2 id under tenant 1', count(*) FROM (SELECT id FROM records WHERE tenant_id = :'t1' AND id = md5('2/r/17')::uuid FOR UPDATE) x
UNION ALL SELECT 'assignment_cursor', count(*) FROM assignment_cursor WHERE tenant_id = :'t2'
UNION ALL SELECT 'group_members', count(*) FROM group_members WHERE tenant_id = :'t2'
UNION ALL SELECT 'record_links', count(*) FROM record_links WHERE tenant_id = :'t2'
UNION ALL SELECT 'record_link_types', count(*) FROM record_link_types WHERE tenant_id = :'t2'
UNION ALL SELECT 'record_write_keys', count(*) FROM record_write_keys WHERE tenant_id = :'t2'
UNION ALL SELECT 'rfv_ts', count(*) FROM rfv_ts WHERE tenant_id = :'t2'
UNION ALL SELECT 'date_trigger_fired', count(*) FROM date_trigger_fired WHERE tenant_id = :'t2';
\echo -- updates naming tenant 2 (each UPDATE 0)
UPDATE records SET version = version + 1 WHERE tenant_id = :'t2' AND id = md5('2/r/17')::uuid;
UPDATE assignment_cursor SET next_position = next_position + 1 WHERE tenant_id = :'t2';
COMMIT;
\echo -- inserts naming tenant 2 (each refused by row-level security)
BEGIN; SET LOCAL ROLE nava_worker; SELECT set_config('app.tenant_id', :'t1', true) IS NOT NULL;
INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq) VALUES (gen_random_uuid(), :'t2', 'nava.interpreter', 'x', 'x', 0);
ROLLBACK;
BEGIN; SET LOCAL ROLE nava_worker; SELECT set_config('app.tenant_id', :'t1', true) IS NOT NULL;
INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source)
VALUES (:'t2', gen_random_uuid(), 'record', 'run', 'action_run', md5('2/r/17')::uuid, 'workflow', 'workflow');
ROLLBACK;
BEGIN; SET LOCAL ROLE nava_worker; SELECT set_config('app.tenant_id', :'t1', true) IS NOT NULL;
INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome)
VALUES (:'t2', md5('2/r/17')::uuid, md5('2/wd/end')::uuid, '2029-06-15', 'started');
ROLLBACK;
\echo -- tenant 1's row naming tenant 2's record or definition (CI-10: refused by the foreign key)
BEGIN; SET LOCAL ROLE nava_worker; SELECT set_config('app.tenant_id', :'t1', true) IS NOT NULL;
INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome)
VALUES (:'t1', md5('2/r/17')::uuid, md5('1/wd/end')::uuid, '2029-06-15', 'started');
ROLLBACK;
BEGIN; SET LOCAL ROLE nava_worker; SELECT set_config('app.tenant_id', :'t1', true) IS NOT NULL;
INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome)
VALUES (:'t1', md5('1/r/17')::uuid, md5('2/wd/end')::uuid, '2029-06-15', 'started');
ROLLBACK;
BEGIN; SET LOCAL ROLE nava_worker; SELECT set_config('app.tenant_id', :'t1', true) IS NOT NULL;
INSERT INTO record_links (tenant_id, id, source_record_id, target_record_id, link_type, single_source, single_target, created_by_system)
VALUES (:'t1', gen_random_uuid(), md5('1/r/17')::uuid, md5('2/r/18')::uuid, 'A', false, false, 'workflow');
ROLLBACK;
