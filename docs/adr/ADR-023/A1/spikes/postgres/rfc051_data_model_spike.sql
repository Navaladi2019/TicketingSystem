\set ON_ERROR_STOP 0
\pset pager off
CREATE ROLE nava_app LOGIN; CREATE ROLE nava_worker LOGIN; CREATE ROLE nava_purge LOGIN;
GRANT USAGE ON SCHEMA public TO nava_app,nava_worker,nava_purge;
CREATE TABLE app_installation(tenant_id uuid, id uuid, state text NOT NULL DEFAULT 'enabled', version int NOT NULL DEFAULT 1, PRIMARY KEY(tenant_id,id));
CREATE TABLE app_connection(tenant_id uuid, id uuid DEFAULT gen_random_uuid(), installation_id uuid NOT NULL, connection_key text NOT NULL, version int NOT NULL DEFAULT 1,
 PRIMARY KEY(tenant_id,id), UNIQUE(tenant_id,installation_id,connection_key), FOREIGN KEY(tenant_id,installation_id) REFERENCES app_installation(tenant_id,id));
CREATE TABLE app_connection_call(tenant_id uuid NOT NULL, installation_id uuid NOT NULL, execution_id uuid NOT NULL, call_key text NOT NULL,
 operation text NOT NULL, request_hash bytea NOT NULL, state text NOT NULL DEFAULT 'started' CHECK(state IN('started','done')), status int, created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(tenant_id,installation_id,execution_id,call_key));
DO $$ DECLARE t text; BEGIN FOREACH t IN ARRAY ARRAY['app_installation','app_connection','app_connection_call'] LOOP
 EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',t); EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',t);
 EXECUTE format('CREATE POLICY tp ON %I FOR ALL TO nava_app,nava_worker USING (tenant_id=NULLIF(current_setting(''app.tenant_id'',true),'''')::uuid) WITH CHECK (tenant_id=NULLIF(current_setting(''app.tenant_id'',true),'''')::uuid)',t); END LOOP; END $$;
CREATE POLICY ps ON app_connection_call FOR SELECT TO nava_purge USING (created_at < now()-interval '168 hours');
CREATE POLICY pd ON app_connection_call FOR DELETE TO nava_purge USING (created_at < now()-interval '168 hours');
GRANT SELECT,INSERT,UPDATE ON app_installation TO nava_app; GRANT SELECT,INSERT,UPDATE,DELETE ON app_connection TO nava_app;
GRANT SELECT,INSERT ON app_connection_call TO nava_worker; GRANT UPDATE(state,status) ON app_connection_call TO nava_worker;
GRANT SELECT(tenant_id,installation_id,execution_id,call_key,created_at),DELETE ON app_connection_call TO nava_purge;
-- 200 tenants, tenant 1 has half the rows; 500,000 rows over 7 days + 1 hour
INSERT INTO app_connection_call SELECT ('00000000-0000-0000-0000-'||lpad((CASE WHEN g%2=0 THEN 1 ELSE 2+g%199 END)::text,12,'0'))::uuid,
 md5('i'||(g%400))::uuid, gen_random_uuid(),'create-issue-1','create_issue',sha256(g::text::bytea),'done',201, now()-interval '169 hours'+ g*(interval '169 hours'/500000) FROM generate_series(1,500000) g;
VACUUM ANALYZE app_connection_call;
\echo == sizes without created_at index
SELECT count(*), count(*) FILTER (WHERE created_at<now()-interval '168 hours') old, pg_size_pretty(pg_relation_size('app_connection_call')) heap, pg_size_pretty(pg_indexes_size('app_connection_call')) idx FROM app_connection_call;
\set del 'EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) DELETE FROM app_connection_call WHERE (tenant_id,installation_id,execution_id,call_key) IN (SELECT tenant_id,installation_id,execution_id,call_key FROM app_connection_call WHERE created_at < now()-interval \'168 hours\' LIMIT 1000);'
\echo == NO INDEX: last (empty) batch
CREATE TABLE sv AS SELECT * FROM app_connection_call WHERE created_at<now()-interval '167 hours'; 
BEGIN; DELETE FROM app_connection_call WHERE created_at<now()-interval '167 hours 50 minutes'; SET ROLE nava_purge;
:del
ROLLBACK;
\echo == NO INDEX: 1000-row batch
BEGIN; SET ROLE nava_purge;
:del
ROLLBACK;
CREATE INDEX app_connection_call_purge_created ON app_connection_call(created_at); ANALYZE app_connection_call;
SELECT pg_size_pretty(pg_relation_size('app_connection_call_purge_created')) created_at_index;
\echo == INDEX: 1000-row batch
BEGIN; SET ROLE nava_purge;
:del
ROLLBACK;
VACUUM app_connection_call;
\echo == INDEX: empty batch
BEGIN; DELETE FROM app_connection_call WHERE created_at<now()-interval '167 hours 50 minutes'; SET ROLE nava_purge;
:del
ROLLBACK;
\echo == purge as role cannot see/delete fresh rows even with no predicate
BEGIN; SET ROLE nava_purge; SELECT count(*) visible_to_purge FROM app_connection_call; WITH d AS (DELETE FROM app_connection_call RETURNING created_at) SELECT count(*) deleted, max(created_at)<now()-interval '168 hours' all_old FROM d; ROLLBACK;
BEGIN; SET ROLE nava_purge; SELECT request_hash FROM app_connection_call LIMIT 1; ROLLBACK;
\echo == worker lookup by PK as nava_worker
BEGIN; SET ROLE nava_worker; SELECT set_config('app.tenant_id','00000000-0000-0000-0000-000000000001',true);
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT state,status FROM app_connection_call WHERE tenant_id='00000000-0000-0000-0000-000000000001' AND installation_id=md5('i2')::uuid AND execution_id=gen_random_uuid() AND call_key='x';
\echo == call_key without length limit
INSERT INTO app_connection_call(tenant_id,installation_id,execution_id,call_key,operation,request_hash) SELECT '00000000-0000-0000-0000-000000000001',gen_random_uuid(),gen_random_uuid(),(SELECT string_agg(md5(random()::text),'') FROM generate_series(1,200)),'o','\x00';
ROLLBACK;
\echo == pg_column_size vs text size for the 64 KiB check
CREATE TEMP TABLE j(d jsonb); INSERT INTO j SELECT jsonb_build_object('p',repeat('a',500000)); SELECT pg_column_size(d), octet_length(d::text) FROM j;
