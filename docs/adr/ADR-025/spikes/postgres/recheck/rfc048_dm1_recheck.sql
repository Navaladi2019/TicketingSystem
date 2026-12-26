\set ON_ERROR_STOP 1
CREATE ROLE owner_ NOLOGIN; CREATE ROLE nava_app NOLOGIN; CREATE ROLE nava_purge NOLOGIN; GRANT ALL ON SCHEMA public TO owner_; GRANT USAGE ON SCHEMA public TO nava_app,nava_purge;
SET ROLE owner_;
CREATE TABLE audit_log(tenant_id uuid NOT NULL, id uuid NOT NULL DEFAULT gen_random_uuid(), occurred_at timestamptz NOT NULL DEFAULT now(), txid xid8 NOT NULL DEFAULT pg_current_xact_id(), action text NOT NULL, subject_type text NOT NULL, subject_id uuid NOT NULL, version_after bigint, PRIMARY KEY(tenant_id,occurred_at,id), UNIQUE NULLS NOT DISTINCT(tenant_id,occurred_at,txid,subject_type,subject_id,version_after));
CREATE TABLE app_installation(tenant_id uuid NOT NULL, id uuid NOT NULL, principal_id uuid NOT NULL, app_key text NOT NULL, state text NOT NULL DEFAULT 'enabled', version bigint NOT NULL DEFAULT 1, PRIMARY KEY(tenant_id,id), UNIQUE(tenant_id,id,principal_id));
CREATE TABLE scoped_token(tenant_id uuid NOT NULL, id uuid NOT NULL DEFAULT gen_random_uuid(), token_hash bytea NOT NULL CHECK(octet_length(token_hash)=32), audience text NOT NULL DEFAULT 'api' CHECK(audience='api'), principal_id uuid NOT NULL, installation_id uuid NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), expires_at timestamptz NOT NULL, revoked_at timestamptz, last_used_at timestamptz, PRIMARY KEY(tenant_id,id), UNIQUE(tenant_id,token_hash), FOREIGN KEY(tenant_id,installation_id,principal_id) REFERENCES app_installation(tenant_id,id,principal_id), CHECK(expires_at<=created_at+interval '2160 hours'));
CREATE INDEX ON scoped_token(tenant_id,installation_id); CREATE INDEX ON scoped_token(expires_at);
\i /tmp/fn.sql
ALTER FUNCTION audit_commit_check() SET plan_cache_mode = force_custom_plan;
CREATE CONSTRAINT TRIGGER app_installation_audit_commit_check AFTER INSERT OR DELETE OR UPDATE OF state, version ON app_installation DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION audit_commit_check('app_installation','id');
DO $$DECLARE t text; p text := $q$tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid$q$; BEGIN FOREACH t IN ARRAY ARRAY['audit_log','app_installation','scoped_token'] LOOP
 EXECUTE format('ALTER TABLE %1$I ENABLE ROW LEVEL SECURITY; ALTER TABLE %1$I FORCE ROW LEVEL SECURITY; CREATE POLICY s ON %1$I FOR SELECT TO nava_app USING (%2$s); CREATE POLICY i ON %1$I FOR INSERT TO nava_app WITH CHECK (%2$s)',t,p);
 IF t<>'audit_log' THEN EXECUTE format('CREATE POLICY u ON %1$I FOR UPDATE TO nava_app USING (%2$s) WITH CHECK (%2$s)',t,p); END IF; END LOOP; END$$;
