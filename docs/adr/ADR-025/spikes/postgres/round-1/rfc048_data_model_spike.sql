\set ON_ERROR_STOP 0
\pset pager off
SELECT version();
CREATE ROLE owner_ NOLOGIN; CREATE ROLE nava_app NOLOGIN; CREATE ROLE nava_worker NOLOGIN; CREATE ROLE nava_purge NOLOGIN; CREATE ROLE nava_groupsync NOLOGIN;
GRANT CREATE, USAGE ON SCHEMA public TO owner_; GRANT USAGE ON SCHEMA public TO PUBLIC;
SET ROLE owner_;
CREATE FUNCTION tid() RETURNS text LANGUAGE sql AS 'select 1::text'; DROP FUNCTION tid();
CREATE TABLE tenants(id uuid PRIMARY KEY, state text NOT NULL);
CREATE TABLE principals(tenant_id uuid NOT NULL REFERENCES tenants, id uuid NOT NULL, keycloak_user_id text, enabled boolean NOT NULL, synced_at timestamptz NOT NULL, kind text NOT NULL DEFAULT 'user', display_name text, deleted_at timestamptz,
 PRIMARY KEY(tenant_id,id), UNIQUE(tenant_id,keycloak_user_id), UNIQUE(tenant_id,id,kind),
 CHECK (kind IN ('user','integration','external','app')), CHECK ((kind IN ('external','app'))=(keycloak_user_id IS NULL)));
CREATE TABLE app_installation(tenant_id uuid NOT NULL, id uuid NOT NULL, app_key text NOT NULL, principal_id uuid NOT NULL, principal_kind text NOT NULL DEFAULT 'app' CHECK(principal_kind='app'), scopes text[] NOT NULL, state text NOT NULL DEFAULT 'enabled',
 PRIMARY KEY(tenant_id,id), UNIQUE(tenant_id,id,principal_id), FOREIGN KEY(tenant_id,principal_id,principal_kind) REFERENCES principals(tenant_id,id,kind));
CREATE UNIQUE INDEX ON app_installation(tenant_id,app_key) WHERE state<>'uninstalled';
CREATE TABLE scoped_token(tenant_id uuid NOT NULL, id uuid NOT NULL, token_hash bytea NOT NULL CHECK(octet_length(token_hash)=32), audience text NOT NULL, principal_id uuid NOT NULL, installation_id uuid, scopes text[] NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), expires_at timestamptz NOT NULL, revoked_at timestamptz,
 CONSTRAINT scoped_token_pkey PRIMARY KEY(tenant_id,id), CONSTRAINT scoped_token_hash_key UNIQUE(token_hash),
 CONSTRAINT scoped_token_installation_fkey FOREIGN KEY(tenant_id,installation_id,principal_id) REFERENCES app_installation(tenant_id,id,principal_id),
 CHECK(audience<>'api' OR installation_id IS NOT NULL), CHECK(expires_at<=created_at+interval '2160 hours'));
CREATE INDEX scoped_token_purge_expires ON scoped_token(expires_at);
RESET ROLE;
-- 200 tenants; tenant 1 is big: 50 installations; others 5; 2 live + 20 rotated tokens each
INSERT INTO tenants SELECT ('00000000-0000-0000-0000-'||lpad(g::text,12,'0'))::uuid,'active' FROM generate_series(1,200) g;
INSERT INTO principals SELECT t.id, md5(t.id::text||i)::uuid, NULL,true,now(),'app','app '||i FROM tenants t, generate_series(1,50) i WHERE i<=5 OR t.id='00000000-0000-0000-0000-000000000001';
INSERT INTO principals SELECT t.id, gen_random_uuid(), gen_random_uuid()::text,true,now(),'user' FROM tenants t, generate_series(1,100) i;
INSERT INTO app_installation SELECT tenant_id,id,display_name,id,'app','{records:read}','enabled' FROM principals WHERE kind='app';
INSERT INTO scoped_token SELECT tenant_id,gen_random_uuid(),sha256((id::text||i)::bytea),'api',principal_id,id,'{records:read}',now(),now()+interval '80 days',CASE WHEN i>2 THEN now() END FROM app_installation, generate_series(1,22) i;
DO $$DECLARE t text; BEGIN FOREACH t IN ARRAY ARRAY['principals','app_installation','scoped_token'] LOOP
 EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY; ALTER TABLE %I FORCE ROW LEVEL SECURITY',t,t);
 EXECUTE format($p$CREATE POLICY %s_select ON %I FOR SELECT TO nava_app USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)$p$,t,t);
