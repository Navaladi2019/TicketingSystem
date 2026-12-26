\set ON_ERROR_STOP 0
\pset format unaligned
CREATE ROLE nava_app LOGIN;
CREATE TABLE inst(tenant_id uuid, id uuid, principal_id uuid, PRIMARY KEY(tenant_id,id));
CREATE TABLE prin(tenant_id uuid, id uuid, kind text, PRIMARY KEY(tenant_id,id));
CREATE TABLE scoped_token(tenant_id uuid, id uuid, token_hash bytea NOT NULL CHECK(octet_length(token_hash)=32), audience text, principal_id uuid NOT NULL, installation_id uuid, revoked_at timestamptz,
 PRIMARY KEY(tenant_id,id), UNIQUE(token_hash),
 FOREIGN KEY(tenant_id,principal_id) REFERENCES prin, FOREIGN KEY(tenant_id,installation_id) REFERENCES inst);
ALTER TABLE scoped_token ENABLE ROW LEVEL SECURITY; ALTER TABLE scoped_token FORCE ROW LEVEL SECURITY;
CREATE POLICY t_sel ON scoped_token FOR SELECT TO nava_app USING (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
CREATE POLICY t_ins ON scoped_token FOR INSERT TO nava_app WITH CHECK (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
CREATE POLICY t_upd ON scoped_token FOR UPDATE TO nava_app USING (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid) WITH CHECK (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
CREATE POLICY scoped_token_lookup ON scoped_token FOR SELECT TO nava_app USING (token_hash=decode(current_setting('app.token_hash',true),'hex'));
-- no SELECT privilege on token_hash
GRANT SELECT(tenant_id,id,audience,principal_id,installation_id,revoked_at), INSERT, UPDATE(revoked_at) ON scoped_token TO nava_app;
\set A '''aaaaaaaa-0000-4000-8000-000000000001'''
\set B '''bbbbbbbb-0000-4000-8000-000000000001'''
INSERT INTO prin SELECT t::uuid, p::uuid, k FROM (VALUES (:A,'a1000000-0000-4000-8000-000000000001','app'),(:A,'a2000000-0000-4000-8000-000000000001','user'),(:B,'b1000000-0000-4000-8000-000000000001','app')) v(t,p,k);
INSERT INTO inst VALUES (:A,'a3000000-0000-4000-8000-000000000001','a1000000-0000-4000-8000-000000000001'),(:B,'b3000000-0000-4000-8000-000000000001','b1000000-0000-4000-8000-000000000001');
INSERT INTO scoped_token SELECT :A,gen_random_uuid(),sha256(('a'||g)::bytea),'api','a1000000-0000-4000-8000-000000000001','a3000000-0000-4000-8000-000000000001' FROM generate_series(1,500) g;
INSERT INTO scoped_token SELECT :B,gen_random_uuid(),sha256(('b'||g)::bytea),'api','b1000000-0000-4000-8000-000000000001','b3000000-0000-4000-8000-000000000001' FROM generate_series(1,500) g;
ANALYZE scoped_token;
SELECT encode(sha256('b1'::bytea),'hex') AS hb \gset
SET SESSION AUTHORIZATION nava_app;
\echo == 1 nothing set (expect 0)
SELECT count(*) FROM scoped_token;
\echo == 2 hash of B token, no tenant (expect 1, tenant B)
BEGIN; SELECT set_config('app.token_hash',:'hb',true) \g /dev/null
SELECT count(*), min(tenant_id::text) FROM scoped_token;
EXPLAIN (COSTS OFF) SELECT tenant_id FROM scoped_token; COMMIT;
\echo == 3 next tx same connection (expect 0)
SELECT count(*), quote_literal(current_setting('app.token_hash',true)) FROM scoped_token;
\echo == 4 tenant A only: rows of B (expect 0)
BEGIN; SELECT set_config('app.tenant_id',:A,true) \g /dev/null
SELECT count(*) FILTER (WHERE tenant_id<>:A) AS foreign_rows, count(*) FROM scoped_token; COMMIT;
\echo == 5 ATTACK tenant A AND B hash in one tx: foreign rows
BEGIN; SELECT set_config('app.tenant_id',:A,true), set_config('app.token_hash',:'hb',true) \g /dev/null
SELECT count(*) FILTER (WHERE tenant_id<>:A) AS foreign_rows, count(*) FROM scoped_token;
\echo == 6 ATTACK same tx: revoke B token (expect UPDATE 0)
UPDATE scoped_token SET revoked_at=now() WHERE tenant_id=:B;
ROLLBACK;
\echo == 7 ATTACK insert row for B while tenant A (expect RLS error)
BEGIN; SELECT set_config('app.tenant_id',:A,true) \g /dev/null
INSERT INTO scoped_token VALUES(:B,gen_random_uuid(),sha256('x'),'api','b1000000-0000-4000-8000-000000000001',NULL); ROLLBACK;
\echo == 8 ATTACK bad hash values: garbage, empty, wildcard
BEGIN; SELECT set_config('app.token_hash','%',true) \g /dev/null
SELECT count(*) FROM scoped_token; ROLLBACK;
BEGIN; SELECT set_config('app.token_hash','',true) \g /dev/null
SELECT count(*) FROM scoped_token; ROLLBACK;
\echo == 9 read the hash column (expect permission denied)
SELECT token_hash FROM scoped_token;
\echo == 10 api token of A app installation that runs as A ordinary USER principal
BEGIN; SELECT set_config('app.tenant_id',:A,true) \g /dev/null
INSERT INTO scoped_token VALUES(:A,gen_random_uuid(),sha256('y'),'api','a2000000-0000-4000-8000-000000000001','a3000000-0000-4000-8000-000000000001'); ROLLBACK;
RESET SESSION AUTHORIZATION;
ALTER POLICY scoped_token_lookup ON scoped_token USING (NULLIF(current_setting('app.tenant_id',true),'') IS NULL AND token_hash=decode(current_setting('app.token_hash',true),'hex'));
SET SESSION AUTHORIZATION nava_app;
\echo == 11 FIXED policy: 5 again (expect 0 foreign), then 2 again (expect 1)
BEGIN; SELECT set_config('app.tenant_id',:A,true), set_config('app.token_hash',:'hb',true) \g /dev/null
SELECT count(*) FILTER (WHERE tenant_id<>:A) AS foreign_rows, count(*) FROM scoped_token; COMMIT;
BEGIN; SELECT set_config('app.token_hash',:'hb',true) \g /dev/null
SELECT count(*), min(tenant_id::text) FROM scoped_token; EXPLAIN (COSTS OFF) SELECT tenant_id FROM scoped_token; COMMIT;