CREATE POLICY scoped_token_purge_select ON scoped_token FOR SELECT TO nava_purge USING (expires_at < now() - interval '24 hours');
CREATE POLICY scoped_token_purge ON scoped_token FOR DELETE TO nava_purge USING (expires_at < now() - interval '24 hours');
GRANT SELECT,INSERT ON audit_log,app_installation TO nava_app; GRANT UPDATE(state,version) ON app_installation TO nava_app;
GRANT SELECT, INSERT(tenant_id,id,token_hash,audience,principal_id,installation_id,expires_at), UPDATE(expires_at,revoked_at,last_used_at) ON scoped_token TO nava_app;
GRANT SELECT(tenant_id,id,expires_at), DELETE ON scoped_token TO nava_purge;
RESET ROLE; ALTER ROLE nava_app SET app.x=''; 
\set ON_ERROR_STOP 0
\set T '''00000000-0000-0000-0000-000000000001'''
\set I '''00000000-0000-0000-0000-0000000000a1'''
\set tn 'SELECT set_config(''app.tenant_id'',' :T ',true) \\g /dev/null'
\set bump 'UPDATE app_installation SET version=version+1 WHERE tenant_id=' :T ' AND id=' :I ';'
\set aud 'INSERT INTO audit_log(tenant_id,action,subject_type,subject_id,version_after) SELECT tenant_id,''update'',''app_installation'',id,version FROM app_installation WHERE id=' :I ';'
\set tok 'INSERT INTO scoped_token(tenant_id,token_hash,principal_id,installation_id,expires_at) SELECT tenant_id,sha256(gen_random_uuid()::text::bytea),principal_id,id,now()+interval ''1 day'' FROM app_installation WHERE id=' :I ';'
\set st 'SELECT count(*) AS tokens, count(*) FILTER (WHERE revoked_at IS NOT NULL) AS revoked, (SELECT version FROM app_installation) AS version, (SELECT count(*) FROM audit_log) AS audit_rows FROM scoped_token;'
SET ROLE nava_app;
\echo == 1 install + token, no audit: refused
BEGIN; SELECT set_config('app.tenant_id',:T,true) \g /dev/null
INSERT INTO app_installation(tenant_id,id,principal_id,app_key) VALUES(:T,:I,gen_random_uuid(),'x'); :tok COMMIT;
\echo == 2 install + token, with audit: commits
BEGIN; SELECT set_config('app.tenant_id',:T,true) \g /dev/null
INSERT INTO app_installation(tenant_id,id,principal_id,app_key) VALUES(:T,:I,gen_random_uuid(),'x'); :tok :aud COMMIT;
RESET ROLE; :st SET ROLE nava_app;
\echo == 3 issue with D15 update, no audit: refused
BEGIN; SELECT set_config('app.tenant_id',:T,true) \g /dev/null
:bump :tok COMMIT;
\echo == 4 rotate (issue + shorten old) with D15 update, no audit: refused
BEGIN; SELECT set_config('app.tenant_id',:T,true) \g /dev/null
:bump UPDATE scoped_token SET expires_at=now()+interval '1 hour'; :tok COMMIT;
\echo == 5 revoke with D15 update, no audit: refused
BEGIN; SELECT set_config('app.tenant_id',:T,true) \g /dev/null
:bump UPDATE scoped_token SET revoked_at=now(); COMMIT;
RESET ROLE; :st SET ROLE nava_app;
\echo == 6 rotate, then revoke, each with D15 update and audit: commit
BEGIN; SELECT set_config('app.tenant_id',:T,true) \g /dev/null
:bump UPDATE scoped_token SET expires_at=now()+interval '1 hour'; :tok :aud COMMIT;
BEGIN; SELECT set_config('app.tenant_id',:T,true) \g /dev/null
:bump UPDATE scoped_token SET revoked_at=now() WHERE id=(SELECT id FROM scoped_token LIMIT 1); :aud COMMIT;
RESET ROLE; :st SET ROLE nava_app;
\echo == 7 last_used_at touch needs no audit: commits
BEGIN; SELECT set_config('app.tenant_id',:T,true) \g /dev/null
UPDATE scoped_token SET last_used_at=now(); COMMIT;
\echo == 8 issue WITHOUT the D15 update and without audit: what happens?
BEGIN; SELECT set_config('app.tenant_id',:T,true) \g /dev/null
:tok COMMIT;
RESET ROLE; :st
\echo == 9 purge deletes an expired token with no audit entry
UPDATE scoped_token SET created_at=now()-interval '9 days', expires_at=now()-interval '3 days' WHERE revoked_at IS NOT NULL;
SET ROLE nava_purge; DELETE FROM scoped_token WHERE (tenant_id,id) IN (SELECT tenant_id,id FROM scoped_token WHERE expires_at<now()-interval '24 hours' LIMIT 1000) RETURNING 'purged'; RESET ROLE;