END LOOP; END$$;
ALTER TABLE tenants ENABLE ROW LEVEL SECURITY; CREATE POLICY tt ON tenants FOR SELECT TO nava_app USING (id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY scoped_token_insert ON scoped_token FOR INSERT TO nava_app WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY scoped_token_update ON scoped_token FOR UPDATE TO nava_app USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid) WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
GRANT SELECT ON tenants,principals,app_installation,scoped_token TO nava_app; GRANT INSERT, UPDATE(revoked_at,expires_at) ON scoped_token TO nava_app; GRANT UPDATE(state) ON app_installation TO nava_app;
VACUUM ANALYZE;
SELECT 'tokens' k,count(*) FROM scoped_token UNION ALL SELECT 'installations',count(*) FROM app_installation UNION ALL SELECT 'principals',count(*) FROM principals;
SELECT proname,proleakproof FROM pg_proc WHERE proname IN ('byteaeq','uuid_eq','current_setting');
SELECT encode(token_hash,'hex') h, tenant_id t FROM scoped_token WHERE tenant_id='00000000-0000-0000-0000-000000000001' AND revoked_at IS NULL LIMIT 1 \gset
\set q 'EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF,SUMMARY OFF)'

\echo ===== V1: D5 as drafted + explicit WHERE token_hash
CREATE POLICY scoped_token_lookup ON scoped_token FOR SELECT TO nava_app USING (token_hash = decode(current_setting('app.token_hash',true),'hex'));
SET ROLE nava_app;
BEGIN; SELECT set_config('app.token_hash',:'h',true) \g /dev/null
:q SELECT tenant_id,id FROM scoped_token WHERE token_hash=decode(:'h','hex');
\echo ===== V2: D5 as drafted, policy only (no WHERE, needed when token_hash has no SELECT grant)
:q SELECT tenant_id,id FROM scoped_token;
SELECT count(*) AS v2_rows FROM scoped_token;
\echo ===== V2b: policy only, tenant also set (what N1 describes)
SELECT set_config('app.tenant_id','00000000-0000-0000-0000-000000000002',true) \g /dev/null
SELECT count(*) AS rows_seen, count(*) FILTER (WHERE tenant_id<>'00000000-0000-0000-0000-000000000002') AS foreign_rows FROM scoped_token;
COMMIT; RESET ROLE;
\echo ===== V3: Security N1 form + N4 (no SELECT on token_hash), policy only
DROP POLICY scoped_token_lookup ON scoped_token;
CREATE POLICY scoped_token_lookup ON scoped_token FOR SELECT TO nava_app USING (NULLIF(current_setting('app.tenant_id',true),'') IS NULL AND token_hash = decode(current_setting('app.token_hash',true),'hex'));
REVOKE SELECT ON scoped_token FROM nava_app; GRANT SELECT(tenant_id,id,audience,principal_id,installation_id,scopes,created_at,expires_at,revoked_at) ON scoped_token TO nava_app;
SET ROLE nava_app;
BEGIN; SELECT set_config('app.token_hash',:'h',true) \g /dev/null
:q SELECT tenant_id,id FROM scoped_token;
SELECT count(*) AS v3_rows FROM scoped_token;
SELECT 1 FROM scoped_token WHERE token_hash=decode(:'h','hex');
ROLLBACK;
\echo ===== V3b: with tenant set and hash set: tenant-scoped reads (list tokens of one installation)
BEGIN; SELECT set_config('app.token_hash',:'h',true), set_config('app.tenant_id',:'t',true) \g /dev/null
:q SELECT id FROM scoped_token WHERE tenant_id=:'t' AND installation_id=(SELECT id FROM app_installation WHERE tenant_id=:'t' LIMIT 1) AND revoked_at IS NULL AND expires_at>now();
COMMIT; RESET ROLE;
CREATE INDEX scoped_token_installation ON scoped_token(tenant_id,installation_id); ANALYZE scoped_token; SET ROLE nava_app;
\echo ===== V3c: same, with index (tenant_id, installation_id)
BEGIN; SELECT set_config('app.tenant_id',:'t',true) \g /dev/null
:q SELECT id FROM scoped_token WHERE tenant_id=:'t' AND installation_id=(SELECT id FROM app_installation WHERE tenant_id=:'t' LIMIT 1) AND revoked_at IS NULL AND expires_at>now();
COMMIT;
\echo ===== V3d: custom vs generic plan for lookup
SET plan_cache_mode=force_generic_plan; BEGIN; SELECT set_config('app.token_hash',:'h',true) \g /dev/null
PREPARE l AS SELECT tenant_id,id FROM scoped_token; :q EXECUTE l; COMMIT; RESET plan_cache_mode;
\echo ===== V3e: empty hash / malformed hash / unset
BEGIN; SELECT count(*) AS unset FROM scoped_token; SELECT set_config('app.token_hash','',true) \g /dev/null
SELECT count(*) AS empty FROM scoped_token; COMMIT;
RESET ROLE;
\echo ===== V4: tenant id carried in the token (portal session pattern): no lookup policy, no global unique
DROP POLICY scoped_token_lookup ON scoped_token; GRANT SELECT ON scoped_token TO nava_app;
CREATE UNIQUE INDEX scoped_token_tenant_hash ON scoped_token(tenant_id,token_hash); ANALYZE scoped_token;
SET ROLE nava_app; BEGIN; SELECT set_config('app.tenant_id',:'t',true) \g /dev/null
:q SELECT s.id,s.scopes,s.expires_at,s.revoked_at,a.state,a.scopes,p.id,p.kind,p.enabled,t.state FROM scoped_token s JOIN tenants t ON t.id=s.tenant_id JOIN app_installation a ON a.tenant_id=s.tenant_id AND a.id=s.installation_id JOIN principals p ON p.tenant_id=s.tenant_id AND p.id=s.principal_id WHERE s.tenant_id=:'t' AND s.token_hash=decode(:'h','hex');
SELECT set_config('app.tenant_id','00000000-0000-0000-0000-000000000002',true) \g /dev/null
SELECT count(*) AS wrong_tenant_claimed FROM scoped_token WHERE tenant_id='00000000-0000-0000-0000-000000000002' AND token_hash=decode(:'h','hex');
COMMIT; RESET ROLE;
SELECT indexrelname,pg_relation_size(indexrelid) b FROM pg_stat_user_indexes WHERE relname='scoped_token'; SELECT pg_relation_size('scoped_token') heap,count(*) FROM scoped_token;
\set ON_ERROR_STOP 0
\pset pager off
\set q 'EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF,SUMMARY OFF)'
\echo ===== A: few tenants. 2 tenants, 20k + 20k tokens
TRUNCATE scoped_token, app_installation;
INSERT INTO app_installation SELECT tenant_id,id,display_name,id,'app','{records:read}','enabled' FROM principals WHERE kind='app' AND display_name='app 1' AND tenant_id IN ('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000002');
INSERT INTO scoped_token SELECT tenant_id,gen_random_uuid(),sha256((id::text||i)::bytea),'api',principal_id,id,'{records:read}',now(),now()+interval '80 days' FROM app_installation, generate_series(1,20000) i;
CREATE POLICY scoped_token_lookup ON scoped_token FOR SELECT TO nava_app USING (NULLIF(current_setting('app.tenant_id',true),'') IS NULL AND token_hash = decode(current_setting('app.token_hash',true),'hex'));
VACUUM ANALYZE scoped_token;
SELECT encode(token_hash,'hex') h, tenant_id t FROM scoped_token LIMIT 1 \gset
SET ROLE nava_app; BEGIN; SELECT set_config('app.token_hash',:'h',true) \g /dev/null
\echo -- policy only (N1+N4)
:q SELECT tenant_id,id FROM scoped_token;
\echo -- N1 policy, explicit WHERE token_hash
:q SELECT tenant_id,id FROM scoped_token WHERE token_hash=decode(:'h','hex');
COMMIT; RESET ROLE; 
\echo ===== B: global UNIQUE(token_hash) and time partitioning
CREATE TABLE p(tenant_id uuid, token_hash bytea UNIQUE, expires_at timestamptz) PARTITION BY RANGE(expires_at);
\echo ===== C: principal/installation mismatch (Security N2 FK), then day vs hour
INSERT INTO scoped_token SELECT i.tenant_id,gen_random_uuid(),sha256('x'),'api',(SELECT id FROM principals p WHERE p.tenant_id=i.tenant_id AND kind='user' LIMIT 1),i.id,'{}',now(),now()+interval '1 day' FROM app_installation i LIMIT 1;
\echo ===== D: groupsync read on app rows with today's policy text and today's query
CREATE POLICY gs ON principals FOR SELECT TO nava_groupsync USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind <> 'external');
GRANT SELECT ON principals TO nava_groupsync; SET ROLE nava_groupsync; BEGIN; SELECT set_config('app.tenant_id',:'t',true) \g /dev/null
SELECT count(*) FILTER (WHERE kind='app') AS app_rows_visible, count(*) FILTER (WHERE kind='app' AND keycloak_user_id IS NOT NULL) AS app_rows_in_sync_query FROM principals; COMMIT; RESET ROLE;
\echo ===== E: composite FK reuse / purge plan
CREATE POLICY pd ON scoped_token FOR DELETE TO nava_purge USING (expires_at < now()-interval '24 hours'); CREATE POLICY ps ON scoped_token FOR SELECT TO nava_purge USING (expires_at < now()-interval '24 hours');
GRANT DELETE, SELECT(tenant_id,id,expires_at) ON scoped_token TO nava_purge;
UPDATE scoped_token SET created_at=now()-interval '30 days', expires_at=now()-interval '3 days' WHERE ctid IN (SELECT ctid FROM scoped_token LIMIT 400); ANALYZE scoped_token;
SET ROLE nava_purge; BEGIN;
:q DELETE FROM scoped_token WHERE (tenant_id,id) IN (SELECT tenant_id,id FROM scoped_token WHERE expires_at < now()-interval '24 hours' LIMIT 1000);
ROLLBACK; RESET ROLE;
DELETE FROM scoped_token; INSERT INTO scoped_token SELECT tenant_id,gen_random_uuid(),sha256('live1'),'api',principal_id,id,'{}',now(),now()+interval '1 day' FROM app_installation WHERE tenant_id='00000000-0000-0000-0000-000000000001';
