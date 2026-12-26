\set ON_ERROR_STOP 1
CREATE ROLE w LOGIN; CREATE ROLE a LOGIN; CREATE ROLE p LOGIN;
CREATE TABLE app_installation(tenant_id uuid,id uuid,state text NOT NULL,PRIMARY KEY(tenant_id,id));
CREATE TABLE app_kv(tenant_id uuid,installation_id uuid,key text,value text,version int,PRIMARY KEY(tenant_id,installation_id,key));
CREATE TABLE app_execution(tenant_id uuid NOT NULL,id uuid NOT NULL,installation_id uuid NOT NULL,handler_key text NOT NULL,trigger_kind text NOT NULL,record_id uuid,origin_id uuid,trigger_at timestamptz NOT NULL,created_at timestamptz NOT NULL DEFAULT now(),attempt int NOT NULL DEFAULT 0,state text NOT NULL DEFAULT 'open',running_until timestamptz,PRIMARY KEY(tenant_id,id));
CREATE UNIQUE INDEX claim ON app_execution(tenant_id,installation_id,handler_key,record_id,origin_id) WHERE trigger_kind='event';
CREATE TABLE app_engine_slot(tenant_id uuid,slot smallint,execution_id uuid,running_until timestamptz NOT NULL DEFAULT '-infinity',PRIMARY KEY(tenant_id,slot));
CREATE FUNCTION u7(t timestamptz, r uuid) RETURNS uuid LANGUAGE sql IMMUTABLE AS $$ SELECT (lpad(to_hex((extract(epoch from t)*1000)::bigint),12,'0')||'7'||substr(replace(r::text,'-',''),14))::uuid $$;
DO $$DECLARE t text; BEGIN FOREACH t IN ARRAY ARRAY['app_installation','app_kv','app_execution','app_engine_slot'] LOOP
EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',t);EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',t);
EXECUTE format($q$CREATE POLICY s ON %I FOR SELECT TO w,a USING (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid)$q$,t);
EXECUTE format($q$CREATE POLICY i ON %I FOR INSERT TO w,a WITH CHECK (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid)$q$,t);
EXECUTE format($q$CREATE POLICY u ON %I FOR UPDATE TO w,a USING (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid)$q$,t);
EXECUTE format($q$CREATE POLICY d ON %I FOR DELETE TO w,a USING (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid)$q$,t);
EXECUTE format('GRANT SELECT,INSERT,UPDATE,DELETE ON %I TO a',t); END LOOP; END$$;
GRANT SELECT ON app_installation TO w; GRANT SELECT,INSERT,UPDATE,DELETE ON app_kv,app_engine_slot TO w;
GRANT SELECT,INSERT(tenant_id,id,installation_id,handler_key,trigger_kind,record_id,origin_id,trigger_at),UPDATE(attempt,state,running_until) ON app_execution TO w;
CREATE POLICY ps ON app_execution FOR SELECT TO p USING (created_at < now()-interval '768 hours');
CREATE POLICY pd ON app_execution FOR DELETE TO p USING (created_at < now()-interval '768 hours');
GRANT SELECT(tenant_id,id,created_at),DELETE ON app_execution TO p;
-- 300k rows, 100 tenants, half in tenant 1; one loop record holds 15,000
INSERT INTO app_execution(tenant_id,id,installation_id,handler_key,trigger_kind,record_id,origin_id,trigger_at,created_at,state)
SELECT ('00000000-0000-0000-0000-'||lpad(tn::text,12,'0'))::uuid,u7(ts,gen_random_uuid()),'11111111-0000-0000-0000-000000000001','on_updated','event',
 CASE WHEN n<=15000 THEN '22222222-0000-0000-0000-000000000001'::uuid ELSE gen_random_uuid() END,u7(ts,gen_random_uuid()),ts,ts,'closed'
FROM (SELECT n,CASE WHEN n<=150000 THEN 1 ELSE 2+n%99 END tn, now()-(CASE WHEN n<=15000 THEN n*interval '2.9 minutes' ELSE random()*interval '33 days' END) ts FROM generate_series(1,300000) n) x;
INSERT INTO app_installation VALUES('00000000-0000-0000-0000-000000000001','11111111-0000-0000-0000-000000000001','enabled');
INSERT INTO app_engine_slot(tenant_id,slot) VALUES('00000000-0000-0000-0000-000000000001',1);
VACUUM ANALYZE;
SELECT proname,proleakproof FROM pg_proc WHERE proname IN('uuid_ge','uuid_le','uuid_eq','timestamptz_gt','timestamptz_lt');
\set t '''00000000-0000-0000-0000-000000000001'''
SET app.tenant_id='00000000-0000-0000-0000-000000000001';
SET ROLE w; SET plan_cache_mode=force_custom_plan;
\echo == count by created_at on claim index
EXPLAIN(ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT count(*) FROM app_execution WHERE tenant_id=:t AND installation_id='11111111-0000-0000-0000-000000000001' AND handler_key='on_updated' AND record_id='22222222-0000-0000-0000-000000000001' AND trigger_kind='event' AND created_at>now()-interval '1 hour';
\echo == count by origin range on claim index
SELECT public.u7(now()-interval '1 hour','00000000-0000-0000-0000-000000000000') lo \gset
EXPLAIN(ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT count(*) FROM (SELECT 1 FROM app_execution WHERE tenant_id=:t AND installation_id='11111111-0000-0000-0000-000000000001' AND handler_key='on_updated' AND record_id='22222222-0000-0000-0000-000000000001' AND trigger_kind='event' AND origin_id>=:'lo' AND origin_id<='ffffffff-ffff-ffff-ffff-ffffffffffff' LIMIT 21) x;
\echo == FOR SHARE on app_installation with SELECT only
\set ON_ERROR_STOP 0
SELECT state FROM app_installation FOR SHARE;
\set ON_ERROR_STOP 1
RESET ROLE; RESET app.tenant_id; SET ROLE p;
\echo == purge last batch without index, as p
EXPLAIN(ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT tenant_id,id FROM app_execution WHERE created_at<now()-interval '900 hours' LIMIT 1000;
RESET ROLE; CREATE INDEX purge ON app_execution(created_at); SET ROLE p;
\echo == with index
EXPLAIN(ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT tenant_id,id FROM app_execution WHERE created_at<now()-interval '900 hours' LIMIT 1000;
SELECT count(*) AS purge_sees, min(now()-created_at) AS youngest FROM app_execution;
BEGIN; DELETE FROM app_execution; ROLLBACK;
RESET ROLE; SELECT indexrelname,pg_size_pretty(pg_relation_size(indexrelid)) FROM pg_stat_user_indexes WHERE relname='app_execution'; SELECT pg_size_pretty(pg_relation_size('app_execution')) heap;
