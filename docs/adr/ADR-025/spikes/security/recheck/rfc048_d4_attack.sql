\pset format unaligned
\pset tuples_only on
CREATE ROLE nava_app LOGIN;
CREATE TABLE tenants(id uuid PRIMARY KEY, state text);
CREATE TABLE prin(tenant_id uuid, id uuid, kind text, enabled bool, PRIMARY KEY(tenant_id,id));
CREATE TABLE inst(tenant_id uuid, id uuid, principal_id uuid, state text, scopes text[], PRIMARY KEY(tenant_id,id), UNIQUE(tenant_id,id,principal_id), FOREIGN KEY(tenant_id,principal_id) REFERENCES prin);
CREATE TABLE tok(tenant_id uuid, id uuid, installation_id uuid NOT NULL, principal_id uuid NOT NULL, token_hash bytea NOT NULL CHECK(octet_length(token_hash)=32), expires_at timestamptz NOT NULL, revoked_at timestamptz, PRIMARY KEY(tenant_id,id), UNIQUE(tenant_id,token_hash), FOREIGN KEY(tenant_id,installation_id,principal_id) REFERENCES inst(tenant_id,id,principal_id));
DO $$ DECLARE t text; BEGIN FOREACH t IN ARRAY ARRAY['prin','inst','tok'] LOOP
EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY; ALTER TABLE %I FORCE ROW LEVEL SECURITY; CREATE POLICY p ON %I TO nava_app USING (tenant_id=NULLIF(current_setting(''app.tenant_id'',true),'''')::uuid) WITH CHECK (tenant_id=NULLIF(current_setting(''app.tenant_id'',true),'''')::uuid); GRANT SELECT,INSERT ON %I TO nava_app',t,t,t,t); END LOOP; END $$;
ALTER TABLE tenants ENABLE ROW LEVEL SECURITY; ALTER TABLE tenants FORCE ROW LEVEL SECURITY;
CREATE POLICY p ON tenants FOR SELECT TO nava_app USING (id=NULLIF(current_setting('app.tenant_id',true),'')::uuid); GRANT SELECT ON tenants TO nava_app;
INSERT INTO tenants VALUES('aaaaaaaa-0000-4000-8000-000000000001','active'),('bbbbbbbb-0000-4000-8000-000000000001','active');
INSERT INTO prin SELECT id, md5('p'||id)::uuid,'app',true FROM tenants;
INSERT INTO prin SELECT id, md5('u'||id)::uuid,'user',true FROM tenants;
INSERT INTO inst SELECT id, md5('i'||id)::uuid, md5('p'||id)::uuid,'enabled','{records:read}' FROM tenants;
-- the stored hash covers label, tenant id and secret
INSERT INTO tok SELECT id, gen_random_uuid(), md5('i'||id)::uuid, md5('p'||id)::uuid, sha256(('nava_app_lbl_'||id||'_secret-of-'||left(id::text,1))::bytea), now()+interval '1 day' FROM tenants;
-- ===== attack part, run as nava_app =====
\pset format unaligned
\pset tuples_only on
\set A aaaaaaaa-0000-4000-8000-000000000001
\set B bbbbbbbb-0000-4000-8000-000000000001
\echo a) B token presented honestly
BEGIN; SELECT set_config('app.tenant_id',:'B',true) \g /dev/null
SELECT count(*), min(k.tenant_id::text) FROM tok k JOIN inst i ON (i.tenant_id,i.id)=(k.tenant_id,k.installation_id) JOIN prin p ON (p.tenant_id,p.id)=(k.tenant_id,k.principal_id) JOIN tenants t ON t.id=k.tenant_id WHERE k.tenant_id=:'B' AND k.token_hash=sha256(('nava_app_lbl_'||:'B'||'_secret-of-b')::bytea) AND i.state='enabled' AND p.enabled; COMMIT;
\echo b) next transaction, nothing set
SELECT count(*) FROM tok;
\echo c) A token relabelled with the id of B
BEGIN; SELECT set_config('app.tenant_id',:'B',true) \g /dev/null
SELECT count(*) FROM tok WHERE tenant_id=:'B' AND token_hash=sha256(('nava_app_lbl_'||:'B'||'_secret-of-a')::bytea); COMMIT;
\echo d) RLS alone: tenant A set, exact hash of B, no tenant predicate
BEGIN; SELECT set_config('app.tenant_id',:'A',true) \g /dev/null
SELECT count(*) FROM tok WHERE token_hash=sha256(('nava_app_lbl_'||:'B'||'_secret-of-b')::bytea); COMMIT;
\echo e) token whose principal is not its installation principal
BEGIN; SELECT set_config('app.tenant_id',:'A',true) \g /dev/null
INSERT INTO tok VALUES(:'A',gen_random_uuid(),md5('i'||:'A')::uuid,md5('u'||:'A')::uuid,sha256('z'),now()); ROLLBACK;
