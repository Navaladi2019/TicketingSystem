Archived verbatim: `rfc-038-data-spike.sql`

~~~~sql
\set ON_ERROR_STOP 0
\set VERBOSITY verbose
CREATE ROLE nava_onboard NOLOGIN; CREATE ROLE nava_app NOLOGIN; CREATE ROLE nava_worker NOLOGIN; CREATE ROLE nava_tenant_list NOLOGIN; CREATE ROLE own NOLOGIN;
GRANT CREATE ON SCHEMA public TO own; SET ROLE own;
CREATE TABLE tenants(id uuid primary key, state text not null, onboarding_request_hash bytea, created_at timestamptz not null default now(), time_zone text not null default 'UTC', display_name text,
 constraint tenants_state_check check(state in ('provisioning','active')));
CREATE TABLE tenant_email_domain(tenant_id uuid not null references tenants(id), domain text not null, primary key(domain) include(tenant_id));
ALTER TABLE tenants ENABLE ROW LEVEL SECURITY; ALTER TABLE tenant_email_domain ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenants FORCE ROW LEVEL SECURITY; ALTER TABLE tenant_email_domain FORCE ROW LEVEL SECURITY;
\set me 'id = NULLIF(current_setting(''app.tenant_id'', true), '''')::uuid'
CREATE POLICY t_app ON tenants FOR SELECT TO nava_app,nava_worker USING (:me);
CREATE POLICY t_sel ON tenants FOR SELECT TO nava_onboard USING (:me);
CREATE POLICY t_ins ON tenants FOR INSERT TO nava_onboard WITH CHECK (:me AND state='provisioning');
CREATE POLICY t_act ON tenants FOR UPDATE TO nava_onboard USING (:me AND state='provisioning') WITH CHECK (:me AND state='active');
CREATE POLICY t_own ON tenants FOR UPDATE TO nava_app USING (:me) WITH CHECK (:me);
GRANT SELECT(id,state,time_zone,display_name), UPDATE(time_zone,display_name) ON tenants TO nava_app;
GRANT SELECT(id,state,onboarding_request_hash,created_at), INSERT(id,state,onboarding_request_hash,display_name), UPDATE(state) ON tenants TO nava_onboard;
RESET ROLE;
INSERT INTO tenants(id,state,created_at,display_name) SELECT ('00000000-0000-4000-8000-'||lpad(g::text,12,'0'))::uuid, CASE WHEN g<=2 THEN 'provisioning' ELSE 'active' END, now()-g*interval '1 min','T'||g FROM generate_series(1,10000) g;
INSERT INTO tenant_email_domain SELECT id, 'd'||n||'.'||right(id::text,12)||'.test' FROM tenants, generate_series(1,2) n;
ANALYZE;
\echo == D3 DDL (locks, time)
SET ROLE own;
\timing on
ALTER TABLE tenants ADD COLUMN state_version bigint NOT NULL DEFAULT 1;
ALTER TABLE tenants DROP CONSTRAINT tenants_state_check, ADD CONSTRAINT tenants_state_check CHECK (state IN ('provisioning','active','suspended')) NOT VALID;
ALTER TABLE tenants VALIDATE CONSTRAINT tenants_state_check;
\timing off
CREATE POLICY t_sus ON tenants FOR UPDATE TO nava_onboard USING (:me AND state='active') WITH CHECK (:me AND state='suspended');
CREATE POLICY t_rea ON tenants FOR UPDATE TO nava_onboard USING (:me AND state='suspended') WITH CHECK (:me AND state='active');
\set a '00000000-0000-4000-8000-000000000003'
\set p '00000000-0000-4000-8000-000000000001'
\echo == no trigger: active->active no-op (0 rows today)
BEGIN; SET LOCAL ROLE nava_onboard; SET LOCAL app.tenant_id=:'a'; UPDATE tenants SET state='active' WHERE id=:'a'; UPDATE tenants SET state=state WHERE id=:'a'; ROLLBACK;
SET ROLE own;
CREATE FUNCTION tr() RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER SET search_path=pg_catalog,public AS $$ BEGIN
 IF (OLD.state,NEW.state) NOT IN (('provisioning','active'),('active','suspended'),('suspended','active')) THEN RAISE EXCEPTION 'tenants: % -> % refused',OLD.state,NEW.state USING ERRCODE='23514'; END IF;
 NEW.state_version := OLD.state_version+1; RETURN NEW; END $$;
CREATE TRIGGER tr BEFORE UPDATE OF state ON tenants FOR EACH ROW EXECUTE FUNCTION tr();
RESET ROLE;
\echo == as RFC grants: If-Match update without SELECT(state_version)
BEGIN; SET LOCAL ROLE nava_onboard; SET LOCAL app.tenant_id=:'a'; UPDATE tenants SET state='suspended' WHERE id=:'a' AND state_version=1; ROLLBACK;
BEGIN; SET LOCAL ROLE nava_onboard; SET LOCAL app.tenant_id=:'a'; UPDATE tenants SET state='suspended' WHERE id=:'a' RETURNING state_version; ROLLBACK;
GRANT SELECT(state_version) ON tenants TO nava_onboard;
\echo == with grant
BEGIN; SET LOCAL ROLE nava_onboard; SET LOCAL app.tenant_id=:'a'; UPDATE tenants SET state='suspended' WHERE id=:'a' AND state_version=1 RETURNING state,state_version; ROLLBACK;
\echo == matrix of 9 transitions, with superuser setting start state
DO $$ DECLARE f text; t text; n int; BEGIN
 FOREACH f IN ARRAY ARRAY['provisioning','active','suspended'] LOOP FOREACH t IN ARRAY ARRAY['provisioning','active','suspended'] LOOP
 BEGIN
  ALTER TABLE tenants DISABLE TRIGGER tr; UPDATE tenants SET state=f WHERE id='00000000-0000-4000-8000-000000000003'; ALTER TABLE tenants ENABLE TRIGGER tr;
  PERFORM set_config('app.tenant_id','00000000-0000-4000-8000-000000000003',true); SET LOCAL ROLE nava_onboard;
  UPDATE tenants SET state=t WHERE id='00000000-0000-4000-8000-000000000003'; GET DIAGNOSTICS n=ROW_COUNT; RESET ROLE;
  RAISE EXCEPTION USING ERRCODE='P0099', MESSAGE=n||' row(s)';
 EXCEPTION WHEN OTHERS THEN RAISE WARNING '% -> %: % %',f,t,SQLSTATE,SQLERRM; END; RESET ROLE; END LOOP; END LOOP; END $$;
\echo == same matrix, trigger only (policies bypassed as superuser)
DO $$ DECLARE f text; t text; n int; BEGIN
 FOREACH f IN ARRAY ARRAY['provisioning','active','suspended'] LOOP FOREACH t IN ARRAY ARRAY['provisioning','active','suspended'] LOOP
 BEGIN
  ALTER TABLE tenants DISABLE TRIGGER tr; UPDATE tenants SET state=f WHERE id='00000000-0000-4000-8000-000000000003'; ALTER TABLE tenants ENABLE TRIGGER tr;
  UPDATE tenants SET state=t WHERE id='00000000-0000-4000-8000-000000000003'; GET DIAGNOSTICS n=ROW_COUNT;
  RAISE EXCEPTION USING ERRCODE='P0099', MESSAGE=n||' row(s)';
 EXCEPTION WHEN OTHERS THEN RAISE WARNING '% -> %: % %',f,t,SQLSTATE,SQLERRM; END; END LOOP; END LOOP; END $$;
\echo == state_version written directly: nava_onboard, nava_app, owner, superuser; smuggled with state
BEGIN; SET LOCAL ROLE nava_onboard; SET LOCAL app.tenant_id=:'a'; UPDATE tenants SET state_version=99 WHERE id=:'a'; ROLLBACK;
BEGIN; SET LOCAL ROLE nava_app; SET LOCAL app.tenant_id=:'a'; UPDATE tenants SET state_version=99 WHERE id=:'a'; ROLLBACK;
BEGIN; SET LOCAL ROLE own; SET LOCAL app.tenant_id=:'a'; UPDATE tenants SET state_version=99 WHERE id=:'a'; ROLLBACK;
BEGIN; UPDATE tenants SET state_version=99 WHERE id=:'a' RETURNING state_version; ROLLBACK;
BEGIN; UPDATE tenants SET state_version=99, state='suspended' WHERE id=:'a' RETURNING state_version; ROLLBACK;
BEGIN; SET LOCAL ROLE nava_app; SET LOCAL app.tenant_id=:'a'; UPDATE tenants SET display_name='x' WHERE id=:'a'; RESET ROLE; SELECT state_version FROM tenants WHERE id=:'a'; ROLLBACK;
\echo == trigger disabled => skip onboarding again
BEGIN; ALTER TABLE tenants DISABLE TRIGGER tr; SET LOCAL ROLE nava_onboard; SET LOCAL app.tenant_id=:'p'; UPDATE tenants SET state='suspended' WHERE id=:'p'; UPDATE tenants SET state='active' WHERE id=:'p'; ROLLBACK;
\echo == list role
CREATE POLICY tenants_list ON tenants FOR SELECT TO nava_tenant_list USING (true);
CREATE POLICY email_domain_list ON tenant_email_domain FOR SELECT TO nava_tenant_list USING (true);
GRANT SELECT(id,state,state_version,display_name,created_at) ON tenants TO nava_tenant_list; GRANT SELECT(tenant_id,domain) ON tenant_email_domain TO nava_tenant_list;
SET ROLE nava_tenant_list;
SELECT count(*) FROM tenants; SELECT onboarding_request_hash FROM tenants LIMIT 1; SELECT time_zone FROM tenants LIMIT 1; SELECT 1 FROM tenants LIMIT 1 FOR SHARE; UPDATE tenants SET state='active'; DELETE FROM tenant_email_domain; SELECT * FROM tenants LIMIT 1;
BEGIN; SET TRANSACTION READ WRITE; CREATE TEMP TABLE x(i int); ROLLBACK;
\echo == plans
\set q 'WITH page AS (SELECT id,state,state_version,display_name,created_at FROM tenants WHERE (created_at,id) > (SELECT created_at,id FROM tenants WHERE id=\'00000000-0000-4000-8000-000000005000\') ORDER BY created_at,id LIMIT 201) SELECT p.*, d.domains FROM page p LEFT JOIN (SELECT tenant_id, array_agg(domain ORDER BY domain) domains FROM tenant_email_domain WHERE tenant_id = ANY(ARRAY(SELECT id FROM page)) GROUP BY 1) d ON d.tenant_id=p.id ORDER BY created_at,id'
EXPLAIN (ANALYZE,BUFFERS) :q; EXPLAIN (ANALYZE,BUFFERS) :q;
EXPLAIN (ANALYZE,BUFFERS) SELECT id,state FROM tenants WHERE id=(SELECT tenant_id FROM tenant_email_domain WHERE domain='d1.000000000777.test');
EXPLAIN (ANALYZE,BUFFERS) SELECT domain FROM tenant_email_domain WHERE tenant_id=:'a';
RESET ROLE;
\echo == down-migration with a suspended tenant
UPDATE tenants SET state='suspended' WHERE id=:'a';
ALTER TABLE tenants DROP CONSTRAINT tenants_state_check, ADD CONSTRAINT tenants_state_check CHECK (state IN ('provisioning','active'));
\set a '00000000-0000-4000-8000-000000000003'
\set p '00000000-0000-4000-8000-000000000001'
ALTER TABLE tenants DISABLE TRIGGER tr; UPDATE tenants SET state='active',state_version=1 WHERE id=:'a';
\echo == NO TRIGGER active->active ; p skip onboarding
BEGIN; SET LOCAL ROLE nava_onboard; SET LOCAL app.tenant_id=:'a'; UPDATE tenants SET state='active' WHERE id=:'a'; UPDATE tenants SET state=state WHERE id=:'a'; ROLLBACK;
BEGIN; SET LOCAL ROLE nava_onboard; SET LOCAL app.tenant_id=:'p'; UPDATE tenants SET state='suspended' WHERE id=:'p'; UPDATE tenants SET state='active' WHERE id=:'p'; ROLLBACK;
ALTER TABLE tenants ENABLE TRIGGER tr;
\echo == owner direct state_version
BEGIN; SET LOCAL ROLE own; SET LOCAL app.tenant_id=:'a'; UPDATE tenants SET state_version=99 WHERE id=:'a'; ROLLBACK;
\echo == other tenant
BEGIN; SET LOCAL ROLE nava_onboard; SET LOCAL app.tenant_id=:'p'; UPDATE tenants SET state='suspended' WHERE id=:'a'; ROLLBACK;
\echo == page with join instead of ANY(initplan)
SET ROLE nava_tenant_list;
EXPLAIN (ANALYZE,BUFFERS) WITH page AS MATERIALIZED (SELECT id,state,state_version,display_name,created_at FROM tenants WHERE (created_at,id) > (SELECT created_at,id FROM tenants WHERE id='00000000-0000-4000-8000-000000005000') ORDER BY created_at,id LIMIT 201) SELECT p.id,p.state,p.state_version,p.display_name,p.created_at,array_agg(d.domain ORDER BY d.domain) FILTER (WHERE d.domain IS NOT NULL) FROM page p LEFT JOIN tenant_email_domain d ON d.tenant_id=p.id GROUP BY 1,2,3,4,5 ORDER BY 5,1;
RESET ROLE;
\echo == audit read 100k
CREATE TABLE pal(id uuid primary key, occurred_at timestamptz, txid xid8, action text, subject_type text, subject_key text, actor_system text, source text, request_id text, detail json, unique(txid,subject_type,subject_key,action));
INSERT INTO pal SELECT gen_random_uuid(), now()-g*interval '50 min', g::text::xid8,'update','tenant',('00000000-0000-4000-8000-'||lpad((g%10000)::text,12,'0')),'operator:00000000-0000-4000-8000-000000000000','system','req', '{"before":{"state":"active"},"after":{"state":"suspended","reason_code":"nonpayment"}}' FROM generate_series(1,100000) g; ANALYZE pal;
EXPLAIN (ANALYZE,BUFFERS) SELECT * FROM pal WHERE subject_type='tenant' AND subject_key=:'a' ORDER BY occurred_at DESC,id DESC LIMIT 50;

~~~~
