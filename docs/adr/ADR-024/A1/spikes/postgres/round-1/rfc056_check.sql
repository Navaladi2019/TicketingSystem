\set ON_ERROR_STOP 0
\set VERBOSITY terse
\pset pager off
\pset footer off
\set t '''00000000-0000-0000-0000-000000000001'''
\set b '''00000000-0000-0000-0000-000000000002'''
\set i '''11111111-0000-0000-0000-000000000001'''
\set r '''22222222-0000-0000-0000-000000000001'''
INSERT INTO app_execution(tenant_id,id,installation_id,handler_key,trigger_kind,record_id,origin_id,run_id,step_id,definition_version_id,due_at) SELECT x.t::uuid,x.id::uuid,:i,'h','workflow',gen_random_uuid(),gen_random_uuid(),x.run::uuid,gen_random_uuid(),gen_random_uuid(),now() FROM (VALUES(:t,'aaaaaaaa-0000-0000-0000-000000000001','cccccccc-0000-0000-0000-000000000001'),(:t,'aaaaaaaa-0000-0000-0000-000000000002','cccccccc-0000-0000-0000-000000000002'),(:b,'bbbbbbbb-0000-0000-0000-000000000001','cccccccc-0000-0000-0000-000000000003')) x(t,id,run);
INSERT INTO app_execution(tenant_id,id,installation_id,handler_key,trigger_kind,record_id,origin_id) VALUES(:t,'aaaaaaaa-0000-0000-0000-0000000000e1',:i,'h','event',gen_random_uuid(),gen_random_uuid());
SET app.tenant_id='00000000-0000-0000-0000-000000000001'; SET ROLE nava_app;
\echo ==== P1 other outcome, only state, reopen-open: expect 3 errors
UPDATE app_execution SET state='closed',outcome='ok' WHERE id='aaaaaaaa-0000-0000-0000-000000000001';
UPDATE app_execution SET state='closed' WHERE id='aaaaaaaa-0000-0000-0000-000000000001';
UPDATE app_execution SET outcome='cancelled' WHERE id='aaaaaaaa-0000-0000-0000-000000000001';
\echo ==== P2 acted, result, trigger_kind, due_at: expect 4 permission errors
UPDATE app_execution SET acted=true; UPDATE app_execution SET result='x'; UPDATE app_execution SET trigger_kind='workflow'; UPDATE app_execution SET due_at=now();
\echo ==== P3 event row, other tenant row, closed row: expect UPDATE 0 x3 ; lock event row: 0 rows
UPDATE app_execution SET state='closed',outcome='cancelled' WHERE id='aaaaaaaa-0000-0000-0000-0000000000e1';
UPDATE app_execution SET state='closed',outcome='cancelled' WHERE id='bbbbbbbb-0000-0000-0000-000000000001';
UPDATE app_execution SET state='closed',outcome='cancelled' WHERE trigger_kind='workflow' AND state='closed' AND record_id=:r;
SELECT id FROM app_execution WHERE id='aaaaaaaa-0000-0000-0000-0000000000e1' FOR UPDATE;
\echo ==== P4 nava_app forges a workflow execution: expect check violation, then permission error
INSERT INTO app_execution(tenant_id,id,installation_id,handler_key,trigger_kind,record_id,origin_id) VALUES(:t,gen_random_uuid(),:i,'h','workflow',gen_random_uuid(),gen_random_uuid());
INSERT INTO app_execution(tenant_id,id,installation_id,handler_key,trigger_kind,record_id,origin_id,run_id) VALUES(:t,gen_random_uuid(),:i,'h','workflow',gen_random_uuid(),gen_random_uuid(),gen_random_uuid());
\echo ==== P5 the stop: expect UPDATE 1 then 0; plan
UPDATE app_execution SET state='closed',outcome='cancelled' WHERE tenant_id=:t AND run_id='cccccccc-0000-0000-0000-000000000001' AND trigger_kind='workflow' AND state<>'closed';
UPDATE app_execution SET state='closed',outcome='cancelled' WHERE tenant_id=:t AND run_id='cccccccc-0000-0000-0000-000000000001' AND trigger_kind='workflow' AND state<>'closed';
EXPLAIN(ANALYZE,BUFFERS,COSTS OFF,TIMING OFF,SUMMARY OFF) SELECT id FROM app_execution WHERE tenant_id=:t AND run_id='cccccccc-0000-0000-0000-000000000002' AND trigger_kind='workflow' AND state<>'closed' FOR UPDATE;
RESET ROLE; SET ROLE nava_worker;
SELECT u7(now()-interval '30 hours','00000000-0000-0000-0000-000000000000') lo, u7(now()-interval '29 hours','ffffffff-ffff-ffff-ffff-ffffffffffff') hi \gset
\echo ==== C1 count with IN (event, workflow)
EXPLAIN(ANALYZE,BUFFERS,COSTS OFF,TIMING OFF,SUMMARY OFF) SELECT count(*) FROM (SELECT 1 FROM app_execution WHERE tenant_id=:t AND installation_id=:i AND handler_key='create_issue' AND record_id=:r AND trigger_kind IN('event','workflow') AND origin_id BETWEEN :'lo' AND :'hi' LIMIT 21) x;
\echo ==== C2 count as UNION ALL, one arm per index
EXPLAIN(ANALYZE,BUFFERS,COSTS OFF,TIMING OFF,SUMMARY OFF) SELECT count(*) FROM (SELECT 1 FROM app_execution WHERE tenant_id=:t AND installation_id=:i AND handler_key='create_issue' AND record_id=:r AND trigger_kind='event' AND origin_id BETWEEN :'lo' AND :'hi' UNION ALL SELECT 1 FROM app_execution WHERE tenant_id=:t AND installation_id=:i AND handler_key='create_issue' AND record_id=:r AND trigger_kind='workflow' AND origin_id BETWEEN :'lo' AND :'hi' LIMIT 21) x;
\echo ==== C3 kind as a parameter, generic plan
SET plan_cache_mode=force_generic_plan;
PREPARE q(text) AS SELECT count(*) FROM (SELECT 1 FROM app_execution WHERE tenant_id=:t AND installation_id=:i AND handler_key='create_issue' AND record_id=:r AND trigger_kind=$1 AND origin_id BETWEEN :'lo' AND :'hi' LIMIT 21) x;
EXPLAIN(ANALYZE,BUFFERS,COSTS OFF,TIMING OFF,SUMMARY OFF) EXECUTE q('workflow');
RESET plan_cache_mode;
\echo ==== B1 run at step S; execution purged after 32 days (tenant was suspended); NextStep repeats insert-or-find
RESET ROLE;
INSERT INTO workflow_ref(tenant_id,outbox_id,step_id) VALUES(:t,'dddddddd-0000-0000-0000-000000000001','55555555-0000-0000-0000-000000000001');
INSERT INTO app_execution(tenant_id,id,installation_id,handler_key,trigger_kind,record_id,origin_id,run_id,step_id,definition_version_id,due_at,created_at,state,outcome,acted) VALUES(:t,'eeeeeeee-0000-0000-0000-000000000001',:i,'h','workflow',gen_random_uuid(),gen_random_uuid(),'dddddddd-0000-0000-0000-000000000001','55555555-0000-0000-0000-000000000001',gen_random_uuid(),now(),now()-interval '33 days','closed','ok',true);
SET ROLE nava_worker;
\set book 'INSERT INTO app_execution(tenant_id,id,installation_id,handler_key,trigger_kind,record_id,origin_id,run_id,step_id,definition_version_id,due_at) VALUES(:t,gen_random_uuid(),:i,''h'',''workflow'',gen_random_uuid(),gen_random_uuid(),''dddddddd-0000-0000-0000-000000000001'',''55555555-0000-0000-0000-000000000001'',gen_random_uuid(),now()) ON CONFLICT (tenant_id,run_id,step_id) WHERE trigger_kind=''workflow'' DO NOTHING;'
\echo before the purge: expect INSERT 0 0
:book
RESET ROLE; RESET app.tenant_id; SET ROLE nava_purge; DELETE FROM app_execution; RESET ROLE;
SET app.tenant_id='00000000-0000-0000-0000-000000000001'; SET ROLE nava_worker;
\echo after the purge: INSERT 0 1 means a second execution, so a second call
:book
\echo ==== B2 outcome read from call rows, before and after their 7-day purge
RESET ROLE;
INSERT INTO app_execution(tenant_id,id,installation_id,handler_key,trigger_kind,record_id,origin_id,run_id,step_id,definition_version_id,due_at,created_at,state,outcome,acted) VALUES(:t,'eeeeeeee-0000-0000-0000-000000000002',:i,'h','workflow',gen_random_uuid(),gen_random_uuid(),'dddddddd-0000-0000-0000-000000000002','55555555-0000-0000-0000-000000000002',gen_random_uuid(),now(),now()-interval '8 days','closed','ok',true);
INSERT INTO app_connection_call VALUES(:t,'eeeeeeee-0000-0000-0000-000000000002','create','started',now()-interval '8 days');
\set way 'SELECT CASE WHEN EXISTS(SELECT 1 FROM app_connection_call c WHERE c.tenant_id=e.tenant_id AND c.execution_id=e.id AND c.state=''started'') THEN ''on_unknown'' WHEN outcome=''ok'' THEN ''next'' ELSE ''on_failed'' END AS way_out, acted FROM app_execution e WHERE tenant_id=:t AND id=''eeeeeeee-0000-0000-0000-000000000002'';'
SET ROLE nava_worker;
:way
RESET ROLE; RESET app.tenant_id; SET ROLE nava_purge; DELETE FROM app_connection_call; RESET ROLE;
SET app.tenant_id='00000000-0000-0000-0000-000000000001'; SET ROLE nava_worker;
:way
RESET ROLE;
\echo ==== F1 with a foreign key, purging workflow_ref (closed 30 d) or the execution (32 d) fails
BEGIN; ALTER TABLE app_execution ADD CONSTRAINT f FOREIGN KEY(tenant_id,run_id) REFERENCES workflow_ref(tenant_id,outbox_id) NOT VALID;
DELETE FROM workflow_ref WHERE outbox_id='dddddddd-0000-0000-0000-000000000001'; ROLLBACK;
