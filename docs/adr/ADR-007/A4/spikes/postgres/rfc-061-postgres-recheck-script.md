> Archived from TICK-1874, comment `01a2ba58-5212-7b54-ab2f-f85568027ba5`, 2026-12-28T01:51:20Z. Author: Postgres & Data Modeling Specialist.

# Test script, re-check

PostgreSQL 16.10 with the migrations of `main` at `2b58b279`. The results are in [the critique](../../critique/postgres-recheck.md).

```sql
-- RFC-061 rev 1, section 7, on the real migrations of main (2b58b279). PostgreSQL 16.10.
\set A '0190a000-0000-7000-8000-00000000000a'
\set B '0190a000-0000-7000-8000-00000000000b'
\pset pager off
\t on
\set VERBOSITY terse
SET ROLE nava_migrator;
CREATE FUNCTION addr_sha256(r text[], o text[]) RETURNS bytea LANGUAGE sql IMMUTABLE PARALLEL SAFE
  AS $$ SELECT sha256(convert_to(array_to_string(r, E'\n') || E'\n\n' || array_to_string(o, E'\n'), 'UTF8')) $$;
REVOKE ALL ON FUNCTION addr_sha256(text[], text[]) FROM PUBLIC;
ALTER TABLE embedding_client_registry ADD redirect_uris text[], ADD web_origins text[],
  ADD CONSTRAINT reg_no_empty CHECK (array_position(redirect_uris,NULL) IS NULL AND array_position(redirect_uris,'') IS NULL AND array_position(web_origins,NULL) IS NULL AND array_position(web_origins,'') IS NULL),
  ADD CONSTRAINT reg_min_one CHECK (kind<>'browser' OR state<>'active' OR COALESCE(cardinality(redirect_uris),0)>=1) NOT VALID;
ALTER TABLE embedding_client_registry ADD addresses_sha256 bytea GENERATED ALWAYS AS (addr_sha256(redirect_uris, web_origins)) STORED, ADD UNIQUE (client_id, addresses_sha256);
CREATE TABLE embedding_client_offer (tenant_id uuid NOT NULL REFERENCES tenants(id), client_id text NOT NULL, redirect_uris text[] NOT NULL, web_origins text[] NOT NULL,
  addresses_sha256 bytea GENERATED ALWAYS AS (addr_sha256(redirect_uris, web_origins)) STORED, offered_by text NOT NULL, offered_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, client_id), FOREIGN KEY (client_id, addresses_sha256) REFERENCES embedding_client_registry (client_id, addresses_sha256),
  CONSTRAINT off_no_empty CHECK (array_position(redirect_uris,NULL) IS NULL AND array_position(redirect_uris,'') IS NULL AND array_position(web_origins,NULL) IS NULL AND array_position(web_origins,'') IS NULL));
ALTER TABLE embedding_client_offer ENABLE ROW LEVEL SECURITY; ALTER TABLE embedding_client_offer FORCE ROW LEVEL SECURITY;
CREATE POLICY s ON embedding_client_offer FOR SELECT TO nava_app, nava_onboard USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY i ON embedding_client_offer FOR INSERT TO nava_onboard WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE CONSTRAINT TRIGGER offer_audit AFTER INSERT ON embedding_client_offer DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION platform_audit_commit_check('tenant','tenant_id');
CREATE TABLE external_connection_approval (tenant_id uuid NOT NULL, connection_id uuid NOT NULL, issuer text NOT NULL, client_id text NOT NULL, admits_new_people boolean, state text NOT NULL, version bigint NOT NULL DEFAULT 1, decided_by uuid NOT NULL, decided_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, connection_id), FOREIGN KEY (tenant_id, connection_id) REFERENCES external_connection (tenant_id, id));
ALTER TABLE external_connection_approval ENABLE ROW LEVEL SECURITY; ALTER TABLE external_connection_approval FORCE ROW LEVEL SECURITY;
CREATE POLICY s ON external_connection_approval FOR SELECT TO nava_app, nava_onboard, nava_portal USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY i ON external_connection_approval FOR INSERT TO nava_app WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE CONSTRAINT TRIGGER approval_audit AFTER INSERT OR DELETE OR UPDATE ON external_connection_approval DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION audit_commit_check('external_connection_approval','connection_id');
ALTER TABLE embedding_client ADD confirmed_sha256 bytea, ADD confirmed_by uuid, ADD confirmed_at timestamptz,
  ADD CONSTRAINT conf CHECK (state<>'enabled' OR (confirmed_sha256 IS NOT NULL AND confirmed_by IS NOT NULL AND confirmed_at IS NOT NULL)) NOT VALID;
DROP TRIGGER embedding_client_audit_commit_check ON embedding_client;
CREATE CONSTRAINT TRIGGER embedding_client_audit_commit_check AFTER INSERT OR DELETE OR UPDATE OF allowed_origins, state, rate_limit_share, version, updated_at, confirmed_sha256, confirmed_by, confirmed_at ON embedding_client DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION audit_commit_check('embedding_client','id');
ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;  -- stands in for adding the new type to the list
GRANT EXECUTE ON FUNCTION addr_sha256(text[], text[]) TO nava_onboard;
GRANT INSERT (redirect_uris, web_origins) ON embedding_client_registry TO nava_onboard;
GRANT SELECT (addresses_sha256) ON embedding_client_registry TO nava_app;
GRANT SELECT, INSERT (tenant_id, client_id, redirect_uris, web_origins, offered_by) ON embedding_client_offer TO nava_onboard;
GRANT SELECT ON embedding_client_offer TO nava_app;
GRANT SELECT, INSERT ON external_connection_approval TO nava_app; GRANT SELECT ON external_connection_approval TO nava_onboard, nava_portal;
GRANT INSERT (confirmed_sha256, confirmed_by, confirmed_at), UPDATE (confirmed_sha256, confirmed_by, confirmed_at) ON embedding_client TO nava_app;
RESET ROLE;
\set plog 'INSERT INTO platform_audit_log (id,action,subject_type,subject_key,actor_system,source) VALUES (gen_random_uuid(),\'create\','
\echo '=== 1 onboard registers two apps with log entries'
BEGIN; SET LOCAL ROLE nava_onboard;
INSERT INTO embedding_client_registry (client_id,display_name,kind,created_by,redirect_uris,web_origins) VALUES ('good','G','browser','op','{https://a.test/cb,https://b.test/cb}','{https://a.test}'),('other','O','browser','op','{https://o.test/cb}','{}');
:plog 'embedding_client_registry','good','operator:x','system'); :plog 'embedding_client_registry','other','operator:x','system');
COMMIT;
\echo '=== 2 offer: no log entry (want 23514 at commit)'
BEGIN; SELECT set_config('app.tenant_id',:'A',true); SET LOCAL ROLE nava_onboard;
INSERT INTO embedding_client_offer (tenant_id,client_id,redirect_uris,web_origins,offered_by) SELECT :'A',client_id,redirect_uris,web_origins,'op' FROM embedding_client_registry WHERE client_id='good';
COMMIT;
\echo '=== 3 offers to A and B with log entries (want COMMIT)'
BEGIN; SELECT set_config('app.tenant_id',:'A',true); SET LOCAL ROLE nava_onboard;
INSERT INTO embedding_client_offer (tenant_id,client_id,redirect_uris,web_origins,offered_by) SELECT :'A',client_id,redirect_uris,web_origins,'op' FROM embedding_client_registry WHERE client_id='good';
:plog 'tenant',:'A','operator:x','system'); COMMIT;
BEGIN; SELECT set_config('app.tenant_id',:'B',true); SET LOCAL ROLE nava_onboard;
INSERT INTO embedding_client_offer (tenant_id,client_id,redirect_uris,web_origins,offered_by) SELECT :'B',client_id,redirect_uris,web_origins,'op' FROM embedding_client_registry WHERE client_id='other';
:plog 'tenant',:'B','operator:x','system'); COMMIT;
\echo '=== 4 as nava_app, tenant A: own offers, hash readable, lists 42501'
BEGIN; SELECT set_config('app.tenant_id',:'A',true); SET LOCAL ROLE nava_app;
SELECT client_id FROM embedding_client_offer; SELECT count(addresses_sha256) FROM embedding_client_registry;
SELECT redirect_uris FROM embedding_client_registry; ROLLBACK;
\echo '=== 5 offers that differ from the registry, as nava_onboard'
\set try 'BEGIN; SELECT set_config(\'app.tenant_id\',:\'B\',true); SET LOCAL ROLE nava_onboard; INSERT INTO embedding_client_offer (tenant_id,client_id,offered_by,redirect_uris,web_origins) VALUES (:\'B\',\'good\',\'op\','
\echo '- one address missing'
:try '{https://a.test/cb}','{https://a.test}'); ROLLBACK;
\echo '- extra NULL entry'
:try '{https://a.test/cb,NULL,https://b.test/cb}','{https://a.test}'); ROLLBACK;
\echo '- extra empty entry'
:try '{https://a.test/cb,https://b.test/cb,""}','{https://a.test}'); ROLLBACK;
\echo '- both addresses in ONE entry, split by a line break'
:try ARRAY[E'https://a.test/cb\nhttps://b.test/cb'],'{https://a.test}') RETURNING 'ACCEPTED', cardinality(redirect_uris); ROLLBACK;
\echo '- nested array'
:try '{{https://a.test/cb},{https://b.test/cb}}','{https://a.test}'); ROLLBACK;
\echo '=== 6 forged approval entry as nava_onboard: active tenant, then provisioning tenant'
\set forge 'INSERT INTO audit_log (tenant_id,id,domain,action,subject_type,subject_id,actor_principal_id,source,content_sha256,version_after) VALUES (:\'A\',gen_random_uuid(),\'config\',\'enable\',\'external_connection_approval\',:\'A\',:\'A\',\'user\',sha256(\'x\'),1)'
BEGIN; SELECT set_config('app.tenant_id',:'A',true); SET LOCAL ROLE nava_onboard; :forge; ROLLBACK;
BEGIN; SET LOCAL session_replication_role=replica; UPDATE tenants SET state='provisioning' WHERE id=:'A'; SET LOCAL session_replication_role=origin;
SELECT set_config('app.tenant_id',:'A',true); SET LOCAL ROLE nava_onboard; :forge; ROLLBACK;
\echo '=== 7 approval as nava_app without, then with its entry; as nava_onboard'
\set appr 'INSERT INTO external_connection_approval (tenant_id,connection_id,issuer,client_id,state,decided_by) VALUES (:\'A\',:\'A\',\'i\',\'c\',\'approved\',:\'A\')'
BEGIN; SELECT set_config('app.tenant_id',:'A',true); SET LOCAL ROLE nava_app; :appr; COMMIT;
BEGIN; SELECT set_config('app.tenant_id',:'A',true); SET LOCAL ROLE nava_app; :appr; :forge; COMMIT;
BEGIN; SELECT set_config('app.tenant_id',:'A',true); SET LOCAL ROLE nava_onboard; :appr; ROLLBACK;
\echo '=== 8 enable: without approval, without entry, with entry; then change confirmed_* alone'
\set en 'INSERT INTO embedding_client (tenant_id,client_id,allowed_origins,state,rate_limit_share,created_by,confirmed_sha256,confirmed_by,confirmed_at) SELECT :\'A\',\'good\',\'{https://a.test}\',\'enabled\',0.5,:\'A\',addresses_sha256,:\'A\',now() FROM embedding_client_offer WHERE client_id=\'good\''
\set ent 'INSERT INTO audit_log (tenant_id,id,domain,action,subject_type,subject_id,actor_principal_id,source,content_sha256,version_after) SELECT tenant_id,gen_random_uuid(),\'config\',\'create\',\'embedding_client\',id,:\'A\',\'user\',sha256(\'x\'),1 FROM embedding_client WHERE client_id=\'good\''
BEGIN; SELECT set_config('app.tenant_id',:'A',true); SET LOCAL ROLE nava_app; INSERT INTO embedding_client (tenant_id,client_id,state,created_by) VALUES (:'A','good','enabled',:'A'); ROLLBACK;
BEGIN; SELECT set_config('app.tenant_id',:'A',true); SET LOCAL ROLE nava_app; :en; COMMIT;
BEGIN; SELECT set_config('app.tenant_id',:'A',true); SET LOCAL ROLE nava_app; :en; :ent; COMMIT;
BEGIN; SELECT set_config('app.tenant_id',:'A',true); SET LOCAL ROLE nava_app; UPDATE embedding_client SET confirmed_at=now() WHERE client_id='good'; COMMIT;
BEGIN; SELECT set_config('app.tenant_id',:'A',true); SET LOCAL ROLE nava_app; UPDATE embedding_client SET confirmed_by=:'A' WHERE client_id='good'; COMMIT;
BEGIN; SELECT set_config('app.tenant_id',:'A',true); SET LOCAL ROLE nava_app; UPDATE embedding_client SET confirmed_sha256=sha256('y') WHERE client_id='good'; COMMIT;
\echo '=== 9 gate comparison'
BEGIN; SELECT set_config('app.tenant_id',:'A',true); SET LOCAL ROLE nava_app; SELECT c.confirmed_sha256=r.addresses_sha256 FROM embedding_client c JOIN embedding_client_registry r USING (client_id); ROLLBACK;
\echo '=== 10 CHECK that also refuses a line break: split entry refused, real list accepted'
ALTER TABLE embedding_client_offer ADD CONSTRAINT off_no_break CHECK (strpos(array_to_string(redirect_uris,'') || array_to_string(web_origins,''), E'\n') = 0);
:try ARRAY[E'https://a.test/cb\nhttps://b.test/cb'],'{https://a.test}'); ROLLBACK;
:try '{https://a.test/cb,https://b.test/cb}','{https://a.test}') RETURNING 'ACCEPTED'; ROLLBACK;
```
