\set ON_ERROR_STOP 1
\pset pager off
\pset footer off
SET client_min_messages=warning;
CREATE ROLE nava_app LOGIN; CREATE ROLE nava_worker LOGIN; CREATE ROLE nava_purge LOGIN;
CREATE FUNCTION u7(t timestamptz, r uuid) RETURNS uuid LANGUAGE sql IMMUTABLE AS $$ SELECT (lpad(to_hex((extract(epoch from t)*1000)::bigint),12,'0')||'7'||substr(replace(r::text,'-',''),14))::uuid $$;
CREATE TABLE workflow_ref(tenant_id uuid,outbox_id uuid,step_id uuid,closed_at timestamptz,app_execution_id uuid,PRIMARY KEY(tenant_id,outbox_id));
CREATE TABLE app_installation(tenant_id uuid,id uuid,app_version int NOT NULL,PRIMARY KEY(tenant_id,id));
CREATE TABLE workflow_app_use(tenant_id uuid,definition_version_id uuid,step_id uuid,installation_id uuid NOT NULL,handler_key text NOT NULL,PRIMARY KEY(tenant_id,definition_version_id,step_id),FOREIGN KEY(tenant_id,installation_id) REFERENCES app_installation(tenant_id,id));
CREATE TABLE app_connection_call(tenant_id uuid,execution_id uuid,call_key text,state text NOT NULL,created_at timestamptz NOT NULL DEFAULT now(),PRIMARY KEY(tenant_id,execution_id,call_key));
CREATE TABLE app_execution(tenant_id uuid NOT NULL,id uuid NOT NULL,installation_id uuid NOT NULL,handler_key text NOT NULL,app_version int NOT NULL DEFAULT 1,trigger_kind text NOT NULL,record_id uuid,origin_id uuid,depth int NOT NULL DEFAULT 1,trigger_at timestamptz NOT NULL DEFAULT now(),changed_fields text[],created_at timestamptz NOT NULL DEFAULT now(),attempt int NOT NULL DEFAULT 0,state text NOT NULL DEFAULT 'open',outcome text,PRIMARY KEY(tenant_id,id));
CREATE UNIQUE INDEX ev_claim ON app_execution(tenant_id,installation_id,handler_key,record_id,origin_id) WHERE trigger_kind='event';
CREATE INDEX ex_purge ON app_execution(created_at);
CREATE INDEX ex_list ON app_execution(tenant_id,installation_id,id);
DO $$DECLARE t text; q text:='tenant_id=NULLIF(current_setting(''app.tenant_id'',true),'''')::uuid'; BEGIN FOREACH t IN ARRAY ARRAY['workflow_ref','app_installation','workflow_app_use','app_connection_call','app_execution'] LOOP
EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',t);EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',t);
EXECUTE format('CREATE POLICY s ON %I FOR SELECT TO nava_app,nava_worker USING (%s)',t,q);
EXECUTE format('CREATE POLICY i ON %I FOR INSERT TO nava_app,nava_worker WITH CHECK (%s)',t,q);
EXECUTE format('CREATE POLICY uw ON %I FOR UPDATE TO nava_worker USING (%s) WITH CHECK (%s)',t,q,q);
EXECUTE format('GRANT SELECT ON %I TO nava_app,nava_worker',t); END LOOP;
EXECUTE format('CREATE POLICY ua ON app_installation FOR UPDATE TO nava_app USING (%s) WITH CHECK (%s)',q,q); END$$;
GRANT UPDATE(app_version) ON app_installation TO nava_app; GRANT INSERT ON workflow_app_use TO nava_app;
GRANT INSERT,UPDATE ON workflow_ref,app_connection_call TO nava_worker;
CREATE POLICY ps ON app_execution FOR SELECT TO nava_purge USING(created_at<now()-interval '768 hours');
CREATE POLICY pd ON app_execution FOR DELETE TO nava_purge USING(created_at<now()-interval '768 hours');
GRANT SELECT(tenant_id,id,created_at),DELETE ON app_execution TO nava_purge;
CREATE POLICY ps ON app_connection_call FOR SELECT TO nava_purge USING(created_at<now()-interval '168 hours');
CREATE POLICY pd ON app_connection_call FOR DELETE TO nava_purge USING(created_at<now()-interval '168 hours');
GRANT SELECT(tenant_id,execution_id,created_at),DELETE ON app_connection_call TO nava_purge;
-- 200k event rows, 100 tenants, half in tenant 1
INSERT INTO app_execution(tenant_id,id,installation_id,handler_key,trigger_kind,record_id,origin_id,trigger_at,created_at,state,outcome)
SELECT ('00000000-0000-0000-0000-'||lpad((CASE WHEN n<=100000 THEN 1 ELSE 2+n%99 END)::text,12,'0'))::uuid,u7(ts,gen_random_uuid()),'11111111-0000-0000-0000-000000000001','create_issue','event',CASE WHEN n<=5000 THEN '22222222-0000-0000-0000-000000000001'::uuid ELSE gen_random_uuid() END,u7(ts,gen_random_uuid()),ts,ts,'closed','ok'
FROM (SELECT n,now()-(CASE WHEN n<=5000 THEN n*interval '9 minutes' ELSE random()*interval '31 days' END) ts FROM generate_series(1,200000) n) x;
VACUUM FULL app_execution;
\echo == size before RFC-056 columns and indexes (200,000 event rows)
SELECT pg_relation_size('app_execution') heap,(SELECT sum(pg_relation_size(indexrelid)) FROM pg_index WHERE indrelid='app_execution'::regclass) idx, round(avg(pg_column_size(e.*)),1) AS row_bytes FROM app_execution e;
-- RFC-056 section 4
ALTER TABLE app_execution ADD run_id uuid,ADD step_id uuid,ADD definition_version_id uuid,ADD due_at timestamptz,ADD result text,ADD acted boolean NOT NULL DEFAULT false;
ALTER TABLE app_execution ADD CONSTRAINT wf CHECK(CASE WHEN trigger_kind='workflow' THEN num_nulls(record_id,origin_id,run_id,step_id,definition_version_id,due_at)=0 ELSE num_nonnulls(run_id,step_id,definition_version_id,due_at,result)=0 END);
CREATE UNIQUE INDEX wf_step ON app_execution(tenant_id,run_id,step_id) WHERE trigger_kind='workflow';
CREATE INDEX wf_count ON app_execution(tenant_id,installation_id,handler_key,record_id,origin_id) WHERE trigger_kind='workflow';
VACUUM FULL app_execution;
\echo == size after, still event rows only
SELECT pg_relation_size('app_execution') heap,(SELECT sum(pg_relation_size(indexrelid)) FROM pg_index WHERE indrelid='app_execution'::regclass) idx, round(avg(pg_column_size(e.*)),1) AS row_bytes FROM app_execution e;
GRANT INSERT(tenant_id,id,installation_id,handler_key,app_version,trigger_kind,record_id,origin_id,depth,trigger_at,changed_fields) ON app_execution TO nava_app,nava_worker;
GRANT INSERT(run_id,step_id,definition_version_id,due_at),UPDATE(attempt,state,outcome,acted,result) ON app_execution TO nava_worker;
GRANT UPDATE(state,outcome) ON app_execution TO nava_app;
CREATE POLICY app_execution_app_stop ON app_execution FOR UPDATE TO nava_app
 USING(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid AND trigger_kind='workflow' AND state<>'closed')
 WITH CHECK(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid AND trigger_kind='workflow' AND state='closed' AND outcome='cancelled');
-- 100k workflow rows, same skew
INSERT INTO app_execution(tenant_id,id,installation_id,handler_key,trigger_kind,record_id,origin_id,trigger_at,created_at,state,outcome,run_id,step_id,definition_version_id,due_at)
SELECT ('00000000-0000-0000-0000-'||lpad((CASE WHEN n<=50000 THEN 1 ELSE 2+n%99 END)::text,12,'0'))::uuid,u7(ts,gen_random_uuid()),'11111111-0000-0000-0000-000000000001','create_issue','workflow',CASE WHEN n<=5000 THEN '22222222-0000-0000-0000-000000000001'::uuid ELSE gen_random_uuid() END,u7(ts,gen_random_uuid()),ts,ts,'closed','ok',u7(ts,gen_random_uuid()),gen_random_uuid(),gen_random_uuid(),ts+interval '1 day'
FROM (SELECT n,now()-(CASE WHEN n<=5000 THEN n*interval '9 minutes' ELSE random()*interval '31 days' END) ts FROM generate_series(1,100000) n) x;
VACUUM ANALYZE;
SELECT relname,pg_size_pretty(pg_relation_size(oid)) FROM pg_class WHERE relname IN('app_execution','wf_step','wf_count','ev_claim','ex_purge','ex_list','app_execution_pkey');
